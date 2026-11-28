import type { DrawShape } from '@lichess-org/chessground/draw';
import { api } from './api';
import { formDialog } from './dialogs';
import { positionKey } from './game';
import {
  type BookMove,
  BookBuilder,
  type PlayerBookMeta,
  PlayerBookView,
  bookShapes,
  bookToRepertoire,
  scorePercent,
} from './playerbook';
import type { ImportedGame } from './protocol';
import type { Color, Repertoire } from './repertoire';

export interface PlayerPanelCallbacks {
  onPlay(uci: string): void;
  onShapes(shapes: DrawShape[]): void;
  /** A book was opened: orient the board to the player's color. */
  onOpen(color: Color): void;
  /** Persisted settings (last usernames). */
  settings: Record<string, string>;
}

const SPEEDS = ['bullet', 'blitz', 'rapid', 'classical'] as const;
const SITE_NAMES = { lichess: 'Lichess', chesscom: 'Chess.com' } as const;

function h<K extends keyof HTMLElementTagNameMap>(tag: K, className = '', text = ''): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (className) e.className = className;
  if (text) e.textContent = text;
  return e;
}

const errorText = (e: unknown) => (e instanceof Error ? e.message : String(e));
const cap = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

export function bookLabel(b: PlayerBookMeta): string {
  return `${b.username} · ${SITE_NAMES[b.source]} · ${cap(b.color)} · ${b.games} games · ${b.max_plies / 2} moves`;
}

/** Explorer of opening books built from a player's online games. */
export class PlayerPanel {
  readonly el = h('section', 'rep-panel player-panel');
  private readonly select = h('select');
  private readonly info = h('p', 'rep-info');
  private readonly list = h('table', 'book-moves');
  private readonly message = h('p', 'rep-msg');
  private books: PlayerBookMeta[] = [];
  private view: PlayerBookView | undefined;
  private key = '';

  constructor(private readonly cb: PlayerPanelCallbacks) {
    const btn = (label: string, title: string, fn: () => void) => {
      const b = h('button', '', label);
      b.title = title;
      b.addEventListener('click', fn);
      return b;
    };
    const top = h('div', 'rep-top');
    top.append(
      this.select,
      btn('New book', "Fetch a player's games and build their opening books", () => this.openNewDialog()),
      btn('Copy to repertoire', 'Create a repertoire from the moves this player plays often', () => void this.copyToRepertoire()),
      btn('Delete', 'Delete this book', () => void this.remove()),
    );
    this.el.append(top, this.info, this.list, this.message);
    this.select.addEventListener('change', () => void this.open(Number(this.select.value)));
  }

  get current(): PlayerBookView | undefined {
    return this.view;
  }

  /** Loads the list of books and opens `preferred` (or the newest). */
  async load(preferred?: number): Promise<void> {
    try {
      this.books = await api<PlayerBookMeta[]>('GET', '/api/player-books');
    } catch (e) {
      this.message.textContent = `Could not load books: ${errorText(e)}`;
      return;
    }
    this.select.replaceChildren(
      ...this.books.map((b) => {
        const o = h('option', '', bookLabel(b));
        o.value = String(b.id);
        return o;
      }),
    );
    const id = this.books.find((b) => b.id === preferred)?.id ?? this.books[0]?.id;
    if (id === undefined) {
      this.view = undefined;
      this.info.textContent = `No book yet: "New book" fetches a player's games from Lichess or Chess.com.`;
      this.list.replaceChildren();
      this.cb.onShapes([]);
      return;
    }
    await this.open(id);
  }

  /** The book list, for other panels (e.g. review opponents). */
  get bookList(): readonly PlayerBookMeta[] {
    return this.books;
  }

  private async open(id: number): Promise<void> {
    const meta = this.books.find((b) => b.id === id);
    if (!meta) return;
    try {
      const moves = await api<BookMove[]>('GET', `/api/player-books/${id}/moves`);
      this.view = new PlayerBookView(meta, moves);
    } catch (e) {
      this.message.textContent = `Could not open the book: ${errorText(e)}`;
      return;
    }
    this.select.value = String(id);
    this.cb.onOpen(meta.color);
    this.render();
  }

  setPosition(fen: string): void {
    this.key = positionKey(fen);
    this.render();
  }

  private render(): void {
    const view = this.view;
    if (!view) return;
    const moves = view.movesFrom(this.key);
    const total = view.gamesAt(this.key);
    const who = view.isPlayerTurn(this.key) ? `${view.meta.username} to play` : 'opponent to play';
    this.info.textContent = moves.length ? `${total} ${total === 1 ? 'game' : 'games'} here, ${who}.` : 'Out of the book: no game reached this position (within the depth).';
    const head = h('tr');
    for (const t of ['Move', 'Games', '', `${view.meta.username}'s results`, 'Score']) head.append(h('th', '', t));
    this.list.replaceChildren(head, ...moves.map((m) => this.renderMove(m, total)));
    this.list.hidden = moves.length === 0;
    this.cb.onShapes(bookShapes(view, this.key));
  }

