// Game state: a starting position plus the moves played from it.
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

function positionFromFen(fen: string): Chess {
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

export class Game {
  private startFen: string;
  private pos: Chess;
  private history: Ply[] = [];

  /** Throws if fen is invalid or describes an illegal position. */
  constructor(fen: string = INITIAL_FEN) {
    this.pos = positionFromFen(fen);
    this.startFen = makeFen(this.pos.toSetup());
  }

  get plies(): readonly Ply[] {
    return this.history;
  }

  fen(): string {
    return makeFen(this.pos.toSetup());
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

  /** Plays a move if legal and returns it, otherwise returns undefined. */
  play(from: SquareName, to: SquareName, promotion?: Role): Ply | undefined {
    const raw: NormalMove = { from: parseSquare(from), to: parseSquare(to) };
    if (promotion) raw.promotion = promotion;
    // chessops encodes castling as king-takes-rook; accept king-two-squares too.
    const move = normalizeMove(this.pos, raw) as NormalMove;
    if (!this.pos.isLegal(move)) return undefined;

    const side = castlingSide(this.pos, move);
    const uci = side ? makeSquare(move.from) + makeSquare(kingCastlesTo(this.pos.turn, side)) : makeUci(move);
    const san = makeSan(this.pos, move);
    this.pos.play(move);
    const ply: Ply = { uci, san, fen: this.fen(), from, to };
    this.history.push(ply);
    return ply;
  }

  /** Takes back the last move. Returns false if there is none. */
  undo(): boolean {
    if (this.history.length === 0) return false;
    this.history.pop();
    this.pos = positionFromFen(this.history.at(-1)?.fen ?? this.startFen);
    return true;
  }

  outcome(): Outcome | undefined {
    if (this.pos.isCheckmate()) return { kind: 'checkmate', winner: this.pos.turn === 'white' ? 'black' : 'white' };
    if (this.pos.isStalemate()) return { kind: 'stalemate' };
    if (this.pos.isInsufficientMaterial() || this.pos.halfmoves >= 100) return { kind: 'draw' };
    return undefined;
  }
}
