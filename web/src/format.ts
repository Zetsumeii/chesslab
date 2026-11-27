import { type NormalMove, parseUci } from 'chessops';
import { Chess, normalizeMove } from 'chessops/chess';
import { parseFen } from 'chessops/fen';
import { makeSan } from 'chessops/san';
import { standardUci } from './game';
import type { MoveProb, Score } from './protocol';

/** Lichess win probability (0-100) for White from a centipawn score. */
export function winPercent(cp: number): number {
  return 50 + 50 * (2 / (1 + Math.exp(-0.00368208 * cp)) - 1);
}

/** White's winning chances (0-100) for a score. */
export function scoreToWinPercent(s: Score): number {
  if (s.mate !== undefined) return s.mate > 0 ? 100 : 0;
  return winPercent(s.cp ?? 0);
}

/** "+0.35", "-1.20", "#3", "#-2"; bounds as "≥+0.35" / "≤-0.10". */
export function formatScore(s: Score): string {
  const bound = s.bound === 'lower' ? '≥' : s.bound === 'upper' ? '≤' : '';
  if (s.mate !== undefined) return `${bound}#${s.mate}`;
  const cp = s.cp ?? 0;
  return `${bound}${cp > 0 ? '+' : cp < 0 ? '-' : ''}${(Math.abs(cp) / 100).toFixed(2)}`;
}

/** "1.2 Mn/s", "850 kn/s", "90 n/s". */
export function formatNps(nps: number): string {
  if (nps >= 1e6) return `${(nps / 1e6).toFixed(1)} Mn/s`;
  if (nps >= 1e3) return `${Math.round(nps / 1e3)} kn/s`;
  return `${nps} n/s`;
}

/** "W 45.0% · D 30.0% · L 25.0%" from per-mille values. */
export function formatWdl(wdl: readonly [number, number, number]): string {
  const pct = (x: number) => `${(x / 10).toFixed(1)}%`;
  return `W ${pct(wdl[0])} · D ${pct(wdl[1])} · L ${pct(wdl[2])}`;
}

/**
 * Converts the first `max` UCI moves of a PV to numbered SAN, e.g.
 * "12. Nf3 Nc6 13. Bb5" or "12... Nc6 13. Bb5". Stops at the first move
 * that isn't legal (a PV for another position, or a malformed move).
 */
export function pvToSan(fen: string, pv: readonly string[], max = 8): string {
  const setup = parseFen(fen);
  if (setup.isErr) return '';
  const pos = Chess.fromSetup(setup.value);
  if (pos.isErr) return '';
  const chess = pos.value;
  const parts: string[] = [];
  for (const uci of pv.slice(0, max)) {
    const raw = parseUci(uci);
    if (!raw || !('from' in raw)) break;
    const move = normalizeMove(chess, raw) as NormalMove;
    if (!chess.isLegal(move)) break;
    if (chess.turn === 'white') parts.push(`${chess.fullmoves}.`);
    else if (parts.length === 0) parts.push(`${chess.fullmoves}...`);
    parts.push(makeSan(chess, move));
    chess.play(move);
  }
  return parts.join(' ');
}

/**
 * Standard UCI and SAN of a move given in UCI by an engine (castling may
 * be e1g1 or e1h1), or undefined if it isn't legal in fen.
 */
export function describeUci(fen: string, uci: string): { uci: string; san: string } | undefined {
  const setup = parseFen(fen);
  if (setup.isErr) return undefined;
  const pos = Chess.fromSetup(setup.value);
  if (pos.isErr) return undefined;
  const raw = parseUci(uci);
  if (!raw || !('from' in raw)) return undefined;
  const move = normalizeMove(pos.value, raw) as NormalMove;
  if (!pos.value.isLegal(move)) return undefined;
  return { uci: standardUci(pos.value, move), san: makeSan(pos.value, move) };
}

/** "e4 46% · d4 30% · Nf3 20%": the first `max` legal moves. */
export function formatPolicy(fen: string, moves: readonly MoveProb[], max = 5): string {
  const parts: string[] = [];
  for (const m of moves) {
    const d = describeUci(fen, m.uci);
    if (!d) continue;
    parts.push(`${d.san} ${m.p >= 10 ? Math.round(m.p) : m.p.toFixed(1)}%`);
    if (parts.length === max) break;
  }
  return parts.join(' · ');
}
