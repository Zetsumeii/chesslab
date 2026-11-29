import '@lichess-org/chessground/assets/chessground.base.css';
import '@lichess-org/chessground/assets/chessground.brown.css';
import '@lichess-org/chessground/assets/chessground.cburnett.css';
import './style.css';

import { Chessground } from '@lichess-org/chessground';
import type { Key } from '@lichess-org/chessground/types';
import type { Role, SquareName } from 'chessops';
import { GLYPHS, type Judgment, type Thresholds, judge, parseThresholds } from './annotate';
import { api } from './api';
import { Game, PROMOTION_ROLES, positionKey } from './game';
import { type GameSource, openGamesDialog } from './gamesdialog';
import { EvalGraph } from './graph';
import { AnalysisPanel } from './panel';
import { metaOf, parseGames, toPgn } from './pgn';
import type { EnginesResponse, EngineView, Eval, GameAnalysis, JobMsg, LimitType, SavedGame } from './protocol';
import { openEngineSettings, setEnabled } from './settings';
import { AnalysisSocket } from './socket';
import { type Color, REP_BRUSHES, lineMoves } from './repertoire';
import { BOOK_BRUSHES } from './playerbook';
import { PlayerPanel } from './playerpanel';
import { RepertoirePanel } from './reppanel';
import type { ReviewMode } from './review';
import { type ReviewOptions, ReviewPanel } from './reviewpanel';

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
  gameInfo: el<HTMLParagraphElement>('game-info'),
  moves: el<HTMLOListElement>('moves'),
  fen: el<HTMLInputElement>('fen'),
  server: el<HTMLParagraphElement>('server'),
  engines: el<HTMLElement>('engines'),
  evalbar: el<HTMLDivElement>('evalbar'),
  analysisOn: el<HTMLInputElement>('analysis-on'),
  graph: el<HTMLDivElement>('graph'),
  repContainer: el<HTMLDivElement>('rep-container'),
  reviewContainer: el<HTMLDivElement>('review-container'),
  modeAnalysis: el<HTMLButtonElement>('mode-analysis'),
  modeRep: el<HTMLButtonElement>('mode-rep'),
  modePlayers: el<HTMLButtonElement>('mode-players'),
  playerContainer: el<HTMLDivElement>('player-container'),
  mainlineBtn: el<HTMLButtonElement>('btn-mainline'),
  jobStart: el<HTMLButtonElement>('job-start'),
  jobCancel: el<HTMLButtonElement>('job-cancel'),
  jobLimitType: el<HTMLSelectElement>('job-limit-type'),
  jobLimitValue: el<HTMLInputElement>('job-limit-value'),
  jobProgress: el<HTMLProgressElement>('job-progress'),
  jobStatus: el<HTMLSpanElement>('job-status'),
  thresholds: {
    inaccuracy: el<HTMLInputElement>('th-inaccuracy'),
    mistake: el<HTMLInputElement>('th-mistake'),
    blunder: el<HTMLInputElement>('th-blunder'),
  },
};

let game = new Game();
/** Id of the game in the database, once saved. */
let gameId: number | undefined;
/** Full-game analysis of the current game: one eval per mainline position. */
let evals: (Eval | undefined)[] = [];
let judgments: (Judgment | undefined)[] = [];
let thresholds: Thresholds = parseThresholds(undefined);
/** App settings; updated in place, as panels keep a reference to it. */
const settings: Record<string, string> = {};

const cg = Chessground(ui.board, {
  movable: { free: false, showDests: true, events: { after: onBoardMove } },
  premovable: { enabled: false },
  highlight: { lastMove: true, check: true },
  animation: { duration: 150 },
  drawable: { enabled: true, visible: true },
});

for (const b of REP_BRUSHES) cg.state.drawable.brushes[b.key] = b;

