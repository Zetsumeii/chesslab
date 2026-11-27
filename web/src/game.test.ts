import { describe, expect, it } from 'vitest';
import type { SquareName } from 'chessops';
import { Game } from './game';

const INITIAL = 'rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq - 0 1';

function playAll(game: Game, ucis: string[]): void {
  for (const uci of ucis) {
    const ply = game.play(uci.slice(0, 2) as SquareName, uci.slice(2, 4) as SquareName);
    if (!ply) throw new Error(`illegal move ${uci}`);
  }
}

describe('Game', () => {
  it('starts from the initial position with 20 legal moves', () => {
    const game = new Game();
    expect(game.fen()).toBe(INITIAL);
    expect(game.turn()).toBe('white');
    const count = [...game.dests().values()].reduce((n, d) => n + d.length, 0);
    expect(count).toBe(20);
  });

  it('plays legal moves and rejects illegal ones', () => {
    const game = new Game();
    const ply = game.play('e2', 'e4');
    expect(ply).toMatchObject({ uci: 'e2e4', san: 'e4' });
    expect(game.turn()).toBe('black');
    expect(game.play('e4', 'e5')).toBeUndefined(); // not black's piece
    expect(game.play('e7', 'e4')).toBeUndefined(); // not a legal pawn move
    expect(game.plies).toHaveLength(1);
  });

  it.each([
    ['king two squares', 'g1'],
    ['king onto rook', 'h1'],
  ])('castles with %s and reports standard UCI', (_, to) => {
    const game = new Game('r3k2r/8/8/8/8/8/8/R3K2R w KQkq - 0 1');
    const ply = game.play('e1', to as SquareName);
    expect(ply).toMatchObject({ uci: 'e1g1', san: 'O-O' });
    expect(game.fen()).toBe('r3k2r/8/8/8/8/8/8/R4RK1 b kq - 1 1');
  });

  it('detects and plays promotions', () => {
    const game = new Game('8/P7/8/8/8/8/8/k6K w - - 0 1');
    expect(game.isPromotion('a7', 'a8')).toBe(true);
    expect(game.isPromotion('h1', 'h2')).toBe(false);
    expect(game.play('a7', 'a8', 'knight')).toMatchObject({ uci: 'a7a8n', san: 'a8=N' });
  });

  it('undoes moves back to the start position', () => {
    const game = new Game();
    playAll(game, ['e2e4', 'e7e5']);
    expect(game.undo()).toBe(true);
    expect(game.fen()).toBe('rnbqkbnr/pppppppp/8/8/4P3/8/PPPP1PPP/RNBQKBNR b KQkq - 0 1');
    expect(game.undo()).toBe(true);
    expect(game.fen()).toBe(INITIAL);
    expect(game.undo()).toBe(false);
  });

  it('reports checkmate', () => {
    const game = new Game();
    playAll(game, ['f2f3', 'e7e5', 'g2g4', 'd8h4']);
    expect(game.plies.at(-1)?.san).toBe('Qh4#');
    expect(game.isCheck()).toBe(true);
    expect(game.outcome()).toEqual({ kind: 'checkmate', winner: 'black' });
  });

  it('reports stalemate', () => {
    expect(new Game('k7/8/1Q6/8/8/8/8/7K b - - 0 1').outcome()).toEqual({ kind: 'stalemate' });
  });

  it('throws on an invalid FEN', () => {
    expect(() => new Game('not a fen')).toThrow(/invalid FEN/);
  });
});
