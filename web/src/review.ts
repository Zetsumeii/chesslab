import { type RepMove, type RepertoireBook, isTurnOf } from './repertoire';

export type ReviewMode = 'positions' | 'lines' | 'due';

/** Scheduling info of a position (from the server's FSRS stats). */
export interface Schedule {
  due_at?: number; // unix seconds
}

export interface SessionOptions {
  rng?: () => number;
  /** Due mode: FSRS schedule per position key; missing = never reviewed. */
  schedule?: ReadonlyMap<string, Schedule>;
  /** Due mode: current time (unix seconds). */
  now?: number;
  /** Due mode: at most this many never-reviewed positions. */
  maxNew?: number;
  /**
   * Weights for the opponent's choice among prepared replies (e.g. how
   * often humans play them); undefined means uniform.
   */
  weigh?: (fromKey: string, replies: readonly RepMove[]) => number[] | undefined;
}

/**
 * One review question: find your move in position `key`. `parent` is the
 * opponent move that leads to it (animated on the board). `fresh` means
 * the board jumps to this card; otherwise it continues the current line.
 */
export interface Card {
  key: string;
  parent?: RepMove;
  fresh: boolean;
  /** Lines mode: answering continues the line (false for a missed position played again). */
  inLine: boolean;
}

export interface Answer {
  correct: boolean;
  /** Correct, but not the main move. */
  alternative: boolean;
  /** The main move (shown when wrong). */
  expected: RepMove;
  /** First answer to this card (the one that counts in statistics). */
  first: boolean;
}

/** Max plies in a random line (guards against cycles). */
const MAX_LINE_PLIES = 200;
/** A missed card comes back after this many other cards. */
const RETRY_GAP = 3;

/** Fisher-Yates shuffle. */
export function shuffle<T>(items: T[], rng: () => number): T[] {
  for (let i = items.length - 1; i > 0; i--) {
    const j = Math.floor(rng() * (i + 1));
    [items[i], items[j]] = [items[j]!, items[i]!];
  }
  return items;
}

const pick = <T>(items: readonly T[], rng: () => number): T => items[Math.floor(rng() * items.length)]!;

/** Picks an item with probability proportional to its weight. */
export function weightedPick<T>(items: readonly T[], weights: readonly number[], rng: () => number): T {
  const total = weights.reduce((a, w) => a + Math.max(w, 0), 0);
  if (!(total > 0)) return pick(items, rng);
  let r = rng() * total;
  for (let i = 0; i < items.length; i++) {
    r -= Math.max(weights[i] ?? 0, 0);
    if (r < 0) return items[i]!;
  }
  return items[items.length - 1]!;
}

/**
 * A review session over a repertoire, optionally restricted to the
 * subtree of `root`.
 *
 * - positions: every position where you have a move, once, in random
 *   order;
 * - lines: every line of the repertoire once, in random order: the
 *   opponent picks among its prepared replies that lead to lines not
 *   played yet, you play your moves, until the line ends;
 * - due: the positions FSRS scheduled for today (most overdue first), then
 *   some never-reviewed ones.
 *
 * A missed position comes back later in the session.
 */
export class ReviewSession {
  /** Number of positions, or of lines in lines mode. */
  readonly total: number;
  readonly stats = { cards: 0, correct: 0, wrong: 0 };

  private readonly rng: () => number;
  private readonly weigh: SessionOptions['weigh'];
  private readonly roots: string[];
  private queue: Card[] = [];
  private retry: Card[] = [];
  private card: Card | undefined;
  private answered = false;
  /** Lines mode: position after the user's last move, while a line goes on. */
  private linePos: string | undefined;
  private plies = 0;
  /** Lines mode: where each line ends (identifies the line), and those played. */
  private ends = new Set<string>();
  private played = new Set<string>();

