import { expect, test } from '@playwright/test';
import { createActor } from '../lib/actors.js';
import { loadConfig } from '../lib/config.js';
import { checkI10AuditRecord, checkI9ClosedNoLeak } from '../lib/invariants.js';
import { createIncidentWithInvite, ensureStackReady, joinActor } from './helpers.js';

test('close: old session fails (I9) and closed record preserves exact author (I10)', async ({ browser }) => {
  const cfg = loadConfig();
  await ensureStackReady(cfg, false);
  const inc = await createIncidentWithInvite(cfg, 'Close & Audit Scenario');

  const ff = await createActor(browser, 'firefighter');
  try {
    await joinActor(ff, inc.responderLink, 'Priya', 'Fire');
    const msg = `ORDER-AUDIT-${Date.now()}`;
    await ff.page.getByLabel('Message text').fill(msg);
    await ff.page.getByRole('button', { name: 'Send' }).click();
    await expect(ff.page.getByRole('log', { name: 'Messages' })).toContainText(msg, { timeout: 5_000 });

    const cookies = await ff.context.cookies();
    const ffCookie = cookies.map((c) => `${c.name}=${c.value}`).join('; ');

    // Owner closes incident.
    const closeRes = await fetch(`${cfg.apiUrl}/api/v1/incidents/${inc.incidentId}/close`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Cookie: inc.ownerCookie },
      body: JSON.stringify({ confirm: true, reason: 'Contained' }),
    });
    expect(closeRes.status).toBe(200);

    // I9: Old cookie must be rejected immediately on snapshot and messages.
    const snapRes = await fetch(`${cfg.apiUrl}/api/v1/incidents/${inc.incidentId}/snapshot`, {
      headers: { Cookie: ffCookie },
    });
    expect(checkI9ClosedNoLeak('/snapshot', snapRes.status)).toBeNull();

    // I10: Closed report attributes message to exact sender callsign (catches b08).
    const repRes = await fetch(`${cfg.apiUrl}/api/v1/incidents/${inc.incidentId}/review/report`, {
      headers: { Authorization: `Bearer ${cfg.operatorKey}` },
    });
    expect(repRes.status).toBe(200);
    const report = (await repRes.json()) as {
      participants: Array<{ displayName: string; callsign: string }>;
      events: Array<{ type: string; actorCallsign?: string; body: string }>;
    };
    const priya = report.participants.find((p) => p.displayName === 'Priya');
    expect(priya).toBeTruthy();
    const msgEvents = report.events.filter((e) => e.type === 'message.sent' && e.body.includes(msg));
    expect(
      checkI10AuditRecord(
        [{ text: msg, authorCallsign: priya!.callsign }],
        msgEvents.map((e) => ({ text: msg, authorCallsign: e.actorCallsign ?? '' })),
      ),
    ).toBeNull();
  } finally {
    await ff.close();
  }
});
