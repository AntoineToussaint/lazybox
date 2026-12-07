// "Remember?" chips (EXTENSIONS.md, "Learning"), against the fake Runner, in
// WebKit (TEST_CHROMIUM=1 for Chromium): a lasting rule the person stated is
// offered on a chip right under their message. This repository proposes it
// as a pending lesson in Settings → Learning, Just me adds it to Know Me with
// where it came from, Dismiss hides it; a decided chip says what it did and
// links there, and every chip is as the Runner keeps it after a reload. The
// keyboard reaches the chip from the message, chooses with Enter, and focus
// moves to the confirmation's link. The Runner's side (detection, budget,
// dismissals, restart) is the Go tests' (remember_chips_test.go).
// Screenshot: .cache/remember-chips.png.
import {createServer, testViteCache} from './fixtures/vite-cache.mjs';
import react from '@vitejs/plugin-react';
import {webkit, chromium, expect} from './fixtures/playwright.mjs';
import {fileURLToPath} from 'node:url';
import {mkdir} from 'node:fs/promises';
import assert from 'node:assert/strict';
import {startRunnerFixture} from './fixtures/runner-ui.mjs';
import {collectPageErrors, drainPageErrors} from './fixtures/page-errors.mjs';
import {reviewShot} from './fixtures/review-shot.mjs';

const f = await startRunnerFixture();
await f.extensions.handle('InstallExampleExtension', {example: 'compound-engineering'});
await f.extensions.handle('ApproveExtension', {id: 'compound-engineering', grants: ['review:archives']});
await f.extensions.handle('InstallExampleExtension', {example: 'clone-me'});
await f.extensions.handle('ApproveExtension', {id: 'clone-me', grants: ['answer:preferences'], hosts: []});
const session = f.sessions.find(s => s.id === 'alpha-session');
session.title = 'Fix the parser';
const release = 'Always run make check-release before you push.';
const tables = 'I prefer table-driven tests, always.';
const push = 'Never force-push to main.';
const chip = (id, operationId, text, section) => ({id, operationId, conversationId: 'alpha-session', sessionId: 'alpha-session', collectionId: 'alpha', text, section, targetPath: 'api/AGENTS.md', status: 'offered', lessonKey: '',
  createdAtUnixMillis: String(Date.now()), decidedAtUnixMillis: '0', repositoryAvailable: true, personalAvailable: true});
session.rememberChips = [chip('rc-release', 'op-release', release, 'verification'), chip('rc-tables', 'op-tables', tables, 'style'), chip('rc-push', 'op-push', push, 'ask')];
const channel = f.openEvents('alpha-session');
for (const [operationId, text] of [['op-release', `Rename the parser variables.\n${release}`], ['op-tables', `Add tests for the lexer. ${tables}`], ['op-push', push], ['op-plain', 'Now fix the lexer.']]) {
  channel.push({type: 'operation_accepted', operationId, text});
  channel.push({type: 'message_delta', text: 'Done.'});
}

