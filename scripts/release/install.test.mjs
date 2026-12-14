import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile, mkdtemp, mkdir, writeFile, rm } from 'node:fs/promises';
import { existsSync, readdirSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { resolve, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
import { appPath, defaultPrefix, compareVersions, evaluate, evaluateDevelopment, linuxRuntimePath, report, reportDevelopment, requirements, runningCopies, swapApp, versionIn } from './install.mjs';
import { sourceManifest, sourceVersion, tauriReleaseConfig } from './build.mjs';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..', '..');
const need = { go: '1.27.3', node: '24', npm: '11', rust: '1.90', macos: '13.5' };
const everything = { arm64: true, arch: 'arm64', macos: '15.1', clt: true, go: '1.27.3', node: '24.1.0', npm: '11.0.0', rust: '1.90.0', rustup: true, freeGB: 40 };

test('the prerequisites are the versions this checkout pins', async () => {
  const pinned = requirements(root);
  const goMod = await readFile(resolve(root, 'services/runner/code/go.mod'), 'utf8');
  assert.equal(pinned.go, /^go (\S+)$/m.exec(goMod)[1]);
  const pkg = JSON.parse(await readFile(resolve(root, 'package.json'), 'utf8'));
  assert.equal(pinned.node, /\d+(?:\.\d+)*/.exec(pkg.engines.node)[0]);
  assert.equal(pinned.npm, /\d+(?:\.\d+)*/.exec(pkg.engines.npm)[0]);
  assert.match(pinned.rust, /^\d+\.\d+/);
  assert.equal(pinned.macos, '13.5');
  const nextest = await readFile(resolve(root, '.config/nextest.toml'), 'utf8');
  assert.equal(pinned.nextest, /^nextest-version = \{ required = "([\d.]+)" \}$/m.exec(nextest)[1]);
});

test('install-check reports cargo-nextest for development on a Mac, without making it a build need', () => {
  const dev = { ...need, nextest: '0.9.152' };
  assert.ok(evaluate(dev, { ...everything, nextest: '' }).every(c => c.ok), 'make install builds without it');
  assert.ok(evaluateDevelopment(dev, { nextest: '0.9.152' }).every(c => c.ok));
  const [old] = evaluateDevelopment(dev, { nextest: '0.9.100' });
  assert.equal(old.ok, false);
  assert.equal(old.fix, 'cargo install --locked cargo-nextest@0.9.152   (or brew install cargo-nextest)');
  assert.deepEqual(evaluateDevelopment(dev, {}, 'linux'), [], 'check-desktop is the Mac app');
  const lines = [];
  assert.equal(reportDevelopment(evaluateDevelopment(dev, { nextest: '' }), line => lines.push(line)), false);
  assert.match(lines.join('\n'), /not to install it:\n  ✗ cargo-nextest 0\.9\.152 or later: not found\n      cargo install --locked cargo-nextest@0\.9\.152/);
});

test('versions compare as numbers, part by part', () => {
  assert.ok(compareVersions('1.100.0', '1.90') > 0, 'not as strings');
  assert.equal(compareVersions('24', '24.0.0'), 0);
  assert.ok(compareVersions('1.27.2', '1.27.3') < 0);
  assert.equal(versionIn('go version go1.27.4 darwin/arm64'.replace(/^go version go/, '')), '1.27.4');
  assert.equal(versionIn('rustc 1.100.0 (0ef1bc386 2026-11-09)'), '1.100.0');
  assert.equal(versionIn(''), '');
});

test('everything present passes, and each missing tool names the command that installs it', () => {
  assert.ok(evaluate(need, everything).every(c => c.ok));
  const missing = evaluate(need, { ...everything, clt: false, go: '', node: '22.3.0', rust: '', rustup: false, freeGB: 2 });
  const failed = Object.fromEntries(missing.filter(c => !c.ok).map(c => [c.name.split(' ')[0], c]));
  assert.deepEqual(Object.keys(failed).sort(), ['8', 'Go', 'Node.js', 'Rust', 'Xcode'].sort());
  assert.equal(failed.Xcode.fix, 'xcode-select --install');
  assert.match(failed.Go.fix, /^brew install go/);
  assert.match(failed.Go.name, /1\.27\.3 or later/);
  assert.match(failed['Node.js'].fix, /^brew upgrade node/, 'an old Node is upgraded, not installed');
  assert.match(failed.Rust.fix, /sh\.rustup\.rs/);
  // An old Rust from rustup is one command.
  assert.equal(evaluate(need, { ...everything, rust: '1.80.0' }).find(c => c.name.startsWith('Rust')).fix, 'rustup update stable');
  assert.equal(evaluate(need, { ...everything, arm64: false, arch: 'x86_64' })[0].ok, false);
  const lines = [];
  assert.equal(report(missing, line => lines.push(line)), false);
  assert.match(lines.at(-1), /then run make install again/);
  assert.ok(lines.some(line => line.includes('✗ Go 1.27.3 or later: not found')));
});

test('PREFIX picks the folder; ~ is the home folder', () => {
  assert.equal(appPath(undefined, '/Users/me'), '/Applications/Lazybox.app');
  assert.equal(appPath('', '/Users/me'), '/Applications/Lazybox.app');
  assert.equal(appPath('~/Applications', '/Users/me'), '/Users/me/Applications/Lazybox.app');
  assert.equal(appPath('/tmp/x', '/Users/me'), '/tmp/x/Lazybox.app');
  assert.throws(() => appPath('Applications', '/Users/me'), /absolute/);
});

// Regression: make update on a Mac without admin rights went for /Applications and stopped, although
// Lazybox was installed in ~/Applications.
test('with no PREFIX, an install for one person is the one updated', () => {
  const at = (...folders) => folder => folders.includes(folder);
  assert.equal(defaultPrefix('/Users/me', at('/Users/me/Applications')), '/Users/me/Applications');
  assert.equal(defaultPrefix('/Users/me', at('/Applications', '/Users/me/Applications')), '');
  assert.equal(defaultPrefix('/Users/me', at(), () => true), '');
  // A managed Mac without admin rights: a fresh install goes to the person's own Applications.
  const readOnly = folder => folder !== '/Applications';
  assert.equal(defaultPrefix('/Users/me', at(), readOnly), '/Users/me/Applications');
  // A copy in /Applications stays the one this updates, writable or not: install says it cannot write there rather than make a second copy.
  assert.equal(defaultPrefix('/Users/me', at('/Applications'), readOnly), '');
  assert.equal(defaultPrefix('/Users/me', at(), () => true), '');
});

test('only the copy being replaced is closed, never another Lazybox', () => {
  const ps = [
    '  101 /Applications/Lazybox.app/Contents/MacOS/lazybox-desktop',
    '  102 /Users/me/Applications/Lazybox.app/Contents/MacOS/lazybox-desktop',
    '  103 /Applications/Lazybox.app/Contents/Resources/runtime/bin/lazybox-runner',
    '  104 /Applications/Lazybox.app.old/Contents/MacOS/lazybox-desktop',
  ].join('\n');
  assert.deepEqual(runningCopies('/Users/me/Applications/Lazybox.app', ps), [102]);
  assert.deepEqual(runningCopies('/Applications/Lazybox.app', ps), [101], 'the Runner is a service, not the app');
});

test('a build from source has no updater, so it can never offer an update', async () => {
  const base = JSON.parse(await readFile(resolve(root, 'packaging/release.tauri.json'), 'utf8'));
  const config = tauriReleaseConfig(base, { version: '0.1.0-pre.1', runtimeDir: '/tmp/runtime', identity: '-', source: true });
  assert.equal(config.plugins.updater, undefined);
  assert.equal(config.bundle.createUpdaterArtifacts, false);
  assert.equal(config.identifier, 'ai.lazybox.app', 'the same app as a downloaded release, so it keeps the same data');
  assert.equal(config.bundle.macOS.signingIdentity, '-');
  // A release still gets its feed and key.
  const release = tauriReleaseConfig(base, { version: '0.1.0', runtimeDir: '/tmp/runtime', identity: '-', pubkey: 'key' });
  assert.equal(release.plugins.updater.pubkey, 'key');
});

test('a build from source carries the newest version the changelog names, and its commit', () => {
  assert.equal(sourceVersion([{ id: '2026-11-18.1' }, { id: '0.1.0-pre.1' }, { id: '0.0.9' }]), '0.1.0-pre.1');
  assert.throws(() => sourceVersion([{ id: '2026-11-18.1' }]), /names no version/);
  assert.deepEqual(sourceManifest({ commit: 'abc', dirty: true, checkout: '/src', date: new Date('2026-11-17T10:00:00.123Z') }), { commit: 'abc', dirty: true, checkout: '/src', builtAt: '2026-11-17T10:00:00Z' });
});

test('Linux needs the Runner build tools and uses a per-user runtime directory', () => {
  const found = { ...everything, glibc: '2.39', tools: { git: true, make: true, tar: true }, clt: false, rust: '', macos: '' };
  assert.ok(evaluate(need, found, 'linux').every(check => check.ok));
  assert.deepEqual(evaluate(need, { ...found, glibc: '' }, 'linux').filter(check => !check.ok).map(check => check.name), ['glibc 2.28 or later']);
  assert.equal(linuxRuntimePath(undefined, '/home/me'), '/home/me/.local/lib/lazybox');
  assert.equal(linuxRuntimePath('~/apps', '/home/me'), '/home/me/apps/lazybox');
  assert.equal(linuxRuntimePath('/opt/apps', '/home/me'), '/opt/apps/lazybox');
  assert.throws(() => linuxRuntimePath('apps', '/home/me'), /absolute/);
});

// Agents outlive the app, so removing the bundle they were started from can
// fail. The new app is in place by then: the install must go on to set up its
// Runner, never stop with the old Runner still serving.
test('a previous app that cannot be removed never stops the new one from being installed', async t => {
  const folder = await mkdtemp(join(tmpdir(), 'lazybox-install-'));
  t.after(() => rm(folder, { recursive: true, force: true }));
  const app = join(folder, 'Lazybox.app'), incoming = join(folder, '.Lazybox.app.installing'), previous = join(folder, '.Lazybox.app.previous');
  const bundle = async (path, version) => { await mkdir(path, { recursive: true }); await writeFile(join(path, 'VERSION'), version); };
  await bundle(app, 'old'); await bundle(incoming, 'new');
  const said = [];
  const busy = () => { throw Object.assign(new Error('Directory not empty'), { code: 'ENOTEMPTY' }); };
  swapApp({ app, incoming, previous }, { remove: path => { if (existsSync(path)) busy(); }, print: line => said.push(line) });
  assert.equal(await readFile(join(app, 'VERSION'), 'utf8'), 'new', 'the new app is installed');
  assert.equal(existsSync(incoming), false);
  assert.match(said.join('\n'), /could not be removed yet \(ENOTEMPTY\)\. Something still uses it; a later install removes it: .*\.Lazybox\.app\.previous$/);

  // The next install finds that leftover still in the way, and still
  // installs: the app it replaces goes aside under a name of its own.
  await bundle(incoming, 'newer');
  swapApp({ app, incoming, previous }, { remove: path => { if (existsSync(path)) busy(); }, print: line => said.push(line) });
  assert.equal(await readFile(join(app, 'VERSION'), 'utf8'), 'newer');
  assert.equal(readdirSync(folder).filter(name => name.startsWith('.Lazybox.app.previous')).length, 2);

  // Once nothing holds them, an install removes every leftover, also the
  // ones set aside under another name: nothing but the app is left.
  await bundle(incoming, 'newest');
  swapApp({ app, incoming, previous }, { print: line => said.push(line) });
  assert.equal(await readFile(join(app, 'VERSION'), 'utf8'), 'newest');
  assert.deepEqual(readdirSync(folder), ['Lazybox.app']);
});
