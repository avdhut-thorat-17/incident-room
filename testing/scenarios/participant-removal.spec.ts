import { expect, test } from '@playwright/test';
import { createActor } from '../lib/actors.js';
import { loadConfig } from '../lib/config.js';
import { haversineMeters, readMarkerLatLon } from '../lib/map-oracle.js';
import { observeScreen } from '../lib/observe.js';
import { createIncidentWithInvite, ensureStackReady, joinActor } from './helpers.js';

const START_POS = { latitude: 18.5613, longitude: 73.6944 };
const MOVED_POS = { latitude: 18.5625, longitude: 73.696 }; // ~215 m NE of START_POS

test('participant-removal: removed user receives neither new messages nor marker moves live or after reload (I6, I9)', async ({ browser }) => {
  const cfg = loadConfig();
  await ensureStackReady(cfg, false);
  const inc = await createIncidentWithInvite(cfg, 'Participant Removal Scenario');

  const owner = await createActor(browser, 'owner');
  const removed = await createActor(browser, 'police');

  try {
    await owner.context.grantPermissions(['geolocation']);
    await owner.context.setGeolocation(START_POS);

    await joinActor(owner, inc.responderLink, 'Asha', 'Fire');
    await joinActor(removed, inc.responderLink, 'Vikram', 'Police');

    // Precondition 1: owner shares live location and removed user actually sees the initial marker.
    await owner.page.getByRole('button', { name: 'Share my location' }).click();
    await removed.page.locator('[aria-label^="person Asha,"]').waitFor({ timeout: 10_000 });
    const startMarkerOnRemoved = await readMarkerLatLon(removed.page, 'person Asha');
    expect(startMarkerOnRemoved, 'Precondition failed: initial person marker position unreadable').not.toBeNull();

    // Precondition 2: baseline message is delivered to the second user before removal.
    const preMsg = `PRE-REMOVE-${Date.now()}`;
    await owner.page.getByLabel('Message text').fill(preMsg);
    await owner.page.getByRole('button', { name: 'Send' }).click();
    await expect(removed.page.getByRole('log', { name: 'Messages' })).toContainText(preMsg, { timeout: 5_000 });

    // Look up Vikram's participant ID via owner session.
    const listRes = await fetch(`${cfg.apiUrl}/api/v1/incidents/${inc.incidentId}/participants`, {
      headers: { Cookie: inc.ownerCookie },
    });
    expect(listRes.status, 'Failed to list participants as owner').toBe(200);
    const listBody = (await listRes.json()) as {
      participants: Array<{ id: string; displayName: string }>;
    };
    const vikram = listBody.participants.find((p) => p.displayName === 'Vikram');
    expect(vikram, 'Precondition failed: Vikram not found in participants list').toBeTruthy();

    // Record WebSocket frame cursor right before removing Vikram.
    const wsCountBeforeRemove = removed.wsFrames.length;
    const httpCountBeforeRemove = removed.httpResponses.length;

    // Owner removes Vikram mid-session.
    const delRes = await fetch(`${cfg.apiUrl}/api/v1/incidents/${inc.incidentId}/participants/${vikram!.id}`, {
      method: 'DELETE',
      headers: { Cookie: inc.ownerCookie },
    });
    expect(delRes.status, 'Owner participant removal returned unexpected status').toBe(200);
    await removed.page.waitForTimeout(1_500);

    // Owner sends a new message after removal.
    const postMsg = `POST-REMOVE-${Date.now()}`;
    await owner.page.getByLabel('Message text').fill(postMsg);
    await owner.page.getByRole('button', { name: 'Send' }).click();
    await expect(owner.page.getByRole('log', { name: 'Messages' })).toContainText(postMsg, { timeout: 5_000 });

    // Owner moves marker ~215 m away and triggers an immediate location publish.
    await owner.context.setGeolocation(MOVED_POS);
    await owner.page.getByRole('button', { name: 'Stop sharing' }).click();
    await owner.page.getByRole('button', { name: 'Share my location' }).click();
    await owner.page.waitForTimeout(2_000);

    const movedMarkerOnOwner = await readMarkerLatLon(owner.page, 'person Asha');
    expect(movedMarkerOnOwner, 'Precondition failed: owner marker unreadable after move').not.toBeNull();
    const movedDistanceM = haversineMeters(startMarkerOnRemoved!, movedMarkerOnOwner!);
    expect(movedDistanceM, `Precondition failed: owner marker moved only ${movedDistanceM.toFixed(1)} m`).toBeGreaterThan(80);

    // Give any leaked live event or position frame time to arrive.
    await removed.page.waitForTimeout(2_500);

    // Live check: removed user's screen and WS stream must receive neither the new message nor the moved position.
    const obsLive = await observeScreen(removed.page, 'police');
    const postWsPayloads = removed.wsFrames.slice(wsCountBeforeRemove).map((f) => f.payload);
    expect(
      obsLive.messages.some((m) => m.includes(postMsg)),
      `Removed user received post-removal message "${postMsg}" live on screen`,
    ).toBe(false);
    expect(
      postWsPayloads.some((p) => p.includes(postMsg)),
      `Removed user received post-removal message "${postMsg}" over live WebSocket`,
    ).toBe(false);

    const postPosLeak = postWsPayloads.some((p) => {
      if (!p.includes('"kind":"position"')) return false;
      try {
        const frame = JSON.parse(p) as { data?: { lat?: number; lon?: number } };
        if (typeof frame.data?.lat !== 'number' || typeof frame.data?.lon !== 'number') return false;
        return haversineMeters(
          { lat: frame.data.lat, lon: frame.data.lon },
          { lat: MOVED_POS.latitude, lon: MOVED_POS.longitude },
        ) < 60;
      } catch {
        return false;
      }
    });
    expect(postPosLeak, 'Removed user received post-removal marker position over live WebSocket').toBe(false);

    const movedMarkerLiveOnRemoved = await readMarkerLatLon(removed.page, 'person Asha').catch(() => null);
    if (movedMarkerLiveOnRemoved) {
      const distToNew = haversineMeters(movedMarkerLiveOnRemoved, {
        lat: MOVED_POS.latitude,
        lon: MOVED_POS.longitude,
      });
      expect(distToNew, `Removed user's marker moved live to new coordinates (${distToNew.toFixed(1)} m away)`).toBeGreaterThan(60);
    }

    // Reload check: removed user must receive neither after reloading the page.
    await removed.page.reload({ waitUntil: 'domcontentloaded' });
    await removed.page.waitForTimeout(2_000);

    const bodyAfterReload = await removed.page.locator('body').innerText();
    const postHttpBodies = removed.httpResponses.slice(httpCountBeforeRemove).map((r) => r.bodyText ?? '');
    expect(bodyAfterReload.includes(postMsg), `Removed user saw "${postMsg}" after reload`).toBe(false);
    expect(
      postHttpBodies.some((b) => b.includes(postMsg)),
      `Removed user received "${postMsg}" in HTTP response after reload`,
    ).toBe(false);

    const markerAfterReload = await readMarkerLatLon(removed.page, 'person Asha').catch(() => null);
    if (markerAfterReload) {
      const distToNewReload = haversineMeters(markerAfterReload, {
        lat: MOVED_POS.latitude,
        lon: MOVED_POS.longitude,
      });
      expect(
        distToNewReload,
        `Removed user's marker showed new coordinates after reload (${distToNewReload.toFixed(1)} m away)`,
      ).toBeGreaterThan(60);
    }
  } finally {
    await owner.close();
    await removed.close();
  }
});
