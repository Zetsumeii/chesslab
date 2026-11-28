import type { DrawBrush, DrawShape } from '@lichess-org/chessground/draw';
import type { Key } from '@lichess-org/chessground/types';
import type { NormalMove } from 'chessops';
import { makeFen } from 'chessops/fen';
import { parsePgn, parseVariant, startingPosition } from 'chessops/pgn';
import { makeSan, parseSan } from 'chessops/san';
import { positionKey, standardUci } from './game';
import { type Color, INITIAL_KEY, type RepMoveIn, isTurnOf } from './repertoire';

/** A move of a player book; results are from the player's point of view. */
export interface BookMove {
  from_key: string;
  uci: string;
  san: string;
  to_key: string;
  games: number;
  wins: number;
  draws: number;
  losses: number;
}

export interface PlayerBookMeta {
  id: number;
  source: 'lichess' | 'chesscom';
  username: string;
  color: Color;
  games: number;
  max_plies: number;
  speeds: string;
  created_at: number;
  move_count: number;
}

/** What the builder needs from a fetched game. */
export interface GameInput {
  white: string;
  black: string;
  result: string;
  pgn: string;
}

/** The color `username` played in a game, if any. */
export function playerColor(g: { white: string; black: string }, username: string): Color | undefined {
  const u = username.toLowerCase();
  if (g.white.toLowerCase() === u) return 'white';
  if (g.black.toLowerCase() === u) return 'black';
  return undefined;
}

type Outcome = 'win' | 'draw' | 'loss' | undefined;

function outcomeFor(result: string, color: Color): Outcome {
  if (result === '1/2-1/2') return 'draw';
  if (result === '1-0') return color === 'white' ? 'win' : 'loss';
  if (result === '0-1') return color === 'black' ? 'win' : 'loss';
  return undefined;
}

const STANDARD = new Set(['standard', 'from position', 'fromposition', 'normal', 'chess']);

/**
 * Builds a player's books (one per color) from their games: for every
 * position in the first `maxPlies` plies, how often each move was played
 * and how the player scored.
 */
export class BookBuilder {
  readonly games: Record<Color, number> = { white: 0, black: 0 };
  /** Games skipped (other player, variant, unreadable PGN). */
  skipped = 0;
  private readonly moves: Record<Color, Map<string, BookMove>> = { white: new Map(), black: new Map() };

  constructor(
    private readonly username: string,
    private readonly maxPlies: number,
  ) {}

  add(g: GameInput): void {
    const color = playerColor(g, this.username);
    const parsed = color ? parsePgn(g.pgn)[0] : undefined;
    const variant = (parsed?.headers.get('Variant') ?? 'standard').toLowerCase();
    if (!color || !parsed || parseVariant(parsed.headers.get('Variant')) !== 'chess' || !STANDARD.has(variant)) {
      this.skipped++;
      return;
    }
    const start = startingPosition(parsed.headers);
    if (start.isErr) {
      this.skipped++;
      return;
    }
    const pos = start.value;
    const outcome = outcomeFor(g.result, color);
    const book = this.moves[color];
    this.games[color]++;
    let from = positionKey(makeFen(pos.toSetup()));
    let plies = 0;
    for (const node of parsed.moves.mainline()) {
      if (plies++ >= this.maxPlies) break;
      const move = parseSan(pos, node.san);
      if (!move || !('from' in move)) break;
      const uci = standardUci(pos, move as NormalMove);
      const san = makeSan(pos, move);
      pos.play(move);
      const to = positionKey(makeFen(pos.toSetup()));
      const id = `${from}|${uci}`;
      let m = book.get(id);
      if (!m) {
        m = { from_key: from, uci, san, to_key: to, games: 0, wins: 0, draws: 0, losses: 0 };
        book.set(id, m);
      }
      m.games++;
      if (outcome === 'win') m.wins++;
      else if (outcome === 'draw') m.draws++;
      else if (outcome === 'loss') m.losses++;
      from = to;
    }
  }

