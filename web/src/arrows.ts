import type { DrawBrush, DrawShape } from '@lichess-org/chessground/draw';
import type { Key } from '@lichess-org/chessground/types';
import type { EngineView, InfoMsg } from './protocol';

/** Lines beyond this many per engine get no arrow. */
export const MAX_ARROWS_PER_ENGINE = 3;

export const brushKey = (engineId: string, main: boolean) => `eng-${engineId}-${main ? 'main' : 'alt'}`;

const COLOR = /^#[0-9a-fA-F]{6}$/;
const safeColor = (c: string) => (COLOR.test(c) ? c : '#888888');

/** Two brushes per engine: thick for the best move, thin for other lines. */
export function engineBrushes(e: EngineView): DrawBrush[] {
  const color = safeColor(e.arrow_color);
  return [
    { key: brushKey(e.id, true), color, opacity: 0.85, lineWidth: 12 },
    { key: brushKey(e.id, false), color, opacity: 0.45, lineWidth: 7 },
  ];
}

/** What the arrows need to know about one engine. */
export interface EngineLines {
  id: string;
  color: string;
  lines: ReadonlyMap<number, InfoMsg>;
}

const SQUARE = /^[a-h][1-8]$/;

function moveOf(info: InfoMsg | undefined): { key: string; orig: Key; dest: Key } | undefined {
  const m = info?.pv[0];
  if (!m) return undefined;
  const orig = m.slice(0, 2);
  const dest = m.slice(2, 4);
  if (!SQUARE.test(orig) || !SQUARE.test(dest)) return undefined;
  return { key: orig + dest, orig: orig as Key, dest: dest as Key };
}

/** Small colored dots marking the engines that share an arrow. */
function agreementMarker(colors: readonly string[]): string {
  const r = 13;
  const step = 2 * r + 2;
  return colors
    .map((c, i) => {
      const cx = 50 + (i - (colors.length - 1) / 2) * step;
      return `<circle cx="${cx}" cy="50" r="${r}" fill="${safeColor(c)}" stroke="#fff" stroke-width="4"/>`;
    })
    .join('');
}

/**
 * Arrows for all engines. Each engine's best move is a thick arrow in its
 * color; when several engines agree on a best move, a single arrow is
 * drawn with a marker showing their colors. Lines 2-3 are thin arrows,
 * skipped when that move already has an arrow. Best moves are drawn last,
 * so they end up on top.
 */
export function computeShapes(engines: readonly EngineLines[]): DrawShape[] {
  const best = new Map<string, { orig: Key; dest: Key; engines: EngineLines[] }>();
  for (const e of engines) {
    const m = moveOf(e.lines.get(1));
    if (!m) continue;
    const group = best.get(m.key);
    if (group) group.engines.push(e);
    else best.set(m.key, { orig: m.orig, dest: m.dest, engines: [e] });
  }

  const shapes: DrawShape[] = [];
  const drawn = new Set(best.keys());
  for (let k = MAX_ARROWS_PER_ENGINE; k >= 2; k--) {
    for (const e of engines) {
      const m = moveOf(e.lines.get(k));
      if (!m || drawn.has(m.key)) continue;
      drawn.add(m.key);
      shapes.push({ orig: m.orig, dest: m.dest, brush: brushKey(e.id, false) });
    }
  }
  for (const { orig, dest, engines: group } of best.values()) {
    const first = group[0]!;
    const shape: DrawShape = { orig, dest, brush: brushKey(first.id, true) };
    if (group.length > 1) {
      shape.customSvg = { html: agreementMarker(group.map((e) => e.color)), center: 'label' };
    }
    shapes.push(shape);
  }
  return shapes;
}
