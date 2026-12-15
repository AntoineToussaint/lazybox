// A file edit shown as the agent writes it (live events, never journaled),
// settling into its call's line; a change that arrives whole is revealed.
// Runs in Chromium and WebKit against the fixture Runner.
import {testViteCache, createServer} from './fixtures/vite-cache.mjs';
import react from '@vitejs/plugin-react';
import {chromium, webkit, expect} from './fixtures/playwright.mjs';
import {fileURLToPath} from 'node:url';
import assert from 'node:assert/strict';
import {mkdir} from 'node:fs/promises';
import {startRunnerFixture} from './fixtures/runner-ui.mjs';
import {collectPageErrors, drainPageErrors} from './fixtures/page-errors.mjs';
import {reviewShot} from './fixtures/review-shot.mjs';

const b64 = value => Buffer.from(JSON.stringify(value)).toString('base64');
const fixture = await startRunnerFixture();
const session = fixture.sessions[0];
Object.assign(session, {busy: true, status: 'running', agents: [{id: 'root', status: 'running'}]});
const root = session.workingDirectory;
const channel = fixture.openEvents(session.id);
const old = new Date(Date.now() - 10 * 60_000).toISOString();
const push = (event, at) => channel.push({turnId: 't1', ...event}, at);
const tool = (id, fields, at) => push({type: 'tool_activity', providerDataJson: b64({type: 'tool_call', id, ...fields})}, at);
push({type: 'operation_accepted', text: 'Fix the owner check'}, old);
// An edit from long ago: shown settled, never revealed again.
tool('earlier', {name: 'Edit', status: 'running', input: {file_path: `${root}/api/old.go`, old_string: 'a', new_string: 'b'}}, old);
tool('earlier', {status: 'completed', output: 'ok'}, old);
push({type: 'message_delta', text: 'Writing the new check now.'}, old);

