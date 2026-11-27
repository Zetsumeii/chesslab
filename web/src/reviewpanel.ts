import type { DrawShape } from '@lichess-org/chessground/draw';
import type { Key } from '@lichess-org/chessground/types';
import type { Role, SquareName } from 'chessops';
import { Game } from './game';
import { type RepertoireBook, keyToFen } from './repertoire';
import { type Card, type ReviewMode, ReviewSession } from './review';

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
const OPPONENT_DELAY = 350;
/** Pause after a correct answer before the next card. */
const NEXT_DELAY = 500;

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
  private readonly hintBtn = h('button', '', 'Show answer');
  private readonly againBtn = h('button', '', 'Review again');
  private session: ReviewSession | undefined;
  private book: RepertoireBook | undefined;
  private root: string | undefined;
  private game = new Game();
  private state: State = 'idle';
  private timer = 0;

  constructor(private readonly cb: ReviewCallbacks) {
    const stop = h('button', '', 'Stop review');
    stop.title = 'Back to the repertoire (Esc)';
    stop.addEventListener('click', () => this.stop());
    this.hintBtn.title = 'Show the repertoire move (counts as a miss)';
    this.hintBtn.addEventListener('click', () => this.reveal());
    this.againBtn.addEventListener('click', () => {
      if (this.book && this.session) this.start(this.book, this.session.mode, this.root);
    });
    const buttons = h('div', 'review-buttons');
    buttons.append(this.hintBtn, this.againBtn, stop);
    this.el.append(this.title, this.progress, this.bar, this.message, buttons);
  }

  get active(): boolean {
    return this.state !== 'idle';
  }

  start(book: RepertoireBook, mode: ReviewMode, root?: string): void {
    clearTimeout(this.timer);
    this.book = book;
    this.root = root;
    this.session = new ReviewSession(book, mode, root);
    this.title.textContent = `${book.rep.name}: ${mode === 'positions' ? 'random positions' : 'random lines'}${root ? ' (from a position)' : ''}`;
    this.againBtn.hidden = true;
    this.hintBtn.hidden = false;
    if (this.session.total === 0) {
      this.finish('Nothing to review here: add some of your moves first.');
      return;
    }
    this.nextCard();
  }

  stop(): void {
    clearTimeout(this.timer);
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
    const done = s.mode === 'positions' ? correct : s.linesDone;
    const unit = s.mode === 'positions' ? 'positions' : 'lines';
    this.progress.textContent = `${done}/${s.total} ${unit} · ✓ ${correct} · ✗ ${wrong}${cards ? ` · ${Math.round((100 * correct) / cards)}%` : ''}`;
    this.bar.max = s.total;
    this.bar.value = done;
  }

  private nextCard(): void {
    const card = this.session?.next();
    this.cb.setShapes([]);
    if (!card) {
      const s = this.session!.stats;
      this.finish(`Done: ${s.cards} answers, ${s.correct} right (${s.cards ? Math.round((100 * s.correct) / s.cards) : 0}%), ${s.wrong} missed.`);
      return;
    }
    this.renderProgress();
    this.show(card);
  }

  /** Sets up the board for a card, animating the opponent's move. */
  private show(card: Card): void {
    if (card.fresh) {
      this.game = new Game(keyToFen(card.parent ? card.parent.from_key : card.key));
      this.cb.showGame(this.game, false);
    }
    this.message.textContent = card.parent ? `${card.parent.san}…` : 'Your move.';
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
      this.state = 'retry';
      this.renderProgress();
      return;
    }
    this.cb.showGame(this.game, true);
    this.cb.setShapes([]);
    const prefix = this.state === 'retry' ? '' : '✓ ';
    this.message.textContent = res.alternative ? `${prefix}${ply.san} is in your repertoire, but your main move is ${res.expected.san}.` : `${prefix}${ply.san}`;
    s.accept(ply.uci);
    this.state = 'waiting';
    this.renderProgress();
    this.timer = window.setTimeout(() => this.nextCard(), NEXT_DELAY);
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