  constructor(
    private readonly book: RepertoireBook,
    readonly mode: ReviewMode,
    root?: string,
    opts: SessionOptions = {},
  ) {
    this.rng = opts.rng ?? Math.random;
    this.weigh = opts.weigh;
    this.roots = root !== undefined ? [root] : book.roots();
    if (mode === 'positions') {
      this.queue = shuffle(this.positionCards(), this.rng);
      this.total = this.queue.length;
    } else if (mode === 'due') {
      this.queue = this.dueCards(opts.schedule ?? new Map(), opts.now ?? Date.now() / 1000, opts.maxNew ?? 20);
      this.total = this.queue.length;
    } else {
      // Only start lines where there is something to play.
      this.roots = this.roots.filter((r) => this.isUserTurn(r) || this.lineStarts(r).length > 0);
      this.collectEnds();
      this.total = this.ends.size;
    }
  }

  /** Lines played so far (lines mode). */
  get linesDone(): number {
    return this.played.size;
  }

  /** Prepared replies from a position that lead to a position to play. */
  private continuations(key: string): RepMove[] {
    return this.book.opponentMoves(key).filter((m) => this.isUserTurn(m.to_key));
  }

  /** Where the user's main move from a position leads. */
  private mainTarget(key: string): string | undefined {
    return this.book.userMoves(key)[0]?.to_key; // userMoves lists the main move first
  }

  /**
   * Finds every line end reachable from the roots: a position after one of
   * your main moves where no prepared reply continues. A line is identified
   * by its end, so transpositions into the same line count once.
   */
  private collectEnds(): void {
    const seen = new Set<string>();
    const stack = [...this.roots];
    for (let key = stack.pop(); key !== undefined; key = stack.pop()) {
      if (seen.has(key)) continue;
      seen.add(key);
      if (this.isUserTurn(key)) {
        const to = this.mainTarget(key);
        if (to !== undefined) stack.push(to);
        continue;
      }
      const next = this.continuations(key);
      if (next.length === 0) this.ends.add(key);
      else for (const r of next) stack.push(r.to_key);
    }
  }

  /** Whether a line not played yet goes through `key` (following main moves). */
  private isOpen(key: string, memo = new Map<string, boolean>(), path = new Set<string>()): boolean {
    const known = memo.get(key);
    if (known !== undefined) return known;
    if (path.has(key)) return false; // a cycle: no new line that way
    path.add(key);
    let open: boolean;
    if (this.isUserTurn(key)) {
      const to = this.mainTarget(key);
      open = to !== undefined && this.isOpen(to, memo, path);
    } else {
      const next = this.continuations(key);
      open = next.length === 0 ? this.ends.has(key) && !this.played.has(key) : next.some((r) => this.isOpen(r.to_key, memo, path));
    }
    path.delete(key);
    memo.set(key, open);
    return open;
  }

  get current(): Card | undefined {
    return this.card;
  }

  /** The card's position is the user's to play and has repertoire moves. */
  private isUserTurn(key: string): boolean {
    return isTurnOf(key, this.book.rep.color) && this.book.userMoves(key).length > 0;
  }

  private positionCards(): Card[] {
    const reachable = this.book.reachable(this.roots);
    const cards: Card[] = [];
    for (const key of reachable) {
      if (!this.isUserTurn(key)) continue;
      // Animate a prepared opponent move leading here, if there is one.
      const parents = this.book.incoming(key).filter((m) => !m.is_user_move && reachable.has(m.from_key));
      const card: Card = { key, fresh: true, inLine: false };
      if (parents.length && !this.roots.includes(key)) card.parent = pick(parents, this.rng);
      cards.push(card);
    }
    return cards;
  }

  private dueCards(schedule: ReadonlyMap<string, Schedule>, now: number, maxNew: number): Card[] {
    const due: [Card, number][] = [];
    const fresh: Card[] = [];
    for (const card of this.positionCards()) {
      const at = schedule.get(card.key)?.due_at;
      if (at === undefined) fresh.push(card);
      else if (at <= now) due.push([card, at]);
    }
    // Most overdue first; ties (same review time) in random order.
    shuffle(due, this.rng).sort((a, b) => a[1] - b[1]);
    return [...due.map(([c]) => c), ...shuffle(fresh, this.rng).slice(0, maxNew)];
  }

