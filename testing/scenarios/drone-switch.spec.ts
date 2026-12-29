import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { expect, test } from '@playwright/test';
import { createActor } from '../lib/actors.js';
import { loadConfig } from '../lib/config.js';
import { checkI3DroneMatch } from '../lib/invariants.js';
import { Ledger } from '../lib/ledger.js';
import { checkMarkerAgainstTruth, readMarkerLatLon } from '../lib/map-oracle.js';
import { identifyClip, loadClipReferences, sampleVideoSignature } from '../lib/video-oracle.js';
import { getControlState, resetWorld } from '../lib/world.js';
import { attachKitDrone, createIncidentWithInvite, ensureStackReady, joinActor } from './helpers.js';

const REFS_DIR = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', 'refs');

test('drone-switch: reference-clip fingerprint matches selected drone (I3) and marker matches truth after remove (I4)', async ({ browser }) => {
  const cfg = loadConfig();
  const ledger = new Ledger();
  await ensureStackReady(cfg, true);

  const refs = loadClipReferences(REFS_DIR);
  expect(refs.length, `Expected 4 ffmpeg reference clips in ${REFS_DIR}`).toBeGreaterThanOrEqual(2);

  await resetWorld(cfg, ledger);
  const inc = await createIncidentWithInvite(cfg, 'Drone Switch Scenario');
  const d1Id = await attachKitDrone(cfg, inc.incidentId, inc.ownerCookie, 'drone-1', 'Drone 1');
  await attachKitDrone(cfg, inc.incidentId, inc.ownerCookie, 'drone-2', 'Drone 2');

  const owner = await createActor(browser, 'owner');
  try {
    await joinActor(owner, inc.responderLink, 'Asha', 'Fire');

    const sampleFive = async (label: string) => {
      const video = owner.page.locator(`video[aria-label="${label} video"]`);
      await video.waitFor({ timeout: 15_000 });
      const sigs: number[][] = [];
      for (let i = 0; i < 40 && sigs.length < 5; i++) {
        const s = await sampleVideoSignature(video);
        if (s) {
          const mean = s.reduce((a, b) => a + b, 0) / s.length;
          const variance = s.reduce((a, b) => a + (b - mean) ** 2, 0) / s.length;
          // Skip blank/black initial keyframes before first real decoded frame renders.
          if (variance > 1) sigs.push(s);
        }
        await owner.page.waitForTimeout(350);
      }
      expect(sigs.length, `Could not capture 5 decoded frames for ${label}`).toBe(5);
      return sigs;
    };

    // Drone 1 must match reference clip drone-1 (catches Drone 1 showing Drone 2/3/4).
    const sigs1 = await sampleFive('Drone 1');
    const id1 = identifyClip(sigs1, refs, 0.55);
    expect(id1.clipId, `Drone 1 best score=${id1.bestScore.toFixed(2)} votes=${id1.votes.join(',')}`).toBeTruthy();
    expect(checkI3DroneMatch('drone-1', id1.clipId, 'drone-1')).toBeNull();

    // Switch to Drone 2: must match reference clip drone-2 (catches b04 AND drone-2 showing drone-3!).
    await owner.page.getByRole('tab', { name: 'Drone 2' }).click();
    await owner.page.waitForTimeout(1500);
    const sigs2 = await sampleFive('Drone 2');
    const id2 = identifyClip(sigs2, refs, 0.55);
    expect(id2.clipId, `Drone 2 best score=${id2.bestScore.toFixed(2)} votes=${id2.votes.join(',')}`).toBeTruthy();
    expect(checkI3DroneMatch('drone-2', id2.clipId, 'drone-2')).toBeNull();

    // Remove Drone 1 and verify Drone 2's marker still sits on Drone 2's coordinates (I4).
    const delRes = await fetch(`${cfg.apiUrl}/api/v1/incidents/${inc.incidentId}/drones/${d1Id}`, {
      method: 'DELETE',
      headers: { Cookie: inc.ownerCookie },
    });
    expect(delRes.status).toBe(200);
    await owner.page.getByRole('button', { name: 'Refresh' }).click();
    await owner.page.waitForTimeout(1500);

    const state = await getControlState(cfg);
    const d2Truth = state.drones['drone-2'];
    expect(d2Truth).toBeTruthy();
    const markerPos = await readMarkerLatLon(owner.page, 'drone Drone 2');
    expect(markerPos).not.toBeNull();
    const check = checkMarkerAgainstTruth(
      markerPos!,
      [{ lat: d2Truth!.latitude, lon: d2Truth!.longitude, time: Date.now() }],
      Date.now(),
      30,
      3_000,
    );
    expect(check.ok, `Marker distance ${check.minDistanceM.toFixed(1)} m > 30 m`).toBe(true);
  } finally {
    await owner.close();
  }
});
