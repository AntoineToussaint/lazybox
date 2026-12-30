// Independent native applications and Runner state, with explicit promotion of
// frozen source/build snapshots. This is the local macOS dogfooding launcher.
import { readFileSync, watch } from 'node:fs';
import { spawn, execFile } from 'node:child_process';
import { once } from 'node:events';
import { cp, mkdir, readFile, writeFile, rename, rm, readdir, lstat, realpath } from 'node:fs/promises';
import { resolve, dirname, join, relative, isAbsolute } from 'node:path';
import { devNull } from 'node:os';
import { fileURLToPath } from 'node:url';
import { randomUUID, createHash } from 'node:crypto';
import { runnerArguments, runnerLaunchEnvironment, runnerSettings } from './runner-command.mjs';
import { setAsideStaleLock } from './directory-lock.mjs';
import { lazyboxConfigDir, registerRunner, userActionsFile } from './user-config.mjs';
import { resolveEnvironments, storageFile, worktreesFor } from './storage.mjs';
import { loadGateCatalog, validateReleaseReceipt } from './release-gates.mjs';
import { startDesktopDevServer, desktopDevConfig, stopProcessGroup, spawnProcessGroup } from './desktop-dev.mjs';

// `worktrees` follows storage.json (storage.mjs): its workspaces folder for
// the root it names, else <root>/<channel>/collections.
export function environmentPaths(root, channel, { env = process.env } = {}) {
  if (!['dev', 'working'].includes(channel)) throw new Error('Choose dev or working');
  const directory = resolve(root, channel);
  const swapped = dataSwapped(root);
  const dataChannel = swapped ? (channel === 'dev' ? 'working' : 'dev') : channel;
  const data = resolve(root, dataChannel);
  const state = join(data, 'state');
  return {
    channel, directory, state, config: join(data, 'runner.config.json'),
    endpoint: join(state, 'endpoint.json'), lock: join(directory, 'launch.lock'),
    identifier: channel === 'dev' ? 'ai.lazybox.v2.dev' : 'ai.lazybox.v2.working',
    productName: channel === 'dev' ? 'Lazybox Dev' : 'Lazybox',
    ...worktreesFor(root, dataChannel, env),
  };
}

// One atomic assignment for both builds. Never accept arbitrary paths.
function dataSwapped(root) {
  const file = join(root, 'data-assignment');
  let value;
  try { value = readFileSync(file, 'utf8'); }
  catch (error) { if (error.code === 'ENOENT') return false; throw error; }
  if (value !== 'swapped-v1\n') throw new Error('Invalid data assignment in ' + file);
  return true;
}

/**
 * Refuses a launch that would start an empty environment beside the person's
 * data: the root is this checkout's default (nobody chose it), it holds no
 * conversations for this environment, and the environment's locator (the
 * last launch's, ~/.config/lazybox/runners) names another root that does.
 * That is a launch that forgot LAZYBOX_V2_ENVIRONMENTS, or a second checkout.
 * A root chosen in storage.json or LAZYBOX_V2_ENVIRONMENTS is never refused.
 */
