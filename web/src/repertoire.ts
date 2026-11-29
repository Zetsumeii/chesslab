import type { DrawBrush, DrawShape } from '@lichess-org/chessground/draw';
import type { Key } from '@lichess-org/chessground/types';
import type { NormalMove } from 'chessops';
import type { Chess } from 'chessops/chess';
import { makeFen } from 'chessops/fen';
import { type ChildNode, type PgnNodeData, parsePgn, parseVariant, startingPosition } from 'chessops/pgn';
import { makeSan, parseSan } from 'chessops/san';
import { positionKey, standardUci } from './game';

export type Color = 'white' | 'black';

export interface Repertoire {
  id: number;
  name: string;
  color: Color;
  created_at: number;
  move_count: number;
}

/** A move to add (the server decides whose move it is). */
export interface RepMoveIn {
  from_key: string;
  uci: string;
  san: string;
  to_key: string;
  comment?: string;
  /** PGN symbols (NAGs), e.g. 1 = "!", 14 = "⩲". */
  nags?: number[];
}

export interface RepMove extends RepMoveIn {
  comment: string;
  nags: number[];
  is_user_move: boolean;
  is_main: boolean;
  created_at: number;
}

export const INITIAL_KEY = 'rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq -';

/** A FEN for a position key (move counters don't matter). */
export const keyToFen = (key: string) => `${key} 0 1`;

/** True if the side to move in key is color. */
export const isTurnOf = (key: string, color: Color) => key.split(' ')[1] === color[0];

/** Moves of a repertoire indexed by position, for instant lookups. */
export class RepertoireBook {
  private byFrom = new Map<string, RepMove[]>();
  private byTo = new Map<string, RepMove[]>();

  constructor(
    readonly rep: Repertoire,
    moves: readonly RepMove[],
  ) {
    for (const m of moves) this.insert(m);
  }

  private insert(m: RepMove): void {
    const list = this.byFrom.get(m.from_key);
    if (list) list.push(m);
    else this.byFrom.set(m.from_key, [m]);
    const incoming = this.byTo.get(m.to_key);
    if (incoming) incoming.push(m);
    else this.byTo.set(m.to_key, [m]);
  }

  /** Positions where the repertoire's side is to move and has a move. */
  userPositions(): string[] {
    return [...this.byFrom.entries()].filter(([, ms]) => ms.some((m) => m.is_user_move)).map(([k]) => k);
  }

  /** Moves leading to a position. */
  incoming(key: string): RepMove[] {
    return this.byTo.get(key) ?? [];
  }

  /** The user's moves from a position (main first). */
  userMoves(key: string): RepMove[] {
    return this.movesFrom(key).filter((m) => m.is_user_move);
  }

  /** The opponent's moves from a position. */
  opponentMoves(key: string): RepMove[] {
    return this.movesFrom(key).filter((m) => !m.is_user_move);
  }

  /** Starting points: positions no move leads to, and the initial position. */
  roots(): string[] {
    return [...this.byFrom.keys()].filter((k) => !this.byTo.has(k) || k === INITIAL_KEY);
  }

  /** Positions reachable from the given ones (included). */
  reachable(from: readonly string[]): Set<string> {
    const seen = new Set(from);
    const queue = [...from];
    for (let key = queue.pop(); key !== undefined; key = queue.pop()) {
      for (const m of this.byFrom.get(key) ?? []) {
        if (!seen.has(m.to_key)) {
          seen.add(m.to_key);
          queue.push(m.to_key);
        }
      }
    }
    return seen;
  }

  get size(): number {
    let n = 0;
    for (const l of this.byFrom.values()) n += l.length;
    return n;
  }

  /** Moves from a position: main move first, then other own moves, then replies. */
  movesFrom(key: string): RepMove[] {
    const list = this.byFrom.get(key) ?? [];
    const rank = (m: RepMove) => (m.is_main ? 0 : m.is_user_move ? 1 : 2);
    return [...list].sort((a, b) => rank(a) - rank(b) || a.created_at - b.created_at);
  }

  has(key: string, uci: string): boolean {
    return this.byFrom.get(key)?.some((m) => m.uci === uci) ?? false;
  }

  /**
   * Records moves the server accepted, applying the same rules: own moves
   * are the repertoire color's; the first own move at a position is main.
   */
  addLocal(moves: readonly RepMoveIn[]): void {
    const now = Date.now();
    moves.forEach((m, i) => {
      if (this.has(m.from_key, m.uci)) return;
      const user = isTurnOf(m.from_key, this.rep.color);
      const hasMain = this.byFrom.get(m.from_key)?.some((x) => x.is_main) ?? false;
      this.insert({ ...m, comment: m.comment ?? '', nags: m.nags ?? [], is_user_move: user, is_main: user && !hasMain, created_at: now + i });
    });
  }