  private renderMove(m: BookMove, total: number): HTMLTableRowElement {
    const tr = h('tr');
    const san = h('button', 'san', m.san);
    san.title = 'Play this move';
    san.addEventListener('click', () => this.cb.onPlay(m.uci));
    const td = (child: Node | string, className = '') => {
      const c = h('td', className);
      c.append(child);
      return c;
    };
    const pct = (n: number) => (m.games ? (100 * n) / m.games : 0);
    const bar = h('div', 'wdl-bar');
    bar.title = `${m.wins} won · ${m.draws} drawn · ${m.losses} lost`;
    for (const [cls, n] of [['w', m.wins], ['d', m.draws], ['l', m.losses]] as const) {
      const seg = h('span', cls);
      seg.style.width = `${pct(n)}%`;
      bar.append(seg);
    }
    tr.append(
      td(san),
      td(String(m.games), 'num'),
      td(`${Math.round((100 * m.games) / Math.max(total, 1))}%`, 'num muted'),
      td(bar),
      td(`${Math.round(scorePercent(m))}%`, 'num'),
    );
    return tr;
  }

  private async remove(): Promise<void> {
    const view = this.view;
    if (!view || !confirm(`Delete the book "${bookLabel(view.meta)}"?`)) return;
    try {
      await api('DELETE', `/api/player-books/${view.meta.id}`);
      this.view = undefined;
      await this.load();
    } catch (e) {
      this.message.textContent = errorText(e);
    }
  }

  private async copyToRepertoire(): Promise<void> {
    const view = this.view;
    if (!view) return;
    const res = await formDialog(
      `Copy ${view.meta.username}'s ${view.meta.color} book to a repertoire`,
      [
        { name: 'name', label: 'Repertoire name', value: `${view.meta.username} (${cap(view.meta.color)})` },
        { name: 'min', label: 'Keep moves played in at least this many games', value: '2' },
      ],
      'Create',
    );
    if (!res) return;
    const min = Math.max(1, Math.floor(Number(res.min) || 1));
    const moves = bookToRepertoire(view, min);
    if (moves.length === 0) {
      this.message.textContent = `No move was played in ${min} games or more.`;
      return;
    }
    try {
      const rep = await api<Repertoire>('POST', '/api/repertoires', { name: res.name?.trim(), color: view.meta.color });
      const out = await api<{ added: number }>('POST', `/api/repertoires/${rep.id}/moves`, { moves });
      this.message.textContent = `Created the repertoire "${rep.name}" with ${out.added} moves (Repertoire tab).`;
    } catch (e) {
      this.message.textContent = `Could not create the repertoire: ${errorText(e)}`;
    }
  }

