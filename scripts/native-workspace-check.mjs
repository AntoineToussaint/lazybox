// Build/run a separate native application identity against explicitly fake RPC.
// The normal Lazybox app, its saved data, accounts, and Runner stay untouched.
import { execFileSync, spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdir, writeFile } from 'node:fs/promises';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { startPreviewFixture } from './fixtures/preview.mjs';
import { startRunnerFixture } from './fixtures/runner-ui.mjs';

if (process.platform !== 'darwin') throw new Error('This isolated native scenario currently targets macOS');
const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const app = resolve(root, 'apps/desktop');
const env = { ...process.env, CARGO_BUILD_JOBS: process.env.CARGO_BUILD_JOBS || '1' };
const preview = process.argv.includes('--preview');
const productName = preview ? 'Lazybox Preview' : 'Lazybox Workspace Check';
const config = JSON.stringify({ productName, identifier: preview ? 'ai.lazybox.v2.preview' : 'ai.lazybox.v2.workspacecheck' });
if (preview) {
  delete env.LAZYBOX_V2_SESSION;
  delete env.LAZYBOX_V2_PROJECT;
}
execFileSync('npm', ['run', 'build:ui', '-w', '@lazybox/desktop'], { cwd: root, env, stdio: 'inherit' });
execFileSync(resolve(root, 'node_modules/.bin/tauri'), ['build', '--debug', '--bundles', 'app', '--config', config], { cwd: app, env, stdio: 'inherit' });
const metadata = JSON.parse(execFileSync('cargo', ['metadata', '--no-deps', '--format-version', '1', '--manifest-path', resolve(app, 'src-tauri/Cargo.toml')], { encoding: 'utf8', env }));
const executable = resolve(metadata.target_directory, `debug/bundle/macos/${productName}.app/Contents/MacOS/lazybox-v2-desktop`);
if (!preview) await mkdir(resolve(root, '.cache'), { recursive: true });
const fixture = await (preview ? startPreviewFixture() : startRunnerFixture());
const evidence = resolve(root, '.cache/workspace-native-evidence.json');
const report = () => writeFile(evidence, JSON.stringify({ fixture: 'fake RPC; no Git, commands, accounts, or model inference', calls: fixture.calls.reduce((counts, call) => ({ ...counts, [call.method]: (counts[call.method] || 0) + 1 }), {}), mutations: fixture.mutations.map(value => value.method), sessions: fixture.sessions.map(value => value.id) }, null, 2));
const timer = preview ? undefined : setInterval(() => void report(), 1000);
try {
  const args = ['--endpoint', fixture.endpoint];
  if (!preview) args.push('--session', 'alpha-session');
  const child = spawn(executable, args, { env, stdio: 'inherit' });
  console.log(preview ? 'Lazybox Preview uses simulated accounts. Quit with ⌘Q to stop the preview.' : `Isolated native scenario: Lazybox Workspace Check. Evidence: ${evidence}`);
  const stop = () => child.kill('SIGTERM');
  process.once('SIGINT', stop);
  process.once('SIGTERM', stop);
  const [code, signal] = await once(child, 'exit');
  if (code || (signal && !child.killed)) throw new Error(`${productName} exited with ${signal || code}`);
} finally {
  clearInterval(timer);
  await fixture.close();
  if (!preview) await report();
}
