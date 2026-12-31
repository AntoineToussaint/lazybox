// Agents always on screen, and the conversation row as a first-class object
// (audits/2026-11-16/herdr-gui.md, R1). On a fresh profile, Workspaces and
// Agents are both visible without a click, in dark and light, wide and
// narrow; no tab strip scrolls; the pin never covers the age; the panel's
// background reaches the bottom. Every workspace lists its conversations with
// status and age, and folds. Agents: Priority / By workspace, folding with
// counts, unread dots, sub-agents nested under their conversation,
// j/k/Enter/Space, filter as you type. Every conversation row has the same
// menu, in order, Delete last. Pins are the Runner's: a pin made on the
// desktop shows on the paired phone. The Inbox opens as the Agents panel.
// WebKit against the fake Runner; no agent runs.
import {testViteCache} from './fixtures/vite-cache.mjs';
import {createServer} from './fixtures/vite-cache.mjs';
import react from '@vitejs/plugin-react';
import {webkit, devices, expect} from './fixtures/playwright.mjs';
import {fileURLToPath} from 'node:url';
import {mkdir} from 'node:fs/promises';
import assert from 'node:assert/strict';
import {startRunnerFixture} from './fixtures/runner-ui.mjs';
import { collectContextPageErrors, collectPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';

import { reviewShot } from './fixtures/review-shot.mjs';
const f = await startRunnerFixture();
const now = Date.now(), ms = value => String(value);
const data = value => Buffer.from(JSON.stringify(value)).toString('base64');
const root = (status, updated, extra = {}) => ({id: 'root', name: 'Main agent', status, updatedAtUnixMillis: ms(updated), ...extra});
const base = {profileId: 'claude-default', provider: 'claude', model: 'claude-fable-5', capabilities: {files: true}, pending: [], permission: 'ask'};
Object.assign(f.sessions[0], {title: 'Index the API', model: 'claude-fable-5', status: 'running', busy: true, createdAtUnixMillis: ms(now - 9_000_000),
  agents: [root('running', now - 40_000, {phase: 'tool', tool: 'Bash', phaseSinceUnixMillis: ms(now - 12_000), turnStartedAtUnixMillis: ms(now - 40_000)}),
    {id: 'sub-flaky', parentId: 'root', name: 'Find the flaky test', activitySummary: 'Checking retry timing', status: 'running', phase: 'tool', tool: 'Grep', phaseSinceUnixMillis: ms(now - 8_000), updatedAtUnixMillis: ms(now - 8_000)}]});
f.openEvents('alpha-session').push({type:'agent_status', agentId:'sub-flaky', parentAgentId:'root', status:'running', name:'Find the flaky test', providerDataJson:data({prompt:'Investigate a timing failure.'})});
Object.assign(f.sessions[1], {title: 'Ship release notes', provider: 'codex', model: 'gpt-codex-6', status: 'waiting_input', createdAtUnixMillis: ms(now - 8_000_000), agents: [root('waiting_input', now - 300_000)],
  pending: [{type: 'question', requestId: 'q-release', providerDataJson: data({questions: [{question: 'Which version should the notes cover?'}]})}]});
f.sessions.push(
  {...base, id: 'review-session', collectionId: 'alpha', workingDirectory: '/fixture/collections/alpha', title: 'Refactor the parser into three files', status: 'done', createdAtUnixMillis: ms(now - 3_600_000), agents: [root('done', now - 120_000)], lastMessage: 'All 42 tests pass.\n\n**API added** GET /tokens lists parser tokens.'},
  {...base, id: 'failing-session', collectionId: 'beta', workingDirectory: '/fixture/collections/beta', title: 'Deploy preview', status: 'failed', fault: 'provider delivery failed; reconcile before continuing', createdAtUnixMillis: ms(now - 7_200_000), agents: [root('failed', now - 20_000)]},
  {...base, id: 'old-session', collectionId: 'alpha', workingDirectory: '/fixture/collections/alpha', title: 'Old exploration of the auth flow', status: 'done', createdAtUnixMillis: ms(now - 9e7), agents: [root('done', now - 8.64e7, {turnEndedAtUnixMillis: ms(now - 8.64e7), lastTurnStatus: 'completed'}),
    ...Array.from({length:20}, (_, i) => ({id:'past-'+i, parentId:'root', name:'Check '+i, status:'done', turnEndedAtUnixMillis:ms(now-9e7+i)}))], lastMessage: 'Nothing else to do.'},
);
const session = id => f.sessions.find(s => s.id === id);
f.remote.tailscale = {...f.remote.tailscale, enabled: true, state: 'serving'};

const proxy = {'/lazybox.bench.v1.RunnerService/': {target: f.url}, '/remote/v1/': {target: f.url}};
const server = await createServer({...testViteCache(import.meta.url), configFile: false, root: fileURLToPath(new URL('../apps/web', import.meta.url)), logLevel: 'warn', plugins: [react()], server: {host: '127.0.0.1', port: 0, proxy}});
const shot = async (page, name) => { await mkdir('.cache', {recursive: true}); await reviewShot(page, {path: `.cache/agents-visible-${name}.png`}); };
let browser;
try {
  await server.listen();
  const origin = `http://127.0.0.1:${server.httpServer.address().port}`;
  f.remote.phoneUrl = origin;
  const url = `${origin}/?view=workspace&collection=alpha&session=alpha-session#token=${f.token}`;
  browser = await webkit.launch();
  const errors = [];

  // A review row needs a turn that ended after the profile's first look: end one once the page is open.
  const endReviewTurn = () => Object.assign(session('review-session'), {agents: [root('done', Date.now(), {turnEndedAtUnixMillis: ms(Date.now()), lastTurnStatus: 'completed'})]});

  /** What a fresh profile sees, without a click: both lists, in full, nothing clipped or overlapping. */
  const fresh = async (scheme, width, height) => {
    const context = await browser.newContext({viewport: {width, height}, colorScheme: scheme});
    const page = await context.newPage(); page.setDefaultTimeout(15000); await collectPageErrors(page, errors);
    await page.goto(url);
    const workspaces = page.locator('.panel-collections'), agents = page.locator('.panel-agents');
    await expect(workspaces.locator('.workspace-row').first()).toBeVisible();
    await expect(agents.locator('.agent-row').first()).toBeVisible();
    const top = await workspaces.boundingBox(), below = await agents.boundingBox();
    assert.ok(top && below, `${scheme} ${width}: both regions are on screen`);
    assert.ok(Math.abs(top.x - below.x) < 2 && below.y >= top.y + top.height - 2, `${scheme} ${width}: Agents sits under Workspaces`);
    assert.ok(top.height >= 150 && below.height >= 150, `${scheme} ${width}: neither is squeezed (${top.height}, ${below.height})`);
    assert.ok(below.y + below.height <= height + 1, `${scheme} ${width}: Agents ends inside the window`);
    // No tab strip scrolls: overflow goes into the group's chevron menu.
    for (const strip of await page.locator('.dv-tabs-container').all()) {
      const {scroll, client, text} = await strip.evaluate(n => ({scroll: n.scrollWidth, client: n.clientWidth, text: n.textContent}));
      assert.ok(scroll <= client, `${scheme} ${width}: tab strip "${text}" scrolls (${scroll} > ${client})`);
    }
    // Nothing hovered: no pin box over an age box.
    await page.mouse.move(width - 2, height - 2);
    const overlaps = await page.evaluate(() => {
      const boxes = s => [...document.querySelectorAll(s)].map(n => n.getBoundingClientRect()).filter(r => r.width && r.height);
      const hit = (a, b) => a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom;
      return boxes('.agent-age').filter(age => boxes('.agent-pin, .agent-seen').some(pin => hit(age, pin))).length;
    });
    assert.equal(overlaps, 0, `${scheme} ${width}: a pin covers an age`);
    // The panel's background fills its place, to the bottom.
    const fill = await page.evaluate(() => { const panel = document.querySelector('.agents-panel'), host = panel.closest('[data-dock-panel]') || panel.parentElement; return [panel.getBoundingClientRect().bottom, host.getBoundingClientRect().bottom]; });
    assert.ok(Math.abs(fill[0] - fill[1]) <= 1, `${scheme} ${width}: the Agents background stops at ${fill[0]}, its panel at ${fill[1]}`);
    // Every row has its age, right-aligned in the row.
    for (const row of await agents.locator('.agent-row').all()) {
      const [rowBox, ageBox] = await Promise.all([row.boundingBox(), row.locator('.agent-age').boundingBox()]);
      assert.ok(rowBox.x + rowBox.width - (ageBox.x + ageBox.width) < 12, `${scheme} ${width}: the age is at the row's end`);
    }
    return {context, page};
  };

  for (const scheme of ['dark', 'light']) for (const [width, height] of [[1440, 900], [1024, 680]]) {
    const {context, page} = await fresh(scheme, width, height);
    await shot(page, `${scheme}-${width}`);
    await page.locator('.panel-agents .agent-row').first().hover();
    await shot(page, `${scheme}-${width}-hover`);
    const active = page.locator('.panel-agents');
    const running = active.getByRole('button', {name: 'Running (1)'});
    await expect(running.getByText('Running')).toBeVisible();
    const busy = page.locator('.panel-collections .conversation-link').filter({hasText:'Index the API'});
    await expect(busy.locator('.live-indicator')).toHaveCSS('width', '14px');
    await expect(busy).not.toHaveCSS('background-image', 'none');
    if (scheme === 'dark' && width === 1024) {
      const all = active.getByRole('button', {name:/^All [0-9]/});
      const inboxView = active.getByRole('button', {name:/^Agent inbox/});
      await expect(all).toHaveAttribute('aria-pressed', 'true');
      await inboxView.click();
      await page.reload();
      await expect(inboxView).toHaveAttribute('aria-pressed', 'true');
      await all.click();
      await page.reload();
      await expect(all).toHaveAttribute('aria-pressed', 'true');
      await running.click();
      await expect(active.locator('.agent-row')).toHaveCount(1);
      await expect(active.locator('.agent-row')).toContainText('Index the API');
      await page.reload();
      await expect(running).toHaveAttribute('aria-pressed', 'true');
      await expect(active.locator('.agent-row')).toHaveCount(1);
      await shot(page, 'running');
      await page.locator('.inbox-action').click();
      await expect(active.locator('.agent-row').first()).toBeFocused();
      await expect(active.locator('.agent-row').first()).toContainText('Ship release notes');
      await shot(page, 'inbox');
      await page.keyboard.press('Escape');
      await expect(running).toHaveAttribute('aria-pressed','true');
      const current = f.sessions[0], previous = {...current};
      Object.assign(current, {busy:false, status:'done', agents:[root('done', Date.now(), {lastTurnStatus:'completed', turnEndedAtUnixMillis:ms(Date.now())})]});
      await expect(active.getByText('No agents running.')).toBeVisible({timeout:10000});
      await expect(active.locator('.agent-row')).toHaveCount(0);
      await expect(busy.locator('[data-tone=busy]')).toHaveCount(0);
      Object.assign(current, previous);
      await expect(running).toHaveAttribute('aria-pressed', 'true', {timeout:10000});
      await expect(active.locator('.agent-mark .live-indicator')).toHaveCSS('width', '14px');
      await active.getByRole('searchbox').fill('no-such-match');
      await expect(active.locator('.agent-row')).toHaveCount(0);
      await active.getByRole('searchbox').press('Escape');
      await expect(running).toHaveAttribute('aria-pressed', 'false');
      await expect(active.locator('li[data-state="needs-input"]')).toHaveCount(1);
    }
    await context.close();
  }

  const context = await browser.newContext({viewport: {width: 1440, height: 900}, colorScheme: 'dark'});
  await collectContextPageErrors(context, errors);
  await context.addInitScript(() => { window.__copied = []; Object.defineProperty(navigator, 'clipboard', {configurable: true, value: {writeText: async text => { window.__copied.push(text); }}}); });
  const page = await context.newPage(); page.setDefaultTimeout(15000);
  await page.goto(url);
  const workspaces = page.locator('.panel-collections'), agents = page.locator('.panel-agents');
  const sessionChoice = page.getByRole('combobox', {name: 'Session', exact: true});
  await expect(agents.locator('.agent-row').first()).toBeVisible();
  // A turn ends after the person's first look: it is ready for review, unread.
  endReviewTurn();
  await expect(agents.locator('li[data-state="review"] .unread-dot')).toBeVisible({timeout: 10_000});
  await expect(agents.locator('[data-state="review"] .agent-highlight-preview')).toContainText('GET /tokens');
  await expect(workspaces.locator('.conversation-link [data-agent-highlight="added"]')).toHaveText('API added');
  await shot(page, 'unread-dark-1440');
  const search = agents.getByRole('searchbox');
  await agents.getByRole('button', {name:'Agent inbox (2)'}).click();
  await expect(agents.locator('.agent-row')).toHaveCount(2);
  await shot(page, 'mailbox');
  await page.keyboard.press('Escape');
  const request = f.sessions[1], savedRequest = {...request};
  const reviewGroup = agents.locator('[data-group="review"] .agents-group-title');
  Object.assign(request, {status:'ready', pending:[], agents:[]});
  await expect(agents.locator('.agents-summary')).toHaveText('1 to review', {timeout:10000});
  await reviewGroup.click();
  await expect(agents.locator('[data-group="review"] .agent-row')).toHaveCount(0);
  await expect(agents.locator('.agents-summary')).toHaveText('1 to review');
  await expect(agents.locator('.agents-mark-all')).toBeDisabled();
  await reviewGroup.click();
  Object.assign(request, savedRequest);
  await expect(agents.locator('.agents-summary')).toHaveText('1 waiting', {timeout:10000});
  await search.fill('nothing-matches');
  await expect(agents.locator('.agents-mark-all')).toBeDisabled();
  await search.fill('release notes');
  await expect(agents.locator('.agents-mark-all')).toBeDisabled();
  await search.fill('');
  await expect(agents.locator('li[data-state="review"] .unread-dot')).toBeVisible();
  const catchUp = page.getByRole('dialog', {name:'Catch up'});
  await agents.getByRole('button', {name:'Preview unread updates'}).click();
  const overview = catchUp.getByRole('group', {name:'Catch up filters'});
  await expect(overview.getByRole('button', {name:'Needs you 1'})).toBeVisible();
  await overview.getByRole('button', {name:'Daily brief 2'}).click();
  await expect(catchUp.locator('.catch-list button')).toHaveCount(2);
  await overview.getByRole('button', {name:'Highlights 1'}).click();
  await expect(catchUp.locator('.catch-list button')).toHaveCount(1);
  await expect(catchUp.locator('.catch-impact')).toContainText('GET /tokens');
  await overview.getByRole('button', {name:'All 2', exact:true}).click();
  await catchUp.locator('.catch-list button').first().focus();
  await expect(catchUp.locator('.catch-list .agent-highlight-label')).toHaveText('API added');
  await expect(catchUp.locator('article')).toContainText('Which version should the notes cover?');
  await expect(catchUp.getByText('Mark read')).toHaveCount(0);
  await page.keyboard.press('m');
  await expect(catchUp.locator('article')).toContainText('Ship release notes');
  await page.keyboard.press('j');
  await expect(catchUp.locator('.catch-list button')).toHaveCount(2);
  await expect(catchUp.locator('.catch-impact')).toContainText('GET /tokens');
  await catchUp.evaluate(node => Promise.all(node.getAnimations().map(animation => animation.finished)));
  await shot(page, 'catch-up');
  await page.keyboard.press('Escape');
  await expect(catchUp).toHaveCount(0);
  await expect(agents.locator('li[data-state="review"] .unread-dot')).toBeVisible();
  session('review-session').checklistProgress = {artifactId:'steps',version:1,open:3,manual:1};
  const unfinished = agents.locator('.agents-unfinished');
  await expect(unfinished).toContainText('1 unfinished',{timeout:10000});
  await unfinished.click();
  await expect(agents.locator('.agent-row')).toHaveCount(1);
  await expect(agents.locator('.agent-meta')).toContainText('3 open · 1 for you');
  await shot(page,'unfinished-filter');
  await unfinished.press('Escape');
  delete session('review-session').checklistProgress;
  await expect(unfinished).toHaveCount(0,{timeout:10000});
  const highlights = agents.locator('.agents-highlights');
  await expect(highlights).toContainText('1 highlight');
  await highlights.click();
  await expect(agents.locator('.agent-row')).toHaveCount(1);
  await expect(agents.locator('.agent-row')).toContainText('GET /tokens');
  await highlights.press('Escape');
  await expect(highlights).toHaveAttribute('aria-pressed','false');

  // Workspaces: every workspace with conversations lists them all, one line each — status mark, title, age — and folds.
  const alpha = workspaces.locator('.collection-group').filter({has: page.locator('.workspace-row', {hasText: 'Alpha feature'})});
  const lines = alpha.locator('.workspace-conversations .conversation-row');
  await expect(lines).toHaveCount(3);
  for (const line of await lines.all()) {
    await expect(line.locator('.session-mark, .session-dot')).toHaveCount(1);
    await expect(line.locator('.conversation-age')).toHaveText(/^(now|\d+(m|h|d|mo))$/);
    await expect(line.locator('.conversation-agent')).toHaveCount(0);
    const box = await line.boundingBox(); assert.ok(box.height <= 30, `one line per conversation (${box.height}px)`);
  }
  await expect(lines.filter({hasText: 'Index the API'}).locator('.conversation-link')).toHaveAttribute('title', /Claude · Fable 5/);
  const fold = alpha.getByRole('button', {name: /^Fold the 3 conversations of Alpha feature/});
  await fold.click();
  await expect(lines).toHaveCount(0);
  await page.reload(); await expect(agents.locator('.agent-row').first()).toBeVisible();
  await expect(lines).toHaveCount(0);
  await alpha.getByRole('button', {name: /^Show the 3 conversations of Alpha feature/}).click();
  await expect(lines).toHaveCount(3);

  // Agents by priority: what needs you first, folded sections keep their counts.
  const titles = () => agents.locator('.agents-group-title').allInnerTexts().then(v => v.map(t => t.replace(/\s+/g, ' ').trim()));
  assert.deepEqual(await titles(), ['NEEDS INPUT 1', 'FAILED 1', 'READY FOR REVIEW 1', 'WORKING 1', 'DONE 1']);
  await expect(agents.locator('.agents-summary')).toHaveText('1 waiting');
  await expect(agents.locator('li[data-state="needs-input"] .agent-meta')).toHaveText('Beta release · Question · Which version should the notes cover?');
  // Done starts folded, with its count; a fold is remembered.
  await expect(agents.locator('[data-group="idle"] .agent-row')).toHaveCount(0);
  await agents.locator('[data-group="idle"] .agents-group-title').click();
  await expect(agents.locator('[data-group="idle"] .agent-row')).toHaveCount(1);
  const idleGroup = agents.locator('[data-group="idle"]');
  await expect(idleGroup.locator('.agent-subagents-toggle')).toHaveText('20 sub-agents finished');
  await idleGroup.locator('.agent-subagents-toggle').click();
  await expect(idleGroup.locator('.agent-subagent-limit')).toHaveText('Showing 5 of 20 finished');
  await expect(idleGroup.locator('.agent-subagent')).toHaveCount(5);
  await idleGroup.locator('.agent-subagents-toggle').click();
  await agents.locator('[data-group="failed"] .agents-group-title').click();
  await expect(agents.locator('[data-group="failed"] .agent-row')).toHaveCount(0);
  await expect(agents.locator('[data-group="failed"] .agents-group-title')).toContainText('1');
  await page.reload(); await expect(agents.locator('[data-group="idle"] .agent-row')).toHaveCount(1);
  await expect(agents.locator('[data-group="failed"] .agent-row')).toHaveCount(0);
  await agents.locator('[data-group="failed"] .agents-group-title').click();
  await agents.getByRole('button', {name: 'By workspace'}).click();
  assert.deepEqual(await titles(), ['BETA RELEASE 2', 'ALPHA FEATURE 3']);
  await agents.getByRole('button', {name: 'Priority'}).click();

  // Sub-agents still at work nest under their conversation, folded.
  const working = agents.locator('li[data-state="working"]');
  await expect(working.locator('.agent-subagents-toggle')).toHaveText('1 sub-agent working');
  await expect(working.locator('.agent-subagent')).toHaveCount(0);
  await working.locator('.agent-row').focus();
  await page.keyboard.press('ArrowRight');
  await expect(working.locator('.agent-subagent')).toContainText('Find the flaky test');
  await expect(working.locator('.agent-subagent-detail')).toHaveText('Searching the code · Checking retry timing');
  await working.locator('.agent-subagent').click();
  const childPanel = page.locator('.subagent-panel:visible');
  await expect(childPanel.locator('.subagent-prompt-text')).toHaveText('Investigate a timing failure.');
  await childPanel.getByRole('button', {name:'Back to parent'}).click();
  await working.locator('.agent-row').focus();
  await page.keyboard.press('ArrowLeft');
  await expect(working.locator('.agent-subagent')).toHaveCount(0);
  // The main agent's turn ends while its sub-agent works on: the row's own line says Running, and
  // does not count the sub-agent again (it truncated as "Running · 1 sub-ag…"): the nested row does.
  Object.assign(f.sessions[0], {busy: false}); Object.assign(f.sessions[0].agents[0], {status: 'done', phase: ''});
  await expect(working.locator('.agent-meta')).toHaveText(/^(alpha feature\s*)?Running$/i, {timeout: 10000});
  await expect(working.locator('.agent-subagents-toggle')).toHaveText('1 sub-agent working');
  Object.assign(f.sessions[0], {busy: true, status: 'running'}); Object.assign(f.sessions[0].agents[0], {status: 'running', phase: 'tool'});

  // Keyboard: j/k move, Space peeks, Enter opens.
  const rows = agents.locator('.agent-row');
  await rows.first().focus();
  await page.keyboard.press('j'); await expect(rows.nth(1)).toBeFocused();
  await page.keyboard.press('j'); await expect(rows.nth(2)).toBeFocused();
  await page.keyboard.press('k'); await expect(rows.nth(1)).toBeFocused();
  await page.keyboard.press(' ');
  const peek = page.locator('dialog.peek-dialog');
  await expect(peek).toBeVisible();
  await expect(peek).toHaveAttribute('aria-label', /Deploy preview/);
  await page.keyboard.press('Escape');
  await expect(peek).toHaveCount(0);
  await rows.nth(1).focus();
  await page.keyboard.press('Enter');
  await expect(sessionChoice).toHaveValue('failing-session');

  // Filter as you type: / focuses it, Escape clears it.
  await rows.first().focus();
  await page.keyboard.press('/');
  const filter = agents.getByRole('searchbox', {name: 'Filter agents'});
  await expect(filter).toBeFocused();
  await page.keyboard.type('flaky');
  await expect(rows).toHaveCount(1);
  await expect(rows.first()).toContainText('Index the API');
  await expect(agents.locator('.agents-summary')).toHaveText('1 of 5');
  await page.keyboard.press('Escape');
  await expect(filter).toHaveValue('');
  await expect(rows).toHaveCount(5);

  const status = agents.getByRole('combobox', { name: 'Filter by agent status' });
  await status.selectOption('failed');
  await expect(rows).toHaveCount(1);
  await expect(rows.first()).toContainText('Deploy preview');
  const maxTransition = (node, pseudo) => Math.max(...getComputedStyle(node, pseudo).transitionDuration.split(',').map(s => parseFloat(s) * (s.endsWith('ms') ? 1 : 1000)));
  await page.emulateMedia({reducedMotion:'reduce'});
  await expect.poll(() => agents.locator('.agent-views button').first().evaluate(maxTransition)).toBeLessThanOrEqual(0.01);
  await page.emulateMedia({reducedMotion:'no-preference'});
  await filter.fill('flaky');
  await expect(rows).toHaveCount(0);
  await expect(status).toHaveValue('failed');
  await filter.press('Escape');
  await expect(rows).toHaveCount(5);
  await expect(status).toHaveValue('');

  // Every conversation row has the same menu, in one order, Delete last.
  const menu = page.locator('.context-menu[data-depth="0"]');
  // The development build adds Inspect element after everything, in its own section.
  const entries = () => menu.evaluate(n => [...n.children].map(child => child.getAttribute('role') === 'separator' ? '—' : child.querySelector('.context-menu-label')?.textContent || '')).then(list => list.join('|').replace(/\|—\|Inspect element$/, '').split('|'));
  const expected = ['Open', 'Open in new tab', 'Open beside', 'Open below', 'Open in new window', 'Move to new page', 'Peek', '—', 'Rename', 'Pin', 'Mark as read', '—', 'Copy ID', 'Stop', 'Open in Terminal…', 'Continue in Claude Code…', '—', 'Archive…', 'Delete'];
  await agents.locator('li', {hasText: 'Refactor the parser'}).locator('.agent-row').click({button: 'right'});
  await expect(menu).toBeVisible();
  assert.deepEqual(await entries(), expected, 'the Agents row menu');
  await expect(menu.getByRole('menuitem', {name: /^Stop/})).toBeDisabled();
  await expect(menu.getByRole('menuitem', {name: /^Mark as read/})).toBeEnabled();
  await page.keyboard.press('Escape');
  await lines.filter({hasText: 'Refactor the parser'}).locator('.conversation-link').click({button: 'right'});
  await expect(menu).toBeVisible();
  assert.deepEqual(await entries(), expected, 'the Workspaces row menu is the same');
  await menu.getByRole('menuitem', {name: /^Copy ID/}).click();
  await expect.poll(() => page.evaluate(() => window.__copied)).toEqual(['review-session']);

  // Mark as read (m) clears the unread dot.
  const review = agents.locator('li', {hasText: 'Refactor the parser'});
  await expect(review.locator('.unread-dot')).toBeVisible();
  // Read, it goes to Done, folded here: the focus goes to the row that was next, so the keyboard goes on.
  await agents.locator('[data-group="idle"] .agents-group-title').click();
  await review.locator('.agent-row').focus();
  await page.keyboard.press('m');
  await expect(review).toHaveCount(0);
  await expect(working.locator('.agent-row')).toBeFocused();
  await page.keyboard.press('k');
  await expect(working.locator('.agent-row')).not.toBeFocused();
  await agents.locator('[data-group="idle"] .agents-group-title').click();
  await expect(review.locator('.unread-dot')).toHaveCount(0);

  // Rename in place (F2).
  await review.locator('.agent-row').focus();
  await page.keyboard.press('F2');
  const name = agents.getByRole('textbox', {name: 'Conversation name'});
  await expect(name).toBeFocused();
  await name.fill('Parser split');
  await page.keyboard.press('Enter');
  await expect(agents.locator('.agent-row', {hasText: 'Parser split'})).toBeVisible();
  assert.deepEqual(f.mutations.filter(m => m.method === 'RenameConversation').map(m => m.body), [{sessionId: 'review-session', title: 'Parser split'}]);

  // Pin (p): kept by the Runner, on top of the list, and the pin never covers the age.
  await agents.locator('.agent-row', {hasText: 'Ship release notes'}).focus();
  await page.keyboard.press('p');
  await expect(agents.locator('[data-group="pinned"] .agent-row')).toHaveCount(1);
  await expect(agents.locator('[data-group="pinned"] .agent-row')).toContainText('Ship release notes');
  // The row is a new one in its new group: the focus goes with it, so the keyboard keeps its place.
  await expect(agents.locator('[data-group="pinned"] .agent-row')).toBeFocused();
  // Also when the window is not the one in front: that blurs the row, which keeps the focus in its document.
  await agents.locator('[data-group="pinned"] .agent-row').evaluate(row => row.dispatchEvent(new FocusEvent('focusout', {bubbles: true})));
  await page.keyboard.press('p');
  await expect(agents.locator('[data-group="pinned"]')).toHaveCount(0);
  await expect(agents.locator('.agent-row', {hasText: 'Ship release notes'})).toBeFocused();
  // Focus left for nothing while the change is on its way is left there.
  let dropped; const pinLate = new Promise(resolve => { dropped = resolve; });
  await page.route('**/PinConversation', async route => { await pinLate; await route.continue(); });
  await page.keyboard.press('p');
  await page.evaluate(() => document.activeElement.blur());
  dropped();
  await expect(agents.locator('[data-group="pinned"] .agent-row')).toHaveCount(1);
  assert.equal(await page.evaluate(() => document.activeElement === document.body), true, 'a moved row took the focus back');
  await page.unroute('**/PinConversation');
  // A sub-agent of the row that moves keeps it too.
  await working.locator('.agent-row').focus();
  await page.keyboard.press('ArrowRight');
  await page.keyboard.press('j');
  await expect(working.locator('.agent-subagent')).toBeFocused();
  await page.keyboard.press('p');
  await expect(agents.locator('[data-group="pinned"] .agent-subagent')).toBeFocused();
  await page.keyboard.press('p');
  await expect(agents.locator('[data-group="pinned"] .agent-subagent')).toHaveCount(0);
  await expect(working.locator('.agent-subagent')).toBeFocused();
  await page.keyboard.press('ArrowLeft');
  await expect(working.locator('.agent-subagent')).toHaveCount(0);
  await agents.locator('[data-group="pinned"] .agent-row').focus();
  // Nor does a row that moves take it from where it went.
  let saved; const pinHeld = new Promise(resolve => { saved = resolve; });
  await page.route('**/PinConversation', async route => { await pinHeld; await route.continue(); });
  await page.keyboard.press('p');
  await agents.getByRole('searchbox', {name: 'Filter agents'}).click();
  saved();
  await expect(agents.locator('[data-group="pinned"]')).toHaveCount(0);
  await expect(agents.getByRole('searchbox', {name: 'Filter agents'})).toBeFocused();
  await page.unroute('**/PinConversation');
  f.pins.length = 0;
  await agents.locator('.agent-row', {hasText: 'Ship release notes'}).focus();
  await page.keyboard.press('p');
  await expect(agents.locator('[data-group="pinned"] .agent-row')).toBeFocused();
  assert.deepEqual(f.pins.map(p => [p.method, p.body]), [['PinConversation', {sessionId: 'beta-session', pinned: true}]]);
  assert.ok(Number(session('beta-session').pinnedAtUnixMillis) > 0, 'the Runner keeps the pin');
  // Focused, a row shows its buttons, as it does hovered: neither here.
  await page.evaluate(() => document.activeElement.blur());
  await page.mouse.move(1430, 890);
  const pinnedRow = agents.locator('[data-group="pinned"] li');
  const [age, pin] = await Promise.all([pinnedRow.locator('.agent-age').boundingBox(), pinnedRow.locator('.agent-pin').boundingBox()]);
  assert.ok(age && !pin, 'a pinned row shows its age, not a pin button, when not hovered');
  await pinnedRow.hover();
  await expect(pinnedRow.locator('.agent-age')).toBeHidden();
  await expect(pinnedRow.locator('.agent-pin')).toHaveAttribute('aria-pressed', 'true');
  await shot(page, 'pinned-dark-1440');

  // The phone sees the desktop's pin.
  const offer = await fetch(`${f.url}/lazybox.bench.v1.RunnerService/BeginDevicePairing`, {method: 'POST', headers: {authorization: `Bearer ${f.token}`, 'content-type': 'application/json'}, body: JSON.stringify({grants: ['respond']})}).then(r => r.json());
  const phoneContext = await browser.newContext({...devices['iPhone 13']});
  const phone = await phoneContext.newPage(); await collectPageErrors(phone, errors);
  await phone.goto(offer.url);
  await phone.getByRole('textbox', {name: 'Name this phone'}).fill('iPhone');
  await phone.getByRole('button', {name: 'Pair this phone'}).click();
  await phone.getByRole('button', {name: 'Open inbox'}).click();
  // It still waits for an answer, so it stays with what needs the person, marked pinned (a pin never hides a request).
  const phoneRow = title => phone.locator('.remote-row').filter({hasText: title});
  await expect(phone.locator('.group-needs-input .remote-row[data-pinned]')).toContainText('Ship release notes');
  await expect(phoneRow('Ship release notes').locator('.remote-pin-mark')).toBeVisible();
  // A phone that may respond pins too, and the computer shows it.
  await phoneRow('Deploy preview').getByRole('button', {name: 'Actions for Deploy preview'}).click();
  await phone.getByRole('dialog', {name: 'Actions'}).getByRole('button', {name: 'Pin', exact: true}).click();
  await expect(phone.locator('.group-pinned .remote-row')).toContainText('Deploy preview');
  await expect(agents.locator('[data-group="pinned"] .agent-row')).toHaveText([/Ship release notes/, /Deploy preview/], {timeout: 10_000});
  await reviewShot(phone, {path: '.cache/agents-visible-phone-pinned.png'});
  // Pins this phone kept on itself before the Runner kept them move to the Runner, once.
  const deviceId = [...f.remote.devices.keys()][0];
  await phone.evaluate(id => localStorage.setItem(`remote:${id}:pins:v1`, JSON.stringify(['review-session'])), deviceId);
  await phone.reload();
  await expect.poll(() => Number(session('review-session').pinnedAtUnixMillis || 0), {timeout: 10_000}).toBeGreaterThan(0);
  await expect(phoneRow('Parser split').locator('[data-agent-highlight="added"]')).toBeVisible();
  await expect.poll(() => phone.evaluate(id => localStorage.getItem(`remote:${id}:pins:v1`), deviceId)).toBe('[]');
  await expect(phone.locator('.group-pinned .remote-row')).toHaveCount(2);
  await expect(phoneRow('Old exploration')).toHaveCount(1);

  // Open beside: that conversation in a chat group of its own, right of the conversation on screen
  // (a workspace's conversations are tabs, so it may move out of the chat group into its own).
  const chatGroups = page.locator('.dv-groupview').filter({has: page.locator('.dock-tab[data-kind="chat"]')});
  const groupsBefore = await chatGroups.count();
  await agents.locator('.agent-row', {hasText: 'Index the API'}).click({button: 'right'});
  await menu.getByRole('menuitem', {name: /^Open beside/}).click();
  await expect(chatGroups).toHaveCount(groupsBefore + 1);
  const beside = page.locator('.page-layout .panel-chat').filter({visible: true, hasText: 'Index the API'});
  await expect(beside).toHaveCount(1);
  await expect.poll(async () => { const xs = await page.locator('.page-layout .panel-chat').filter({visible: true}).evaluateAll(nodes => nodes.map(node => node.getBoundingClientRect().x)); const own = (await beside.boundingBox())?.x ?? -1; return xs.length > 1 && own === Math.max(...xs); }, {message: 'the conversation opened beside is the rightmost chat'}).toBe(true);
  await shot(page, 'beside-dark-1440');

  // Archive asks, then the conversation leaves both lists; Delete asks and can be cancelled.
  await lines.filter({hasText: 'Old exploration'}).locator('.conversation-link').click({button: 'right'});
  await menu.getByRole('menuitem', {name: /^Archive…/}).click();
  const archive = page.getByRole('dialog', {name: 'Archive conversation'});
  await expect(archive).toContainText('History keeps it');
  await archive.getByRole('button', {name: 'Archive', exact: true}).click();
  await expect(archive).toHaveCount(0);
  await expect(agents.locator('.agent-row', {hasText: 'Old exploration'})).toHaveCount(0);
  await expect(lines).toHaveCount(2);
  assert.deepEqual(f.pins.at(-1), {method: 'ArchiveConversation', body: {sessionId: 'old-session', archived: true}});
  // The phone stops listing it too.
  await expect(phoneRow('Old exploration')).toHaveCount(0, {timeout: 10_000});
  await phoneContext.close();
  await agents.locator('.agent-row', {hasText: 'Deploy preview'}).click({button: 'right'});
  await menu.getByRole('menuitem', {name: /^Delete$/}).click();
  await expect(agents.locator('.agent-row', {hasText:'Deploy preview'})).toHaveCount(0);
  await page.locator('.toast').getByRole('button',{name:'Undo',exact:true}).click();
  await expect(agents.locator('.agent-row', {hasText:'Deploy preview'})).toBeVisible();

  // The Inbox opens as the Agents panel, its first row focused; no popover over the work.
  await page.locator('.inbox-action').click();
  await expect(page.getByRole('dialog', {name: 'Inbox'})).toHaveCount(0);
  await expect(agents.locator('.agent-row').first()).toBeFocused();
  // ] ] i too.
  await page.locator('.workspace-brand').click();
  await page.keyboard.press(']'); await page.keyboard.press(']'); await page.keyboard.press('i');
  await expect(agents.locator('.agent-row').first()).toBeFocused();

  assert.equal(f.mutations.filter(m => ['Apply', 'OpenSession', 'CloseSession', 'DeleteConversation'].includes(m.method)).length, 0, 'nothing started, stopped, answered or deleted an agent');
  // Only explicit Start both can send work, on this isolated pair.
  for (const collectionId of ['alpha','beta']) f.sessions.push({...base, collectionId, id: 'pair-'+collectionId, title: 'Try '+collectionId, status: 'done'});
  const docs = [], bound = new Set(), sent = [];
  const contract = {title: 'Comparison', digest: 'same', criteria: [{id:'check-1', expected:'Compiles', required:true}]};
  await page.route('**/GetDeliveryOutcome', route => {
    const {sessionId} = route.request().postDataJSON();
    if (!bound.has(sessionId)) return route.fulfill({status:400,json:{code:'failed_precondition',message:'no delivery contract'}});
    const current = sessionId === 'pair-alpha';
    return route.fulfill({json:{contract,current:'latest',candidates:[{current,candidate:current?'latest':'old',verdict:'passed',criteria:[{id:'check-1',state:'passed'}]}]}});
  });
  await page.route('**/PutArtifact', route => {
    const doc = route.request().postDataJSON();
    docs.push(doc);
    return route.fulfill({json:{id:doc.collectionId,contentVersion:1}});
  });
  await page.route('**/BindDelivery', route => {
    bound.add(route.request().postDataJSON().sessionId);
    return route.fulfill({json:{digest:contract.digest}});
  });
  await page.route('**/Apply', route => {
    sent.push(route.request().postDataJSON());
    return route.fulfill({json:{}});
  });
  await page.reload();
  await agents.getByRole('button',{name:'Compare implementations'}).click();
  const compare = page.getByRole('dialog',{name:'Compare implementations'});
  await compare.getByLabel('Conversation A').selectOption('pair-alpha');
  await expect(compare.getByLabel('Conversation B').locator('option[value="review-session"]')).toBeDisabled();
  await compare.getByLabel('Conversation B').selectOption('pair-beta');
  await compare.getByLabel('Shared objective').fill('Build the parser');
  await compare.getByLabel('Acceptance checks').fill('Compiles');
  assert.equal(sent.length,0);
  await expect(compare).toHaveCSS('animation-name', 'compare-enter');
  await shot(page, 'comparison');
  await compare.getByText('Start both').click();
  await expect(compare).toContainText('Both briefs sent');
  await expect(compare).toContainText('Earlier files only');
  await expect(compare.locator('td')).toHaveText(['passed','—']);
  await page.route('**/ListWorkspaceChanges', route => route.fulfill({json:{repositories:[{member:'parser',files:[{path:'parse.ts'}],committed:[{path:'parse.ts'}]}]}}));
  await page.route('**/ListReviewComments', route => route.fulfill({json:{comments:[{disposition:'sent'},{disposition:'resolved'}]}}));
  await page.route('**/GetTelemetry', route => route.fulfill({json:{groups:route.request().postDataJSON().execution === 'pair-alpha' ? [{nanos:'2500000000',unpriced:'1'}] : []}}));
  await compare.getByRole('button',{name:'Compare files, reviews and cost'}).click();
  await expect(compare.getByRole('row',{name:/Estimated cost/}).locator('td')).toHaveText(['Execution · $2.50 (partial)','Execution · Unknown']);
  await expect(compare.getByRole('row',{name:/Unresolved workspace/}).locator('td')).toHaveText(['1','1']);
  await expect(compare.getByText('1 changed',{exact:true})).toHaveCount(2);
  assert.equal(docs.length,2);
  assert.equal(docs[0].content,docs[1].content);
  assert.deepEqual(sent.map(s=>s.sessionId).sort(),['pair-alpha','pair-beta']);
  assert.equal(sent[0].message.text,sent[1].message.text);
  await compare.getByText('Close',{exact:true}).click();
  await page.emulateMedia({reducedMotion:'reduce'});
  await agents.getByRole('button',{name:'Compare implementations'}).click();
  await expect(compare).toHaveCSS('animation-name','none');
  await expect.poll(() => page.locator('.workspace-header nav .selected').evaluate(maxTransition, '::after')).toBeLessThanOrEqual(0.01);
  await page.keyboard.press('Escape');
  await expect(compare).toHaveCount(0);
  // Parser split is open beside the chat and automatically seen. Fail a background session.
  Object.assign(session('failing-session'), {agents:[root('failed', Date.now())]});
  await expect(agents.locator('.agent-row', {hasText:'Deploy preview'}).locator('.unread-dot')).toBeVisible({timeout:10000});
  await agents.getByRole('button', {name:'Preview unread updates'}).click();
  await expect(catchUp).toHaveCSS('animation-name','none');
  await catchUp.getByRole('button', {name:/Deploy preview/}).click();
  await page.keyboard.press('m');
  await expect(catchUp.locator('.catch-list')).not.toContainText('Deploy preview');
  await expect(catchUp.getByRole('button', {name:/Ship release notes/})).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(catchUp).toHaveCount(0);
  await expect(sessionChoice).toHaveValue(f.sessions.find(row => row.title === 'Ship release notes').id);
  f.missions.seedPlanned({title:'Search rollout', tasks:[
    {id:'api', title:'Build search API'}, {id:'client', title:'Connect client', dependsOn:['api']},
    {id:'docs', title:'Document search', dependsOn:['api']},
  ]});
  await page.goto(origin + '/?view=workspace#token=' + f.token);
  const factoryButton = page.getByRole('navigation', {name:'Pages'}).getByRole('button', {name:'Factory', exact:true});
  await expect(factoryButton).toContainText('Experimental');
  await factoryButton.click();
  await expect(page.locator('.missions-heading')).toContainText('Experimental');
  await page.locator('.mission-directory-row', {hasText:'Search rollout'}).click();
  await expect(page.locator('.missions-header .factory-stage')).toBeVisible();
  const jump = page.getByRole('button', {name:'2 tasks wait on Build search API'});
  await jump.press('Enter');
  const prerequisite = page.getByRole('heading', {name:'Build search API', exact:true});
  await expect(prerequisite).toBeFocused();
  await expect(prerequisite).toBeInViewport();
  await jump.click();
  await expect(prerequisite).toBeFocused();
  await drainPageErrors(errors);assert.deepEqual(errors, []);
  console.log('PASS agents visible: Workspaces above Agents in dark/light at 1440 and 1024, no scrolling tab strip, no pin over an age, a full-height background; every workspace lists its conversations with status and age, folds and remembers; Priority/By workspace, folded counts, unread dots, nested sub-agents, j/k/Space/Enter, filter as you type; one conversation menu in order with Delete last; rename, mark read, pin kept by the Runner and shown on the phone, open beside, archive confirmed and deletion undone; the Inbox opens the Agents panel. Fake Runner.');
} finally { await browser?.close(); await server.close(); await f.close(); }