  /** The "New book" dialog: fetch a player's games, build and save the books. */
  private openNewDialog(): void {
    const dialog = h('dialog', 'settings');
    const form = h('form');
    const site = h('select');
    for (const [v, label] of Object.entries(SITE_NAMES)) {
      const o = h('option', '', label);
      o.value = v;
      site.append(o);
    }
    const user = h('input');
    user.type = 'text';
    user.required = true;
    user.spellcheck = false;
    user.placeholder = 'username';
    const syncUser = () => {
      user.value = this.cb.settings[`${site.value}_user`] ?? '';
    };
    site.addEventListener('change', syncUser);
    syncUser();
    const num = (value: number, min: number, max: number) => {
      const i = h('input');
      i.type = 'number';
      i.min = String(min);
      i.max = String(max);
      i.value = String(value);
      i.required = true;
      return i;
    };
    const count = num(500, 1, 10000);
    const depth = num(15, 1, 100);
    const check = (label: string, checked = true) => {
      const i = h('input');
      i.type = 'checkbox';
      i.checked = checked;
      const l = h('label', 'check', ` ${label}`);
      l.prepend(i);
      return { input: i, label: l };
    };
    const colors = { white: check('White'), black: check('Black') };
    const speeds = SPEEDS.map((s) => ({ speed: s, ...check(cap(s)) }));
    const field = (label: string, ...inputs: HTMLElement[]) => {
      const l = h('div', 'field');
      l.append(h('span', '', label), ...inputs);
      return l;
    };
    const row = (...children: HTMLElement[]) => {
      const r = h('div', 'row');
      r.append(...children);
      return r;
    };
    const progress = h('progress');
    progress.hidden = true;
    const status = h('p', 'muted');
    const error = h('p', 'error');
    const fetchBtn = h('button', '', 'Fetch and build');
    fetchBtn.type = 'submit';
    const cancel = h('button', '', 'Cancel');
    cancel.type = 'button';
    const buttons = h('div', 'buttons');
    buttons.append(cancel, fetchBtn);
    form.append(
      h('h2', '', "New book from a player's games"),
      row(field('Site', site), field('Username', user)),
      row(field('Games (newest first)', count), field('Depth (moves)', depth)),
      field('Colors the player had (one book each)', row(colors.white.label, colors.black.label)),
      field('Time controls', row(...speeds.map((s) => s.label))),
      progress,
      status,
      error,
      buttons,
    );
    dialog.append(form);
    document.body.append(dialog);

    let abort: AbortController | undefined;
    cancel.addEventListener('click', () => {
      if (abort) abort.abort();
      else dialog.close();
    });
    dialog.addEventListener('close', () => {
      abort?.abort();
      dialog.remove();
    });
    form.addEventListener('submit', (ev) => {
      ev.preventDefault();
      if (abort) return;
      const chosen = (['white', 'black'] as const).filter((c) => colors[c].input.checked);
      const chosenSpeeds = speeds.filter((s) => s.input.checked).map((s) => s.speed);
      if (chosen.length === 0 || chosenSpeeds.length === 0) {
        error.textContent = 'Choose at least one color and one time control.';
        return;
      }
      error.textContent = '';
      abort = new AbortController();
      fetchBtn.disabled = true;
      cancel.textContent = 'Stop';
      void this.build(
        {
          source: site.value as PlayerBookMeta['source'],
          user: user.value.trim(),
          max: Number(count.value),
          maxPlies: 2 * Number(depth.value),
          colors: chosen,
          speeds: chosenSpeeds.length === SPEEDS.length ? [] : chosenSpeeds,
        },
        abort.signal,
        (n, max) => {
          progress.hidden = false;
          progress.max = max;
          progress.value = n;
          status.textContent = `Fetched ${n} / ${max} games…`;
        },
      )
        .then((msg) => {
          dialog.close();
          this.message.textContent = msg;
        })
        .catch((e: unknown) => {
          error.textContent = errorText(e);
          abort = undefined;
          fetchBtn.disabled = false;
          cancel.textContent = 'Cancel';
        });
    });
    dialog.showModal();
    user.focus();
  }

  /**
   * Streams the games, builds one book per chosen color as they arrive,
   * saves the books and opens the first. Stopping keeps the games fetched
   * so far.
   */
  private async build(
    q: { source: PlayerBookMeta['source']; user: string; max: number; maxPlies: number; colors: Color[]; speeds: string[] },
    signal: AbortSignal,
    onProgress: (n: number, max: number) => void,
  ): Promise<string> {
    const params = new URLSearchParams({ max: String(q.max) });
    if (q.colors.length === 1) params.set('color', q.colors[0]!);
    if (q.speeds.length) params.set('speeds', q.speeds.join(','));
    const builder = new BookBuilder(q.user, q.maxPlies);
    let fetched = 0;
    let streamError = '';
    try {
      const res = await fetch(`/api/import/${q.source}/${encodeURIComponent(q.user)}/stream?${params}`, { signal });
      if (!res.ok) {
        const j = (await res.json().catch(() => ({}))) as { error?: string };
        throw new Error(j.error ?? `HTTP ${res.status}`);
      }
      this.cb.settings[`${q.source}_user`] = q.user;
      api('PUT', `/api/settings/${q.source}_user`, { value: q.user }).catch(() => {});
      const reader = res.body!.pipeThrough(new TextDecoderStream()).getReader();
      let buf = '';
      for (;;) {
        const { value, done } = await reader.read();
        if (done) break;
        buf += value;
        let nl: number;
        while ((nl = buf.indexOf('\n')) >= 0) {
          const line = buf.slice(0, nl).trim();
          buf = buf.slice(nl + 1);
          if (!line) continue;
          const msg = JSON.parse(line) as ImportedGame & { error?: string };
          if (msg.error) {
            streamError = msg.error;
            continue;
          }
          builder.add(msg);
          onProgress(++fetched, q.max);
        }
      }
    } catch (e) {
      // Stopped by the user: keep what was fetched.
      if (!(e instanceof DOMException && e.name === 'AbortError')) throw e;
    }

    const created: number[] = [];
    for (const color of q.colors) {
      const games = builder.games[color];
      if (games === 0) continue;
      const res = await api<{ id: number }>('POST', '/api/player-books', {
        source: q.source,
        username: q.user,
        color,
        games,
        max_plies: q.maxPlies,
        speeds: q.speeds.join(','),
        moves: builder.book(color),
      });
      created.push(res.id);
    }
    if (created.length === 0) throw new Error(streamError || `No game of ${q.user} matched.`);
    await this.load(created[0]);
    const parts = q.colors.filter((c) => builder.games[c]).map((c) => `${builder.games[c]} as ${cap(c)}`);
    return `Built from ${parts.join(' and ')}.${streamError ? ` Stopped early: ${streamError}` : ''}`;
  }
}
