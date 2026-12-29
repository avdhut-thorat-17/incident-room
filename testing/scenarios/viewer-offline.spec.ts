import { expect, test } from '@playwright/test';
import { createActor } from '../lib/actors.js';
import { loadConfig } from '../lib/config.js';
import { loadExpectations } from '../lib/expectations.js';
import { controlLink } from '../lib/faults.js';
import { checkI5DeliveryOnce } from '../lib/invariants.js';
import { observeScreen } from '../lib/observe.js';
import { createIncidentWithInvite, ensureStackReady, joinActor } from './helpers.js';

/**
 * Exercises controlLink() queued silent WebSocket stall (no fake packet drops on live TCP).
 */
test('viewer-offline: queued socket stall triggers offline banner and delivers message once on resume (I5)', async ({ browser }) => {
  const cfg = loadConfig();
  const exp = loadExpectations();
  await ensureStackReady(cfg, false);
  const inc = await createIncidentWithInvite(cfg, 'Viewer Stall Scenario');

  const sender = await createActor(browser, 'owner');
  const receiver = await createActor(browser, 'police');

  try {
    const link = await controlLink(receiver.page);
    await joinActor(sender, inc.responderLink, 'Asha', 'Fire');
    await joinActor(receiver, inc.responderLink, 'Vikram', 'Police');

    // Stall downstream frames (queued in memory, not dropped).
    link.stall();
    const msgText = `STALL-FLUSH-${Date.now()}`;
    await sender.page.getByLabel('Message text').fill(msgText);
    await sender.page.getByRole('button', { name: 'Send' }).click();

    // Wait >10s so viewer-link timeout raises the offline banner honestly.
    await receiver.page.waitForTimeout(11_500);
    const duringStall = await observeScreen(receiver.page, 'police');
    expect(duringStall.offlineBannerVisible, 'Expected offline banner after >10s WS stall').toBe(true);
    expect(link.queuedCount(), 'Expected downstream WS frames queued during stall').toBeGreaterThan(0);

    // Flush queued frames; message must arrive exactly once with no duplicates.
    const flushAt = Date.now();
    link.flush();
    await expect(receiver.page.getByRole('log', { name: 'Messages' })).toContainText(msgText, { timeout: 6_000 });
    const afterFlush = await observeScreen(receiver.page, 'police');
    expect(checkI5DeliveryOnce('police', msgText, afterFlush.messages, Date.now() - flushAt, exp)).toBeNull();
  } finally {
    await sender.close();
    await receiver.close();
  }
});
