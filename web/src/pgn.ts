import type { NormalMove } from 'chessops';
import { makeFen } from 'chessops/fen';
import { parsePgn, parseVariant, startingPosition } from 'chessops/pgn';
import { parseSan } from 'chessops/san';
import { Game } from './game';

const STANDARD_VARIANTS = new Set(['standard', 'from position', 'fromposition', 'normal', 'chess']);

export interface LoadedGame {
  game: Game;
  /** Set when the PGN could only be read partially (moves up to the error are kept). */
  error?: string;
}

/**
 * Parses every game in a PGN text. Only the mainline is kept; comments
 * and variations are ignored. Non-standard variants are rejected.
 */
export function parseGames(text: string): LoadedGame[] {
  const out: LoadedGame[] = [];
  for (const pgn of parsePgn(text)) {
    // chessops maps Chess960 to standard rules, so check the header text too.
    const variant = (pgn.headers.get('Variant') ?? 'standard').toLowerCase();
    if (parseVariant(pgn.headers.get('Variant')) !== 'chess' || !STANDARD_VARIANTS.has(variant)) {
      out.push({ game: new Game(), error: `unsupported variant: ${pgn.headers.get('Variant') ?? '?'}` });
      continue;
    }
    const start = startingPosition(pgn.headers);
    if (start.isErr) {
      out.push({ game: new Game(), error: `invalid starting position: ${start.error.message}` });
      continue;
    }
    const pos = start.value;
    const game = new Game(makeFen(pos.toSetup()));
    game.headers = pgn.headers;
    game.fixed = true;
    let error: string | undefined;
    for (const node of pgn.moves.mainline()) {
      const move = parseSan(pos, node.san);
      if (!move || !('from' in move) || !game.appendMain(move as NormalMove)) {
        error = `illegal move: ${node.san}`;
        break;
      }
      pos.play(move);
    }
    out.push(error ? { game, error } : { game });
  }
  return out;
}

/** Game metadata from PGN headers, as saved by the server. */
export interface GameMeta {
  white: string;
  black: string;
  white_elo?: number;
  black_elo?: number;
  result: string;
  date: string;
  event: string;
  url: string;
}

export function metaOf(headers: ReadonlyMap<string, string>): GameMeta {
  const h = (k: string) => {
    const v = headers.get(k)?.trim() ?? '';
    return v === '?' || v === '????.??.??' ? '' : v;
  };
  const elo = (k: string) => {
    const n = Number.parseInt(h(k), 10);
    return Number.isFinite(n) && n > 0 ? n : undefined;
  };
  const meta: GameMeta = {
    white: h('White'),
    black: h('Black'),
    result: h('Result') || '*',
    date: h('Date') || h('UTCDate'),
    event: h('Event'),
    url: /^https?:\/\//.test(h('Site')) ? h('Site') : h('Link'),
  };
  const we = elo('WhiteElo');
  const be = elo('BlackElo');
  if (we) meta.white_elo = we;
  if (be) meta.black_elo = be;
  return meta;
}

/** Writes a game's mainline as PGN (for games played on the board). */
export function toPgn(game: Game): string {
  const headers = new Map(game.headers);
  const defaults: [string, string][] = [
    ['Event', 'Chess Lab analysis'],
    ['Site', '?'],
    ['Date', new Date().toISOString().slice(0, 10).replaceAll('-', '.')],
    ['White', '?'],
    ['Black', '?'],
    ['Result', '*'],
  ];
  for (const [k, v] of defaults) if (!headers.has(k)) headers.set(k, v);
  if (game.startFen !== 'rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq - 0 1') {
    headers.set('SetUp', '1');
    headers.set('FEN', game.startFen);
  }
  const tags = [...headers].map(([k, v]) => `[${k} "${v.replaceAll('\\', '\\\\').replaceAll('"', '\\"')}"]`);
  const [, turn, , , , full] = game.startFen.split(' ');
  let n = Number(full) || 1;
  let white = turn === 'w';
  const moves: string[] = [];
  game.mainline.forEach((p, i) => {
    if (white) moves.push(`${n}.`);
    else if (i === 0) moves.push(`${n}...`);
    moves.push(p.san);
    if (!white) n++;
    white = !white;
  });
  moves.push(headers.get('Result') ?? '*');
  return `${tags.join('\n')}\n\n${moves.join(' ')}\n`;
}
