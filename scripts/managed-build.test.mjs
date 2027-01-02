import test from 'node:test';
import fs from 'node:fs';
import { syncBuiltinESMExports } from 'node:module';
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { mkdir, mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import { randomUUID } from 'node:crypto';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { launchDaily, rebuild, stopDev } from './managed-build.mjs';

test('managed update identifies the missing prerequisite before attempting a build', async () => {
  await assert.rejects(rebuild({root:tmpdir()}), /Home checkouts.*Use existing folder/);
  await assert.rejects(rebuild({home:tmpdir()}), /environment root.*Dev or Working/);
  await assert.rejects(rebuild({}), /Home checkouts.*environment root/);
});

async function fixture(t) {
  const root = await mkdtemp(join(tmpdir(), 'managed-build-'));
  t.after(() => rm(root, { recursive: true, force: true }));
  const remote = join(root, 'remote'), home = join(root, 'home');
  const git = (cwd, ...args) => execFileSync('git', ['-c', 'user.name=Test', '-c', 'user.email=test@example.org', ...args], { cwd, encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] }).trim();
  git(root, 'init', '-b', 'main', remote);
  git(remote, 'commit', '--allow-empty', '-m', 'initial');
  git(root, 'clone', remote, home);
  git(remote, 'commit', '--allow-empty', '-m', 'next');
  return { root, home, git, remote, revision: git(remote, 'rev-parse', 'HEAD') };
}
test('both channels receive the fetched main revision and report independent results', async t => {
  const f = await fixture(t), lines = [];
  const channels = {
    Dev: async ({ revision }) => { assert.equal(revision, f.revision); return 'running'; },
    Working: async ({ env }) => { assert.equal(env.LAZYBOX_BUILD_REVISION, f.revision); return 'staged'; },
  };
  await rebuild({ ...f, channels, report: line => lines.push(line) });
  assert.equal(f.git(f.home, 'rev-parse', 'HEAD'), f.revision);
  assert.ok(lines.includes('[Dev] running ' + f.revision));
  assert.ok(lines.includes('[Working] staged ' + f.revision));
  channels.Dev = async () => { throw new Error('launcher refused'); };
  lines.length = 0;
  await assert.rejects(rebuild({ ...f, channels, report: line => lines.push(line) }), /channels failed/);
  assert.match(lines.join('\n'), /Dev.*failed.*launcher refused/);
  assert.ok(lines.includes('[Working] staged ' + f.revision));
});
test('Working starts the archived staging script without installing dependencies in the archive', async t => {
  const f = await fixture(t);
  await mkdir(join(f.remote, 'scripts'));
  await writeFile(join(f.remote, 'scripts/managed-build.mjs'), '// managed build fixture');
  await writeFile(join(f.remote, 'scripts/environments.mjs'), `
    import assert from 'node:assert/strict';
    import { existsSync } from 'node:fs';
    assert.equal(process.argv[2], 'stage');
    assert.equal(existsSync('node_modules'), false);
    process.send({ id: 'working-candidate', revision: process.env.LAZYBOX_BUILD_REVISION });
  `);
  await writeFile(join(f.remote, 'scripts/activate-working.mjs'), "import assert from 'node:assert/strict'; assert.equal(process.argv[2], 'working-candidate');");
  f.git(f.remote, 'add', 'scripts');
  f.git(f.remote, 'commit', '-m', 'stage fixture');
  const messages = [];
  await rebuild({ ...f, channel: 'working', report: message => messages.push(message) });
  assert.ok(messages.some(message => message.includes('running working-candidate')));
});
test('either standalone action runs only the requested channel', async t => {
  const f = await fixture(t), calls = [];
  const channels = {
    Dev: async ({ revision }) => { calls.push(['dev', revision]); return 'running'; },
    Working: async ({ revision }) => { calls.push(['working', revision]); return 'staged'; },
  };
  // Updating Working alone builds origin's main without moving the checkout Dev runs
  // from: its files changing under a running Dev restarted Dev's Runner and reloaded its page.
  const before = f.git(f.home, 'rev-parse', 'HEAD');
  assert.notEqual(before, f.revision, 'the fixture\'s home is behind origin');
  await rebuild({ ...f, channel: 'working', channels, report: () => {} });
  assert.deepEqual(calls.splice(0), [['working', f.revision]]);
  assert.equal(f.git(f.home, 'rev-parse', 'HEAD'), before, 'the home checkout did not move for a Working-only update');
  assert.equal(f.git(f.home, 'status', '--porcelain'), '');
  // Dev runs from the checkout, so its update brings it to the revision.
  await rebuild({ ...f, channel: 'dev', channels, report: () => {} });
  assert.deepEqual(calls.splice(0), [['dev', f.revision]]);
  assert.equal(f.git(f.home, 'rev-parse', 'HEAD'), f.revision);
  await assert.rejects(rebuild({ ...f, channel: 'invalid', channels }), /Choose a managed build channel/);
});
test('local changes, divergent history and a concurrent request prevent channel work', async t => {
  const f = await fixture(t), before = f.git(f.home, 'rev-parse', 'HEAD');
  let starts = 0;
  const request = { ...f, channels: { Dev: () => starts++, Working: () => starts++ }, report: () => {} };
  await writeFile(join(f.home, 'edit'), 'local');
  await assert.rejects(rebuild(request), /clean checkout/);
  assert.equal(await readFile(join(f.home, 'edit'), 'utf8'), 'local');
  assert.equal(f.git(f.home, 'rev-parse', 'HEAD'), before);
  f.git(f.home, 'add', 'edit');
  f.git(f.home, 'commit', '-m', 'local');
  await assert.rejects(rebuild(request), /local commits/);
  await mkdir(join(f.root, 'managed-build.lock'));
  await assert.rejects(rebuild(request), /already holds/);
  assert.equal(starts, 0);
});
test('a matching unstaged Runner pin permits the update and preserves home', async t => {
  const f = await fixture(t), path = 'services/runner/service.codefly.yaml';
  await mkdir(join(f.remote, 'services/runner'), { recursive: true });
  await writeFile(join(f.remote, path), 'old');
  f.git(f.remote, 'add', path);
  f.git(f.remote, 'commit', '-m', 'old pin');
  f.git(f.home, 'pull', '--ff-only');
  const before = f.git(f.home, 'rev-parse', 'HEAD');
  await writeFile(join(f.remote, path), 'new');
  f.git(f.remote, 'commit', '-am', 'new pin');
  const request = { ...f, channels: { Dev: async ({ revision }) => {
    assert.equal(revision, f.git(f.remote, 'rev-parse', 'HEAD'));
    return 'running';
  } } };
  await writeFile(join(f.home, path), 'different');
  await assert.rejects(rebuild(request), /clean checkout/);
  await writeFile(join(f.home, path), 'new');
  await rebuild(request);
  assert.equal(f.git(f.home, 'rev-parse', 'HEAD'), before);
  assert.equal(await readFile(join(f.home, path), 'utf8'), 'new');
  f.git(f.home, 'add', path);
  await assert.rejects(rebuild(request), /clean checkout/);
});
test('running Dev must acknowledge its launcher-specific request and release its lock', async t => {
  const f = await fixture(t), lock = join(f.root, 'launch.lock');
  await mkdir(lock);
  await writeFile(join(lock, 'owner.json'), JSON.stringify({ pid: process.pid }));
  await assert.rejects(stopDev(lock), /no ready control receipt/);
  // Watch notifications are hints, not delivery: suppress them entirely.
  const mockedWatch = t.mock.method(fs, 'watch', () => ({ close() {} }));
  syncBuiltinESMExports();
  let watcher;
  try {
    const { listenForDevStop } = await import('./environments.mjs');
    watcher = await listenForDevStop(lock, {}, () => {
      watcher.close();
      void rm(lock, { recursive: true });
    });
    await writeFile(join(lock, 'stop-' + randomUUID()), '');
    assert.ok(await readFile(join(lock, 'owner.json')));
    await stopDev(lock);
  } finally {
    watcher?.close();
    mockedWatch.mock.restore();
    syncBuiltinESMExports();
  }
});

