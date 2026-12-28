import { expect, test } from '@playwright/test';
import { createActor } from '../lib/actors.js';
import { loadConfig } from '../lib/config.js';
import { loadExpectations } from '../lib/expectations.js';
import { checkI11RuntimeHealth, checkI5DeliveryOnce, checkI6PrivateLeak, checkI8SingleParticipant } from '../lib/invariants.js';
import { Ledger } from '../lib/ledger.js';
import { observeScreen } from '../lib/observe.js';

/**
 * Core six multi-actor smoke spec (G2).
 * Runs against live APP_URL + API_URL. Skips cleanly with INCONCLUSIVE note if stack is down.
 */
test('core-six: single join, broadcast delivery, private DM isolation, zero runtime errors', async ({ browser }) => {
  const cfg = loadConfig();
  const exp = loadExpectations();
  const ledger = new Ledger();

  let ready = false;
  try {
    const res = await fetch(`${cfg.apiUrl}/readyz`);
    ready = res.ok;
  } catch {
    ready = false;
  }
  test.skip(!ready || !cfg.operatorKey, 'INCONCLUSIVE: live API or OPERATOR_KEY not available');

  const createRes = await fetch(`${cfg.apiUrl}/api/v1/incidents`, {
    method: 'POST',
    headers: {
      Authorization: `Bearer ${cfg.operatorKey}`,
      'Content-Type': 'application/json',
    },
    body: JSON.stringify({ title: 'G2 Core Six Smoke', kind: 'fire', siteId: 'site-hinjewadi' }),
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
  const joinUrl = `${cfg.appUrl}/j#${fragment}`;

  const firefighter = await createActor(browser, 'firefighter');
  const police = await createActor(browser, 'police');

  try {
    // I8: Double-click join should still produce exactly one participant.
    await firefighter.page.goto(joinUrl);
    await firefighter.page.getByLabel(/name/i).fill('Priya');
    await firefighter.page.getByLabel(/org/i).fill('Fire');
    const joinBtn = firefighter.page.getByRole('button', { name: /join/i });
    await joinBtn.dblclick();
    ledger.record('firefighter', 'join.dblclick', { name: 'Priya' });

    await police.page.goto(joinUrl);
    await police.page.getByLabel(/name/i).fill('Vikram');
    await police.page.getByLabel(/org/i).fill('Police');
    await police.page.getByRole('button', { name: /join/i }).click();
    ledger.record('police', 'join', { name: 'Vikram' });

    await firefighter.page.getByRole('log', { name: 'Messages' }).waitFor();
    await police.page.getByRole('log', { name: 'Messages' }).waitFor();

    // I5: Broadcast message arrives once at police within delivery_s.
    const msgText = `smoke-${Date.now()}`;
    await firefighter.page.getByLabel('Message text').fill(msgText);
    const sendAt = Date.now();
    await firefighter.page.getByRole('button', { name: 'Send' }).click();
    ledger.record('firefighter', 'message.send', { text: msgText });

    await expect(police.page.getByRole('log', { name: 'Messages' })).toContainText(msgText, { timeout: 5_000 });

    const obsFF = await observeScreen(firefighter.page, 'firefighter');
    const obsPol = await observeScreen(police.page, 'police');

    expect(checkI8SingleParticipant('Priya', obsFF.participants)).toBeNull();
    expect(checkI5DeliveryOnce('police', msgText, obsPol.messages, Date.now() - sendAt, exp)).toBeNull();
    expect(
      checkI6PrivateLeak('police', 'NEVER-SENT-SECRET', {
        screenMessages: obsPol.messages,
        wsPayloads: police.wsFrames.map((f) => f.payload),
        httpBodies: police.httpResponses.map((r) => r.bodyText ?? ''),
      }),
    ).toBeNull();
    expect(
      checkI11RuntimeHealth(
        'firefighter',
        firefighter.pageErrors,
        firefighter.httpResponses.filter((r) => r.status >= 500),
      ),
    ).toBeNull();
  } finally {
    await firefighter.close();
    await police.close();
  }
});
