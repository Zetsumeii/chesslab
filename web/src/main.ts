import '@lichess-org/chessground/assets/chessground.base.css';
import '@lichess-org/chessground/assets/chessground.brown.css';
import '@lichess-org/chessground/assets/chessground.cburnett.css';
import './style.css';

import { Chessground } from '@lichess-org/chessground';
import type { Key } from '@lichess-org/chessground/types';
import type { Role, SquareName } from 'chessops';
import { Game, PROMOTION_ROLES } from './game';
import { api } from './api';
import { AnalysisPanel } from './panel';
import type { EnginesResponse, EngineView } from './protocol';
import { openEngineSettings, setEnabled } from './settings';
import { AnalysisSocket } from './socket';

/** Delay before analyzing a position, so fast navigation doesn't spam engines. */
const ANALYZE_DEBOUNCE_MS = 100;

function el<T extends HTMLElement>(id: string): T {
  const e = document.getElementById(id);
  if (!e) throw new Error(`missing #${id}`);
  return e as T;
}

const ui = {
  board: el<HTMLDivElement>('board'),
  promotion: el<HTMLDivElement>('promotion'),
  status: el<HTMLParagraphElement>('status'),
  moves: el<HTMLOListElement>('moves'),
  fen: el<HTMLInputElement>('fen'),
  server: el<HTMLParagraphElement>('server'),
  engines: el<HTMLElement>('engines'),
  evalbar: el<HTMLDivElement>('evalbar'),
  analysisOn: el<HTMLInputElement>('analysis-on'),
};

let game = new Game();

const cg = Chessground(ui.board, {
  movable: { free: false, showDests: true, events: { after: onBoardMove } },
  premovable: { enabled: false },
  highlight: { lastMove: true, check: true },
  animation: { duration: 150 },
  drawable: { enabled: true, visible: true },
});

// --- analysis ---------------------------------------------------------------

let analyzeTimer = 0;

const socket = new AnalysisSocket(
  (msg) => panel.handle(msg),
  (connected) => {
    ui.server.textContent = connected ? 'server: connected' : 'server: disconnected, retrying…';
  },
);

/** Called on every position change: clear stale results, then analyze. */
function onPositionChanged(): void {
  clearTimeout(analyzeTimer);
  socket.invalidate(); // drop results for the previous position right away
  const fen = game.fen();
  if (!ui.analysisOn.checked || !panel.hasEngines) {
    panel.reset(fen);
    socket.stop();
    return;
  }
  if (game.outcome()) {
    panel.reset(fen, 'Game over');
    socket.stop();
    return;
  }
  panel.reset(fen);
  analyzeTimer = window.setTimeout(() => socket.analyze(fen), ANALYZE_DEBOUNCE_MS);
}

let engines: EngineView[] = [];

/** Loads engines and settings from the server and rebuilds the panel. */
async function loadEngines(): Promise<void> {
  try {
    const [res, settings] = await Promise.all([
      api<EnginesResponse>('GET', '/api/engines'),
      api<Record<string, string>>('GET', '/api/settings'),
    ]);
    engines = res.engines;
    panel.setEngines(engines, res.num_cpu, settings.main_engine);
  } catch (e) {
    ui.status.textContent = `Could not load engines: ${e instanceof Error ? e.message : String(e)}`;
  }
  onPositionChanged();
}

function engineById(id: string): EngineView | undefined {
  return engines.find((e) => e.id === id);
}

/** Turns an engine on or off (persisted), then reloads the panel. */
function toggleEngine(id: string, on: boolean): void {
  const e = engineById(id);
  if (!e) return;
  setEnabled(e, on)
    .catch((err: unknown) => {
      ui.status.textContent = `Could not update ${e.name}: ${err instanceof Error ? err.message : String(err)}`;
    })
    .finally(() => void loadEngines());
}

const panel = new AnalysisPanel(
  cg,
  ui.engines,
  { fill: ui.evalbar.querySelector<HTMLElement>('.evalbar-fill')!, label: ui.evalbar.querySelector<HTMLElement>('.evalbar-label')! },
  {
    onToggle: toggleEngine,
    onSettings(id) {
      const e = engineById(id);
      if (e) openEngineSettings(e, () => void loadEngines());
    },
    onMainChange(id) {
      api('PUT', '/api/settings/main_engine', { value: id }).catch(() => {});
    },
  },
);

// --- board and game ---------------------------------------------------------

function onBoardMove(orig: Key, dest: Key): void {
  const from = orig as SquareName;
  const to = dest as SquareName;
  if (game.isPromotion(from, to)) {
    askPromotion(from, to);
    return;
  }
  game.play(from, to);
  sync();
}

