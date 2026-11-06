// WS прогресса задач: /api/v1/jobs/stream (§12).
// Один источник прогресса для панели задач. Переподключение с backoff,
// состояние соединения всегда видно (молчаливого спиннера нет, §18).
import { getToken } from './client';

export type StreamState = 'connecting' | 'open' | 'closed';

export interface JobEvent {
  jobId?: string;
  state: string;
  progress?: number;
  message?: string;
  cost?: number;
}

export class JobsSocket {
  private ws: WebSocket | null = null;
  private retryMs = 1000;
  private closed = false;
  onState: (s: StreamState) => void = () => {};
  onEvent: (e: JobEvent) => void = () => {};

  connect(): void {
    this.closed = false;
    this.open();
  }

  close(): void {
    this.closed = true;
    this.ws?.close();
    this.ws = null;
  }

  private open(): void {
    if (this.closed) return;
    this.onState('connecting');
    const proto = location.protocol === 'https:' ? 'wss' : 'ws';
    const ws = new WebSocket(
      `${proto}://${location.host}/api/v1/jobs/stream?token=${encodeURIComponent(getToken())}`,
    );
    this.ws = ws;
    ws.onopen = () => {
      this.retryMs = 1000;
      this.onState('open');
    };
    ws.onmessage = (msg) => {
      try {
        this.onEvent(JSON.parse(msg.data as string) as JobEvent);
      } catch {
        // Игнорируем мусорные кадры, соединение живо.
      }
    };
    ws.onclose = () => {
      this.ws = null;
      this.onState('closed');
      if (!this.closed) {
        const wait = Math.min(this.retryMs, 15000);
        this.retryMs *= 2;
        setTimeout(() => this.open(), wait);
      }
    };
    ws.onerror = () => ws.close();
  }
}