// Chessground caches the board's position on the page and only refreshes
// it on scroll and window resize. When the layout moves the board
// otherwise, clicks near a square's edge would hit the neighbouring square:
// refresh it before every click or touch (one measurement, negligible).
const refreshBounds = () => cg.state.dom.bounds.clear();
ui.board.addEventListener('mousedown', refreshBounds, { capture: true });
ui.board.addEventListener('touchstart', refreshBounds, { capture: true, passive: true });

const graph = new EvalGraph((position) => {
  if (game.divergence !== -1) game.backToMainline();
  game.goTo(position);
  sync();
});
ui.graph.append(graph.el);

// --- live analysis ------------------------------------------------------------

let analyzeTimer = 0;
/** Engine busy with a full-game analysis (left out of live analysis). */
let jobEngine: string | undefined;

const socket = new AnalysisSocket(
  (msg) => panel.handle(msg),
  onJobMessage,
  (connected) => {
    ui.server.textContent = connected ? 'server: connected' : 'server: disconnected, retrying…';
    if (!connected && jobEngine) endJob('connection lost');
  },
);

/** Called on every position change: clear stale results, then analyze. */
function onPositionChanged(): void {
  clearTimeout(analyzeTimer);
  socket.invalidate(); // drop results for the previous position right away
  const fen = game.fen();
  if (mode === 'review') {
    // No engine hints while being tested.
    panel.reset(fen);
    socket.stop();
    return;
  }
  const ids = engines.filter((e) => e.enabled && e.id !== jobEngine).map((e) => e.id);
  if (!ui.analysisOn.checked || ids.length === 0) {
    panel.reset(fen, jobEngine && ui.analysisOn.checked ? 'Engine busy with the game analysis' : '');
    socket.stop();
    return;
  }
  if (game.outcome()) {
    panel.reset(fen, 'Game over');
    socket.stop();
    return;
  }
  panel.reset(fen);
  analyzeTimer = window.setTimeout(() => socket.analyze(fen, ids), ANALYZE_DEBOUNCE_MS);
}

let engines: EngineView[] = [];

/** Loads engines and settings from the server and rebuilds the panel. */
async function loadEngines(): Promise<void> {
  try {
    const [res, s] = await Promise.all([
      api<EnginesResponse>('GET', '/api/engines'),
      api<Record<string, string>>('GET', '/api/settings'),
    ]);
    engines = res.engines;
    Object.assign(settings, s);
    thresholds = parseThresholds(s.thresholds);
    renderThresholds();
    panel.setEngines(engines, res.num_cpu, s.main_engine);
    repPanel.renderOpponents();
    syncJobLimit();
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
      settings.main_engine = id;
      api('PUT', '/api/settings/main_engine', { value: id }).catch(() => {});
      syncJobLimit();
    },
  },
);

// --- full-game analysis -------------------------------------------------------

/** Prefills the job limit from the main engine's settings. */
function syncJobLimit(): void {
  const e = panel.mainEngine ? engineById(panel.mainEngine) : undefined;
  if (!e || jobEngine) return;
  if (e.limit_type === 'infinite') {
    ui.jobLimitType.value = 'depth';
    ui.jobLimitValue.value = '18';
  } else {
    ui.jobLimitType.value = e.limit_type;
    ui.jobLimitValue.value = String(e.limit_value);
  }
  ui.jobStart.title = `Analyze every position of the game with ${e.name}`;
}

/** Saves the current game (if not yet saved) and returns its id. */
async function ensureSaved(source?: GameSource): Promise<number> {
  if (gameId !== undefined) return gameId;
  const pgn = source?.pgn || toPgn(game);
  const body = { ...metaOf(game.headers), source: source?.source ?? 'pgn', source_id: source?.source_id ?? '', pgn };
  if (source?.url) body.url = source.url;
  const { id } = await api<{ id: number }>('POST', '/api/games', body);
  gameId = id;
  // The saved game is now fixed: new moves start a side line instead of
  // changing a game whose PGN and analysis are stored.
  game.fixed = true;
  return id;
}