test('a committed Dev shutdown waits past the old 30-second polling limit', async t => {
  const f = await fixture(t), lock = join(f.root, 'launch.lock');
  await mkdir(lock);
  const control = { nonce: randomUUID(), source: f.home };
  await writeFile(join(lock, 'owner.json'), JSON.stringify({ pid: process.pid }));
  await writeFile(join(lock, 'control.json'), JSON.stringify(control));
  let elapsed = 0;
  const said = [];
  assert.deepEqual(await stopDev(lock, undefined, async ms => {
    elapsed += ms;
    if (elapsed > 30_000) {
      await fs.promises.access(join(lock, 'stop-' + control.nonce));
      await rm(lock, { recursive: true });
    }
  }, message => said.push(message)), control);
  assert.ok(elapsed > 30_000);
  // Never a silent wait: it names what it waits for, and says so again.
  assert.match(said[0], new RegExp(`Stopping the running Dev \\(launcher pid ${process.pid}\\)`));
  assert.ok(said.filter(message => /Still waiting/.test(message)).length >= 3, said.join('\n'));
});

test('a launcher replaced while the handoff window loads receives no stop request', async t => {
  const f = await fixture(t), lock = join(f.root, 'launch.lock');
  await mkdir(lock);
  await writeFile(join(lock, 'owner.json'), JSON.stringify({ pid: process.pid }));
  const control = join(lock, 'control.json');
  await writeFile(control, JSON.stringify({ nonce: randomUUID(), source: f.home }));
  await assert.rejects(stopDev(lock, () => writeFile(control, JSON.stringify({ nonce: randomUUID() }))),
    /launcher changed during desktop handoff/);
  assert.deepEqual((await fs.promises.readdir(lock)).sort(), ['control.json', 'owner.json']);
});

