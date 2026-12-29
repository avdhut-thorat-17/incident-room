import { expect, test } from '@playwright/test';
import { createActor } from '../lib/actors.js';
import { loadConfig } from '../lib/config.js';
import { loadExpectations } from '../lib/expectations.js';
import { ConfirmTracker, checkI1Freshness } from '../lib/invariants.js';
import { observeScreen } from '../lib/observe.js';
import { createIncidentWithInvite, ensureStackReady, joinActor } from './helpers.js';

const START_POS = { latitude: 18.5613, longitude: 73.6944 };

test('person-freshness: blocking only outbound position frames (pings keep flowing) ages marker off Live (I1)', async ({ browser }) => {
  const cfg = loadConfig();
  const exp = loadExpectations();
  await ensureStackReady(cfg, false);
  const inc = await createIncidentWithInvite(cfg, 'Person Freshness Scenario');

  const sender = await createActor(browser, 'firefighter');
  const viewer = await createActor(browser, 'police');

  let blockPositions = false;
  let blockedPositionCount = 0;
  let forwardedPingCount = 0;

  try {
    await sender.context.grantPermissions(['geolocation']);
    await sender.context.setGeolocation(START_POS);

    // Intercept ONLY outbound position frames once activated; keep pings and all other traffic flowing.
    await sender.page.routeWebSocket(/\/ws(\?|$)/, (ws) => {
      const server = ws.connectToServer();
      server.onMessage((msg) => ws.send(msg));
      ws.onMessage((msg) => {
        if (typeof msg === 'string') {
          try {
            const parsed = JSON.parse(msg) as { t?: string };
            if (parsed.t === 'ping' && blockPositions) {
              forwardedPingCount += 1;
            }
            if (parsed.t === 'position' && blockPositions) {
              blockedPositionCount += 1;
              return;
            }
          } catch {
            // forward unparseable frames untouched
          }
        }
        server.send(msg);
      });
    });

    await joinActor(sender, inc.responderLink, 'Asha', 'Fire');
    await joinActor(viewer, inc.responderLink, 'Vikram', 'Police');

    // Precondition: sender shares location and viewer sees Asha's marker start as Live.
    await sender.page.getByRole('button', { name: 'Share my location' }).click();
    await viewer.page.locator('[aria-label^="person Asha,"]').waitFor({ timeout: 10_000 });

    let sawInitialLive = false;
    for (let i = 0; i < 10; i++) {
      const obs = await observeScreen(viewer.page, 'police');
      const m = obs.personMarkers.find((mk) => mk.name === 'person Asha');
      if (m && m.state.toLowerCase() === 'live') {
        sawInitialLive = true;
        break;
      }
      await viewer.page.waitForTimeout(400);
    }
    expect(sawInitialLive, 'Precondition failed: person Asha marker never appeared as Live on viewer screen').toBe(true);

    // Block only outbound position frames from Asha while pings keep flowing.
    blockPositions = true;
    const blockedAt = Date.now();
    const waitMs = (exp.freshness_s.person.live + exp.grace_s + 2) * 1000;
    await viewer.page.waitForTimeout(waitMs);

    // Ensure the fault actually took effect and pings stayed healthy (cannot pass silently).
    expect(blockedPositionCount, 'Precondition failed: no outbound position frames were blocked during wait window').toBeGreaterThan(0);
    expect(forwardedPingCount, 'Precondition failed: keepalive pings stopped flowing while blocking positions').toBeGreaterThanOrEqual(3);

    // Apply I1 to person Asha's marker across confirm_samples consecutive samples.
    const tracker = new ConfirmTracker(exp.confirm_samples);
    let i1Finding = null;
    for (let i = 0; i < exp.confirm_samples; i++) {
      const obs = await observeScreen(viewer.page, 'police');
      const marker = obs.personMarkers.find((mk) => mk.name === 'person Asha');
      expect(marker, 'Expected person Asha marker to remain visible on viewer screen for freshness check').toBeTruthy();
      const f = checkI1Freshness('person', 'Asha', Date.now() - blockedAt, marker!.state, exp);
      if (tracker.observe('i1:person:Asha', f !== null)) i1Finding = f;
      await viewer.page.waitForTimeout(exp.sample_interval_ms);
    }
    expect(i1Finding).toBeNull();
  } finally {
    await sender.close();
    await viewer.close();
  }
});
