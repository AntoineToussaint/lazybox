// Entry point for the developer and production actions: each takes the latest origin/main first.
import { execFile, spawn } from 'node:child_process';
import { randomUUID } from 'node:crypto';
import { once } from 'node:events';
import { mkdir, mkdtemp, open, readFile, readdir, realpath, rm, stat, writeFile } from 'node:fs/promises';
import { dirname, isAbsolute, join, resolve } from 'node:path';
import { setTimeout as delay } from 'node:timers/promises';
import { fileURLToPath } from 'node:url';
import { promisify } from 'node:util';
import { setAsideStaleLock } from './directory-lock.mjs';

import { resolveEnvironments } from './storage.mjs';
import { refuseEmptyBesideData, validateEnvironmentRoot, environmentPaths, startWorkingDesktop, waitForDesktop } from './environments.mjs';
import { spawnProcessGroup, stopProcessGroup } from './desktop-dev.mjs';

const exec = promisify(execFile);
async function git(cwd, ...args) {
  return (await exec('git', args, { cwd, env: { ...process.env, GIT_TERMINAL_PROMPT: '0' } })).stdout.trim();
}
// A recovery pin may already be present verbatim in the selected commit.
async function canSyncHome(home, revision) {
  const manifest = 'services/runner/service.codefly.yaml';
  const { stdout: status } = await exec('git', ['status', '--porcelain', '--untracked-files=all'], { cwd: home });
  if (await git(home, 'symbolic-ref', '--short', 'HEAD') === 'main') {
    if (!status) return true;
    if (status === ' M ' + manifest + '\n' && !await git(home, 'diff', '--no-ext-diff', '--no-textconv', '--name-only', revision, '--', manifest)) return false;
  }
  throw new Error('Repository home must be a clean checkout of main');
}
async function fetchMain(repository) {
  await git(repository, 'fetch', '--no-write-fetch-head', 'origin', '+refs/heads/main:refs/remotes/origin/main');
  return git(repository, 'rev-parse', 'refs/remotes/origin/main');
}
// Fetch the revision once for both channels. The caller decides when the
// home checkout can move without reloading a live source-watching Dev.
export async function selectRevision(home, { moveHome = true, beforeMove } = {}) {
  const revision = await fetchMain(home);
  await canSyncHome(home, revision);
  try { await git(home, 'merge-base', '--is-ancestor', 'HEAD', revision); }
  catch (error) {
    if (error.code === 1) throw new Error('Home main contains local commits and cannot fast-forward to origin/main');
    throw error;
  }
  if (!moveHome) return revision;
  await beforeMove?.(revision);
  if (!await canSyncHome(home, revision)) return revision;
  await git(home, 'merge', '--ff-only', '--no-overwrite-ignore', revision);
  if (await git(home, 'rev-parse', 'HEAD') !== revision) throw new Error('Home revision changed during update');
  return revision;
}

