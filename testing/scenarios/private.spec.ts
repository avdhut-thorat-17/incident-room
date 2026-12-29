import { expect, test } from '@playwright/test';
import { createActor } from '../lib/actors.js';
import { loadConfig } from '../lib/config.js';
import { checkI6PrivateLeak } from '../lib/invariants.js';
import { observeScreen } from '../lib/observe.js';
import { createIncidentWithInvite, ensureStackReady, joinActor } from './helpers.js';

test('private: direct message never reaches third party live or after reload (I6)', async ({ browser }) => {
  const cfg = loadConfig();
  await ensureStackReady(cfg, false);
  const inc = await createIncidentWithInvite(cfg, 'DM Privacy Scenario');

  const sender = await createActor(browser, 'owner');
  const recipient = await createActor(browser, 'police');
  const outsider = await createActor(browser, 'lateJoiner');

  try {
    await joinActor(sender, inc.responderLink, 'Asha', 'Fire');
    await joinActor(recipient, inc.responderLink, 'Vikram', 'Police');
    await joinActor(outsider, inc.responderLink, 'Mira', 'Utility');

    // Wait for sender's participant selector to populate Vikram.
    const sendTo = sender.page.getByLabel('Send to');
    await expect(sendTo).toContainText('Vikram', { timeout: 10_000 });
    const vikramVal = await sendTo.evaluate((el) => {
      const sel = el as HTMLSelectElement;
      const opt = [...sel.options].find((o) => o.textContent?.includes('Vikram'));
      return opt?.value ?? '';
    });
    expect(vikramVal).not.toBe('');

    const secret = `PRIVATE-DM-${Date.now()}`;
    await sendTo.selectOption(vikramVal);
    await sender.page.getByLabel('Message text').fill(secret);
    await sender.page.getByRole('button', { name: 'Send' }).click();

    // Recipient receives the DM live.
    await expect(recipient.page.getByRole('log', { name: 'Messages' })).toContainText(secret, { timeout: 5_000 });

    // Outsider reloads — must never see the secret live OR after reload (I6, catches b07).
    await outsider.page.reload();
    await outsider.page.getByRole('log', { name: 'Messages' }).waitFor({ timeout: 10_000 });
    await outsider.page.waitForTimeout(1000);

    const obsOut = await observeScreen(outsider.page, 'lateJoiner');
    const leak = checkI6PrivateLeak('lateJoiner', secret, {
      screenMessages: obsOut.messages,
      wsPayloads: outsider.wsFrames.map((f) => f.payload),
      httpBodies: outsider.httpResponses.map((r) => r.bodyText ?? ''),
    });
    expect(leak).toBeNull();
  } finally {
    await sender.close();
    await recipient.close();
    await outsider.close();
  }
});
