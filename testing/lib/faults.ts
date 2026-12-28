import type { Page } from '@playwright/test';

export interface LinkController {
  up: boolean;
  stalled: boolean;
  queuedCount: () => number;
  drop: () => Promise<void>;
  restore: () => void;
  stall: () => void;
  flush: () => void;
}

/**
 * Pure frame queue for simulating a silent TCP stall (queue frames and flush later, §4.3).
 * Never drops frames on a live TCP connection (that causes false alarms).
 */
export class FrameQueue<T> {
  private items: T[] = [];
  stalled = false;

  push(item: T, deliver: (v: T) => void): void {
    if (this.stalled) {
      this.items.push(item);
      return;
    }
    deliver(item);
  }

  flush(deliver: (v: T) => void): number {
    this.stalled = false;
    const n = this.items.length;
    const batch = this.items;
    this.items = [];
    for (const item of batch) deliver(item);
    return n;
  }

  get size(): number {
    return this.items.length;
  }
}

/**
 * Intercepts an actor's WebSocket to simulate drops or silent stalls with queue-and-flush (§4.3).
 * Call before page.goto().
 */
export async function controlLink(page: Page): Promise<LinkController> {
  const queue = new FrameQueue<string | Buffer>();
  let activeDrop: (() => Promise<void>) | null = null;
  let deliverDown: (msg: string | Buffer) => void = () => undefined;

  const ctrl: LinkController = {
    up: true,
    stalled: false,
    queuedCount: () => queue.size,
    drop: async () => {
      ctrl.up = false;
      if (activeDrop) await activeDrop();
    },
    restore: () => {
      ctrl.up = true;
    },
    stall: () => {
      ctrl.stalled = true;
      queue.stalled = true;
    },
    flush: () => {
      ctrl.stalled = false;
      queue.flush(deliverDown);
    },
  };

  await page.routeWebSocket(/\/ws(\?|$)/, (ws) => {
    if (!ctrl.up) {
      void ws.close();
      return;
    }
    const server = ws.connectToServer();
    deliverDown = (m) => ws.send(m);

    ws.onMessage((m) => {
      if (!ctrl.stalled) server.send(m);
    });
    server.onMessage((m) => {
      queue.push(m, deliverDown);
    });

    activeDrop = async () => {
      await ws.close();
      await server.close();
    };
  });

  return ctrl;
}

/**
 * Lets the server process the request, then aborts the client response to simulate lost ACK (§4.3).
 */
export async function abortAfterServerAccept(page: Page, urlPattern: string | RegExp = '**/messages'): Promise<void> {
  await page.route(
    urlPattern,
    async (route) => {
      await route.fetch();
      await route.abort('connectionreset');
    },
    { times: 1 },
  );
}