export async function refuseEmptyBesideData(channel, paths, from, env = process.env) {
  if (from !== 'default') return;
  let locator;
  try { locator = JSON.parse(await readFile(join(lazyboxConfigDir(env), 'runners', `${channel}.json`), 'utf8')); } catch { return; }
  if (typeof locator.state !== 'string' || resolve(locator.state) === resolve(paths.state)) return;
  const has = async path => { try { await lstat(path); return true; } catch { return false; } };
  if (await has(join(paths.state, 'sessions.db')) || !await has(join(locator.state, 'sessions.db'))) return;
  const other = dirname(dirname(locator.state));
  throw new Error(`${channel === 'dev' ? 'Dev' : 'Working'}'s conversations are in ${other}, but this launch would start an empty ${channel === 'dev' ? 'Dev' : 'Working'} in ${dirname(paths.directory)}. `
    + `To use them, set "environments" to ${JSON.stringify(other)} in ${storageFile(env)} (or LAZYBOX_V2_ENVIRONMENTS=${other}). `
    + `To start a separate one here on purpose, run with LAZYBOX_V2_ENVIRONMENTS=${dirname(paths.directory)}.`);
}
export function releasePath(root, id) {
  if (!/^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$/.test(id)) throw new Error('Invalid release ID');
  return resolve(root, 'releases', id);
}
export function validateEnvironmentRoot(source, directory) {
  const rel = relative(resolve(source), resolve(directory));
  if (rel === '' || (!rel.startsWith('../') && rel !== '..' && !rel.startsWith('/') && includeSource(rel))) {
    throw new Error('Environment storage must be outside source or inside an excluded build/state directory such as .cache');
  }
}
const excluded = new Set(['.git', '.cache', '.codefly', 'node_modules', 'target', 'dist', 'build', 'bin', 'coverage', '.expo', 'playwright-report', 'test-results']);
export function includeSource(relativePath) {
  return !relativePath.split(/[\\/]/).some(part => excluded.has(part) || part === 'runner.config.json' || part === '.env' || part.startsWith('.env.') && part !== '.env.example' || part.endsWith('.log') || part.endsWith('.tsbuildinfo'));
}
// `files`, when given, receives each file's own digest, so a caller can name what changed between two snapshots.
export async function digestTree(root, filter = includeSource, files) {
  const hash = createHash('sha256');
  const walk = async path => {
    for (const name of (await readdir(path)).sort()) {
      const full = join(path, name), rel = relative(root, full);
      if (!filter(rel)) continue;
      const stat = await lstat(full);
      if (stat.isSymbolicLink()) throw new Error(`Source snapshot contains a symlink: ${rel}`);
      if (stat.isDirectory()) await walk(full);
      else if (stat.isFile()) { const header = JSON.stringify([rel, stat.size, stat.mode & 0o111]), data = await readFile(full); hash.update(header); hash.update(data); files?.set(rel, createHash('sha256').update(header).update(data).digest('hex')); }
    }
  };
  await walk(root); return hash.digest('hex');
}
// Walk explicitly: the default release root is beneath .cache in the source
// tree. Exclude that directory before descending, and never follow symlinks.
export async function copySource(source, destination) {
  await mkdir(destination, { recursive: false });
  const walk = async (from, to) => {
    for (const name of await readdir(from)) {
      const path = join(from, name), rel = relative(source, path);
      if (!includeSource(rel)) continue;
      const stat = await lstat(path);
      if (stat.isSymbolicLink()) throw new Error(`Refusing to snapshot source symlink: ${rel}`);
      if (stat.isDirectory()) { await mkdir(join(to, name)); await walk(path, join(to, name)); }
      else if (stat.isFile()) await cp(path, join(to, name), { errorOnExist: true, force: false });
      else throw new Error(`Refusing non-file source: ${rel}`);
    }
  };
  await walk(source, destination);
}
// A Working snapshot runs without source watchers. Normalize before hashing
// and validating the candidate, never by modifying a running installation.
export async function freezeRunnerReload(source) {
  const path = join(source, 'services/runner/service.codefly.yaml');
  const config = await readFile(path, 'utf8');
  if ((config.match(/^    hot-reload: (true|false)$/gm) || []).length !== 1) throw new Error('Expected one explicit Codefly hot-reload setting');
  await writeFile(path, config.replace(/^    hot-reload: true$/m, '    hot-reload: false'));
}
const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const buildEnv = { ...process.env, CARGO_BUILD_JOBS: process.env.CARGO_BUILD_JOBS || '1', GOMAXPROCS: process.env.GOMAXPROCS || '1', GOFLAGS: `${process.env.GOFLAGS || '-p=1'} -trimpath` };
async function run(command, args, cwd, env = buildEnv) {
  const child = spawn(command, args, { cwd, env, stdio: 'inherit' });
  const [code, signal] = await once(child, 'exit');
  if (code !== 0) throw new Error(`${command} failed (${signal || code})`);
}
async function buildSnippetAdapter(source, target = join(source, '.cache', 'snippet-adapter')) {
  await run('cargo', ['build', '--locked', '--manifest-path', join(source, 'tools/lazybox-snippets/Cargo.toml')], source, {...buildEnv, CARGO_TARGET_DIR:target});
  return join(target, 'debug', 'lazybox-snippets');
}
// The CLI agents call (`lazybox run`, `lazybox link`) is built from the same
// source as the Runner. It is built beside its final path and renamed over
// it, so an agent never executes a half-written binary.
const goBuildCLI = (source, output) => run('go', ['build', '-o', output, './cmd/lazybox'], join(source, 'services/runner/code'));
// The Runner is compiled here, before anything waits on it or stops the one it
// replaces. Codefly builds it again when it runs the service, with the same
// Go environment and flags, so every package comes from Go's build cache and
// only the link is repeated: a slow compile (a loaded machine, a cold cache)
// is then not charged to the Runner's start limit, and a compile failure is
// reported as one while the previous Runner still serves.
const goBuildRunner = (source, output = devNull) => run('go', ['build', '-o', output, '.'], join(source, 'services/runner/code'));
export async function prebuildRunner(source, build = goBuildRunner) {
  try { await build(source); }
  catch (error) { throw new Error(`Runner build failed: ${error.message}`, { cause: error }); }
}
// The worker's TypeScript watcher compiles workers/claude-sdk and reads
// node_modules, yet it watches the whole checkout and compiles again on a
// change anywhere in it: a Go build, a test's cache, an agent's worktree being
// deleted. Under a busy checkout it never rests. It is told to leave every
// other directory of the checkout alone, and the ones that only appear later.
export async function workerWatchExclusions(source) {
  const names = new Set(['.cache', '.claude', '.git']);
  for (const entry of await readdir(source, { withFileTypes: true })) {
    if (entry.isDirectory() && entry.name !== 'workers' && entry.name !== 'node_modules') names.add(entry.name);
  }
  return [...names].sort().map(name => join(source, name));
}
export async function buildCLI(source, directory, build = goBuildCLI) {
  await mkdir(directory, { recursive: true });
  const temporary = join(directory, `.lazybox-${randomUUID()}`);
  try {
    await build(source, temporary);
    await rename(temporary, join(directory, 'lazybox'));
  } finally {
    await rm(temporary, { force: true });
  }
  return directory;
}
// What the CLI is built from: the Runner module's Go files (tests aside) and
// its go.mod/go.sum. Codefly rebuilds the Runner when they change.
export function runnerSourceFile(path) {
  return (path.endsWith('.go') && !path.endsWith('_test.go')) || /(^|\/)go\.(mod|sum)$/.test(path);
}
export async function runnerSourceFingerprint(source) {
  const code = join(source, 'services/runner/code'), hash = createHash('sha256');
  const walk = async path => {
    for (const entry of (await readdir(path, { withFileTypes: true })).sort((a, b) => a.name < b.name ? -1 : 1)) {
      if (entry.name.startsWith('.') || entry.name === 'testdata' || entry.name === 'node_modules') continue;
      const full = join(path, entry.name), rel = relative(code, full);
      if (entry.isDirectory()) await walk(full);
      else if (entry.isFile() && runnerSourceFile(rel)) {
        try { const stat = await lstat(full); hash.update(JSON.stringify([rel, stat.size, stat.mtimeMs])); } catch (error) { if (error.code !== 'ENOENT') throw error; }
      }
    }
  };
  await walk(code); return hash.digest('hex');
}
// Dev builds the CLI at launch, and Codefly rebuilds and restarts the Runner
// on every Go change: rebuild the CLI with it, or agents run a CLI older than
// their Runner. The source is polled (directory fs.watch is unreliable on
// macOS, ui-watch.mjs); a change is built once it has settled for debounce
// ms. A failed build keeps the previous CLI and is said; it never stops Dev.
export function watchCLI({ source, directory, since, build = goBuildCLI, interval = 1000, debounce = 1500, log = console.log }) {
  let last = since, changedAt = 0, pending = false, stopped = false, timer, current = Promise.resolve();
  const tick = async () => {
    try {
      const now = await runnerSourceFingerprint(source);
      if (last === undefined) last = now;
      else if (now !== last) { last = now; changedAt = Date.now(); pending = true; }
      if (pending && !stopped && Date.now() - changedAt >= debounce) {
        pending = false;
        await buildCLI(source, directory, build);
        log('Rebuilt the lazybox CLI agents run, from the Runner source that changed.');
      }
    } catch (error) {
      log(`The lazybox CLI agents run was not rebuilt; the previous one stays: ${error.message}`);
    }
  };
  const loop = () => { if (!stopped) timer = setTimeout(() => { current = tick().finally(loop); }, interval); };
  loop();
  return { async close() { stopped = true; clearTimeout(timer); await current; } };
}
/** The Tauri configuration a Working (or Dev) build merges over tauri.conf.json. */
export function workingTauriConfig(paths) {
  return { identifier: paths.identifier, productName: paths.productName, bundle: { macOS: { signingIdentity: '-' } } };
}
async function buildDesktop(source, paths, target) {
  await run('npm', ['run', 'build:ui', '-w', '@lazybox/desktop'], source);
  // Signed ad hoc as a whole bundle, as a release build is (scripts/release/build.mjs): macOS grants
  // notifications to a bundle's signed identity; a linker-signed executable alone has none to grant.
  await run(join(source, 'node_modules/.bin/tauri'), ['build', '--debug', '--bundles', 'app', '--config', JSON.stringify(workingTauriConfig(paths))], join(source, 'apps/desktop'), { ...buildEnv, CARGO_TARGET_DIR: target });
  return join(target, 'debug/bundle/macos', paths.productName + '.app');
}
async function saveJSON(path, value) {
  await mkdir(dirname(path), { recursive: true }); const temp = path + '.' + randomUUID();
  await writeFile(temp, JSON.stringify(value, null, 2), { mode: 0o600, flag: 'wx' });
  await rename(temp, path);
}

