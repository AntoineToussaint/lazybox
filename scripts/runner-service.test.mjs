import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mkdtemp, mkdir, writeFile, readFile, rm, chmod, realpath } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { acquireLock, digestTree, environmentPaths } from './environments.mjs';
import { attachClient, controlService, findCodefly, serviceLabel, servicePlan, serviceStatus } from './runner-service.mjs';
import { runnerArguments } from './runner-command.mjs';
import { execFile } from 'node:child_process';
import { promisify } from 'node:util';
import { fileURLToPath } from 'node:url';

async function fixture(t) {
  const root = await mkdtemp(join(tmpdir(), 'lazybox-service-'));
  t.after(() => rm(root, { recursive: true, force: true }));
  const paths = environmentPaths(root, 'working'), release = join(root, 'releases', 'candidate');
  const source = join(release, 'source'), app = join(release, 'Lazybox.app');
  for (const dir of [paths.state, join(source, 'services/runner'), join(source, 'resources/bin'), join(source, 'workers/claude-sdk/dist'), app]) await mkdir(dir, { recursive: true });
  await writeFile(join(paths.directory, 'current.json'), JSON.stringify({ id: 'candidate' }));
  await writeFile(join(source, 'services/runner/service.codefly.yaml'), '    hot-reload: false\n');
  await writeFile(join(source, 'resources/lazybox-snippets'), '#!/bin/sh\n', { mode: 0o700 });
  await writeFile(join(source, 'resources/bin/lazybox'), '#!/bin/sh\n', { mode: 0o700 });
  await writeFile(join(source, 'workers/claude-sdk/dist/main.js'), '// fixture worker\n');
  await writeFile(join(app, 'fixture'), 'fixture app');
  const executable = join(root, 'codefly');
  await writeFile(executable, '#!/bin/sh\n', { mode: 0o700 });
  const seal = async () => writeFile(join(release, 'release.json'), JSON.stringify({ version: 1, id: 'candidate', sourceDigest: await digestTree(source), appDigest: await digestTree(app, () => true) }));
  await seal();
  const env = { PATH: '/usr/bin:/bin', GITHUB_TOKEN: 'secret-token', LAZYBOX_V2_CODEFLY: executable };
  const calls = [];
  let status = { ref: { label: serviceLabel(root) }, state: 'not-installed', installed: false, running: false };
  const call = async (binary, args) => {
    calls.push({ binary, args });
    if (args[1] === 'status') return status;
    return { ref: status.ref, action: args[1] };
  };
  return { root, paths, source, app, executable, env, calls, seal, options: { executable, env, call }, setStatus: next => { status = { ...status, ...next }; } };
}

test('plan pins public config and assets without reading or serializing credentials', async t => {
  const f = await fixture(t);
  await writeFile(f.paths.config, 'private config that must not be parsed');
  await writeFile(f.paths.endpoint, 'private endpoint that must not be parsed');
  const plan = await servicePlan(f.root, f.options);
  assert.equal(plan.restart, 'never');
  assert.equal(plan.startAtLogin, false);
  assert.equal(plan.version, (await servicePlan(f.root, f.options)).version);
  // The installed Runner is a server: no one-thread limit (GOMAXPROCS) reaches it.
  assert.deepEqual(Object.keys(plan.publicEnv).sort(), ['GOFLAGS', 'PATH']);
  assert.match(plan.publicEnv.GOFLAGS, /(?:^| )-trimpath(?: |$)/);
  assert.ok(!JSON.stringify(plan).includes('secret-token'));
  assert.ok(plan.args.includes('--temporary-ports'));
  assert.ok(plan.args.includes('runner:LAZYBOX_V2_ENVIRONMENTS=' + f.root));
  assert.equal(f.calls.length, 0);
  await writeFile(join(f.source, 'workers/claude-sdk/dist/main.js'), '// changed build');
  assert.notEqual(plan.version, (await servicePlan(f.root, f.options)).version);
});

test('the service starts the Runner as the terminal launcher does, except that nothing restarts it', async t => {
  const f = await fixture(t), plan = await servicePlan(f.root, f.options);
  // Agents run this lazybox; without it they have none, or an older one found on PATH.
  assert.ok(plan.args.includes('runner:LAZYBOX_V2_CLI_DIR=' + join(f.source, 'resources/bin')));
  // The service is installed with restart: 'never'. Offering Restart Runner would stop it for good.
  assert.equal(plan.restart, 'never');
  assert.ok(!plan.args.some(value => value.includes('LAZYBOX_V2_RESTART_REQUEST')));
  const terminal = runnerArguments({ paths: f.paths, source: f.source, snippetAdapter: join(f.source, 'resources/lazybox-snippets'), snippetDirectory: f.source, cliDir: join(f.source, 'resources/bin'), restartRequest: join(f.paths.directory, 'restart-request.json'), actionsFile: '/actions.yaml' });
  const settings = args => args.filter(value => value.startsWith('runner:')).map(value => value.slice(7, value.indexOf('='))).sort();
  assert.deepEqual(settings(terminal).filter(name => !settings(plan.args).includes(name)), ['LAZYBOX_V2_RESTART_REQUEST']);
  assert.deepEqual(settings(plan.args).filter(name => !settings(terminal).includes(name)), []);
  await rm(join(f.source, 'resources/bin/lazybox'));
  await assert.rejects(servicePlan(f.root, f.options), /ENOENT/);
});

