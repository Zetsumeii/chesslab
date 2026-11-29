import type { DrawShape } from '@lichess-org/chessground/draw';
import { api } from './api';
import type { ReviewStat } from './protocol';
import type { ReviewMode } from './review';
import { formDialog } from './dialogs';
import { positionKey } from './game';
import { NAG_GROUPS, formatNags, toggleNag } from './nags';
import {
  type Color,
  type RepMove,
  type RepMoveIn,
  type Repertoire,
  RepertoireBook,
  isTurnOf,
  movesFromPgn,
  repertoireShapes,
} from './repertoire';

export interface RepPanelCallbacks {
  /** Play a repertoire move on the board. */
  onPlay(uci: string): void;
  /** The arrows or the explorer changed. */
  onShapes(shapes: DrawShape[]): void;
  /** A repertoire was opened (to orient the board). */
  onOpen(color: Color): void;
  /** Current line (start + moves) for "Add line". */
  currentLine(): RepMoveIn[];
  /** Persist the last opened repertoire. */
  remember(id: number): void;
  /** Start a review (from the current position if fromHere; opponent = engine id for weighted lines). */
  onReview(mode: ReviewMode, fromHere: boolean, opponent?: string): void;
  /** Who can play the opponent in line reviews of a repertoire of `color` (ids are opaque). */
  opponents(color: Color): { id: string; name: string }[];
}

/** "today", "yesterday", "3 days ago". */
function ago(unixSeconds: number): string {
  const days = Math.floor((Date.now() / 1000 - unixSeconds) / 86400);
  return days <= 0 ? 'today' : days === 1 ? 'yesterday' : `${days} days ago`;
}

function h<K extends keyof HTMLElementTagNameMap>(tag: K, className = '', text = ''): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (className) e.className = className;
  if (text) e.textContent = text;
  return e;
}

const errorText = (e: unknown) => (e instanceof Error ? e.message : String(e));

/**
 * Repertoire builder: choose or create a repertoire, add moves by playing
 * them (edit mode) or importing a PGN with variations, and explore the
 * repertoire moves from the current position.
 */
export class RepertoirePanel {
  readonly el = h('section', 'rep-panel');
  private readonly select = h('select');
  private readonly editToggle = h('input');
  private readonly info = h('p', 'rep-info');
  private readonly list = h('ol', 'rep-moves');
  private readonly message = h('p', 'rep-msg');
  private readonly fromHere = h('input');
  private readonly dueBtn = h('button');
  private readonly opponent = h('select');
  private stats = new Map<string, ReviewStat>();
  private repertoires: Repertoire[] = [];
  private book: RepertoireBook | undefined;
  private key = '';
  /** The move whose symbol picker is open ("from_key|uci"). */
  private picking = '';

  constructor(private readonly cb: RepPanelCallbacks) {
    this.editToggle.type = 'checkbox';
    this.editToggle.checked = true;
    const edit = h('label', 'check', ' Add the moves I play');
    edit.prepend(this.editToggle);
    edit.title = 'When on, every move played on the board is added to the repertoire';

    const btn = (label: string, title: string, fn: () => void) => {
      const b = h('button', '', label);
      b.title = title;
      b.addEventListener('click', fn);
      return b;
    };
    const top = h('div', 'rep-top');
    top.append(
      this.select,
      btn('New', 'New repertoire', () => void this.create()),
      btn('Import PGN', 'Add a PGN with its variations', () => void this.importPgn()),
      btn('Rename', 'Rename this repertoire', () => void this.rename()),
      btn('Delete', 'Delete this repertoire', () => void this.remove()),
    );
    const actions = h('div', 'rep-actions');
    actions.append(edit, btn('Add line', 'Add the current line to the repertoire', () => void this.add(this.cb.currentLine())));
    this.fromHere.type = 'checkbox';
    const here = h('label', 'check', ' from this position');
    here.prepend(this.fromHere);
    here.title = 'Only review the part of the repertoire after the current position';
    this.dueBtn.title = 'Positions scheduled for today by spaced repetition (FSRS), then new ones';
    this.dueBtn.addEventListener('click', () => this.cb.onReview('due', this.fromHere.checked));
    this.opponent.title = 'In line reviews, how the opponent picks among your prepared replies';
    this.opponent.addEventListener('focus', () => this.renderOpponents());
    const review = h('div', 'rep-actions rep-review');
    review.append(
      h('span', 'muted', 'Review:'),
      this.dueBtn,
      btn('Positions', 'Every position where you have a move, in random order', () => this.cb.onReview('positions', this.fromHere.checked)),
      btn('Lines', 'Each of your lines once, in random order: the opponent picks among your prepared replies', () =>
        this.cb.onReview('lines', this.fromHere.checked, this.opponent.value || undefined),
      ),
      this.opponent,
      here,
    );
    this.renderOpponents();
    this.el.append(top, actions, review, this.info, this.list, this.message);
    this.select.addEventListener('change', () => void this.open(Number(this.select.value)));
  }

