// Where Lazybox keeps its data (ENVIRONMENTS.md "Where Lazybox keeps its
// data"): ~/.config/lazybox/storage.json, read here by the launchers and by
// the Go installation package (internal/installation/storage.go) for the
// installed release. Both are tested against
// services/runner/code/internal/installation/testdata/storage-cases.json.
import { readFileSync, realpathSync } from 'node:fs';
import { mkdir, readFile, rename, writeFile } from 'node:fs/promises';
import { dirname, isAbsolute, join, normalize, resolve } from 'node:path';
import { lazyboxConfigDir } from './user-config.mjs';

export const storageFile = env => join(lazyboxConfigDir(env), 'storage.json');

/**
 * storage.json, or {} when there is none. A file that cannot be read, is not
 * JSON, or names a relative path throws: starting on the default root while
 * the person chose another would open an empty Lazybox beside their data.
 */
export function readStorage(env = process.env) {
  const path = storageFile(env);
  let text;
  try { text = readFileSync(path, 'utf8'); }
  catch (error) { if (error.code === 'ENOENT') return {}; throw new Error(`${path}: ${error.message}`); }
  let value;
  try { value = JSON.parse(text); }
  catch (error) { throw new Error(`${path} is not valid JSON: ${error.message}`); }
  if (!value || typeof value !== 'object' || value.version !== 1) throw new Error(`${path}: version must be 1`);
  const out = {};
  for (const key of ['environments', 'app', 'workspaces']) {
    const path_ = value[key];
    if (path_ === undefined || path_ === '') continue;
    if (typeof path_ !== 'string' || !isAbsolute(path_)) throw new Error(`${path}: "${key}" must be an absolute path, not ${JSON.stringify(path_)}`);
    out[key] = normalize(path_).replace(/(.)\/$/, '$1');
  }
  return out;
}

/**
 * Records that the environments root moved from `from` to `to` (make
 * relocate): storage.json names `to`, so every later command uses it without
 * LAZYBOX_V2_ENVIRONMENTS. A storage.json that names a third root is about
 * another one, and is left alone; a move to the checkout's default root with
 * no root named needs no setting. Every other setting in the file is kept.
 * Returns whether the file changed.
 */
export async function recordEnvironmentsMove(from, to, { env = process.env, checkout }) {
  const storage = readStorage(env);
  if (storage.environments && !sameFolder(storage.environments, from) && !sameFolder(storage.environments, to)) return false;
  if (!storage.environments && resolve(to) === resolve(join(checkout, '.cache', 'environments'))) return false;
  if (storage.environments && resolve(storage.environments) === resolve(to)) return false;
  const path = storageFile(env);
  let raw = { version: 1 };
  try { raw = JSON.parse(await readFile(path, 'utf8')); } catch (error) { if (error.code !== 'ENOENT') throw error; }
  raw.environments = to;
  await mkdir(dirname(path), { recursive: true, mode: 0o700 });
  const temporary = `${path}.${process.pid}.tmp`;
  await writeFile(temporary, JSON.stringify(raw, null, 2) + '\n', { mode: 0o600 });
  await rename(temporary, path);
  return true;
}

/** The same folder, as the file system sees it when both exist. */
function sameFolder(a, b) {
  if (resolve(a) === resolve(b)) return true;
  try { return realpathSync(a) === realpathSync(b); } catch { return false; }
}

/**
 * The environments root a checkout's launchers use, and where it came from:
 * LAZYBOX_V2_ENVIRONMENTS ("environment"), else storage.json's environments
 * ("storage.json"), else the checkout's .cache/environments ("default").
 * `workspaces` is storage.json's worktree folder when this root is the one
 * storage.json names, else '': any other root keeps its worktrees in its own
 * collections folder, so an isolated test never uses the person's.
 */
export function resolveEnvironments({ env = process.env, checkout }) {
  const storage = readStorage(env);
  const chosen = env.LAZYBOX_V2_ENVIRONMENTS;
  const root = resolve(chosen || storage.environments || join(checkout, '.cache', 'environments'));
  const from = chosen ? 'environment' : storage.environments ? 'storage.json' : 'default';
  const workspaces = storage.workspaces && storage.environments && sameFolder(root, storage.environments) ? storage.workspaces : '';
  return { root, from, workspaces, storage };
}

/**
 * Where the environment `channel` of `root` keeps its worktrees, and where
 * that came from: storage.json's workspaces when root is the root it names,
 * else root/channel/collections.
 */
export function worktreesFor(root, channel, env = process.env) {
  const storage = readStorage(env);
  if (storage.workspaces && storage.environments && sameFolder(root, storage.environments)) return { worktrees: join(storage.workspaces, channel), worktreesFrom: 'storage.json' };
  return { worktrees: join(resolve(root, channel), 'collections'), worktreesFrom: 'default' };
}