test('release validation rejects modified source, app and live reload before native mutation', async t => {
  const f = await fixture(t);
  await writeFile(join(f.source, 'unexpected'), 'change');
  await assert.rejects(controlService(f.root, 'install', f.options), /Release is incomplete/);
  assert.equal(f.calls.filter(c => c.args[1] !== 'status').length, 0);
  await f.seal();
  await writeFile(join(f.app, 'fixture'), 'changed app');
  await assert.rejects(servicePlan(f.root, f.options), /Release is incomplete/);
  await writeFile(join(f.source, 'services/runner/service.codefly.yaml'), '    hot-reload: true\n');
  await f.seal();
  await assert.rejects(servicePlan(f.root, f.options), /frozen Codefly/);
});

test('installation delegates argv to Codefly, preserves private config and never starts implicitly', async t => {
  const f = await fixture(t);
  await writeFile(f.paths.config, 'preserve-me');
  await controlService(f.root, 'install', f.options);
  assert.equal(await readFile(f.paths.config, 'utf8'), 'preserve-me');
  assert.deepEqual(f.calls.map(c => c.args[1]), ['status', 'install']);
  const args = f.calls[1].args;
  assert.ok(args.includes('--public-arg=--temporary-ports'));
  assert.ok(args.includes('--start-at-login=false'));
  assert.ok(!args.join(' ').includes('secret-token'));
  assert.ok(!args.some(a => /health-(http|tcp)/.test(a)));
});

test('running service and terminal launcher prevent installation', async t => {
  const f = await fixture(t);
  f.setStatus({ installed: true, running: true });
  await assert.rejects(controlService(f.root, 'install', f.options), /Stop the Runner/);
  assert.deepEqual(f.calls.map(c => c.args[1]), ['status']);
  const unlock = await acquireLock(f.paths.lock);
  try { await assert.rejects(controlService(f.root, 'start', f.options), /already running/); }
  finally { await unlock(); }
});

test('start requires exact installed contract and revalidates compiled worker', async t => {
  const f = await fixture(t), plan = await servicePlan(f.root, f.options);
  f.setStatus({ installed: true, version: 'older' });
  await assert.rejects(controlService(f.root, 'start', f.options), /Install the selected/);
  f.setStatus({ version: plan.version });
  await controlService(f.root, 'start', f.options);
  assert.equal(f.calls.at(-1).args[1], 'start');
  await writeFile(join(f.source, 'workers/claude-sdk/dist/main.js'), '// changed');
  await assert.rejects(controlService(f.root, 'start', f.options), /Install the selected/);
});

test('stop/uninstall remain available with missing releases and uninstall requires stopped service', async t => {
  const f = await fixture(t);
  await rm(join(f.root, 'releases'), { recursive: true });
  f.setStatus({ installed: true, running: true, version: 'old-contract' });
  await controlService(f.root, 'stop', f.options);
  assert.equal(f.calls.at(-1).args[1], 'stop');
  await assert.rejects(controlService(f.root, 'uninstall', f.options), /Stop the Runner/);
  f.setStatus({ running: false });
  await controlService(f.root, 'uninstall', f.options);
  assert.deepEqual(f.calls.at(-1).args.slice(-3), ['--version', 'old-contract', '--json']);
});

test('status does not misrepresent native process health as product readiness or expose logs', async t => {
  const f = await fixture(t);
  f.setStatus({ running: true, healthy: true, diagnostics: { recent_logs: ['private log'] } });
  const result = await controlService(f.root, 'status', f.options);
  assert.equal(result.readiness, 'not-probed');
  assert.ok(!JSON.stringify(result).includes('private log'));
  await assert.rejects(serviceStatus(f.root, { ...f.options, call: async () => ({ ref: { label: 'another' }, installed: true, running: true }) }), /does not match/);
});

