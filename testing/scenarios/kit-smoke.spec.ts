import fs from 'node:fs';
import path from 'node:path';
import { expect, test } from '@playwright/test';
import { createActor } from '../lib/actors.js';
import { loadConfig } from '../lib/config.js';
import { Ledger } from '../lib/ledger.js';
import { checkMarkerAgainstTruth, readMarkerLatLon } from '../lib/map-oracle.js';
import { sampleVideoSignature } from '../lib/video-oracle.js';
import { getControlState, resetWorld } from '../lib/world.js';
import { attachKitDrone, createIncidentWithInvite, ensureStackReady, joinActor } from './helpers.js';

/**
 * Live starter-kit smoke test (G1 §2.6) + real join-to-picture measurement.
 */
test('kit-smoke: drone-1 WHEP video decodes, map marker matches truth, records join-to-picture time', async ({ browser }) => {
  const cfg = loadConfig();
  const ledger = new Ledger();
  await ensureStackReady(cfg, true);
  await resetWorld(cfg, ledger);

  const inc = await createIncidentWithInvite(cfg, 'Kit WHEP Smoke');
  const attachedRes = await attachKitDrone(cfg, inc.incidentId, inc.ownerCookie, 'drone-1', 'Drone 1');
  expect(attachedRes).toBeTruthy();

  const owner = await createActor(browser, 'owner');
  try {
    const startJoinAt = Date.now();
    await joinActor(owner, inc.responderLink, 'Smoke', 'Ops');

    const video = owner.page.locator('video[aria-label="Drone 1 video"]');
    await video.waitFor({ timeout: 15_000 });

    let sig: number[] | null = null;
    for (let i = 0; i < 30; i++) {
      sig = await sampleVideoSignature(video);
      if (sig) break;
      await owner.page.waitForTimeout(300);
    }
    expect(sig).not.toBeNull();
    expect(sig?.length).toBe(32 * 18);

    const joinToPictureMs = Date.now() - startJoinAt;
    console.log(`[metric] join_to_picture_ms=${joinToPictureMs}`);
    const metricsDir = path.resolve(process.cwd(), 'reports');
    fs.mkdirSync(metricsDir, { recursive: true });
    fs.writeFileSync(
      path.join(metricsDir, 'metrics.json'),
      JSON.stringify({ join_to_picture_ms: joinToPictureMs, measuredAt: new Date().toISOString() }, null, 2),
    );

    await owner.page.locator('[aria-label^="drone Drone 1,"]').waitFor({ timeout: 10_000 });
    const markerPos = await readMarkerLatLon(owner.page, 'drone Drone 1');
    expect(markerPos).not.toBeNull();
    const state = await getControlState(cfg);
    const d1 = state.drones['drone-1'];
    expect(d1).toBeTruthy();

    const check = checkMarkerAgainstTruth(
      markerPos!,
      [{ lat: d1!.latitude, lon: d1!.longitude, time: Date.now() }],
      Date.now(),
      30,
      3_000,
    );
    expect(check.ok).toBe(true);
  } finally {
    await owner.close();
  }
});
