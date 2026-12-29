import { expect, test } from '@playwright/test';
import { createActor } from '../lib/actors.js';
import { loadConfig } from '../lib/config.js';
import { checkI3DroneMatch } from '../lib/invariants.js';
import { checkMarkerAgainstTruth, readMarkerLatLon } from '../lib/map-oracle.js';
import { normalizeSignature, pearsonCorrelation, sampleVideoSignature } from '../lib/video-oracle.js';
import { getControlState } from '../lib/world.js';
import { attachKitDrone, createIncidentWithInvite, ensureStackReady, joinActor } from './helpers.js';

test('drone-switch: switching drone tab changes video stream and keeps markers matched (I3, I4)', async ({ browser }) => {
  const cfg = loadConfig();
  await ensureStackReady(cfg, true);
  const inc = await createIncidentWithInvite(cfg, 'Drone Switch Scenario');
  const d1Id = await attachKitDrone(cfg, inc.incidentId, inc.ownerCookie, 'drone-1', 'Drone 1');
  await attachKitDrone(cfg, inc.incidentId, inc.ownerCookie, 'drone-2', 'Drone 2');

  const owner = await createActor(browser, 'owner');
  try {
    await joinActor(owner, inc.responderLink, 'Asha', 'Fire');

    const waitSig = async (label: string) => {
      const video = owner.page.locator(`video[aria-label="${label} video"]`);
      await video.waitFor({ timeout: 15_000 });
      for (let i = 0; i < 20; i++) {
        const s = await sampleVideoSignature(video);
        if (s) return s;
        await owner.page.waitForTimeout(400);
      }
      return null;
    };

    const sig1 = await waitSig('Drone 1');
    expect(sig1).not.toBeNull();

    // Switch to Drone 2.
    await owner.page.getByRole('tab', { name: 'Drone 2' }).click();
    const sig2 = await waitSig('Drone 2');
    expect(sig2).not.toBeNull();

    // Two distinct clips must NOT have near-identical frame fingerprints (catches b04).
    const corr = pearsonCorrelation(normalizeSignature(sig1!), normalizeSignature(sig2!));
    const matchedForDrone2 = corr > 0.96 ? 'drone-1' : 'drone-2';
    expect(checkI3DroneMatch('drone-2', matchedForDrone2, 'drone-2')).toBeNull();

    // Remove Drone 1 and verify Drone 2's marker still sits on Drone 2's coordinates (catches b03).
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
    expect(check.ok).toBe(true);
  } finally {
    await owner.close();
  }
});