test('client checks authenticated readiness then detaches without stopping the service', async t => {
  const f = await fixture(t), plan = await servicePlan(f.root, f.options);
  f.setStatus({ installed: true, running: true, version: plan.version });
  await writeFile(f.paths.endpoint, JSON.stringify({ url: 'http://127.0.0.1:12345', token: 'private-bearer' }));
  let launched = 0;
  const options = { ...f.options, fetch: async (url, init) => {
    assert.equal(url.pathname, '/lazybox.bench.v1.RunnerService/Info');
    assert.equal(init.headers.Authorization, 'Bearer private-bearer');
    assert.equal(init.redirect, 'error');
    return { ok: true, json: async () => ({}) };
  }, launch: async (command, args) => { launched++; assert.deepEqual(args, ['--endpoint', f.paths.endpoint]); assert.equal(command, join(f.paths.directory, 'app/Lazybox.app/Contents/MacOS/lazybox-v2-desktop'), 'the one path Working runs from, not the release\'s own copy'); } };
  await attachClient(f.root, options);
  assert.equal(launched, 1);
  assert.deepEqual(f.calls.map(c => c.args[1]), ['status']);
  await assert.rejects(attachClient(f.root, { ...options, fetch: async () => ({ ok: false }) }), /not ready/);
  assert.equal(launched, 1);
  await writeFile(f.paths.endpoint, JSON.stringify({ url: 'https://example.com', token: 'private-bearer' }));
  await assert.rejects(attachClient(f.root, options), /local Runner/);
});

test('Codefly resolution rejects relative overrides and finds executable on PATH', async t => {
  const f = await fixture(t);
  assert.equal(await findCodefly({ PATH: f.root }), await realpath(f.executable));
  await assert.rejects(findCodefly({ LAZYBOX_V2_CODEFLY: './codefly' }), /absolute executable/);
  await chmod(f.executable, 0o600);
  await assert.rejects(findCodefly({ PATH: f.root }), /Codefly is required/);
  assert.notEqual(serviceLabel(f.root), serviceLabel(join(f.root, 'other')));
});

test('shared Runner command preserves optional subscription and snippet selection', async t => {
  const f = await fixture(t);
  const args = runnerArguments({ paths: f.paths, source: f.source, snippetAdapter: '/tools/snippets', snippetDirectory: '/project', subscriptionState: '/shared/subscriptions' });
  assert.ok(args.includes('runner:LAZYBOX_V2_SUBSCRIPTION_STATE=/shared/subscriptions'));
  assert.ok(args.includes('runner:LAZYBOX_V2_SNIPPET_DIRECTORY=/project'));
  const bare = runnerArguments({ paths: f.paths, source: f.source });
  assert.ok(!bare.some(value => /SUBSCRIPTION|SNIPPET/.test(value)));
});

test('real CLI adapter consumes JSON and preserves argument boundaries without shell execution', async t => {
  const f = await fixture(t), log = join(f.root, 'calls.jsonl');
  // A subprocess fixture exercises the actual execFile boundary; no OS service
  // is installed and no launchctl/systemctl command is run by this suite.
  const program = `#!${process.execPath}\nimport {appendFileSync} from 'node:fs';\nconst args=process.argv.slice(2);\nappendFileSync(${JSON.stringify(log)},JSON.stringify(args)+'\\n');\nconsole.log(JSON.stringify(args[1]==='status'?{ref:{label:args[2]},installed:false,running:false,state:'not-installed'}:{ref:{label:args[2]}}));\n`;
  const executable = join(f.root, 'codefly-fixture.mjs');
  await writeFile(executable, program, { mode: 0o700 });
  await controlService(f.root, 'install', { executable, env: f.env });
  const calls = (await readFile(log, 'utf8')).trim().split('\n').map(JSON.parse);
  assert.deepEqual(calls.map(args => args[1]), ['status', 'install']);
  assert.ok(calls[1].includes(`--public-arg=runner:LAZYBOX_V2_STATE=${f.paths.state}`));
});

test('terminal Working entry point rejects a managed service before building or spawning a Runner', async t => {
  const f = await fixture(t), executable = join(f.root, 'installed-codefly.mjs');
  await writeFile(executable, `#!${process.execPath}\nconst args=process.argv.slice(2); if(args[0]!=='service'||args[1]!=='status')process.exit(9); console.log(JSON.stringify({ref:{label:args[2]},installed:true,running:false}));\n`, { mode: 0o700 });
  await assert.rejects(promisify(execFile)(process.execPath, [fileURLToPath(new URL('./environments.mjs', import.meta.url)), 'working'], {
    env: { ...process.env, LAZYBOX_V2_ENVIRONMENTS: f.root, LAZYBOX_V2_CODEFLY: executable }, timeout: 5000,
  }), error => {
    assert.match(error.stderr, /Working is managed by Codefly/);
    return true;
  });
  await assert.rejects(readFile(join(f.paths.lock, 'owner.json')), { code: 'ENOENT' });
});

