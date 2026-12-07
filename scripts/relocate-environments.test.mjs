import { test } from 'node:test';
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { mkdtemp, mkdir, readFile, realpath, rm, symlink, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { relocate } from './relocate-environments.mjs';

const repository = resolve(dirname(fileURLToPath(import.meta.url)), '..');

async function fixture(t) {
  const base = await realpath(await mkdtemp(join(tmpdir(), 'lazybox-relocate-')));
  t.after(() => rm(base, { recursive: true, force: true }));
  const from = join(base, 'old'), to = join(base, 'new'), checkout = join(base, 'checkout');
  await mkdir(join(from, 'working'), { recursive: true });
  await mkdir(checkout);
  const calls = [], logs = [];
  const options = {
    checkout, platform: 'linux', log: line => logs.push(line),
    // storage.json goes to this test's own home, never the person's.
    env: { HOME: base },
    run: async (...paths) => { calls.push(paths); },
    serviceStatus: async () => ({ installed: false, running: false }),
    register: async () => { throw new Error('no app is registered off macOS'); },
  };
  return { base, from, to, checkout, calls, logs, options };
}

test('make relocate hands FROM and TO to the relocation and says how to use the new root', async t => {
  const { base, from, to, calls, logs, options } = await fixture(t);
  // The Runner records resolved paths: a root named through a symlinked parent is handed over resolved.
  await symlink(base, join(base, 'alias'));
  assert.deepEqual(await relocate(join(base, 'alias', 'old'), join(base, 'alias', 'new'), options), { from, to });
  assert.deepEqual(calls, [[from, to]]);
  // The new root is saved once, for every later command and checkout.
  const storage = JSON.parse(await readFile(join(base, '.config', 'lazybox', 'storage.json'), 'utf8'));
  assert.deepEqual(storage, { version: 1, environments: to });
  assert.match(logs.join('\n'), /storage\.json now names it/);
  assert.doesNotMatch(logs.join('\n'), /LAZYBOX_V2_ENVIRONMENTS=/);
});

test('a storage.json that named the old root names the new one, and keeps its other settings', async t => {
  const { base, from, to, options } = await fixture(t);
  const file = join(base, '.config', 'lazybox', 'storage.json');
  await mkdir(dirname(file), { recursive: true });
  await writeFile(file, JSON.stringify({ version: 1, environments: from, workspaces: '/scratch/workspaces' }));
  await relocate(from, to, options);
  assert.deepEqual(JSON.parse(await readFile(file, 'utf8')), { version: 1, environments: to, workspaces: '/scratch/workspaces' });
});

test('a storage.json about another root is left alone, and the move says how to use the new one', async t => {
  const { base, from, to, logs, options } = await fixture(t);
  const file = join(base, '.config', 'lazybox', 'storage.json'), written = JSON.stringify({ version: 1, environments: '/elsewhere' });
  await mkdir(dirname(file), { recursive: true });
  await writeFile(file, written);
  await relocate(from, to, options);
  assert.equal(await readFile(file, 'utf8'), written);
  assert.match(logs.join('\n'), new RegExp(`LAZYBOX_V2_ENVIRONMENTS=${to} `));
});

test('the checkout\'s own default root needs no setting afterwards', async t => {
  const { base, from, checkout, logs, options } = await fixture(t);
  await mkdir(join(checkout, '.cache'));
  await relocate(from, join(checkout, '.cache', 'environments'), options);
  assert.match(logs.join('\n'), /default root/);
  assert.doesNotMatch(logs.join('\n'), /LAZYBOX_V2_ENVIRONMENTS=/);
  await assert.rejects(readFile(join(base, '.config', 'lazybox', 'storage.json')), { code: 'ENOENT' });
});

test('relocation is refused, before anything runs, for a root the launcher could not use', async t => {
  const { base, from, to, checkout, calls, options } = await fixture(t);
  await assert.rejects(relocate('old', to, options), /FROM must be an absolute path/);
  await assert.rejects(relocate(from, undefined, options), /TO must be an absolute path/);
  await assert.rejects(relocate(from, join(base, 'absent', 'new'), options), /TO: the folder that holds/);
  // Inside the source tree a release snapshot would include the environments.
  await assert.rejects(relocate(from, join(checkout, 'environments'), options), /Environment storage must be outside source/);
  // A checkout inside the root would move while it runs the relocation.
  await assert.rejects(relocate(from, to, { ...options, checkout: join(from, 'working', 'collections', 'feature', 'lazybox') }), /inside FROM and would move with it/);
  assert.deepEqual(calls, []);
});

test('a Codefly-managed Working service is not moved from under its installation', async t => {
  const { from, to, calls, options } = await fixture(t);
  const asked = [];
  await assert.rejects(relocate(from, to, { ...options, serviceStatus: async root => { asked.push(root); return { installed: true, running: false }; } }), /Codefly-managed service.*runner-service-uninstall/s);
  assert.deepEqual(asked, [from]);
  // Not knowing is not permission.
  await assert.rejects(relocate(from, to, { ...options, serviceStatus: async () => { throw new Error('codefly not found'); } }), /Could not tell.*nothing was changed: codefly not found/);
  assert.deepEqual(calls, []);
});

test('a failed relocation stops there: nothing is registered or announced', async t => {
  const { from, to, logs, options } = await fixture(t);
  const registered = [];
  await assert.rejects(relocate(from, to, { ...options, platform: 'darwin', register: async args => { registered.push(args); }, run: async () => { throw new Error('lazybox relocate stopped (1)'); } }), /relocate stopped/);
  assert.deepEqual([registered, logs], [[], []]);
});

test('macOS forgets the apps at the old root and registers the one Working app at the new one', async t => {
  const { from, to, options } = await fixture(t);
  const registered = [];
  const run = async () => {
    // What the relocation leaves at TO: the pinned release and an older one.
    for (const id of ['r1', 'r2']) await mkdir(join(to, 'releases', id, 'Lazybox.app'), { recursive: true });
    await mkdir(join(to, 'working', 'app', 'Lazybox.app'), { recursive: true });
    await writeFile(join(to, 'working', 'current.json'), JSON.stringify({ id: 'r2', previous: 'r1' }));
  };
  await relocate(from, to, { ...options, platform: 'darwin', run, register: async args => { registered.push(args.join(' ')); } });
  assert.deepEqual(registered, [
    `-u ${join(from, 'releases', 'r1', 'Lazybox.app')}`, `-u ${join(from, 'releases', 'r2', 'Lazybox.app')}`,
    `-u ${join(from, 'working', 'app', 'Lazybox.app')}`,
    // No release's own copy stays registered: Working runs from one path.
    `-u ${join(to, 'releases', 'r1', 'Lazybox.app')}`, `-u ${join(to, 'releases', 'r2', 'Lazybox.app')}`,
    `-f ${join(to, 'working', 'app', 'Lazybox.app')}`,
  ]);
});

test('the Makefile target passes FROM and TO, and the environment suite runs these tests', async () => {
  const plan = spawnSync('make', ['-n', 'relocate', 'FROM=/old/environments', 'TO=/new/environments'], { cwd: repository, encoding: 'utf8' });
  assert.equal(plan.status, 0, plan.stderr);
  assert.match(plan.stdout, /^node scripts\/relocate-environments\.mjs '\/old\/environments' '\/new\/environments'$/m);
  const makefile = await readFile(join(repository, 'Makefile'), 'utf8');
  assert.match(makefile.match(/^test-environments:\n\t(.*)$/m)[1], /scripts\/relocate-environments\.test\.mjs/);
});
