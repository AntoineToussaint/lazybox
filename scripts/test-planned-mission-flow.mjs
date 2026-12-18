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
    .getByRole('button', { name: 'Factory', exact: true })
    .click();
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
  let preparing = false, lostRevision, lostSave, savedRevision, replayed = false, recovered = false;
  await page.route(
    /RunnerService\/(GetSession|GetFactoryDraft|SaveFactoryDraft|ConfirmFactoryDraft|ListMissionPolicies|ListPlannedMissions|GetPlannedMission|AttachMissionPlan|DecideMissionPlan|ActOnPlannedMission|MissionCheck|MissionBoardRead|MissionBoardPost)$/,
    async (route) => {
      const req = route.request(),
        body = req.postDataJSON();
      if (req.url().endsWith('/SaveFactoryDraft') && body.request.sourceCollectionId) {
        assert.equal(body.request.sourceCollectionId, 'alpha');
        assert.equal(body.request.policyDigest, native.policy, 'the chosen installed policy is pinned by digest');
        body.request.sourceCollectionId = native.workspace;
      }
      const response = await route.fetch({
        url: native.url + new URL(req.url()).pathname,
        postData: JSON.stringify(body),
        headers: { ...req.headers(), authorization: 'Bearer ' + native.token },
      });
      if (!response.ok()) console.error(req.url().split('/').at(-1), response.status(), await response.text());
      if (req.url().endsWith('/SaveFactoryDraft') && !body.request.sourceCollectionId && response.ok()) {
        if (body.request.goal === 'Competing save') {
          const { revision } = await response.json();
          const competing = await route.fetch({
            url: native.url + new URL(req.url()).pathname,
            headers: { ...req.headers(), authorization: 'Bearer ' + native.token },
            postData: JSON.stringify({ slot: body.slot, expectedRevision: revision,
              request: { ...body.request, requestKey: 'other-window', goal: 'Other window' } }),
          });
          assert.ok(competing.ok());
          return route.fulfill({ status: 503, json: { code: 'unavailable', message: 'fixture: lost competing save' } });
        }
        if (body.newProject) {
          assert.equal(body.expectedRevision, lostRevision);
          return route.fulfill({ response });
        }
        if (!lostSave) {
          savedRevision = (await response.json()).revision;
          lostSave = body.request.requestKey;
          assert.ok(lostSave);
          await route.fulfill({ status: 503, json: { code: 'unavailable', message: 'fixture: lost save' } });
          return;
        }
        if (body.request.requestKey === lostSave) {
          assert.equal((await response.json()).revision, savedRevision);
          if (!replayed) {
            replayed = true;
            return route.fulfill({ status: 503, json: { code: 'unavailable', message: 'fixture: lost retry' } });
          }
        } else {
          assert.equal(body.expectedRevision, savedRevision);
        }
      }
      if (req.url().endsWith('/ConfirmFactoryDraft') && response.ok()) {
        if (!lostRevision) {
          lostRevision = body.revision;
          await route.fulfill({ status: 503, contentType: 'application/json', json: { code: 'unavailable', message: 'fixture: lost confirmation' } });
          return;
        }
        assert.equal(body.revision, lostRevision);
        recovered = true;
        preparing = true;
      }
      if (preparing && req.url().endsWith('/ListPlannedMissions')) {
        // A poll may first see the project while the coordinator is provisioning.
        preparing = false;
        const list = await response.json();
        assert.equal(list.missions.length, 1);
        list.missions[0].status = 'preparing';
        await route.fulfill({ response, json: list });
        return;
      }
      await route.fulfill({ response });
    },
  );
  const click = (name) => page.getByRole('button', { name, exact: true }).click();
  // Reopening a draft after an account disappears must never silently
  // substitute a different provider for the user's private source.
  const missingAccount = async route => route.fulfill({ json: { revision: 'unavailable', request: {
    title: 'Review', goal: 'Private audit', deliverable: 'report', profileId: 'removed-account',
    spendCapMicrousd: '5000000', permission: 'read-only',
  } } });
  await page.route('**/GetFactoryDraft', missingAccount);
  await click('New project');
  await expect(page.getByLabel('What do you want to achieve?')).toHaveValue('Private audit');
  await expect(page.getByRole('button', { name: 'Start planning' })).toBeDisabled();
  await expect(page.getByRole('alert')).toContainText('removed-account');
  await page.getByText('Advanced settings', { exact: true }).click();
  await page.getByLabel('Coordinator', { exact: true }).selectOption('claude-default');
  await expect(page.getByRole('button', { name: 'Start planning' })).toBeEnabled();
  await click('Back to Factory');
  await page.unroute('**/GetFactoryDraft', missingAccount);
  const auditDraft = async route => route.fulfill({ json: { revision: 'audit', request: {
    title: 'Audit', goal: 'Inspect backend', deliverable: 'report', permission: 'read-only',
    profileId: 'claude-default', members: [{ key: 'backend', identity: 'local:backend' }], spendCapMicrousd: '5000000',
  } } });
  await page.route('**/GetFactoryDraft', auditDraft);
  await click('New project');
  const audit = page.getByLabel(/Read-only audit/);
  await expect(audit).toBeChecked();
  await page.getByText('Advanced settings', { exact: true }).click();
  const permission = page.getByLabel('Permission ceiling');
  await expect(permission).toBeDisabled();
  await expect(permission).toHaveValue('read-only');
  await audit.uncheck();
  await expect(permission).toBeEnabled();
  await expect(permission).toHaveValue('ask');
  await audit.check();
  await page.getByRole('combobox', { name: 'Delivery', exact: true }).selectOption('pull-requests');
  await expect(permission).toHaveValue('ask');
  await click('Back to Factory');
  await page.unroute('**/GetFactoryDraft', auditDraft);
  await click('New project');
  const goal = 'Ship search' + '🔍'.repeat(40) + '\nDeliver search.txt in backend';
  await expect(page.getByLabel('Coordinator', { exact: true })).toBeHidden();
  await page.getByLabel('What do you want to achieve?').fill('First goal');
  await click('Continue');
  await expect(page.getByRole('alert')).toContainText('fixture: lost save');
  await click('Continue');
  await expect(page.getByRole('alert')).toContainText('fixture: lost retry');
  await page.getByLabel('What do you want to achieve?').fill(goal);
  await click('Continue');
  await expect(page.getByText('Which repositories should I use?')).toBeVisible();
  assert.ok(replayed, 'the exact lost save was recovered before applying edits');
  const suggestion = page.getByRole('button', { name: /^Add backend ·/ });
  await expect(suggestion).toBeVisible();
  await click('None of these');
  await expect(suggestion).toHaveCount(0);
  await expect(page.getByRole('searchbox', { name: 'Find repositories' })).toBeFocused();
  await click('Back to Factory');
  await click('New project');
  await expect(page.getByLabel('What do you want to achieve?')).toHaveValue(goal);
  let sent;
  const refuse = async (route) => {
    sent = route.request().postDataJSON().request;
    await route.fulfill({ status: 400, contentType: 'application/json', body: JSON.stringify({ code: 'failed_precondition', message: 'fixture: request recorded' }) });
  };
  await page.route(/RunnerService\/SaveFactoryDraft$/, refuse);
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
  await click('Start planning');
  await expect(page.getByRole('alert')).toContainText('fixture: request recorded');
  assert.equal(sent.goal, goal);
  assert.equal(sent.title, 'Ship search' + '🔍'.repeat(29));
  assert.ok(sent.profileId);
  assert.equal(sent.permission, 'ask');
  assert.equal(sent.deliverable, 'local');
  assert.equal(sent.supervised, true);
  assert.equal(sent.spendCapMicrousd, '5000000');
  sent = undefined;
  await page.getByLabel(/Read-only audit/).check();
  await click('Start planning');
  await expect(page.getByRole('alert')).toContainText('fixture: request recorded');
  assert.equal(sent.deliverable, 'report');
  assert.equal(sent.permission, 'read-only');
  assert.equal(sent.members[0].identity, 'local:backend');
  sent = undefined;
  await page.getByText('Advanced settings', { exact: true }).click();
  await page.getByRole('combobox', { name: 'Delivery', exact: true }).selectOption('pull-requests');
  await page.getByLabel('Require merge for backend').check();
  await page.getByLabel('Release tag for backend').fill('v1.4');
  await page.getByLabel('Deployment environment for backend').fill('production');
  assert.equal(sent, undefined, 'choosing repositories and branches submitted nothing');
  await click('Start planning');
  await expect(page.getByRole('alert')).toContainText('fixture: request recorded');
  await page.unroute(/RunnerService\/SaveFactoryDraft$/, refuse);
  assert.deepEqual(sent.members, [{ key: 'backend', identity: 'local:backend', branch: 'release/1.4' }], 'the mission starts from the chosen repository and branch');
  assert.equal(sent.supervised, true, 'a new mission is supervised unless unticked');
  assert.equal(sent.sourceCollectionId, undefined);
  assert.deepEqual(sent.requireMerged, [{member: 'backend', releaseTag: 'v1.4', environment: 'production'}]);
  await page.getByRole('combobox', { name: 'Delivery', exact: true }).selectOption('local');
  await page.getByLabel('Baseline workspace').selectOption('alpha');
  await page.getByLabel('Coordinator', { exact: true }).selectOption('claude-default');
  // The policy picker lists the built-in policy and the installed files; an
  // invalid file is shown with the Runner's reason and cannot be chosen.
  await expect(page.getByRole('list', { name: 'Invalid policy files' })).toContainText('broken.json');
  await page.getByLabel('Project policy').selectOption({ label: 'Fixture council · v2 · fixture.json' });
  await expect(page.getByText('Consultants: design, security')).toBeVisible();
  await click('Start planning');
  await expect(page.getByRole('button', { name: 'Coordinator', exact: true })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('.missions-body .embedded-chat .composer')).toBeVisible();
  assert.ok(recovered, 'the transport must replay confirmation automatically on the same revision');
  await click('Plan');
  await page.getByText('Attach a plan manually').click();
  await page.getByLabel('Plan artifact').fill(await fixture(endpoint + '.plan'));
  await click('Attach revision');
  await expect(page.getByText('Plan awaiting approval', { exact: true })).toBeVisible();
  await expect(page.getByText('search file exists', { exact: true })).toBeVisible();
  await expect(page.locator('.factory-criterion:visible')).toContainText('/bin/test');
  await click('Approve revision');
  await click('Delivery');
  await expect(page.getByRole('button', { name: 'Prepare delivery candidate' })).toBeDisabled();
  await expect(page.getByText('Accept the output of Search first')).toBeVisible();
  await click('Tasks');
  await click('Prepare handoff');
  await expect(page.getByLabel('Board message')).toHaveValue(/Create search.txt.*search implemented/s);
  await expect(page.getByRole('combobox', { name: 'To', exact: true })).toHaveValue('search');
  await click('Tasks');
  await expect(page.getByRole('button', { name: 'Prepare handoff' })).toBeDisabled();
  await click('Board');
  const draft = await page.getByLabel('Board message').inputValue();
  await page.getByLabel('Board message').fill('🙂'.repeat(8193));
  await expect(page.getByRole('button', { name: 'Post', exact: true })).toBeDisabled();
  await page.getByLabel('Board message').fill(draft);
  await click('Post');
  await expect(page.getByLabel('Board message')).toHaveValue('');
  await click('Tasks');
  await click('Start task');
  await fixture(endpoint + '.worker');
  await click('Capture clean output');
  await expect(page.getByRole('button', { name: 'Accept task output' })).toBeDisabled();
  await page.getByLabel('Decision note').fill('Inspected the committed result');
  await click('Accept task output');
  await expect(page.getByText('Delivery pending', { exact: true })).toBeVisible();
  await click('Delivery');
  await click('Prepare delivery candidate');
  await expect(page.getByRole('button', { name: 'Accept delivery' })).toBeDisabled();
  await click('Check delivered');
  await expect(page.getByText('passed', { exact: true })).toBeVisible();
  await expect(page.getByLabel('Decision note')).toHaveValue('');
  await expect(page.getByRole('button', { name: 'Accept delivery' })).toBeDisabled();
  await page.getByLabel('Decision note').fill('Reviewed the passing check on the delivery candidate');
  await click('Accept delivery');
  await expect(page.getByText('Delivery accepted', { exact: true })).toBeVisible();
  await click('Back to Factory');
  await expect(page.locator('.mission-directory-row')).toContainText('1/1 outputs accepted');
  await expect(page.locator('.mission-directory-row')).toContainText('Delivery accepted');
  await click('New project');
  await expect(page.getByLabel('What do you want to achieve?')).toBeEditable();
  await expect(page.getByLabel('What do you want to achieve?')).toHaveValue('');
  await page.getByLabel('What do you want to achieve?').fill('Another project');
  await click('Continue');
  await expect(page.getByText('Which repositories should I use?')).toBeVisible();
  await expect(page.getByText(/No matching repositories/)).toBeVisible();
  await expect(page.getByRole('searchbox', { name: 'Find repositories' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Research without repositories' })).toBeVisible();
  await expect(page.getByText(/Coordinator chat starts after/)).toBeVisible();
  await click('Back to Factory');
  await click('New project');
  const goalBox = page.getByLabel('What do you want to achieve?');
  await expect(goalBox).toHaveValue('Another project');
  await goalBox.fill('Competing save');
  await chooser.getByRole('checkbox', { name: 'backend', exact: true }).check();
  await click('Start planning');
  await expect(page.getByRole('alert')).toContainText('fixture: lost competing save');
  await goalBox.fill('My unsaved edit');
  await click('Start planning');
  await expect(page.getByRole('alert')).toContainText('changed in another window');
  await expect(goalBox).toHaveValue('My unsaved edit');
  await click('Back to Factory');
  await click('New project');
  await expect(goalBox).toHaveValue('Other window');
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
