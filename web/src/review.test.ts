import type { SquareName } from 'chessops';
import { describe, expect, it } from 'vitest';
import { Game, positionKey } from './game';
import { INITIAL_KEY, type RepMoveIn, RepertoireBook, lineMoves } from './repertoire';
import { ReviewSession, shuffle, weightedPick } from './review';

function line(ucis: string[]): RepMoveIn[] {
  const g = new Game();
  for (const u of ucis) g.play(u.slice(0, 2) as SquareName, u.slice(2, 4) as SquareName);
  return lineMoves(g.startFen, g.plies);
}

function keyAfter(ucis: string[]): string {
  const g = new Game();
  for (const u of ucis) g.play(u.slice(0, 2) as SquareName, u.slice(2, 4) as SquareName);
  return positionKey(g.fen());
}

/** White: 1.e4 (main) or 1.d4; vs 1...e5 2.Nf3 Nc6 3.Bb5; vs 1...c5 2.Nf3. */
function whiteBook(): RepertoireBook {
  const book = new RepertoireBook({ id: 1, name: 'w', color: 'white', created_at: 0, move_count: 0 }, []);
  book.addLocal(line(['e2e4', 'e7e5', 'g1f3', 'b8c6', 'f1b5']));
  book.addLocal(line(['e2e4', 'c7c5', 'g1f3']));
  book.addLocal(line(['d2d4']));
  return book;
}

const BOOK = whiteBook();
/** The main repertoire move at a position. */
const mainAt = (key: string) => BOOK.userMoves(key)[0]!.uci;

/** Deterministic pseudo-random numbers. */
function seeded(seed: number): () => number {
  let x = seed;
  return () => {
    x = (x * 1103515245 + 12345) % 2147483648;
    return x / 2147483648;
  };
}

describe('shuffle', () => {
  it('permutes', () => {
    expect(shuffle([1, 2, 3, 4, 5], seeded(1)).sort()).toEqual([1, 2, 3, 4, 5]);
  });
});

describe('positions mode', () => {
  it('asks every position where you have a move, once', () => {
    const s = new ReviewSession(whiteBook(), 'positions', undefined, { rng: seeded(2) });
    expect(s.total).toBe(4); // start, 1.e4 e5, 1.e4 c5, 1.e4 e5 2.Nf3 Nc6
    const keys: string[] = [];
    for (let c = s.next(); c; c = s.next()) {
      keys.push(c.key);
      expect(c.fresh).toBe(true);
      if (c.key === INITIAL_KEY) expect(c.parent).toBeUndefined();
      else expect(c.parent?.to_key).toBe(c.key); // the opponent move leading here
      s.answer(mainAt(c.key));
    }
    expect(new Set(keys).size).toBe(4);
  });

  it('accepts alternatives and brings missed positions back', () => {
    const s = new ReviewSession(whiteBook(), 'positions', INITIAL_KEY, { rng: seeded(3) });
    let card = s.next();
    while (card && card.key !== INITIAL_KEY) {
      s.answer(mainAt(card.key));
      card = s.next();
    }
    expect(s.answer('d2d4')).toMatchObject({ correct: true, alternative: true, first: true });

    const t = new ReviewSession(whiteBook(), 'positions', undefined, { rng: seeded(4) });
    const first = t.next()!;
    const res = t.answer('a2a3');
    expect(res).toMatchObject({ correct: false, first: true });
    expect(res.expected.is_main).toBe(true);
    expect(t.answer(res.expected.uci)).toMatchObject({ correct: true, first: false }); // retry doesn't count
    expect(t.stats).toEqual({ cards: 1, correct: 0, wrong: 1 });
    const seen: string[] = [];
    for (let c = t.next(); c; c = t.next()) {
      seen.push(c.key);
      t.answer(mainAt(c.key));
    }
    expect(seen.filter((k) => k === first.key)).toHaveLength(1); // came back once
    expect(seen).toHaveLength(4);
  });

  it('can be restricted to a subtree', () => {
    const s = new ReviewSession(whiteBook(), 'positions', keyAfter(['e2e4']), { rng: seeded(5) });
    expect(s.total).toBe(3);
    const s2 = new ReviewSession(whiteBook(), 'positions', keyAfter(['e2e4', 'c7c5']), { rng: seeded(5) });
    expect(s2.total).toBe(1);
  });
});

