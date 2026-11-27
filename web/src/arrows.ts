import type { DrawBrush, DrawShape } from '@lichess-org/chessground/draw';
import type { Key } from '@lichess-org/chessground/types';
import type { EngineView, InfoMsg } from './protocol';

/** Lines beyond this many per engine get no arrow. */
export const MAX_ARROWS_PER_ENGINE = 3;

export const brushKey = (engineId: string, main: boolean) => `eng-${engineId}-${main ? 'main' : 'alt'}`;

/** Two brushes per engine: thick for the best move, thin for other lines. */
export function engineBrushes(e: EngineView): DrawBrush[] {
  return [
    { key: brushKey(e.id, true), color: e.arrow_color, opacity: 0.85, lineWidth: 12 },
    { key: brushKey(e.id, false), color: e.arrow_color, opacity: 0.45, lineWidth: 7 },
  ];
}

const SQUARE = /^[a-h][1-8]$/;

/** Arrows for one engine's current lines (keyed by multipv). */
export function engineShapes(engineId: string, lines: ReadonlyMap<number, InfoMsg>): DrawShape[] {
  const shapes: DrawShape[] = [];
  for (let k = 1; k <= MAX_ARROWS_PER_ENGINE; k++) {
    const move = lines.get(k)?.pv[0];
    if (!move) continue;
    const orig = move.slice(0, 2);
    const dest = move.slice(2, 4);
    if (!SQUARE.test(orig) || !SQUARE.test(dest)) continue;
    shapes.push({ orig: orig as Key, dest: dest as Key, brush: brushKey(engineId, k === 1) });
  }
  // Draw secondary lines first so the best move ends up on top.
  return shapes.reverse();
}
