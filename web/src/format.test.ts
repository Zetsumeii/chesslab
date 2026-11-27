import { describe, expect, it } from 'vitest';
import { engineShapes } from './arrows';
import { formatNps, formatScore, formatWdl, pvToSan, scoreToWinPercent, winPercent } from './format';
import type { InfoMsg } from './protocol';

const START = 'rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq - 0 1';

describe('scores', () => {
  it.each([
    [{ cp: 35 }, '+0.35'],
    [{ cp: -120 }, '-1.20'],
    [{ cp: 0 }, '0.00'],
    [{ mate: 3 }, '#3'],
    [{ mate: -2 }, '#-2'],
    [{ cp: 10, bound: 'lower' as const }, '≥+0.10'],
    [{ cp: -5, bound: 'upper' as const }, '≤-0.05'],
  ])('formats %j as %s', (score, want) => {
    expect(formatScore(score)).toBe(want);
  });

  it('computes win percent with the Lichess formula', () => {
    expect(winPercent(0)).toBe(50);
    expect(winPercent(100)).toBeCloseTo(59.1, 1);
    expect(winPercent(-100)).toBeCloseTo(40.9, 1);
    expect(scoreToWinPercent({ mate: 1 })).toBe(100);
    expect(scoreToWinPercent({ mate: -4 })).toBe(0);
  });

  it('formats nps and wdl', () => {
    expect(formatNps(1_234_567)).toBe('1.2 Mn/s');
    expect(formatNps(850_400)).toBe('850 kn/s');
    expect(formatNps(90)).toBe('90 n/s');
    expect(formatWdl([450, 300, 250])).toBe('W 45.0% · D 30.0% · L 25.0%');
  });
});

describe('pvToSan', () => {
  it('numbers moves from the start position', () => {
    expect(pvToSan(START, ['e2e4', 'e7e5', 'g1f3', 'b8c6'])).toBe('1. e4 e5 2. Nf3 Nc6');
  });

  it('starts with an ellipsis when Black is to move', () => {
    const fen = 'rnbqkbnr/pppppppp/8/8/4P3/8/PPPP1PPP/RNBQKBNR b KQkq - 0 1';
    expect(pvToSan(fen, ['c7c5', 'g1f3'])).toBe('1... c5 2. Nf3');
  });

  it('understands standard UCI castling and promotions', () => {
    expect(pvToSan('r3k2r/8/8/8/8/8/8/R3K2R w KQkq - 0 1', ['e1g1', 'e8c8'])).toBe('1. O-O O-O-O');
    expect(pvToSan('8/P7/8/8/8/8/8/k6K w - - 0 1', ['a7a8q'])).toBe('1. a8=Q+');
  });

  it('stops at the first illegal move and limits length', () => {
    expect(pvToSan(START, ['e2e4', 'e2e4', 'd2d4'])).toBe('1. e4');
    expect(pvToSan(START, ['e2e4', 'e7e5', 'g1f3', 'b8c6'], 2)).toBe('1. e4 e5');
    expect(pvToSan('garbage', ['e2e4'])).toBe('');
  });
});

describe('engineShapes', () => {
  const info = (multipv: number, pv: string[]): InfoMsg => ({
    type: 'info', req_id: 1, engine: 'sf', multipv, depth: 10, score: { cp: 0 }, nodes: 0, nps: 0, time: 0, pv,
  });

  it('draws the best move on top and up to 3 lines', () => {
    const lines = new Map([1, 2, 3, 4].map((k) => [k, info(k, [`${'abcd'[k - 1]}2${'abcd'[k - 1]}4`])]));
    const shapes = engineShapes('sf', lines);
    expect(shapes.map((s) => [s.orig, s.dest, s.brush])).toEqual([
      ['c2', 'c4', 'eng-sf-alt'],
      ['b2', 'b4', 'eng-sf-alt'],
      ['a2', 'a4', 'eng-sf-main'],
    ]);
  });

  it('skips lines without a usable move', () => {
    expect(engineShapes('sf', new Map([[1, info(1, [])], [2, info(2, ['(none)'])]]))).toEqual([]);
  });
});