async function enrolledProfiles(state) {
  try {
    const path = join(state, 'accounts', 'profiles.json');
    const info = await lstat(path);
    if (!info.isFile() || info.size > 1 << 20) throw new Error('Invalid managed subscription registry');
    const profiles = JSON.parse(await readFile(path, 'utf8'));
    if (!Array.isArray(profiles) || profiles.some(p => !p.id || !['claude', 'codex'].includes(p.provider) || !isAbsolute(p.home || ''))) throw new Error('Invalid managed subscription registry');
    return profiles;
  } catch (error) { if (error.code === 'ENOENT') return []; throw error; }
}

export async function sharedSubscriptionState(environmentRoot) {
  let value;
  try { value = JSON.parse(await readFile(join(environmentRoot, 'subscriptions.json'), 'utf8')); }
  catch (error) { if (error.code === 'ENOENT') return undefined; throw error; }
  if (value.version !== 1 || !isAbsolute(value.state || '')) throw new Error('Invalid shared subscription store selection');
  return realpath(value.state);
}

export async function checkSubscriptionSelection(environmentRoot, state) {
  for (const channel of ['dev', 'working']) {
    const local = environmentPaths(environmentRoot, channel).state;
    if ((await enrolledProfiles(local)).length && await realpath(local) !== state) {
      throw new Error(`${channel} already has private subscriptions; merge them explicitly before selecting a shared store`);
    }
  }
}

// Select existing managed storage without copying credentials or relocating
// provider homes. Native login storage can be tied to its exact directory.
export async function shareSubscriptions(environmentRoot, state) {
  if (!isAbsolute(state || '')) throw new Error('Supply an absolute existing subscription state directory');
  const canonical = await realpath(state);
  const profiles = await enrolledProfiles(canonical);
  if (!profiles.length) throw new Error('The selected state contains no managed subscriptions');
  const unlock = await acquireLock(join(environmentRoot, 'subscriptions.lock'));
  try {
    const previous = await sharedSubscriptionState(environmentRoot);
    if (previous && previous !== canonical) throw new Error('A different shared subscription store is already selected');
    await checkSubscriptionSelection(environmentRoot, canonical);
    await saveJSON(join(environmentRoot, 'subscriptions.json'), { version: 1, state: canonical });
    console.log(`Working and Dev will use the same ${profiles.length} saved subscriptions on their next launch. Credentials were not copied or moved.`);
  } finally { await unlock(); }
}
export async function acquireLock(path) {
  await mkdir(dirname(path), { recursive: true });
  try { await mkdir(path); }
  catch (error) {
    if (error.code !== 'EEXIST') throw error;
    let pid;
    try { pid = JSON.parse(await readFile(join(path, 'owner.json'), 'utf8')).pid; }
    catch { throw new Error(`Environment lock is incomplete; inspect ${path}`); }
    if (!Number.isSafeInteger(pid) || pid <= 0) throw new Error('Invalid environment owner');
    const running = 'This environment is already running or building. Stop its launcher before updating it.';
    try { process.kill(pid, 0); throw new Error(running); }
    catch (error) { if (error.code !== 'ESRCH') throw error; }
    // Its owner is gone. It is taken over by the one contender that wins the
    // right to (directory-lock.mjs); "remove, then mkdir" let two launchers
    // both take it. Relocation takes this lock the same way.
    const aside = await setAsideStaleLock(path, async lock => {
      try { process.kill(JSON.parse(await readFile(join(lock, 'owner.json'), 'utf8')).pid, 0); return false; }
      catch (error) { return error.code === 'ESRCH'; }
    });
    if (aside === undefined) throw new Error(running);
    try { await mkdir(path); }
    catch (error) { if (error.code === 'EEXIST') throw new Error(running); throw error; }
    if (aside) await rm(aside, { recursive: true, force: true });
  }
  await writeFile(join(path, 'owner.json'), JSON.stringify({ pid: process.pid }), { flag: 'wx', mode: 0o600 });
  return () => rm(path, { recursive: true });
}
async function stage(environmentRoot, revision) {
  const unlock = await acquireLock(join(environmentRoot, 'stage.lock'));
  try {
    await sweepFailedCandidates(environmentRoot);
    return await stageCandidate(environmentRoot, revision);
  } finally { await unlock(); }
}
async function stageCandidate(environmentRoot, revision) {
  const id = new Date().toISOString().replaceAll(/[:.]/g, '-') + '-' + randomUUID().slice(0, 8);
  const destination = releasePath(environmentRoot, id), source = join(destination, 'source');
  await mkdir(destination, { recursive: true });
  console.log(`Staging ${id}; current working installation is unchanged.`);
  try { return await buildCandidate(environmentRoot, revision, id, destination, source); }
  catch (error) {
    // Why the stage failed is what the person needs; a cleanup that also fails is only logged.
    await pruneFailedCandidate(destination).catch(cleanup => console.error(`Could not remove the failed candidate's files: ${cleanup.message}`));
    throw error;
  }
}

/**
 * Before a stage (under its lock): what earlier stages left that can never be
 * promoted. A candidate without release.json failed or was interrupted (a
 * Ctrl-C skips its own cleanup); the pinned release and the one before it
 * are never touched.
 */
export async function sweepFailedCandidates(environmentRoot) {
  const releases = join(environmentRoot, 'releases');
  let pinned = {};
  try { pinned = JSON.parse(await readFile(join(environmentRoot, 'working', 'current.json'), 'utf8')); } catch (error) { if (error.code !== 'ENOENT') throw error; }
  let entries = [];
  try { entries = await readdir(releases); } catch (error) { if (error.code === 'ENOENT') return; throw error; }
  for (const id of entries) {
    if (id === pinned.id || id === pinned.previous) continue;
    const directory = join(releases, id);
    try { await lstat(join(directory, 'release.json')); continue; } catch (error) { if (error.code !== 'ENOENT') throw error; }
    if ((await lstat(directory)).isDirectory()) await pruneFailedCandidate(directory);
  }
}

/**
 * A failed candidate keeps only its diagnostic gates.json (ENVIRONMENTS.md):
 * its source, dependencies and app are gigabytes no promotion can use, and a
 * day of failed stages filled the disk.
 */