test('standalone Dev restarts and Working activates the staged revision without touching Dev', async t => {
  const f = await fixture(t);
  await mkdir(join(f.remote, 'scripts'));
  await writeFile(join(f.remote, 'scripts/managed-build.mjs'), '// supported');
  const desktopDir = join(f.remote, 'Lazybox Dev.app/Contents/MacOS');
  await mkdir(desktopDir, { recursive: true });
  await writeFile(join(desktopDir, 'lazybox-v2-desktop'), `#!/usr/bin/env node
const fs = require('node:fs');
const env = process.env;
if (!fs.existsSync(env.LAZYBOX_V2_ENVIRONMENTS + '/dev/launch.lock/control.json')) process.exit(8);
if (fs.existsSync(env.LAZYBOX_V2_ENVIRONMENTS + '/cancel-handoff')) process.kill(process.ppid, 'SIGTERM');
if (fs.existsSync(env.LAZYBOX_V2_ENVIRONMENTS + '/fail-handoff')) process.exit(7);
if (env.LAZYBOX_REQUIRE_WORKSPACE_READY && fs.existsSync(env.LAZYBOX_V2_ENVIRONMENTS + '/incompatible-client')) process.exit(9);
fs.writeFileSync(env.LAZYBOX_DEV_DESKTOP_READY, env.LAZYBOX_REQUIRE_WORKSPACE_READY ? 'workspace-ready' : 'ready');
setInterval(() => {}, 1000);
`, { mode: 0o755 });
  await writeFile(join(f.remote, '.gitignore'), 'ignored-input\n');
  await writeFile(join(f.remote, 'Makefile'), 'deps:\n\t@true\n');
  await writeFile(join(f.remote, 'scripts/environments.mjs'), `
    import { mkdir, writeFile, readFile, rm, access } from 'node:fs/promises';
    import { existsSync } from 'node:fs';
    import { join } from 'node:path';
    const root = process.env.LAZYBOX_V2_ENVIRONMENTS;
    const revision = process.env.LAZYBOX_BUILD_REVISION;
    if (process.argv[2] === 'prepare-dev') {
      await writeFile('prepared-artifact', process.cwd());
    } else if (process.argv[2] === 'validate-prepared-dev') {
      if (!root.includes('build-source-')) throw new Error('validation was not isolated');
      await access('prepared-artifact');
      await writeFile('validated-artifact', process.cwd(), { flag: 'wx' });
    } else if (process.argv[2] === 'prepared-dev') {
      if (await readFile('validated-artifact', 'utf8') !== process.cwd()) throw new Error('launch did not reuse the validated build');
      if (process.env.LAZYBOX_HANDOFF_DESKTOP_PID) process.kill(Number(process.env.LAZYBOX_HANDOFF_DESKTOP_PID), 0);
      if (existsSync('fail-live-launch')) process.exit(9);
      const lock = join(root, 'dev/launch.lock');
      await mkdir(lock);
      await writeFile(join(lock, 'owner.json'), JSON.stringify({ pid: process.pid }));
      const nonce = process.env.LAZYBOX_BUILD_REQUEST;
      if (existsSync(join(root, 'edit-during-launch'))) await writeFile(join(root, 'home/local-edit'), 'keep');
      const watcher = setInterval(async () => {
        if (!existsSync(join(lock, 'stop-' + nonce))) return;
        clearInterval(watcher);
        await rm(lock, { recursive: true });
      }, 25);
      await writeFile(join(lock, 'control.json'), JSON.stringify({ nonce, request: nonce, revision, source: process.cwd(), prepared: true }));
    } else {
      try { await access('ignored-input'); throw new Error('untracked file staged'); }
      catch (error) { if (error.code !== 'ENOENT') throw error; }
      process.send({ id: 'fixture-candidate', revision });
    }
  `);
  await writeFile(join(f.remote, 'scripts/activate-working.mjs'), `
    import { writeFileSync } from 'node:fs';
    import { join } from 'node:path';
    writeFileSync(join(process.env.LAZYBOX_V2_ENVIRONMENTS, 'working/current.json'), process.argv[2]);
  `);
  f.git(f.remote, 'add', '.');
  f.git(f.remote, 'commit', '-m', 'fixture channel tools');
  const revision = f.git(f.remote, 'rev-parse', 'HEAD');
  const pin = join(f.root, 'working/current.json');
  await mkdir(join(f.root, 'working'));
  await writeFile(pin, 'pinned-before');
  const lines = [], request = { ...f, report: line => lines.push(line) };
  const lock = join(f.root, 'dev/launch.lock');
  try {
    await launchDaily('dev', true, { LAZYBOX_V2_ENVIRONMENTS: f.root, XDG_CONFIG_HOME: f.root }, f.home);
    assert.equal(f.git(f.home, 'status', '--porcelain'), '');
    assert.notEqual(f.git(f.home, 'rev-parse', 'HEAD'), revision);
    assert.equal(JSON.parse(await readFile(join(lock, 'control.json'))).revision, revision);
    // Now exercise a registered home's fast-forward (including its .gitignore).
    await rebuild({ ...request, channel: 'dev' });
    const first = JSON.parse(await readFile(join(lock, 'control.json')));
    await writeFile(join(f.root, 'cancel-handoff'), '');
    await assert.rejects(rebuild({ ...request, channel: 'dev' }), /channels failed/);
    assert.deepEqual(JSON.parse(await readFile(join(lock, 'control.json'))), first);
    await rm(join(f.root, 'cancel-handoff'));
    await writeFile(join(f.root, 'fail-handoff'), '');
    await assert.rejects(rebuild({ ...request, channel: 'dev' }), /channels failed/);
    assert.deepEqual(JSON.parse(await readFile(join(lock, 'control.json'))), first);
    await rm(join(f.root, 'fail-handoff'));
    await writeFile(join(f.root, 'incompatible-client'), '');
    await writeFile(join(f.root, 'edit-during-launch'), '');
    await writeFile(join(f.home, 'ignored-input'), 'local only');
    await rebuild({ ...request, channel: 'dev' });
    const second = JSON.parse(await readFile(join(lock, 'control.json')));
    assert.notEqual(first.request, second.request);
    assert.equal(second.revision, revision);
    assert.ok(lines.some(line => line.includes('[Dev] running (home not synced:')));
    assert.equal(await readFile(join(f.home, 'local-edit'), 'utf8'), 'keep');
    assert.deepEqual(await fs.promises.readdir(join(f.root, 'dev/builds')), [second.source.split('/').at(-2)]);
    await rm(join(f.home, 'local-edit'));
    await rm(join(f.root, 'edit-during-launch'));
    await rm(join(f.root, 'incompatible-client'));
    assert.ok(!lines.some(line => line.startsWith('[Working]')));
    lines.length = 0;
    await rebuild({ ...request, channel: 'working' });
    assert.ok(lines.includes('[Working] running fixture-candidate ' + revision));
    assert.ok(!lines.some(line => line.startsWith('[Dev]')));
    assert.deepEqual(JSON.parse(await readFile(join(lock, 'control.json'))), second);
    assert.equal(await readFile(pin, 'utf8'), 'fixture-candidate');

    const script = join(f.remote, 'scripts/environments.mjs');
    const validScript = await readFile(script, 'utf8');
    await writeFile(script, validScript.replace(
      "if (!root.includes('build-source-'))",
      'if (true)',
    ));
    f.git(f.remote, 'add', 'scripts');
    f.git(f.remote, 'commit', '-m', 'broken candidate');
    lines.length = 0;
    await assert.rejects(rebuild({ ...request, channel: 'dev' }), /channels failed/);
    assert.match(lines.join('\n'), /exited with 1/);
    assert.equal(f.git(f.home, 'rev-parse', 'HEAD'), revision);
    assert.deepEqual(JSON.parse(await readFile(join(lock, 'control.json'))), second);

    await writeFile(script, validScript);
    await writeFile(join(f.remote, 'fail-live-launch'), '');
    f.git(f.remote, 'add', '.');
    f.git(f.remote, 'commit', '-m', 'passes validation but fails live');
    lines.length = 0;
    await assert.rejects(rebuild({ ...request, channel: 'dev' }), /channels failed/);
    assert.match(lines.join('\n'), /Dev launcher exited.*Previous Dev restarted/);
    const restored = JSON.parse(await readFile(join(lock, 'control.json')));
    assert.notEqual(restored.request, second.request);
    assert.equal(restored.source, second.source);
    assert.equal(restored.revision, revision);
    assert.equal(f.git(f.home, 'rev-parse', 'HEAD'), revision);
  } finally { await stopDev(lock); }
});