async function run(cwd, command, args, env = process.env) {
  const child = spawn(command, args, { cwd, env, stdio: 'inherit' });
  const [code, signal] = await once(child, 'exit');
  if (code !== 0) throw new Error(`${command} exited with ${signal || code}`);
}
async function exists(path) {
  try { await realpath(path); return true; }
  catch (error) { if (error.code === 'ENOENT') return false; throw error; }
}
async function controlFile(lock) {
  return JSON.parse(await readFile(join(lock, 'control.json'), 'utf8'));
}
export async function stopDev(lock, beforeStop, wait = delay, log = message => console.log(message)) {
  if (!await exists(lock)) return;
  const { pid } = JSON.parse(await readFile(join(lock, 'owner.json'), 'utf8'));
  if (!Number.isSafeInteger(pid) || pid <= 0) throw new Error('Invalid Dev launcher owner');
  try { process.kill(pid, 0); }
  catch (error) {
    if (error.code === 'ESRCH') return; // The launcher reclaims its own stale lock.
    throw error;
  }
  let control;
  try { control = await controlFile(lock); }
  catch { throw new Error('Dev launcher has no ready control receipt. Its owner must stop it before the first managed rebuild'); }
  if (!/^[a-f0-9-]{36}$/.test(control.nonce)) throw new Error('Invalid Dev control receipt');
  if (!control.source) {
    // Receipts from older launchers did not record the checkout they watch.
    // Recover it before stopping so a launcher started outside home can return.
    try {
      const { stdout } = await exec('lsof', ['-a', '-p', String(pid), '-d', 'cwd', '-Fn']);
      const field = stdout.split('\n').find(line => line.startsWith('n/'));
      if (field && await exists(join(field.slice(1), 'scripts', 'environments.mjs'))) control.source = field.slice(1);
    } catch { /* fall back to the unchanged home checkout */ }
  }
  if (beforeStop) {
    await beforeStop(control);
    if ((await controlFile(lock)).nonce !== control.nonce) throw new Error('Dev launcher changed during desktop handoff');
  }
  try { await writeFile(join(lock, 'stop-' + control.nonce), '', { flag: 'wx', mode: 0o600 }); }
  catch (error) { if (error.code !== 'EEXIST') throw error; }
  // Once requested, shutdown cannot be withdrawn. A dead owner may leave
  // its directory behind; acquireLock in the next launcher reclaims it.
  // It is never silent: the launcher ends a Runner that does not stop
  // (environments.mjs stopRunner), and this says what it is waiting for.
  log(`[Dev] Stopping the running Dev (launcher pid ${pid}).`);
  for (let waited = 0; await exists(lock); waited += 100) {
    try { process.kill(pid, 0); }
    catch (error) { if (error.code === 'ESRCH') break; throw error; }
    const owner = await readFile(join(lock, 'owner.json'), 'utf8').catch(error => {
      if (error.code !== 'ENOENT') throw error;
    });
    if (owner && JSON.parse(owner).pid !== pid) throw new Error('Another Dev launcher acquired the lock during shutdown');
    // Abandoning a slow shutdown here would strand Dev when the owner
    // finally exits. Keep the handoff alive until we can return its receipt.
    if (waited && waited % 10_000 === 0) {
      const progress = `launcher pid ${pid}, ${waited / 1000} s`;
      if (waited >= 60_000) {
        const runnerLock = join(environmentPaths(dirname(dirname(lock)), 'dev').state, 'runner.lock').replaceAll("'", "'\\''");
        log(`[Dev] Shutdown is taking longer than expected (${progress}). Keep this update open so it can restart Dev when the launcher exits. Check Dev’s startup log. If stuck, run lsof -- '${runnerLock}' to identify the Dev Runner. In Activity Monitor, use Force Quit only on that Runner. If no process holds the lock, verify and end the stuck Dev launcher (PID ${pid}). Agents keep running in session hosts.`);
      } else {
        log(`[Dev] Still waiting for the running Dev to stop (${progress}). Agents keep running in session hosts.`);
      }
    }
    await wait(100);
  }
  return control;
}
async function launchDev({ source, root, revision, prepared, env }) {
  const directory = join(root, 'dev'), lock = join(directory, 'launch.lock');
  await mkdir(directory, { recursive: true });
  const request = randomUUID(), log = join(directory, 'build-' + request + '.log');
  console.log('[Dev] Starting launcher. Build output: ' + log);
  const fd = await open(log, 'wx', 0o600);
  let child;
  try {
    child = spawn(process.execPath, ['scripts/environments.mjs', prepared ? 'prepared-dev' : 'dev'], {
      cwd: source, env: { ...env, LAZYBOX_BUILD_REQUEST: request, LAZYBOX_BUILD_REVISION: revision },
      detached: true, stdio: ['ignore', fd.fd, fd.fd],
    });
    await once(child, 'spawn');
  } finally { await fd.close(); }
  child.unref();
  const reader = await open(log, 'r');
  try {
    await waitForDev({ reader, child, log, lock, request, revision });
  } catch (error) {
    if (child.exitCode === null && !child.signalCode) {
      child.kill('SIGTERM');
      for (let i = 0; i < 300 && child.exitCode === null && !child.signalCode; i++) await delay(100);
    }
    throw error;
  } finally { await reader.close(); }
}
async function archiveSource(home, temp, revision) {
  const archive = join(temp, 'source.tar'), source = join(temp, 'source');
  await mkdir(source);
  await git(home, 'archive', '--format=tar', '--output', archive, revision);
  await run(source, 'tar', ['-xf', archive]);
  await rm(archive);
  return source;
}
async function withSource(home, root, revision, build) {
  const temp = await mkdtemp(join(root, 'build-source-'));
  try {
    return await build(await archiveSource(home, temp, revision));
  } finally { await rm(temp, { recursive: true, force: true }); }
}
// A session host or worker can outlive its launcher and still need its files.
async function pruneDevBuilds(builds, current) {
  const { stdout } = await exec('ps', ['-Aww', '-o', 'command='], { maxBuffer: 16 * 1024 * 1024 });
  for (const entry of await readdir(builds, { withFileTypes: true })) {
    if (!entry.isDirectory() || !/^build-source-[a-zA-Z0-9]{6}$/.test(entry.name)) continue;
    const directory = join(builds, entry.name);
    if (directory !== current && !stdout.includes(directory + '/')) await rm(directory, { recursive: true });
  }
}