export async function pruneFailedCandidate(destination) {
  for (const entry of await readdir(destination)) if (entry !== 'gates.json') await rm(join(destination, entry), { recursive: true, force: true });
}

async function buildCandidate(environmentRoot, revision, id, destination, source) {
  const snippetAdapter = await buildSnippetAdapter(root, join(environmentRoot, 'build', 'working-snippets'));
  await copySource(root, source);
  await mkdir(join(source,'resources'),{recursive:true});
  await cp(snippetAdapter,join(source,'resources','lazybox-snippets'));
  await buildCLI(source, join(source, 'resources', 'bin'));
  await freezeRunnerReload(source);
  const before = await digestTree(source);
  await run('npm', ['ci', '--ignore-scripts', '--no-audit', '--no-fund'], source);
  await run('make', ['build-worker', 'browser'], source);
  const app = await buildDesktop(source, environmentPaths(environmentRoot, 'working'), join(environmentRoot, 'build', 'working'));
  // The phone app the Runner's device gateway serves (REMOTE.md).
  await run('npm', ['run', 'build:web'], source);
  await cp(app, join(destination, 'Lazybox.app'), { recursive: true, force: false, errorOnExist: true });
  const after = await digestTree(source);
  // The snapshot is removed with the failed candidate: say where to look instead.
  if (before !== after) throw new Error('Validation modified the source snapshot (generated files are not current): run make check-generated in your repository, commit what it regenerates, and stage again');
  await saveJSON(join(destination, 'release.json'), { version: 4, id, revision, builtDigest: await builtOutputsDigest(source), sourceDigest: after, appDigest: await digestTree(join(destination, 'Lazybox.app'), () => true), workerDigest: await digestTree(join(source, 'workers/claude-sdk/dist'), () => true), builtAt: new Date().toISOString() });
  console.log(`Candidate ready: ${id}\nPromote explicitly with: make promote RELEASE=${id}`);
  return id;
}
// What a candidate builds and Working then runs or serves, besides the Claude
// worker: the lazybox command agents run, the agent browser worker and the
// phone app. Source hashes skip every bin and dist directory, so they are
// hashed here, by name: a missing one changes the digest too.
export const BUILT_OUTPUTS = ['resources/bin', 'workers/browser/dist', 'apps/web/dist'];
export async function builtOutputsDigest(source) {
  const digests = [];
  for (const path of BUILT_OUTPUTS) {
    let digest = 'missing';
    try { digest = await digestTree(join(source, path), () => true); } catch (error) { if (error.code !== 'ENOENT') throw error; }
    digests.push([path, digest]);
  }
  return createHash('sha256').update(JSON.stringify(digests)).digest('hex');
}
// Promotion and both launch paths share artifact validation. A mutable compiled
// worker is execution code too, even though dist is excluded from source hashes.
export const RELEASE_FORMATS = [1, 2, 3, 4];
export async function readValidatedRelease(environmentRoot, id) {
  const directory = releasePath(environmentRoot, id);
  const source = join(directory, 'source'), app = join(directory, 'Lazybox.app');
  const metadata = JSON.parse(await readFile(join(directory, 'release.json'), 'utf8'));
  // A release staged by a newer checkout is intact, not damaged: say which
  // launcher cannot read it, rather than asking for a stage that changes nothing.
  if (!RELEASE_FORMATS.includes(metadata.version)) throw new Error(`Release ${id} uses release format ${metadata.version}, and this launcher (${root}) reads formats ${RELEASE_FORMATS[0]} to ${RELEASE_FORMATS.at(-1)}. Launch it from the checkout that staged it, or update this checkout.`);
  if (metadata.id !== id || await digestTree(source) !== metadata.sourceDigest || await digestTree(app, () => true) !== metadata.appDigest) throw new Error('Release is incomplete or changed after validation; stage again');
  if (metadata.version === 2) {
    validateReleaseReceipt(metadata.gateReceipt, await loadGateCatalog(source), metadata.sourceDigest);
  }
  if (metadata.version >= 2) {
    if (metadata.workerDigest !== await digestTree(join(source, 'workers/claude-sdk/dist'), () => true)) throw new Error('Compiled worker changed after validation; stage again');
  }
  // Version 4 added the other built outputs; an older pinned release still launches.
  if (metadata.version >= 4) {
    if (metadata.builtDigest !== await builtOutputsDigest(source)) throw new Error('The built lazybox command, browser worker or phone app changed after validation; stage again');
  }
  return { metadata, source, app };
}
// Every staged release holds a Lazybox.app with Working's bundle identifier.
// macOS (LaunchServices) remembers each one it has seen and opens whichever it
// prefers when something opens the app by identifier: a notification, a link,
// the Dock. That opened an old release beside the current one. Only the pinned
// No release's own app stays registered, only the one path Working runs from
// (workingAppPath): whoever changes the pin of a real environment (make
// promote, a managed update and its rollback) or launches Working calls this.
const LSREGISTER = '/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister';
const lsregister = args => new Promise((done, fail) => execFile(LSREGISTER, args, error => error ? fail(error) : done()));
export async function unregisterWorkingApp(paths) {
  // LaunchServices can discover the temporary app when it opens. Forget
  // only that copy, before removing it from disk.
  await lsregister(['-u', workingAppPath(paths)]).catch(() => {});
}
export async function registerOnlyCurrentApp(environmentRoot, id, register = lsregister) {
  try { await registerApps(environmentRoot, id, register); }
  catch (error) { console.error(`Could not update the Lazybox app registered with macOS: ${error.message}`); }
}
async function registerApps(environmentRoot, id, register) {
  const releases = join(environmentRoot, 'releases');
  for (const entry of (await readdir(releases, { withFileTypes: true })).sort((a, b) => a.name < b.name ? -1 : 1)) {
    if (!entry.isDirectory()) continue;
    const app = join(releases, entry.name, 'Lazybox.app');
    try { await lstat(app); } catch (error) { if (error.code === 'ENOENT') continue; throw error; }
    // Unregistering an app macOS never saw fails; that is the wanted state.
    await register(['-u', app]).catch(() => {});
  }
  // Working runs from one path (workingAppPath); it is there once Working has been launched.
  const installed = workingAppPath(environmentPaths(environmentRoot, 'working'));
  try { await lstat(installed); } catch (error) { if (error.code === 'ENOENT') return; throw error; }
  await register(['-f', installed]);
}
export async function promote(environmentRoot, id) {
  const { metadata } = await readValidatedRelease(environmentRoot, id);
  if (metadata.version === 1) throw new Error('Release uses legacy validation; stage again');
  if (metadata.version === 2) validateReleaseReceipt(metadata.gateReceipt, await loadGateCatalog(root), metadata.sourceDigest);
  const currentPath = join(environmentRoot, 'working', 'current.json');
  let previous; try { previous = JSON.parse(await readFile(currentPath, 'utf8')).id; } catch (error) { if (error.code !== 'ENOENT') throw error; }
  await saveJSON(currentPath, { id, previous, promotedAt: new Date().toISOString() });
  console.log(`Working release pinned to ${id}. No processes, credentials, or databases were changed. Restart working explicitly to adopt it.`);
}
// The Runner's restart contract (services/runner/code/internal/restart): before
// it exits for a restart the person asked for in the app, it records a request
// here. Its presence after an exit, and only then, means "start it again".
export function restartRequestPath(paths) { return join(paths.directory, 'restart-request.json'); }
export async function takeRestartRequest(path) {
  let data;
  try { data = await readFile(path, 'utf8'); }
  catch (error) { if (error.code === 'ENOENT') return false; throw error; }
  await rm(path, { force: true });
  try { return JSON.parse(data).version === 1; } catch { return false; }
}
// Keep one Runner serving for the life of the environment. start() launches a
// Runner and resolves once it serves ({ finished }), or undefined when the
// environment is stopping. A requested restart starts the next Runner without
// touching the desktop or watchers; any other exit ends the environment as
// before: a failure throws, a clean exit returns.
export async function superviseRunner({ start, restartRequest, signal, onReady = () => {}, log = console.log }) {
  for (let restarts = 0; ; restarts++) {
    // A request left by an earlier launch must never turn a later crash into a restart.
    await rm(restartRequest, { force: true });
    if (signal?.aborted) return;
    const run = await start();
    if (!run) return;
    if (restarts === 0) await onReady(); else log('Runner restarted. Agents, commands and terminals were re-attached.');
    // Cleanup owns the child deadline. A stop must reach it even when
    // the child never settles. Release the listener on each normal restart.
    if (signal?.aborted) return;
    let wake;
    const stopped = new Promise(resolve => { wake = () => resolve(); });
    signal?.addEventListener('abort', wake);
    let result;
    try { result = await Promise.race([run.finished, stopped]); }
    finally { signal?.removeEventListener('abort', wake); }
    if (signal?.aborted) return;
    if (await takeRestartRequest(restartRequest)) {
      log('Restart requested from the app: starting the Runner again. Agents, commands and terminals keep running.');
      continue;
    }
    if (result.code !== 0) throw result.failure || new Error(`Runner exited (${result.signal || result.code})`);
    return;
  }
}
// A stop request is addressed to one generation of this exact launch lock.
export async function listenForDevStop(lock, receipt, stop) {
  const nonce = randomUUID(), request = join(lock, 'stop-' + nonce);
  let closed = false, checking = false, lastError = '', timer;
  const close = () => { closed = true; clearInterval(timer); };
  // The request is durable; filesystem notifications may be coalesced or lost.
  // Check the exact generation's file, never another launcher's request.
  const check = async () => {
    if (closed || checking) return;
    checking = true;
    try {
      await lstat(request);
      if (!closed) { close(); stop(); }
    } catch (error) {
      if (error.code !== 'ENOENT' && error.message !== lastError) {
        lastError = error.message;
        console.error(`Could not check Dev stop request: ${error.message}`);
      }
    } finally { checking = false; }
  };
  await saveJSON(join(lock, 'control.json'), { ...receipt, nonce });
  timer = setInterval(check, 100);
  timer.unref();
  return { close };
}