async function startJob(): Promise<void> {
  const engine = panel.mainEngine;
  if (!engine || game.mainline.length === 0 || jobEngine) return;
  const value = Number(ui.jobLimitValue.value);
  if (!(value > 0)) {
    ui.jobStatus.textContent = 'Invalid limit.';
    return;
  }
  let id: number;
  try {
    id = await ensureSaved();
  } catch (e) {
    ui.jobStatus.textContent = `Could not save the game: ${e instanceof Error ? e.message : String(e)}`;
    return;
  }
  const fens = game.mainlineFens();
  const ok = socket.analyzeGame({ engine, limit: { type: ui.jobLimitType.value as LimitType, value }, fens, game_id: id });
  if (!ok) {
    ui.jobStatus.textContent = 'Not connected to the server.';
    return;
  }
  jobEngine = engine;
  evals = new Array<Eval | undefined>(fens.length);
  updateAnnotations();
  ui.jobProgress.max = fens.length;
  ui.jobProgress.value = 0;
  ui.jobProgress.hidden = ui.jobCancel.hidden = false;
  ui.jobStart.disabled = true;
  ui.jobStatus.textContent = `${engineById(engine)?.name ?? engine}…`;
  onPositionChanged(); // live analysis continues with the other engines
}

let graphFrame = 0;

function onJobMessage(msg: JobMsg): void {
  if (msg.type === 'job_progress') {
    evals[msg.index] = msg;
    ui.jobProgress.value = msg.index + 1;
    if (!graphFrame) {
      graphFrame = requestAnimationFrame(() => {
        graphFrame = 0;
        updateAnnotations();
      });
    }
    return;
  }
  endJob(msg.status === 'done' ? '' : msg.status === 'cancelled' ? 'Cancelled.' : `Error: ${msg.message ?? 'unknown'}`);
}

function endJob(status: string): void {
  jobEngine = undefined;
  ui.jobProgress.hidden = ui.jobCancel.hidden = true;
  ui.jobStart.disabled = false;
  ui.jobStatus.textContent = status;
  updateAnnotations();
  onPositionChanged();
}

/** Recomputes judgments from evals and refreshes the graph and move list. */
function updateAnnotations(): void {
  const whiteFirst = game.startFen.split(' ')[1] === 'w';
  const scores = evals.map((e) => e?.score);
  judgments = judge(scores, whiteFirst, thresholds);
  const has = evals.some((e) => e !== undefined);
  ui.graph.hidden = !has;
  if (has) {
    graph.update(scores, judgments, game.mainline.length + 1);
    graph.setCursor(game.divergence === -1 ? game.ply : game.divergence);
  }
  renderMoves(true);
}

function renderThresholds(): void {
  for (const k of ['inaccuracy', 'mistake', 'blunder'] as const) ui.thresholds[k].value = String(thresholds[k]);
}

function onThresholdsChanged(): void {
  const t = parseThresholds(
    JSON.stringify({
      inaccuracy: Number(ui.thresholds.inaccuracy.value),
      mistake: Number(ui.thresholds.mistake.value),
      blunder: Number(ui.thresholds.blunder.value),
    }),
  );
  thresholds = t;
  api('PUT', '/api/settings/thresholds', { value: JSON.stringify(t) }).catch(() => {});
  updateAnnotations();
}

// --- loading games ------------------------------------------------------------

function setGame(g: Game, id?: number, analysis?: GameAnalysis): void {
  if (jobEngine) {
    socket.cancelJob();
    endJob('');
  }
  game = g;
  gameId = id;
  const positions = g.mainline.length + 1;
  evals = analysis && analysis.evals.length === positions ? analysis.evals : [];
  ui.jobStatus.textContent = evals.length ? `Analyzed with ${engineById(analysis!.engine)?.name ?? analysis!.engine} (${analysis!.limit.type} ${analysis!.limit.value})` : '';
  renderGameInfo();
  updateAnnotations();
  sync();
}