async function dev({ repository, home, root, revision, env }) {
  const previousRevision = home && await git(home, 'rev-parse', 'HEAD');
  const builds = join(root, 'dev', 'builds'), lock = join(root, 'dev', 'launch.lock');
  await mkdir(builds, { recursive: true });
  const candidate = await mkdtemp(join(builds, 'build-source-'));
  let previous, handoffDesktop, live = false;
  try {
    const source = await archiveSource(repository, candidate, revision);
    if (!await exists(join(source, 'scripts/managed-build.mjs'))) throw new Error('Selected main has no managed Dev launcher');
    await run(source, process.execPath, ['scripts/environments.mjs', 'prepare-dev'], env);
    const isolated = join(candidate, 'environment');
    await run(source, process.execPath, ['scripts/environments.mjs', 'validate-prepared-dev'], {
      ...env, LAZYBOX_V2_ENVIRONMENTS: isolated,
    });
    await rm(isolated, { recursive: true, force: true });
    if (home) {
      const syncHome = await canSyncHome(home, revision);
      if (await git(home, 'rev-parse', 'HEAD') !== previousRevision) throw new Error('Home moved during Dev preparation');
      await git(home, 'merge-base', '--is-ancestor', 'HEAD', revision);
      if (syncHome) await git(home, 'read-tree', '--dry-run', '-u', '-m', 'HEAD', revision);
    }
    previous = await stopDev(lock, async control => {
      if (!home && !control.source) throw new Error('Cannot locate the previous Dev source for rollback. Quit the old Dev launcher before retrying.');
      const paths = environmentPaths(root, 'dev');
      const receipt = join(candidate, 'handoff-ready');
      const cancel = new AbortController();
      const abort = () => cancel.abort();
      process.on('SIGINT', abort);
      process.on('SIGTERM', abort);
      try {
        const options = { ...env, LAZYBOX_DESKTOP_VALIDATION: '1', LAZYBOX_REQUIRE_WORKSPACE_READY: '1' };
        handoffDesktop = startWorkingDesktop(join(source, paths.productName + '.app'), paths.endpoint, options, receipt);
        try {
          await once(handoffDesktop, 'spawn');
          await waitForDesktop(receipt, handoffDesktop, () => cancel.signal.aborted, 10_000, 'workspace-ready');
        } catch (error) {
          cancel.signal.throwIfAborted();
          if (handoffDesktop.exitCode === null && !handoffDesktop.signalCode) await stopProcessGroup(handoffDesktop);
          console.warn('Candidate handoff unavailable; opening the current desktop for the swap:', error.message);
          const fallback = { ...env, LAZYBOX_DESKTOP_VALIDATION: '1' };
          const oldReceipt = join(candidate, 'previous-desktop-ready');
          handoffDesktop = control.prepared
            ? startWorkingDesktop(join(control.source, paths.productName + '.app'), paths.endpoint, fallback, oldReceipt)
            : spawnProcessGroup(join(root, 'build/dev/debug/lazybox-v2-desktop'), ['--endpoint', paths.endpoint],
              { env: { ...fallback, LAZYBOX_DEV_DESKTOP_READY: oldReceipt }, stdio: 'inherit' });
          await once(handoffDesktop, 'spawn');
          await waitForDesktop(oldReceipt, handoffDesktop, () => cancel.signal.aborted, 10_000);
        }
        cancel.signal.throwIfAborted();
        env = { ...env, LAZYBOX_HANDOFF_DESKTOP_PID: String(handoffDesktop.pid) };
      } finally {
        process.off('SIGINT', abort);
        process.off('SIGTERM', abort);
      }
    });
    await launchDev({ source, root, revision, prepared: true, env });
    live = true;
    if (!home) return 'running';
    try {
      if (!await canSyncHome(home, revision)) return 'running (home retained its local recovery pin)';
      if (await git(home, 'rev-parse', 'HEAD') !== previousRevision) return 'running (home moved during update)';
      await git(home, 'merge', '--ff-only', '--no-overwrite-ignore', revision);
      return 'running';
    } catch (error) {
      return `running (home not synced: ${error.message})`;
    }
  } catch (error) {
    if (previous && !live) {
      try {
        await launchDev({ source: previous.source || home, root, revision: previous.revision || previousRevision, prepared: previous.prepared === true, env });
      } catch (recovery) {
        throw new Error(`${error.message}. Previous Dev could not be restarted: ${recovery.message}`, { cause: error });
      }
      throw new Error(`${error.message}. Previous Dev restarted.`, { cause: error });
    }
    throw error;
  } finally {
    if (handoffDesktop?.exitCode === null && !handoffDesktop.signalCode) await stopProcessGroup(handoffDesktop);
    if (!live) await rm(candidate, { recursive: true, force: true });
    else await pruneDevBuilds(builds, candidate).catch(error => console.warn('Could not prune Dev builds:', error.message));
  }
}
async function waitForDev({ reader, child, log, lock, request, revision }) {
  const buffer = Buffer.alloc(16384);
  const deadline = Date.now() + 30 * 60_000;
  while (Date.now() < deadline) {
    let bytesRead;
    do {
      ({ bytesRead } = await reader.read(buffer));
      if (bytesRead) process.stdout.write(buffer.subarray(0, bytesRead));
    } while (bytesRead === buffer.length);
    if (child.exitCode !== null || child.signalCode) throw new Error('Dev launcher exited. See ' + log);
    if (await exists(join(lock, 'control.json'))) {
      const receipt = await controlFile(lock);
      if (receipt.request === request && receipt.revision === revision) {
        return;
      }
    }
    await delay(500);
  }
  throw new Error('Dev launcher timed out. See ' + log);
}
async function working({ repository, root, revision, env }) {
  // Build only tracked bytes from the selected commit, even if home changes.
  return withSource(repository, root, revision, async source => {
    const stage = spawn(process.execPath, ['scripts/environments.mjs', 'stage'], {
      cwd: source, env, stdio: ['ignore', 'inherit', 'inherit', 'ipc'],
    });
    let candidate;
    stage.on('message', receipt => { candidate = receipt; });
    const [code, signal] = await once(stage, 'close');
    if (code !== 0) throw new Error('Staging exited with ' + (signal || code));
    if (!candidate?.id || candidate.revision !== revision) throw new Error('Missing candidate revision receipt');
    await run(source, process.execPath, ['scripts/activate-working.mjs', candidate.id], env);
    return 'running ' + candidate.id;
  });
}
/** How long a lock without an owner record is taken to be a build that has just begun. */
export const OWNERLESS_LOCK_GRACE_MS = 30_000;
/**
 * Whether the build that left `lock` is over: its owner process is gone (or
 * its PID now names a process that started after the build did), or it never
 * recorded an owner and is older than a build takes to do so. A lock that
 * cannot be judged is held.
 */
