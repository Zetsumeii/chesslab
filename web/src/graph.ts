import type { Judgment } from './annotate';
import { scoreToWinPercent } from './format';
import type { Score } from './protocol';

const NS = 'http://www.w3.org/2000/svg';

function svg<K extends keyof SVGElementTagNameMap>(tag: K, attrs: Record<string, string | number>): SVGElementTagNameMap[K] {
  const e = document.createElementNS(NS, tag);
  for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, String(v));
  return e;
}

/** Points of White's win% per position; gaps (no eval yet) are skipped. */
export function graphPoints(evals: readonly (Score | undefined)[]): [number, number][] {
  const pts: [number, number][] = [];
  evals.forEach((s, i) => {
    if (s) pts.push([i, 100 - scoreToWinPercent(s)]);
  });
  return pts;
}

/**
 * Eval graph of a game: White's winning chances per position (top = White
 * winning), dots on judged moves, a marker on the current position.
 * Clicking selects a position.
 */
export class EvalGraph {
  readonly el: SVGSVGElement;
  private readonly area = svg('path', { class: 'graph-area' });
  private readonly line = svg('path', { class: 'graph-line' });
  private readonly marks = svg('g', {});
  private readonly cursor = svg('line', { class: 'graph-cursor', y1: 0, y2: 100 });
  private total = 1;

  constructor(onSelect: (position: number) => void) {
    this.el = svg('svg', { class: 'graph', viewBox: '0 0 100 100', preserveAspectRatio: 'none' });
    this.el.append(this.area, svg('line', { class: 'graph-mid', x1: 0, x2: 100, y1: 50, y2: 50 }), this.line, this.marks, this.cursor);
    this.el.addEventListener('click', (e) => {
      const r = this.el.getBoundingClientRect();
      const x = (e.clientX - r.left) / r.width;
      onSelect(Math.round(x * (this.total - 1)));
    });
  }

  private x(i: number): number {
    return this.total > 1 ? (i / (this.total - 1)) * 100 : 0;
  }

  /** Redraws for a game with `total` positions. */
  update(evals: readonly (Score | undefined)[], judgments: readonly (Judgment | undefined)[], total: number): void {
    this.total = Math.max(total, 2);
    const pts = graphPoints(evals).map(([i, y]) => [this.x(i), y] as const);
    const d = pts.map(([x, y], k) => `${k ? 'L' : 'M'}${x.toFixed(2)},${y.toFixed(2)}`).join('');
    this.line.setAttribute('d', d);
    // White's area: from the curve down to the bottom edge.
    this.area.setAttribute('d', pts.length ? `${d}L${pts.at(-1)![0].toFixed(2)},100L${pts[0]![0].toFixed(2)},100Z` : '');
    this.marks.replaceChildren(
      ...judgments.flatMap((j, i) => {
        const s = evals[i + 1];
        if (!j || !s) return [];
        return [svg('circle', { class: `graph-mark ${j}`, cx: this.x(i + 1), cy: 100 - scoreToWinPercent(s), r: 1.6 })];
      }),
    );
  }

  setCursor(position: number): void {
    const x = this.x(position);
    this.cursor.setAttribute('x1', String(x));
    this.cursor.setAttribute('x2', String(x));
  }
}