/** Pushes the game state to the board and the side panel. */
function sync(): void {
  const turn = game.turn();
  const last = game.plies.at(-1);
  const over = game.outcome() !== undefined;
  cg.set({
    fen: game.fen(),
    turnColor: turn,
    check: game.isCheck() ? turn : false,
    lastMove: last ? [last.from, last.to] : undefined,
    movable: { color: over ? undefined : turn, dests: over ? new Map() : game.dests() },
  });
  renderSide();
  onPositionChanged();
}

function renderSide(): void {
  const outcome = game.outcome();
  if (!outcome) {
    ui.status.textContent = `${game.turn()} to move${game.isCheck() ? ' (check)' : ''}`;
  } else if (outcome.kind === 'checkmate') {
    ui.status.textContent = `Checkmate, ${outcome.winner} wins`;
  } else {
    ui.status.textContent = outcome.kind === 'stalemate' ? 'Stalemate' : 'Draw';
  }

  // Group plies into numbered full moves, honoring the start position's
  // move number and side to move.
  const frag = document.createDocumentFragment();
  let li: HTMLLIElement | undefined;
  for (const [i, ply] of game.plies.entries()) {
    const whiteMoved = ply.fen.split(' ')[1] === 'b';
    if (whiteMoved || !li) {
      li = document.createElement('li');
      li.value = Number(ply.fen.split(' ')[5]) - (whiteMoved ? 0 : 1);
      if (!whiteMoved) li.append('… ');
      frag.append(li);
    }
    const span = document.createElement('span');
    span.textContent = ply.san;
    if (i === game.plies.length - 1) span.className = 'current';
    li.append(span, ' ');
  }
  ui.moves.replaceChildren(frag);
  ui.moves.lastElementChild?.scrollIntoView({ block: 'nearest' });

  if (document.activeElement !== ui.fen) ui.fen.value = game.fen();
}

const PROMOTION_GLYPHS: Record<Role, string> = {
  queen: '♛',
  rook: '♜',
  bishop: '♝',
  knight: '♞',
  pawn: '',
  king: '',
};

function askPromotion(from: SquareName, to: SquareName): void {
  const buttons = PROMOTION_ROLES.map((role) => {
    const b = document.createElement('button');
    b.textContent = PROMOTION_GLYPHS[role];
    b.title = role;
    b.addEventListener('click', (e) => {
      e.stopPropagation();
      closePromotion();
      game.play(from, to, role);
      sync();
    });
    return b;
  });
  ui.promotion.replaceChildren(...buttons);
  ui.promotion.hidden = false;
  buttons[0]?.focus();
}

function closePromotion(): void {
  ui.promotion.hidden = true;
  ui.promotion.replaceChildren();
}

/** Cancelling puts the pawn back. */
function cancelPromotion(): void {
  if (ui.promotion.hidden) return;
  closePromotion();
  sync();
}

function undo(): void {
  cancelPromotion();
  if (game.undo()) sync();
}

function reset(fen?: string): void {
  cancelPromotion();
  try {
    game = new Game(fen);
  } catch (e) {
    ui.status.textContent = e instanceof Error ? e.message : String(e);
    return;
  }
  sync();
}

function flip(): void {
  cg.toggleOrientation();
  ui.evalbar.classList.toggle('flipped', cg.state.orientation === 'black');
}

ui.promotion.addEventListener('click', cancelPromotion);
el('btn-undo').addEventListener('click', undo);
el('btn-flip').addEventListener('click', flip);
el('btn-reset').addEventListener('click', () => reset());
ui.analysisOn.addEventListener('change', onPositionChanged);
ui.fen.addEventListener('keydown', (e) => {
  if (e.key === 'Enter') {
    reset(ui.fen.value);
    ui.fen.blur();
  }
});

document.addEventListener('keydown', (e) => {
  if (e.target instanceof HTMLInputElement || e.ctrlKey || e.metaKey || e.altKey) return;
  if (e.key === 'Escape') cancelPromotion();
  else if (e.key === 'Backspace') undo();
  else if (e.key === 'f') flip();
  else if (e.key === 'a') {
    ui.analysisOn.checked = !ui.analysisOn.checked;
    onPositionChanged();
  } else if (/^[1-9]$/.test(e.key)) {
    const engine = engines[Number(e.key) - 1];
    if (engine) toggleEngine(engine.id, !engine.enabled);
  }
});

sync();
void loadEngines();
