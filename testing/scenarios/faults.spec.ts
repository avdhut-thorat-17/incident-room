import { expect, test } from '@playwright/test';
import { createActor } from '../lib/actors.js';
import { loadConfig } from '../lib/config.js';
import { loadExpectations } from '../lib/expectations.js';
import { ConfirmTracker, checkI1Freshness, checkI2VideoMoving } from '../lib/invariants.js';
import { Ledger } from '../lib/ledger.js';
import { observeScreen } from '../lib/observe.js';
import { isSignatureFrozen, sampleVideoSignature, type SignatureSample } from '../lib/video-oracle.js';
import { clearFaults, injectFault, resetWorld } from '../lib/world.js';
import { attachKitDrone, createIncidentWithInvite, ensureStackReady, joinActor } from './helpers.js';

test('faults: video-freeze never labelled Live (I2), sim-offline ages telemetry (I1), confirmed across 3 samples', async ({ browser }) => {
  const cfg = loadConfig();
  const exp = loadExpectations();
  const ledger = new Ledger();
  await ensureStackReady(cfg, true);
  await resetWorld(cfg, ledger);

  const inc = await createIncidentWithInvite(cfg, 'Fault Freshness Scenario');
  await attachKitDrone(cfg, inc.incidentId, inc.ownerCookie, 'drone-1', 'Drone 1');

  const owner = await createActor(browser, 'owner');
  try {
    await joinActor(owner, inc.responderLink, 'Asha', 'Fire');
    const video = owner.page.locator('video[aria-label="Drone 1 video"]');
    await video.waitFor({ timeout: 15_000 });

    // Confirm initial live video frames before injecting fault (no silent skip!).
    let initialFrame: number[] | null = null;
    for (let i = 0; i < 20; i++) {
      initialFrame = await sampleVideoSignature(video);
      if (initialFrame) break;
      await owner.page.waitForTimeout(400);
    }
    expect(initialFrame, 'Precondition failed: no decoded initial video frame').not.toBeNull();

    // Inject video-freeze for 12 s and assert the stream actually stopped advancing live
    // (either last frame frozen >5s OR MediaMTX path drop produced Disconnected/no decoded frames).
    await injectFault(cfg, ledger, { kind: 'video-freeze', deviceId: 'drone-1', seconds: 12 });
    const samples: SignatureSample[] = [];
    let disconnectedSamples = 0;
    for (let i = 0; i < 16; i++) {
      const sig = await sampleVideoSignature(video);
      if (sig) {
        samples.push({ time: Date.now(), sig });
      }
      const curObs = await observeScreen(owner.page, 'owner');
      if (/disconnected|stale/i.test(curObs.videoBadgeText ?? '')) {
        disconnectedSamples += 1;
      }
      await owner.page.waitForTimeout(550);
    }
    const frozen = isSignatureFrozen(samples, 5_000);
    const streamDropped = disconnectedSamples >= 3;
    expect(
      frozen || streamDropped,
      `video-freeze had no effect (samples=${samples.length}, frozen=${frozen}, disconnectedSamples=${disconnectedSamples})`,
    ).toBe(true);

    const tracker = new ConfirmTracker(exp.confirm_samples);
    let i2Finding = null;
    for (let i = 0; i < exp.confirm_samples; i++) {
      const obs = await observeScreen(owner.page, 'owner');
      const videoLive = /\blive\b/i.test(obs.videoBadgeText ?? '');
      const f = checkI2VideoMoving('Drone 1 video', videoLive ? 'Live' : 'Stale', false);
      if (tracker.observe('i2:drone-1', f !== null)) i2Finding = f;
      await owner.page.waitForTimeout(exp.sample_interval_ms);
    }
    expect(i2Finding).toBeNull();

    // Inject sim-offline for 14 s: marker MUST exist and MUST NOT stay Live across 3 confirm samples.
    await clearFaults(cfg, ledger);
    await owner.page.locator('[aria-label^="drone Drone 1,"]').waitFor({ timeout: 10_000 });
    await injectFault(cfg, ledger, { kind: 'sim-offline', seconds: 14 });
    const offlineAt = Date.now();
    await owner.page.waitForTimeout(13_000);

    let i1Finding = null;
    for (let i = 0; i < exp.confirm_samples; i++) {
      const obsAfter = await observeScreen(owner.page, 'owner');
      const d1Marker = obsAfter.droneMarkers.find((m) => m.name === 'drone Drone 1');
      expect(d1Marker, 'Expected drone Drone 1 marker to remain visible during sim-offline').toBeTruthy();
      const f = checkI1Freshness('telemetry', 'Drone 1', Date.now() - offlineAt, d1Marker!.state, exp);
      if (tracker.observe('i1:drone-1', f !== null)) i1Finding = f;
      await owner.page.waitForTimeout(exp.sample_interval_ms);
    }
    expect(i1Finding).toBeNull();
  } finally {
    await clearFaults(cfg, ledger).catch(() => undefined);
    await owner.close();
  }
});

test('video-stutter: 3 fps stream is marked Delayed or degraded, never Live', async ({ browser }) => {
  const cfg = loadConfig();
  const ledger = new Ledger();
  await ensureStackReady(cfg, true);
  await resetWorld(cfg, ledger);

  const inc = await createIncidentWithInvite(cfg, 'Video Stutter Scenario');
  await attachKitDrone(cfg, inc.incidentId, inc.ownerCookie, 'drone-1', 'Drone 1');

  const owner = await createActor(browser, 'owner');
  try {
    await joinActor(owner, inc.responderLink, 'Asha', 'Fire');
    const video = owner.page.locator('video[aria-label="Drone 1 video"]');
    await video.waitFor({ timeout: 15_000 });

    await injectFault(cfg, ledger, { kind: 'video-stutter', deviceId: 'drone-1' });
    // Wait long enough for 3 s rolling FPS window to see 3 fps (< 10 fps => Delayed).
    await owner.page.waitForTimeout(8_000);

    const obs = await observeScreen(owner.page, 'owner');
    const badge = obs.videoBadgeText ?? '';
    expect(/\blive\b/i.test(badge), `Expected stuttered 3 fps video NOT to be Live, got: "${badge}"`).toBe(false);
  } finally {
    await clearFaults(cfg, ledger).catch(() => undefined);
    await owner.close();
  }
});
