import { testViteCache } from './fixtures/vite-cache.mjs';
import { createServer } from './fixtures/vite-cache.mjs';
import react from '@vitejs/plugin-react';
import { webkit, expect } from './fixtures/playwright.mjs';
import { fileURLToPath } from 'node:url';

import assert from 'node:assert/strict';
import { startRunnerFixture } from './fixtures/runner-ui.mjs';
import { collectPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';

const f = await startRunnerFixture();
f.completeGitHub();
f.runner.journalMessages = true;
// The Runner's default is YOLO: a start from an issue must still ask first.
f.runnerSettings.permission = 'yolo';
const server = await createServer({ ...testViteCache(import.meta.url), configFile: false, logLevel: 'error', root: fileURLToPath(new URL('../apps/web', import.meta.url)), plugins: [react()], server: { host: '127.0.0.1', port: 0, proxy: { '/lazybox.bench.v1.RunnerService/': { target: f.url } } } });
const since = method => f.mutations.filter(m => m.method === method);
const ISSUE = 'https://github.com/fixture-team/api/issues/812';
/** A paste into a field, as the clipboard delivers it. */
const paste = (locator, text) => locator.evaluate((field, value) => {
  const data = new DataTransfer(); data.setData('text/plain', value);
  field.focus();
  field.dispatchEvent(new ClipboardEvent('paste', { clipboardData: data, bubbles: true, cancelable: true }));
}, text);
let browser;
try {
  await server.listen();
  browser = await webkit.launch();
  const base = `http://127.0.0.1:${server.httpServer.address().port}/?view=workspace`;
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, colorScheme: 'dark' });
  const page = await context.newPage(); page.setDefaultTimeout(15000);
  const errors = []; await collectPageErrors(page, errors);
  await page.goto(`${base}#token=${f.token}`);
  await expect(page.getByRole('region', { name: 'Start' })).toBeVisible();

  // ⌘N, paste the issue's link: a chip, not text.
  await page.keyboard.press('Meta+n');
  const sheet = page.getByRole('dialog', { name: 'New task' });
  const prompt = sheet.getByRole('textbox', { name: 'First message' });
  await expect(prompt).toBeFocused();
  await expect(sheet.getByRole('button', { name: 'From an issue…' })).toBeVisible();
  await paste(prompt, ISSUE);
  const source = sheet.getByRole('group', { name: 'From fixture-team/api#812' });
  await expect(source).toBeVisible();
  await sheet.getByRole('checkbox', {name:'Run as a mission'}).check();
  await prompt.fill('Deliver the refund fix');
  await prompt.press('Enter');
  await expect(sheet).toHaveCount(0);
  const request = f.calls.findLast(c => c.method === 'CreateMission')?.body;
  assert.equal(request?.startFrom, 'fixture-team/api#812');
  assert.equal(request.preset, 'issue-to-pr');
  assert.equal(request.brief, 'Deliver the refund fix');
  assert.ok(request.collectionId);
  await page.getByRole('navigation', {name:'Pages'}).getByRole('button', {name:'Missions', exact:true}).click();
  const strip = page.getByRole('list', {name:'Mission phases'});
  await expect(strip.getByRole('listitem')).toHaveText(['understand','plan','build','verify','review','deliver','accept']);
  await expect(strip.locator('[aria-current=step]')).toHaveText('understand');
  await drainPageErrors(errors);
  assert.deepEqual(errors, []);
} finally {
  await browser?.close();
  await server.close();
  await f.close();
}
