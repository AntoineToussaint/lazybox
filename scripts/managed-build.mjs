// Entry point for the latest-to-dev and latest-to-working workspace actions: each takes the latest origin/main first.
import { execFile, spawn } from 'node:child_process';
import { randomUUID } from 'node:crypto';
import { once } from 'node:events';
import { mkdir, mkdtemp, open, readFile, realpath, rm, stat, writeFile } from 'node:fs/promises';
import { isAbsolute, join, resolve } from 'node:path';
import { setTimeout as delay } from 'node:timers/promises';
import { fileURLToPath } from 'node:url';
import { promisify } from 'node:util';
import { setAsideStaleLock } from './directory-lock.mjs';

const exec = promisify(execFile);
async function git(cwd, ...args) {
  return (await exec('git', args, { cwd, env: { ...process.env, GIT_TERMINAL_PROMPT: '0' } })).stdout.trim();
}
async function cleanMain(home) {
  if (await git(home, 'symbolic-ref', '--short', 'HEAD') !== 'main' ||
      await git(home, 'status', '--porcelain', '--untracked-files=all')) {
    throw new Error('Repository home must be a clean checkout of main');
  }
}
// The revision to build: origin's main, fetched now. `moveHome` also brings the
// home checkout's files to it, which only Dev needs: Dev runs from that
// checkout. Working builds from an archive of the commit, so an update of
// Working alone leaves the checkout where it is. Moving it used to change the
// source under a running Dev, whose Runner then rebuilt and restarted and
// whose page reloaded, half updated, every time Working was updated.
export async function selectRevision(home, { moveHome = true, beforeMove } = {}) {
  await cleanMain(home);
  await git(home, 'fetch', '--no-write-fetch-head', 'origin', '+refs/heads/main:refs/remotes/origin/main');
  const revision = await git(home, 'rev-parse', 'refs/remotes/origin/main');
  try { await git(home, 'merge-base', '--is-ancestor', 'HEAD', revision); }
  catch (error) {
    if (error.code === 1) throw new Error('Home main contains local commits and cannot fast-forward to origin/main');
    throw error;
  }
  if (!moveHome) return revision;
  await beforeMove?.();
  await cleanMain(home);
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
export async function stopDev(lock) {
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
  try { await writeFile(join(lock, 'stop-' + control.nonce), '', { flag: 'wx', mode: 0o600 }); }
  catch (error) { if (error.code !== 'EEXIST') throw error; }
  for (let i = 0; i < 300 && await exists(lock); i++) await delay(100);
  if (await exists(lock)) throw new Error('Dev launcher still holds its lock');
}
async function dev({ home, root, revision, env }) {
  const directory = join(root, 'dev'), lock = join(directory, 'launch.lock');
  await mkdir(directory, { recursive: true });
  await cleanMain(home);
  if (await git(home, 'rev-parse', 'HEAD') !== revision) throw new Error('Home moved before Dev launch');
  if (!await exists(join(home, 'scripts/managed-build.mjs'))) throw new Error('Selected main has no managed Dev launcher');
  await stopDev(lock);
  await run(home, 'make', ['deps']);
  const request = randomUUID(), log = join(directory, 'build-' + request + '.log');
  console.log('[Dev] Starting launcher. Build output: ' + log);
  const fd = await open(log, 'wx', 0o600);
  let child;
  try {
    child = spawn(process.execPath, ['scripts/environments.mjs', 'dev'], { cwd: home, env: { ...env, LAZYBOX_BUILD_REQUEST: request }, detached: true, stdio: ['ignore', fd.fd, fd.fd] });
    await once(child, 'spawn');
  } finally { await fd.close(); }
  child.unref();
  const reader = await open(log, 'r');
  try {
    return await waitForDev({ reader, child, log, lock, request, revision, home });
  } finally { await reader.close(); }
}
async function waitForDev({ reader, child, log, lock, request, revision, home }) {
  const buffer = Buffer.alloc(16384);
  for (;;) {
    let bytesRead;
    do {
      ({ bytesRead } = await reader.read(buffer));
      if (bytesRead) process.stdout.write(buffer.subarray(0, bytesRead));
    } while (bytesRead === buffer.length);
    if (child.exitCode !== null || child.signalCode) throw new Error('Dev launcher exited. See ' + log);
    if (await exists(join(lock, 'control.json'))) {
      const receipt = await controlFile(lock);
      if (receipt.request === request && receipt.revision === revision) {
        await cleanMain(home);
        if (await git(home, 'rev-parse', 'HEAD') !== revision) throw new Error('Home moved during Dev build');
        return 'running';
      }
    }
    await delay(500);
  }
}
async function working({ home, root, revision, env }) {
  // Build only tracked bytes from the selected commit, even if home changes.
  const temp = await mkdtemp(join(root, 'build-source-'));
  try {
    const archive = join(temp, 'source.tar'), source = join(temp, 'source');
    await mkdir(source);
    await git(home, 'archive', '--format=tar', '--output', archive, revision);
    await run(source, 'tar', ['-xf', archive]);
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
  } finally { await rm(temp, { recursive: true, force: true }); }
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
export async function rebuild({ home, root, channel, channels = { Dev: dev, Working: working }, report = console.log }) {
  if (!home || !root || !isAbsolute(home) || !isAbsolute(root)) throw new Error('The Runner must supply the repository home and environment root');
  const selected = Object.entries(channels).filter(([name]) => channel === undefined || name.toLowerCase() === channel);
  if (!selected.length) throw new Error('Choose a managed build channel: dev or working');
  const lock = join(root, 'managed-build.lock');
  await takeBuildLock(lock);
  try {
    await writeFile(join(lock, 'owner.json'), JSON.stringify({ pid: process.pid, started: new Date().toISOString() }));
    let revision;
    try { revision = await selectRevision(home, { moveHome: selected.some(([name]) => name === 'Dev'), beforeMove: () => stopDev(join(root, 'dev', 'launch.lock')) }); }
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
      try { outcome = `[${name}] ${await build({ home, root, revision, env })} ${revision}`; }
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
if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  rebuild({ home: process.env.LAZYBOX_REPOSITORY_HOME, root: process.env.LAZYBOX_ENVIRONMENTS, channel: process.argv[2] }).catch(error => {
    console.error(error.message);
    process.exitCode = 1;
  });
}
