import assert from 'node:assert/strict';
import { mkdir } from 'node:fs/promises';
import { chromium, expect } from './fixtures/playwright.mjs';
import { collectPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';
import { reviewShot } from './fixtures/review-shot.mjs';
import { startDogfoodSession } from './dogfood-session.mjs';

const session = await startDogfoodSession();
const errors = [];
let browser;
try {
  await mkdir('.cache', { recursive: true });
  browser = await chromium.launch();
  const desktop = await browser.newPage({ viewport: { width: 1366, height: 820 } });
  const mobile = await browser.newPage({ viewport: { width: 390, height: 844 }, hasTouch: true });
  await collectPageErrors(desktop, errors);
  await collectPageErrors(mobile, errors);
  desktop.setDefaultTimeout(10000);
  mobile.setDefaultTimeout(10000);
  await desktop.goto(session.desktop);
  const select = name => desktop.getByRole('combobox', { name, exact: true });
  await select('Workspace').selectOption('beta');
  await select('Session').selectOption('deps');
  const request = desktop.locator('.approval-card');
  await expect(request).toContainText('npm update --save');
  const draft = desktop.getByRole('textbox', { name: 'Message', exact: true });
  await draft.fill('Which packages changed?');
  await reviewShot(desktop, { path: '.cache/handoff-before.png' });

  await mobile.goto(session.mobile);
  await mobile.getByRole('textbox', { name: 'Name this phone' }).fill('Factory phone');
  await mobile.getByRole('button', { name: 'Pair this phone' }).click();
  await mobile.getByRole('button', { name: 'Open inbox' }).click();
  const row = title => mobile.locator('.remote-row').filter({ hasText: title });
  const update = row('Bump dependencies');
  await expect(update).toContainText('npm update --save');
  await update.locator('.remote-row-open').click();
  const approval = mobile.locator('.approval-card');
  await expect(approval).toContainText('npm update --save');
  const allow = approval.getByRole('button', { name: 'Allow once' });
  await allow.scrollIntoViewIfNeeded();
  await expect(allow).toBeInViewport({ ratio: 1 });
  assert.ok(await mobile.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
  await reviewShot(mobile, { path: '.cache/handoff-decision.png' });
  // A menu anchored to the transcript instead of the reply can overlap a decision.
  const menus = mobile.getByRole('button', { name: 'More reply actions' });
  await expect(menus.first()).toBeVisible();
  for (const menu of await menus.all()) {
    const bounds = await menu.evaluate(button => {
      const reply = button.closest('.message').getBoundingClientRect();
      const rect = button.getBoundingClientRect();
      return { inside: rect.top >= reply.top && rect.bottom <= reply.bottom &&
        rect.left >= reply.left && rect.right <= reply.right, width: rect.width, height: rect.height };
    });
    assert.ok(bounds.inside, 'reply actions stay inside their own message');
    assert.ok(bounds.width >= 44 && bounds.height >= 44, 'thumb-sized reply menu');
  }
  await allow.tap();

  const result = 'Updated 14 packages';
  await expect(desktop.locator('.message').filter({ hasText: result })).toBeVisible({ timeout: 10000 });
  await expect(request).toHaveCount(0);
  await expect(draft).toHaveValue('Which packages changed?');
  await expect(desktop.getByRole('button', { name: 'Interrupt', exact: true })).toHaveCount(0);
  await expect(desktop.locator('.chat-status').first()).toContainText('Turn done');
  await reviewShot(desktop, { path: '.cache/handoff-after.png' });
  await mobile.goBack();
  await expect(row('Clean the build cache').getByRole('button', { name: 'Allow' })).toBeVisible();
  await expect(mobile.locator('.group-needs-input')).not.toContainText('Bump dependencies');
  await desktop.reload();
  await expect(desktop.locator('.message').filter({ hasText: result })).toBeVisible();
  await expect(draft).toHaveValue('Which packages changed?');
  await expect(request).toHaveCount(0);
  const decisions = session.fixture.mutations.filter(m => m.method === 'Apply' && m.body.approval);
  assert.deepEqual(decisions.map(m => [m.body.sessionId, m.body.approval.requestId, m.body.approval.decision, m.device]),
    [['deps', 'a-deps', 'DECISION_ACCEPT', [...session.fixture.remote.devices.keys()][0]]]);
  await drainPageErrors(errors);
  assert.deepEqual(errors, []);
  console.log('PASS: one phone decision, desktop result and draft survive reload, unrelated approval still pending.');
} finally {
  try { await browser?.close(); } finally { await session.close(); }
}
