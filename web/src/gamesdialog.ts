import { api } from './api';
import type { Game } from './game';
import { type LoadedGame, parseGames } from './pgn';
import type { ImportedGame, SavedGame } from './protocol';

/** Where a loaded game comes from (saved alongside it). */
export interface GameSource {
  source: 'pgn' | 'lichess' | 'chesscom';
  source_id?: string;
  pgn: string;
  url?: string;
}

export interface GamesDialogCallbacks {
  /** A game was picked (pasted, fetched). */
  onGame(game: Game, source: GameSource): void;
  /** A saved game was picked. */
  onSaved(id: number): void;
}

type Tab = 'pgn' | 'lichess' | 'chesscom' | 'saved';

function el<K extends keyof HTMLElementTagNameMap>(tag: K, props: Record<string, unknown> = {}, ...children: (Node | string)[]): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  Object.assign(e, props);
  e.append(...children);
  return e;
}

const players = (g: { white: string; black: string; white_elo?: number; black_elo?: number }) =>
  `${g.white || '?'}${g.white_elo ? ` (${g.white_elo})` : ''} – ${g.black || '?'}${g.black_elo ? ` (${g.black_elo})` : ''}`;

/** Opens the dialog to load a game. */
export function openGamesDialog(cb: GamesDialogCallbacks, settings: Record<string, string>, initial: Tab = 'pgn'): void {
  const dialog = el('dialog', { className: 'settings games' });
  const tabs = el('div', { className: 'tabs' });
  const body = el('div', { className: 'tab-body' });
  const message = el('p', { className: 'error' });
  const close = el('button', { type: 'button', textContent: 'Close' });
  close.addEventListener('click', () => dialog.close());
  dialog.append(el('h2', { textContent: 'Open a game' }), tabs, body, message, el('div', { className: 'buttons' }, close));
  document.body.append(dialog);
  dialog.addEventListener('close', () => dialog.remove());

  const pick = (loaded: LoadedGame, source: GameSource) => {
    if (loaded.error && loaded.game.mainline.length === 0) {
      message.textContent = loaded.error;
      return;
    }
    dialog.close();
    cb.onGame(loaded.game, source);
  };

  const fail = (e: unknown) => {
    message.textContent = e instanceof Error ? e.message : String(e);
  };

  const renderers: Record<Tab, () => void> = {
    pgn() {
      const text = el('textarea', { rows: 12, spellcheck: false, placeholder: 'Paste a PGN (one or more games)' });
      const file = el('input', { type: 'file', accept: '.pgn,text/plain' });
      const load = el('button', { type: 'button', textContent: 'Load' });
      const list = el('ol', { className: 'game-list' });
      const show = (pgn: string) => {
        const games = parseGames(pgn);
        if (games.length === 0) {
          message.textContent = 'No game found in this PGN.';
        } else if (games.length === 1) {
          pick(games[0]!, { source: 'pgn', pgn });
        } else {
          // Several games: let the user choose. The chosen game is saved on
          // its own (re-serialized), not with the whole text.
          list.replaceChildren(
            ...games.map((g, i) => {
              const h = g.game.headers;
              const row = el('li', { className: 'game-row', tabIndex: 0 }, `${i + 1}. ${players({ white: h.get('White') ?? '', black: h.get('Black') ?? '' })} · ${h.get('Result') ?? '*'}${g.error ? ` · ${g.error}` : ''}`);
              row.addEventListener('click', () => pick(g, { source: 'pgn', pgn: '' }));
              return row;
            }),
          );
        }
      };
      load.addEventListener('click', () => show(text.value));
      file.addEventListener('change', () => {
        const f = file.files?.[0];
        if (f) f.text().then(show, fail);
      });
      body.replaceChildren(text, el('div', { className: 'row' }, file, load), list);
      text.focus();
    },
    lichess: () => renderSite('lichess', 'Lichess username'),
    chesscom: () => renderSite('chesscom', 'Chess.com username'),
    saved() {
      const list = el('ol', { className: 'game-list' }, el('li', { className: 'muted', textContent: 'Loading…' }));
      body.replaceChildren(list);
      api<SavedGame[]>('GET', '/api/games')
        .then((games) => {
          if (games.length === 0) {
            list.replaceChildren(el('li', { className: 'muted', textContent: 'No saved game yet. Games you open or analyze are saved here.' }));
            return;
          }
          list.replaceChildren(
            ...games.map((g) => {
              const del = el('button', { type: 'button', className: 'icon', textContent: '✕', title: 'Delete' });
              const row = el(
                'li',
                { className: 'game-row', tabIndex: 0 },
                el('span', { className: 'muted', textContent: `${g.date || '?'} · ${g.source}` }),
                ` ${players(g)} · ${g.result}${g.analyzed ? ' · ✓ analyzed' : ''} `,
                del,
              );
              row.addEventListener('click', () => {
                dialog.close();
                cb.onSaved(g.id);
              });
              del.addEventListener('click', (e) => {
                e.stopPropagation();
                api('DELETE', `/api/games/${g.id}`).then(() => row.remove(), fail);
              });
              return row;
            }),
          );
        })
        .catch(fail);
    },
  };

  function renderSite(site: 'lichess' | 'chesscom', label: string): void {
    const key = `${site}_user`;
    const user = el('input', { type: 'text', value: settings[key] ?? '', placeholder: label, spellcheck: false });
    const fetchBtn = el('button', { type: 'submit', textContent: 'Fetch recent games' });
    const form = el('form', { className: 'row' }, user, fetchBtn);
    const list = el('ol', { className: 'game-list' });
    form.addEventListener('submit', (e) => {
      e.preventDefault();
      const name = user.value.trim();
      if (!name) return;
      message.textContent = '';
      fetchBtn.disabled = true;
      list.replaceChildren(el('li', { className: 'muted', textContent: 'Fetching…' }));
      settings[key] = name;
      api('PUT', `/api/settings/${key}`, { value: name }).catch(() => {});
      api<ImportedGame[]>('GET', `/api/import/${site}/${encodeURIComponent(name)}?max=30`)
        .then((games) => {
          if (games.length === 0) {
            list.replaceChildren(el('li', { className: 'muted', textContent: 'No standard game found.' }));
            return;
          }
          list.replaceChildren(
            ...games.map((g) => {
              const row = el(
                'li',
                { className: 'game-row', tabIndex: 0 },
                el('span', { className: 'muted', textContent: `${g.date} · ${g.speed}` }),
                ` ${players(g)} · ${g.result}`,
              );
              row.addEventListener('click', () => {
                const [loaded] = parseGames(g.pgn);
                if (!loaded) {
                  message.textContent = 'Could not read this game.';
                  return;
                }
                pick(loaded, { source: site, source_id: g.id, pgn: g.pgn, url: g.url });
              });
              return row;
            }),
          );
        })
        .catch((e: unknown) => {
          list.replaceChildren();
          fail(e);
        })
        .finally(() => {
          fetchBtn.disabled = false;
        });
    });
    body.replaceChildren(form, list);
    user.focus();
  }

  const labels: [Tab, string][] = [
    ['pgn', 'Paste PGN'],
    ['lichess', 'Lichess'],
    ['chesscom', 'Chess.com'],
    ['saved', 'Saved games'],
  ];
  const select = (tab: Tab) => {
    message.textContent = '';
    for (const b of tabs.children) b.classList.toggle('active', (b as HTMLElement).dataset.tab === tab);
    renderers[tab]();
  };
  for (const [tab, label] of labels) {
    const b = el('button', { type: 'button', textContent: label });
    b.dataset.tab = tab;
    b.addEventListener('click', () => select(tab));
    tabs.append(b);
  }
  dialog.showModal();
  select(initial);
}