  get editing(): boolean {
    return this.editToggle.checked && this.book !== undefined;
  }

  get color(): Color | undefined {
    return this.book?.rep.color;
  }

  get currentBook(): RepertoireBook | undefined {
    return this.book;
  }

  /** Reloads review statistics (after a review). */
  async refreshStats(): Promise<void> {
    const book = this.book;
    if (!book) return;
    try {
      const list = await api<ReviewStat[]>('GET', `/api/repertoires/${book.rep.id}/stats`);
      this.stats = new Map(list.map((st) => [st.position_key, st]));
    } catch {
      this.stats = new Map();
    }
    this.render();
  }

  /** Loads the repertoire list and opens `preferred` (or the first one). */
  async load(preferred?: number): Promise<void> {
    try {
      this.repertoires = await api<Repertoire[]>('GET', '/api/repertoires');
    } catch (e) {
      this.message.textContent = `Could not load repertoires: ${errorText(e)}`;
      return;
    }
    this.renderSelect();
    const id = this.repertoires.find((r) => r.id === preferred)?.id ?? this.repertoires[0]?.id;
    if (id !== undefined) await this.open(id);
    else this.clear();
  }

  private renderSelect(): void {
    this.select.replaceChildren(
      ...this.repertoires.map((r) => {
        const o = h('option', '', `${r.name} (${r.color === 'white' ? 'White' : 'Black'})`);
        o.value = String(r.id);
        return o;
      }),
    );
    if (this.book) this.select.value = String(this.book.rep.id);
  }

  private clear(): void {
    this.book = undefined;
    this.info.textContent = 'No repertoire yet: create one with "New".';
    this.list.replaceChildren();
    this.cb.onShapes([]);
  }

  /** Opponent choices for line reviews: uniform, or weighted by an engine's move odds. */
  renderOpponents(): void {
    const current = this.opponent.value;
    const uniform = h('option', '', 'opponent: random');
    uniform.value = '';
    this.opponent.replaceChildren(
      uniform,
      ...this.cb.opponents(this.book?.rep.color ?? 'white').map((e) => {
        const o = h('option', '', `opponent: like ${e.name}`);
        o.value = e.id;
        return o;
      }),
    );
    this.opponent.value = [...this.opponent.options].some((o) => o.value === current) ? current : '';
  }

  /** FSRS schedule per position, for due reviews. */
  get schedule(): ReadonlyMap<string, { due_at?: number }> {
    return this.stats;
  }

  private async open(id: number): Promise<void> {
    const rep = this.repertoires.find((r) => r.id === id);
    if (!rep) return;
    const switched = this.book?.rep.id !== id;
    try {
      const moves = await api<RepMove[]>('GET', `/api/repertoires/${id}/moves`);
      this.book = new RepertoireBook(rep, moves);
    } catch (e) {
      this.message.textContent = `Could not open the repertoire: ${errorText(e)}`;
      return;
    }
    this.select.value = String(id);
    void this.refreshStats();
    this.renderOpponents(); // book opponents depend on the color
    if (switched) {
      // A reload of the same repertoire keeps the board where it is.
      this.message.textContent = '';
      this.cb.remember(id);
      this.cb.onOpen(rep.color);
    }
    this.render();
  }

  /** Shows the repertoire moves for a new board position. */
  setPosition(fen: string): void {
    const key = positionKey(fen);
    if (key !== this.key) this.picking = '';
    this.key = key;
    this.render();
  }

  /** A move was played on the board from fenBefore; add it in edit mode. */
  played(fenBefore: string, ply: { uci: string; san: string; fen: string }): void {
    if (!this.editing || !this.book) return;
    const from = positionKey(fenBefore);
    if (this.book.has(from, ply.uci)) return;
    void this.add([{ from_key: from, uci: ply.uci, san: ply.san, to_key: positionKey(ply.fen) }]);
  }

  private async add(moves: RepMoveIn[]): Promise<void> {
    const book = this.book;
    if (!book) {
      this.message.textContent = 'Create a repertoire first.';
      return;
    }
    const fresh = moves.filter((m) => !book.has(m.from_key, m.uci));
    if (fresh.length === 0) return;
    try {
      await api('POST', `/api/repertoires/${book.rep.id}/moves`, { moves: fresh });
      book.addLocal(fresh);
      this.message.textContent = '';
    } catch (e) {
      this.message.textContent = `Could not add: ${errorText(e)}`;
    }
    this.render();
  }

