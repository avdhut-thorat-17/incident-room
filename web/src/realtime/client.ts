import { wipeIncidentData } from '../offline/db';
import type { ClientFrame, ServerFrame } from './protocol';
import { useRealtimeStore } from './store';

const PING_INTERVAL_MS = 3_000;
const BASE_BACKOFF_MS = 500;
const MAX_BACKOFF_MS = 10_000;

export function nextBackoffMs(attempt: number, random: () => number = Math.random): number {
  const exp = Math.min(MAX_BACKOFF_MS, BASE_BACKOFF_MS * 2 ** Math.max(0, attempt));
  // Full jitter bounded between 50% and 100% of exp.
  return Math.round(exp * (0.5 + 0.5 * random()));
}

export interface RealtimeClientOptions {
  incidentId: string;
  onBye?: (reason: string) => void;
  wsFactory?: (url: string) => WebSocket;
}

export class RealtimeClient {
  private readonly incidentId: string;
  private readonly onBye?: (reason: string) => void;
  private readonly wsFactory: (url: string) => WebSocket;

  private ws: WebSocket | null = null;
  private pingTimer: ReturnType<typeof setInterval> | null = null;
  private reconnectTimer: ReturnType<typeof setTimeout> | null = null;
  private attempt = 0;
  private stopped = false;

  constructor(opts: RealtimeClientOptions) {
    this.incidentId = opts.incidentId;
    this.onBye = opts.onBye;
    this.wsFactory = opts.wsFactory ?? ((url) => new WebSocket(url));
  }

  start(): void {
    this.stopped = false;
    window.addEventListener('online', this.handleOnline);
    document.addEventListener('visibilitychange', this.handleVisibility);
    this.connect();
  }

  stop(): void {
    this.stopped = true;
    window.removeEventListener('online', this.handleOnline);
    document.removeEventListener('visibilitychange', this.handleVisibility);
    this.clearTimers();
    if (this.ws) {
      this.ws.close(1000, 'client stop');
      this.ws = null;
    }
    useRealtimeStore.getState().setConnected(false);
  }

  sendPosition(pos: {
    lat: number;
    lon: number;
    accuracyM?: number;
    headingDeg?: number;
    fixAgeMs: number;
    source: 'gps' | 'manual';
  }): void {
    this.send({ t: 'position', ...pos });
  }

  sendNetProfile(mode: 'normal' | 'low'): void {
    this.send({ t: 'netprofile', mode });
  }

  private buildUrl(): string {
    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    return `${proto}//${window.location.host}/api/v1/incidents/${this.incidentId}/ws`;
  }

  private connect(): void {
    if (this.stopped) return;
    if (this.ws && (this.ws.readyState === WebSocket.OPEN || this.ws.readyState === WebSocket.CONNECTING)) {
      return;
    }

    const ws = this.wsFactory(this.buildUrl());
    this.ws = ws;

    ws.addEventListener('open', () => {
      if (this.ws !== ws) return;
      this.attempt = 0;
      const store = useRealtimeStore.getState();
      store.setConnected(true);
      store.markServerFrame(Date.now());
      this.send({ t: 'hello', v: 1, lastSeq: store.lastSeq });
      this.send({ t: 'visibility', hidden: document.hidden });
      this.startPing();
    });

    ws.addEventListener('message', (ev) => {
      if (this.ws !== ws || typeof ev.data !== 'string') return;
      this.handleMessage(ev.data);
    });

    ws.addEventListener('close', (ev) => {
      if (this.ws !== ws) return;
      this.ws = null;
      this.clearPing();
      useRealtimeStore.getState().setConnected(false);

      // 4001 = incident closed, 4003 = removed or revoked -> never auto-reconnect (§6.3).
      if (ev.code === 4001 || ev.code === 4003 || this.stopped) {
        return;
      }
      this.scheduleReconnect();
    });

    ws.addEventListener('error', () => {
      // Close event handles reconnect scheduling.
    });
  }

  private handleMessage(raw: string): void {
    let frame: ServerFrame;
    try {
      frame = JSON.parse(raw) as ServerFrame;
    } catch {
      return;
    }

    const now = Date.now();
    const store = useRealtimeStore.getState();
    store.markServerFrame(now);

    switch (frame.t) {
      case 'pong':
        if (typeof frame.t0 === 'number' && typeof frame.serverTime === 'number') {
          store.recordPong(frame.t0, now, frame.serverTime);
        }
        break;
      case 'event':
        if (frame.event) {
          store.applyEvent(frame.event);
          this.send({ t: 'cursor', seq: useRealtimeStore.getState().lastSeq });
        }
        break;
      case 'state':
        if (frame.kind && frame.key !== undefined) {
          store.applyEphemeral(frame.kind, frame.key, frame.ageMs ?? 0, frame.data, now);
        }
        break;
      case 'bye': {
        const reason = frame.reason ?? 'closed';
        store.setBye(reason);
        this.stopped = true;
        this.clearTimers();
        if (reason === 'closed' || reason === 'removed' || reason === 'revoked') {
          void wipeIncidentData(this.incidentId).catch(() => {
            // IndexedDB may be unavailable in restricted contexts.
          });
        }
        this.onBye?.(reason);
        break;
      }
      case 'welcome':
      case 'snapshot':
        break;
    }
  }

  private send(frame: ClientFrame): void {
    if (!this.ws || this.ws.readyState !== WebSocket.OPEN) return;
    this.ws.send(JSON.stringify(frame));
  }

  private startPing(): void {
    this.clearPing();
    this.pingTimer = setInterval(() => {
      this.send({ t: 'ping', t0: Date.now() });
    }, PING_INTERVAL_MS);
  }

  private clearPing(): void {
    if (this.pingTimer !== null) {
      clearInterval(this.pingTimer);
      this.pingTimer = null;
    }
  }

  private clearTimers(): void {
    this.clearPing();
    if (this.reconnectTimer !== null) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }
  }

  private scheduleReconnect(): void {
    if (this.reconnectTimer !== null || this.stopped) return;
    const delay = nextBackoffMs(this.attempt++);
    this.reconnectTimer = setTimeout(() => {
      this.reconnectTimer = null;
      this.connect();
    }, delay);
  }

  private handleOnline = (): void => {
    if (this.stopped) return;
    if (this.reconnectTimer !== null) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }
    this.attempt = 0;
    this.connect();
  };

  private handleVisibility = (): void => {
    if (this.stopped) return;
    this.send({ t: 'visibility', hidden: document.hidden });
    if (!document.hidden && !this.ws) {
      this.handleOnline();
    }
  };
}