describe('lines mode', () => {
  /** Plays a whole session with the main moves; returns the cards' keys per line. */
  function playAll(s: ReviewSession, book: RepertoireBook): string[][] {
    const lines: string[][] = [];
    let prevTo: string | undefined;
    for (let c = s.next(); c; c = s.next()) {
      if (c.fresh) lines.push([]);
      else expect(c.parent?.from_key).toBe(prevTo); // continues the line
      lines.at(-1)!.push(c.key);
      const main = book.userMoves(c.key)[0]!;
      expect(s.answer(main.uci).correct).toBe(true);
      s.accept(main.uci);
      prevTo = main.to_key;
      expect(lines.length).toBeLessThan(20);
    }
    return lines;
  }

  it('plays each line once, then stops', () => {
    const book = whiteBook(); // two lines: 1.e4 e5 2.Nf3 Nc6 3.Bb5 and 1.e4 c5 2.Nf3
    for (let seed = 1; seed <= 10; seed++) {
      const s = new ReviewSession(book, 'lines', undefined, { rng: seeded(seed) });
      expect(s.total).toBe(2);
      const lines = playAll(s, book);
      expect(lines).toHaveLength(2);
      expect(new Set(lines.map((l) => l[1]))).toEqual(new Set([keyAfter(['e2e4', 'e7e5']), keyAfter(['e2e4', 'c7c5'])]));
      expect(s.linesDone).toBe(2);
      expect(s.stats).toEqual({ cards: 5, correct: 5, wrong: 0 });
    }
  });

  it('counts a line reached by transposition once', () => {
    const book = new RepertoireBook({ id: 3, name: 'b', color: 'black', created_at: 0, move_count: 0 }, []);
    book.addLocal(line(['g1f3', 'd7d5', 'd2d4', 'g8f6'])); // 1.Nf3 d5 2.d4 Nf6
    book.addLocal(line(['d2d4', 'd7d5', 'g1f3', 'g8f6'])); // 1.d4 d5 2.Nf3 Nf6: same position
    const s = new ReviewSession(book, 'lines', undefined, { rng: seeded(11) });
    expect(s.total).toBe(1);
    expect(playAll(s, book)).toHaveLength(1);
  });

  it('still ends when you play an alternative instead of the main move', () => {
    const book = whiteBook();
    const s = new ReviewSession(book, 'lines', undefined, { rng: seeded(12) });
    s.next();
    expect(s.answer('d2d4')).toMatchObject({ correct: true, alternative: true });
    s.accept('d2d4'); // 1.d4 has no prepared reply: no new line covered
    expect(s.linesDone).toBe(0);
    expect(playAll(s, book)).toHaveLength(2);
    expect(s.linesDone).toBe(2);
  });

  it('replays a missed position after the line, without continuing it', () => {
    const book = whiteBook();
    const s = new ReviewSession(book, 'lines', keyAfter(['e2e4', 'c7c5']), { rng: seeded(7) });
    const c = s.next()!;
    expect(c).toMatchObject({ key: keyAfter(['e2e4', 'c7c5']), fresh: true, inLine: true });
    expect(s.answer('b1c3').correct).toBe(false);
    s.accept('g1f3'); // the user then plays the right move; no reply prepared: line over
    const again = s.next()!;
    expect(again).toMatchObject({ key: c.key, inLine: false });
    s.answer('g1f3');
    s.accept('g1f3');
    expect(s.next()).toBeUndefined();
    expect(s.stats).toEqual({ cards: 2, correct: 1, wrong: 1 });
  });

  it('has nothing to review in an empty repertoire', () => {
    const empty = new RepertoireBook({ id: 2, name: 'e', color: 'black', created_at: 0, move_count: 0 }, []);
    expect(new ReviewSession(empty, 'lines').total).toBe(0);
    expect(new ReviewSession(empty, 'lines').next()).toBeUndefined();
    expect(new ReviewSession(empty, 'positions').total).toBe(0);
  });
});

describe('due mode (FSRS schedule)', () => {
  const now = 1_800_000_000;
  const kStart = INITIAL_KEY;
  const kE5 = keyAfter(['e2e4', 'e7e5']);
  const kC5 = keyAfter(['e2e4', 'c7c5']);
  const kNc6 = keyAfter(['e2e4', 'e7e5', 'g1f3', 'b8c6']);

  it('asks overdue positions first, skips future ones, then new ones', () => {
    const schedule = new Map([
      [kStart, { due_at: now - 100 }], // due
      [kE5, { due_at: now - 5000 }], // most overdue
      [kC5, { due_at: now + 86400 }], // not yet
    ]); // kNc6 never reviewed
    const s = new ReviewSession(whiteBook(), 'due', undefined, { schedule, now, rng: seeded(8) });
    expect(s.total).toBe(3);
    const keys: string[] = [];
    for (let c = s.next(); c; c = s.next()) {
      keys.push(c.key);
      s.answer(mainAt(c.key));
    }
    expect(keys).toEqual([kE5, kStart, kNc6]);
  });

  it('limits new positions', () => {
    expect(new ReviewSession(whiteBook(), 'due', undefined, { now, maxNew: 2 }).total).toBe(2);
    expect(new ReviewSession(whiteBook(), 'due', undefined, { now, maxNew: 0 }).total).toBe(0);
  });
});

describe('weighted opponent', () => {
  it('follows the weights and says where it will choose', () => {
    const book = whiteBook();
    const asked: string[] = [];
    // Always 1...c5 (weight on the reply leading to the c5 position).
    const weigh = (from: string, replies: readonly { uci: string }[]) => {
      asked.push(from);
      return replies.map((r) => (r.uci === 'c7c5' ? 1 : 0));
    };
    for (let seed = 1; seed <= 5; seed++) {
      const s = new ReviewSession(book, 'lines', undefined, { rng: seeded(seed), weigh });
      const first = s.next()!; // 1.e4 (White to move at the root)
      s.answer('e2e4');
      s.accept('e2e4');
      expect(s.upcoming()).toEqual([keyAfter(['e2e4'])]);
      const second = s.next()!;
      expect(first.key).toBe(INITIAL_KEY);
      expect(second.parent?.uci).toBe('c7c5');
    }
    expect(asked.every((k) => k === keyAfter(['e2e4']))).toBe(true);
  });

  it('weightedPick falls back to uniform without positive weights', () => {
    const rng = seeded(9);
    const counts = { a: 0, b: 0 };
    for (let i = 0; i < 2000; i++) counts[weightedPick(['a', 'b'] as const, [0, 0], rng)]++;
    expect(counts.a).toBeGreaterThan(800);
    for (let i = 0; i < 200; i++) expect(weightedPick(['a', 'b'], [0, 3], rng)).toBe('b');
  });
});
