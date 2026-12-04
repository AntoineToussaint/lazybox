import { testViteCache } from './fixtures/vite-cache.mjs';
import { createServer } from './fixtures/vite-cache.mjs';
import react from '@vitejs/plugin-react';
import { webkit, expect } from './fixtures/playwright.mjs';
import { fileURLToPath } from 'node:url';
import { spawn } from 'node:child_process';
import { mkdtemp, readFile, writeFile, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { setTimeout as delay } from 'node:timers/promises';

import assert from 'node:assert/strict';
import { startRunnerFixture } from './fixtures/runner-ui.mjs';
import { collectPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';

const f = await startRunnerFixture();
f.completeGitHub();
f.runner.journalMessages = true;
// The Runner's default is YOLO: a start from an issue must still ask first.
f.runnerSettings.permission = 'yolo';
const server = await createServer({ ...testViteCache(import.meta.url), configFile: false, logLevel: 'error', root: fileURLToPath(new URL('../apps/web', import.meta.url)), plugins: [react()], server: { host: '127.0.0.1', port: 0, proxy: { '/lazybox.bench.v1.RunnerService/': { target: f.url } } } });
const directory = await mkdtemp(join(tmpdir(), 'mission-flow-'));
const endpoint = join(directory, 'endpoint');
const runner = fileURLToPath(new URL('../services/runner/code/', import.meta.url));
let scenario;
let finished;
let startRequest;
const ISSUE = 'https://github.com/fixture-team/api/issues/812';
/** A paste into a field, as the clipboard delivers it. */
const paste = (locator, text) => locator.evaluate((field, value) => {
  const data = new DataTransfer(); data.setData('text/plain', value);
  field.focus();
  field.dispatchEvent(new ClipboardEvent('paste', { clipboardData: data, bubbles: true, cancelable: true }));
}, text);
let browser;
let closing = false;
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
  scenario = spawn(process.execPath, ['../../../scripts/go-test-guard.mjs', '-count=1', '-v', '-run', '^TestIssueMissionDeliversReviewedPullRequest$', '-timeout', '30s', './internal/transport'], {
    cwd: runner, stdio: 'inherit', env: {...process.env, LAZYBOX_TEST_MISSION_ENDPOINT: endpoint}
  });
  finished = new Promise(resolve => scenario.once('exit', (code, signal) => resolve(code ?? signal)));
  let native;
  while (!native) {
    if (scenario.exitCode !== null || scenario.signalCode) throw Error('Mission Runner exited during startup');
    try { native = JSON.parse(await readFile(endpoint, 'utf8')); }
    catch (e) { if (e.code !== 'ENOENT') throw e; await delay(30); }
  }
  // The shell fixture prepared the workspace displayed in the picker. Map it
  // to the real on-disk worktree when the browser submits the start request.
  await page.route(/RunnerService\/(CreateMission|GetMission|ListMissions|UpdateMission|GetArtifact|GetDeliveryOutcome)$/, async route => {
    const req = route.request();
    const method = req.url().split('/').at(-1);
    const body = req.postDataJSON();
    if (method === 'CreateMission') { startRequest = {...body}; body.collectionId = native.workspace; }
    try {
    const response = await route.fetch({url: native.url + new URL(req.url()).pathname, postData: JSON.stringify(body),
      headers: {...req.headers(), authorization: 'Bearer ' + native.token}});
    await route.fulfill({response});
    } catch (err) { if (!closing) errors.push(String(err)); await route.abort().catch(() => {}); }
  });
  await prompt.press('Enter');
  await expect(sheet).toHaveCount(0);
  const request = startRequest;
  assert.equal(request?.startFrom, 'fixture-team/api#812');
  assert.equal(request.preset, 'issue-to-pr');
  assert.equal(request.brief, 'Deliver the refund fix');
  assert.ok(request.collectionId);
  await page.getByRole('navigation', {name:'Pages'}).getByRole('button', {name:'Missions', exact:true}).click();
  await page.locator('.mission-directory-row').first().click();
  const strip = page.getByRole('list', {name:'Mission phases'});
  await expect(strip.getByRole('listitem')).toHaveText(['understand','plan','build','verify','review','deliver','accept']);
  const contract = page.getByRole('region', {name:'Contract approval'});
  await expect(contract).toBeVisible({timeout:10000});
  await expect(page.getByRole('button', {name:'Mission driver', exact:true})).toHaveCount(0);
  await expect(strip.locator('[aria-current=step]')).toHaveText('plan');
  await expect(contract).toContainText('Input parses');
  await expect(contract).toContainText('Implement parser');
  await expect(contract).toContainText('Critique · pass');
  await contract.locator('summary').click();
  await expect(contract.locator('pre')).toContainText('spec.v2');
  await contract.getByRole('button', {name:'Review contract…'}).click();
  await page.getByRole('dialog').getByRole('button', {name:/Approve with/}).click();
  const delivery = page.getByRole('region', {name:'Delivery acceptance'});
  await expect(delivery).toBeVisible({timeout:12000});
  await expect(strip.locator('[aria-current=step]')).toHaveText('accept');
  await expect(delivery).toContainText('Input parses');
  await expect(delivery).toContainText('Review · pass');
  await expect(delivery).toContainText('CI · pass');
  await page.getByRole('tab', {name:'Timeline'}).click();
  const driver = page.getByRole('columnheader', {name:'Driver', exact:true})
    .or(page.locator('.timeline-actor:visible').filter({hasText:/^Mission driver$/}));
  await expect(driver.first()).toBeVisible();
  const gateEvent = page.getByRole('row').filter({hasText:/Waiting for you to accept/}).last();
  await gateEvent.getByRole('button', {name:/Explain event/}).click();
  const causes = page.getByRole('region', {name:'Event cause chain'});
  await expect(causes).toContainText('rules[');
  await expect(causes).toContainText('request_gate');
  await page.getByRole('tab', {name:'Tasks'}).click();
  await delivery.getByRole('button', {name:'Accept delivery'}).click();
  await expect(page.getByText(/Mission accepted ·/)).toBeVisible();
  await page.unrouteAll({behavior:'wait'});
  await drainPageErrors(errors);
  assert.deepEqual(errors, []);
  await page.close();
  await writeFile(endpoint+'.done','accepted');
  assert.equal(await finished, 0);
} finally {
  closing = true;
  if (scenario && scenario.exitCode === null && !scenario.signalCode) scenario.kill();
  if (finished) await finished;
  await browser?.close();
  await server.close();
  await f.close();
  await rm(directory, {recursive:true, force:true});
}
