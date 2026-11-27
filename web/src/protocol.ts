// Messages exchanged with the Go server over /ws, and REST payloads.
// Scores and WDL are from White's point of view.

export interface Score {
  cp?: number;
  mate?: number;
  bound?: 'lower' | 'upper';
}

export interface InfoMsg {
  type: 'info';
  req_id: number;
  engine: string;
  multipv: number;
  depth: number;
  seldepth?: number;
  score: Score;
  wdl?: [number, number, number];
  nodes: number;
  nps: number;
  time: number;
  pv: string[];
  /** From the server's analysis cache. */
  cached?: boolean;
}

export interface BestMoveMsg {
  type: 'bestmove';
  req_id: number;
  engine: string;
  move: string;
  ponder?: string;
  cached?: boolean;
}

export interface ErrorMsg {
  type: 'error';
  req_id?: number;
  engine?: string;
  message: string;
}

/** One analyzed position of a full-game analysis. */
export interface Eval {
  score?: Score;
  best: string;
  depth: number;
  pv?: string[];
}

export interface JobProgressMsg extends Eval {
  type: 'job_progress';
  req_id: number;
  index: number;
  total: number;
  cached?: boolean;
}

export interface JobDoneMsg {
  type: 'job_done';
  req_id: number;
  status: 'done' | 'cancelled' | 'error';
  message?: string;
}

/** A move and its probability in % (lc0 policy; for Maia, human move odds). */
export interface MoveProb {
  uci: string;
  p: number;
}

export interface PolicyMsg {
  type: 'policy';
  req_id: number;
  engine: string;
  moves: MoveProb[];
}

export type LiveMsg = InfoMsg | BestMoveMsg | ErrorMsg | PolicyMsg;
export type JobMsg = JobProgressMsg | JobDoneMsg;
export type ServerMsg = LiveMsg | JobMsg;

/** Review statistics and FSRS schedule of a repertoire position. */
export interface ReviewStat {
  position_key: string;
  attempts: number;
  failures: number;
  last_reviewed_at?: number;
  due_at?: number;
  interval_days?: number;
}

/** Stored result of a full-game analysis. */
export interface GameAnalysis {
  engine: string;
  limit: { type: LimitType; value: number };
  evals: Eval[];
}

/** A game fetched from Lichess or Chess.com. */
export interface ImportedGame {
  source: 'lichess' | 'chesscom';
  id: string;
  white: string;
  black: string;
  white_elo?: number;
  black_elo?: number;
  result: string;
  date: string;
  speed: string;
  url: string;
  pgn: string;
}

/** A saved game (list entries have no pgn or analysis). */
export interface SavedGame {
  id: number;
  source: 'pgn' | 'lichess' | 'chesscom';
  source_id: string;
  pgn?: string;
  white: string;
  black: string;
  white_elo?: number;
  black_elo?: number;
  result: string;
  date: string;
  event: string;
  url: string;
  analysis?: string;
  analyzed: boolean;
  created_at: number;
}

export type LimitType = 'depth' | 'movetime' | 'nodes' | 'infinite';

/** Editable engine settings (PUT /api/engines/{id}). */
export interface EngineSettings {
  name: string;
  enabled: boolean;
  arrow_color: string;
  limit_type: LimitType;
  limit_value: number;
  multipv: number;
  threads: number;
  hash_mb: number;
  extra_options: Record<string, string>;
}

export interface EngineView extends EngineSettings {
  id: string;
  path: string;
  /** Threads actually used (configured value or the engine's default). */
  effective_threads: number;
}

export interface EnginesResponse {
  num_cpu: number;
  engines: EngineView[];
}

/** A UCI option announced by an engine. */
export interface UciOption {
  name: string;
  type: 'check' | 'spin' | 'combo' | 'button' | 'string';
  default: string;
  min?: number;
  max?: number;
  vars?: string[];
}

export function settingsOf(e: EngineView): EngineSettings {
  const { id: _id, path: _path, effective_threads: _t, ...settings } = e;
  return settings;
}
