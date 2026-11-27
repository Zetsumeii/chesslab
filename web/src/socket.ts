import type { ServerMsg } from './protocol';

/**
 * WebSocket connection to /ws. Each analyze() gets a new request id and
 * messages tagged with an older id are dropped, so results for a position
 * the user has left never reach the UI. Reconnects automatically.
 */
export class AnalysisSocket {
  private ws: WebSocket | undefined;
  private reqId = 0;
  private current: { fen: string; engines?: string[] } | undefined;
  private retries = 0;

  constructor(
    private readonly onMessage: (msg: ServerMsg) => void,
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
      if (msg.req_id !== undefined && msg.req_id !== this.reqId) return; // stale
      this.onMessage(msg);
    };
    ws.onclose = () => {
      this.ws = undefined;
      this.onStatus(false);
      const delay = Math.min(5000, 250 * 2 ** this.retries++);
      setTimeout(() => this.connect(), delay);
    };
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

  private sendAnalyze(): void {
    if (!this.current) return;
    this.send({ type: 'analyze', req_id: this.reqId, ...this.current });
  }

  private send(msg: object): void {
    if (this.ws?.readyState === WebSocket.OPEN) this.ws.send(JSON.stringify(msg));
  }
}