// A build killed mid-way (the outage of 2026-12-01) left its lock, and every
// later "latest to Dev" answered "A managed build already holds …" until a
// person moved the lock aside by hand.
test('the lock of an interrupted build is set aside; the lock of a running or just-begun build is held', async t => {
  const { takeBuildLock, buildLockIsStale, OWNERLESS_LOCK_GRACE_MS } = await import('./managed-build.mjs');
  const { utimes, readdir } = await import('node:fs/promises');
  const { spawn } = await import('node:child_process');
  const { once } = await import('node:events');
  const root = await mkdtemp(join(tmpdir(), 'build-lock-'));
  t.after(() => rm(root, { recursive: true, force: true }));
  const lock = join(root, 'managed-build.lock'), notes = [];
  const asides = async () => (await readdir(root)).filter(name => name.startsWith('managed-build.lock.stale-'));
  // A process that has exited: its PID names nothing now.
  const gone = spawn(process.execPath, ['-e', '']);
  await once(gone, 'exit');
  await mkdir(lock);
  await writeFile(join(lock, 'owner.json'), JSON.stringify({ pid: gone.pid, started: new Date(Date.now() - 3_600_000).toISOString() }));
  await writeFile(join(lock, 'revision'), 'interrupted');
  assert.equal(await buildLockIsStale(lock), true);
  await takeBuildLock(lock, line => notes.push(line));
  assert.deepEqual(fs.readdirSync(lock), [], 'a fresh lock was taken');
  const [aside] = await asides();
  assert.equal(fs.readFileSync(join(root, aside, 'lock', 'revision'), 'utf8'), 'interrupted', 'the interrupted build\'s lock is kept for inspection');
  assert.match(notes[0], /interrupted; its lock was set aside in /);
  // Held by a build that is running (this process): never touched.
  await writeFile(join(lock, 'owner.json'), JSON.stringify({ pid: process.pid, started: new Date().toISOString() }));
  assert.equal(await buildLockIsStale(lock), false);
  await assert.rejects(takeBuildLock(lock), /already holds/);
  // Its PID was given to another process since: the build that wrote it is over.
  await writeFile(join(lock, 'owner.json'), JSON.stringify({ pid: process.pid, started: '2020-01-01T00:00:00.000Z' }));
  assert.equal(await buildLockIsStale(lock), true);
  // Just taken, its owner not written yet: held. Left like that for long: over.
  await rm(join(lock, 'owner.json'));
  assert.equal(await buildLockIsStale(lock), false);
  await assert.rejects(takeBuildLock(lock), /already holds/);
  const old = new Date(Date.now() - OWNERLESS_LOCK_GRACE_MS - 5_000);
  await utimes(lock, old, old);
  assert.equal(await buildLockIsStale(lock), true);
  await takeBuildLock(lock, () => {});
  assert.equal((await asides()).length, 2);
});

