import { expect, test } from '@playwright/test';
import { createActor } from '../lib/actors.js';
import { loadConfig } from '../lib/config.js';
import { checkMarkerAgainstTruth, readMarkerLatLon } from '../lib/map-oracle.js';
import { sampleVideoSignature } from '../lib/video-oracle.js';
import { getControlState } from '../lib/world.js';

/**
 * Live starter-kit smoke test (G1 §2.6):
 * Attaches drone-1 via our bridge, opens Incident Room in real Google Chrome,
 * verifies H.264 WHEP frames decode and the drone marker sits within 30 m of truth.
 */
test('kit-smoke: drone-1 WHEP video decodes and map marker matches kit truth', async ({ browser }) => {
  const cfg = loadConfig();
  let kitOk = false;
  let apiOk = false;
  try {
    kitOk = (await fetch(`${cfg.kitUrl}/api/health`)).ok;
    apiOk = (await fetch(`${cfg.apiUrl}/readyz`)).ok;
  } catch {
    // skip below
  }
  test.skip(!kitOk || !apiOk || !cfg.operatorKey, 'INCONCLUSIVE: starter kit, API, or OPERATOR_KEY unavailable');

  const createRes = await fetch(`${cfg.apiUrl}/api/v1/incidents`, {
    method: 'POST',
    headers: { Authorization: `Bearer ${cfg.operatorKey}`, 'Content-Type': 'application/json' },
    body: JSON.stringify({ title: 'Kit WHEP Smoke', kind: 'fire', siteId: 'site-hinjewadi' }),
  });
  expect(createRes.status).toBe(201);
  const created = (await createRes.json()) as { incident: { id: string } };
  const ownerCookie = createRes.headers.getSetCookie().join('; ');

  const attachRes = await fetch(`${cfg.apiUrl}/api/v1/incidents/${created.incident.id}/drones`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Cookie: ownerCookie },
    body: JSON.stringify({
      externalId: 'drone-1',
      name: 'Drone 1',
      profile: 'drone-1',
      descriptors: [
        { key: 'heartbeat_fresh', label: 'Heartbeat fresh', kind: 'bool' },
        { key: 'gps_satellites', label: 'GPS sats', kind: 'number' },
      ],
    }),
  });
  expect(attachRes.status).toBe(201);
  const attached = (await attachRes.json()) as { simStarted: boolean };
  expect(attached.simStarted).toBe(true);

  const invRes = await fetch(`${cfg.apiUrl}/api/v1/incidents/${created.incident.id}/invites`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Cookie: ownerCookie },
    body: JSON.stringify({ role: 'responder' }),
  });
  const inv = (await invRes.json()) as { link: string };
  const fragment = inv.link.split('#')[1];

  const owner = await createActor(browser, 'owner');
  try {
    await owner.page.goto(`${cfg.appUrl}/j#${fragment}`);
    await owner.page.getByLabel(/name/i).fill('Smoke');
    await owner.page.getByLabel(/org/i).fill('Ops');
    await owner.page.getByRole('button', { name: /join/i }).click();

    const video = owner.page.locator('video[aria-label="Drone 1 video"]');
    await video.waitFor({ timeout: 15_000 });

    // Confirm real H.264 WHEP frames decode and produce a non-null 32x18 fingerprint.
    let sig: number[] | null = null;
    for (let i = 0; i < 20; i++) {
      sig = await sampleVideoSignature(video);
      if (sig) break;
      await owner.page.waitForTimeout(500);
    }
    expect(sig).not.toBeNull();
    expect(sig?.length).toBe(32 * 18);

    // Wait briefly for marker to render and check unprojected coordinates against kit truth.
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