export async function buildLockIsStale(lock, now = Date.now()) {
  let owner;
  try { owner = JSON.parse(await readFile(join(lock, 'owner.json'), 'utf8')); }
  catch (error) {
    if (error.code !== 'ENOENT' && !(error instanceof SyntaxError)) return false;
    try { return now - (await stat(lock)).mtimeMs > OWNERLESS_LOCK_GRACE_MS; } catch { return false; }
  }
  if (!Number.isSafeInteger(owner.pid) || owner.pid <= 0) return true;
  try { process.kill(owner.pid, 0); }
  catch (error) { return error.code === 'ESRCH'; }
  // Alive: the same build only if that process began before the lock was written.
  try {
    const { stdout } = await exec('ps', ['-p', String(owner.pid), '-o', 'lstart='], { env: { ...process.env, LC_ALL: 'C' } });
    const began = Date.parse(stdout.trim()), recorded = Date.parse(owner.started);
    return Number.isFinite(began) && Number.isFinite(recorded) && began > recorded + 1000;
  } catch { return false; }
}
/**
 * One managed build at a time. A build that was interrupted (its launcher
 * killed, the machine restarted) leaves its lock behind; it used to refuse
 * every later build until a person moved the lock aside. The lock of a build
 * that is over is set aside here and kept for inspection, by the one contender
 * that wins the right to (directory-lock.mjs): two builds that both find the
 * same dead lock can never both take it. The lock of a running build is never
 * touched. `hooks` is for tests.
 */
