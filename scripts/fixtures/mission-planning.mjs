import assert from 'node:assert/strict';
import { expect } from './playwright.mjs';

export async function checkMissionPlanning(planning, fixture) {
  const request = planning.getByRole('button', { name: 'Plan for approval' });
  await expect(request).toHaveCount(0);
  const session = fixture.sessions.find(s => s.id === 'alpha-session');
  session.workflow = 'plan';
  await planning.getByRole('button', { name: 'Refresh' }).click();

  await request.first().click();
  await expect(planning.getByLabel('Mission outcome')).toBeFocused();
  await expect(planning.locator('#notice')).toContainText('Enter the outcome');
  // A background list refresh must not erase the validation error.
  const refresh = planning.getByRole('button', { name: 'Refresh' });
  await refresh.click();
  await expect(refresh).toBeEnabled();
  await expect(planning.locator('#notice')).toContainText('Enter the outcome');
  await planning.getByLabel('Mission outcome').fill('Preserve the draft on reconnect');
  await planning.getByLabel('Acceptance checks').fill('Recover the last edit\n\nShow a pending save');
  await planning.getByLabel('Dependencies and constraints').fill('Reader depends on the draft format.');

  // A still-visible row must recheck the target before sending the brief.
  session.workflow = '';
  await request.first().click();
  await expect(planning.locator('#notice')).toContainText('still in Plan mode');
  const requests = () => fixture.mutations.filter(m =>
    m.method === 'Apply' && m.body.message?.text.includes('Preserve the draft on reconnect'));
  assert.equal(requests().length, 0);

  session.workflow = 'plan';
  // Hold the target check open while the person edits the next draft.
  await planning.locator('body').evaluate(() => {
    const list = lazybox.sessions.list;
    lazybox.sessions.list = async options => {
      lazybox.sessions.list = list;
      await new Promise(resolve => { window.finishTargetCheck = resolve; });
      return list(options);
    };
  });
  await request.first().click();
  await expect.poll(() => planning.locator('body').evaluate(() => typeof window.finishTargetCheck)).toBe('function');
  await planning.getByLabel('Mission outcome').fill('Plan the next objective');
  await planning.locator('body').evaluate(() => window.finishTargetCheck());
  await expect(planning.locator('#result')).toContainText('Requested in');
  await expect(planning.locator('#notice')).toBeHidden();
  assert.equal(requests().length, 1);
  assert.match(requests()[0].body.message.text, /Required acceptance checks\n- Recover the last edit\n- Show a pending save/);
  assert.match(requests()[0].body.message.text, /Dependencies and constraints\nReader depends on the draft format\./);
}
