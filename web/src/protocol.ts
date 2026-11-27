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
}

export interface BestMoveMsg {
  type: 'bestmove';
  req_id: number;
  engine: string;
  move: string;
  ponder?: string;
}

export interface ErrorMsg {
  type: 'error';
  req_id?: number;
  engine?: string;
  message: string;
}

export type ServerMsg = InfoMsg | BestMoveMsg | ErrorMsg;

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
