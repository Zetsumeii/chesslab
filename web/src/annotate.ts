import { scoreToWinPercent } from './format';
import type { Score } from './protocol';

export type Judgment = 'inaccuracy' | 'mistake' | 'blunder';

/**
 * Minimum drop in the mover's winning chances, in win% points (0-100), for
 * each judgment. The defaults match Lichess (0.1 / 0.2 / 0.3 in winning
 * chances on a -1..1 scale).
 */
export interface Thresholds {
  inaccuracy: number;
  mistake: number;
  blunder: number;
}

export const DEFAULT_THRESHOLDS: Thresholds = { inaccuracy: 5, mistake: 10, blunder: 15 };

export const GLYPHS: Record<Judgment, string> = { inaccuracy: '?!', mistake: '?', blunder: '??' };

/**
 * Judges every move of a game from its position evals (White's point of
 * view, one per position, the start included). Move i goes from position
 * i to i+1; whiteFirst tells who plays move 0. Moves next to a missing
 * eval are not judged.
 */
export function judge(evals: readonly (Score | undefined)[], whiteFirst: boolean, t: Thresholds): (Judgment | undefined)[] {
  const out: (Judgment | undefined)[] = [];
  for (let i = 0; i + 1 < evals.length; i++) {
    const before = evals[i];
    const after = evals[i + 1];
    if (!before || !after) {
      out.push(undefined);
      continue;
    }
    const whiteMoved = whiteFirst === (i % 2 === 0);
    const delta = scoreToWinPercent(before) - scoreToWinPercent(after);
    const drop = whiteMoved ? delta : -delta;
    out.push(drop >= t.blunder ? 'blunder' : drop >= t.mistake ? 'mistake' : drop >= t.inaccuracy ? 'inaccuracy' : undefined);
  }
  return out;
}

/** Reads thresholds saved as JSON, falling back to the defaults. */
export function parseThresholds(json: string | undefined): Thresholds {
  try {
    const t = JSON.parse(json ?? '') as Partial<Thresholds>;
    const ok = (v: unknown): v is number => typeof v === 'number' && v > 0 && v <= 100;
    if (ok(t.inaccuracy) && ok(t.mistake) && ok(t.blunder)) return { inaccuracy: t.inaccuracy, mistake: t.mistake, blunder: t.blunder };
  } catch {
    // not set or invalid
  }
  return { ...DEFAULT_THRESHOLDS };
}