// Two builds that both find the same dead lock: each looked, then one set it
// aside and took the lock, then the other set the first one's live lock aside
// and took it too. Both built, and both could stop and promote Working.
test('two builds that find the same interrupted lock never both take it', async t => {
  const { takeBuildLock } = await import('./managed-build.mjs');
  const { spawn } = await import('node:child_process');
  const { once } = await import('node:events');
  const root = await mkdtemp(join(tmpdir(), 'build-lock-race-'));
  t.after(() => rm(root, { recursive: true, force: true }));
  const lock = join(root, 'managed-build.lock');
  const gone = spawn(process.execPath, ['-e', '']);
  await once(gone, 'exit');
  const interrupted = async () => {
    await rm(lock, { recursive: true, force: true });
    await mkdir(lock);
    await writeFile(join(lock, 'owner.json'), JSON.stringify({ pid: gone.pid, started: new Date(Date.now() - 3_600_000).toISOString() }));
  };
  const own = name => writeFile(join(lock, 'owner.json'), JSON.stringify({ pid: process.pid, started: new Date().toISOString(), name }));
  const owner = () => JSON.parse(fs.readFileSync(join(lock, 'owner.json'), 'utf8')).name;

  // The interleaving itself: B has judged the lock dead; before it acts, A takes it over completely.
  await interrupted();
  await assert.rejects(takeBuildLock(lock, () => {}, { judged: async () => { await takeBuildLock(lock, () => {}); await own('A'); } }), /already holds/);
  assert.equal(owner(), 'A', 'the build that took the lock first still holds it, untouched');

  // And A is held up after it judged, while B takes over: the same, the other way round.
  await interrupted();
  let late;
  const first = takeBuildLock(lock, () => {}, { judged: () => new Promise(resolve => { late = resolve; }) });
  while (!late) await new Promise(resolve => setTimeout(resolve, 5));
  await takeBuildLock(lock, () => {});
  await own('B');
  late();
  await assert.rejects(first, /already holds/);
  assert.equal(owner(), 'B');

  // Many at once, no interleaving arranged: exactly one build gets the lock, every time.
  for (let round = 0; round < 20; round++) {
    await interrupted();
    const outcomes = await Promise.allSettled(Array.from({ length: 8 }, (_, i) => takeBuildLock(lock, () => {}).then(() => i)));
    const winners = outcomes.filter(o => o.status === 'fulfilled');
    assert.equal(winners.length, 1, `round ${round}: ${winners.length} builds took the lock`);
    for (const lost of outcomes.filter(o => o.status === 'rejected')) assert.match(lost.reason.message, /already holds/);
  }
});

