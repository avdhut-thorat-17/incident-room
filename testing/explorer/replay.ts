import fs from 'node:fs';
import { chromium } from '@playwright/test';
import { createActor, type ActorHandle } from '../lib/actors.js';
import { loadConfig } from '../lib/config.js';
import { checkI11RuntimeHealth, checkI8SingleParticipant } from '../lib/invariants.js';
import { observeScreen } from '../lib/observe.js';
import { executeExplorerAction, type ExplorerAction } from './agent.js';

/**
 * Replays a saved explorer action list TWICE with NO LLM involved (§6).
 * Reports a finding as CONFIRMED only when it reproduces on both runs.
 */
export async function replayToConfirm(joinUrl: string, actionsPath: string): Promise<{
  confirmed: boolean;
  runs: Array<{ reproduced: boolean; reason?: string }>;
}> {
  const cfg = loadConfig();
  const raw = JSON.parse(fs.readFileSync(actionsPath, 'utf8')) as { actions: ExplorerAction[] };
  const runs: Array<{ reproduced: boolean; reason?: string }> = [];

  for (let attempt = 1; attempt <= 2; attempt++) {
    const browser = await chromium.launch({ channel: 'chrome', headless: true });
    const actors: Record<string, ActorHandle> = {
      owner: await createActor(browser, 'owner'),
      firefighter: await createActor(browser, 'firefighter'),
      police: await createActor(browser, 'police'),
    };
    let reproduced = false;
    let reason: string | undefined;

    try {
      for (const [name, handle] of Object.entries(actors)) {
        await handle.page.goto(joinUrl);
        await handle.page.getByLabel(/name/i).fill(`Exp-${name}`);
        await handle.page.getByLabel(/org/i).fill('Fire');
        await handle.page.getByRole('button', { name: /join/i }).click();
        await handle.page.getByRole('log', { name: 'Messages' }).waitFor({ timeout: 10_000 });
      }

      for (const action of raw.actions) {
        await executeExplorerAction(action, actors, cfg, { record: () => undefined });
        for (const [name, handle] of Object.entries(actors)) {
          const obs = await observeScreen(handle.page, name);
          const dup = checkI8SingleParticipant(`Exp-${name}`, obs.participants);
          if (dup) {
            reproduced = true;
            reason = dup.summary;
            break;
          }
          const rt = checkI11RuntimeHealth(
            name,
            handle.pageErrors,
            handle.httpResponses.filter((r) => r.status >= 500),
          );
          if (rt) {
            reproduced = true;
            reason = rt.summary;
            break;
          }
        }
        if (reproduced) break;
      }
    } finally {
      await Promise.all(Object.values(actors).map((a) => a.close()));
      await browser.close();
    }
    runs.push({ reproduced, reason });
  }

  return {
    confirmed: runs.length === 2 && runs.every((r) => r.reproduced),
    runs,
  };
}