  /** Advances to the next card, or returns undefined when the session is over. */
  next(): Card | undefined {
    this.answered = false;
    this.card = this.mode === 'lines' ? this.nextInLine() : this.queue.shift();
    return this.card;
  }

  /**
   * Lines mode: positions where the next call to next() makes the
   * opponent choose a move (to fetch weights for them first).
   */
  upcoming(): string[] {
    if (this.mode !== 'lines') return [];
    if (this.linePos !== undefined) return [this.linePos];
    if (this.retry.length) return [];
    return this.roots.filter((r) => !this.isUserTurn(r) && this.isOpen(r));
  }

  private chooseReply(fromKey: string, replies: readonly RepMove[]): RepMove {
    const weights = this.weigh?.(fromKey, replies);
    return weights ? weightedPick(replies, weights, this.rng) : pick(replies, this.rng);
  }

  /** Opponent moves from a root that lead to a position to play. */
  private lineStarts(root: string): RepMove[] {
    return isTurnOf(root, this.book.rep.color) ? [] : this.book.opponentMoves(root).filter((m) => this.isUserTurn(m.to_key));
  }

  private nextInLine(): Card | undefined {
    if (this.linePos !== undefined) {
      const pos = this.linePos;
      this.linePos = undefined;
      const next = this.continuations(pos);
      if (next.length === 0) {
        if (this.ends.has(pos)) this.played.add(pos); // the line is done
      } else if (this.plies < MAX_LINE_PLIES) {
        // Go on toward a line not played yet. If there is none (you left
        // your main moves into lines already played), the line stops here.
        const memo = new Map<string, boolean>();
        const open = next.filter((r) => this.isOpen(r.to_key, memo));
        if (open.length) {
          const r = this.chooseReply(pos, open);
          this.plies++;
          return { key: r.to_key, parent: r, fresh: false, inLine: true };
        }
      }
    }
    // Between lines: positions missed during the line come back first.
    const missed = this.retry.shift();
    if (missed) return missed;
    const roots = this.roots.filter((r) => this.isOpen(r));
    if (roots.length === 0) return undefined; // every line played
    this.plies = 0;
    const root = pick(roots, this.rng);
    if (this.isUserTurn(root)) return { key: root, fresh: true, inLine: true };
    const memo = new Map<string, boolean>();
    const r = this.chooseReply(root, this.lineStarts(root).filter((m) => this.isOpen(m.to_key, memo)));
    this.plies = 1;
    return { key: r.to_key, parent: r, fresh: true, inLine: true };
  }

  /**
   * Checks the user's move for the current card. Any of your repertoire
   * moves is correct (the main one is preferred). Only the first answer
   * per card counts; a missed card is scheduled to come back.
   */
  answer(uci: string): Answer {
    const card = this.card;
    if (!card) throw new Error('no current card');
    const moves = this.book.userMoves(card.key);
    const expected = moves.find((m) => m.is_main) ?? moves[0]!;
    const played = moves.find((m) => m.uci === uci);
    const first = !this.answered;
    this.answered = true;
    if (first) {
      this.stats.cards++;
      if (played) this.stats.correct++;
      else {
        this.stats.wrong++;
        const again: Card = { ...card, fresh: true, inLine: false };
        if (this.mode === 'lines') this.retry.push(again);
        else this.queue.splice(Math.min(RETRY_GAP, this.queue.length), 0, again);
      }
    }
    return { correct: played !== undefined, alternative: played !== undefined && played.uci !== expected.uci, expected, first };
  }

  /**
   * Lines mode: the user played `uci` (one of the repertoire moves) at the
   * current card, and the line goes on from there.
   */
  accept(uci: string): void {
    const card = this.card;
    if (this.mode !== 'lines' || !card?.inLine) return;
    const move = this.book.userMoves(card.key).find((m) => m.uci === uci);
    if (move) {
      this.linePos = move.to_key;
      this.plies++;
    }
  }
}
