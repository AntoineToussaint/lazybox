// The build still belongs to its channel. Only the two complete data sets
// trade places, under the same locks that guard rebuilds and launches.
import { execFile } from 'node:child_process';
import { lstat, readFile, realpath } from 'node:fs/promises';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { promisify } from 'node:util';
import { acquireLock, environmentPaths } from './environments.mjs';
import { serviceStatus } from './runner-service.mjs';
import { lazyboxConfigDir, registerRunner } from './user-config.mjs';

async function commit(root, action) {
  const cwd = fileURLToPath(new URL('../services/runner/code/', import.meta.url));
  await promisify(execFile)('go', ['run', './cmd/assign-data', root, action, String(process.pid)], { cwd });
}

async function optionalJSON(path) {
  try { return JSON.parse(await readFile(path, 'utf8')); }
  catch (error) { if (error.code !== 'ENOENT') throw error; }
}

export async function assignData(root, action, { env = process.env, service = serviceStatus } = {}) {
  const channels = ['dev', 'working'];
  const release = [];
  try {
    release.push(await acquireLock(join(root, 'managed-build.lock')));
    for (const channel of channels) {
      const dir = join(root, channel);
      if (!(await lstat(dir)).isDirectory() || !(await lstat(join(dir, 'state'))).isDirectory()) {
        throw new Error('Expected separate data directories under ' + dir);
      }
      release.push(await acquireLock(join(dir, 'launch.lock')));
    }
    const status = await service(root);
    if (status.installed || status.running) throw new Error('Stop and uninstall the Working service before changing data assignments');
    const paths = channels.map(channel => environmentPaths(root, channel, { env }));
    const stores = new Set(), folders = new Set();
    for (const p of paths) {
      const db = await lstat(join(p.state, 'sessions.db'));
      if (!db.isFile() || !db.size) throw new Error('Missing session data in ' + p.state);
      stores.add(db.dev + ':' + db.ino);
      const folder = await realpath(p.worktrees);
      folders.add(folder);
      const record = await optionalJSON(join(p.state, 'worktree-root.json'));
      if (record !== undefined && await realpath(record.worktreeRoot) !== folder) {
        throw new Error('Worktree folder differs from the Runner record in ' + p.state);
      }
      const locator = await optionalJSON(join(lazyboxConfigDir(env), 'runners', p.channel + '.json'));
      if (locator !== undefined && !paths.some(other => other.state === locator.state)) {
        throw new Error(p.channel + ' is registered under another root. Check make environments before continuing.');
      }
    }
    if (stores.size !== 2 || folders.size !== 2) throw new Error('Dev and Working must have distinct session stores and workspace folders');
    await commit(root, action);
    // Refresh both names before either launcher can start. Repeating the
    // same command repairs an interrupted registration without toggling.
    for (const channel of channels) {
      await registerRunner(channel, environmentPaths(root, channel, { env }), env).catch(error => {
        throw new Error('Assignment saved but registration failed. Repeat make ' + action + ' before launching. ' + error.message);
      });
    }
  } finally {
    await Promise.all(release.reverse().map(unlock => unlock()));
  }
}