async function openSaved(id: number): Promise<void> {
  try {
    const saved = await api<SavedGame>('GET', `/api/games/${id}`);
    const [loaded] = parseGames(saved.pgn ?? '');
    if (!loaded) throw new Error('no game in the saved PGN');
    let analysis: GameAnalysis | undefined;
    try {
      analysis = saved.analysis ? (JSON.parse(saved.analysis) as GameAnalysis) : undefined;
    } catch {
      analysis = undefined;
    }
    setGame(loaded.game, id, analysis);
    if (loaded.error) ui.status.textContent = loaded.error;
  } catch (e) {
    ui.status.textContent = `Could not open the game: ${e instanceof Error ? e.message : String(e)}`;
  }
}

function openGame(g: Game, source: GameSource): void {
  setGame(g);
  // Keep a copy, so it shows up in "Saved games".
  ensureSaved(source).catch((e: unknown) => {
    ui.status.textContent = `Could not save the game: ${e instanceof Error ? e.message : String(e)}`;
  });
}

function renderGameInfo(): void {
  if (game.headers.size === 0) {
    ui.gameInfo.hidden = true;
    return;
  }
  const m = metaOf(game.headers);
  const p = (name: string, elo?: number) => `${name || '?'}${elo ? ` (${elo})` : ''}`;
  ui.gameInfo.replaceChildren(`${p(m.white, m.white_elo)} – ${p(m.black, m.black_elo)} · ${m.result}${m.date ? ` · ${m.date}` : ''}`);
  if (m.url) {
    const a = document.createElement('a');
    a.href = m.url;
    a.target = '_blank';
    a.rel = 'noopener noreferrer';
    a.textContent = '↗';
    a.title = 'Open on the website';
    ui.gameInfo.append(' ', a);
  }
  ui.gameInfo.hidden = false;
}

// --- board and navigation -----------------------------------------------------

function onBoardMove(orig: Key, dest: Key): void {
  const from = orig as SquareName;
  const to = dest as SquareName;
  if (game.isPromotion(from, to)) {
    askPromotion(from, to);
    return;
  }
  playMove(from, to);
}

/** Plays a move on the board (and records it in repertoire edit mode). */
function playMove(from: SquareName, to: SquareName, role?: Role): void {
  if (mode === 'review') {
    reviewPanel.onMove(from, to, role);
    return;
  }
  const before = game.fen();
  const ply = game.play(from, to, role);
  if (ply && mode === 'rep') repPanel.played(before, ply);
  sync();
}

const PROMOTION_CHARS: Record<string, Role> = { q: 'queen', r: 'rook', b: 'bishop', n: 'knight' };

function playUci(uci: string): void {
  cancelPromotion();
  const role = PROMOTION_CHARS[uci[4] ?? ''];
  playMove(uci.slice(0, 2) as SquareName, uci.slice(2, 4) as SquareName, role);
}

/** Pushes the game state to the board and the side panel. */
function sync(): void {
  const turn = game.turn();
  const last = game.plies[game.ply - 1];
  const over = game.outcome() !== undefined;
  cg.set({
    fen: game.fen(),
    turnColor: turn,
    check: game.isCheck() ? turn : false,
    lastMove: last ? [last.from, last.to] : undefined,
    movable: { color: over ? undefined : turn, dests: over ? new Map() : game.dests() },
  });
  renderStatus();
  renderMoves(false);
  if (mode === 'rep') repPanel.setPosition(game.fen());
  else if (mode === 'players') playerPanel.setPosition(game.fen());
  if (!ui.graph.hidden) graph.setCursor(game.divergence === -1 ? game.ply : game.divergence);
  if (document.activeElement !== ui.fen) ui.fen.value = game.fen();
  ui.jobStart.disabled = jobEngine !== undefined || game.mainline.length === 0;
  onPositionChanged();
}

function renderStatus(): void {
  const outcome = game.outcome();
  if (!outcome) {
    ui.status.textContent = `${game.turn()} to move${game.isCheck() ? ' (check)' : ''}`;
  } else if (outcome.kind === 'checkmate') {
    ui.status.textContent = `Checkmate, ${outcome.winner} wins`;
  } else {
    ui.status.textContent = outcome.kind === 'stalemate' ? 'Stalemate' : 'Draw';
  }
}

