// Fixture only: a workspace repository that does not work (its source clone
// deleted, as for module-record-store) used to show nowhere but a raw Git
// error on every turn's "1 repository not checkpointed". The Runner's health
// check (collections/health.go) now says it where the person works: a mark on
// the workspace's row, a banner under the workspace bar naming the repository
// and the cause in plain words with Repair, Delete and Details, and the turn's
// warning naming the cause instead of Git's text. WebKit.
import { createServer } from './fixtures/vite-cache.mjs';
import react from '@vitejs/plugin-react';
import { webkit, expect } from './fixtures/playwright.mjs';
import { fileURLToPath } from 'node:url';
import { mkdir } from 'node:fs/promises';
import assert from 'node:assert/strict';
import { startRunnerFixture } from './fixtures/runner-ui.mjs';
import { testViteCache } from './fixtures/vite-cache.mjs';
import { collectPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';
import { reviewShot } from './fixtures/review-shot.mjs';

const f = await startRunnerFixture();
const alpha = f.collections.find(c => c.id === 'alpha'), beta = f.collections.find(c => c.id === 'beta');
const gone = 'the clone it belongs to (/fixture/repos/backend.git) is gone, so Git cannot open it.';
alpha.health = [{ member: 'api', state: 'source_missing', detail: gone, repairable: true }];
beta.health = [{ member: 'web', state: 'foreign_worktree', detail: 'its checkout now belongs to another repository (/fixture/repos/other.git).', repairable: false }];
// A turn in Alpha that could not checkpoint api, with Git's own words.
const session = f.sessions.find(s => s.collectionId === 'alpha');
Object.assign(session, { title: 'Record store work', provider: 'claude', busy: false, status: 'ready', agents: [{ id: 'root', status: 'done' }] });
const events = f.openEvents(session.id);
events.push({ type: 'operation_accepted', operationId: 'op-1', text: 'Tidy the store' }); events.push({ type: 'message_delta', text: 'REPLY_ONE: tidied.' }); events.push({ type: 'turn_ended' });
f.setCheckpoints(session.id, { turns: [{ operationId: 'op-1', prompt: 'Tidy the store', files: [{ member: 'web', path: 'app.ts', status: 'M', additions: 1 }], members: ['api', 'web'], errors: { api: 'fatal: not a git repository: /fixture/collections/alpha/api/.git/worktrees/api' } }] });
const repairs = () => f.mutations.filter(m => m.method === 'RepairWorkspaceMember');

const server = await createServer({ ...testViteCache(import.meta.url), configFile: false, logLevel: 'error', root: fileURLToPath(new URL('../apps/web', import.meta.url)), plugins: [react()], server: { host: '127.0.0.1', port: 0, proxy: { '/lazybox.bench.v1.RunnerService/': { target: f.url } } } });
let browser;
try {
  await server.listen(); await mkdir('.cache', { recursive: true });
  if (process.argv.includes('--review')) {
    alpha.health = [{ member: 'api', state: 'separate_clone', detail: 'a separate clone took the place of its checkout.', repairable: true }];
    console.log(`Review fixture: http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&collection=alpha&session=${session.id}#token=${f.token}`);
    console.log(`Resume regression with: kill -USR2 ${process.pid}`);
    await new Promise(resolve => process.once('SIGUSR2', resolve));
    alpha.health = [{ member: 'api', state: 'source_missing', detail: gone, repairable: true }];
    f.mutations.splice(0);
  }
  browser = await webkit.launch();
  const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
  page.setDefaultTimeout(15_000);
  const errors = []; await collectPageErrors(page, errors);
  await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&collection=alpha&session=${session.id}#token=${f.token}`);
  const nav = page.getByRole('navigation', { name: 'Workspaces' });

  // Each broken workspace's row carries the mark; its title says which repository, why, and what to do.
  const marks = nav.getByRole('img', { name: 'Repository broken' });
  await expect(marks).toHaveCount(2);
  const alphaMark = nav.locator('.collection-group').filter({ hasText: 'Alpha feature' }).getByRole('img', { name: 'Repository broken' });
  const title = await alphaMark.getAttribute('title');
  assert.match(title, /A repository in this workspace does not work:/);
  assert.ok(title.includes(`api: ${gone}`), title);
  assert.match(title, /repair or delete/);

  // The open workspace's banner: the repository, the cause in plain words, and the way forward.
  const banner = page.getByRole('region', { name: 'Broken repositories' });
  await expect(banner).toContainText('api does not work');
  await expect(banner).toContainText(`api: ${gone}`);
  await expect(banner.getByRole('button', { name: 'Repair api', exact: true })).toBeVisible();
  await expect(banner.getByRole('button', { name: 'Delete workspace…', exact: true })).toBeVisible();
  await banner.getByRole('button', { name: 'Details', exact: true }).click();
  const details = banner.getByRole('region', { name: 'Broken repository details' });
  await expect(details).toContainText('Its source clone is gone');
  await expect(details).toContainText('keeps every file in it');

  // The turn's warning names the repository, and its cause in the health check's words, not Git's.
  const marker = page.locator('.messages:visible').getByRole('group', { name: 'Turn 1 checkpoint' });
  const warning = marker.locator('.turn-checkpoint-warning');
  await expect(warning).toHaveText('api not checkpointed');
  await expect.poll(() => warning.getAttribute('title')).toBe(`api: ${gone}`);
  await reviewShot(page, { path: '.cache/workspace-health.png' });

  // Repair: the Runner re-attaches it and checks again; the banner and the row's mark go.
  await banner.getByRole('button', { name: 'Repair api', exact: true }).click();
  await expect.poll(() => repairs().length).toBe(1);
  assert.equal(repairs()[0].body.repository, 'api'); assert.equal(!!repairs()[0].body.fromBase, false);
  await expect(banner).toHaveCount(0);
  await expect(marks).toHaveCount(1);

  alpha.health = [{ member: 'api', state: 'separate_clone', detail: 'a separate clone took the place of its checkout.', repairable: true }];
  await page.reload();
  await expect(banner).toContainText('a separate clone took the place of its checkout');
  await banner.getByRole('button', { name: 'Repair api', exact: true }).click();
  await expect.poll(() => repairs().length).toBe(2);
  await expect(banner).toHaveCount(0);

  // A repository Repair cannot bring back: no Repair, and Delete opens the workspace's deletion.
  await nav.getByRole('button', { name: /Beta release/ }).first().click();
  await expect(banner).toContainText('web does not work');
  await expect(banner).toContainText('belongs to another repository');
  await expect(banner.getByRole('button', { name: /^Repair/ })).toHaveCount(0);
  await banner.getByRole('button', { name: 'Delete workspace…', exact: true }).click();
  await expect(page.getByRole('dialog', { name: 'Delete workspace' })).toBeVisible();
  await page.getByRole('button', { name: 'Cancel workspace deletion' }).click();

  await drainPageErrors(errors); assert.deepEqual(errors, []);
  console.log('Workspace health: a broken repository is marked on its row, explained with Repair, Delete and Details under the workspace bar, and named in plain words on the turn it could not checkpoint.');
} finally {
  await browser?.close(); await server.close(); await f.close();
}