test('the Working action replaces an installed Codefly service and waits for its new client', async t => {
  const { activateWorking } = await import('./activate-working.mjs');
  const { createServer } = await import('node:http');
  const f = await fixture(t);
  const http = createServer((_req, res) => res.end('{}'));
  await new Promise(resolve => http.listen(0, '127.0.0.1', resolve));
  t.after(() => http.close());
  const endpoint = { url: 'http://127.0.0.1:' + http.address().port, token: 'fresh-token' };
  const statusPath = join(f.root, 'service.json'), calls = join(f.root, 'calls');
  await writeFile(statusPath, JSON.stringify({ ref: { label: serviceLabel(f.root) }, installed: true, running: true, version: 'old' }));
  await writeFile(f.executable, `#!${process.execPath}
    const fs = require('node:fs'), [action, label] = process.argv.slice(3);
    const live = label === ${JSON.stringify(serviceLabel(f.root))};
    const path = ${JSON.stringify(statusPath)} + (live ? '' : '-' + label);
    const status = fs.existsSync(path) ? JSON.parse(fs.readFileSync(path)) : { ref: { label }, installed: false, running: false };
    if (action !== 'status') fs.appendFileSync(${JSON.stringify(calls)}, (live ? '' : 'validation:') + action + '\\n');
    if (action === 'stop' && !live && fs.existsSync(${JSON.stringify(join(f.root, 'fail-validation-stop'))})) {
      status.running = false;
      fs.writeFileSync(path, JSON.stringify(status));
      console.error('validation stop failed');
      process.exit(1);
    }
    if (action === 'stop') status.running = false;
    if (action === 'uninstall') status.installed = false;
    if (action === 'install') {
      status.version = process.argv[process.argv.indexOf('--version') + 1];
      status.installed = true;
      const state = process.argv.find(arg => arg.startsWith('--public-arg=runner:LAZYBOX_V2_STATE=')).split('=').slice(2).join('=');
      status.endpoint = require('node:path').join(state, 'endpoint.json');
    }
    if (action === 'start') {
      status.running = true;
      fs.writeFileSync(status.endpoint, ${JSON.stringify(JSON.stringify(endpoint))});
    }
    fs.writeFileSync(path, JSON.stringify(status));
    console.log(JSON.stringify(status));
  `);
  await mkdir(join(f.app, 'Contents/MacOS'), { recursive: true });
  const failValidation = join(f.root, 'fail-validation');
  await writeFile(join(f.app, 'Contents/MacOS/lazybox-v2-desktop'), `#!/bin/sh
if [ "$LAZYBOX_DESKTOP_VALIDATION" = 1 ] && [ -f '${failValidation}' ]; then exit 1; fi
printf ready > "$LAZYBOX_DEV_DESKTOP_READY"
sleep 1
`, { mode: 0o700 });
  await writeFile(join(f.root, 'releases/candidate/release.json'), JSON.stringify({
    version: 3, id: 'candidate', revision: 'fixture', sourceDigest: await digestTree(f.source),
    appDigest: await digestTree(f.app, () => true), workerDigest: await digestTree(join(f.source, 'workers/claude-sdk/dist'), () => true),
  }));
  const previous = [process.env.LAZYBOX_V2_CODEFLY, process.env.LAZYBOX_BUILD_REVISION];
  process.env.LAZYBOX_V2_CODEFLY = f.executable;
  process.env.LAZYBOX_BUILD_REVISION = 'fixture';
  try {
    // The fixture release holds no Go source, and macOS is not told about its app.
    await activateWorking(f.root, 'candidate', { build: async () => {}, register: async () => {} });
    assert.equal(await readFile(calls, 'utf8'), 'validation:install\nvalidation:start\nvalidation:stop\nvalidation:uninstall\nstop\ninstall\nstart\n');
    const liveStatus = await readFile(statusPath, 'utf8');
    await writeFile(calls, '');
    await writeFile(failValidation, '');
    await writeFile(join(f.root, 'fail-validation-stop'), '');
    await assert.rejects(
      activateWorking(f.root, 'candidate', { build: async () => {}, register: async () => {} }),
      /Working validation failed: Desktop did not finish starting.*Cleanup failed: stop validation service/,
    );
    assert.equal(await readFile(statusPath, 'utf8'), liveStatus);
    assert.equal(await readFile(calls, 'utf8'), 'validation:install\nvalidation:start\nvalidation:stop\nvalidation:uninstall\n');
    const { readdir } = await import('node:fs/promises');
    for (const entry of await readdir(f.paths.directory)) {
      if (entry.startsWith('update-')) {
        assert.ok(!(await readdir(join(f.paths.directory, entry))).some(name => name.startsWith('validation-')));
      }
    }
  } finally {
    for (const [index, key] of ['LAZYBOX_V2_CODEFLY', 'LAZYBOX_BUILD_REVISION'].entries()) {
      if (previous[index] === undefined) delete process.env[key]; else process.env[key] = previous[index];
    }
  }
});
