import { describe, expect, it } from 'vitest';
import type { SquareName } from 'chessops';
import { Game, positionKey } from './game';
import { type BookMove, BookBuilder, PlayerBookView, bookShapes, bookToRepertoire, bookWeights, playerColor, scorePercent } from './playerbook';
import { INITIAL_KEY } from './repertoire';

const g = (white: string, black: string, result: string, moves: string) => ({ white, black, result, pgn: `[White "${white}"]\n[Black "${black}"]\n\n${moves} ${result}` });

function keyAfter(ucis: string[]): string {
  const game = new Game();
  for (const u of ucis) game.play(u.slice(0, 2) as SquareName, u.slice(2, 4) as SquareName);
  return positionKey(game.fen());
}

const meta = (color: 'white' | 'black') => ({
  id: 1, source: 'lichess' as const, username: 'alice', color, games: 0, max_plies: 10, speeds: '', created_at: 0, move_count: 0,
});

describe('BookBuilder', () => {
  it('splits games by color and counts moves and results for the player', () => {
    const b = new BookBuilder('Alice', 4);
    b.add(g('alice', 'bob', '1-0', '1. e4 e5 2. Nf3 Nc6 3. Bb5'));
    b.add(g('alice', 'carl', '1/2-1/2', '1. e4 c5 2. Nf3'));
    b.add(g('dan', 'ALICE', '1-0', '1. d4 Nf6 2. c4 e6'));
    b.add(g('x', 'y', '1-0', '1. e4')); // not alice
    b.add({ ...g('alice', 'z', '1-0', '1. e4'), pgn: '[Variant "Chess960"]\n\n1. e4 *' });
    expect(b.games).toEqual({ white: 2, black: 1 });
    expect(b.skipped).toBe(2);

    const white = new PlayerBookView(meta('white'), b.book('white'));
    const e4 = white.movesFrom(INITIAL_KEY)[0]!;
    expect(e4).toMatchObject({ san: 'e4', games: 2, wins: 1, draws: 1, losses: 0 });
    expect(scorePercent(e4)).toBe(75);
    // Depth: 4 plies, so 3.Bb5 isn't counted.
    expect(white.movesFrom(keyAfter(['e2e4', 'e7e5', 'g1f3', 'b8c6']))).toEqual([]);
    expect(white.movesFrom(keyAfter(['e2e4'])).map((m) => m.san)).toEqual(['c5', 'e5']); // tie: by SAN
    expect(white.gamesAt(keyAfter(['e2e4']))).toBe(2);

    const black = new PlayerBookView(meta('black'), b.book('black'));
    expect(black.movesFrom(INITIAL_KEY)[0]).toMatchObject({ san: 'd4', games: 1, wins: 0, losses: 1 }); // alice lost as Black
    expect(black.isPlayerTurn(keyAfter(['d2d4']))).toBe(true);
  });

  it('matches usernames case-insensitively', () => {
    expect(playerColor({ white: 'Hikaru', black: 'x' }, 'hikaru')).toBe('white');
    expect(playerColor({ white: 'x', black: 'y' }, 'hikaru')).toBeUndefined();
  });
});

describe('book helpers', () => {
  const mv = (from: string, uci: string, to: string, games: number): BookMove => ({
    from_key: from, uci, san: uci, to_key: to, games, wins: 0, draws: 0, losses: 0,
  });
  const k1 = keyAfter(['e2e4']);
  const k2 = keyAfter(['d2d4']);
  const view = new PlayerBookView(meta('white'), [
    mv(INITIAL_KEY, 'e2e4', k1, 9),
    mv(INITIAL_KEY, 'd2d4', k2, 1),
    mv(k1, 'e7e5', 'E5', 5),
    mv(k1, 'c7c5', 'C5', 3),
    mv(k2, 'g8f6', 'NF6', 1),
  ]);

  it('copies frequent moves to a repertoire, most played first', () => {
    expect(bookToRepertoire(view, 2).map((m) => m.uci)).toEqual(['e2e4', 'e7e5', 'c7c5']);
    expect(bookToRepertoire(view, 1).map((m) => m.uci)).toEqual(['e2e4', 'd2d4', 'e7e5', 'c7c5', 'g8f6']);
  });

  it('weights review replies by frequency', () => {
    expect(bookWeights(view, k1, [{ uci: 'c7c5' }, { uci: 'e7e5' }, { uci: 'g7g6' }])).toEqual([3, 5, 0.5]);
    expect(bookWeights(view, 'unknown', [{ uci: 'a7a6' }])).toBeUndefined();
  });

  it('draws thicker arrows for more played moves', () => {
    const shapes = bookShapes(view, INITIAL_KEY);
    expect(shapes.map((s) => [s.orig + s.dest!, s.brush])).toEqual([
      ['d2d4', 'book-player'],
      ['e2e4', 'book-player'],
    ]);
    expect(shapes[1]!.modifiers!.lineWidth!).toBeGreaterThan(shapes[0]!.modifiers!.lineWidth!);
    expect(bookShapes(view, k1)[0]!.brush).toBe('book-opp');
  });
});
