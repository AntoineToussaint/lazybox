import { collectPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';
// Fixture only: a structured result gets the view made for its shape. A forked
// skill hands back a JSON array of findings; its sub-agent card shows them as
// rows (severity, a file link that opens, the summary, the failure scenario on
// request, Fix and Copy) with the original JSON a toggle away. A result of
// another shape stays a JSON block. WebKit and Chromium.
import { createServer, testViteCache } from './fixtures/vite-cache.mjs';
import react from '@vitejs/plugin-react';
import { chromium, webkit, expect } from './fixtures/playwright.mjs';
import { fileURLToPath } from 'node:url';
import { mkdir } from 'node:fs/promises';
import assert from 'node:assert/strict';
import { startRunnerFixture } from './fixtures/runner-ui.mjs';
import { reviewShot } from './fixtures/review-shot.mjs';

const f = await startRunnerFixture();
const b64 = value => Buffer.from(JSON.stringify(value)).toString('base64');
const now = Date.now(), at = offset => new Date(now + offset).toISOString();
const FINDINGS = [
  { file: 'services/api/handler.go', line: 155, summary: 'The retry loop never resets its backoff.', failure_scenario: 'After one 503 every later request waits the full 30 s.', severity: 'important' },
  { file: 'services/api/store.go', line: 42, summary: 'The cache key ignores the tenant.', failure_scenario: 'Two tenants read each other\'s rows after a cache hit.', severity: 'important' },
  // A line written into the path, as models often do: the link opens routes.go at line 9.
  { file: 'services/api/routes.go:9', summary: 'An unused import.', severity: 'nit' },
  // A URL names no file: the row shows it as written, not as a link.
  { file: 'https://example.com/services/api/docs.go', summary: 'A stale doc link.', severity: 'nit' },
];
const OTHER = [{ name: 'handler', calls: 3 }];
const SKILL = 'attempt-0:claude-tool:toolu_review', TASK = 'claude-tool:toolu_other';
Object.assign(f.sessions[0], { title: 'Review the handler', provider: 'claude', status: 'running', busy: false, agents: [{ id: 'root', status: 'done' }] });
const ch = f.openEvents('alpha-session');
const push = (offset, event) => ch.push(event.data === undefined ? event : { ...Object.fromEntries(Object.entries(event).filter(([k]) => k !== 'data')), providerDataJson: b64(event.data) }, at(offset));
const call = (id, name, status, extra = {}) => ({ type: 'tool_call', id, name, status, ...extra });
push(-60000, { type: 'operation_accepted', text: 'Review my changes.' });
push(-59000, { type: 'turn_started' });
// A forked skill: its call names it, its steps come under the call, the call's result is its end.
push(-58000, { type: 'tool_activity', data: call('toolu_review', 'Skill', 'running', { input: { skill: 'code-review', args: 'high' } }) });
push(-57000, { type: 'tool_activity', agentId: SKILL, data: call('s1', 'Bash', 'running', { input: { command: 'git diff main...HEAD --stat' } }) });
push(-56900, { type: 'tool_activity', agentId: SKILL, data: call('s1', undefined, 'completed', { output: ' 3 files changed' }) });
push(-30000, { type: 'tool_activity', data: { type: 'tool_call', id: 'toolu_review', status: 'completed', output: 'Skill "code-review" completed (forked execution).\n\nResult:\n```json\n' + JSON.stringify(FINDINGS, null, 2) + '\n```' } });
// A sub-agent whose JSON has another shape.
push(-29000, { type: 'tool_activity', data: call('toolu_other', 'Task', 'running', { input: { description: 'Count handler calls', prompt: 'Count the calls.', subagent_type: 'general-purpose' } }) });
push(-28900, { type: 'agent_status', agentId: TASK, parentAgentId: 'root', nativeId: 'task-other', status: 'running', name: 'Count handler calls', agentKind: 'local_agent', data: { toolUseId: 'toolu_other', subagentType: 'general-purpose', prompt: 'Count the calls.' } });
push(-20000, { type: 'tool_activity', data: { type: 'tool_call', id: 'toolu_other', status: 'completed', output: JSON.stringify(OTHER) } });
push(-19990, { type: 'agent_status', agentId: TASK, status: 'done', data: { toolUseId: 'toolu_other' } });
push(-10000, { type: 'message_delta', text: 'The review found three things.' });
push(-9000, { type: 'turn_ended', status: 'completed' });

const server = await createServer({ ...testViteCache(import.meta.url), configFile: false, logLevel: 'error', root: fileURLToPath(new URL('../apps/web', import.meta.url)), plugins: [react()], server: { host: '127.0.0.1', port: 0, proxy: { '/lazybox.bench.v1.RunnerService/': { target: f.url } } } });
const browsers = [];
try {
  await server.listen(); await mkdir('.cache', { recursive: true });
  const base = `http://127.0.0.1:${server.httpServer.address().port}`;
  for (const [name, engine] of [['webkit', webkit], ['chromium', chromium]]) {
    const browser = await engine.launch({ headless: true }); browsers.push(browser);
    const page = await browser.newPage({ viewport: { width: 1440, height: 960 } });
    page.setDefaultTimeout(15000);
    const errors = await collectPageErrors(page);
    // What Copy puts on the clipboard, without asking the browser for clipboard permission.
    await page.addInitScript(() => { window.__copied = []; Object.defineProperty(navigator.clipboard, 'writeText', { configurable: true, value: async text => { window.__copied.push(text); } }); });
    await page.goto(`${base}/?view=workspace&collection=alpha&session=alpha-session#token=${f.token}`);
    const chat = page.locator('.embedded-chat:visible').first(), messages = chat.locator('.messages:visible');
    const skill = messages.locator('.subagent-card').filter({ hasText: 'code-review' });
    await expect(skill).toHaveAttribute('data-status', 'done');

    // Closed, the card sums the findings up instead of quoting the JSON's first characters.
    await expect(skill.locator('.subagent-outcome-text')).toHaveText('4 findings · 2 important · 2 nit');
    await skill.getByRole('button', { name: 'Show full result' }).click();
    const result = skill.locator('.subagent-result');
    const view = result.locator('.result-view[data-view="findings"]');
    await expect(view.locator('.result-view-header')).toHaveText('4 findings · 2 important · 2 nit');
    const rows = view.getByRole('list', { name: 'Findings' }).locator(':scope > li');
    await expect(rows).toHaveCount(4);
    await expect(rows.nth(0).locator('.review-severity')).toHaveText('important');
    await expect(rows.nth(0).locator('.review-severity')).toHaveClass(/sev-major/);
    await expect(rows.nth(2).locator('.review-severity')).toHaveClass(/sev-nit/);
    await expect(rows.nth(0).locator('.finding-summary')).toHaveText('The retry loop never resets its backoff.');
    await expect(result.locator('pre')).toHaveCount(0);
    // Rows are opaque and stacked, none over another.
    {
      const boxes = await rows.evaluateAll(nodes => nodes.map(n => { const r = n.getBoundingClientRect(); return { top: r.top, bottom: r.bottom, background: getComputedStyle(n).backgroundColor }; }));
      for (const [i, box] of boxes.entries()) {
        assert.ok(!/rgba\([^)]*,\s*0(\.\d+)?\)$|transparent/.test(box.background), `${name}: row ${i} is opaque (${box.background})`);
        if (i) assert.ok(box.top >= boxes[i - 1].bottom - 0.5, `${name}: row ${i} starts below row ${i - 1}`);
      }
    }

    // The failure scenario, on request, from the keyboard.
    const scenario = rows.nth(0).locator('.finding-scenario');
    await expect(scenario.locator('p')).toBeHidden();
    await scenario.locator('summary').focus();
    await page.keyboard.press('Enter');
    await expect(scenario.locator('p')).toHaveText('After one 503 every later request waits the full 30 s.');
    await expect(rows.nth(2).locator('.finding-scenario')).toHaveCount(0);

    // file:line is a link the workspace resolves, and it opens the file.
    const resolves = () => f.calls.filter(c => c.method === 'ResolveWorkspacePath' && c.body.path === 'services/api/handler.go').length;
    const before = resolves();
    const link = rows.nth(0).getByRole('button', { name: 'services/api/handler.go:155' });
    await expect(link).toHaveClass(/file-reference/);
    await link.click();
    await expect.poll(resolves).toBe(before + 1);
    await expect(page.locator('section.workspace-panel.panel-editor').getByRole('tab').filter({ hasText: 'handler.go' })).toHaveCount(1);

    // A path with its line is the file at that line; a URL is not a link.
    const routes = () => f.calls.filter(c => c.method === 'ResolveWorkspacePath' && c.body.path === 'services/api/routes.go').length;
    const routesBefore = routes();
    await rows.nth(2).getByRole('button', { name: 'services/api/routes.go:9', exact: true }).click();
    await expect.poll(routes).toBe(routesBefore + 1);
    assert.equal(f.calls.filter(c => c.method === 'ResolveWorkspacePath' && /:9$/.test(c.body.path)).length, 0, `${name}: the line is not part of the path`);
    await expect(rows.nth(3).getByRole('button')).toHaveCount(2);
    await expect(rows.nth(3).locator('code.finding-file')).toHaveText('https://example.com/services/api/docs.go');

    // Fix puts the finding in the message box, for the person to send; nothing is sent.
    const sent = () => f.calls.filter(c => c.method === 'Apply' && c.body.sessionId === 'alpha-session').length;
    const sentBefore = sent();
    const box = page.getByRole('textbox', { name: 'Message', exact: true });
    await box.fill('');
    await rows.nth(1).getByRole('button', { name: 'Fix: The cache key ignores the tenant.' }).click();
    await expect(box).toHaveValue(/Verify this finding against the current workspace/);
    await expect(box).toHaveValue(/\*\*Important: The cache key ignores the tenant\.\*\* \(services\/api\/store\.go:42\)/);
    await expect(box).toHaveValue(/Failure scenario: Two tenants read each other's rows/);
    assert.equal(sent(), sentBefore, `${name}: Fix does not send`);
    await box.fill('');

    // Copy, from the keyboard.
    await rows.nth(2).getByRole('button', { name: 'Copy: An unused import.' }).focus();
    await page.keyboard.press('Enter');
    await expect.poll(() => page.evaluate(() => window.__copied.at(-1))).toBe('[nit] services/api/routes.go:9: An unused import.');

    // Raw JSON: the original document, and back.
    const raw = view.getByRole('button', { name: 'Raw JSON' });
    await expect(raw).toHaveAttribute('aria-expanded', 'false');
    await raw.click();
    await expect(view.getByRole('button', { name: 'Hide raw JSON' })).toHaveAttribute('aria-expanded', 'true');
    await expect(view.locator('pre')).toContainText('"failure_scenario": "After one 503 every later request waits the full 30 s."');
    await reviewShot(skill, { path: `.cache/result-views-findings-${name}.png` });
    await view.getByRole('button', { name: 'Hide raw JSON' }).click();
    await expect(view.locator('pre')).toHaveCount(0);

    // Another shape is not findings: it stays as it was written.
    const other = messages.locator(`.subagent-card[data-agent-id="${TASK}"]`);
    await other.getByRole('button', { name: 'Show full result' }).click();
    await expect(other.locator('.subagent-result')).toContainText('"calls":3');
    await expect(other.locator('.result-view')).toHaveCount(0);

    await drainPageErrors(errors); assert.deepEqual(errors, [], name);
    await browser.close();
    console.log(`PASS ${name}: findings view (header, rows, severity, file link resolves and opens, scenario on request, Fix fills the message box, Copy, Raw JSON); another shape stays JSON`);
  }
} finally { for (const browser of browsers) await browser.close().catch(() => {}); await server.close(); await f.close(); }