export async function takeBuildLock(lock, report = console.log, hooks) {
  for (let attempt = 0; attempt < 2; attempt++) {
    try { await mkdir(lock, { mode: 0o700 }); return; }
    catch (error) { if (error.code !== 'EEXIST') throw error; }
    if (attempt) break;
    const aside = await setAsideStaleLock(lock, buildLockIsStale, hooks);
    if (aside === undefined) break;
    if (aside) report(`An earlier managed build was interrupted; its lock was set aside in ${aside}.`);
  }
  throw new Error('A managed build already holds ' + lock);
}
export async function rebuild({ home, workspace, root, channel, channels = { Dev: dev, Working: working }, report = console.log }) {
  const missing = [];
  const repository = home || workspace;
  if (!repository || !isAbsolute(repository)) {
    missing.push('Run from a Lazybox workspace or register a home checkout. In Settings → Repositories → Home checkouts, select Lazybox and choose Use existing folder… for your clone, or Create clone if you have none.');
  }
  if (!root || !isAbsolute(root)) {
    missing.push('The Runner did not supply an absolute environment root. Start this update from the Lazybox workspace Run menu in Dev or Working.');
  }
  if (missing.length) throw new Error(missing.join(' '));
  const selected = Object.entries(channels).filter(([name]) => channel === undefined || name.toLowerCase() === channel);
  if (!selected.length) throw new Error('Choose a managed build channel: dev or working');
  const lock = join(root, 'managed-build.lock');
  await takeBuildLock(lock);
  try {
    await writeFile(join(lock, 'owner.json'), JSON.stringify({ pid: process.pid, started: new Date().toISOString() }));
    let revision;
    try {
      revision = home ? await selectRevision(home, {
        moveHome: channels.Dev !== dev && selected.some(([name]) => name === 'Dev'),
      }) : await fetchMain(repository);
    }
    catch (error) {
      for (const [name] of selected) report(`[${name}] skipped: ${error.message}`);
      throw error;
    }
    await writeFile(join(lock, 'revision'), revision);
    const env = { ...process.env, LAZYBOX_V2_ENVIRONMENTS: root, LAZYBOX_BUILD_REVISION: revision };
    const outcomes = [];
    let failed = false;
    for (const [name, build] of selected) {
      report(`[${name}] building ${revision}`);
      let outcome;
      try { outcome = `[${name}] ${await build({ repository, home, root, revision, env })} ${revision}`; }
      catch (error) {
        failed = true;
        outcome = `[${name}] failed for ${revision}: ${error.message}`;
      }
      report(outcome);
      outcomes.push(outcome);
    }
    report('Build results\n' + outcomes.join('\n'));
    if (failed) throw new Error('One or more channels failed');
  } finally { await rm(lock, { recursive: true }); }
}
// Terminal launches share the storage resolver and empty-install guard with make dev.
// Workspace actions must use the Runner's root, never a disposable checkout default.
export async function launchDaily(channel, fromCheckout, env = process.env, checkout = process.cwd()) {
  if (!['dev', 'working'].includes(channel)) throw new Error('Choose make developer or make production.');
  if (!fromCheckout || env.LAZYBOX_WORKTREE) {
    return rebuild({ workspace: env.LAZYBOX_WORKTREE, home: env.LAZYBOX_REPOSITORY_HOME,
      root: env.LAZYBOX_ENVIRONMENTS, channel });
  }
  const { root, from } = resolveEnvironments({ checkout, env });
  await mkdir(root, { recursive: true });
  const canonical = await realpath(root);
  validateEnvironmentRoot(checkout, canonical);
  await refuseEmptyBesideData(channel, environmentPaths(canonical, channel, { env }), from, env);
  return rebuild({ workspace: checkout, root: canonical, channel });
}
if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  launchDaily(process.argv[2], process.argv[3] === '--from-checkout').catch(error => {
    console.error(error.message);
    process.exitCode = 1;
  });
}
