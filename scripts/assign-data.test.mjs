import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mkdtemp, mkdir, readFile, realpath, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { assignData } from './assign-data.mjs';
import { acquireLock, environmentPaths } from './environments.mjs';
import { runnerSettings } from './runner-command.mjs';

async function fixture(t) {
  const root = await realpath(await mkdtemp(join(tmpdir(), 'assignment-')));
  t.after(() => rm(root, { recursive: true, force: true }));
  const env = { XDG_CONFIG_HOME: join(root, 'config') };
  const config = join(env.XDG_CONFIG_HOME, 'lazybox');
  await mkdir(config, { recursive: true });
  await writeFile(join(config, 'storage.json'), JSON.stringify({ version: 1, environments: root, workspaces: join(root, 'external') }));
  const paths = channel => environmentPaths(root, channel, { env });
  for (const p of [paths('dev'), paths('working')]) {
    await mkdir(p.state, { recursive: true });
    await mkdir(p.worktrees, { recursive: true });
    await writeFile(join(p.state, 'runner.lock'), '');
    await writeFile(join(p.state, 'sessions.db'), p.channel);
    await writeFile(join(p.state, 'worktree-root.json'), JSON.stringify({ worktreeRoot: p.worktrees }));
  }
  const assign = (action, options) => assignData(root, action, { env, service: async () => ({ installed: false, running: false }), ...options });
  return { root, paths, config, assign };
}

test('repeated swap and restore preserve both physical data sets and build identities', async t => {
  const { root, paths, config, assign } = await fixture(t);
  const dev = paths('dev'), working = paths('working');
  for (const action of ['swap-data', 'swap-data', 'restore-data', 'restore-data']) {
    await assign(action);
    for (const [build, other] of [[dev, working], [working, dev]]) {
      const data = action === 'swap-data' ? other : build;
      const current = paths(build.channel);
      for (const key of ['config', 'endpoint', 'state', 'worktrees']) assert.equal(current[key], data[key]);
      for (const key of ['directory', 'productName', 'identifier', 'lock']) assert.equal(current[key], build[key]);
      const args = runnerSettings({ paths: current, source: root });
      assert.equal(args.LAZYBOX_V2_CHANNEL, build.channel);
      assert.equal(args.LAZYBOX_V2_WORKTREE_ROOT, data.worktrees);
      assert.equal(await readFile(join(args.LAZYBOX_V2_STATE, 'sessions.db'), 'utf8'), data.channel);
      const locator = JSON.parse(await readFile(join(config, 'runners', build.channel + '.json')));
      assert.equal(locator.endpoint, data.endpoint);
    }
  }
});

test('an active build, launcher, service, wrong root or mismatched worktree prevents assignment', async t => {
  const { root, paths, config, assign } = await fixture(t);
  for (const lock of [join(root, 'managed-build.lock'), paths('dev').lock, paths('working').lock]) {
    const unlock = await acquireLock(lock);
    try { await assert.rejects(assign('swap-data'), /already running/); }
    finally { await unlock(); }
  }
  await assert.rejects(assign('swap-data', { service: async () => ({ installed: true }) }), /uninstall/);
  await mkdir(join(config, 'runners'));
  const locator = join(config, 'runners', 'dev.json');
  await writeFile(locator, JSON.stringify({ state: join(root, 'elsewhere') }));
  await assert.rejects(assign('swap-data'), /another root/);
  await rm(locator);
  await writeFile(join(paths('dev').state, 'worktree-root.json'), JSON.stringify({ worktreeRoot: root }));
  await assert.rejects(assign('swap-data'), /Worktree folder/);
  assert.equal(paths('dev').state, join(root, 'dev', 'state'));
  await writeFile(join(root, 'data-assignment'), 'unexpected');
  assert.throws(() => paths('working'), /Invalid data assignment/);
});
