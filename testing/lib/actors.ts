import type { Browser, BrowserContext, Page } from '@playwright/test';

export type ActorName = 'owner' | 'firefighter' | 'police' | 'lateJoiner';

export interface ActorHandle {
  name: ActorName;
  context: BrowserContext;
  page: Page;
  wsFrames: Array<{ time: number; direction: 'in' | 'out'; payload: string }>;
  httpResponses: Array<{ time: number; url: string; status: number; bodyText?: string }>;
  pageErrors: string[];
  consoleErrors: string[];
  close: () => Promise<void>;
}

const VIEWPORTS: Record<ActorName, { width: number; height: number }> = {
  owner: { width: 1280, height: 800 },
  firefighter: { width: 390, height: 844 }, // phone viewport (§7)
  police: { width: 1280, height: 800 },
  lateJoiner: { width: 390, height: 844 },
};

/**
 * Create an isolated browser context per actor with traffic & error capture
 * used by invariants I6 (private leak check) and I11 (page errors / 5xx).
 */
export async function createActor(browser: Browser, name: ActorName): Promise<ActorHandle> {
  const context = await browser.newContext({
    viewport: VIEWPORTS[name],
    serviceWorkers: 'block',
  });
  // Tracing is already started globally by playwright.config.ts (trace: 'on').
  const page = await context.newPage();

  const wsFrames: ActorHandle['wsFrames'] = [];
  const httpResponses: ActorHandle['httpResponses'] = [];
  const pageErrors: string[] = [];
  const consoleErrors: string[] = [];

  page.on('pageerror', (err) => {
    pageErrors.push(err.message);
  });
  page.on('console', (msg) => {
    if (msg.type() === 'error') {
      consoleErrors.push(msg.text());
    }
  });
  page.on('websocket', (ws) => {
    ws.on('framereceived', (ev) => {
      if (typeof ev.payload === 'string') {
        wsFrames.push({ time: Date.now(), direction: 'in', payload: ev.payload });
      }
    });
    ws.on('framesent', (ev) => {
      if (typeof ev.payload === 'string') {
        wsFrames.push({ time: Date.now(), direction: 'out', payload: ev.payload });
      }
    });
  });
  page.on('response', (res) => {
    const url = res.url();
    const status = res.status();
    if (url.includes('/api/')) {
      const rec: ActorHandle['httpResponses'][number] = { time: Date.now(), url, status };
      httpResponses.push(rec);
      const ct = res.headers()['content-type'] ?? '';
      if (ct.includes('json') && status < 500) {
        void res.text().then((txt) => {
          rec.bodyText = txt;
        }).catch(() => undefined);
      }
    }
  });

  return {
    name,
    context,
    page,
    wsFrames,
    httpResponses,
    pageErrors,
    consoleErrors,
    close: async () => {
      await context.close();
    },
  };
}
