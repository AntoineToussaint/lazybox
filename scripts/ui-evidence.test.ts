// A UI gate that fails leaves evidence that explains it (RELEASE_GATES.md,
// "When a UI gate fails: its evidence"): every context's trace and each page's
// final screenshot, DOM and accessibility tree, kept only for a failing exit,
// never failing the gate itself, one folder per attempt so a retry keeps the
// failing attempt's. Driven with a fake browser: no browser is launched here.
import test from 'node:test';
import assert from 'node:assert/strict';
import { existsSync, mkdtempSync, readdirSync, readFileSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { evidenceRecorder } from './fixtures/playwright.mjs';
import { evidencePath, runGateCatalog } from './release-gates.mjs';

function fakeBrowser({ failScreenshot = false } = {}) {
  const calls: string[] = [];
  const page = {
    isClosed: () => false,
    url: () => 'http://127.0.0.1/app',
    screenshot: async ({ path }: { path: string }) => { if (failScreenshot) throw new Error('renderer busy'); writeFileSync(path, 'png'); },
    content: async () => '<main>Settings</main>',
    locator: () => ({ ariaSnapshot: async () => '- tab "Shortcuts"' }),
  };
  const context = {
    pages: () => [page],
    tracing: {
      start: async (options: { snapshots: boolean }) => { calls.push(`trace start${options.snapshots ? ' with snapshots' : ''}`); },
      stop: async ({ path }: { path: string }) => { calls.push('trace stop'); writeFileSync(path, 'zip'); },
    },
    close: async () => { calls.push('context close'); },
  };
  const browser = { newContext: async () => context, close: async () => { calls.push('browser close'); } };
  return { browser, calls };
}

test('a failing run keeps every context\'s trace and its pages\' final screenshot, DOM and accessibility tree', async () => {
  const evidenceDir = join(mkdtempSync(join(tmpdir(), 'evidence-')), 'gate', 'attempt-1');
  const recorder = evidenceRecorder({ evidenceDir, log: () => {} });
  const { browser, calls } = fakeBrowser();
  recorder.record(browser);
  await browser.newContext();
  await browser.close();
  assert.deepEqual(calls, ['trace start', 'trace stop', 'browser close'], 'the trace is written before the browser closes');
  recorder.finish(1);
  assert.deepEqual(readdirSync(join(evidenceDir, 'context-1')).sort(), ['page-1.aria.yml', 'page-1.html', 'page-1.png', 'trace.zip']);
  assert.match(readFileSync(join(evidenceDir, 'context-1', 'page-1.aria.yml'), 'utf8'), /tab "Shortcuts"/);
  assert.equal(existsSync(recorder.staging), false, 'the staging folder is removed');
});

test('a retry traces the DOM at every action; a first attempt stays lean', async () => {
  for (const full of [false, true]) {
    const recorder = evidenceRecorder({ evidenceDir: join(mkdtempSync(join(tmpdir(), 'evidence-')), 'gate'), full, log: () => {} });
    const { browser, calls } = fakeBrowser();
    recorder.record(browser);
    await browser.newContext();
    await browser.close();
    recorder.finish(0);
    assert.equal(calls[0], full ? 'trace start with snapshots' : 'trace start');
  }
});

test('a passing run keeps nothing', async () => {
  const evidenceDir = join(mkdtempSync(join(tmpdir(), 'evidence-')), 'gate', 'attempt-1');
  const recorder = evidenceRecorder({ evidenceDir, log: () => {} });
  const { browser } = fakeBrowser();
  recorder.record(browser);
  const context = await browser.newContext();
  await context.close();
  await browser.close();
  recorder.finish(0);
  assert.equal(existsSync(evidenceDir), false);
  assert.equal(existsSync(recorder.staging), false);
});

test('capturing never fails the gate: a screenshot that cannot be taken is skipped, the rest is kept', async () => {
  const evidenceDir = join(mkdtempSync(join(tmpdir(), 'evidence-')), 'gate', 'attempt-1');
  const notes: string[] = [];
  const recorder = evidenceRecorder({ evidenceDir, log: message => notes.push(message), stepMs: 50 });
  const { browser } = fakeBrowser({ failScreenshot: true });
  recorder.record(browser);
  await browser.newContext();
  await browser.close();
  recorder.finish(1);
  assert.deepEqual(readdirSync(join(evidenceDir, 'context-1')).sort(), ['page-1.aria.yml', 'page-1.html', 'trace.zip']);
  assert.ok(notes.some(note => note.includes('screenshot: renderer busy')), notes.join(''));
});

test('each attempt of a UI gate has its own evidence folder, so a retry keeps the failing attempt\'s', async () => {
  const root = mkdtempSync(join(tmpdir(), 'gates-'));
  const gate = { id: 'vim-editing', scope: 'ui' };
  assert.notEqual(evidencePath(root, gate, 1), evidencePath(root, gate, 2));
  const attempts: number[] = [];
  const execute = async (_gate: unknown, { attempt }: { attempt: number }) => { attempts.push(attempt); return attempts.length === 1 ? { status: 'failed', exitCode: 1 } : { status: 'passed', exitCode: 0 }; };
  // The catalog's first UI gate, run as a flake: failing first, passing on retry.
  const report = await runGateCatalog(process.cwd(), 'ui', { snapshot: async () => 'digest', execute, only: ['vim-editing'], retryFlaky: true });
  assert.deepEqual(attempts, [1, 2]);
  assert.equal(report.results[0].status, 'flaky');
});