test('Working activation replaces a running launcher, waits for its desktop and restores the pin after a failed launch', async t => {
  const { activateWorking } = await import('./activate-working.mjs');
  const { digestTree } = await import('./environments.mjs');
  const { chmod } = await import('node:fs/promises');
  const root = await mkdtemp(join(tmpdir(), 'working-activation-'));
  const working = join(root, 'working'), lock = join(working, 'launch.lock');
  const fake = join(root, 'codefly');
  await writeFile(fake, '#!/bin/sh\nprintf \'{"ref":{"label":"%s"},"installed":false,"running":false}\\n\' "$3"\n');
  await chmod(fake, 0o700);
  const priorCodefly = process.env.LAZYBOX_V2_CODEFLY, priorRevision = process.env.LAZYBOX_BUILD_REVISION;
  process.env.LAZYBOX_V2_CODEFLY = fake;
  process.env.LAZYBOX_BUILD_REVISION = 'fixture-revision';
  t.after(async () => {
    if (priorCodefly === undefined) delete process.env.LAZYBOX_V2_CODEFLY; else process.env.LAZYBOX_V2_CODEFLY = priorCodefly;
    if (priorRevision === undefined) delete process.env.LAZYBOX_BUILD_REVISION; else process.env.LAZYBOX_BUILD_REVISION = priorRevision;
    try { process.kill(JSON.parse(await readFile(join(lock, 'owner.json'))).pid, 'SIGINT'); } catch (error) { if (error.code !== 'ENOENT' && error.code !== 'ESRCH') throw error; }
    await rm(root, { recursive: true, force: true });
  });
  for (const id of ['first', 'second', 'broken', 'blank', 'live-broken']) {
    const dir = join(root, 'releases', id), source = join(dir, 'source'), app = join(dir, 'Lazybox.app');
    const worker = join(source, 'workers/claude-sdk/dist');
    await mkdir(join(source, 'scripts'), { recursive: true });
    await mkdir(app);
    await mkdir(worker, { recursive: true });
    await writeFile(join(source, 'scripts/environments.mjs'), `
      import { mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
      import { join } from 'node:path';
      const dir = join(process.env.LAZYBOX_V2_ENVIRONMENTS, 'working');
      const pin = JSON.parse(readFileSync(join(dir, 'current.json')));
      if (pin.id === 'broken' || pin.id === 'live-broken' && !process.env.LAZYBOX_DESKTOP_VALIDATION) process.exit(1);
      const lock = join(dir, 'launch.lock');
      mkdirSync(lock);
      writeFileSync(join(lock, 'owner.json'), JSON.stringify({ pid: process.pid }));
      for (const signal of ['SIGINT', 'SIGTERM']) process.once(signal, () => { rmSync(lock, { recursive: true, force: true }); process.exit(); });
      // 'blank' starts and stays up, but no page of it ever renders: it never reports.
      if (process.env.LAZYBOX_WORKING_DESKTOP_READY && pin.id !== 'blank') writeFileSync(process.env.LAZYBOX_WORKING_DESKTOP_READY, 'ready');
      setInterval(() => {}, 1000);
    `);
    await writeFile(join(dir, 'release.json'), JSON.stringify({ id, version: 3, revision: 'fixture-revision',
      sourceDigest: await digestTree(source), appDigest: await digestTree(app, () => true), workerDigest: await digestTree(worker, () => true) }));
  }
  const owner = async () => JSON.parse(await readFile(join(lock, 'owner.json'))).pid;
  // The fixture releases hold no Go source, and macOS is not told about their apps.
  const registered = [];
  const quiet = { build: async () => {}, register: async args => { registered.push(args.join(' ')); } };
  await activateWorking(root, 'first', quiet);
  const first = await owner();
  // No release's own app stays registered with macOS: Working runs from one path (environments.test.mjs).
  const forgotten = ['blank', 'broken', 'first', 'live-broken', 'second'].map(id => '-u ' + join(root, 'releases', id, 'Lazybox.app'));
  assert.deepEqual(registered, forgotten);
  // The next release's Runner is compiled while the current one still serves,
  // however long that takes; one that does not compile stops nothing.
  const serving = () => { process.kill(first, 0); return fs.existsSync(join(lock, 'owner.json')); };
  let builtWhileServing = false;
  await assert.rejects(activateWorking(root, 'second', { ...quiet, build: async source => {
    assert.equal(source, join(root, 'releases/second/source'));
    await new Promise(resolve => setTimeout(resolve, 300));
    builtWhileServing = serving();
    throw new Error('go failed (1)');
  } }), /Runner build failed: go failed \(1\)$/);
  assert.ok(builtWhileServing && serving(), 'the running Working was not stopped for a build that failed');
  assert.equal(await owner(), first);
  assert.equal(JSON.parse(await readFile(join(working, 'current.json'))).id, 'first');
  registered.length = 0;
  await activateWorking(root, 'second', { ...quiet, build: async () => { builtWhileServing = serving(); } });
  assert.ok(builtWhileServing, 'the previous Runner served until the new one was compiled');
  assert.notEqual(await owner(), first);
  assert.deepEqual(registered, forgotten, 'nothing opens an older release\'s copy');
  assert.equal(JSON.parse(await readFile(join(working, 'current.json'))).id, 'second');
  const before = await owner();
  await assert.rejects(activateWorking(root, 'broken', quiet), /validation failed/);
  assert.equal(JSON.parse(await readFile(join(working, 'current.json'))).id, 'second');
  assert.deepEqual(registered, forgotten);
  assert.equal(await owner(), before);
  // A candidate whose window never renders must leave the running launcher in place.
  await assert.rejects(activateWorking(root, 'blank', { ...quiet, windowLimitMs: 1500 }), /validation failed: Desktop opened no readable window/);
  assert.equal(await owner(), before);
  assert.equal(JSON.parse(await readFile(join(working, 'current.json'))).id, 'second');
  await assert.rejects(activateWorking(root, 'live-broken', quiet), /activation failed/);
  assert.deepEqual(registered, [...forgotten, ...forgotten, ...forgotten], 'the update and its rollback each settle what macOS has registered');
  let restored;
  for (let i = 0; i < 200; i++) {
    try { restored = await owner(); if (restored !== before) { process.kill(restored, 0); break; } } catch { /* not there yet */ }
    restored = undefined;
    await new Promise(resolve => setTimeout(resolve, 25));
  }
  assert.ok(restored && restored !== before, 'the previous release was started again after failed activation');

  // A launcher can stop and release its lock just after ps finds it, before
  // its receipt is checked. This ps makes it do so then, every time.
  const bin = join(root, 'bin'), ps = join(bin, 'ps'), priorPath = process.env.PATH;
  await mkdir(bin);
  await writeFile(ps, `#!/bin/sh
[ "$1" = -ww ] || exec /bin/ps "$@"
line=$(/bin/ps "$@")
live=$(node -p 'JSON.parse(require("fs").readFileSync("${lock}/owner.json")).pid')
[ "$3" = "$live" ] || { echo "$line"; exit; }
kill -TERM "$3"
while [ -e '${lock}' ]; do sleep 0.05; done
echo "$line"
`);
  await chmod(ps, 0o700);
  process.env.PATH = `${bin}:${priorPath}`;
  try {
    await activateWorking(root, 'first', quiet);
    assert.equal(JSON.parse(await readFile(join(working, 'current.json'))).id, 'first');
    const replaced = await owner();
    assert.notEqual(replaced, restored);
    // The same when the new release then fails: Working was open, so it opens again.
    await assert.rejects(activateWorking(root, 'live-broken', quiet), error => { assert.match(error.message, /activation failed/); assert.doesNotMatch(error.message, /Recovery failed/, error.message); return true; });
    assert.equal(JSON.parse(await readFile(join(working, 'current.json'))).id, 'first');
    let reopened;
    for (let i = 0; i < 200 && !reopened; i++) {
      reopened = await owner().catch(() => undefined);
      if (!reopened) await new Promise(resolve => setTimeout(resolve, 25));
    }
    assert.ok(reopened && reopened !== replaced, 'Working was started again');
  } finally { process.env.PATH = priorPath; }
});

