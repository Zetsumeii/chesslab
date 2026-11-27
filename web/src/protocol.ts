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

export interface EngineView {
  id: string;
  name: string;
  enabled: boolean;
  arrow_color: string;
  limit_type: 'depth' | 'movetime' | 'nodes' | 'infinite';
  limit_value: number;
  multipv: number;
  threads: number;
  hash_mb: number;
}