/** How long a built desktop app may take to show a themed page; Dev's limit also covers compiling it. */
export const DESKTOP_WINDOW_LIMIT_MS = 5 * 60_000, DESKTOP_BUILD_LIMIT_MS = 30 * 60_000;
// The receipt is written when a page of the app has rendered with its theme
// (apps/desktop/src/ready.tsx), not when the process starts: an app that opens
// a blank or unstyled window never reports, and the launch fails at the limit.
export async function waitForDesktop(receipt, desktop, stopping, limitMs = DESKTOP_BUILD_LIMIT_MS, expected = 'ready') {
  const deadline = Date.now() + limitMs;
  while (!stopping() && desktop.pid && desktop.exitCode === null && !desktop.signalCode && Date.now() < deadline) {
    try { if (await readFile(receipt, 'utf8') === expected) return; }
    catch (error) { if (error.code !== 'ENOENT') throw error; }
    await new Promise(resolve => setTimeout(resolve, 250));
  }
  if (!stopping() && desktop.pid && desktop.exitCode === null && !desktop.signalCode) throw new Error(`Desktop opened no readable window within ${Math.round(limitMs / 1000)} s: no page rendered with its theme`);
  throw new Error('Desktop did not finish starting');
}

// One place for Working's app, whatever release it is.
//
// Each release holds its own Lazybox.app, and the desktop used to run from
// there. macOS knows an app by its path: after an update the old release's
// app had exited but kept its Dock tile (macOS keeps the tile of an app whose
// launcher's other processes, the agents, still run), and a click on that
// tile started the old release again, beside the new one. Run from one path,
// an update replaces the app where the Dock already has it: one tile, and a
// click on it brings the running app forward.
export function workingAppPath(paths) { return join(paths.directory, 'app', 'Lazybox.app'); }
// Puts the release's app at that path and returns it. Already there (same
// content): nothing is written. Otherwise the copy is checked against the
// release's digest and swapped in by renames, so the path never holds half an app.
export async function installWorkingApp(paths, releaseApp, appDigest) {
  const target = workingAppPath(paths), parent = dirname(target);
  const wanted = appDigest || await digestTree(releaseApp, () => true);
  try { if (await digestTree(target, () => true) === wanted) return target; }
  catch (error) { if (error.code !== 'ENOENT') throw error; }
  await mkdir(parent, { recursive: true, mode: 0o700 });
  const staged = join(parent, `.staged-${randomUUID()}.app`);
  try {
    await cp(releaseApp, staged, { recursive: true, force: false, errorOnExist: true, preserveTimestamps: true });
    if (await digestTree(staged, () => true) !== wanted) throw new Error('The Working app changed while it was being installed; stage again');
    const replaced = join(parent, `.replaced-${randomUUID()}.app`);
    let old = true;
    try { await rename(target, replaced); } catch (error) { if (error.code !== 'ENOENT') throw error; old = false; }
    await rename(staged, target);
    if (old) await rm(replaced, { recursive: true, force: true }).catch(() => {});
  } finally { await rm(staged, { recursive: true, force: true }).catch(() => {}); }
  return target;
}
// A Dev desktop can outlive the launcher that opened it: the launcher was
// killed, or the window was reopened by hand. The next launch then starts a
// second one, which hands its arguments to the first and exits; the first
// refuses another Runner's endpoint, and the launch fails with "Desktop did
// not finish starting". A launch first closes the Dev desktops still open on
// this environment's endpoint: this build tree's binary, that exact endpoint,
// nothing else.
export function leftoverDevDesktops(processList, environmentRoot, paths) {
  const command = `${join(environmentRoot, 'build', 'dev', 'debug', 'lazybox-v2-desktop')} --endpoint ${paths.endpoint}`;
  const preparedPrefix = join(paths.directory, 'builds') + '/';
  const preparedSuffix = `/source/${paths.productName}.app/Contents/MacOS/lazybox-v2-desktop --endpoint ${paths.endpoint}`;
  const pids = [];
  for (const line of processList.split('\n')) {
    const match = /^\s*(\d+)\s+(.+)$/.exec(line);
    if (!match) continue;
    const launched = match[2].trim();
    const prepared = launched.startsWith(preparedPrefix) && launched.endsWith(preparedSuffix)
      && /^build-source-[A-Za-z0-9]+$/.test(launched.slice(preparedPrefix.length, -preparedSuffix.length));
    if (launched === command || prepared) pids.push(Number(match[1]));
  }
  return pids;
}
/** How long a Runner asked to stop may take before it is ended. */
export const RUNNER_STOP_LIMIT_MS = 20_000;
/** The processes holding `file` open (the Runner's state lock is held by the Runner alone). */
export async function lockHolders(file) {
  return new Promise(resolve => execFile('lsof', ['-t', '--', file], (error, stdout) => {
    // lsof exits 1 when nobody holds the file.
    resolve(String(stdout || '').split('\n').map(Number).filter(pid => Number.isSafeInteger(pid) && pid > 0 && pid !== process.pid));
  }));
}
/**
 * Asks the Runner to stop (SIGINT) and waits for it, at most `limitMs`; past
 * that it is ended, so a Runner stuck in its shutdown never keeps the launch
 * lock (and an update) waiting. `runner` is what the launcher spawned: the
 * Runner itself, or `codefly run`, which starts the Runner in a process group
 * of its own. So the Runner is also found by what it holds, its state lock
 * (`lockFile`, state/runner.lock), and ended if it outlives the launcher's
 * child. Agents, their commands and terminals live in session hosts, each in
 * a session of its own and never holding that lock: they keep running.
 */
