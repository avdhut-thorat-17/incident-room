import { expect, test } from '@playwright/test';
import { createActor } from '../lib/actors.js';
import { loadConfig } from '../lib/config.js';
import { loadExpectations } from '../lib/expectations.js';
import { checkI1Freshness, checkI2VideoMoving } from '../lib/invariants.js';
import { Ledger } from '../lib/ledger.js';
import { observeScreen } from '../lib/observe.js';
import { isSignatureFrozen, sampleVideoSignature, type SignatureSample } from '../lib/video-oracle.js';
import { clearFaults, injectFault } from '../lib/world.js';
import { attachKitDrone, createIncidentWithInvite, ensureStackReady, joinActor } from './helpers.js';

test('faults: video-freeze is never labelled Live (I2) and sim-offline ages telemetry (I1)', async ({ browser }) => {
  const cfg = loadConfig();
  const exp = loadExpectations();
  const ledger = new Ledger();
  await ensureStackReady(cfg, true);
  await clearFaults(cfg, ledger);

  const inc = await createIncidentWithInvite(cfg, 'Fault Freshness Scenario');
  await attachKitDrone(cfg, inc.incidentId, inc.ownerCookie, 'drone-1', 'Drone 1');

  const owner = await createActor(browser, 'owner');
  try {
    await joinActor(owner, inc.responderLink, 'Asha', 'Fire');
    const video = owner.page.locator('video[aria-label="Drone 1 video"]');
    await video.waitFor({ timeout: 15_000 });

    // Inject video-freeze for 12 s and sample frame signatures.
    await injectFault(cfg, ledger, { kind: 'video-freeze', deviceId: 'drone-1', seconds: 12 });
    const samples: SignatureSample[] = [];
    for (let i = 0; i < 14; i++) {
      const sig = await sampleVideoSignature(video);
      if (sig) samples.push({ time: Date.now(), sig });
      await owner.page.waitForTimeout(600);
    }

    const frozen = isSignatureFrozen(samples, 5_000);
    const obsVideo = await observeScreen(owner.page, 'owner');
    const videoLive = /\blive\b/i.test(obsVideo.videoBadgeText ?? '');
    if (frozen) {
      expect(checkI2VideoMoving('Drone 1 video', videoLive ? 'Live' : 'Stale', false)).toBeNull();
    }

    // Clear video fault, then inject sim-offline for 14 s -> telemetry must NOT stay Live (catches b05).
    await clearFaults(cfg, ledger);
    await injectFault(cfg, ledger, { kind: 'sim-offline', seconds: 14 });
    const offlineAt = Date.now();
    await owner.page.waitForTimeout(13_000);

    const obsAfter = await observeScreen(owner.page, 'owner');
    const d1Marker = obsAfter.droneMarkers.find((m) => m.name === 'drone Drone 1');
    if (d1Marker) {
      expect(checkI1Freshness('telemetry', 'Drone 1', Date.now() - offlineAt, d1Marker.state, exp)).toBeNull();
    }
  } finally {
    await clearFaults(cfg, ledger).catch(() => undefined);
    await owner.close();
  }
});
