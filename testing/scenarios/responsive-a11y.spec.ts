import AxeBuilder from '@axe-core/playwright';
import { expect, test } from '@playwright/test';
import { createActor } from '../lib/actors.js';
import { loadConfig } from '../lib/config.js';
import { createIncidentWithInvite, ensureStackReady, joinActor } from './helpers.js';

test('responsive-a11y: phone Acknowledge button is uncovered and axe has no critical issues', async ({ browser }) => {
  const cfg = loadConfig();
  await ensureStackReady(cfg, false);
  const inc = await createIncidentWithInvite(cfg, 'Phone Usability Scenario');

  const owner = await createActor(browser, 'owner');
  const ff = await createActor(browser, 'firefighter'); // 390x844 phone viewport

  try {
    await joinActor(owner, inc.responderLink, 'Asha', 'Fire');
    await joinActor(ff, inc.responderLink, 'Priya', 'Fire');

    // Owner sends an urgent order.
    await owner.page.getByLabel('Priority').selectOption('order');
    await owner.page.getByLabel('Message text').fill('Evacuate North Gate now');
    await owner.page.getByRole('button', { name: 'Send' }).click();

    const ackBtn = ff.page.getByRole('button', { name: 'Acknowledge' });
    await ackBtn.waitFor({ timeout: 8_000 });
    await ackBtn.scrollIntoViewIfNeeded();

    // Responsive occlusion check via elementFromPoint (§7, catches b02).
    const hitSelf = await ackBtn.evaluate((el) => {
      const r = el.getBoundingClientRect();
      const top = document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2);
      return Boolean(top && (top === el || el.contains(top)));
    });
    expect(hitSelf).toBe(true);

    // Accessibility check via @axe-core/playwright (§7).
    const axe = await new AxeBuilder({
      page: ff.page as unknown as ConstructorParameters<typeof AxeBuilder>[0]['page'],
    })
      .withTags(['wcag2a', 'wcag2aa'])
      .analyze();
    const severe = axe.violations.filter((v) => v.impact === 'critical' || v.impact === 'serious');
    expect(severe.map((v) => `${v.id}: ${v.help}`)).toEqual([]);
  } finally {
    await owner.close();
    await ff.close();
  }
});