  private render(): void {
    const book = this.book;
    if (!book) return;
    const moves = book.movesFrom(this.key);
    const mine = isTurnOf(this.key, book.rep.color);
    this.info.textContent =
      moves.length === 0
        ? `Not in the repertoire (${book.size} ${book.size === 1 ? 'move' : 'moves'} in total).`
        : mine
          ? `Your move: ${moves.length} in the repertoire.${this.statText()}`
          : `Opponent's move: ${moves.length} ${moves.length === 1 ? 'reply' : 'replies'} prepared.`;
    this.list.replaceChildren(...moves.map((m) => this.renderMove(m)));
    this.cb.onShapes(repertoireShapes(moves));
    this.renderDue();
  }

  private renderDue(): void {
    const book = this.book;
    if (!book) return;
    const now = Date.now() / 1000;
    let due = 0;
    let fresh = 0;
    for (const key of book.userPositions()) {
      if (!isTurnOf(key, book.rep.color)) continue;
      const at = this.stats.get(key)?.due_at;
      if (at === undefined) fresh++;
      else if (at <= now) due++;
    }
    this.dueBtn.textContent = `Due (${due}${fresh ? ` + ${fresh} new` : ''})`;
  }

  private statText(): string {
    const st = this.stats.get(this.key);
    if (!st) return ' Never reviewed.';
    const misses = st.failures ? `, ${st.failures} missed` : '';
    const last = st.last_reviewed_at ? `, last ${ago(st.last_reviewed_at)}` : '';
    let next = '';
    if (st.due_at !== undefined) {
      const days = Math.ceil((st.due_at - Date.now() / 1000) / 86400);
      next = days <= 0 ? ' Due now.' : ` Next review in ${days} ${days === 1 ? 'day' : 'days'}.`;
    }
    return ` Reviewed ${st.attempts}×${misses}${last}.${next}`;
  }

  private renderMove(m: RepMove): HTMLLIElement {
    const li = h('li', m.is_main ? 'main' : m.is_user_move ? 'alt' : 'opp');
    const san = h('button', 'san', m.san + formatNags(m.nags));
    san.title = 'Play this move';
    san.addEventListener('click', () => this.cb.onPlay(m.uci));
    li.append(san);
    if (m.is_user_move) {
      const star = h('button', 'icon', m.is_main ? '★' : '☆');
      star.title = m.is_main ? 'Main move' : 'Make this the main move';
      star.disabled = m.is_main;
      star.addEventListener('click', () => void this.setMain(m));
      li.append(star);
    }
    const comment = h('span', 'comment', m.comment);
    comment.title = m.comment;
    const id = `${m.from_key}|${m.uci}`;
    const symbols = h('button', 'icon nag-btn', '!?');
    symbols.title = 'Symbols (!, ?, ⩲, …)';
    symbols.classList.toggle('active', this.picking === id);
    symbols.addEventListener('click', () => {
      this.picking = this.picking === id ? '' : id;
      this.render();
    });
    const edit = h('button', 'icon', '✎');
    edit.title = 'Comment';
    edit.addEventListener('click', () => void this.comment(m));
    const del = h('button', 'icon', '✕');
    del.title = 'Delete this move and the lines that only it leads to';
    del.addEventListener('click', () => void this.deleteBranch(m));
    li.append(comment, symbols, edit, del);
    if (this.picking === id) li.append(this.renderPicker(m));
    return li;
  }

  /** Symbol buttons for a move, one row per group; each click saves at once. */
  private renderPicker(m: RepMove): HTMLElement {
    const box = h('div', 'nag-picker');
    for (const group of NAG_GROUPS) {
      const row = h('div', 'nag-row');
      for (const item of group.items) {
        const b = h('button', m.nags.includes(item.nag) ? 'active' : '', item.glyph);
        b.title = item.title;
        b.dataset.nag = String(item.nag);
        b.addEventListener('click', () => void this.setNags(m, toggleNag(m.nags, item.nag), item.nag));
        row.append(b);
      }
      box.append(row);
    }
    box.addEventListener('keydown', (e) => {
      if (e.key !== 'Escape') return;
      e.stopPropagation();
      this.picking = '';
      this.render();
    });
    return box;
  }

  private async setNags(m: RepMove, nags: number[], clicked: number): Promise<void> {
    const book = this.book;
    if (!book) return;
    try {
      await api('PUT', `/api/repertoires/${book.rep.id}/moves/nags`, { from_key: m.from_key, uci: m.uci, nags });
      book.setNagsLocal(m.from_key, m.uci, nags);
      this.message.textContent = '';
    } catch (e) {
      this.message.textContent = errorText(e);
    }
    this.render();
    // Keep the keyboard focus in the picker (render replaced the buttons).
    this.list.querySelector<HTMLButtonElement>(`.nag-picker button[data-nag="${clicked}"]`)?.focus();
  }