export async function stopRunner(runner, finished, { limitMs = RUNNER_STOP_LIMIT_MS, lockFile, holders = lockHolders, log = message => console.error(message) } = {}) {
  if (!runner?.pid || !finished) return finished;
  const deadline = Date.now() + limitMs;
  if (runner.exitCode === null && !runner.signalCode) {
    try { runner.kill('SIGINT'); } catch { /* already gone */ }
  }
  let timer;
  const late = new Promise(resolve => { timer = setTimeout(() => resolve(true), limitMs); });
  const stuck = await Promise.race([finished.then(() => false), late]);
  clearTimeout(timer);
  if (stuck) {
    log(`The Runner (pid ${runner.pid}) did not stop within ${Math.round(limitMs / 1000)} s; ending it. Agents, commands and terminals keep running in their session hosts.`);
    try { process.kill(-runner.pid, 'SIGKILL'); }
    catch (error) { if (error.code !== 'ESRCH') throw error; }
  }
  const result = await finished;
  if (!lockFile) return result;
  // The launcher's child is gone; a Runner it started elsewhere may not be.
  let left = await holders(lockFile);
  while (left.length && Date.now() < deadline) {
    await new Promise(resolve => setTimeout(resolve, 100));
    left = await holders(lockFile);
  }
  if (left.length) {
    log(`A Runner (pid ${left.join(', ')}) still holds ${lockFile} after stopping; ending it. Agents, commands and terminals keep running in their session hosts.`);
    for (const pid of left) {
      try { process.kill(pid, 'SIGKILL'); }
      catch (error) { if (error.code !== 'ESRCH') throw error; }
    }
    for (const end = Date.now() + 5000; left.length && Date.now() < end;) {
      await new Promise(resolve => setTimeout(resolve, 100));
      left = await holders(lockFile);
    }
    if (left.length) throw new Error(`A Runner (pid ${left.join(', ')}) still holds ${lockFile}`);
  }
  return result;
}
/** Asks each process to stop and waits until all are gone; throws naming those still running after `limitMs`. */
export async function stopProcesses(pids, limitMs = 10_000) {
  const left = new Set();
  for (const pid of pids) {
    try { process.kill(pid, 'SIGTERM'); left.add(pid); }
    catch (error) { if (error.code !== 'ESRCH') throw error; }
  }
  for (const deadline = Date.now() + limitMs; left.size && Date.now() < deadline;) {
    await new Promise(resolve => setTimeout(resolve, 100));
    for (const pid of left) {
      try { process.kill(pid, 0); }
      catch (error) { if (error.code !== 'ESRCH') throw error; left.delete(pid); }
    }
  }
  if (left.size) throw new Error(`An earlier desktop is still open (pid ${[...left].join(', ')}); quit it and launch again`);
}
async function closeLeftoverDevDesktops(environmentRoot, paths) {
  const stdout = await new Promise((done, fail) => execFile('ps', ['-Aww', '-o', 'pid=', '-o', 'command='], { maxBuffer: 16 * 1024 * 1024 }, (error, out) => error ? fail(error) : done(out)));
  const pids = leftoverDevDesktops(stdout, environmentRoot, paths).filter(pid => pid !== Number(process.env.LAZYBOX_HANDOFF_DESKTOP_PID));
  if (pids.length) console.log(`Closing ${pids.length === 1 ? 'a Dev window' : `${pids.length} Dev windows`} left open by an earlier launch.`);
  await stopProcesses(pids);
}
export function startWorkingDesktop(app, endpoint, env, readyFile) {
  return spawnProcessGroup(join(app, 'Contents/MacOS/lazybox-v2-desktop'), ['--endpoint', endpoint], {
    env: { ...env, ...(readyFile && { LAZYBOX_DEV_DESKTOP_READY: readyFile }) }, stdio: 'inherit',
  });
}

