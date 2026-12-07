import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { mkdtemp, readFile, writeFile, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { setTimeout as delay } from 'node:timers/promises';
import { fileURLToPath } from 'node:url';
import react from '@vitejs/plugin-react';
import { createServer, testViteCache } from './fixtures/vite-cache.mjs';
import { webkit, expect } from './fixtures/playwright.mjs';
import { startRunnerFixture } from './fixtures/runner-ui.mjs';
import { collectPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';

const shell = await startRunnerFixture();
// Legacy missions are retired: the Runner lists them from a frozen store and
// refuses every change; the Missions page shows them read-only.
shell.missions.seedLegacy({ title: 'Split the parser', accepted: true, tasks: [
  { title: 'Split the lexer', status: 'done', conversation: 'Refactor the parser' },
  { title: 'Move the AST', status: 'canceled' },
] });
shell.missions.seedLegacy({ title: 'Cache responses', tasks: [{ title: 'Add the cache', status: 'needs_you' }] });
const server = await createServer({
  ...testViteCache(import.meta.url),
  configFile: false,
  logLevel: 'error',
  root: fileURLToPath(new URL('../apps/web', import.meta.url)),
  plugins: [react()],
  server: { host: '127.0.0.1', port: 0, proxy: { '/lazybox.bench.v1.RunnerService/': { target: shell.url } } },
});
const directory = await mkdtemp(join(tmpdir(), 'planned-mission-flow-'));
const endpoint = join(directory, 'endpoint');
let browser, page, proc, finished;
async function fixture(path) {
  const until = Date.now() + (path === endpoint ? 120000 : 12000);
  for (;;) {
    if (Date.now() > until) throw Error('Timed out waiting for ' + path);
    if (proc.exitCode !== null || proc.signalCode) throw Error('Mission fixture exited before ' + path);
    try {
      const text = await readFile(path, 'utf8');
      if (text) return text;
    } catch (e) {
      if (e.code !== 'ENOENT') throw e;
    }
    await delay(20);
  }
}
try {
  await server.listen();
  browser = await webkit.launch();
  page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
  page.setDefaultTimeout(5000);
  const errors = [];
  await collectPageErrors(page, errors);
  await page.goto(
    'http://127.0.0.1:' + server.httpServer.address().port + '/?view=workspace#token=' + shell.token,
  );
  await page
    .getByRole('navigation', { name: 'Pages' })
    .getByRole('button', { name: 'Missions', exact: true })
    .click();
  // The legacy list: title, status and tasks, folded; nothing in it acts.
  const legacy = page.locator('section.legacy-missions');
  await expect(legacy.getByRole('heading', { name: /Legacy/ })).toBeVisible();
  await expect(legacy.locator('summary')).toHaveText([/Cache responses.*Retired before it finished.*0 of 1 task done/, /Split the parser.*Accepted.*1 of 2 tasks done/]);
  await legacy.locator('summary').filter({ hasText: 'Split the parser' }).click();
  const tasks = legacy.getByRole('list', { name: 'Tasks of Split the parser' }).getByRole('listitem');
  await expect(tasks).toHaveText([/Split the lexer.*Done.*Refactor the parser/, /Move the AST.*Canceled/]);
  await expect(legacy.locator('button, input, select, textarea, a, [role=button], [role=menuitem]')).toHaveCount(0);
  assert.deepEqual(shell.calls.filter((c) => /^(CreateMission|UpdateMission)$/.test(c.method)), [], 'the legacy list changed nothing');
  proc = spawn(
    process.execPath,
    [
      '../../../scripts/go-test-guard.mjs',
      '-p=1',
      '-count=1',
      '-run',
      '^TestPlannedMissionBrowserFixture$',
      './internal/transport',
    ],
    {
      cwd: fileURLToPath(new URL('../services/runner/code/', import.meta.url)),
      stdio: 'inherit',
      env: { ...process.env, GOMAXPROCS: '2', LAZYBOX_TEST_PLANNED_ENDPOINT: endpoint },
    },
  );
  finished = new Promise((resolve) => proc.once('exit', (code, signal) => resolve(code ?? signal)));
  const native = JSON.parse(await fixture(endpoint));
  await page.route(
    /RunnerService\/(CreatePlannedMission|ListMissionPolicies|ListPlannedMissions|GetPlannedMission|AttachMissionPlan|DecideMissionPlan|ActOnPlannedMission|MissionCheck|MissionBoardRead|MissionBoardPost)$/,
    async (route) => {
      const req = route.request(),
        body = req.postDataJSON();
      if (req.url().endsWith('/CreatePlannedMission')) {
        assert.equal(body.sourceCollectionId, 'alpha');
        assert.equal(body.policyDigest, native.policy, 'the chosen installed policy is pinned by digest');
        body.sourceCollectionId = native.workspace;
      }
      const response = await route.fetch({
        url: native.url + new URL(req.url()).pathname,
        postData: JSON.stringify(body),
        headers: { ...req.headers(), authorization: 'Bearer ' + native.token },
      });
      if (!response.ok()) console.error(req.url().split('/').at(-1), response.status(), await response.text());
      await route.fulfill({ response });
    },
  );
  const click = (name) => page.getByRole('button', { name, exact: true }).click();
  await click('Planned missions');
  await page.getByLabel('Outcome', { exact: true }).fill('Ship search');
  await page.getByLabel('Goal', { exact: true }).fill('Deliver search.txt');
  // Supervised (the per-minute nudge of an idle coordinator) is the default.
  await expect(page.getByLabel('Supervise idle work and allow two disjoint workers')).toBeChecked();
  // Repositories are chosen as New workspace chooses them: search, then the
  // branch each starts from ("from main ▾"); the request names them by identity.
  await page.getByLabel('Coordinator', { exact: true }).selectOption('claude-default');
  let sent;
  const refuse = async (route) => {
    sent = route.request().postDataJSON();
    await route.fulfill({ status: 400, contentType: 'application/json', body: JSON.stringify({ code: 'failed_precondition', message: 'fixture: request recorded' }) });
  };
  await page.route(/RunnerService\/CreatePlannedMission$/, refuse);
  const chooser = page.locator('fieldset.mission-repositories');
  await chooser.getByRole('searchbox', { name: 'Find repositories' }).fill('backend');
  await chooser.getByRole('checkbox', { name: 'backend', exact: true }).check();
  // Enter in the repository search filters; it does not submit the mission.
  await chooser.getByRole('searchbox', { name: 'Find repositories' }).press('Enter');
  await chooser.locator('[data-start-from="local:backend"]').click();
  const startPicker = chooser.getByRole('dialog', { name: 'Start backend from' });
  await expect(startPicker.getByRole('combobox')).toBeFocused();
  await page.keyboard.type('release/1.4');
  await expect(startPicker.getByRole('option').first()).toContainText('release/1.4');
  await page.keyboard.press('Enter');
  await expect(startPicker).toHaveCount(0);
  await expect(chooser.locator('[data-start-from="local:backend"]')).toHaveText(/from\s*release\/1\.4/);
  assert.equal(sent, undefined, 'choosing repositories and branches submitted nothing');
  await click('Create planned mission');
  await expect(page.getByRole('alert')).toContainText('fixture: request recorded');
  await page.unroute(/RunnerService\/CreatePlannedMission$/, refuse);
  assert.deepEqual(sent.members, [{ key: 'backend', identity: 'local:backend', branch: 'release/1.4' }], 'the mission starts from the chosen repository and branch');
  assert.equal(sent.supervised, true, 'a new mission is supervised unless unticked');
  assert.equal(sent.sourceCollectionId, undefined);
  await page.getByLabel('Baseline workspace').selectOption('alpha');
  await page.getByLabel('Coordinator', { exact: true }).selectOption('claude-default');
  // The policy picker lists the built-in policy and the installed files; an
  // invalid file is shown with the Runner's reason and cannot be chosen.
  await expect(page.getByRole('list', { name: 'Invalid policy files' })).toContainText('broken.json');
  await page.getByLabel('Mission policy').selectOption({ label: 'Fixture council · v1 · fixture.json' });
  await expect(page.getByText('Consultants: design, security')).toBeVisible();
  await click('Create planned mission');
  await page.getByLabel('Plan artifact').fill(await fixture(endpoint + '.plan'));
  await click('Attach revision');
  await click('Approve revision');
  await click('Tasks');
  await click('Start task');
  await fixture(endpoint + '.worker');
  await click('Capture clean output');
  await page.getByLabel('Decision note').fill('Inspected the committed result');
  await click('Accept task output');
  await click('Delivery');
  await click('Prepare delivery candidate');
  await click('Check delivered');
  await expect(page.getByText('passed', { exact: true })).toBeVisible();
  await click('Accept delivery');
  await expect(page.getByText('accepted', { exact: true })).toBeVisible();
  await page.unrouteAll({ behavior: 'wait' });
  await drainPageErrors(errors);
  assert.deepEqual(errors, []);
  await writeFile(endpoint + '.done', 'accepted');
  assert.equal(await finished, 0);
} catch (e) {
  console.error(
    await page
      ?.locator('body')
      .innerText()
      .catch(() => e.message),
  );
  throw e;
} finally {
  if (proc && proc.exitCode === null && !proc.signalCode) proc.kill();
  if (finished) await finished;
  await browser?.close();
  await server.close();
  await shell.close();
  await rm(directory, { recursive: true, force: true });
}
