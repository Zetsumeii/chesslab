import { describe, expect, it } from 'vitest';
import { Game, positionKey } from './game';
import { type RepMove, RepertoireBook, lineMoves, movesFromPgn, repertoireShapes } from './repertoire';

const START = 'rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq -';

describe('movesFromPgn', () => {
  it('walks variations, dedupes and keeps comments', () => {
    const pgn = `1. e4 {King's pawn} c5 (1... e5 2. Nf3 Nc6) 2. Nf3 d6 (2... Nc6 3. d4) 3. d4 *

1. e4 c5 2. c3 *`;
    const { moves, games, errors } = movesFromPgn(pgn);
    expect(games).toBe(2);
    expect(errors).toEqual([]);
    expect(moves.map((m) => m.san).join(' ')).toBe('e4 c5 Nf3 d6 d4 Nc6 d4 e5 Nf3 Nc6 c3');
    expect(moves[0]).toMatchObject({ from_key: START, uci: 'e2e4', comment: "King's pawn" });
    // 3. d4 after 2...d6 and after 2...Nc6 are different positions.
    expect(new Set(moves.filter((m) => m.uci === 'd2d4').map((m) => m.from_key)).size).toBe(2);
  });

  it('keeps PGN symbols', () => {
    const { moves } = movesFromPgn('1. e4! e5?! (1... c5 $14) 2. Nf3 *');
    expect(moves.map((m) => [m.san, m.nags])).toEqual([
      ['e4', [1]],
      ['e5', [6]],
      ['Nf3', undefined],
      ['c5', [14]],
    ]);
  });

  it('merges transpositions into the same positions', () => {
    const { moves, games } = movesFromPgn('1. Nf3 d5 2. d4 (2. g3) *\n\n1. d4 d5 2. Nf3 *');
    expect(games).toBe(2);
    // 1.Nf3 d5 2.d4 and 1.d4 d5 2.Nf3 reach the same position.
    const second = moves.filter((m) => (m.san === 'd4' || m.san === 'Nf3') && m.from_key !== START);
    expect(second).toHaveLength(2);
    expect(second[0]!.to_key).toBe(second[1]!.to_key);
  });

  it('uses standard castling UCI and reports bad moves', () => {
    const { moves, errors } = movesFromPgn('1. e4 e5 2. Nf3 Nc6 3. Bc4 Bc5 4. O-O Qh4 5. Ke3 *');
    expect(moves.find((m) => m.san === 'O-O')?.uci).toBe('e1g1');
    expect(errors).toHaveLength(1);
    expect(movesFromPgn('[Variant "Chess960"]\n\n1. e4 *').games).toBe(0);
  });
});

describe('lineMoves', () => {
  it('chains position keys along a line', () => {
    const g = new Game();
    g.play('e2', 'e4');
    g.play('e7', 'e5');
    const moves = lineMoves(g.startFen, g.plies);
    expect(moves).toHaveLength(2);
    expect(moves[0]!.from_key).toBe(START);
    expect(moves[1]!.from_key).toBe(moves[0]!.to_key);
    expect(moves[1]!.to_key).toBe(positionKey(g.fen()));
  });
});

describe('RepertoireBook', () => {
  const rep = { id: 1, name: 'x', color: 'black' as const, created_at: 0, move_count: 0 };
  const afterE4 = 'rnbqkbnr/pppppppp/8/8/4P3/8/PPPP1PPP/RNBQKBNR b KQkq -';

  it('applies the server rules locally and sorts moves', () => {
    const book = new RepertoireBook(rep, []);
    book.addLocal([
      { from_key: START, uci: 'e2e4', san: 'e4', to_key: afterE4 },
      { from_key: afterE4, uci: 'e7e5', san: 'e5', to_key: 'k2' },
      { from_key: afterE4, uci: 'c7c5', san: 'c5', to_key: 'k1' },
    ]);
    book.addLocal([{ from_key: afterE4, uci: 'c7c5', san: 'c5', to_key: 'k1' }]); // duplicate
    expect(book.size).toBe(3);
    const [first, second] = book.movesFrom(afterE4);
    expect(first).toMatchObject({ uci: 'e7e5', is_user_move: true, is_main: true });
    expect(second).toMatchObject({ uci: 'c7c5', is_user_move: true, is_main: false });
    expect(book.movesFrom(START)[0]).toMatchObject({ is_user_move: false, is_main: false });

    book.setMainLocal(afterE4, 'c7c5');
    expect(book.movesFrom(afterE4)[0]!.uci).toBe('c7c5');
    book.setCommentLocal(afterE4, 'c7c5', 'Sicilian');
    expect(book.movesFrom(afterE4)[0]!.comment).toBe('Sicilian');
  });

  it('draws the main move on top', () => {
    const m = (uci: string, main: boolean, user: boolean): RepMove => ({
      from_key: START, uci, san: uci, to_key: 'x', comment: '', nags: [], is_main: main, is_user_move: user, created_at: 0,
    });
    const shapes = repertoireShapes([m('e2e4', true, true), m('d2d4', false, true), m('g1f3', false, false)]);
    expect(shapes.map((s) => s.brush)).toEqual(['rep-opp', 'rep-alt', 'rep-main']);
  });
});
