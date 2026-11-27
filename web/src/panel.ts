import type { Api } from '@lichess-org/chessground/api';
import type { DrawShape } from '@lichess-org/chessground/draw';
import { engineBrushes, engineShapes } from './arrows';
import { formatNps, formatScore, formatWdl, pvToSan, scoreToWinPercent } from './format';
import type { EngineView, InfoMsg, ServerMsg } from './protocol';

interface EngineDom {
  score: HTMLElement;
  meta: HTMLElement;
  wdl: HTMLElement;
  status: HTMLElement;
  lines: { score: HTMLElement; pv: HTMLElement; li: HTMLElement }[];
}

interface EngineState {
  def: EngineView;
  lines: Map<number, InfoMsg>;
  status: string;
  dirty: boolean;
  dom: EngineDom;
}

function h(tag: string, className?: string, text?: string): HTMLElement {
  const e = document.createElement(tag);
  if (className) e.className = className;
  if (text) e.textContent = text;
  return e;
}

/**
 * Engine panel, arrows and eval bar. Messages only mark state dirty; the
 * DOM and the board's auto-shapes are updated once per animation frame,
 * and the board itself is never redrawn.
 */
export class AnalysisPanel {
  private readonly engines = new Map<string, EngineState>();
  private fen = '';
  private frame = 0;
  private mainId: string | undefined;
  private message = '';
  private readonly messageEl = h('p', 'analysis-msg');

  constructor(
    private readonly cg: Api,
    private readonly root: HTMLElement,
    private readonly bar: { fill: HTMLElement; label: HTMLElement },
    defs: readonly EngineView[],
  ) {
    root.append(this.messageEl);
    for (const def of defs) {
      if (!def.enabled) continue;
      for (const b of engineBrushes(def)) cg.state.drawable.brushes[b.key] = b;
      const dom = this.buildEngine(def);
      this.engines.set(def.id, { def, lines: new Map(), status: '', dirty: true, dom });
      this.mainId ??= def.id;
    }
    if (this.engines.size === 0) {
      root.append(h('p', 'muted', 'No engine enabled. Declare one in config.toml (see config.example.toml).'));
    }
  }

  get engineIds(): string[] {
    return [...this.engines.keys()];
  }

  get hasEngines(): boolean {
    return this.engines.size > 0;
  }

  private buildEngine(def: EngineView): EngineDom {
    const box = h('div', 'engine');
    const head = h('div', 'engine-head');
    const swatch = h('span', 'swatch');
    swatch.style.background = def.arrow_color;
    const score = h('span', 'engine-score');
    const meta = h('span', 'engine-meta');
    head.append(swatch, h('b', '', def.name), score, meta);
    const wdl = h('div', 'engine-wdl');
    const list = h('ol', 'engine-lines');
    const lines = Array.from({ length: def.multipv }, () => {
      const li = h('li');
      const s = h('span', 'line-score');
      const pv = h('span', 'line-pv');
      li.append(s, pv);
      list.append(li);
      return { score: s, pv, li };
    });
    const status = h('div', 'engine-status');
    box.append(head, wdl, list, status);
    this.root.append(box);
    return { score, meta, wdl, status, lines };
  }

  /** New position: forget all lines. */
  reset(fen: string, message = ''): void {
    this.fen = fen;
    this.message = message;
    for (const e of this.engines.values()) {
      e.lines.clear();
      e.status = '';
      e.dirty = true;
    }
    this.schedule();
  }

  handle(msg: ServerMsg): void {
    const e = msg.engine === undefined ? undefined : this.engines.get(msg.engine);
    switch (msg.type) {
      case 'info':
        if (!e) return;
        e.lines.set(msg.multipv, msg);
        break;
      case 'bestmove':
        if (!e) return;
        e.status = msg.move === '(none)' ? 'no legal move' : 'done';
        break;
      case 'error':
        if (e) e.status = `error: ${msg.message}`;
        else this.message = `error: ${msg.message}`;
        break;
    }
    if (e) e.dirty = true;
    this.schedule();
  }

  private schedule(): void {
    if (!this.frame) this.frame = requestAnimationFrame(() => this.render());
  }

  private render(): void {
    this.frame = 0;
    const shapes: DrawShape[] = [];
    for (const e of this.engines.values()) {
      shapes.push(...engineShapes(e.def.id, e.lines));
      if (e.dirty) this.renderEngine(e);
    }
    this.cg.setAutoShapes(shapes);
    this.renderBar();
    this.messageEl.textContent = this.message;
  }

  private renderEngine(e: EngineState): void {
    e.dirty = false;
    const best = e.lines.get(1);
    const { dom } = e;
    dom.score.textContent = best ? formatScore(best.score) : '';
    dom.meta.textContent = best ? `d${best.depth}${best.seldepth ? `/${best.seldepth}` : ''} · ${formatNps(best.nps)}` : '';
    dom.wdl.textContent = best?.wdl ? formatWdl(best.wdl) : '';
    dom.lines.forEach((line, i) => {
      const info = e.lines.get(i + 1);
      line.score.textContent = info ? formatScore(info.score) : '';
      line.pv.textContent = info ? pvToSan(this.fen, info.pv) : '';
      line.li.classList.toggle('empty', !info);
    });
    dom.status.textContent = e.status;
    dom.status.classList.toggle('error', e.status.startsWith('error'));
  }

  private renderBar(): void {
    const best = this.mainId ? this.engines.get(this.mainId)?.lines.get(1) : undefined;
    const pct = best ? scoreToWinPercent(best.score) : 50;
    this.bar.fill.style.height = `${pct}%`;
    this.bar.label.textContent = best ? formatScore(best.score) : '';
  }
}
