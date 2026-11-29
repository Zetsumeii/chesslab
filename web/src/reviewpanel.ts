import type { DrawShape } from '@lichess-org/chessground/draw';
import type { Key } from '@lichess-org/chessground/types';
import type { Role, SquareName } from 'chessops';
import { api } from './api';
import { describeUci } from './format';
import { Game, positionKey } from './game';
import { annotation } from './nags';
import { type BookMove, type PlayerBookMeta, PlayerBookView, bookWeights } from './playerbook';
import type { MoveProb } from './protocol';
import { type RepMove, type RepertoireBook, keyToFen } from './repertoire';
import { type Card, type ReviewMode, ReviewSession, type Schedule } from './review';

export interface ReviewOptions {
  /** FSRS schedule per position (due mode). */
  schedule?: ReadonlyMap<string, Schedule>;
  /**
   * Who the opponent plays like in lines mode: an engine's move odds
   * (e.g. Maia), or how often a player played each reply (player book).
   */
  opponent?: { kind: 'engine'; id: string; name: string } | { kind: 'book'; id: string; name: string; book: PlayerBookMeta };
}

/** Floor weight (%) for prepared replies the engine finds unlikely. */
const MIN_REPLY_WEIGHT = 0.5;

const MODE_TITLES: Record<ReviewMode, string> = {
  positions: 'random positions',
  lines: 'each line once',
  due: 'due today',
};

export interface ReviewCallbacks {
  /** Show this game on the board (animated or not). */
  showGame(game: Game, animate: boolean): void;
  /** Arrows to draw (the expected move after a mistake). */
  setShapes(shapes: DrawShape[]): void;
  /** Store the first answer for a position. */
  record(positionKey: string, correct: boolean, uci: string): void;
  /** Leave the review. */
  exit(): void;
}

const ROLES: Record<string, Role> = { q: 'queen', r: 'rook', b: 'bishop', n: 'knight' };
/** Delay before the opponent's move, so it can be seen. */
const OPPONENT_DELAY = 180;
/** Pause after a correct answer when the board jumps to a new line or position. */
const FRESH_PAUSE = 400;

function h<K extends keyof HTMLElementTagNameMap>(tag: K, className = '', text = ''): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (className) e.className = className;
  if (text) e.textContent = text;
  return e;
}

function playUci(game: Game, uci: string) {
  return game.play(uci.slice(0, 2) as SquareName, uci.slice(2, 4) as SquareName, ROLES[uci[4] ?? '']);
}

type State = 'idle' | 'waiting' | 'answer' | 'retry' | 'finished';

/** Runs a review session on the board. */
export class ReviewPanel {
  readonly el = h('section', 'review-panel');
  private readonly title = h('h3');
  private readonly progress = h('p', 'review-progress');
  private readonly bar = h('progress');
  private readonly message = h('p', 'review-msg');
  /** Symbols and comment of the last annotated move played in the card. */
  private readonly note = h('p', 'review-note');
  private readonly hintBtn = h('button', '', 'Show answer');
  private readonly againBtn = h('button', '', 'Review again');
  private session: ReviewSession | undefined;
  private book: RepertoireBook | undefined;
  private root: string | undefined;
  private game = new Game();
  private state: State = 'idle';
  private timer = 0;
  private options: ReviewOptions = {};
  /** Move odds per position key (standard UCI → %), fetched from the opponent engine. */
  private odds = new Map<string, Map<string, number>>();
  private oddsError = '';
  /** Player book of the opponent, loaded at the start of a lines review. */
  private oppBook: PlayerBookView | undefined;
  /** Increments on every start, to drop work from a previous session. */
  private generation = 0;

  constructor(private readonly cb: ReviewCallbacks) {
    const stop = h('button', '', 'Stop review');
    stop.title = 'Back to the repertoire (Esc)';
    stop.addEventListener('click', () => this.stop());
    this.hintBtn.title = 'Show the repertoire move (counts as a miss)';
    this.hintBtn.addEventListener('click', () => this.reveal());
    this.againBtn.addEventListener('click', () => {
      if (this.book && this.session) this.start(this.book, this.session.mode, this.root, this.options);
    });
    const buttons = h('div', 'review-buttons');
    buttons.append(this.hintBtn, this.againBtn, stop);
    this.note.hidden = true;
    this.el.append(this.title, this.progress, this.bar, this.message, this.note, buttons);
  }

