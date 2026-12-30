import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mkdtemp, mkdir, readFile, realpath, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { resolveEnvironments, worktreesFor } from './storage.mjs';
import { environmentPaths, refuseEmptyBesideData } from './environments.mjs';
import { runnerSettings } from './runner-command.mjs';

const repository = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const cases = JSON.parse(await readFile(join(repository, 'services/runner/code/internal/installation/testdata/storage-cases.json'), 'utf8')).cases;

async function home(t, storage) {
  const base = await realpath(await mkdtemp(join(tmpdir(), 'lazybox-storage-')));
  t.after(() => rm(base, { recursive: true, force: true }));
  if (storage !== null && storage !== undefined) {
    await mkdir(join(base, '.config', 'lazybox'), { recursive: true });
    await writeFile(join(base, '.config', 'lazybox', 'storage.json'), storage);
  }
  return base;
}

// The launchers follow the rule the installed release follows (the Go
// installation package reads the same cases).
for (const c of cases) {
  test(`storage.json: ${c.name}`, async t => {
    const HOME = await home(t, c.storage), checkout = join(HOME, 'checkout');
    const env = { HOME, ...c.env };
    if (c.error) {
      assert.throws(() => resolveEnvironments({ env, checkout }), error => error.message.includes(c.error) && error.message.includes('storage.json'));
      return;
    }
    const expand = s => s.replaceAll('$HOME', HOME).replaceAll('$CHECKOUT', checkout);
    const { root, from } = resolveEnvironments({ env, checkout });
    assert.equal(root, expand(c.expect.environments));
    assert.equal(from, c.expect.environmentsFrom);
    for (const channel of ['dev', 'working']) {
      const paths = environmentPaths(root, channel, { env });
      const wantFrom = typeof c.expect.worktreesFrom === 'string' ? c.expect.worktreesFrom : c.expect.worktreesFrom[channel];
      assert.equal(paths.worktrees, expand(c.expect.worktrees[channel]), channel);
      assert.equal(paths.worktreesFrom, wantFrom, channel);
      // The Runner is started on that folder.
      assert.equal(runnerSettings({ paths, source: '/source' }).LAZYBOX_V2_WORKTREE_ROOT, paths.worktrees);
      assert.equal(runnerSettings({ paths, source: "/source" }).LAZYBOX_V2_CHANNEL, channel);
    }
  });
}

test('the chosen root spelled through a symlink is still the chosen root', async t => {
  const HOME = await home(t, null);
  const real = join(HOME, 'environments');
  await mkdir(real);
  const { symlink } = await import('node:fs/promises');
  await symlink(real, join(HOME, 'alias'));
  await mkdir(join(HOME, '.config', 'lazybox'), { recursive: true });
  await writeFile(join(HOME, '.config', 'lazybox', 'storage.json'), JSON.stringify({ version: 1, environments: join(HOME, 'alias'), workspaces: '/scratch' }));
  assert.equal(worktreesFor(real, 'dev', { HOME }).worktrees, '/scratch/dev');
});

async function environment(root, channel, { sessions = true } = {}) {
  const state = join(root, channel, 'state');
  await mkdir(state, { recursive: true });
  if (sessions) await writeFile(join(state, 'sessions.db'), '');
  return state;
}

test('a launch that would open an empty environment beside the person\'s data is refused', async t => {
  const HOME = await home(t, null);
  const env = { HOME };
  const data = join(HOME, 'data'), fresh = join(HOME, 'checkout', '.cache', 'environments');
  const state = await environment(data, 'working');
  await mkdir(join(HOME, '.config', 'lazybox', 'runners'), { recursive: true });
  await writeFile(join(HOME, '.config', 'lazybox', 'runners', 'working.json'), JSON.stringify({ name: 'working', state }));
  const paths = environmentPaths(fresh, 'working', { env });
  await assert.rejects(refuseEmptyBesideData('working', paths, 'default', env), error =>
    error.message.includes(data) && error.message.includes('storage.json') && error.message.includes(`LAZYBOX_V2_ENVIRONMENTS=${fresh}`));
  // A root the person chose is theirs to start fresh in.
  await refuseEmptyBesideData('working', paths, 'storage.json', env);
  await refuseEmptyBesideData('working', paths, 'environment', env);
  // The default root that has its own conversations is launched as before.
  await environment(fresh, 'working');
  await refuseEmptyBesideData('working', paths, 'default', env);
});

test('no locator, an empty or missing other root, or the same root: the launch goes on', async t => {
  const HOME = await home(t, null);
  const env = { HOME };
  const paths = environmentPaths(join(HOME, 'fresh'), 'dev', { env });
  await refuseEmptyBesideData('dev', paths, 'default', env);
  await mkdir(join(HOME, '.config', 'lazybox', 'runners'), { recursive: true });
  const locator = join(HOME, '.config', 'lazybox', 'runners', 'dev.json');
  await writeFile(locator, JSON.stringify({ name: 'dev', state: join(HOME, 'gone', 'dev', 'state') }));
  await refuseEmptyBesideData('dev', paths, 'default', env);
  await writeFile(locator, JSON.stringify({ name: 'dev', state: await environment(join(HOME, 'empty'), 'dev', { sessions: false }) }));
  await refuseEmptyBesideData('dev', paths, 'default', env);
  await writeFile(locator, JSON.stringify({ name: 'dev', state: paths.state }));
  await refuseEmptyBesideData('dev', paths, 'default', env);
});
