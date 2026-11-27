import { describe, expect, it } from 'vitest';
import { DEFAULT_THRESHOLDS, judge, parseThresholds } from './annotate';
import { Game } from './game';
import { graphPoints } from './graph';
import { metaOf, parseGames, toPgn } from './pgn';

const PGN = `[Event "Club"]
[Site "https://lichess.org/abc"]
[Date "2026.11.25"]
[White "Alice"]
[Black "Bob"]
[Result "1-0"]
[WhiteElo "1900"]
[BlackElo "?"]

1. e4 {best} e5 (1... c5 2. Nf3) 2. Nf3 Nc6 3. Bb5 a6 1-0
`;

describe('parseGames', () => {
  it('reads the mainline and headers, ignoring comments and variations', () => {
    const [g] = parseGames(PGN);
    expect(g?.error).toBeUndefined();
    expect(g!.game.mainline.map((p) => p.san).join(' ')).toBe('e4 e5 Nf3 Nc6 Bb5 a6');
    expect(g!.game.fixed).toBe(true);
    expect(g!.game.ply).toBe(0);
    expect(metaOf(g!.game.headers)).toEqual({
      white: 'Alice', black: 'Bob', white_elo: 1900, result: '1-0', date: '2026.11.25', event: 'Club', url: 'https://lichess.org/abc',
    });
  });

  it('reads several games and games from a position', () => {
    const games = parseGames(`${PGN}\n[FEN "4k3/8/8/8/8/8/4P3/4K3 b - - 0 40"]\n[SetUp "1"]\n\n40... Kd7 41. e4 *`);
    expect(games).toHaveLength(2);
    expect(games[1]!.game.startFen).toBe('4k3/8/8/8/8/8/4P3/4K3 b - - 0 40');
    expect(games[1]!.game.mainline).toHaveLength(2);
  });

  it('keeps the moves before an illegal one and rejects variants', () => {
    const [bad] = parseGames('1. e4 e5 2. Ke3 *');
    expect(bad!.error).toMatch(/illegal move: Ke3/);
    expect(bad!.game.mainline).toHaveLength(2);
    const [v] = parseGames('[Variant "Chess960"]\n\n1. e4 *');
    expect(v!.error).toMatch(/unsupported variant/);
  });

  it('round-trips through toPgn', () => {
    const [g] = parseGames(PGN);
    const [again] = parseGames(toPgn(g!.game));
    expect(again!.game.mainline.map((p) => p.uci)).toEqual(g!.game.mainline.map((p) => p.uci));
    const fromPos = new Game('4k3/8/8/8/8/8/4P3/4K3 b - - 0 40');
    fromPos.play('e8', 'd7');
    const out = toPgn(fromPos);
    expect(out).toContain('[FEN "4k3/8/8/8/8/8/4P3/4K3 b - - 0 40"]');
    expect(out).toContain('40... Kd7 *');
  });
});

describe('judge', () => {
  it('classifies drops in the mover’s winning chances', () => {
    // Positions: start, after 1.e4 (fine), after 1...e5 (Black blunders: -34 win%),
    // after 2.Nf3 (White mistake: -11 win%), then no eval.
    const evals = [{ cp: 30 }, { cp: 30 }, { cp: 500 }, { cp: 300 }, undefined];
    expect(judge(evals, true, DEFAULT_THRESHOLDS)).toEqual([undefined, 'blunder', 'mistake', undefined]);
  });

  it('handles mate scores and Black moving first', () => {
    // Black to move first: missing a mate in 2 for a draw is a blunder.
    expect(judge([{ mate: -2 }, { cp: 0 }], false, DEFAULT_THRESHOLDS)).toEqual(['blunder']);
    // A small slip (-6 win%) is an inaccuracy, a tiny one (-4) is nothing.
    expect(judge([{ cp: 0 }, { cp: 70 }], false, DEFAULT_THRESHOLDS)).toEqual(['inaccuracy']);
    expect(judge([{ cp: 0 }, { cp: 40 }], false, DEFAULT_THRESHOLDS)).toEqual([undefined]);
  });

  it('parses stored thresholds with a fallback', () => {
    expect(parseThresholds('{"inaccuracy":3,"mistake":8,"blunder":20}')).toEqual({ inaccuracy: 3, mistake: 8, blunder: 20 });
    expect(parseThresholds('{"inaccuracy":-1}')).toEqual(DEFAULT_THRESHOLDS);
    expect(parseThresholds(undefined)).toEqual(DEFAULT_THRESHOLDS);
  });
});

describe('graphPoints', () => {
  it('maps evals to (position, 100 - white win %) and skips gaps', () => {
    expect(graphPoints([{ cp: 0 }, undefined, { mate: 3 }])).toEqual([
      [0, 50],
      [2, 0],
    ]);
  });
});
