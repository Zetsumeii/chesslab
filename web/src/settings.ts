import { api } from './api';
import { type EngineSettings, type EngineView, type LimitType, type UciOption, settingsOf } from './protocol';

/** Options managed by dedicated fields, by the server, or that would break the app. */
const HIDDEN_OPTIONS = new Set(['multipv', 'threads', 'hash', 'uci_showwdl', 'uci_chess960']);

/** Announced options shown in the "advanced" section. */
export function advancedOptions(opts: readonly UciOption[]): UciOption[] {
  return opts.filter((o) => o.type !== 'button' && !HIDDEN_OPTIONS.has(o.name.toLowerCase()));
}

/**
 * Extra options to save: only values that differ from the engine's
 * default. Keys the engine doesn't announce are kept as they were.
 */
export function extraOptionsFrom(
  announced: readonly UciOption[],
  values: ReadonlyMap<string, string>,
  previous: Readonly<Record<string, string>>,
): Record<string, string> {
  const known = new Set(announced.map((o) => o.name));
  const out: Record<string, string> = {};
  for (const [k, v] of Object.entries(previous)) if (!known.has(k)) out[k] = v;
  for (const o of announced) {
    const v = values.get(o.name);
    if (v !== undefined && v !== o.default) out[o.name] = v;
  }
  return out;
}

/** Creates an element, assigning DOM properties (e.g. value, type) from props. */
function el<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  props: Record<string, unknown> = {},
  ...children: (Node | string)[]
): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  Object.assign(e, props);
  e.append(...children);
  return e;
}

function field(label: string, input: HTMLElement, hint?: string): HTMLElement {
  const l = el('label', { className: 'field' }, el('span', {}, label), input);
  if (hint) l.append(el('small', { className: 'muted' }, hint));
  return l;
}

function numberInput(value: number, min: number, max?: number): HTMLInputElement {
  const i = el('input', { type: 'number', value: String(value), min: String(min), required: true });
  if (max !== undefined) i.max = String(max);
  return i;
}

/** An input for one UCI option; read() returns its value as a string. */
function optionInput(o: UciOption, value: string): { node: HTMLElement; read: () => string } {
  switch (o.type) {
    case 'check': {
      const i = el('input', { type: 'checkbox', checked: value === 'true' });
      return { node: i, read: () => String(i.checked) };
    }
    case 'spin': {
      const i = el('input', { type: 'number', value });
      if (o.min !== undefined) i.min = String(o.min);
      if (o.max !== undefined) i.max = String(o.max);
      return { node: i, read: () => i.value };
    }
    case 'combo': {
      const s = el('select', {}, ...(o.vars ?? []).map((v) => el('option', { value: v, textContent: v })));
      s.value = value;
      return { node: s, read: () => s.value };
    }
    default: {
      const i = el('input', { type: 'text', value, spellcheck: false });
      return { node: i, read: () => i.value };
    }
  }
}

const LIMITS: { value: LimitType; label: string }[] = [
  { value: 'depth', label: 'Depth' },
  { value: 'movetime', label: 'Time (ms)' },
  { value: 'nodes', label: 'Nodes' },
  { value: 'infinite', label: 'Infinite' },
];

/**
 * Opens the settings dialog for an engine. onSaved runs after a
 * successful save or reset.
 */