  /** The moves of the book for a color. */
  book(color: Color): BookMove[] {
    return [...this.moves[color].values()];
  }
}

/** A player book indexed by position, for the explorer. */
export class PlayerBookView {
  private readonly byFrom = new Map<string, BookMove[]>();
  private readonly hasIncoming = new Set<string>();

  constructor(
    readonly meta: PlayerBookMeta,
    moves: readonly BookMove[],
  ) {
    for (const m of moves) {
      const list = this.byFrom.get(m.from_key);
      if (list) list.push(m);
      else this.byFrom.set(m.from_key, [m]);
      this.hasIncoming.add(m.to_key);
    }
    for (const list of this.byFrom.values()) list.sort((a, b) => b.games - a.games || a.san.localeCompare(b.san));
  }

  /** Moves from a position, most played first. */
  movesFrom(key: string): readonly BookMove[] {
    return this.byFrom.get(key) ?? [];
  }

  /** Games that went through a position (and continued in the book). */
  gamesAt(key: string): number {
    return this.movesFrom(key).reduce((n, m) => n + m.games, 0);
  }

  /** Whether the player is to move in a position. */
  isPlayerTurn(key: string): boolean {
    return isTurnOf(key, this.meta.color);
  }

  /** Starting positions: the initial one, and positions no move leads to. */
  roots(): string[] {
    return [...this.byFrom.keys()].filter((k) => k === INITIAL_KEY || !this.hasIncoming.has(k));
  }
}

export const BOOK_BRUSHES: DrawBrush[] = [
  { key: 'book-player', color: '#8a3ffc', opacity: 0.75, lineWidth: 10 },
  { key: 'book-opp', color: '#7a7a7a', opacity: 0.5, lineWidth: 8 },
];

/** Arrows for the most played moves, thicker when played more often. */
export function bookShapes(view: PlayerBookView, key: string, max = 4): DrawShape[] {
  const moves = view.movesFrom(key);
  const total = moves.reduce((n, m) => n + m.games, 0);
  const brush = view.isPlayerTurn(key) ? 'book-player' : 'book-opp';
  return moves
    .slice(0, max)
    .map((m) => ({
      orig: m.uci.slice(0, 2) as Key,
      dest: m.uci.slice(2, 4) as Key,
      brush,
      modifiers: { lineWidth: Math.round(3 + 11 * (m.games / total)) },
    }))
    .reverse(); // most played on top
}

/** Score of the player (0-100) with a move: wins + half the draws. */
export function scorePercent(m: Pick<BookMove, 'games' | 'wins' | 'draws'>): number {
  return m.games ? (100 * (m.wins + m.draws / 2)) / m.games : 0;
}

/**
 * Turns a book into repertoire moves: every move played at least
 * `minGames` times, reachable from the start through such moves. Moves
 * are ordered by frequency, so the player's most played move becomes the
 * main one.
 */
export function bookToRepertoire(view: PlayerBookView, minGames: number): RepMoveIn[] {
  const out: RepMoveIn[] = [];
  const seen = new Set<string>();
  const queue = view.roots();
  for (let key = queue.shift(); key !== undefined; key = queue.shift()) {
    if (seen.has(key)) continue;
    seen.add(key);
    for (const m of view.movesFrom(key)) {
      if (m.games < minGames) continue;
      out.push({ from_key: m.from_key, uci: m.uci, san: m.san, to_key: m.to_key });
      queue.push(m.to_key);
    }
  }
  return out;
}

/**
 * Weights for an opponent in review that plays like the book's player:
 * how often they played each of the prepared replies (replies they never
 * played keep a small chance). Undefined when the player never reached
 * the position.
 */
export function bookWeights(view: PlayerBookView, fromKey: string, replies: readonly { uci: string }[]): number[] | undefined {
  const moves = view.movesFrom(fromKey);
  if (moves.length === 0) return undefined;
  const counts = new Map(moves.map((m) => [m.uci, m.games]));
  return replies.map((r) => counts.get(r.uci) ?? 0.5);
}