async function prepareDev(environmentRoot) {
  const paths = environmentPaths(environmentRoot, 'dev');
  const cache = join(environmentRoot, 'build', 'dev-validation');
  const bin = join(root, 'resources', 'bin');
  await buildCLI(root, bin);
  await goBuildRunner(root, join(bin, 'lazybox-runner'));
  const snippet = await buildSnippetAdapter(root, join(cache, 'snippet-adapter'));
  await cp(snippet, join(root, 'resources', 'lazybox-snippets'));
  const lock = createHash('sha256').update(await readFile(join(root, 'package-lock.json'))).digest('hex');
  await run('npm', ['ci', '--ignore-scripts', '--no-audit', '--no-fund', '--prefer-offline', '--cache', join(cache, 'npm', lock)], root);
  await run('make', ['build-worker', 'build-web'], root);
  const app = await buildDesktop(root, paths, join(cache, 'desktop'));
  await cp(app, join(root, paths.productName + '.app'), { recursive: true, errorOnExist: true, force: false });
}

async function launch(environmentRoot, channel, { validate = false, prepared = false, from = 'environment' } = {}) {
  const paths = environmentPaths(environmentRoot, channel);
  if (!validate) await refuseEmptyBesideData(channel, paths, from);
  const isolated = validate || channel === 'working' && process.env.LAZYBOX_DESKTOP_VALIDATION === '1';
  const unlock = await acquireLock(paths.lock);
  let control, runner, desktop, worker, ui, cliWatch, finished;
  const shutdown = new AbortController();
  const { signal } = shutdown;
  let validated = false;
  let failure;
  const stop = () => shutdown.abort();
  process.on('SIGINT', stop); process.on('SIGTERM', stop);
  try {
    if (paths.state !== environmentPaths(environmentRoot, channel).state) throw new Error('Data assignment changed during launch. Start again.');
    const subscriptionState = await sharedSubscriptionState(environmentRoot);
    if (subscriptionState) await checkSubscriptionSelection(environmentRoot, subscriptionState);
    let source = root, app, snippetAdapter, cliDir;
    if (channel === 'working') {
      const { serviceStatus } = await import('./runner-service.mjs');
      if ((await serviceStatus(environmentRoot)).installed) throw new Error('Working is managed by Codefly. Use make working-client to attach, or runner-service-stop/uninstall before using the terminal launcher.');
      let id; try { ({ id } = JSON.parse(await readFile(join(paths.directory, 'current.json'), 'utf8'))); }
      catch { throw new Error('No working release is pinned. Run make stage, then make promote RELEASE=<id>.'); }
      let releaseApp, metadata;
      ({ source, app: releaseApp, metadata } = await readValidatedRelease(environmentRoot, id));
      app = await installWorkingApp(paths, releaseApp, metadata.appDigest);
      if (!isolated) await registerOnlyCurrentApp(environmentRoot, id);
      snippetAdapter=join(source,'resources','lazybox-snippets');
      cliDir=join(source,'resources','bin');
    } else if (prepared) {
      app = join(source, paths.productName + '.app');
      snippetAdapter = join(source, 'resources', 'lazybox-snippets');
      cliDir = join(source, 'resources', 'bin');
    } else {
      snippetAdapter=await buildSnippetAdapter(source);
      const cliSource = await runnerSourceFingerprint(source);
      cliDir=await buildCLI(source, join(paths.directory, 'bin'));
      cliWatch = watchCLI({ source, directory: cliDir, since: cliSource });
      await run('make', ['deps', 'build-worker', 'build-web'], source);
      ui = await startDesktopDevServer(source);
      worker = spawn(join(source, 'node_modules/.bin/tsc'), ['-p', 'workers/claude-sdk', '--watch', '--preserveWatchOutput', '--excludeDirectories', (await workerWatchExclusions(source)).join(',')], { cwd: source, env: buildEnv, stdio: 'inherit', detached: true });
      worker.on('error', error => { console.error(`Worker watcher failed: ${error.message}`); stop(); });
    }
    await mkdir(paths.state, { recursive: true });
    try { await writeFile(paths.config, JSON.stringify({ profiles: [] }, null, 2), { flag: 'wx', mode: 0o600 }); } catch (error) { if (error.code !== 'EEXIST') throw error; }
    // Both roots are resolved from the selected environment. Codefly allocates
    // independent ports; neither channel borrows another channel's endpoint.
    const restartRequest = restartRequestPath(paths);
    const options = { paths, source, snippetAdapter, snippetDirectory: source, subscriptionState, cliDir, restartRequest, actionsFile: validate ? join(paths.directory, 'actions.yaml') : userActionsFile() };
    const runnerEnv = runnerLaunchEnvironment({ ...buildEnv });
    const command = prepared ? join(cliDir, 'lazybox-runner') : await (await import('./runner-service.mjs')).findCodefly(runnerEnv);
    const args = prepared ? ['serve', '--supervised', '--restart-request', restartRequest] : runnerArguments(options);
    if (prepared) {
      delete runnerEnv.LAZYBOX_V2_SUBSCRIPTION_STATE;
      Object.assign(runnerEnv, runnerSettings(options));
    } else await prebuildRunner(source);
    if (signal.aborted) throw new Error('Environment launch interrupted');
    // One Runner process: spawn it and wait until its new endpoint answers Info.
    const start = async () => {
      let previousToken = ''; try { previousToken = JSON.parse(await readFile(paths.endpoint, 'utf8')).token; } catch { /* first launch */ }
      runner = spawnProcessGroup(command, args, { cwd: source, env: runnerEnv, stdio: 'inherit' });
      let exited = false, failure;
      finished = new Promise(resolve => {
        runner.once('exit', (code, signal) => { exited = true; resolve({ code, signal, failure }); });
        runner.once('error', error => { failure = error; exited = true; resolve({ code: 1, failure }); });
      });
      // The limit is for starting: the Runner was compiled before this (prebuildRunner).
      const deadline = Date.now() + 180_000;
      let ready = false;
      while (Date.now() < deadline && !exited && !signal.aborted) {
        try {
          const endpoint = JSON.parse(await readFile(paths.endpoint, 'utf8'));
          if (endpoint.token !== previousToken) {
            const response = await fetch(endpoint.url + '/lazybox.bench.v1.RunnerService/Info', { method: 'POST', headers: { Authorization: `Bearer ${endpoint.token}`, 'Content-Type': 'application/json', 'Connect-Protocol-Version': '1' }, body: '{}', signal: AbortSignal.timeout(1000) });
            if (response.ok) {
              const info = await response.json();
              if (subscriptionState && !info.sharedSubscriptions) { failure = new Error('This release does not support the selected shared subscription store. Stage and promote an updated release.'); break; }
              ready = true; break;
            }
          }
        } catch { /* startup is not yet ready */ }
        await new Promise(resolve => setTimeout(resolve, 300));
      }
      if (signal.aborted) return undefined;
      if (!ready) {
        const result = exited && await finished;
        throw failure || new Error(result ? `Runner exited before readiness (${result.signal || result.code})` : 'Runner did not become ready; inspect its startup output');
      }
      return { finished };
    };
    // The desktop and watchers start once and outlive any requested restart.
    const onReady = async () => {
      // `lazybox` in any terminal finds this Runner (lazybox runners / --runner).
      if (!isolated) registerRunner(channel, paths).catch(error => console.error(`The lazybox CLI will not find this Runner by name: ${error.message}`));
      const desktopReceipt = channel === 'dev' && (prepared || process.env.LAZYBOX_BUILD_REQUEST)
        ? join(paths.lock, 'desktop-' + randomUUID()) : undefined;
      if (channel === 'dev' && !validate) await closeLeftoverDevDesktops(environmentRoot, paths);
      desktop = channel === 'dev' && !prepared
        ? spawn(join(source, 'node_modules/.bin/tauri'), ['dev', '--config', JSON.stringify(desktopDevConfig(paths, ui.url, ui.nonce)), '--', '--', '--endpoint', paths.endpoint], { cwd: join(source, 'apps/desktop'), env: { ...buildEnv, ...(desktopReceipt && { LAZYBOX_DEV_DESKTOP_READY: desktopReceipt }), CARGO_TARGET_DIR: join(environmentRoot, 'build', 'dev') }, stdio: 'inherit', detached: true })
        : startWorkingDesktop(app, paths.endpoint, { ...buildEnv, ...(validate && { LAZYBOX_DESKTOP_VALIDATION: '1' }), ...(prepared && { LAZYBOX_REQUIRE_WORKSPACE_READY: '1' }) }, desktopReceipt || process.env.LAZYBOX_WORKING_DESKTOP_READY);
      // Once the Working app exits there is no client left to close. Avoid
      // retaining a PID that could be reused before the launcher stops.
      if (channel === 'working') desktop.once('exit', () => { desktop = undefined; });
      desktop.on('error', error => console.error(`Desktop launch failed: ${error.message}`));
      const readyFile = desktopReceipt || (channel === 'working' && process.env.LAZYBOX_WORKING_DESKTOP_READY);
      if (readyFile) await waitForDesktop(readyFile, desktop, () => signal.aborted || runner.exitCode !== null || runner.signalCode, prepared || channel === 'working' ? DESKTOP_WINDOW_LIMIT_MS : DESKTOP_BUILD_LIMIT_MS, prepared ? 'workspace-ready' : 'ready');
      if (validate) {
        validated = true;
        stop();
        return;
      }
      if (channel === 'dev') {
        control = await listenForDevStop(paths.lock, {
          request: process.env.LAZYBOX_BUILD_REQUEST,
          revision: process.env.LAZYBOX_BUILD_REVISION,
          source,
          prepared,
        }, stop);
      }
      console.log(`${paths.productName} is running. State: ${paths.state}\nClosing the desktop leaves this Runner alive. Ctrl+C here stops this environment's Runner; Restart Runner in the app starts it again here.`);
      if (ui) console.log(`Auto reload: Vite refreshes the UI (${ui.watchBackend} watcher), Tauri rebuilds Rust, Codefly rebuilds/restarts Go, and the lazybox CLI agents run is rebuilt with it. A Runner restart does not stop Dev agents or their managed commands: the restarted Runner re-attaches to their session hosts.`);
    };
    await superviseRunner({ start, restartRequest, signal, onReady });
    if (validate && !validated) throw new Error('Dev validation interrupted before desktop readiness');
  } catch (error) {
    failure = error;
  } finally {
    control?.close();
    const settled = await Promise.allSettled([
      stopRunner(runner, finished, { lockFile: join(paths.state, 'runner.lock') }), stopProcessGroup(desktop), stopProcessGroup(worker), cliWatch?.close(), ui?.server.close(),
    ]);
    process.removeListener('SIGINT', stop); process.removeListener('SIGTERM', stop);
    try { await unlock(); }
    catch (error) { settled.push({ status: 'rejected', reason: error }); }
    const errors = settled.filter(result => result.status === 'rejected').map(result => result.reason);
    if (errors.length) {
      const message = `Launcher cleanup failed: ${errors.map(error => error.message).join('. ')}`;
      throw new AggregateError(errors, failure ? `${failure.message}. ${message}` : message, { cause: failure });
    }
  }
  if (failure) throw failure;
  if (validate) console.log('Dev validation passed: the isolated Runner answered and the desktop rendered.');
}
async function main() {
  if (process.platform !== 'darwin') throw new Error('The channel launcher currently supports macOS');
  const { root: environmentRoot, from } = resolveEnvironments({ checkout: root });
  await mkdir(environmentRoot, { recursive: true });
  const canonical = await realpath(environmentRoot);
  validateEnvironmentRoot(root, canonical);
  const command = process.argv[2];
  if (['swap-data', 'restore-data'].includes(command)) {
    const { assignData } = await import('./assign-data.mjs');
    await assignData(canonical, command);
    console.log('Data assignment saved. Launch both channels from this checkout.');
  }
  if (command === 'stage') {
    const revision = process.env.LAZYBOX_BUILD_REVISION;
    const id = await stage(canonical, revision);
    process.send?.({ id, revision });
    return;
  }
  if (command === 'promote') { await promote(canonical, process.argv[3] || ''); return registerOnlyCurrentApp(canonical, process.argv[3]); }
  if (command === 'share-subscriptions') return shareSubscriptions(canonical, process.argv[3] || '');
  if (command === 'prepare-dev') return prepareDev(canonical);
  if (command === 'validate-prepared-dev') return launch(canonical, 'dev', { validate: true, prepared: true });
  if (command === 'prepared-dev') return launch(canonical, 'dev', { prepared: true, from });
  if (['dev', 'working'].includes(command)) return launch(canonical, command, { from });
  if (['status', 'swap-data', 'restore-data'].includes(command)) {
    // Every path, and where it came from (storage.mjs).
    const said = { default: 'default', 'storage.json': `from ${storageFile(process.env)}`, environment: 'from LAZYBOX_V2_ENVIRONMENTS' };
    console.log(`root: ${canonical} (${said[from]})`);
    for (const channel of ['working', 'dev']) { const paths = environmentPaths(canonical, channel); let release = channel === 'dev' ? 'current source' : 'not pinned'; if (channel === 'working') { try { release = JSON.parse(await readFile(join(paths.directory, 'current.json'), 'utf8')).id; } catch {} } console.log(`${channel}: ${release}\n  state: ${paths.state}\n  workspaces: ${paths.worktrees} (${said[paths.worktreesFrom]})\n  app: ${paths.identifier}`); } return;
  }
  throw new Error('Use environments.mjs dev|prepare-dev|validate-prepared-dev|prepared-dev|working|stage|promote <release>|share-subscriptions <state>|status');
}
if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) main().catch(error => { console.error(error.message); process.exitCode = 1; });