test('a refused Dev shutdown leaves the watched checkout on its previous revision', async t => {
  const f = await fixture(t);
  await mkdir(join(f.remote, 'scripts'));
  await writeFile(join(f.remote, 'scripts/managed-build.mjs'), '');
  await writeFile(join(f.remote, 'scripts/environments.mjs'), '');
  f.git(f.remote, 'add', 'scripts');
  f.git(f.remote, 'commit', '-m', 'valid candidate');
  const before = f.git(f.home, 'rev-parse', 'HEAD');
  const lock = join(f.root, 'dev', 'launch.lock');
  await mkdir(lock, {recursive:true});
  await writeFile(join(lock, 'owner.json'), JSON.stringify({pid:process.pid}));
  const lines = [];
  await assert.rejects(rebuild({...f, channel:'dev', report:line=>lines.push(line)}), /channels failed/);
  assert.match(lines.join('\n'), /no ready control receipt/);
  assert.equal(f.git(f.home, 'rev-parse', 'HEAD'), before);
});

test('an older unresponsive launcher warns after 60 s and still hands off its recovery receipt', async t => {
  const f = await fixture(t), lock = join(f.root, 'dev', 'launch.lock');
  const control = { nonce: randomUUID(), source: f.home, revision: 'previous', prepared: true };
  await mkdir(lock, { recursive: true });
  await writeFile(join(f.root, 'data-assignment'), 'swapped-v1\n');
  await writeFile(join(lock, 'owner.json'), JSON.stringify({ pid: process.pid }));
  await writeFile(join(lock, 'control.json'), JSON.stringify(control));
  let elapsed = 0;
  const warnings = [];
  const previous = await stopDev(lock, undefined, async ms => {
    elapsed += ms;
    if (elapsed > 70_000) {
      await fs.promises.access(join(lock, 'stop-' + control.nonce));
      await rm(lock, { recursive: true });
    }
  }, message => {
    if (elapsed >= 60_000) warnings.push(message);
  });
  assert.deepEqual(previous, control);
  assert.match(warnings[0], new RegExp('launcher pid ' + process.pid + '.*60 s.*restart Dev'));
  assert.ok(warnings[0].includes(join(f.root, 'working', 'state', 'runner.lock')));
  assert.match(warnings[0], /Force Quit.*Runner.*Agents keep running in session hosts/);
  assert.match(warnings[1], /70 s/);
});