export function openEngineSettings(engine: EngineView, onSaved: () => void): void {
  const s = settingsOf(engine);
  const dialog = el('dialog', { className: 'settings' });
  const form = el('form', { method: 'dialog' });

  const name = el('input', { type: 'text', value: s.name, required: true, maxLength: 64 });
  const enabled = el('input', { type: 'checkbox', checked: s.enabled });
  const color = el('input', { type: 'color', value: s.arrow_color });
  const limitType = el('select', {}, ...LIMITS.map((l) => el('option', { value: l.value, textContent: l.label })));
  limitType.value = s.limit_type;
  const limitValue = numberInput(s.limit_value || 1, 1);
  const syncLimit = () => {
    limitValue.disabled = limitType.value === 'infinite';
  };
  limitType.addEventListener('change', syncLimit);
  syncLimit();
  const multipv = numberInput(s.multipv, 1, 10);
  const threads = numberInput(s.threads, 0);
  const hash = numberInput(s.hash_mb, 0);
  const hashField = field('Hash (MB)', hash, '0 = engine default');
  hashField.hidden = true; // shown once we know the engine has a Hash option

  const advanced = el('details', { className: 'advanced' }, el('summary', { textContent: 'Engine options (loading…)' }));
  const error = el('p', { className: 'error' });
  const save = el('button', { type: 'submit', textContent: 'Save' });
  const reset = el('button', { type: 'button', textContent: 'Reset to config.toml', title: 'Restore the defaults from config.toml' });
  const cancel = el('button', { type: 'button', textContent: 'Cancel' });

  form.append(
    el('h2', { textContent: `${engine.name} settings` }),
    el('p', { className: 'muted path', textContent: `Binary: ${engine.path} (set in config.toml)` }),
    field('Name', name),
    el('label', { className: 'check' }, enabled, ' Enabled'),
    field('Arrow color', color),
    el('div', { className: 'row' }, field('Limit', limitType), field('Value', limitValue)),
    el('p', { className: 'muted', textContent: 'For neural network engines (lc0), limit by nodes or time: their depth is not comparable.' }),
    el('div', { className: 'row' }, field('Lines (MultiPV)', multipv), field('Threads', threads, '0 = engine default'), hashField),
    advanced,
    error,
    el('div', { className: 'buttons' }, reset, cancel, save),
  );
  dialog.append(form);
  document.body.append(dialog);
  dialog.addEventListener('close', () => dialog.remove());
  cancel.addEventListener('click', () => dialog.close());
  dialog.showModal();

  // Engine-specific options come from what the engine announces.
  let announced: UciOption[] | undefined;
  const readers = new Map<string, () => string>();
  api<UciOption[]>('GET', `/api/engines/${encodeURIComponent(engine.id)}/options`)
    .then((opts) => {
      hashField.hidden = !opts.some((o) => o.name.toLowerCase() === 'hash');
      announced = advancedOptions(opts);
      const summary = el('summary', { textContent: `Engine options (${announced.length})` });
      const grid = el('div', { className: 'options' });
      for (const o of announced) {
        const input = optionInput(o, s.extra_options[o.name] ?? o.default);
        readers.set(o.name, input.read);
        grid.append(field(o.name, input.node));
      }
      advanced.replaceChildren(summary, grid);
    })
    .catch((e: unknown) => {
      hashField.hidden = false;
      advanced.replaceChildren(el('summary', { textContent: `Engine options unavailable: ${String(e instanceof Error ? e.message : e)}` }));
    });

  const run = async (op: () => Promise<unknown>) => {
    error.textContent = '';
    save.disabled = reset.disabled = true;
    try {
      await op();
      dialog.close();
      onSaved();
    } catch (e) {
      error.textContent = e instanceof Error ? e.message : String(e);
    } finally {
      save.disabled = reset.disabled = false;
    }
  };

  form.addEventListener('submit', (ev) => {
    ev.preventDefault();
    const values = new Map([...readers].map(([k, read]) => [k, read()]));
    const next: EngineSettings = {
      name: name.value.trim(),
      enabled: enabled.checked,
      arrow_color: color.value,
      limit_type: limitType.value as LimitType,
      limit_value: limitType.value === 'infinite' ? 0 : Number(limitValue.value),
      multipv: Number(multipv.value),
      threads: Number(threads.value),
      hash_mb: Number(hash.value),
      extra_options: announced ? extraOptionsFrom(announced, values, s.extra_options) : s.extra_options,
    };
    void run(() => api('PUT', `/api/engines/${encodeURIComponent(engine.id)}`, next));
  });
  reset.addEventListener('click', () => {
    void run(() => api('POST', `/api/engines/${encodeURIComponent(engine.id)}/reset`, {}));
  });
}

/** Turns an engine on or off. */
export function setEnabled(engine: EngineView, enabled: boolean): Promise<EngineView> {
  return api<EngineView>('PUT', `/api/engines/${encodeURIComponent(engine.id)}`, { ...settingsOf(engine), enabled });
}