  /** Shows a move's annotation; a move without one leaves the current note. */
  private setNote(m: RepMove | undefined): void {
    const text = m ? annotation(m) : '';
    if (!text) return;
    this.note.textContent = text;
    this.note.hidden = false;
  }

  private clearNote(): void {
    this.note.textContent = '';
    this.note.hidden = true;
  }

  get active(): boolean {
    return this.state !== 'idle';
  }

  start(book: RepertoireBook, mode: ReviewMode, root?: string, options: ReviewOptions = {}): void {
    clearTimeout(this.timer);
    this.generation++;
    this.book = book;
    this.root = root;
    this.options = options;
    this.odds = new Map();
    this.oddsError = '';
    this.oppBook = undefined;
    this.clearNote();
    const opponent = mode === 'lines' ? options.opponent : undefined;
    const sessionOpts: ConstructorParameters<typeof ReviewSession>[3] = {};
    if (options.schedule) sessionOpts.schedule = options.schedule;
    if (opponent) sessionOpts.weigh = (from, replies) => this.weights(from, replies);
    this.session = new ReviewSession(book, mode, root, sessionOpts);
    this.title.textContent =
      `${book.rep.name}: ${MODE_TITLES[mode]}${root ? ' (from a position)' : ''}` + (opponent ? `, opponent plays like ${opponent.name}` : '');
    this.againBtn.hidden = true;
    this.hintBtn.hidden = false;
    if (this.session.total === 0) {
      this.finish(mode === 'due' ? 'Nothing due: come back later, or review positions or lines.' : 'Nothing to review here: add some of your moves first.');
      return;
    }
    void this.nextCard();
  }

  /** Weights for the opponent's replies (player book counts, or engine odds). */
  private weights(fromKey: string, replies: readonly RepMove[]): number[] | undefined {
    if (this.oppBook) return bookWeights(this.oppBook, fromKey, replies);
    const odds = this.odds.get(fromKey);
    return odds ? replies.map((r) => Math.max(odds.get(r.uci) ?? 0, MIN_REPLY_WEIGHT)) : undefined;
  }

  /** Loads what the opponent needs to choose: its player book, or engine odds. */
  private async prefetch(): Promise<void> {
    const opponent = this.options.opponent;
    const s = this.session;
    if (!opponent || !s || s.mode !== 'lines' || this.oddsError) return;
    if (opponent.kind === 'book') {
      if (this.oppBook) return;
      try {
        const moves = await api<BookMove[]>('GET', `/api/player-books/${opponent.id}/moves`);
        this.oppBook = new PlayerBookView(opponent.book, moves);
      } catch (e) {
        this.oddsError = `${opponent.name}'s book unavailable (${e instanceof Error ? e.message : String(e)}): replies are picked uniformly.`;
      }
      return;
    }
    for (const key of s.upcoming()) {
      if (this.odds.has(key)) continue;
      const fen = keyToFen(key);
      try {
        const res = await api<{ moves: MoveProb[] }>('POST', `/api/engines/${encodeURIComponent(opponent.id)}/policy`, { fen });
        const odds = new Map<string, number>();
        for (const m of res.moves) {
          const d = describeUci(fen, m.uci);
          if (d) odds.set(d.uci, m.p);
        }
        this.odds.set(key, odds);
      } catch (e) {
        this.oddsError = `${opponent.name} unavailable (${e instanceof Error ? e.message : String(e)}): replies are picked uniformly.`;
        return;
      }
    }
  }

  stop(): void {
    clearTimeout(this.timer);
    this.generation++;
    this.state = 'idle';
    this.session = undefined;
    this.cb.setShapes([]);
    this.cb.exit();
  }

  private renderProgress(): void {
    const s = this.session;
    if (!s) return;
    const { cards, correct, wrong } = s.stats;
    // Positions mode: a position is done once answered right on its own
    // (a missed one comes back), so the right answers measure progress.
    const done = s.mode === 'lines' ? s.linesDone : correct;
    const unit = s.mode === 'lines' ? 'lines' : 'positions';
    this.progress.textContent = `${done}/${s.total} ${unit} · ✓ ${correct} · ✗ ${wrong}${cards ? ` · ${Math.round((100 * correct) / cards)}%` : ''}`;
    this.bar.max = s.total;
    this.bar.value = done;
  }