const server = await createServer({...testViteCache(import.meta.url), configFile: false, root: fileURLToPath(new URL('../apps/web', import.meta.url)), plugins: [react()], server: {host: '127.0.0.1', port: 0, proxy: {'/lazybox.bench.v1.RunnerService/': {target: fixture.url}}}});
const browsers = [];
try {
  await server.listen();
  await mkdir('.cache', {recursive: true});
  const url = `http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&collection=alpha&session=alpha-session#token=${fixture.token}`;
  for (const [round, engine] of [chromium, webkit].entries()) {
    const browser = await engine.launch({headless: true}); browsers.push(browser);
    const page = await browser.newPage({viewport: {width: 1300, height: 900}});
    page.setDefaultTimeout(15000);
    const errors = await collectPageErrors(page);
    await page.goto(url);
    const messages = page.locator('.messages:visible').first();
    await expect(messages.getByText('Writing the new check now.')).toBeVisible();
    // Activity in Verbose: settled edits show their changed lines.
    const cycle = page.getByTitle('Cycle conversation activity detail').first();
    for (let i = 0; i < 3 && (await cycle.textContent())?.trim() !== 'Verbose'; i++) await cycle.click();
    await expect(cycle).toHaveText('Verbose');

    // ── Claude writes a file: its input arrives in pieces, as live events.
    const id = `write-${round}`, path = `${root}/api/owner_${round}.go`;
    const content = 'package api\n\nfunc canRead(owner, caller string) bool {\n\treturn owner == caller\n}\n';
    const input = JSON.stringify({file_path: path, content});
    let sent = 0;
    const say = upTo => { const delta = input.slice(sent, upTo); channel.live({type: 'tool_input_live', name: 'Write', providerDataJson: b64({id, name: 'Write', offset: sent, delta})}); sent = upTo; };
    // Unlike the replayed transcript, live input is only sent to current subscribers.
    await expect.poll(() => [...channel.clients].some(res => res.liveEvents && !res.destroyed)).toBe(true);
    say(input.indexOf('func'));
    const live = messages.locator(`.live-edit[data-tool-id="${id}"]`);
    await expect(live).toBeVisible();
    await expect(live.locator('.tool-line-row')).toContainText(`Writing api/owner_${round}.go`);
    const lines = live.locator('.live-diff pre > span[data-sign]');
    await expect(lines).toHaveText(['+package api', '+', '+']);
    // The change, never the call's input.
    await expect(live).not.toContainText('file_path');
    await expect(live).not.toContainText('{"');
    await expect(lines.last().locator('.live-caret')).toHaveCount(1);
    // New lines come in: an animation on the line, a highlight on what was added.
    assert.match(await lines.last().evaluate(el => getComputedStyle(el).animationName), /live-line-in/);
    say(input.indexOf('return'));
    await expect(lines).toHaveCount(4);
    await expect(lines.nth(2)).toHaveText(/^\+func canRead\(owner, caller string\) bool \{\s*$/);
    await expect(live.locator('.tool-meta')).toContainText('+4');
    await expect(live.locator('.live-caret')).toHaveCount(1);
    // Reduced motion: lines arrive still, the caret does not blink.
    await page.emulateMedia({reducedMotion: 'reduce'});
    await expect.poll(() => page.evaluate(() => document.documentElement.dataset.motion)).toBe('reduce');
    assert.equal(await lines.last().evaluate(el => getComputedStyle(el).animationName), 'none');
    assert.equal(await live.locator('.live-caret').evaluate(el => getComputedStyle(el).animationName), 'none');
    await page.emulateMedia({reducedMotion: 'no-preference'});
    await expect.poll(() => page.evaluate(() => document.documentElement.dataset.motion)).toBe('full');
    if (round === 0) await reviewShot(page, {path: '.cache/live-edits-writing.png', clip: await messages.boundingBox()});
    say(input.length);
    await expect(lines).toHaveCount(6);

    // Let the transcript follow the last streamed lines before clicking. A click
    // during layout can scroll the pane into history and freeze the visible rows.
    const bottomGap = () => messages.evaluate(el => el.scrollHeight - el.clientHeight - el.scrollTop);
    await expect.poll(bottomGap).toBeLessThanOrEqual(1);
    // The file named on the line opens.
    const reads = () => fixture.calls.filter(call => call.method === 'ReadWorkspaceFile').map(call => call.body.path);
    await live.getByRole('button', {name: `api/owner_${round}.go`, exact: true}).click();
    await expect.poll(() => reads().some(p => p.endsWith(`api/owner_${round}.go`))).toBe(true);

    // ── The call is recorded: the preview settles into its line, which does not reveal it a second time.
    tool(id, {name: 'Write', status: 'running', input: {file_path: path, content}}, new Date().toISOString());
    const settled = messages.locator(`.tool-line[data-tool-id="${id}"]:not(.live-edit)`);
    await expect(settled).toBeVisible();
    await expect.poll(bottomGap).toBeLessThanOrEqual(1);
    await expect(live).toHaveCount(0);
    await expect(settled.locator('.tool-line-row')).toContainText(`owner_${round}.go`);
    await expect(settled.locator('.tool-inline-diff')).toContainText('+package api');
    await expect(settled.locator('.tool-inline-diff')).not.toHaveAttribute('data-reveal', /.*/);
    // A late piece of a recorded call is dropped.
    channel.live({type: 'tool_input_live', name: 'Write', providerDataJson: b64({id, name: 'Write', offset: 0, delta: '{"file_path":"x"'})});
    tool(id, {status: 'completed', output: 'ok'}, new Date().toISOString());
    await expect(messages.locator('.live-edit')).toHaveCount(0);

    // ── A change that arrives whole (Codex): its lines come in one after another.
    const codex = `codex-${round}`;
    tool(codex, {name: 'File changes', status: 'completed', input: {changes: [{path: `${root}/api/owner.go`, kind: {type: 'update'}, diff: '@@ -1 +1 @@\n-return false\n+return owner == caller'}]}}, new Date().toISOString());
    const whole = messages.locator(`.tool-line[data-tool-id="${codex}"] .tool-inline-diff`);
    await expect(whole).toHaveAttribute('data-reveal', 'true');
    assert.match(await whole.locator('pre > span').last().evaluate(el => getComputedStyle(el).animationName), /live-line-in/);
    await page.emulateMedia({reducedMotion: 'reduce'});
    await expect.poll(() => whole.locator('pre > span').last().evaluate(el => getComputedStyle(el).animationName)).toBe('none');
    await page.emulateMedia({reducedMotion: 'no-preference'});
    // History is never revealed again.
    await expect(messages.locator('.tool-line[data-tool-id="earlier"] .tool-inline-diff')).not.toHaveAttribute('data-reveal', /.*/);

    // ── A preview the turn ends without recording goes away.
    channel.live({type: 'tool_input_live', name: 'Edit', providerDataJson: b64({id: `stray-${round}`, name: 'Edit', offset: 0, delta: `{"file_path":"${root}/api/x.go","old_string":"a"`})});
    await expect(messages.locator('.live-edit')).toHaveCount(1);
    push({type: 'turn_ended', status: 'completed'}, new Date().toISOString());
    await expect(messages.locator('.live-edit')).toHaveCount(0);
    push({type: 'operation_accepted', text: `Next round ${round}`}, new Date().toISOString());

    await drainPageErrors(errors); assert.deepEqual(errors, []);
    await browser.close();
  }
} finally {
  for (const browser of browsers) await browser.close().catch(() => {});
  await server.close(); await fixture.close();
}
