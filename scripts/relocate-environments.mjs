// make relocate FROM=<old environment root> TO=<new environment root>
//
// Moves the folder that holds Dev's and Working's Runner state, workspaces and
// staged releases (ENVIRONMENTS.md, "Move the environments"). The Runner
// records absolute paths and refuses a path reached through a symlink, so a
// root moved by hand does not start. The move and every record are the
// Runner's: `lazybox relocate` (services/runner/code/internal/relocate) does
// them with the Runner's own types. This launcher checks what only it knows
// (where a root may be, the Codefly-managed Working service, the app macOS
// has registered) and says what to do next.
import { spawn, execFile } from 'node:child_process';
import { once } from 'node:events';
import { readFile, readdir, realpath } from 'node:fs/promises';
import { basename, dirname, isAbsolute, join, resolve, sep } from 'node:path';
import { fileURLToPath } from 'node:url';
import { validateEnvironmentRoot, registerOnlyCurrentApp } from './environments.mjs';
import { recordEnvironmentsMove, storageFile } from './storage.mjs';

const source = resolve(dirname(fileURLToPath(import.meta.url)), '..');

// The path as the Runner records it: the folder that holds it resolved (/var
// is /private/var on macOS), its own name kept, so a symlink at the path
// itself is still seen and refused by the relocation.
async function canonical(path, name) {
  if (!isAbsolute(path || '')) throw new Error(`${name} must be an absolute path. Usage: make relocate FROM=/old/environments TO=/new/environments`);
  const full = resolve(path);
  try { return join(await realpath(dirname(full)), basename(full)); }
  catch (error) { throw new Error(`${name}: the folder that holds ${full} is unavailable (${error.code || error.message})`); }
}

// The relocation itself, by the lazybox command built from this source.
async function goRelocate(from, to) {
  const env = { ...process.env, GOMAXPROCS: process.env.GOMAXPROCS || '1', GOFLAGS: process.env.GOFLAGS || '-trimpath -p=1' };
  const child = spawn('go', ['run', './cmd/lazybox', 'relocate', '--from', from, '--to', to], { cwd: join(source, 'services/runner/code'), env, stdio: 'inherit' });
  const [code, signal] = await once(child, 'exit');
  if (code !== 0) throw new Error(`lazybox relocate stopped (${signal || code}); its reason is above`);
}

async function managedService(environmentRoot) {
  const { serviceStatus } = await import('./runner-service.mjs');
  return serviceStatus(environmentRoot);
}

const LSREGISTER = '/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister';
const lsregister = args => new Promise((done, fail) => execFile(LSREGISTER, args, error => error ? fail(error) : done()));

// macOS remembers each Lazybox.app by path. Forget the ones at the old root
// and register the one path Working runs from where it now is, as a promotion does.
async function registerMovedApp(from, to, register) {
  let id;
  try { ({ id } = JSON.parse(await readFile(join(to, 'working', 'current.json'), 'utf8'))); }
  catch (error) { if (error.code === 'ENOENT') return false; throw error; }
  let releases = [];
  try { releases = await readdir(join(to, 'releases')); } catch (error) { if (error.code !== 'ENOENT') throw error; }
  // Unregistering an app macOS never saw fails; that is the wanted state.
  for (const release of releases) await register(['-u', join(from, 'releases', release, 'Lazybox.app')]).catch(() => {});
  // The one path Working runs from (environments.mjs), where it was.
  await register(['-u', join(from, 'working', 'app', 'Lazybox.app')]).catch(() => {});
  await registerOnlyCurrentApp(to, id, register);
  return true;
}

export async function relocate(fromArgument, toArgument, { run = goRelocate, serviceStatus = managedService, register = lsregister, platform = process.platform, checkout = source, log = console.log, env = process.env, record = recordEnvironmentsMove } = {}) {
  const from = await canonical(fromArgument, 'FROM'), to = await canonical(toArgument, 'TO');
  // This checkout would move while it runs the relocation.
  if (checkout === from || checkout.startsWith(from + sep)) throw new Error(`This checkout (${checkout}) is inside FROM and would move with it. Run make relocate from a checkout outside ${from}.`);
  // The same rule a launcher applies to its root: a release snapshot of this source must not include it.
  validateEnvironmentRoot(checkout, to);
  // A managed Working Runner is installed under a label and with paths made
  // from the root: after a move the service would start again at the old one.
  let service;
  try { service = await serviceStatus(from); }
  catch (error) { throw new Error(`Could not tell whether Working at ${from} is a Codefly-managed service, so nothing was changed: ${error.message}`); }
  if (service.installed) throw new Error(`Working at ${from} is a Codefly-managed service, installed with that path. Nothing was changed. Run make runner-service-uninstall, relocate, then make runner-service-install with LAZYBOX_V2_ENVIRONMENTS=${to}.`);
  await run(from, to);
  if (platform === 'darwin' && await registerMovedApp(from, to, register)) log('macOS now opens Lazybox from the new root.');
  const recorded = await record(from, to, { env, checkout });
  const selected = recorded
    ? `${storageFile(env)} now names it: every make command and checkout uses it.`
    : to === join(checkout, '.cache', 'environments')
      ? 'It is this checkout\'s default root: make dev and make working use it as before.'
      : `${storageFile(env)} names another root, so it was left alone: set LAZYBOX_V2_ENVIRONMENTS=${to} for every make command (dev, working, stage, promote).`;
  log(`The environments are at ${to}. ${selected}\nThe next launch of each environment records its new Runner endpoint for the lazybox command (lazybox runners).`);
  return { from, to };
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  relocate(process.argv[2], process.argv[3]).catch(error => { console.error(error.message); process.exitCode = 1; });
}
