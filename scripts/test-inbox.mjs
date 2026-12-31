// Attention inbox: counts across workspaces, grouping, keyboard navigation,
// mark-as-seen, opening a conversation in its workspace, sidebar unread
// markers, notifications on watched transitions (and none for the baseline),
// and the phone layout. Fake Runner; no agent execution is started or stopped.
import {testViteCache} from './fixtures/vite-cache.mjs';
import {createServer} from './fixtures/vite-cache.mjs';
import react from '@vitejs/plugin-react';
import {webkit, chromium, expect} from './fixtures/playwright.mjs';
import {fileURLToPath} from 'node:url';
import assert from 'node:assert/strict';
import {startRunnerFixture} from './fixtures/runner-ui.mjs';
import { collectPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';

import { reviewShot } from './fixtures/review-shot.mjs';
const f = await startRunnerFixture();
const now = Date.now(), ms = value => String(value);
const data = value => Buffer.from(JSON.stringify(value)).toString('base64');
const root = (status, updated, extra = {}) => [{id: 'root', name: 'Main agent', status, updatedAtUnixMillis: ms(updated), ...extra}];
const base = {profileId: 'claude-default', provider: 'claude', capabilities: {files: true}, pending: []};
Object.assign(f.sessions[0], {title: 'Index the API', model: 'claude-fable-5', busy: true});
Object.assign(f.sessions[1], {title: 'Ship release notes', provider: 'codex', model: 'gpt-codex-6', status: 'waiting_input', agents: root('waiting_input', now - 300_000),
  pending: [{type: 'question', requestId: 'q-release', providerDataJson: data({questions: [{question: 'Which version should the notes cover?'}]})}]});
f.sessions.push(
  {...base, id: 'review-session', collectionId: 'alpha', title: 'Refactor the parser', model: 'claude-fable-5', status: 'running', busy: true, createdAtUnixMillis: ms(now - 3_600_000), agents: root('running', now - 10_000), lastMessage: 'Reading parser.go'},
  {...base, id: 'failing-session', collectionId: 'beta', title: 'Deploy preview', model: 'claude-fable-5', status: 'running', busy: true, createdAtUnixMillis: ms(now - 7_200_000), agents: root('running', now - 20_000)},
  {...base, id: 'approval-session', collectionId: 'beta', title: 'Bump dependencies', model: 'claude-fable-5', status: 'running', busy: true, createdAtUnixMillis: ms(now - 5_000_000), agents: root('running', now - 30_000)},
  {...base, id: 'old-session', collectionId: 'alpha', title: 'Old exploration', model: 'claude-fable-5', status: 'done', createdAtUnixMillis: ms(now - 9e7), agents: root('done', now - 8.64e7, {turnEndedAtUnixMillis: ms(now - 8.64e7), lastTurnStatus: 'completed'}), lastMessage: 'Nothing else to do.'},
  {...base, id: 'helper-session', collectionId: 'alpha', title: 'Ask Lazybox', purpose: 'help', status: 'waiting_input', pending: [{type: 'question', requestId: 'q-help'}]},
);
const session = id => f.sessions.find(s => s.id === id);

const server = await createServer({...testViteCache(import.meta.url),configFile: false, root: fileURLToPath(new URL('../apps/web', import.meta.url)), plugins: [react()], server: {host: '127.0.0.1', port: 0, proxy: {'/lazybox.bench.v1.RunnerService/': {target: f.url}}}});
let browser;
try {
  await server.listen();
  browser = await (process.env.TEST_CHROMIUM ? chromium : webkit).launch();
  const page = await (await browser.newContext({viewport: {width: 1440, height: 900}})).newPage();
  const errors = []; await collectPageErrors(page, errors);
  // A recording stand-in for the browser's Notification API, undecided on launch.
  await page.addInitScript(() => {
    window.__notices = [];
    // Whether Lazybox is the app in front: a window in front shows a toast instead of a banner.
    window.__focused = true; document.hasFocus = () => window.__focused;
    window.Notification = class { static permission = 'default'; static async requestPermission() { window.__asked = true; return 'granted'; }
      constructor(title, options) { if (window.__refuse) { const why = window.__refuse; window.__refuse = ''; throw new Error(why); } this.title = title; this.body = options?.body; this.tag = options?.tag; window.__notices.push(this); } close() {} };
  });
  await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&collection=alpha&session=alpha-session#token=${f.token}`);
  const inboxButton = page.locator('.inbox-action');
  // Only the pending question counts; the assistant panel's question is not a work item.
  await expect(inboxButton).toHaveAccessibleName('Inbox, 1 conversation needs attention');
  await expect(inboxButton.locator('.inbox-count')).toHaveText('1');
  await expect(inboxButton.locator('.inbox-count')).toHaveClass(/urgent/);
  await expect.poll(() => page.title()).toMatch(/^\(1\) /);
  await page.waitForTimeout(3500);
  assert.deepEqual(await page.evaluate(() => window.__notices.map(n => n.title)), [], 'what was already waiting at load is a baseline, not news');

  assert.equal(await page.getByText('Your task is running', { exact: true }).count(), 0, 'an already-running conversation must not trigger an offer at launch');
  assert.equal(await page.evaluate(() => !!window.__asked), false, 'launch must not request system permission');
  await page.evaluate(() => { Notification.permission = 'granted'; });

  // Three agents move while the person is in another app: one finishes, one fails, one asks.
  await page.evaluate(() => { window.__focused = false; });
  Object.assign(session('review-session'), {status: 'done', busy: false, agents: root('done', Date.now(), {turnEndedAtUnixMillis: ms(Date.now()), lastTurnStatus: 'completed'}), lastMessage: 'I split the parser into three files.\n\n**All 42 tests pass.**'});
  const reviewRow = page.locator('.page-layout .conversation-row').filter({hasText: 'Refactor the parser'});
  const reviewer = { id: 'claude-reviewer', parentId: 'root', kind: 'local_agent', status: 'running' };
  session('review-session').agents.push(reviewer);
  await expect(reviewRow).toContainText('1 sub-agent working');
  await expect(reviewRow.locator('.session-mark .live-indicator[data-tone="busy"]')).toBeVisible();
  reviewer.status = 'done';
  Object.assign(session('failing-session'), {status: 'failed', busy: false, fault: 'provider delivery failed; reconcile before continuing', agents: root('failed', Date.now())});
  Object.assign(session('approval-session'), {status: 'waiting_approval', busy: false, agents: root('waiting_approval', Date.now()), pending: [{type: 'approval', requestId: 'a-deps', text: 'Bash', providerDataJson: data({input: {command: 'npm update'}})}]});
  await expect(inboxButton).toHaveAccessibleName('Inbox, 4 conversations need attention', {timeout: 10_000});
  await expect.poll(() => page.evaluate(() => window.__notices.map(n => n.title).sort())).toEqual(['Approval needed · Bump dependencies', 'Failed · Deploy preview']);
  assert.equal(await page.evaluate(() => window.__notices.find(n => n.title.startsWith('Failed')).body), 'Beta release · A message could not be delivered to the agent');
  // The badge is the Inbox's number (4), not only the two that wait on an answer: what the person sees on the button.
  await expect.poll(() => page.title()).toMatch(/^\(4\) /);
  assert.equal(await page.locator('.toast').count(), 0, 'a window in the background shows banners, not toasts');
  await page.evaluate(() => { window.__focused = true; });

  // Sidebar: the finished conversation is marked unread in its workspace.
  await expect(reviewRow).toHaveAttribute('data-unread', 'review');
  await expect(reviewRow.locator('.session-dot.unread')).toBeVisible();

  // The Inbox is the Agents panel under Workspaces: the entry brings it forward, its first row focused.
  const agentsList = page.locator('.panel-agents');
  await inboxButton.click();
  await expect(agentsList.locator('.agent-row').first()).toBeFocused();
  // The mailbox follows the reader's order, oldest outstanding request first.
  await expect(agentsList.locator('.agent-row').first()).toContainText('Ship release notes');
  await expect(agentsList.locator('.agent-row').nth(1)).toContainText('Bump dependencies');
  const result = agentsList.locator('li[data-state=review]');
  await expect(result).toContainText('All 42 tests pass.');
  await expect(result).not.toContainText('Turn ended');
  const search = agentsList.getByRole('searchbox');
  await search.fill('parser');
  await agentsList.getByRole('button', {name:'Mark 1 visible update as read'}).click();
  await search.fill('');
  await expect(result).toHaveCount(0);
  await expect(agentsList.locator('li[data-state=failed] .unread-dot')).toBeVisible();
  await agentsList.getByRole('button', {name:'Undo',exact:true}).click();
  await expect(result.locator('.unread-dot')).toBeVisible();
  await expect(page.getByRole('dialog', {name: 'Inbox'})).toHaveCount(0);
  // With the Agents panel closed, the Inbox is a list over the page.
  await page.locator('.dv-tab').filter({has: page.locator('[data-kind="agents"]')}).locator('.dock-tab-close').click();
  await expect(agentsList).toHaveCount(0);

  // The inbox, grouped by need, newest first, with workspace, agent and last line.
  await inboxButton.click();
  const inbox = page.getByRole('dialog', {name: 'Inbox'});
  await expect(inbox).toBeVisible();
  await expect(inbox.locator('.inbox-summary')).toHaveText('2 waiting for you');
  // Guards (these pass on main too): the list is never squeezed between the header and the footer. It shows
  // in full, or the inbox is at its tallest and the list scrolls; with one row in it, the row shows.
  {const fit = await inbox.evaluate(dialog => {const body = dialog.querySelector('.inbox-body'), cap = parseFloat(getComputedStyle(dialog).maxHeight);
    return {body: body.clientHeight, content: body.scrollHeight, dialog: dialog.getBoundingClientRect().height, cap};});
   assert.ok(fit.body >= fit.content - 1 || fit.dialog >= fit.cap - 2, `inbox list squeezed: ${JSON.stringify(fit)}`);
   assert.ok(fit.body >= 120, `inbox list too short to read: ${JSON.stringify(fit)}`);}
  {const little = await inbox.evaluate(async dialog => {
     const body = dialog.querySelector('.inbox-body'), keep = body.querySelector('.inbox-item');
     if (!keep) return {error: 'no row'};
     const group = keep.closest('.inbox-group'), hidden = [];
     const hide = el => { hidden.push([el, el.style.display]); el.style.display = 'none'; };
     try {
       for (const child of body.children) if (child !== group) hide(child);
       for (const li of group.querySelectorAll('.inbox-item')) if (li !== keep) hide(li);
       await new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)));
       return {body: body.clientHeight, content: body.scrollHeight, row: keep.getBoundingClientRect().height};
     } finally { for (const [el, display] of hidden) el.style.display = display; }
   });
   assert.ok(!little.error && little.body >= little.content - 1 && little.body >= little.row, `inbox list collapsed with one row in it: ${JSON.stringify(little)}`);}
  // A short window (a detached chat, a small screen; 220px tall, as reported) still leaves the list room to read two rows.
  {const size = page.viewportSize(); await page.setViewportSize({width: size.width, height: 220});
   const short = await inbox.evaluate(dialog => {const body = dialog.querySelector('.inbox-body'), box = dialog.getBoundingClientRect();
     return {body: body.clientHeight, top: box.top, bottom: box.bottom, viewport: innerHeight};});
   assert.ok(short.body >= 110, `inbox list squeezed in a short window: ${JSON.stringify(short)}`);
   assert.ok(short.top >= 0 && short.bottom <= short.viewport, `inbox leaves a short window: ${JSON.stringify(short)}`);
   await page.setViewportSize(size);}
  assert.deepEqual(await inbox.locator('.inbox-group h3').allInnerTexts().then(v => v.map(t => t.replace(/\s+/g, ' ').trim())), ['NEEDS INPUT 2', 'FAILED 1', 'READY FOR REVIEW 1', 'WORKING 1', 'DONE 1']);
  assert.deepEqual(await inbox.locator('.group-needs-input .inbox-title').allInnerTexts(), ['Bump dependencies', 'Ship release notes'], 'newest first');
  const review = inbox.locator('.inbox-item').filter({hasText: 'Refactor the parser'});
  await expect(review).toContainText('Alpha feature');
  await expect(review).toContainText('Claude · Fable 5');
  await expect(review.locator('.inbox-line')).toHaveText('Turn ended · All 42 tests pass.');
  await expect(review.locator('.inbox-age')).toHaveText('now');
  await expect(inbox.locator('.inbox-item').filter({hasText: 'Ship release notes'}).locator('.inbox-line')).toHaveText('Question · Which version should the notes cover?');
  await expect(inbox.locator('.inbox-item').filter({hasText: 'Bump dependencies'}).locator('.inbox-line')).toHaveText('Approval · Run npm update');
  await expect(inbox).not.toContainText('Ask Lazybox');
  await reviewShot(page, {path: '/tmp/lazybox-inbox.png'});

  // Keyboard: j/k move between rows, m marks the focused row seen.
  await expect(inbox.locator('.inbox-row').first()).toBeFocused();
  await page.keyboard.press('j'); await page.keyboard.press('j');
  await expect(inbox.locator('.inbox-row').nth(2)).toBeFocused();
  await page.keyboard.press('k');
  await expect(inbox.locator('.inbox-row').nth(1)).toBeFocused();
  await review.locator('.inbox-row').focus();
  await page.keyboard.press('m');
  await expect(inbox.locator('.group-review')).toHaveCount(0);
  await expect(inbox.locator('.group-idle .inbox-item').filter({hasText: 'Refactor the parser'})).toBeVisible();
  await expect(inboxButton).toHaveAccessibleName('Inbox, 3 conversations need attention');
  await expect(reviewRow).not.toHaveAttribute('data-unread', /.+/);

  // Enter opens a conversation in its own workspace, and looking at it marks it seen.
  await inbox.locator('.inbox-item').filter({hasText: 'Deploy preview'}).locator('.inbox-row').focus();
  await page.keyboard.press('Enter');
  await expect(inbox).toHaveCount(0);
  await expect(page.getByRole('combobox', {name: 'Workspace', exact: true})).toHaveValue('beta');
  await expect(page.getByRole('combobox', {name: 'Session', exact: true})).toHaveValue('failing-session');
  await expect(inboxButton).toHaveAccessibleName('Inbox, 2 conversations need attention', {timeout: 10_000});
  // Closed is closed for the window, not for a page: Beta's page has no Agents either.
  await expect(agentsList).toHaveCount(0);
  // Brought back from Panels, the Inbox brings it forward on Beta's page; it marks the open conversation.
  await page.locator('summary[aria-label="Panels"]').click();
  await page.getByRole('button', {name: 'Show Agents'}).click();
  await expect(agentsList).toBeVisible();
  await page.locator('.inbox-action').click();
  await expect(inbox).toHaveCount(0);
  await expect(agentsList.locator('li[data-state="failed"]')).toHaveCount(0);
  await agentsList.getByRole('button', { name: /^All [0-9]/ }).click();
  await expect(agentsList.locator('li[data-state="failed"]')).not.toHaveAttribute('data-unread', /.+/);
  await expect(agentsList.locator('li[data-state="failed"] .agent-row[aria-current]')).toHaveCount(1);
  await page.locator('.dv-tab').filter({has: page.locator('[data-kind="agents"]')}).locator('.dock-tab-close').click();
  await expect(agentsList).toHaveCount(0);
  await page.locator('.inbox-action').click();
  await expect(inbox.locator('.group-failed .inbox-item')).not.toHaveAttribute('data-unread', /.+/);
  await expect(inbox.locator('.group-failed .inbox-row[aria-current]')).toHaveCount(1);
  await page.keyboard.press('Escape');
  await expect(inbox).toHaveCount(0);

  // A click on a notification opens its conversation.
  await page.evaluate(() => window.__notices.find(n => n.title.startsWith('Approval')).onclick());
  await expect(page.getByRole('combobox', {name: 'Session', exact: true})).toHaveValue('approval-session');
  // The needs-input count stays until the request is answered: seeing it is not answering it.
  await expect(inboxButton).toHaveAccessibleName('Inbox, 2 conversations need attention');

  // The keyboard shortcut opens the inbox from anywhere outside a text field.
  await page.locator('.workspace-brand').click();
  await page.keyboard.press(']'); await page.keyboard.press(']'); await page.keyboard.press('i');
  await expect(inbox).toBeVisible();
  await page.keyboard.press('Escape');

  // Settings → Notifications: toggles persist for every window; a test notification is sent.
  await page.getByRole('button', {name: 'Settings', exact: true}).click();
  await page.getByRole('tab', {name: 'Notifications', exact: true}).click();
  await page.evaluate(() => {
    Notification.permission = 'default';
    Notification.requestPermission = async () => Notification.permission = 'denied';
    window.dispatchEvent(new Event('focus'));
  });
  const testNotice = page.getByRole('button', {name: 'Send a test notification'});
  await expect(testNotice).toBeDisabled();
  await page.getByRole('button', {name: 'Allow notifications'}).click();
  await expect(page.getByText(/Notifications are blocked for this site/)).toBeVisible();
  await page.evaluate(() => { Notification.permission = 'granted'; window.dispatchEvent(new Event('focus')); });
  await expect(testNotice).toBeEnabled();
  const reviewToggle = page.getByRole('switch', {name: /Ready for review/});
  await expect(reviewToggle).not.toBeChecked();
  await expect(page.getByRole('switch', {name: /Needs input/})).toBeChecked();
  await reviewToggle.check();
  await page.getByRole('button', {name: 'Send a test notification'}).click();
  await expect.poll(() => page.evaluate(() => window.__notices.at(-1).title)).toBe('Lazybox notifications are on');
  // A notification the system refuses says so, here and until one goes through: never a silent success.
  await page.evaluate(() => { window.__refuse = 'Notifications are not allowed for this application'; });
  await page.getByRole('button', {name: 'Send a test notification'}).click();
  await expect(page.locator('.notification-test [role="status"]')).toHaveText('Could not send: Notifications are not allowed for this application');
  await expect(page.getByRole('alert').filter({hasText: 'The last notification was not shown'})).toContainText('Notifications are not allowed for this application');
  await page.getByRole('button', {name: 'Send a test notification'}).click();
  await expect(page.getByRole('alert').filter({hasText: 'The last notification was not shown'})).toHaveCount(0);
  await reviewShot(page, {path: '/tmp/lazybox-notification-settings.png'});
  await page.reload();
  await page.getByRole('button', {name: 'Settings', exact: true}).click();
  await page.getByRole('tab', {name: 'Notifications', exact: true}).click();
  await expect(page.getByRole('switch', {name: /Ready for review/})).toBeChecked();
  await page.getByRole('button', {name: 'Settings', exact: true}).click();

  // With review notifications on, the next finished turn of a conversation not on screen notifies.
  await expect(inboxButton).toHaveAccessibleName('Inbox, 2 conversations need attention');
  await inboxButton.click(); await inbox.locator('.inbox-row').filter({hasText: 'Bump dependencies'}).click();
  await expect(page.getByRole('combobox', {name: 'Session', exact: true})).toHaveValue('approval-session');
  Object.assign(session('alpha-session'), {status: 'done', busy: false, agents: root('done', Date.now(), {turnEndedAtUnixMillis: ms(Date.now()), lastTurnStatus: 'completed'}), lastMessage: 'Indexed 12 endpoints.'});
  // Lazybox is in front, so it is a toast in the window, not a system banner.
  await expect(page.locator('.toast[data-tone="review"]')).toContainText('Ready for review · Index the API', {timeout: 10_000});
  assert.equal(await page.evaluate(() => window.__notices.filter(n => n.title.startsWith('Ready for review')).length), 0);
  // The badge (the tab title here, the Dock in the desktop app) is the Inbox button's number, finished turns to review included.
  await expect.poll(() => page.evaluate(() => {
    const shown = document.querySelector('.inbox-action .inbox-count')?.textContent || '';
    return { shown, badge: /^\((\d+)\) /.exec(document.title)?.[1] || '' };
  })).toEqual(expect.objectContaining({ badge: expect.stringMatching(/^[1-9]/) }));
  const { shown, badge } = await page.evaluate(() => ({ shown: document.querySelector('.inbox-action .inbox-count')?.textContent || '', badge: /^\((\d+)\) /.exec(document.title)?.[1] || '' }));
  assert.equal(badge, shown, 'the badge is the Inbox button\'s number');
  await page.locator('.toast[data-tone="review"]').getByRole('button', {name: /Ready for review/}).click();
  await expect(page.getByRole('combobox', {name: 'Session', exact: true})).toHaveValue('alpha-session');

  // Only an explicit click after work starts may ask for permission.
  await page.evaluate(() => {
    Notification.permission = 'default';
    window.__asked = 0;
    Notification.requestPermission = async () => { window.__asked++; return Notification.permission = 'granted'; };
  });
  Object.assign(session('alpha-session'), {status: 'running', busy: true, agents: root('running', Date.now())});
  const offer = page.getByRole('button', {name: 'Allow notifications', exact: true});
  await expect(offer).toBeVisible({timeout: 10000});
  assert.equal(await page.evaluate(() => window.__asked), 0);
  await offer.click();
  assert.equal(await page.evaluate(() => window.__asked), 1);

  // Phone: the entry stays in the header as an icon with its count; the list fills the screen.
  await page.setViewportSize({width: 390, height: 844});
  await expect(inboxButton).toBeVisible();
  await expect(inboxButton.locator('.inbox-count')).toBeVisible();
  await inboxButton.click();
  const box = await inbox.boundingBox();
  assert.ok(box.width >= 389 && box.height >= 840, 'phone inbox is full screen');
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false);
  await reviewShot(page, {path: '/tmp/lazybox-inbox-phone.png'});
  await inbox.locator('.inbox-row').filter({hasText: 'Index the API'}).click();
  await expect(inbox).toHaveCount(0);

  await page.setViewportSize({width: 1400, height: 900});

  // A window opened on a finished conversation and left (another app in front) before it loaded:
  // the conversation is not seen until that window is in front.
  Object.assign(session('review-session'), {status: 'done', busy: false, agents: root('done', Date.now(), {turnEndedAtUnixMillis: ms(Date.now()), lastTurnStatus: 'completed'}), lastMessage: 'Split it again.'});
  await expect(reviewRow).toHaveAttribute('data-unread', 'review', {timeout: 10_000});
  const late = await page.context().newPage(); await collectPageErrors(late, errors);
  await late.addInitScript(() => { window.__focused = true; document.hasFocus = () => window.__focused; });
  const loaded = Promise.withResolvers();
  await late.route(/\/(Info|GetSession)$/, async route => { await loaded.promise; await route.continue(); });
  await late.goto(`http://127.0.0.1:${server.httpServer.address().port}/?session=review-session&collection=alpha#token=${f.token}`);
  await late.locator('.agent-window').waitFor();
  await late.evaluate(() => { window.__focused = false; window.dispatchEvent(new Event('blur')); });
  loaded.resolve();
  await expect(late.locator('.agent-window')).toContainText('Refactor the parser');
  await late.waitForTimeout(1500);
  await expect(reviewRow, 'a conversation in a window in the background is not seen').toHaveAttribute('data-unread', 'review');
  await late.evaluate(() => { window.__focused = true; window.dispatchEvent(new Event('focus')); });
  await expect(reviewRow).not.toHaveAttribute('data-unread', /.+/);
  await late.close();

  // A verdict may arrive much later than the turn. Recheck this Runner
  // before displaying the checklist outcome, even with no new agent event.
  await page.evaluate(() => { window.__focused = false; });
  Object.assign(session('review-session'), {
    checklistProgress: {artifactId: 'list', version: 3},
    followThrough: {state: 'done', artifactId: 'list', version: 3},
  });
  await expect.poll(() => page.evaluate(() => window.__notices.filter(n => n.title.startsWith('Checklist complete')).map(n => n.title)), {timeout: 10000})
    .toEqual(['Checklist complete · Refactor the parser']);

  // Settings → Notifications saves to settings.yaml (UpdateConfigFile, package C): a preference, not an agent action.
  assert.deepEqual(f.mutations.filter(m => m.method !== 'UpdateConfigFile'), [], 'the inbox never starts, stops or answers an agent');
  await drainPageErrors(errors);assert.deepEqual(errors, []);
  console.log('PASS inbox: counts across workspaces, grouping, j/k/m/Enter, open in workspace, seen on view, sidebar unread, notifications on watched transitions only, notification click, settings, phone.');
} finally { await browser?.close(); await server.close(); await f.close(); }
