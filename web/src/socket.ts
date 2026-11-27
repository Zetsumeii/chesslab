import type { JobMsg, LimitType, LiveMsg, ServerMsg } from './protocol';

export interface GameJob {
  engine: string;
  limit: { type: LimitType; value: number };
  fens: string[];
  game_id?: number;
}

/**
 * WebSocket connection to /ws. Each analyze() gets a new request id and
 * messages tagged with an older id are dropped, so results for a position
 * the user has left never reach the UI. Full-game jobs have their own ids.
 * Reconnects automatically.
 */
export class AnalysisSocket {
  private ws: WebSocket | undefined;
  private reqId = 0;
  private jobId = 0;
  private current: { fen: string; engines?: string[] } | undefined;
  private retries = 0;

  constructor(
    private readonly onLive: (msg: LiveMsg) => void,
    private readonly onJob: (msg: JobMsg) => void,
    private readonly onStatus: (connected: boolean) => void,
  ) {
    this.connect();
  }

  private connect(): void {
    const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
    const ws = new WebSocket(`${proto}//${location.host}/ws`);
    this.ws = ws;
    ws.onopen = () => {
      this.retries = 0;
      this.onStatus(true);
      if (this.current) this.sendAnalyze();
    };
    ws.onmessage = (e: MessageEvent<string>) => {
      let msg: ServerMsg;
      try {
        msg = JSON.parse(e.data) as ServerMsg;
      } catch {
        return;
      }
      if (msg.type === 'job_progress' || msg.type === 'job_done') {
        if (msg.req_id === this.jobId) this.onJob(msg);
        return;
      }
      if (msg.req_id !== undefined && msg.req_id !== this.reqId) return; // stale
      this.onLive(msg);
    };
    ws.onclose = () => {
      this.ws = undefined;
      this.onStatus(false);
      const delay = Math.min(5000, 250 * 2 ** this.retries++);
      setTimeout(() => this.connect(), delay);
    };
  }

  get connected(): boolean {
    return this.ws?.readyState === WebSocket.OPEN;
  }

  /** Drops any message for the current request from now on. */
  invalidate(): void {
    this.reqId++;
    this.current = undefined;
  }

  analyze(fen: string, engines?: string[]): void {
    this.reqId++;
    this.current = engines ? { fen, engines } : { fen };
    this.sendAnalyze();
  }

  stop(): void {
    this.invalidate();
    this.send({ type: 'stop' });
  }

  /** Starts a full-game analysis; returns false if not connected. */
  analyzeGame(job: GameJob): boolean {
    if (!this.connected) return false;
    this.jobId++;
    this.send({ type: 'analyze_game', req_id: this.jobId, ...job });
    return true;
  }

  cancelJob(): void {
    this.jobId++; // ignore anything the cancelled job still sends
    this.send({ type: 'cancel_job' });
  }

  private sendAnalyze(): void {
    if (!this.current) return;
    this.send({ type: 'analyze', req_id: this.reqId, ...this.current });
  }

  private send(msg: object): void {
    if (this.ws?.readyState === WebSocket.OPEN) this.ws.send(JSON.stringify(msg));
  }
}