let renderedLine: readonly unknown[] | undefined;
let moveSpans: HTMLSpanElement[] = [];

/**
 * Renders the current line. The list is rebuilt only when the line or the
 * annotations change; navigation just moves the highlight.
 */
function renderMoves(force: boolean): void {
  const line = game.plies;
  if (force || line !== renderedLine) {
    renderedLine = line;
    const div = game.divergence;
    const [, turn, , , , full] = game.startFen.split(' ');
    let n = Number(full) || 1;
    let white = turn === 'w';
    const frag = document.createDocumentFragment();
    let li: HTMLLIElement | undefined;
    moveSpans = line.map((ply, i) => {
      if (white || !li) {
        li = document.createElement('li');
        li.value = n;
        if (!white) li.append('… ');
        frag.append(li);
      }
      const span = document.createElement('span');
      span.className = 'move';
      const j = div === -1 || i < div ? judgments[i] : undefined;
      span.textContent = j ? `${ply.san}${GLYPHS[j]}` : ply.san;
      if (j) span.classList.add(j);
      if (div !== -1 && i >= div) span.classList.add('side');
      const best = div === -1 || i < div ? evals[i]?.best : undefined;
      if (j && best && best !== ply.uci) span.title = `Best: ${best}`;
      span.addEventListener('click', () => {
        game.goTo(i + 1);
        sync();
      });
      li.append(span, ' ');
      if (!white) n++;
      white = !white;
      return span;
    });
    ui.moves.replaceChildren(frag);
    ui.mainlineBtn.hidden = div === -1;
  }
  for (const [i, s] of moveSpans.entries()) s.classList.toggle('current', i === game.ply - 1);
  moveSpans[game.ply - 1]?.scrollIntoView({ block: 'nearest' });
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
      playMove(from, to, role);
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

function navigate(to: number): void {
  cancelPromotion();
  if (to === game.ply) return;
  game.goTo(to);
  sync();
}

function takeBack(): void {
  cancelPromotion();
  if (game.takeBack()) sync();
}

function newGame(fen?: string): void {
  cancelPromotion();
  let g: Game;
  try {
    g = new Game(fen);
  } catch (e) {
    ui.status.textContent = e instanceof Error ? e.message : String(e);
    return;
  }
  setGame(g);
}

function flip(): void {
  setOrientation(cg.state.orientation === 'white' ? 'black' : 'white');
}

function setOrientation(color: Color): void {
  if (cg.state.orientation !== color) cg.toggleOrientation();
  ui.evalbar.classList.toggle('flipped', color === 'black');
}

// --- modes: analysis / repertoire ---------------------------------------------

type Mode = 'analysis' | 'rep' | 'review' | 'players';
let mode: Mode = 'analysis';
/** The other mode's board state, restored when switching back. */
/** Each tab's board state, restored when switching back to it. */
const parked = new Map<Mode, { game: Game; gameId: number | undefined; evals: (Eval | undefined)[]; orientation: Color }>();
let repLoaded = false;
let playersLoaded = false;

// --- player books (created before the repertoire panel, which lists them) ---

for (const b of BOOK_BRUSHES) cg.state.drawable.brushes[b.key] = b;

const playerPanel = new PlayerPanel({
  onPlay: playUci,
  onShapes: (shapes) => panel.setExtraShapes(shapes),
  onOpen(color) {
    // Study the player's book from their side: flipped for Black.
    setOrientation(color);
    setGame(new Game());
  },
  settings,
});
ui.playerContainer.append(playerPanel.el);

const repPanel = new RepertoirePanel({
  onPlay: playUci,
  onShapes: (shapes) => panel.setExtraShapes(shapes),
  onOpen(color) {
    setOrientation(color);
    setGame(new Game());
  },
  currentLine: () => lineMoves(game.startFen, game.plies.slice(0, game.ply)),
  remember(id) {
    settings.repertoire = String(id);
    api('PUT', '/api/settings/repertoire', { value: String(id) }).catch(() => {});
  },
  onReview: startReview,
  // Engines, and the books of players who have the other color.
  opponents: (color) => [
    ...engines.filter((e) => e.enabled).map((e) => ({ id: `engine:${e.id}`, name: e.name })),
    ...playerPanel.bookList.filter((b) => b.color !== color).map((b) => ({ id: `book:${b.id}`, name: `${b.username} (${b.source === 'lichess' ? 'Lichess' : 'Chess.com'})` })),
  ],
});
ui.repContainer.append(repPanel.el);

// --- review -------------------------------------------------------------------

/** The repertoire board, restored after a review. */
let beforeReview: Game | undefined;

const reviewPanel = new ReviewPanel({
  showGame(g, animate) {
    game = g;
    if (animate) {
      sync();
    } else {
      cg.set({ animation: { enabled: false } });
      sync();
      cg.set({ animation: { enabled: true } });
    }
  },
  setShapes: (shapes) => panel.setExtraShapes(shapes),
  record(positionKey, correct, uci) {
    const book = repPanel.currentBook;
    if (!book) return;
    api('POST', `/api/repertoires/${book.rep.id}/reviews`, { position_key: positionKey, correct, uci }).catch((e: unknown) => {
      ui.status.textContent = `Could not save the review: ${e instanceof Error ? e.message : String(e)}`;
    });
  },
  exit: exitReview,
});
ui.reviewContainer.append(reviewPanel.el);



function startReview(rmode: ReviewMode, fromHere: boolean, opponentId?: string): void {
  const book = repPanel.currentBook;
  if (!book || mode !== 'rep') return;
  cancelPromotion();
  const root = fromHere ? positionKey(game.fen()) : undefined;
  beforeReview = game;
  mode = 'review';
  document.body.classList.add('reviewing');
  ui.repContainer.hidden = true;
  ui.reviewContainer.hidden = false;
  setOrientation(book.rep.color);
  const [kind, id] = (opponentId ?? '').split(':');
  let opponent: ReviewOptions['opponent'];
  if (kind === 'engine') {
    const e = engines.find((x) => x.id === id);
    if (e) opponent = { kind: 'engine', id: e.id, name: e.name };
  } else if (kind === 'book') {
    const b = playerPanel.bookList.find((x) => String(x.id) === id);
    if (b) opponent = { kind: 'book', id: String(b.id), name: b.username, book: b };
  }
  reviewPanel.start(book, rmode, root, { schedule: repPanel.schedule, ...(opponent ? { opponent } : {}) });
}

function exitReview(): void {
  if (mode !== 'review') return;
  mode = 'rep';
  document.body.classList.remove('reviewing');
  ui.reviewContainer.hidden = true;
  ui.repContainer.hidden = false;
  panel.setExtraShapes([]);
  game = beforeReview ?? new Game();
  sync();
  void repPanel.refreshStats();
}

function setMode(next: Mode): void {
  if (mode === 'review') reviewPanel.stop(); // back to 'rep'
  if (next === mode) return;
  cancelPromotion();
  if (jobEngine) {
    socket.cancelJob();
    endJob('Cancelled.');
  }
  parked.set(mode, { game, gameId, evals, orientation: cg.state.orientation });
  mode = next;
  const restore = parked.get(next);
  ui.modeAnalysis.classList.toggle('active', mode === 'analysis');
  ui.modeRep.classList.toggle('active', mode === 'rep');
  ui.modePlayers.classList.toggle('active', mode === 'players');
  for (const e of document.querySelectorAll<HTMLElement>('.analysis-only')) e.hidden = mode !== 'analysis';
  ui.repContainer.hidden = mode !== 'rep';
  ui.playerContainer.hidden = mode !== 'players';
  panel.setExtraShapes([]); // the tab's panel redraws its own arrows

  game = restore?.game ?? new Game();
  gameId = restore?.gameId;
  evals = restore?.evals ?? [];
  if (restore) setOrientation(restore.orientation);
  renderGameInfo();
  updateAnnotations();
  sync();
  if (mode === 'rep') {
    if (!repLoaded) {
      repLoaded = true;
      void repPanel.load(Number(settings.repertoire) || undefined);
    } else {
      repPanel.setPosition(game.fen()); // redraw its arrows
    }
  }
  if (mode === 'players') {
    if (!playersLoaded) {
      playersLoaded = true;
      void playerPanel.load();
    } else {
      playerPanel.setPosition(game.fen());
    }
  }
}

function showGamesDialog(): void {
  openGamesDialog({ onGame: openGame, onSaved: (id) => void openSaved(id) }, settings);
}

ui.promotion.addEventListener('click', cancelPromotion);
el('btn-open').addEventListener('click', showGamesDialog);
el('btn-new').addEventListener('click', () => newGame());
el('btn-flip').addEventListener('click', flip);
ui.modeAnalysis.addEventListener('click', () => setMode('analysis'));
ui.modeRep.addEventListener('click', () => setMode('rep'));
ui.modePlayers.addEventListener('click', () => setMode('players'));
el('btn-takeback').addEventListener('click', takeBack);
el('nav-first').addEventListener('click', () => navigate(0));
el('nav-prev').addEventListener('click', () => navigate(game.ply - 1));
el('nav-next').addEventListener('click', () => navigate(game.ply + 1));
el('nav-last').addEventListener('click', () => navigate(game.plies.length));
ui.mainlineBtn.addEventListener('click', () => {
  game.backToMainline();
  sync();
});
ui.jobStart.addEventListener('click', () => void startJob());
ui.jobCancel.addEventListener('click', () => {
  socket.cancelJob();
  endJob('Cancelled.');
});
for (const input of Object.values(ui.thresholds)) input.addEventListener('change', onThresholdsChanged);
ui.analysisOn.addEventListener('change', onPositionChanged);
ui.fen.addEventListener('keydown', (e) => {
  if (e.key === 'Enter') {
    newGame(ui.fen.value);
    ui.fen.blur();
  }
});

document.addEventListener('keydown', (e) => {
  const t = e.target;
  if (t instanceof HTMLInputElement || t instanceof HTMLTextAreaElement || t instanceof HTMLSelectElement) return;
  if (e.ctrlKey || e.metaKey || e.altKey || document.querySelector('dialog[open]')) return;
  if (mode === 'review') {
    // While reviewing, navigation would give the answers away.
    if (e.key === 'Escape') reviewPanel.stop();
    else if (e.key === 'f') flip();
    else if (e.key === 'h') reviewPanel.reveal();
    else if (e.key === 'r') setMode('analysis');
    else return;
    e.preventDefault();
    return;
  }
  let handled = true;
  switch (e.key) {
    case 'ArrowLeft':
      navigate(game.ply - 1);
      break;
    case 'ArrowRight':
      navigate(game.ply + 1);
      break;
    case 'ArrowUp':
    case 'Home':
      navigate(0);
      break;
    case 'ArrowDown':
    case 'End':
      navigate(game.plies.length);
      break;
    case 'Backspace':
      takeBack();
      break;
    case 'Escape':
      cancelPromotion();
      break;
    case 'f':
      flip();
      break;
    case 'o':
      if (mode === 'analysis') showGamesDialog();
      break;
    case 'r':
      setMode(mode === 'rep' ? 'analysis' : 'rep');
      break;
    case 'p':
      setMode(mode === 'players' ? 'analysis' : 'players');
      break;
    case 'a':
      ui.analysisOn.checked = !ui.analysisOn.checked;
      onPositionChanged();
      break;
    default:
      if (/^[1-9]$/.test(e.key)) {
        const engine = engines[Number(e.key) - 1];
        if (engine) toggleEngine(engine.id, !engine.enabled);
      } else {
        handled = false;
      }
  }
  if (handled) e.preventDefault();
});

sync();
void loadEngines();