test('without a home both daily channels fetch main and leave workspace edits and commits alone', async t => {
  const {root, home: workspace, git, revision} = await fixture(t);
  git(workspace, 'switch', '-c', 'feature');
  git(workspace, 'commit', '--allow-empty', '-m', 'work in progress');
  const before = git(workspace, 'rev-parse', 'HEAD');
  await writeFile(join(workspace, 'edit'), 'keep');
  const seen = [];
  const build = async options => {
    assert.equal(options.home, undefined);
    assert.equal(options.repository, workspace);
    seen.push(options.revision);
    return 'running';
  };
  for (const channel of ['dev', 'working']) {
    await rebuild({root, workspace, channel, channels:{Dev:build, Working:build}, report:()=>{}});
  }
  assert.deepEqual(seen, [revision, revision]);
  assert.equal(git(workspace, 'rev-parse', 'HEAD'), before);
  assert.equal(await readFile(join(workspace, 'edit'), 'utf8'), 'keep');
});

test('daily launches require one explicit mode and preserve the Runner storage boundary', async () => {
  await assert.rejects(launchDaily(undefined, true), /make developer or make production/);
  await assert.rejects(launchDaily('working', true, { LAZYBOX_WORKTREE: tmpdir() }), /environment root/);
});

test('terminal production stages main without moving a feature checkout', async t => {
  const f = await fixture(t);
  f.git(f.home, 'switch', '-c', 'feature');
  const before = f.git(f.home, 'rev-parse', 'HEAD');
  await mkdir(join(f.remote, 'scripts'));
  await writeFile(join(f.remote, 'scripts/environments.mjs'), `
    if (process.argv[2] !== 'stage') process.exit(1);
    process.send({id:'candidate', revision:process.env.LAZYBOX_BUILD_REVISION});
  `);
  await writeFile(join(f.remote, 'scripts/activate-working.mjs'), `
    import { writeFileSync } from 'node:fs';
    writeFileSync(process.env.LAZYBOX_V2_ENVIRONMENTS + '/active', process.env.LAZYBOX_BUILD_REVISION);
  `);
  f.git(f.remote, 'add', 'scripts');
  f.git(f.remote, 'commit', '-m', 'production fixture');
  await launchDaily('working', true, { LAZYBOX_V2_ENVIRONMENTS:f.root, XDG_CONFIG_HOME:f.root }, f.home);
  assert.equal(await readFile(join(f.root, 'active'), 'utf8'), f.git(f.remote, 'rev-parse', 'HEAD'));
  assert.equal(f.git(f.home, 'rev-parse', 'HEAD'), before);
});
