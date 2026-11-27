import { describe, expect, it } from 'vitest';
import { computeShapes } from './arrows';
import { describeUci, formatNps, formatPolicy, formatScore, formatWdl, pvToSan, scoreToWinPercent, winPercent } from './format';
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

describe('computeShapes', () => {
  const info = (multipv: number, move?: string): InfoMsg => ({
    type: 'info', req_id: 1, engine: 'x', multipv, depth: 10, score: { cp: 0 }, nodes: 0, nps: 0, time: 0,
    pv: move ? [move] : [],
  });
  const eng = (id: string, color: string, moves: (string | undefined)[]) => ({
    id,
    color,
    lines: new Map(moves.map((m, i) => [i + 1, info(i + 1, m)])),
  });
  const brief = (shapes: ReturnType<typeof computeShapes>) =>
    shapes.map((s) => [`${s.orig}${s.dest ?? ''}`, s.brush, s.customSvg ? 'marker' : '']);

  it('draws up to 3 lines per engine, best move on top', () => {
    const shapes = computeShapes([eng('sf', '#00ff00', ['a2a4', 'b2b4', 'c2c4', 'd2d4'])]);
    expect(brief(shapes)).toEqual([
      ['c2c4', 'eng-sf-alt', ''],
      ['b2b4', 'eng-sf-alt', ''],
      ['a2a4', 'eng-sf-main', ''],
    ]);
  });

  it('merges a best move shared by several engines into one arrow with a marker', () => {
    const shapes = computeShapes([eng('sf', '#00ff00', ['e2e4', 'd2d4']), eng('lc0', '#ff0000', ['e2e4', 'g1f3'])]);
    expect(brief(shapes)).toEqual([
      ['d2d4', 'eng-sf-alt', ''],
      ['g1f3', 'eng-lc0-alt', ''],
      ['e2e4', 'eng-sf-main', 'marker'],
    ]);
    const marker = shapes.at(-1)?.customSvg?.html ?? '';
    expect(marker).toContain('#00ff00');
    expect(marker).toContain('#ff0000');
  });

  it("skips a thin arrow already drawn as another engine's best move or line", () => {
    const shapes = computeShapes([eng('sf', '#00ff00', ['e2e4', 'd2d4']), eng('lc0', '#ff0000', ['d2d4', 'e2e4'])]);
    expect(brief(shapes)).toEqual([
      ['e2e4', 'eng-sf-main', ''],
      ['d2d4', 'eng-lc0-main', ''],
    ]);
  });

  it('skips lines without a usable move and sanitizes colors', () => {
    expect(computeShapes([eng('sf', '#000000', [undefined, '(none)'])])).toEqual([]);
    const shapes = computeShapes([eng('a', 'red"/><script>', ['e2e4']), eng('b', '#123456', ['e2e4'])]);
    expect(shapes[0]?.customSvg?.html).not.toContain('script');
  });
});

describe('policy', () => {
  it('reads engine UCI, including king-takes-rook castling', () => {
    const fen = 'r3k2r/8/8/8/8/8/8/R3K2R w KQkq - 0 1';
    expect(describeUci(fen, 'e1h1')).toEqual({ uci: 'e1g1', san: 'O-O' });
    expect(describeUci(fen, 'e1g1')).toEqual({ uci: 'e1g1', san: 'O-O' });
    expect(describeUci(fen, 'e1e3')).toBeUndefined();
  });

  it('formats the most likely legal moves', () => {
    const moves = [
      { uci: 'e2e4', p: 45.5 },
      { uci: 'e2e5', p: 30 }, // illegal: skipped
      { uci: 'd2d4', p: 30 },
      { uci: 'g1f3', p: 4.25 },
    ];
    expect(formatPolicy(START, moves, 3)).toBe('e4 46% · d4 30% · Nf3 4.3%');
  });
});
