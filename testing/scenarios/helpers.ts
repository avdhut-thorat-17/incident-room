import { expect, test } from '@playwright/test';
import type { ActorHandle } from '../lib/actors.js';
import type { HarnessConfig } from '../lib/config.js';

export async function ensureStackReady(cfg: HarnessConfig, needKit = false): Promise<void> {
  let apiOk = false;
  let kitOk = !needKit;
  try {
    apiOk = (await fetch(`${cfg.apiUrl}/readyz`)).ok;
    if (needKit) kitOk = (await fetch(`${cfg.kitUrl}/api/health`)).ok;
  } catch {
    // skip below
  }
  test.skip(!apiOk || !kitOk || !cfg.operatorKey, 'INCONCLUSIVE: API, starter kit, or OPERATOR_KEY unavailable');
}

export interface CreatedIncident {
  incidentId: string;
  ownerCookie: string;
  responderLink: string;
}

export async function createIncidentWithInvite(cfg: HarnessConfig, title: string): Promise<CreatedIncident> {
  const createRes = await fetch(`${cfg.apiUrl}/api/v1/incidents`, {
    method: 'POST',
    headers: { Authorization: `Bearer ${cfg.operatorKey}`, 'Content-Type': 'application/json' },
    body: JSON.stringify({ title, kind: 'fire', siteId: 'site-hinjewadi' }),
  });
  expect(createRes.status).toBe(201);
  const created = (await createRes.json()) as { incident: { id: string } };
  const ownerCookie = createRes.headers.getSetCookie().join('; ');

  const invRes = await fetch(`${cfg.apiUrl}/api/v1/incidents/${created.incident.id}/invites`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Cookie: ownerCookie },
    body: JSON.stringify({ role: 'responder' }),
  });
  expect(invRes.status).toBe(201);
  const inv = (await invRes.json()) as { link: string };
  const fragment = inv.link.split('#')[1];
  expect(fragment).toBeTruthy();

  return {
    incidentId: created.incident.id,
    ownerCookie,
    responderLink: `${cfg.appUrl}/j#${fragment}`,
  };
}

export async function joinActor(actor: ActorHandle, joinUrl: string, name: string, org: string): Promise<void> {
  await actor.page.goto(joinUrl);
  await actor.page.getByLabel(/name/i).fill(name);
  await actor.page.getByLabel(/org/i).fill(org);
  await actor.page.getByRole('button', { name: /join/i }).click();
  await actor.page.getByRole('log', { name: 'Messages' }).waitFor({ timeout: 15_000 });
}

export async function attachKitDrone(
  cfg: HarnessConfig,
  incidentId: string,
  ownerCookie: string,
  externalId: string,
  name: string,
): Promise<string> {
  const res = await fetch(`${cfg.apiUrl}/api/v1/incidents/${incidentId}/drones`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Cookie: ownerCookie },
    body: JSON.stringify({
      externalId,
      name,
      profile: externalId,
      descriptors: [
        { key: 'heartbeat_fresh', label: 'Heartbeat fresh', kind: 'bool' },
        { key: 'gps_satellites', label: 'GPS sats', kind: 'number' },
      ],
    }),
  });
  expect(res.status).toBe(201);
  const body = (await res.json()) as { drone: { id: string } };
  return body.drone.id;
}