const decisions = () => f.mutations.filter(m => m.method === 'DecideRememberChip').map(m => m.body);
const server = await createServer({...testViteCache(import.meta.url), configFile: false, logLevel: 'error', root: fileURLToPath(new URL('../apps/web', import.meta.url)), plugins: [react()], server: {host: '127.0.0.1', port: 0, proxy: {'/lazybox.bench.v1.RunnerService/': {target: f.url}}}});
let browser;
try {
  await server.listen(); await mkdir('.cache', {recursive: true});
  browser = await (process.env.TEST_CHROMIUM ? chromium : webkit).launch({headless: true});
  const page = await browser.newPage({viewport: {width: 1400, height: 1000}});
  page.setDefaultTimeout(15000);
  const errors = await collectPageErrors(page);
  const conversation = `http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&collection=alpha&session=alpha-session#token=${f.token}`;
  await page.goto(conversation);

  // ---- Each chip is right under the person's message it quotes; a message without a rule has none.
  const message = start => page.getByRole('article', {name: new RegExp(`^You: ${start}`)});
  const chipFor = text => page.getByRole('group', {name: `Remember this rule? ${text}`, exact: true});
  const confirmed = text => page.getByRole('status', {name: `Remembered: ${text}`, exact: true});
  for (const [start, text] of [['Rename the parser variables', release], ['Add tests for the lexer', tables], ['Never force-push', push]]) {
    await expect(chipFor(text)).toBeVisible();
    await expect(message(start).locator('xpath=following-sibling::*[1]')).toHaveAttribute('aria-label', `Remember this rule? ${text}`);
    await expect(chipFor(text)).toContainText(`Remember:${text}`);
    for (const name of ['This repository', 'Just me', 'Dismiss']) await expect(chipFor(text).getByRole('button', {name, exact: true})).toBeVisible();
  }
  await expect(message('Now fix the lexer').locator('xpath=following-sibling::*[1][contains(@class, "remember-chip")]')).toHaveCount(0);
  await expect(page.locator('.remember-chip')).toHaveCount(3);
  await reviewShot(page, {path: '.cache/remember-chips.png'});

  // ---- Keyboard: from the message, Tab reaches the chip; Enter chooses This repository; focus moves to the link.
  await message('Rename the parser variables').getByRole('button', {name: 'Copy message'}).focus();
  const repository = chipFor(release).getByRole('button', {name: 'This repository', exact: true});
  // WebKit moves through every control with Alt+Tab (as the other suites).
  const tab = process.env.TEST_CHROMIUM ? 'Tab' : 'Alt+Tab';
  for (let tabs = 0; tabs < 8 && !(await repository.evaluate(button => button === document.activeElement)); tabs++) await page.keyboard.press(tab);
  await expect(repository).toBeFocused();
  await page.keyboard.press('Enter');
  const inboxLink = confirmed(release).getByRole('button', {name: 'Open the Lessons inbox'});
  await expect(confirmed(release)).toContainText('Proposed for api/AGENTS.md in the Lessons inbox');
  await expect(inboxLink).toBeFocused();
  assert.deepEqual(decisions(), [{chipId: 'rc-release', choice: 'repository'}]);

  // ---- This repository → a pending lesson in the inbox, with the message as its evidence.
  await page.keyboard.press('Enter');
  const learning = page.locator('#learning-panel');
  const lesson = learning.getByRole('list', {name: 'Pending lessons'}).getByRole('listitem', {name: release, exact: true});
  await expect(lesson).toContainText('api/AGENTS.md');
  await expect(lesson.locator('.lesson-added')).toHaveText(`- ${release}`);
  await expect(lesson.getByRole('list', {name: `Evidence for ${release}`})).toContainText(release);

  // ---- Its source link leads back to the conversation.
  await lesson.getByRole('button', {name: `Open the conversation quoted in ${release}`}).click();
  await expect(learning).toHaveCount(0);

  // ---- Just me → an item of Know Me, learned from this conversation.
  await chipFor(tables).getByRole('button', {name: 'Just me', exact: true}).click();
  await expect(confirmed(tables)).toContainText('Added to Know Me · Style');
  assert.deepEqual(decisions().at(-1), {chipId: 'rc-tables', choice: 'personal'});
  await confirmed(tables).getByRole('button', {name: 'Open Know Me'}).click();
  const knowMe = page.getByRole('region', {name: 'Know Me', exact: true});
  const item = knowMe.getByRole('group', {name: 'Style'}).getByRole('listitem').filter({hasText: tables});
  await expect(item.getByRole('button', {name: 'Learned from “Fix the parser”'})).toBeVisible();

  // ---- Dismiss hides the chip, focus goes back to the message, and it is remembered.
  await page.getByRole('button', {name: 'Work', exact: true}).click();
  await chipFor(push).getByRole('button', {name: 'Dismiss', exact: true}).click();
  await expect(chipFor(push)).toHaveCount(0);
  await expect(message('Never force-push').getByRole('button', {name: 'Copy message'})).toBeFocused();
  assert.deepEqual(decisions().at(-1), {chipId: 'rc-push', choice: 'dismiss'});

  // ---- After a reload, the chips are as the Runner keeps them.
  await page.reload();
  await expect(confirmed(release)).toContainText('Proposed for api/AGENTS.md in the Lessons inbox');
  await expect(confirmed(tables)).toContainText('Added to Know Me · Style');
  await expect(message('Never force-push')).toBeVisible();
  await expect(chipFor(push)).toHaveCount(0);
  await expect(page.locator('.remember-chip')).toHaveCount(2);

  assert.deepEqual(await drainPageErrors(errors), []);
  console.log('remember chips: under the message, This repository → inbox, Just me → Know Me, Dismiss, kept after a reload, keyboard');
} finally {
  await browser?.close();
  await server.close();
  await f.close();
}
