import type { Api } from '@lichess-org/chessground/api';
import type { DrawShape } from '@lichess-org/chessground/draw';
import { computeShapes, engineBrushes } from './arrows';
import { formatNps, formatPolicy, formatScore, formatWdl, pvToSan, scoreToWinPercent } from './format';
import type { EngineView, InfoMsg, LiveMsg, MoveProb } from './protocol';

interface EngineDom {
  score: HTMLElement;
  meta: HTMLElement;
  wdl: HTMLElement;
  policy: HTMLElement;
  status: HTMLElement;
  lines: { score: HTMLElement; pv: HTMLElement; li: HTMLElement }[];
}

interface EngineState {
  def: EngineView;
  lines: Map<number, InfoMsg>;
  policy: MoveProb[];
  status: string;
  dirty: boolean;
  dom: EngineDom;
}

export interface PanelCallbacks {
  onToggle(id: string, enabled: boolean): void;
  onSettings(id: string): void;
  onMainChange(id: string): void;
}

function h<K extends keyof HTMLElementTagNameMap>(tag: K, className?: string, text?: string): HTMLElementTagNameMap[K] {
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
  private engines = new Map<string, EngineState>();
  private fen = '';
  private frame = 0;
  private mainId: string | undefined;
  private message = '';
  private extraShapes: DrawShape[] = [];
  private readonly header = h('div', 'engines-header');
  private readonly mainSelect = h('select');
  private readonly warning = h('p', 'warning');
  private readonly messageEl = h('p', 'analysis-msg');
  private readonly list = h('div', 'engines-list');

  constructor(
    private readonly cg: Api,
    root: HTMLElement,
    private readonly bar: { fill: HTMLElement; label: HTMLElement },
    private readonly callbacks: PanelCallbacks,
  ) {
    const label = h('label', 'main-engine', 'Eval bar ');
    label.append(this.mainSelect);
    this.mainSelect.addEventListener('change', () => {
      this.mainId = this.mainSelect.value;
      this.callbacks.onMainChange(this.mainId);
      this.schedule();
    });
    this.header.append(label);
    root.replaceChildren(this.header, this.warning, this.messageEl, this.list);
  }

  /** Arrows drawn under the engine arrows (e.g. repertoire moves). */
  setExtraShapes(shapes: DrawShape[]): void {
    this.extraShapes = shapes;
    this.schedule();
  }

  /** True when at least one engine is enabled. */
  get hasEngines(): boolean {
    return [...this.engines.values()].some((e) => e.def.enabled);
  }

  /** The engine driving the eval bar (also used for full-game analysis). */
  get mainEngine(): string | undefined {
    return this.mainId;
  }

  /** (Re)builds the panel for a new engine list; clears current lines. */
  setEngines(defs: readonly EngineView[], numCpu: number, mainId?: string): void {
    this.engines = new Map();
    this.list.replaceChildren();
    defs.forEach((def, i) => {
      for (const b of engineBrushes(def)) this.cg.state.drawable.brushes[b.key] = b;
      this.engines.set(def.id, { def, lines: new Map(), policy: [], status: '', dirty: true, dom: this.buildEngine(def, i) });
    });
    if (defs.length === 0) {
      this.list.append(h('p', 'muted', 'No engine declared. Add one to config.toml (see config.example.toml).'));
    }

    const enabled = defs.filter((d) => d.enabled);
    this.mainId = enabled.find((d) => d.id === mainId)?.id ?? enabled[0]?.id;
    this.mainSelect.replaceChildren(
      ...enabled.map((d) => {
        const o = h('option', '', d.name);
        o.value = d.id;
        return o;
      }),
    );
    if (this.mainId) this.mainSelect.value = this.mainId;
    this.header.hidden = enabled.length < 2;

    const threads = enabled.reduce((n, d) => n + d.effective_threads, 0);
    this.warning.textContent =
      threads > numCpu
        ? `Enabled engines use ${threads} threads in total, more than the ${numCpu} CPU cores: they will slow each other down.`
        : '';
    this.schedule();
  }

  private buildEngine(def: EngineView, index: number): EngineDom {
    const box = h('div', def.enabled ? 'engine' : 'engine disabled');
    const head = h('div', 'engine-head');
    const toggle = h('button', def.enabled ? 'switch on' : 'switch', def.enabled ? 'ON' : 'OFF');
    toggle.setAttribute('aria-pressed', String(def.enabled));
    toggle.title = `${def.enabled ? 'Turn off' : 'Turn on'} ${def.name}${index < 9 ? ` (${index + 1})` : ''}`;
    toggle.addEventListener('click', () => {
      toggle.disabled = true; // until the panel is rebuilt with the new state
      this.callbacks.onToggle(def.id, !def.enabled);
    });
    const swatch = h('span', 'swatch');
    swatch.style.background = def.arrow_color;
    const score = h('span', 'engine-score');
    const meta = h('span', 'engine-meta');
    const gear = h('button', 'icon', '⚙');
    gear.title = 'Engine settings';
    gear.addEventListener('click', () => this.callbacks.onSettings(def.id));
    head.append(toggle, swatch, h('b', '', def.name), score, meta, gear);
    const wdl = h('div', 'engine-wdl');
    const policy = h('div', 'engine-policy');
    policy.title = "Move probabilities from the engine's network (with Maia weights: how likely a human of that level is to play each move)";
    const list = h('ol', 'engine-lines');
    const lines = def.enabled
      ? Array.from({ length: def.multipv }, () => {
          const li = h('li');
          const s = h('span', 'line-score');
          const pv = h('span', 'line-pv');
          li.append(s, pv);
          list.append(li);
          return { score: s, pv, li };
        })
      : [];
    const status = h('div', 'engine-status');
    box.append(head, wdl, policy, list, status);
    this.list.append(box);
    return { score, meta, wdl, policy, status, lines };
  }

  /** New position: forget all lines. */
  reset(fen: string, message = ''): void {
    this.fen = fen;
    this.message = message;
    for (const e of this.engines.values()) {
      e.lines.clear();
      e.policy = [];
      e.status = '';
      e.dirty = true;
    }
    this.schedule();
  }

  handle(msg: LiveMsg): void {
    const e = msg.engine === undefined ? undefined : this.engines.get(msg.engine);
    if (e && !e.def.enabled) return;
    switch (msg.type) {
      case 'info': {
        if (!e) return;
        // Keep a cached line until the live search gets deeper.
        const prev = e.lines.get(msg.multipv);
        if (prev?.cached && !msg.cached && msg.depth < prev.depth) return;
        e.lines.set(msg.multipv, msg);
        break;
      }
      case 'policy':
        if (!e) return;
        e.policy = msg.moves;
        break;
      case 'bestmove':
        if (!e) return;
        e.status = msg.move === '(none)' ? 'no legal move' : msg.cached ? 'done (cached)' : 'done';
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
    const active = [...this.engines.values()].filter((e) => e.def.enabled);
    const engineShapes = computeShapes(active.map((e) => ({ id: e.def.id, color: e.def.arrow_color, lines: e.lines })));
    this.cg.setAutoShapes([...this.extraShapes, ...engineShapes]);
    for (const e of active) if (e.dirty) this.renderEngine(e);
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
    const odds = e.policy.length ? formatPolicy(this.fen, e.policy) : '';
    dom.policy.textContent = odds ? `Move odds: ${odds}` : '';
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