  private async setMain(m: RepMove): Promise<void> {
    const book = this.book;
    if (!book) return;
    try {
      await api('PUT', `/api/repertoires/${book.rep.id}/moves/main`, { from_key: m.from_key, uci: m.uci });
      book.setMainLocal(m.from_key, m.uci);
      this.render();
    } catch (e) {
      this.message.textContent = errorText(e);
    }
  }

  private async comment(m: RepMove): Promise<void> {
    const book = this.book;
    if (!book) return;
    const res = await formDialog(`Comment on ${m.san}`, [{ name: 'comment', label: 'Comment', type: 'textarea', value: m.comment }], 'Save');
    if (!res) return;
    const text = (res.comment ?? '').trim();
    try {
      await api('PUT', `/api/repertoires/${book.rep.id}/moves/comment`, { from_key: m.from_key, uci: m.uci, comment: text });
      book.setCommentLocal(m.from_key, m.uci, text);
      this.render();
    } catch (e) {
      this.message.textContent = errorText(e);
    }
  }

  private async deleteBranch(m: RepMove): Promise<void> {
    const book = this.book;
    if (!book || !confirm(`Delete ${m.san} and the lines that only it leads to?`)) return;
    let msg: string;
    try {
      const res = await api<{ deleted: number }>('POST', `/api/repertoires/${book.rep.id}/moves/delete`, { from_key: m.from_key, uci: m.uci });
      msg = `Deleted ${res.deleted} ${res.deleted === 1 ? 'move' : 'moves'}.`;
    } catch (e) {
      msg = errorText(e);
    }
    await this.reload();
    this.message.textContent = msg;
  }

  /** Reloads the list (move counts) and the current repertoire. */
  private async reload(): Promise<void> {
    await this.load(this.book?.rep.id);
  }

  private async create(): Promise<void> {
    const res = await formDialog(
      'New repertoire',
      [
        { name: 'name', label: 'Name', placeholder: 'e.g. Sicilian Najdorf' },
        {
          name: 'color',
          label: 'I play',
          type: 'select',
          options: [
            { value: 'white', label: 'White' },
            { value: 'black', label: 'Black' },
          ],
        },
      ],
      'Create',
    );
    if (!res) return;
    try {
      const rep = await api<Repertoire>('POST', '/api/repertoires', { name: res.name?.trim(), color: res.color });
      await this.load(rep.id);
    } catch (e) {
      this.message.textContent = `Could not create: ${errorText(e)}`;
    }
  }

  private async rename(): Promise<void> {
    const book = this.book;
    if (!book) return;
    const res = await formDialog('Rename repertoire', [{ name: 'name', label: 'Name', value: book.rep.name }], 'Rename');
    if (!res) return;
    try {
      await api('PUT', `/api/repertoires/${book.rep.id}`, { name: res.name?.trim() });
      await this.reload();
    } catch (e) {
      this.message.textContent = errorText(e);
    }
  }

  private async remove(): Promise<void> {
    const book = this.book;
    if (!book || !confirm(`Delete the repertoire "${book.rep.name}" and its ${book.size} moves?`)) return;
    try {
      await api('DELETE', `/api/repertoires/${book.rep.id}`);
      this.book = undefined;
      await this.load();
    } catch (e) {
      this.message.textContent = errorText(e);
    }
  }

  private async importPgn(): Promise<void> {
    const book = this.book;
    if (!book) {
      this.message.textContent = 'Create a repertoire first.';
      return;
    }
    const res = await formDialog(
      `Import into "${book.rep.name}"`,
      [
        { name: 'pgn', label: 'PGN (variations are imported too)', type: 'textarea' },
        { name: 'file', label: 'or a .pgn file', type: 'file' },
      ],
      'Import',
    );
    if (!res) return;
    const parsed = movesFromPgn(res.file || res.pgn || '');
    if (parsed.moves.length === 0) {
      this.message.textContent = parsed.errors[0] ?? 'No move found in this PGN.';
      return;
    }
    try {
      const out = await api<{ added: number }>('POST', `/api/repertoires/${book.rep.id}/moves`, { moves: parsed.moves });
      const skipped = parsed.errors.length ? ` ${parsed.errors.length} problem(s): ${parsed.errors.slice(0, 3).join('; ')}` : '';
      await this.reload();
      this.message.textContent = `Imported ${parsed.games} game(s): ${out.added} new moves.${skipped}`;
    } catch (e) {
      this.message.textContent = `Import failed: ${errorText(e)}`;
    }
  }
}
