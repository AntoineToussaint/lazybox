// Lessons (Compound Engineering) asks on close (EXTENSIONS.md, "Lessons"),
// against the fake Runner, in WebKit (TEST_CHROMIUM=1 for Chromium): while the
// extension is off, the Archive workspace, Delete workspace and Archive
// conversation dialogs and the menus are as before; once it is on, each
// dialog offers an unchecked Compound Engineering option, which opens the review
// conversation and leaves the work as it is; the review's bar reopens the
// close's dialog, without offering the review again; "Compound Engineering Session" in
// the workspace and conversation menus starts a review at any time; and a
// review's report stays listed once its workspace is deleted.
import {createServer, testViteCache} from './fixtures/vite-cache.mjs';
import react from '@vitejs/plugin-react';
import {webkit, chromium, expect} from './fixtures/playwright.mjs';
import {fileURLToPath} from 'node:url';
import assert from 'node:assert/strict';
import {startRunnerFixture} from './fixtures/runner-ui.mjs';
import {collectPageErrors, drainPageErrors} from './fixtures/page-errors.mjs';
import {reviewShot} from './fixtures/review-shot.mjs';
import {mkdir} from 'node:fs/promises';

const f = await startRunnerFixture();
const now = Date.now();
const source = f.openEvents('alpha-session');
source.push({type:'operation_accepted',text:'Check the fixture reset.'});
source.push({type:'message_delta',text:'Verified the reset.\n\n**Lesson learned** Clarify the reset order in `checks/AGENTS.md`.'});
source.push({type:'turn_ended',status:'completed'});
f.sessions.push({id: 'parser-session', collectionId: 'alpha', workId: 'alpha', profileId: 'claude-default', workingDirectory: '/fixture/collections/alpha', title: 'Refactor the parser', status: 'done', capabilities: {files: true}, pending: [], permission: 'ask', createdAtUnixMillis: String(now - 3_600_000)});
const started = () => f.mutations.filter(m => m.method === 'StartLessonReview').map(({body}) => ({collectionId: body.collectionId, sessionId: body.sessionId || '', close: body.close || ''}));
const server = await createServer({...testViteCache(import.meta.url), configFile: false, logLevel: 'error', root: fileURLToPath(new URL('../apps/web', import.meta.url)), plugins: [react()], server: {host: '127.0.0.1', port: 0, proxy: {'/lazybox.bench.v1.RunnerService/': {target: f.url}}}});
let browser;
try {
  await server.listen();
  browser = await (process.env.TEST_CHROMIUM ? chromium : webkit).launch({headless: true});
  const page = await browser.newPage({viewport: {width: 1400, height: 900}});
  const errors = await collectPageErrors(page);
  page.setDefaultTimeout(15000);
  await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&collection=alpha&session=alpha-session#token=${f.token}`);
  const workspaces = page.locator('.panel-collections');
  const menu = page.locator('.context-menu[data-depth="0"]');
  const panel = page.getByRole('dialog', {name: 'Lessons', exact: true});
  const dismiss = async () => {
    await panel.getByRole('button', {name: 'Close Lessons', exact: true}).click();
    await expect(panel).toHaveCount(0);
    await expect(page.locator('.panel-agents')).not.toContainText('Lessons from');
    await expect(workspaces.locator('.conversation-row').filter({hasText:'Lessons from'})).toHaveCount(0);
    await expect(page.locator('.panel-chat').filter({hasText:'Lessons from'})).toHaveCount(0);
  };
  const offer = dialog => dialog.getByRole('checkbox', {name: /Compound Engineering/});
  const chooseReview = async dialog => {
    await expect(offer(dialog)).not.toBeChecked();
    const before = started().length;
    await offer(dialog).check();
    assert.equal(started().length, before);
    await dialog.getByRole('button', {name: 'Start review', exact:true}).click();
  };
  const archiveWorkspace = page.getByRole('dialog', {name: 'Archive workspace?', exact: true});
  const deleteWorkspace = page.getByRole('dialog', {name: 'Delete workspace', exact: true});
  const archiveConversation = page.getByRole('dialog', {name: 'Archive conversation', exact: true});
  const workspaceAction = async (name, action) => { await page.getByLabel(`Actions for ${name}`, {exact: true}).click(); await page.getByRole('button', {name: action, exact: true}).click(); };
  const parser = workspaces.locator('.workspace-conversations .conversation-row').filter({hasText: 'Refactor the parser'});
  const parserMenu = async () => { await parser.locator('.conversation-link').click({button: 'right'}); await expect(menu).toBeVisible(); };
  await expect(parser).toBeVisible();

  const chat = page.locator('.embedded-chat:visible').first();
  const badge = chat.locator('p[data-agent-highlight="lesson"]');
  await expect(badge.locator('strong')).toHaveText('Lesson learned');
  // RichContent turns inline paths into file buttons when the file opener is available.
  await expect(badge.locator('code, button.inline-file')).toHaveText('checks/AGENTS.md');
  await expect(badge).toHaveCSS('border-left-width','3px');
  const summary = chat.locator('.completion summary');
  await summary.click();
  await expect(chat.getByRole('button',{name:/Lesson learned.*reset order/})).toBeVisible();
  const review = chat.getByRole('button',{name:'Review lessons',exact:true});
  await expect(review).toHaveCount(0);
  await summary.click();

  // ---- Off: every close is as before, and no menu offers a review.
  await workspaceAction('Beta release', 'Archive workspace…');
  await expect(archiveWorkspace).toBeVisible();
  await expect(offer(archiveWorkspace)).toHaveCount(0);
  await archiveWorkspace.locator('footer').getByRole('button', {name: 'Cancel', exact: true}).click();
  await workspaceAction('Beta release', 'Delete workspace…');
  await expect(deleteWorkspace).toContainText('running session');
  await expect(offer(deleteWorkspace)).toHaveCount(0);
  await deleteWorkspace.locator('footer').getByRole('button', {name: 'Cancel', exact: true}).click();
  await parserMenu();
  await expect(menu.getByRole('menuitem', {name: 'Compound Engineering Session'})).toHaveCount(0);
  await menu.getByRole('menuitem', {name: /^Archive…/}).click();
  await expect(archiveConversation).toBeVisible();
  await expect(offer(archiveConversation)).toHaveCount(0);
  await archiveConversation.locator('footer').getByRole('button', {name: 'Cancel', exact: true}).click();
  await workspaces.locator('.workspace-row', {hasText: 'Alpha feature'}).click({button: 'right'});
  await expect(menu.getByRole('menuitem', {name: 'Compound Engineering Session'})).toHaveCount(0);
  await page.keyboard.press('Escape');
  assert.deepEqual(started(), [], 'nothing asked for a review while Lessons is off');

  // ---- On: Delete workspace offers the review; choosing it opens the review and deletes nothing.
  await f.extensions.handle('InstallExampleExtension', {example: 'compound-engineering'});
  await f.extensions.handle('ApproveExtension', {id: 'compound-engineering', grants: ['review:archives']});
  // The window learns the extension is on (its next extensions poll): the workspace menu offers the review.
  await expect.poll(async () => { await workspaces.locator('.workspace-row', {hasText: 'Alpha feature'}).click({button: 'right'}); const found = await menu.getByRole('menuitem', {name: 'Compound Engineering Session'}).count(); await page.keyboard.press('Escape'); await expect(menu).toHaveCount(0); return found; }).toBe(1);
  await summary.click();
  await expect(review).toBeVisible();
  assert.deepEqual(started(), [], 'a highlight never starts a review on its own');
  await review.click();
  await expect(panel).toContainText('Lessons from');
  assert.deepEqual(started(), [{collectionId:'alpha',sessionId:'alpha-session',close:''}]);
  await dismiss();
  // ⌘K reviews the page's conversation.
  const palette = page.getByRole('dialog', {name: 'Command palette'});
  await page.keyboard.press('Meta+k');
  await palette.getByRole('combobox', {name: 'Search commands'}).fill('>Compound Engineering Session');
  await palette.getByRole('option', {name: /Compound Engineering Session/}).click();
  await expect.poll(() => started().at(-1)).toEqual({collectionId: 'alpha', sessionId: 'alpha-session', close: ''});
  await expect(panel).toContainText('Lessons from');
  await dismiss();
  await workspaceAction('Beta release', 'Delete workspace…');
  await expect(offer(deleteWorkspace)).toBeVisible();
  await deleteWorkspace.getByRole('button', {name:'Check all'}).click();
  await expect(offer(deleteWorkspace)).not.toBeChecked();
  await deleteWorkspace.getByLabel(/Stop .* active session/).uncheck();
  await expect(deleteWorkspace.getByRole('button', {name:'Delete workspace', exact:true})).toBeDisabled();
  await mkdir('.cache', {recursive: true});
  await reviewShot(page, {path: '.cache/lesson-review-offer.png'});
  await chooseReview(deleteWorkspace);
  await expect(deleteWorkspace).toHaveCount(0);
  assert.deepEqual(started().at(-1), {collectionId: 'beta', sessionId: '', close: 'delete_workspace'});
  const bar = page.getByRole('region', {name: 'Finish closing the reviewed work'}).filter({visible: true});
  await expect(bar).toContainText('Finish closing “Beta release”');
  await reviewShot(page, {path: '.cache/lesson-review-bar.png'});
  await expect(panel).toContainText('Lessons from Beta release');
  await expect(workspaces.locator('.workspace-row', {hasText: 'Beta release'})).toBeVisible();
  assert.equal(f.mutations.some(m => m.method === 'ScheduleDeletion'), false, 'the workspace waits for the review');
  // The bar finishes the close: the same dialog, without offering the review again.
  await bar.getByRole('button', {name: 'Delete workspace…', exact: true}).click();
  await expect(deleteWorkspace).toContainText('Beta release');
  await expect(offer(deleteWorkspace)).toHaveCount(0);
  await deleteWorkspace.locator('footer').getByRole('button', {name: 'Cancel', exact: true}).click();

  await dismiss();
  const savedReview = f.sessions.find(s => s.lessonReview?.collectionId === 'beta');
  // An actionable Lessons row may surface in Agents, but must not
  // create a regular chat tab or split from its context menu.
  const tabsBefore = await page.locator('.panel-chat').count();
  Object.assign(savedReview, {status:'failed', busy:false});
  const lessonRow = page.locator('.panel-agents .agent-row', {hasText:'Lessons from Beta release'});
  await lessonRow.click({button:'right',timeout:15000});
  await expect(menu.getByRole('menuitem',{name:/^Open beside|^Open below|^Open in new tab/})).toHaveCount(0);
  await menu.getByRole('menuitem',{name:/^Open( |$)/}).first().click();
  await expect(panel).toContainText('Lessons from Beta release');
  await panel.getByRole('button',{name:'Close Lessons',exact:true}).click();
  await expect(page.locator('.panel-chat')).toHaveCount(tabsBefore);
  Object.assign(savedReview, {closed:true, busy:false, status:'done'});
  // Simulate a restarted Runner that only lists the review in saved history.
  await page.route('**/Info', async route => {
    const response = await route.fetch();
    const data = await response.json();
    await route.fulfill({response, json:{...data,sessions:data.sessions.filter(s => s.id !== savedReview.id)}});
  });
  await page.reload();
  await expect(parser).toBeVisible();
  // The ordinary workspace menu must also remember the review across closes.
  await workspaceAction('Beta release', 'Delete workspace…');
  await expect(deleteWorkspace).toContainText('running session');
  await expect(offer(deleteWorkspace)).toHaveCount(0);
  await expect(deleteWorkspace.getByRole('button', {name:'Delete workspace', exact:true})).toBeDisabled();
  await deleteWorkspace.locator('footer').getByRole('button', {name: 'Cancel', exact: true}).click();
  await workspaceAction('Beta release', 'Archive workspace…');
  await expect(archiveWorkspace).toBeVisible();
  await expect(offer(archiveWorkspace)).toHaveCount(0);
  await archiveWorkspace.locator('footer').getByRole('button', {name: 'Cancel', exact: true}).click();
  // ---- Archive conversation: the review of that conversation, and its bar archives it.
  await parserMenu();
  await menu.getByRole('menuitem', {name: /^Archive…/}).click();
  await chooseReview(archiveConversation);
  await expect(archiveConversation).toHaveCount(0);
  assert.deepEqual(started().at(-1), {collectionId: 'alpha', sessionId: 'parser-session', close: 'archive_conversation'});
  assert.equal(f.pins.some(p => p.method === 'ArchiveConversation'), false, 'the conversation waits for the review');
  await expect(bar).toContainText('Finish closing “Refactor the parser”');
  await bar.getByRole('button', {name: 'Archive conversation…', exact: true}).click();
  await expect(archiveConversation).toContainText('Refactor the parser');
  await expect(offer(archiveConversation)).toHaveCount(0);
  await archiveConversation.getByRole('button', {name: 'Archive', exact: true}).click();
  await expect(archiveConversation).toHaveCount(0);
  assert.deepEqual(f.pins.filter(p => p.method === 'ArchiveConversation').map(p => p.body), [{sessionId: 'parser-session', archived: true}]);

  await expect(panel).toHaveCount(0);
  await expect(parser).toHaveCount(0);
  // ---- Archive workspace offers it too; its bar reopens the archive, which ends the review first.
  await workspaceAction('Alpha feature', 'Archive workspace…');
  await chooseReview(archiveWorkspace);
  await expect(archiveWorkspace).toHaveCount(0);
  assert.deepEqual(started().at(-1), {collectionId: 'alpha', sessionId: '', close: 'archive_workspace'});
  assert.equal(f.collections.find(c => c.id === 'alpha').state, 'ready', 'the workspace waits for the review');
  await bar.getByRole('button', {name: 'Archive workspace…', exact: true}).click();
  await expect(archiveWorkspace).toContainText('including this review');
  await expect(offer(archiveWorkspace)).toHaveCount(0);
  await archiveWorkspace.locator('footer').getByRole('button', {name: 'Cancel', exact: true}).click();

  await dismiss();
  // ---- The menus start a review at any time, without a close to finish: the workspace's, and a conversation's.
  await workspaces.locator('.workspace-row', {hasText: 'Beta release'}).click({button: 'right'});
  await menu.getByRole('menuitem', {name: 'Compound Engineering Session'}).click();
  await expect(panel).toContainText('Lessons from Beta release');
  assert.deepEqual(f.sessions.filter(s => s.lessonReview?.collectionId === 'beta').map(s => s.id), [savedReview.id]);
  await dismiss();
  await expect(menu).toHaveCount(0);
  f.sessions.push({id: 'docs-session', collectionId: 'beta', workId: 'beta', profileId: 'claude-default', workingDirectory: '/fixture/collections/beta', title: 'Write the docs', status: 'done', capabilities: {files: true}, pending: [], permission: 'ask', createdAtUnixMillis: String(now - 1_800_000)});
  const docs = workspaces.locator('.workspace-conversations .conversation-row').filter({hasText: 'Write the docs'});
  await expect(docs).toBeVisible();
  await docs.locator('.conversation-link').click({button: 'right'});
  await menu.getByRole('menuitem', {name: 'Compound Engineering Session'}).click();
  await expect.poll(() => started().at(-1)).toEqual({collectionId: 'beta', sessionId: 'docs-session', close: ''});
  await expect(panel).toContainText('Lessons from Write the docs');
  await expect(bar).toHaveCount(0);

  await dismiss();
  // ---- The report of a review stays listed once its workspace is deleted (its artifacts kept).
  Object.assign(f.collections.find(c => c.id === 'beta'), {state: 'deleted', keepArtifacts: true});
  await page.keyboard.press('Meta+,');
  await page.getByRole('tab', {name: 'Extensions'}).click();
  await page.getByRole('button', {name: 'Open Lessons page', exact: true}).click();
  const reviews = page.getByRole('region', {name: 'Lessons reviews'});
  await reviews.getByLabel('Workspace').selectOption('beta');
  await expect(reviews.getByRole('button', {name: 'Lessons from Beta release', exact: true})).toBeVisible();
  await expect(reviews).toContainText('Review in progress');

  assert.deepEqual(await drainPageErrors(errors), []);
  console.log('lesson reviews: asked on close, opened, finished from the bar, started from the menus, kept after deletion');
} finally {
  await browser?.close();
  await server.close();
  await f.close();
}