  setMainLocal(key: string, uci: string): void {
    for (const m of this.byFrom.get(key) ?? []) if (m.is_user_move) m.is_main = m.uci === uci;
  }

  setCommentLocal(key: string, uci: string, comment: string): void {
    const m = this.byFrom.get(key)?.find((x) => x.uci === uci);
    if (m) m.comment = comment;
  }

  setNagsLocal(key: string, uci: string, nags: number[]): void {
    const m = this.byFrom.get(key)?.find((x) => x.uci === uci);
    if (m) m.nags = nags;
  }
}

/** Repertoire moves along a line of plies (start position + moves). */
export function lineMoves(startFen: string, plies: readonly { uci: string; san: string; fen: string }[]): RepMoveIn[] {
  let from = positionKey(startFen);
  return plies.map((p) => {
    const to = positionKey(p.fen);
    const m = { from_key: from, uci: p.uci, san: p.san, to_key: to };
    from = to;
    return m;
  });
}

export interface PgnImport {
  moves: RepMoveIn[];
  games: number;
  errors: string[];
}

/**
 * Walks every game of a PGN, variations included, and returns the moves
 * (deduplicated by position and move) with their comments and symbols. Mainlines come
 * first, so the game's own choices become the main moves.
 */
export function movesFromPgn(text: string): PgnImport {
  const out: RepMoveIn[] = [];
  const seen = new Set<string>();
  const errors: string[] = [];
  let games = 0;

  const walk = (node: { children: ChildNode<PgnNodeData>[] }, pos: Chess, depth: number) => {
    if (depth > 600) return; // absurdly deep PGN
    const from = positionKey(makeFen(pos.toSetup()));
    for (const child of node.children) {
      const move = parseSan(pos, child.data.san);
      if (!move || !('from' in move)) {
        errors.push(`illegal move ${child.data.san} in ${from}`);
        continue;
      }
      const next = pos.clone();
      const uci = standardUci(pos, move as NormalMove);
      const san = makeSan(pos, move);
      next.play(move);
      const to = positionKey(makeFen(next.toSetup()));
      const id = `${from}|${uci}`;
      if (!seen.has(id)) {
        seen.add(id);
        const m: RepMoveIn = { from_key: from, uci, san, to_key: to };
        const comment = (child.data.comments ?? []).join(' ').trim().slice(0, 2000);
        if (comment) m.comment = comment;
        const nags = [...new Set(child.data.nags ?? [])].filter((n) => n >= 1 && n <= 255).slice(0, 8);
        if (nags.length) m.nags = nags;
        out.push(m);
      }
      walk(child, next, depth + 1);
    }
  };

  for (const game of parsePgn(text)) {
    const variant = (game.headers.get('Variant') ?? 'standard').toLowerCase();
    if (parseVariant(game.headers.get('Variant')) !== 'chess' || !['standard', 'from position', 'fromposition', 'normal', 'chess'].includes(variant)) {
      errors.push(`skipped a game in variant ${game.headers.get('Variant')}`);
      continue;
    }
    const start = startingPosition(game.headers);
    if (start.isErr) {
      errors.push(`skipped a game: ${start.error.message}`);
      continue;
    }
    games++;
    walk(game.moves, start.value, 0);
  }
  return { moves: out, games, errors };
}

export const REP_BRUSHES: DrawBrush[] = [
  { key: 'rep-main', color: '#1f5fd6', opacity: 0.75, lineWidth: 11 },
  { key: 'rep-alt', color: '#1f5fd6', opacity: 0.4, lineWidth: 7 },
  { key: 'rep-opp', color: '#7a7a7a', opacity: 0.45, lineWidth: 6 },
  { key: 'review-hint', color: '#15781b', opacity: 0.85, lineWidth: 12 },
];

/** Arrows for the repertoire moves from the current position. */
export function repertoireShapes(moves: readonly RepMove[]): DrawShape[] {
  return moves
    .map((m): DrawShape => ({
      orig: m.uci.slice(0, 2) as Key,
      dest: m.uci.slice(2, 4) as Key,
      brush: m.is_main ? 'rep-main' : m.is_user_move ? 'rep-alt' : 'rep-opp',
    }))
    .reverse(); // main move on top
}
