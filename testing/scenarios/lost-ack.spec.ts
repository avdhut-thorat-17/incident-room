import { expect, test } from '@playwright/test';
import { createActor } from '../lib/actors.js';
import { loadConfig } from '../lib/config.js';
import { loadExpectations } from '../lib/expectations.js';
import { abortAfterServerAccept } from '../lib/faults.js';
import { checkI5DeliveryOnce, checkI7NoFalseSuccess } from '../lib/invariants.js';
import { observeScreen } from '../lib/observe.js';
import { createIncidentWithInvite, ensureStackReady, joinActor } from './helpers.js';

test('lost-ack: retry after lost HTTP response does not duplicate (I5)', async ({ browser }) => {
  const cfg = loadConfig();
  const exp = loadExpectations();
  await ensureStackReady(cfg, false);
  const inc = await createIncidentWithInvite(cfg, 'Lost Ack Scenario');

  const ff = await createActor(browser, 'firefighter');
  const pol = await createActor(browser, 'police');

  try {
    await joinActor(ff, inc.responderLink, 'Priya', 'Fire');
    await joinActor(pol, inc.responderLink, 'Vikram', 'Police');

    // Server accepts the POST, then connection resets before client gets response (§4.3).
    await abortAfterServerAccept(ff.page, '**/messages');

    const text = `LOST-ACK-${Date.now()}`;
    await ff.page.getByLabel('Message text').fill(text);
    const sentAt = Date.now();
    await ff.page.getByRole('button', { name: 'Send' }).click();

    await expect(pol.page.getByRole('log', { name: 'Messages' })).toContainText(text, { timeout: 6_000 });
    await ff.page.waitForTimeout(1000);

    const obsPol = await observeScreen(pol.page, 'police');
    expect(checkI5DeliveryOnce('police', text, obsPol.messages, Date.now() - sentAt, exp)).toBeNull();
  } finally {
    await ff.close();
    await pol.close();
  }
});

test('send-failure: server rejection must not show Sent (I7)', async ({ browser }) => {
  const cfg = loadConfig();
  await ensureStackReady(cfg, false);
  const inc = await createIncidentWithInvite(cfg, 'Send Failure Scenario');

  const ff = await createActor(browser, 'firefighter');
  try {
    await joinActor(ff, inc.responderLink, 'Priya', 'Fire');
    await ff.page.route('**/messages', (route) => route.fulfill({ status: 503, body: '{"error":{"code":"down","message":"down"}}' }));

    const text = `FAIL-SEND-${Date.now()}`;
    await ff.page.getByLabel('Message text').fill(text);
    await ff.page.getByRole('button', { name: 'Send' }).click();
    await ff.page.waitForTimeout(1000);

    const statusText = (await ff.page.locator('[role="status"]').allTextContents()).join(' ');
    const shownAsSent = /\bsent\b/i.test(statusText) && !/not sent yet/i.test(statusText);
    expect(checkI7NoFalseSuccess('firefighter', text, shownAsSent, false)).toBeNull();
  } finally {
    await ff.close();
  }
});
