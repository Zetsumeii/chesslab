// Game state: a starting position, the game's moves (mainline), and the
// line currently shown on the board with a cursor into it.
// All chess rules come from chessops.

import {
  type Color,
  type NormalMove,
  type Role,
  type SquareName,
  kingCastlesTo,
  makeSquare,
  makeUci,
  parseSquare,
} from 'chessops';
import { Chess, castlingSide, normalizeMove } from 'chessops/chess';
import { chessgroundDests } from 'chessops/compat';
import { INITIAL_FEN, makeFen, parseFen } from 'chessops/fen';
import { makeSan } from 'chessops/san';

export interface Ply {
  /** Standard UCI notation (castling as e1g1, as engines expect). */
  uci: string;
  san: string;
  /** FEN after the move. */
  fen: string;
  /** Squares to highlight as the last move. */
  from: SquareName;
  to: SquareName;
}

export type Outcome = { kind: 'checkmate'; winner: Color } | { kind: 'stalemate' } | { kind: 'draw' };

export const PROMOTION_ROLES: readonly Role[] = ['queen', 'rook', 'bishop', 'knight'];

export function positionFromFen(fen: string): Chess {
  const setup = parseFen(fen.trim()).unwrap(
    (s) => s,
    (e) => {
      throw new Error(`invalid FEN: ${e.message}`);
    },
  );
  return Chess.fromSetup(setup).unwrap(
    (p) => p,
    (e) => {
      throw new Error(`illegal position: ${e.message}`);
    },
  );
}

/** UCI of a (normalized) move, with castling as e1g1 as engines expect. */
export function standardUci(pos: Chess, move: NormalMove): string {
  const side = castlingSide(pos, move);
  return side ? makeSquare(move.from) + makeSquare(kingCastlesTo(pos.turn, side)) : makeUci(move);
}

/** Position key: the first four FEN fields (no move counters). */
export function positionKey(fen: string): string {
  return fen.split(' ').slice(0, 4).join(' ');
}

/** Plays a (normalized, legal) move on pos and describes it. */
function makePly(pos: Chess, move: NormalMove): Ply {
  const uci = standardUci(pos, move);
  const san = makeSan(pos, move);
  pos.play(move);
  return { uci, san, fen: makeFen(pos.toSetup()), from: makeSquare(move.from), to: uci.slice(2, 4) as SquareName };
}

export class Game {
  readonly startFen: string;
  /** PGN headers of a loaded game (empty for a game played on the board). */
  headers = new Map<string, string>();
  /**
   * A loaded game's moves are fixed: playing another move starts a side
   * line instead of rewriting the game.
   */
  fixed = false;

  private main: Ply[] = [];
  private line: Ply[] = [];
  private cursor = 0;
  private pos: Chess;

  /** Throws if fen is invalid or describes an illegal position. */
  constructor(fen: string = INITIAL_FEN) {
    this.pos = positionFromFen(fen);
    this.startFen = makeFen(this.pos.toSetup());
  }

  /** The game's moves. */
  get mainline(): readonly Ply[] {
    return this.main;
  }

  /** The line shown on the board (the mainline, or a side line). */
  get plies(): readonly Ply[] {
    return this.line;
  }

  /** Number of plies played from the start in the current line. */
  get ply(): number {
    return this.cursor;
  }

  /** Index of the first ply where the current line leaves the game, or -1. */
  get divergence(): number {
    for (let i = 0; i < this.line.length; i++) {
      if (this.main[i]?.uci !== this.line[i]!.uci) return i;
    }
    return -1;
  }

  /** Positions of the game (start + after each move), for full-game analysis. */
  mainlineFens(): string[] {
    return [this.startFen, ...this.main.map((p) => p.fen)];
  }

  fen(): string {
    return this.cursor === 0 ? this.startFen : this.line[this.cursor - 1]!.fen;
  }

  turn(): Color {
    return this.pos.turn;
  }

  isCheck(): boolean {
    return this.pos.isCheck();
  }

  /** Legal destinations per origin square, in chessground's format. */
  dests(): Map<SquareName, SquareName[]> {
    return chessgroundDests(this.pos);
  }

  /** True when moving from → to is a pawn reaching the last rank. */
  isPromotion(from: SquareName, to: SquareName): boolean {
    const piece = this.pos.board.get(parseSquare(from));
    const rank = to[1];
    return piece?.role === 'pawn' && (rank === '8' || rank === '1');
  }

  /**
   * Plays a move from the current position if legal and returns it. If it
   * is the next move of the current line, the cursor just advances.
   */
  play(from: SquareName, to: SquareName, promotion?: Role): Ply | undefined {
    const raw: NormalMove = { from: parseSquare(from), to: parseSquare(to) };
    if (promotion) raw.promotion = promotion;
    // chessops encodes castling as king-takes-rook; accept king-two-squares too.
    const move = normalizeMove(this.pos, raw) as NormalMove;
    if (!this.pos.isLegal(move)) return undefined;
    const ply = makePly(this.pos.clone(), move);

    if (this.line[this.cursor]?.uci === ply.uci) {
      this.goTo(this.cursor + 1);
      return this.line[this.cursor - 1];
    }
    const onMain = this.divergence === -1 || this.divergence >= this.cursor;
    this.line = [...this.line.slice(0, this.cursor), ply];
    if (!this.fixed && onMain) {
      // A game played on the board: the new move replaces the rest.
      this.main = this.line.slice();
    }
    this.goTo(this.cursor + 1);
    return ply;
  }

  /** Appends a move to the end of the mainline (when loading a game). */
  appendMain(move: NormalMove): Ply | undefined {
    const pos = positionFromFen(this.main.at(-1)?.fen ?? this.startFen);
    const m = normalizeMove(pos, move) as NormalMove;
    if (!pos.isLegal(m)) return undefined;
    const ply = makePly(pos, m);
    this.main.push(ply);
    this.line = this.main.slice();
    return ply;
  }

  /** Moves the cursor to ply n of the current line (clamped). */
  goTo(n: number): void {
    const next = Math.max(0, Math.min(n, this.line.length));
    if (next === this.cursor) return;
    this.cursor = next;
    this.pos = positionFromFen(this.fen());
  }

  /** Takes back the last move: removes it unless it belongs to a loaded game. */
  takeBack(): boolean {
    if (this.cursor === 0) return false;
    const i = this.cursor - 1;
    const inGame = this.fixed && (this.divergence === -1 || this.divergence > i);
    if (!inGame) {
      this.line = this.line.slice(0, i);
      if (!this.fixed) this.main = this.line.slice();
    }
    this.goTo(i);
    return true;
  }

  /** Leaves a side line, back to where it left the game. */
  backToMainline(): void {
    const d = this.divergence;
    if (d === -1) return;
    this.line = this.main.slice();
    this.goTo(Math.min(this.cursor, d));
  }

  outcome(): Outcome | undefined {
    if (this.pos.isCheckmate()) return { kind: 'checkmate', winner: this.pos.turn === 'white' ? 'black' : 'white' };
    if (this.pos.isStalemate()) return { kind: 'stalemate' };
    if (this.pos.isInsufficientMaterial() || this.pos.halfmoves >= 100) return { kind: 'draw' };
    return undefined;
  }
}
