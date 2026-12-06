// An artifact's own window (ARTIFACTS.md → Its own window): beside the page,
// the list of every artifact of its workspace (and none of another), the
// shown one marked. A row shows that artifact in the same window; opening
// the window's own artifact again from the main window shows it again in that
// window. The list hides (its button then leads the page's toolbar) and comes back (its button, its shortcut),
// is resized from its edge, and both are remembered across a reload. Deleting
// the shown artifact shows its neighbour instead of closing the window.
// Narrow, the list starts hidden and covers the page while open: choosing a
// row or Escape closes it. Fixture only; WebKit by default (the desktop engine).
import { createServer } from './fixtures/vite-cache.mjs';
import react from '@vitejs/plugin-react';
import { webkit, chromium, expect } from './fixtures/playwright.mjs';
import { fileURLToPath } from 'node:url';
import { mkdir } from 'node:fs/promises';
import assert from 'node:assert/strict';
import { startRunnerFixture } from './fixtures/runner-ui.mjs';
import { testViteCache } from './fixtures/vite-cache.mjs';
import { collectContextPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';

import { reviewShot } from './fixtures/review-shot.mjs';
const fixture = await startRunnerFixture();
const session = fixture.sessions[0];
Object.assign(session, { busy: false, status: 'done' });
const put = (collectionId, title, kind, content) => fixture.artifacts.agentPut({ collectionId, sessionId: collectionId === 'alpha' ? session.id : undefined, title, kind, content });
const plan = put('alpha', 'Rollout plan', 'plan', '# Rollout plan\n\nShip the reads first.\n');
const report = put('alpha', 'Load test report', 'report', '# Load test report\n\nNo regressions.\n');
// The report names the plan as its source design: a link the page offers.
fixture.artifacts.artifacts.get(report.id).meta.links = [{ kind: 'artifact', id: plan.id, version: 1, role: 'design' }];
put('alpha', 'Design notes', 'notes', '# Design notes\n\nKeep the list short.\n');
put('beta', 'Beta only', 'notes', '# Beta only\n\nAnother workspace.\n');

const server = await createServer({ ...testViteCache(import.meta.url), configFile: false, root: fileURLToPath(new URL('../apps/web', import.meta.url)), logLevel: 'warn', plugins: [react()], server: { host: '127.0.0.1', port: 0, proxy: { '/lazybox.bench.v1.RunnerService/': { target: fixture.url } } } });
let browser;
try {
  await mkdir('.cache', { recursive: true }); await server.listen();
  browser = await (process.env.TEST_CHROMIUM ? chromium : webkit).launch({ headless: true });
  const context = await browser.newContext({ viewport: { width: 1400, height: 900 } });
  const errors = await collectContextPageErrors(context);
  const main = await context.newPage(); main.setDefaultTimeout(15000);
  await main.goto(`http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&collection=alpha&session=${session.id}#token=${fixture.token}`);

  // From the main window's Artifacts panel: Open in its own window.
  const palette = main.getByRole('dialog', { name: 'Command palette' });
  // The page takes keys once it has drawn the conversation: a chord pressed before that goes nowhere.
  await expect(main.getByRole('textbox', { name: 'Message', exact: true })).toBeEnabled();
  await main.keyboard.press('Meta+k'); await expect(palette).toBeVisible();
  await palette.getByRole('combobox', { name: 'Search commands' }).fill('Show artifacts'); await main.keyboard.press('Enter');
  const panel = main.getByRole('region', { name: 'Artifacts' });
  const openOwnWindow = async title => {
    await panel.getByRole('listbox', { name: 'Artifacts' }).getByRole('option', { name: new RegExp(title) }).click({ button: 'right' });
    await main.getByRole('menuitem', { name: 'Open in its own window' }).click();
  };
  const [win] = await Promise.all([context.waitForEvent('page'), openOwnWindow('Rollout plan')]);
  win.setDefaultTimeout(15000);
  await win.waitForLoadState();
  const url = win.url();
  assert.match(url, new RegExp(`view=artifact.*artifact=${plan.id}`));

  // The list: this workspace's artifacts, the shown one marked.
  const sidebar = win.getByRole('complementary', { name: 'Artifacts of this workspace' });
  const rows = sidebar.getByRole('listbox', { name: 'Artifacts' }).getByRole('option');
  const row = title => rows.filter({ hasText: title });
  const heading = title => win.getByRole('heading', { name: title, level: 1 });
  await expect(heading('Rollout plan')).toBeVisible();
  await expect(rows).toHaveCount(3);
  await expect(row('Beta only')).toHaveCount(0);
  await expect(row('Rollout plan')).toHaveAttribute('aria-selected', 'true');
  await expect(sidebar.locator('.artifacts-list-header')).toContainText('3 artifacts · Alpha feature');
  await expect(win).toHaveTitle('Rollout plan · Alpha feature');

  // A row shows its artifact in this window: no new window, the same address.
  await row('Load test report').click();
  await expect(heading('Load test report')).toBeVisible();
  await expect(row('Load test report')).toHaveAttribute('aria-selected', 'true');
  await expect(row('Rollout plan')).toHaveAttribute('aria-selected', 'false');
  await expect(win).toHaveTitle('Load test report · Alpha feature');
  assert.equal(win.url(), url);
  assert.equal(context.pages().length, 2);

  // A link followed inside the page shows that artifact in this window: the list and the title follow it, and Back returns.
  await win.getByRole('button', { name: /Source design · Rollout plan/ }).click();
  await expect(heading('Rollout plan')).toBeVisible();
  await expect(row('Rollout plan')).toHaveAttribute('aria-selected', 'true');
  await expect(row('Load test report')).toHaveAttribute('aria-selected', 'false');
  await expect(win).toHaveTitle('Rollout plan · Alpha feature');
  await win.getByRole('button', { name: 'Back to artifacts' }).click();
  await expect(heading('Load test report')).toBeVisible();
  await expect(row('Load test report')).toHaveAttribute('aria-selected', 'true');
  await expect(win).toHaveTitle('Load test report · Alpha feature');

  // The window's own artifact, opened again from the main window, is shown again there.
  await openOwnWindow('Rollout plan');
  await expect(heading('Rollout plan')).toBeVisible();
  await expect(row('Rollout plan')).toHaveAttribute('aria-selected', 'true');
  assert.equal(context.pages().length, 2, 'opening it again reuses its window');

  // The keyboard (newest first): ↑ moves through the rows, Enter shows one.
  await expect(rows.first()).toContainText('Design notes');
  await row('Rollout plan').focus();
  await win.keyboard.press('ArrowUp');
  await expect(row('Load test report')).toBeFocused();
  await win.keyboard.press('ArrowUp'); await win.keyboard.press('Enter');
  await expect(heading('Design notes')).toBeVisible();

  // Hide and show: the shortcut (⌘B; the pages report a Mac), then its button in the page's toolbar; remembered across a reload.
  const toggle = async () => { await win.evaluate(() => (document.activeElement instanceof HTMLElement) && document.activeElement.blur()); await win.keyboard.press('Meta+b'); };
  const showList = win.getByRole('button', { name: 'Show the artifact list' });
  await toggle();
  await expect(sidebar).toHaveCount(0);
  await expect(showList).toHaveAttribute('aria-expanded', 'false');
  await expect(heading('Design notes')).toBeVisible();
  await win.reload();
  await expect(heading('Rollout plan')).toBeVisible();
  await expect(sidebar).toHaveCount(0);
  await showList.click();
  await expect(sidebar).toBeVisible();
  await expect(row('Rollout plan')).toBeFocused();
  await sidebar.getByRole('button', { name: 'Hide the artifact list' }).click();
  await expect(sidebar).toHaveCount(0);
  await expect(showList).toBeFocused();
  await toggle();
  await expect(sidebar).toBeVisible();
  await win.reload();
  await expect(sidebar).toBeVisible();

  // Resized from its edge, and remembered.
  const width = () => sidebar.evaluate(node => Math.round(node.getBoundingClientRect().width));
  const before = await width();
  const edge = win.getByRole('separator', { name: 'Resize the artifact list' });
  await edge.focus(); await win.keyboard.press('ArrowRight'); await win.keyboard.press('ArrowRight');
  await expect.poll(width).toBe(before + 32);
  await win.reload();
  await expect(sidebar).toBeVisible();
  await expect.poll(width).toBe(before + 32);
  await reviewShot(win, { path: '.cache/artifact-window-list.png' });

  // Deleting the shown artifact shows the next one in the list; the window stays.
  await row('Load test report').click();
  await expect(heading('Load test report')).toBeVisible();
  await win.getByLabel('Artifact actions', { exact: true }).click();
  await win.getByRole('button', { name: 'Delete…' }).click();
  const confirm = win.getByRole('dialog', { name: 'Delete artifact' });
  await confirm.getByRole('button', { name: 'Delete artifact' }).click();
  await expect(rows).toHaveCount(2);
  assert.equal(win.isClosed(), false);
  await expect(heading('Rollout plan')).toBeVisible();
  await expect(row('Rollout plan')).toHaveAttribute('aria-selected', 'true');

  // Narrower than 1024 px: the list starts hidden, covers the page while open, and closes on a choice or Escape.
  await win.setViewportSize({ width: 1000, height: 800 });
  await expect(sidebar).toHaveCount(0);
  await showList.click();
  await expect(sidebar).toBeVisible();
  assert.equal(await sidebar.evaluate(node => getComputedStyle(node).position), 'absolute');
  await expect(win.getByRole('separator', { name: 'Resize the artifact list' })).toHaveCount(0);
  await row('Design notes').click();
  await expect(sidebar).toHaveCount(0);
  await expect(heading('Design notes')).toBeVisible();
  await showList.click();
  await expect(row('Design notes')).toBeFocused();
  await win.keyboard.press('Escape');
  await expect(sidebar).toHaveCount(0);
  await expect(showList).toBeFocused();
  const overflow = await win.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  assert.ok(overflow <= 0, `no horizontal scroll at 1000 px (${overflow})`);
  await reviewShot(win, { path: '.cache/artifact-window-narrow.png' });
  // Wide again: the list as it was left there.
  await win.setViewportSize({ width: 1400, height: 900 });
  await expect(sidebar).toBeVisible();

  await drainPageErrors(errors); assert.deepEqual(errors, []);
  console.log('PASS: an artifact window lists every artifact of its workspace beside the page, shows a chosen one in place, shows its own again when reopened, hides and shows (button, shortcut), resizes, remembers both, falls back to a neighbour on delete, and covers the page when narrow. Fixture only.');
} finally { await browser?.close(); await server.close(); await fixture.close(); }