  /**
   * Shows the next card. After an answer, a line that continues goes on at
   * once; a jump to a new line or position waits a moment, so the result
   * can be seen first.
   */
  private async nextCard(afterAnswer = false): Promise<void> {
    const gen = this.generation;
    await this.prefetch();
    if (gen !== this.generation || !this.session) return; // restarted or stopped meanwhile
    const card = this.session.next();
    this.cb.setShapes([]);
    if (!card) {
      const s = this.session!.stats;
      this.finish(`Done: ${s.cards} answers, ${s.correct} right (${s.cards ? Math.round((100 * s.correct) / s.cards) : 0}%), ${s.wrong} missed.`);
      return;
    }
    this.renderProgress();
    if (afterAnswer && card.fresh) this.timer = window.setTimeout(() => this.show(card), FRESH_PAUSE);
    else this.show(card);
  }

  /** Sets up the board for a card, animating the opponent's move. */
  private show(card: Card): void {
    if (card.fresh) {
      const start = card.parent ? card.parent.from_key : card.key;
      // The note belongs to the line on the board: keep it unless the board jumps.
      if (positionKey(this.game.fen()) !== start) this.clearNote();
      this.game = new Game(keyToFen(start));
      this.cb.showGame(this.game, false);
    }
    this.message.textContent = card.parent ? `${card.parent.san}…` : 'Your move.';
    if (this.oddsError) this.progress.textContent += ` · ${this.oddsError}`;
    if (!card.parent) {
      this.state = 'answer';
      return;
    }
    this.state = 'waiting';
    const parent = card.parent;
    this.timer = window.setTimeout(() => {
      playUci(this.game, parent.uci);
      this.cb.showGame(this.game, true);
      this.message.textContent = `${parent.san}. Your move.`;
      this.setNote(parent);
      this.state = 'answer';
    }, OPPONENT_DELAY);
  }

  /** A move was made on the board. */
  onMove(from: SquareName, to: SquareName, role?: Role): void {
    const s = this.session;
    const card = s?.current;
    if (!s || !card || (this.state !== 'answer' && this.state !== 'retry')) {
      this.cb.showGame(this.game, false); // not expecting a move: put the piece back
      return;
    }
    const ply = this.game.play(from, to, role);
    if (!ply) {
      this.cb.showGame(this.game, false);
      return;
    }
    const res = s.answer(ply.uci);
    if (res.first) this.cb.record(card.key, res.correct, ply.uci);
    if (!res.correct) {
      this.game.takeBack();
      this.cb.showGame(this.game, false);
      this.showExpected(res.expected.uci);
      this.message.textContent = `✗ ${ply.san} is not in your repertoire. Expected ${res.expected.san}: play it to continue.`;
      this.setNote(res.expected);
      this.state = 'retry';
      this.renderProgress();
      return;
    }
    this.cb.showGame(this.game, true);
    this.cb.setShapes([]);
    const prefix = this.state === 'retry' ? '' : '✓ ';
    this.message.textContent = res.alternative ? `${prefix}${ply.san} is in your repertoire, but your main move is ${res.expected.san}.` : `${prefix}${ply.san}`;
    this.setNote(this.book?.movesFrom(card.key).find((m) => m.uci === ply.uci));
    s.accept(ply.uci);
    this.state = 'waiting';
    this.renderProgress();
    void this.nextCard(true);
  }

  /** Shows the answer; counts as a miss if not answered yet. */
  reveal(): void {
    const s = this.session;
    const card = s?.current;
    if (!s || !card || this.state !== 'answer') return;
    const res = s.answer(''); // no move: wrong
    if (res.first) this.cb.record(card.key, false, '');
    this.showExpected(res.expected.uci);
    this.message.textContent = `Expected ${res.expected.san}: play it to continue.`;
    this.setNote(res.expected);
    this.state = 'retry';
    this.renderProgress();
  }

  private showExpected(uci: string): void {
    this.cb.setShapes([{ orig: uci.slice(0, 2) as Key, dest: uci.slice(2, 4) as Key, brush: 'review-hint' }]);
  }

  private finish(text: string): void {
    clearTimeout(this.timer);
    this.state = 'finished';
    this.message.textContent = text;
    this.hintBtn.hidden = true;
    this.againBtn.hidden = this.session?.total === 0;
    this.renderProgress(); // counts the last line, ended by next()
  }
}
