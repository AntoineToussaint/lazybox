import { test } from 'node:test';
import assert from 'node:assert/strict';
import { existsSync, readFileSync, readdirSync, writeFileSync, mkdtempSync, rmSync } from 'node:fs';
import { stopRunner, startWorkingDesktop, environmentPaths, releasePath, includeSource, validateEnvironmentRoot, shareSubscriptions, sharedSubscriptionState, freezeRunnerReload, workingTauriConfig, pruneFailedCandidate, sweepFailedCandidates } from './environments.mjs';
import { startDesktopDevServer, desktopDevConfig, stopProcessGroup, spawnProcessGroup } from './desktop-dev.mjs';
import { uiWatcher } from './ui-watch.mjs';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { fileURLToPath } from 'node:url';
import { randomUUID } from 'node:crypto';
import { loadGateCatalog } from './release-gates.mjs';
import { chromium } from '@playwright/test';
import { runnerLaunchEnvironment } from './runner-command.mjs';

test('a terminal launcher does not pass the parent agent account to the Runner', () => {
  const terminal = {
    PATH: '/fixture/bin',
    CODEX_HOME: '/fixture/codex',
    OPENAI_API_KEY: 'fixture-key',
    CLAUDE_CONFIG_DIR: '/fixture/claude',
    CLAUDE_CODE_OAUTH_TOKEN: 'fixture-token',
  };
  assert.deepEqual(runnerLaunchEnvironment(terminal), terminal);
  // The Runner is a server: the build's one-thread limit never reaches it.
  assert.equal(runnerLaunchEnvironment({ ...terminal, GOMAXPROCS: '1' }).GOMAXPROCS, undefined);
  const agent = { ...terminal, LAZYBOX_V2_SESSION_ID: 'fixture-agent' };
  assert.deepEqual(runnerLaunchEnvironment(agent), { PATH: terminal.PATH, LAZYBOX_V2_SESSION_ID: 'fixture-agent' });
  assert.equal(agent.CODEX_HOME, terminal.CODEX_HOME);
});

test('launcher cleans up a watcher that ignores termination without touching another group', async () => {
  const launch = () => spawn(process.execPath, ['-e', "process.on('SIGTERM',()=>{}); console.log('ready'); setInterval(()=>{},1000)"], { detached: true, stdio: ['ignore', 'pipe', 'pipe'] });
  const owned = launch(), other = launch();
  try {
    await Promise.all([once(owned.stdout, 'data'), once(other.stdout, 'data')]);
    const exited = once(owned, 'exit');
    await stopProcessGroup(owned, 50);
    assert.equal((await exited)[1], 'SIGKILL');
    assert.doesNotThrow(() => process.kill(other.pid, 0));
    await stopProcessGroup(owned, 50);
    await stopProcessGroup(undefined);
  } finally {
    await Promise.all([stopProcessGroup(owned, 50), stopProcessGroup(other, 50)]);
  }
});

test('the terminal-launched Working desktop can be stopped as an owned group', async () => {
  const app = await mkdtemp(join(tmpdir(), 'lazybox-working-client-'));
  const bin = join(app, 'Contents/MacOS');
  await mkdir(bin, { recursive: true });
  await writeFile(join(bin, 'lazybox-v2-desktop'), '#!/bin/sh\nexec sleep 30\n', { mode: 0o755 });
  const desktop = startWorkingDesktop(app, join(app, 'endpoint.json'), process.env);
  try {
    await once(desktop, 'spawn');
    const exited = once(desktop, 'exit');
    await stopProcessGroup(desktop);
    assert.equal((await exited)[1], 'SIGTERM');
  } finally {
    desktop.kill();
    await rm(app, { recursive: true, force: true });
  }
});

test('working and development identities, state, endpoints, and locks are distinct', () => {
  const working = environmentPaths('/fixture/environments', 'working');
  const dev = environmentPaths('/fixture/environments', 'dev');
  for (const key of ['directory', 'state', 'endpoint', 'config', 'identifier', 'productName', 'lock']) assert.notEqual(working[key], dev[key], key);
  assert.equal(working.identifier, 'ai.lazybox.v2.working');
  assert.equal(dev.identifier, 'ai.lazybox.v2.dev');
  assert.throws(() => environmentPaths('/fixture', '../working'));
});
test('release identities cannot escape the immutable release directory', () => {
  assert.equal(releasePath('/fixture', 'candidate-1'), '/fixture/releases/candidate-1');
  for (const id of ['', '..', '/tmp/overwrite', '../working', 'a/b']) assert.throws(() => releasePath('/fixture', id));
});
test('source snapshots exclude credentials, runtime state, and mutable build output', () => {
  for (const file of ['.git', '.git/index', '.git/config', '.cache/subscriptions/accounts/secret', 'runner.config.json', '.env', '.env.local', 'services/runner/.cache/env', 'apps/desktop/src-tauri/target/debug/app', 'node_modules/lib/index.js', 'workers/claude-sdk/dist/main.js']) assert.equal(includeSource(file), false, file);
  for (const file of ['services/runner/code/work.go', 'services/runner/code/go.sum', 'package-lock.json', 'workers/claude-sdk/src/main.ts', 'apps/desktop/src-tauri/Cargo.lock', '.env.example']) assert.equal(includeSource(file), true, file);
});

import { mkdtemp, mkdir, writeFile, readFile, rm, rename, symlink, realpath, readdir, lstat } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { leftoverDevDesktops, stopProcesses, workerSourceFingerprint, watchWorker, installWorkingApp, workingAppPath, registerOnlyCurrentApp } from './environments.mjs';
import { BUILT_OUTPUTS, builtOutputsDigest, copySource, digestTree, promote, acquireLock, readValidatedRelease, buildCLI, watchCLI, runnerSourceFingerprint, runnerSourceFile } from './environments.mjs';

test('snapshot inside the source excludes runtime credentials and survives subsequent source edits', async t => {
  const root = await mkdtemp(join(tmpdir(), 'lazybox-environments-'));
  t.after(() => rm(root, { recursive: true, force: true }));
  await mkdir(join(root, '.cache/releases'), { recursive: true });
  await writeFile(join(root, '.cache/credential'), 'private');
  await writeFile(join(root, 'runner.config.json'), 'private');
  await writeFile(join(root, 'main.ts'), 'original');
  const snapshot = join(root, '.cache/releases/source');
  await copySource(root, snapshot);
  const digest = await digestTree(snapshot);
  await writeFile(join(root, 'main.ts'), 'development');
  assert.equal(await readFile(join(snapshot, 'main.ts'), 'utf8'), 'original');
  assert.equal(await digestTree(snapshot), digest);
  for (const path of ['.cache/credential', 'runner.config.json']) await assert.rejects(readFile(join(snapshot, path)), { code: 'ENOENT' });
  await symlink(join(root, '.cache/credential'), join(root, 'linked-secret'));
  await assert.rejects(copySource(root, join(root, '.cache/releases/rejected')), /symlink/);
});

test('promotion validates source and app, pins only the next launch, and leaves both states untouched', async t => {
  const root = await mkdtemp(join(tmpdir(), 'lazybox-promotion-'));
  t.after(() => rm(root, { recursive: true, force: true }));
  for (const channel of ['working', 'dev']) {
    const paths = environmentPaths(root, channel);
    await mkdir(paths.state, { recursive: true });
    await writeFile(join(paths.state, 'history.db'), channel + '-history');
    await writeFile(paths.config, channel + '-private-config');
  }
  const candidate = releasePath(root, 'candidate');
  await mkdir(join(candidate, 'source'), { recursive: true });
  await mkdir(join(candidate, 'source/scripts'));
  await mkdir(join(candidate, 'source/workers/claude-sdk/dist'), { recursive: true });
  await writeFile(join(candidate, 'source/workers/claude-sdk/dist/main.js'), '// validated worker');
  const sourceRoot = fileURLToPath(new URL('..', import.meta.url));
  // The catalog and every file its policy fingerprints, as a staged snapshot holds them.
  const { policyFiles } = JSON.parse(await readFile(join(sourceRoot, 'scripts/release-gates.json'), 'utf8'));
  for (const path of ['package.json', 'scripts/release-gates.json', ...policyFiles]) {
    await mkdir(dirname(join(candidate, 'source', path)), { recursive: true });
    await writeFile(join(candidate, 'source', path), await readFile(join(sourceRoot, path)));
  }
  await mkdir(join(candidate, 'Lazybox.app'));
  await writeFile(join(candidate, 'source/main.ts'), 'validated');
  await writeFile(join(candidate, 'Lazybox.app/binary'), 'validated-app');
  const catalog = await loadGateCatalog(fileURLToPath(new URL('..', import.meta.url)));
  const sourceDigest = await digestTree(join(candidate, 'source'));
  const metadata = { version: 2, id: 'candidate', sourceDigest, appDigest: await digestTree(join(candidate, 'Lazybox.app'), () => true), workerDigest: await digestTree(join(candidate, 'source/workers/claude-sdk/dist'), () => true), gateReceipt: {
    version: 1, profile: 'release', status: 'passed', sourceDigest, finalSourceDigest: sourceDigest, catalogDigest: catalog.digest,
    results: catalog.gates.map(gate => ({ id: gate.id, command: gate.command, args: gate.args, status: 'passed', exitCode: 0, durationMs: 1 })),
  } };
  await writeFile(join(candidate, 'release.json'), JSON.stringify(metadata));
  assert.equal((await readValidatedRelease(root, 'candidate')).metadata.id, 'candidate');
  // A release staged by a newer checkout is intact: the launcher names the
  // format it cannot read, not a damaged release that staging again would fix.
  await writeFile(join(candidate, 'release.json'), JSON.stringify({ ...metadata, version: 5 }));
  await assert.rejects(readValidatedRelease(root, 'candidate'), error => {
    assert.match(error.message, /^Release candidate uses release format 5, and this launcher \(.+\) reads formats 1 to 4\. Launch it from the checkout that staged it, or update this checkout\.$/);
    assert.doesNotMatch(error.message, /stage again/);
    return true;
  });
  await writeFile(join(candidate, 'release.json'), JSON.stringify(metadata));
  await promote(root, 'candidate');
  const pointer = join(root, 'working/current.json');
  const pinned = await readFile(pointer, 'utf8');
  assert.equal(JSON.parse(pinned).id, 'candidate');
  for (const invalid of [{ ...metadata, version: 1 }, { ...metadata, gateReceipt: undefined }, { ...metadata, gateReceipt: { ...metadata.gateReceipt, results: metadata.gateReceipt.results.slice(1) } }]) {
    await writeFile(join(candidate, 'release.json'), JSON.stringify(invalid));
    await assert.rejects(promote(root, 'candidate'), /legacy|receipt/);
    assert.equal(await readFile(pointer, 'utf8'), pinned);
  }
  // Working builds its own artifacts. Release gate receipts belong to v2 candidates.
  const { gateReceipt, ...workingBuild } = metadata;
  await writeFile(join(candidate, 'release.json'), JSON.stringify({ ...workingBuild, version: 3 }));
  await promote(root, 'candidate');
  const workingPointer = await readFile(pointer, 'utf8');
  await writeFile(join(candidate, 'source/workers/claude-sdk/dist/main.js'), '// unvalidated worker');
  await assert.rejects(promote(root, 'candidate'), /Compiled worker changed/);
  assert.equal(await readFile(pointer, 'utf8'), workingPointer);
  // Version 4: the lazybox command, the browser worker and the phone app are checked too.
  await writeFile(join(candidate, 'source/workers/claude-sdk/dist/main.js'), '// validated worker');
  const built = { ...workingBuild, version: 4, workerDigest: await digestTree(join(candidate, 'source/workers/claude-sdk/dist'), () => true) };
  for (const path of BUILT_OUTPUTS) {
    await mkdir(join(candidate, 'source', path), { recursive: true });
    await writeFile(join(candidate, 'source', path, 'output'), 'built');
  }
  await writeFile(join(candidate, 'release.json'), JSON.stringify({ ...built, builtDigest: await builtOutputsDigest(join(candidate, 'source')) }));
  await promote(root, 'candidate');
  for (const path of BUILT_OUTPUTS) {
    await writeFile(join(candidate, 'source', path, 'output'), 'changed');
    await assert.rejects(promote(root, 'candidate'), /changed after validation/, `${path} changed`);
    await rm(join(candidate, 'source', path), { recursive: true });
    await assert.rejects(promote(root, 'candidate'), /changed after validation/, `${path} missing`);
    await mkdir(join(candidate, 'source', path), { recursive: true });
    await writeFile(join(candidate, 'source', path, 'output'), 'built');
    await promote(root, 'candidate');
  }
  const builtPointer = await readFile(pointer, 'utf8');
  await writeFile(join(candidate, 'source/workers/claude-sdk/dist/main.js'), '// validated worker');
  await writeFile(join(candidate, 'Lazybox.app/binary'), 'unvalidated-app');
  await assert.rejects(promote(root, 'candidate'), /incomplete|changed/);
  assert.equal(await readFile(pointer, 'utf8'), builtPointer);
  for (const channel of ['working', 'dev']) {
    const paths = environmentPaths(root, channel);
    assert.equal(await readFile(join(paths.state, 'history.db'), 'utf8'), channel + '-history');
    assert.equal(await readFile(paths.config, 'utf8'), channel + '-private-config');
  }
});

test('a second launcher cannot build over a running environment', async t => {
  const root = await mkdtemp(join(tmpdir(), 'lazybox-lock-'));
  t.after(() => rm(root, { recursive: true, force: true }));
  const path = join(root, 'launch.lock');
  const unlock = await acquireLock(path);
  await assert.rejects(acquireLock(path), /already running or building/);
  await unlock();
  await (await acquireLock(path))();
});

test('custom storage cannot recurse into its own source snapshot', () => {
  for (const directory of ['/source/v2', '/source/v2/releases']) assert.throws(() => validateEnvironmentRoot('/source/v2', directory), /outside source/);
  for (const directory of ['/source/v2/.cache/environments', '/data/lazybox', '/source/other']) assert.doesNotThrow(() => validateEnvironmentRoot('/source/v2', directory));
});

test('Working disables Codefly watching in its snapshot without changing development source', async t => {
  const root=await mkdtemp(join(tmpdir(),'lazybox-frozen-reload-'));
  t.after(()=>rm(root,{recursive:true,force:true}));
  await mkdir(join(root,'services/runner'),{recursive:true});
  const path=join(root,'services/runner/service.codefly.yaml');
  await writeFile(path,'spec:\n    hot-reload: true\n    connect-endpoint: true\n');
  await freezeRunnerReload(root);
  assert.equal(await readFile(path,'utf8'),'spec:\n    hot-reload: false\n    connect-endpoint: true\n');
  await freezeRunnerReload(root);
  await writeFile(path,'spec: {}');
  await assert.rejects(freezeRunnerReload(root),/explicit Codefly/);
});

test('packaged desktop pages leave the runtime theme stylesheet permitted', () => {
  const desktop = new URL('../apps/desktop/', import.meta.url);
  const pages = ['index.html', ...readdirSync(new URL('public/', desktop)).filter(name => name.endsWith('.html')).map(name => `public/${name}`)];
  assert.ok(pages.includes('public/popout.html'));
  assert.ok(existsSync(new URL('public/window-background.css', desktop)), 'the stylesheet the pages link is shipped');
  for (const page of pages) {
    const html = readFileSync(new URL(page, desktop), 'utf8');
    // Tauri adds a nonce for each inline style in a packaged page. WebKit then
    // ignores unsafe-inline and blocks the theme stylesheet created at runtime.
    assert.doesNotMatch(html, /<style\b/i, page);
    assert.match(html, /<link rel="stylesheet" href="\/window-background\.css"/, page);
  }
});

test('desktop development CSP uses only its bound loopback origin', () => {
  const paths=environmentPaths('/fixture','dev');
  const nonce='A'.repeat(24);
  const config=desktopDevConfig(paths,'http://127.0.0.1:49177',nonce);
  assert.equal(config.build.devUrl,'http://127.0.0.1:49177');
  assert.ok(config.app.security.devCsp.includes('ws://127.0.0.1:49177'));
  assert.equal(config.app.security.csp,undefined,'production CSP must not be overridden');
  assert.ok(config.app.security.devCsp.includes(`script-src 'self' 'nonce-${nonce}'`));
  // Frames only from an extension content server's session path, no <base>, no form submission: as the release CSP.
  const directives=config.app.security.devCsp.split(';').map(d=>d.trim());
  for(const directive of ['frame-src http://127.0.0.1:*/x/',"base-uri 'none'","form-action 'none'"]) assert.ok(directives.includes(directive),directive);
  for(const url of ['http://example.com:49177','http://127.0.0.1','http://secret@127.0.0.1:49177','http://127.0.0.1:49177/path']) assert.throws(()=>desktopDevConfig(paths,url,nonce));
  assert.throws(()=>desktopDevConfig(paths,'http://127.0.0.1:49177','invalid'));
});

test('watcher policy has an explicit bounded macOS stopgap and configurable backends', () => {
  assert.deepEqual(uiWatcher({}, 'darwin'), { backend: 'polling', options: { useFsEvents: false, usePolling: true, interval: 250, binaryInterval: 1000 } });
  assert.deepEqual(uiWatcher({}, 'linux'), { backend: 'default', options: {} });
  for (const platform of ['darwin', 'linux']) {
    assert.deepEqual(uiWatcher({ LAZYBOX_V2_UI_WATCHER: 'default' }, platform).options, {});
    assert.equal(uiWatcher({ LAZYBOX_V2_UI_WATCHER: 'polling' }, platform).options.usePolling, true);
    assert.throws(() => uiWatcher({ LAZYBOX_V2_UI_WATCHER: 'typo' }, platform), /must be/);
  }
});

test('real Vite server watches CSS and refuses runtime-state files', {timeout:15000}, async t => {
  const source=fileURLToPath(new URL('..',import.meta.url));
  const name=`reload-fixture-${randomUUID()}.css`;
  const file=join(source,'apps/desktop',name);
  await writeFile(file,'body { --reload-fixture: before; }');
  t.after(()=>rm(file,{force:true}));
  // The page exists before the server starts, like the stylesheet: an HTML file
  // the watcher first sees as added reloads the page, and that reload, landing
  // whenever the polling backend gets to it, threw away the stylesheet the
  // nested-save check adds to the page.
  const html=join(source,'apps/desktop',`${name}.html`);
  await writeFile(html,`<html><head><link rel="stylesheet" href="/${name}"></head><body>Reload check</body></html>`);
  t.after(()=>rm(html,{force:true}));
  const signalHandlers=process.listeners('SIGTERM');
  const {server,url,nonce}=await startDesktopDevServer(source);
  assert.deepEqual(process.listeners('SIGTERM'),signalHandlers,'embedded Vite must not own launcher shutdown');
  t.after(()=>server.close());
  assert.equal(server.httpServer.address().address,'127.0.0.1');
  assert.match(await (await fetch(`${url}/${name}`)).text(),/before/);
  // Tauri sends no policy for pages Vite serves: the server sends Dev's itself.
  assert.equal((await fetch(`${url}/${name}.html`)).headers.get('content-security-policy'),desktopDevConfig(environmentPaths('/fixture','dev'),url,nonce).app.security.devCsp);
  const denied=await fetch(`${url}/@fs/${join(source,'services/runner/code/work.go')}`);
  assert.equal(denied.status,403,'development source outside UI must not be served');
  const browser=await chromium.launch({headless:true});t.after(()=>browser.close());
  const page=await browser.newPage();
  const devHtml=await (await fetch(`${url}/${name}.html`)).text();
  assert.ok(devHtml.includes(`<script type="module" nonce="${nonce}">`), 'the inline React preamble must carry the launcher nonce');
  const connected=new Promise(resolve=>page.on('websocket',socket=>socket.on('framereceived',frame=>{
    if (typeof frame.payload === 'string' && JSON.parse(frame.payload).type === 'connected') resolve();
  })));
  await page.goto(`${url}/${name}.html`);
  await connected;
  await page.waitForFunction(()=>getComputedStyle(document.body).getPropertyValue('--reload-fixture').trim()==='before');
  const changed=new Promise(resolve=>server.watcher.on('change',path=>{if(path===file)resolve();}));
  await writeFile(file,'body { --reload-fixture: after; }');
  await changed;
  await page.waitForFunction(()=>getComputedStyle(document.body).getPropertyValue('--reload-fixture').trim()==='after');
  // Verify the same bound server updates an already-open browser.
  assert.match(await (await fetch(`${url}/${name}?t=${Date.now()}`)).text(),/after/);
  // Editors often replace a file atomically. New nested directories must be
  // watched too; selecting fs.watch must not trade away ordinary save behavior.
  const nested=join(source,'apps/desktop',`${name}-nested`);
  await mkdir(nested);t.after(()=>rm(nested,{recursive:true,force:true}));
  await writeFile(join(nested,'nested.css'),'body { --nested-fixture: before; }');
  await page.evaluate(href=>{const link=document.createElement('link');link.rel='stylesheet';link.href=href;document.head.appendChild(link);},`${url}/${name}-nested/nested.css`);
  await page.waitForFunction(()=>getComputedStyle(document.body).getPropertyValue('--nested-fixture').trim()==='before');
  await writeFile(join(nested,'save.tmp'),'body { --nested-fixture: after; }');
  await rename(join(nested,'save.tmp'),join(nested,'nested.css'));
  await page.waitForFunction(()=>getComputedStyle(document.body).getPropertyValue('--nested-fixture').trim()==='after');
  // Shared packages are outside Vite's app root. A module can be saved before
  // its new stylesheet: the missing-resolution cache must recover on file add.
  const shared=join(source,'packages',`${name}-shared`);
  await mkdir(shared);t.after(()=>rm(shared,{recursive:true,force:true}));
  await writeFile(join(shared,'probe.js'),"import './late.css'; export const ready = true;");
  const moduleURL=`${url}/@fs/${join(shared,'probe.js')}`;
  assert.ok((await fetch(moduleURL)).status>=400,'prime a missing dependency');
  await writeFile(join(shared,'late.css'),'body { --shared-fixture: ready; }');
  await page.waitForFunction(async url=>{try{await import(`${url}?attempt=${Date.now()}`);return getComputedStyle(document.body).getPropertyValue('--shared-fixture').trim()==='ready';}catch{return false;}},moduleURL,{timeout:5000});
});

test('a frozen source beneath .cache serves UI assets but denies its private files', async t => {
  const directory = await mkdtemp(join(tmpdir(), 'lazybox-stage-ui-'));
  let server;
  t.after(async () => {
    try { await server?.close(); }
    finally { await rm(directory, { recursive: true, force: true }); }
  });
  const source = join(directory, '.cache', 'release-[candidate]', 'source');
  for (const path of ['apps/desktop', 'packages', 'node_modules']) await mkdir(join(source, path), { recursive: true });
  await writeFile(join(source, 'package.json'), JSON.stringify({ type: 'module' }));
  await writeFile(join(source, 'apps/desktop/vite.config.ts'), 'export default {};');
  await writeFile(join(source, 'apps/desktop/public.css'), 'body { --stage: visible; }');
  const privateFiles = ['.cache/private.txt', '.git/config', '.env', 'runner.config.json', 'src-tauri/private.txt', 'private.pem'];
  for (const path of privateFiles) {
    const file = join(source, 'apps/desktop', path);
    await mkdir(file.slice(0, file.lastIndexOf('/')), { recursive: true });
    await writeFile(file, 'PRIVATE-FIXTURE-CONTENT');
  }
  const started = await startDesktopDevServer(source);
  server = started.server;
  assert.ok(started.vite.config.inlineConfig.server.ws?.server === server.httpServer);
  const url = started.url;
  const canonical = await realpath(source);
  const response = await fetch(`${url}/public.css`);
  assert.equal(response.status, 200); assert.match(await response.text(), /visible/);
  for (const path of privateFiles) {
    const response = await fetch(`${url}/@fs/${join(canonical, 'apps/desktop', path)}`);
    assert.equal(response.status, 403, path);
    assert.ok(!(await response.text()).includes('PRIVATE-FIXTURE-CONTENT'));
  }
});

test('sharing selects existing managed homes without moving credentials or mixing channel state', async t => {
  const root = await mkdtemp(join(tmpdir(), 'lazybox-shared-'));
  t.after(() => rm(root, { recursive: true, force: true }));
  const prior = join(root, 'original');
  const home = join(prior, 'accounts', 'claude-one', 'claude');
  await mkdir(home, { recursive: true });
  const profiles = JSON.stringify([{ id: 'claude-one', provider: 'claude', home, nativeLogin: true }]);
  await writeFile(join(prior, 'accounts', 'profiles.json'), profiles);
  await writeFile(join(home, 'fixture-auth'), 'do-not-copy-or-move');
  assert.equal(await sharedSubscriptionState(root), undefined);
  await shareSubscriptions(root, prior);
  const selected = await sharedSubscriptionState(root);
  assert.ok(selected.endsWith('/original'));
  await shareSubscriptions(root, prior); // Idempotent across launcher restarts.
  assert.equal(await readFile(join(prior, 'accounts', 'profiles.json'), 'utf8'), profiles);
  assert.equal(await readFile(join(home, 'fixture-auth'), 'utf8'), 'do-not-copy-or-move');
  for (const channel of ['dev', 'working']) {
    await assert.rejects(readFile(join(environmentPaths(root, channel).state, 'accounts', 'profiles.json')), { code: 'ENOENT' });
  }
  const ownState = environmentPaths(root, 'dev').state;
  await mkdir(join(ownState, 'accounts'), { recursive: true });
  await writeFile(join(ownState, 'accounts', 'profiles.json'), profiles);
  await assert.rejects(shareSubscriptions(root, prior), /private subscriptions/);
  assert.equal(await sharedSubscriptionState(root), selected);
  await assert.rejects(shareSubscriptions(root, 'relative'), /absolute/);
});


test('a Runner supervisor cannot signal the launcher process group on shutdown', async () => {
 const child=spawnProcessGroup(process.execPath,['-e',"process.on('SIGINT',()=>process.kill(0,'SIGTERM'));console.log('ready');setInterval(()=>{},1000)"],{stdio:['ignore','pipe','pipe']});
 try { await once(child.stdout,'data');const exited=once(child,'exit');child.kill('SIGINT');assert.equal((await exited)[1],'SIGTERM'); }
 finally { await stopProcessGroup(child,50); }
});


test('a permission-denied existence probe is not mistaken for failed termination', async () => {
 let probes=0;const signals=[];
 await stopProcessGroup({pid:123},100,(_pid,signal)=>{signals.push(signal);if(signal===0){const error=new Error('probe');error.code=++probes===1?'EPERM':'ESRCH';throw error;}});
 assert.deepEqual(signals,['SIGTERM',0,0]);
});

test('Dev rebuilds the CLI agents run whenever the Runner source changes, never exposing a partial binary', async t => {
  assert.ok(runnerSourceFile('internal/runner/items.go') && runnerSourceFile('go.mod') && runnerSourceFile('go.sum'));
  assert.ok(!runnerSourceFile('internal/runner/items_test.go') && !runnerSourceFile('README.md'));
  const source = await mkdtemp(join(tmpdir(), 'lazybox-cli-watch-'));
  t.after(() => rm(source, { recursive: true, force: true }));
  const code = join(source, 'services/runner/code'), bin = join(source, 'bin');
  await mkdir(join(code, 'internal'), { recursive: true });
  await writeFile(join(code, 'go.mod'), 'module fixture\n');
  await writeFile(join(code, 'main.go'), 'package main\n');
  let builds = 0, failing = false;
  // A build writes its output in two pieces, as a linker does.
  const build = async (_source, output) => {
    if (failing) throw new Error('go build failed');
    const n = ++builds;
    await writeFile(output, `build ${n} start\n`);
    await new Promise(resolve => setTimeout(resolve, 30));
    await writeFile(output, `build ${n} start\nbuild ${n} end\n`);
  };
  await buildCLI(source, bin, build);
  const cli = join(bin, 'lazybox');
  assert.equal(await readFile(cli, 'utf8'), 'build 1 start\nbuild 1 end\n');
  const since = await runnerSourceFingerprint(source);
  const logs = [];
  const watch = watchCLI({ source, directory: bin, since, build, interval: 20, debounce: 80, log: line => logs.push(line) });
  t.after(() => watch.close());
  // Whoever runs the CLI meanwhile only ever finds a whole build.
  let reading = true, torn = '';
  const reader = (async () => {
    while (reading) {
      const text = await readFile(cli, 'utf8');
      if (!/^build (\d+) start\nbuild \1 end\n$/.test(text)) torn = text;
      await new Promise(resolve => setImmediate(resolve));
    }
  })();
  const settle = ms => new Promise(resolve => setTimeout(resolve, ms));
  const until = async (what, ok) => { for (const end = Date.now() + 5000; !(await ok());) { if (Date.now() > end) assert.fail(what); await settle(10); } };
  // Not what the CLI is built from: nothing to build.
  await writeFile(join(code, 'README.md'), 'notes');
  await writeFile(join(code, 'internal', 'x_test.go'), 'package internal\n');
  await settle(300);
  assert.equal(builds, 1);
  // Issue the burst in one turn. A loaded host can stretch an awaited
  // 20 ms pause past the debounce interval, legitimately starting another build.
  for (let i = 0; i < 4; i++) writeFileSync(join(code, 'internal', 'x.go'), `package internal\n// ${i}\n`);
  await until('the CLI was not rebuilt', async () => (await readFile(cli, 'utf8')).includes('build 2 end'));
  await settle(300);
  assert.equal(builds, 2);
  // go.mod counts too.
  await writeFile(join(code, 'go.mod'), 'module fixture\n\ngo 1.25\n');
  await until('go.mod did not rebuild the CLI', async () => (await readFile(cli, 'utf8')).includes('build 3 end'));
  // A broken build keeps the previous CLI and says so.
  failing = true;
  await writeFile(join(code, 'main.go'), 'package main\nbroken(\n');
  await until('the failure is not said', () => logs.some(line => line.includes('previous one stays')));
  assert.equal(await readFile(cli, 'utf8'), 'build 3 start\nbuild 3 end\n');
  reading = false; await reader;
  assert.equal(torn, '', 'an agent could run a half-written CLI');
  assert.deepEqual((await readdir(bin)).filter(name => name !== 'lazybox'), [], 'no temporary build is left behind');
  await watch.close();
});

test('managed Dev waits for its own native desktop receipt and detects an exited build', async t => {
  const { waitForDesktop } = await import('./environments.mjs');
  const root = await mkdtemp(join(tmpdir(), 'lazybox-desktop-ready-'));
  t.after(() => rm(root, { recursive: true, force: true }));
  const receipt = join(root, 'desktop-ready');
  const desktop = { pid: 1, exitCode: null };
  let done = false;
  const waiting = waitForDesktop(receipt, desktop, () => false).then(() => { done = true; });
  await new Promise(resolve => setTimeout(resolve, 20));
  assert.equal(done, false);
  await writeFile(receipt, 'ready');
  await waiting;
  await assert.rejects(waitForDesktop(receipt, desktop, () => false, 25, 'workspace-ready'), /no readable window/);
  await writeFile(receipt, 'workspace-ready');
  await waitForDesktop(receipt, desktop, () => false, 1000, 'workspace-ready');
  await assert.rejects(waitForDesktop(receipt, { ...desktop, exitCode: 1 }, () => false), /did not finish/);
});

// Regression: Working's app was only linker-signed (its executable, not its
// bundle), so macOS had no signed identity to allow notifications for.
test('a Working build signs its bundle ad hoc, as a release build does', () => {
  const paths = environmentPaths('/tmp/lazybox-environments', 'working');
  const config = workingTauriConfig(paths);
  assert.equal(config.identifier, paths.identifier);
  assert.equal(config.productName, paths.productName);
  assert.equal(config.bundle.macOS.signingIdentity, '-');
});

// Regression: each failed stage left its whole source, dependencies and app
// (about 9 GB) under releases/, until the disk was full.
test('a failed stage keeps only its gates.json', async () => {
  const { mkdtemp, mkdir: makeDir, writeFile: write, readdir: list } = await import('node:fs/promises');
  const { tmpdir } = await import('node:os');
  const { join: joinPath } = await import('node:path');
  const destination = await mkdtemp(joinPath(tmpdir(), 'lazybox-candidate-'));
  await write(joinPath(destination, 'gates.json'), '{"status":"failed"}');
  await makeDir(joinPath(destination, 'source', 'node_modules'), { recursive: true });
  await write(joinPath(destination, 'source', 'node_modules', 'big'), 'x');
  await makeDir(joinPath(destination, 'Lazybox.app'));
  await pruneFailedCandidate(destination);
  assert.deepEqual(await list(destination), ['gates.json']);
});

// An interrupted stage skips its own cleanup, and failed candidates from
// before the cleanup existed stay: the next stage sweeps them, never the
// pinned release or the one before it, never one that passed.
test('a stage sweeps what earlier stages left, never a release that can run', async () => {
  const { mkdtemp, mkdir: makeDir, writeFile: write, readdir: list } = await import('node:fs/promises');
  const { tmpdir } = await import('node:os');
  const { join: joinPath } = await import('node:path');
  const root = await mkdtemp(joinPath(tmpdir(), 'lazybox-environments-'));
  const candidate = async (id, passed) => {
    const dir = joinPath(root, 'releases', id);
    await makeDir(joinPath(dir, 'source'), { recursive: true });
    await write(joinPath(dir, 'gates.json'), '{}');
    if (passed) await write(joinPath(dir, 'release.json'), '{}');
    return dir;
  };
  const failed = await candidate('failed', false), interrupted = await candidate('interrupted', false);
  const passed = await candidate('passed', true), pinnedOld = await candidate('pinned-old', false), previous = await candidate('previous', false);
  await makeDir(joinPath(root, 'working'), { recursive: true });
  await write(joinPath(root, 'working', 'current.json'), JSON.stringify({ id: 'pinned-old', previous: 'previous' }));
  await sweepFailedCandidates(root);
  assert.deepEqual(await list(failed), ['gates.json']);
  assert.deepEqual(await list(interrupted), ['gates.json']);
  for (const kept of [passed, pinnedOld, previous]) assert.ok((await list(kept)).includes('source'), kept);
  await sweepFailedCandidates(joinPath(root, 'nowhere'));
});

test('Dev rebuilds worker edits with the installed compiler and ignores unrelated files and output', async t => {
  const source = await mkdtemp(join(tmpdir(), 'lazybox-watch-'));
  t.after(() => rm(source, { recursive: true, force: true }));
  const worker = join(source, 'workers/claude-sdk');
  await mkdir(join(worker, 'src'), { recursive: true });
  await symlink(fileURLToPath(new URL('../node_modules', import.meta.url)), join(source, 'node_modules'), 'dir');
  await writeFile(join(source, 'tsconfig.json'), '{}');
  await writeFile(join(worker, 'tsconfig.json'), JSON.stringify({
    extends: '../../tsconfig.json',
    compilerOptions: { rootDir: 'src', outDir: 'dist', types: [] },
    include: ['src/main.ts'],
  }));
  const input = join(worker, 'src/main.ts');
  await writeFile(input, 'export const value = 1;');
  const since = await workerSourceFingerprint(source);
  await mkdir(join(source, '.cache'));
  await writeFile(join(source, '.cache/other.ts'), 'unrelated');
  assert.equal(await workerSourceFingerprint(source), since);
  const watcher = watchWorker({ source, since, interval: 20, debounce: 20 });
  t.after(() => watcher.close());
  await writeFile(input, 'export const value = 2;');
  const edited = await workerSourceFingerprint(source);
  const output = join(worker, 'dist/main.js');
  for (const end = Date.now() + 5000; !existsSync(output);) {
    if (Date.now() > end) assert.fail('worker was not rebuilt');
    await new Promise(resolve => setTimeout(resolve, 20));
  }
  await watcher.close();
  assert.match(await readFile(output, 'utf8'), /value = 2/);
  assert.equal(await workerSourceFingerprint(source), edited);
});

// After an update the old release's app kept its Dock tile, and a click on it
// started the old release again beside the new one. Working runs from one path.
test('Working\'s app runs from one path that an update replaces in place, the only one registered with macOS', async t => {
  const root = await mkdtemp(join(tmpdir(), 'lazybox-working-app-'));
  t.after(() => rm(root, { recursive: true, force: true }));
  const paths = environmentPaths(root, 'working');
  const release = async (id, binary) => {
    const app = join(releasePath(root, id), 'Lazybox.app');
    await mkdir(join(app, 'Contents/MacOS'), { recursive: true });
    await writeFile(join(app, 'Contents/MacOS/lazybox-v2-desktop'), binary, { mode: 0o755 });
    await writeFile(join(app, 'Contents/Info.plist'), '<plist/>');
    return { app, digest: await digestTree(app, () => true) };
  };
  const first = await release('first', 'first-binary'), second = await release('second', 'second-binary');
  const installed = await installWorkingApp(paths, first.app, first.digest);
  assert.equal(installed, workingAppPath(paths));
  assert.equal(installed, join(root, 'working/app/Lazybox.app'), 'the same path whatever the release');
  const binary = join(installed, 'Contents/MacOS/lazybox-v2-desktop');
  assert.equal(await readFile(binary, 'utf8'), 'first-binary');
  assert.equal((await lstat(binary)).mode & 0o111, 0o111, 'still executable');
  // The same release again writes nothing.
  const before = (await lstat(binary)).ino;
  await installWorkingApp(paths, first.app, first.digest);
  assert.equal((await lstat(binary)).ino, before);
  // An update replaces it where it is, whole, and leaves nothing beside it.
  assert.equal(await installWorkingApp(paths, second.app), installed);
  assert.equal(await readFile(binary, 'utf8'), 'second-binary');
  assert.equal(await digestTree(installed, () => true), second.digest);
  assert.deepEqual(await readdir(join(root, 'working/app')), ['Lazybox.app']);
  // A release that changed after it was validated is not installed; the app in place stays.
  await assert.rejects(installWorkingApp(paths, first.app, 'not-its-digest'), /changed while it was being installed/);
  assert.equal(await readFile(binary, 'utf8'), 'second-binary');
  assert.deepEqual(await readdir(join(root, 'working/app')), ['Lazybox.app']);
  // macOS is told about that one path only; every release's own copy is forgotten.
  const calls = [];
  await registerOnlyCurrentApp(root, 'second', async args => { calls.push(args.join(' ')); });
  assert.deepEqual(calls, ['-u ' + first.app, '-u ' + second.app, '-f ' + installed]);
});

// A Dev window that outlived its launcher made the next launch fail: the new
// window handed over to it and exited, and it refused the new Runner.
test('a launch closes the Dev windows an earlier launch left open, and only those', async () => {
  const root = '/fixture/environments', paths = environmentPaths(root, 'dev'), working = environmentPaths(root, 'working');
  const binary = `${root}/build/dev/debug/lazybox-v2-desktop`;
  const prepared = `${paths.directory}/builds/build-source-Ab12Cd/source/Lazybox Dev.app/Contents/MacOS/lazybox-v2-desktop`;
  const list = [
    `  101 ${binary} --endpoint ${paths.endpoint}`,
    `  102 ${binary} --endpoint ${working.endpoint}`,
    `  103 ${root}/releases/r1/Lazybox.app/Contents/MacOS/lazybox-v2-desktop --endpoint ${working.endpoint}`,
    `  104 /elsewhere/build/dev/debug/lazybox-v2-desktop --endpoint ${paths.endpoint}`,
    `  105 /bin/zsh -c echo ${binary} --endpoint ${paths.endpoint}`,
    `  106 ${binary} --endpoint ${paths.endpoint} --session abc`,
    `107 ${binary} --endpoint ${paths.endpoint}`,
    `108 ${prepared} --endpoint ${paths.endpoint}`,
    `109 ${prepared} --endpoint ${working.endpoint}`,
  ].join('\n');
  assert.deepEqual(leftoverDevDesktops(list, root, paths), [101, 107, 108]);
  // It is asked to stop and waited for; one that ignores the request is named, not left to break the launch silently.
  const { spawn } = await import('node:child_process');
  const { once } = await import('node:events');
  const polite = spawn(process.execPath, ['-e', 'setInterval(() => {}, 1000)']);
  const stubborn = spawn(process.execPath, ['-e', 'process.on("SIGTERM", () => {}); console.log("ready"); setInterval(() => {}, 1000)'], { stdio: ['ignore', 'pipe', 'ignore'] });
  await once(stubborn.stdout, 'data');
  try {
    await stopProcesses([polite.pid, 999_999_999]);
    assert.throws(() => process.kill(polite.pid, 0), { code: 'ESRCH' });
    await assert.rejects(stopProcesses([stubborn.pid], 500), new RegExp(`still open \\(pid ${stubborn.pid}\\)`));
  } finally { stubborn.kill('SIGKILL'); polite.kill('SIGKILL'); }
});

// "Remove the dead lock, then mkdir" let two launchers that both found it take the environment.
test('two launchers that find the same dead environment lock never both take it', async t => {
  const root = await mkdtemp(join(tmpdir(), 'lazybox-launch-lock-'));
  t.after(() => rm(root, { recursive: true, force: true }));
  const lock = join(root, 'dev', 'launch.lock');
  const { spawn } = await import('node:child_process');
  const { once } = await import('node:events');
  const gone = spawn(process.execPath, ['-e', '']);
  await once(gone, 'exit');
  for (let round = 0; round < 20; round++) {
    await rm(lock, { recursive: true, force: true });
    await mkdir(lock, { recursive: true });
    await writeFile(join(lock, 'owner.json'), JSON.stringify({ pid: gone.pid }));
    const outcomes = await Promise.allSettled(Array.from({ length: 6 }, () => acquireLock(lock)));
    const winners = outcomes.filter(o => o.status === 'fulfilled');
    assert.equal(winners.length, 1, `round ${round}: ${winners.length} launchers took the lock`);
    for (const lost of outcomes.filter(o => o.status === 'rejected')) assert.match(lost.reason.message, /already running or building|lock is incomplete/);
    assert.equal(JSON.parse(await readFile(join(lock, 'owner.json'), 'utf8')).pid, process.pid);
    // The dead lock is not left lying beside the new one.
    assert.deepEqual(await readdir(join(root, 'dev')), ['launch.lock']);
    await winners[0].value();
  }
});

// The Dev Runner of 2026-12-07 hung in its shutdown (a window's live stream
// kept gRPC's GracefulStop waiting), held Dev's launch lock, and update-dev-from-main
// left the app Not connected. The launcher ends a Runner that does not stop in
// time; a session host, in its own process group, keeps running.
test('a Runner that ignores its stop is ended in time, and its session host survives', async () => {
  const hostScript = "setInterval(() => {}, 1000)";
  const runnerScript = `
    const { spawn } = require('node:child_process');
    const host = spawn(process.execPath, ['-e', ${JSON.stringify(hostScript)}], { detached: true, stdio: 'ignore' });
    host.unref();
    process.on('SIGINT', () => {});
    console.log(host.pid);
    setInterval(() => {}, 1000);`;
  const runner = spawnProcessGroup(process.execPath, ['-e', runnerScript], { stdio: ['ignore', 'pipe', 'inherit'] });
  const [line] = await once(runner.stdout, 'data');
  const host = Number(String(line).trim());
  const finished = new Promise(resolve => runner.once('exit', (code, signal) => resolve({ code, signal })));
  const logged = [];
  try {
    const started = Date.now();
    const result = await stopRunner(runner, finished, { limitMs: 300, log: message => logged.push(message) });
    assert.equal(result.signal, 'SIGKILL');
    assert(Date.now() - started < 5000, 'ended well within the test');
    assert.match(logged.join('\n'), /did not stop within/);
    assert.doesNotThrow(() => process.kill(host, 0), 'the session host keeps running');
  } finally {
    try { process.kill(host, 'SIGKILL'); } catch { /* gone */ }
  }
});

test('a Runner that stops when asked is not killed', async () => {
  const runner = spawnProcessGroup(process.execPath, ['-e', "process.on('SIGINT', () => process.exit(0)); setInterval(() => {}, 1000); console.log('up')"], { stdio: ['ignore', 'pipe', 'inherit'] });
  await once(runner.stdout, 'data');
  const finished = new Promise(resolve => runner.once('exit', (code, signal) => resolve({ code, signal })));
  const logged = [];
  const result = await stopRunner(runner, finished, { limitMs: 5000, log: message => logged.push(message) });
  assert.deepEqual(result, { code: 0, signal: null });
  assert.deepEqual(logged, []);
});

// `make dev` spawns `codefly run`, which starts the Runner in a process group
// of its own: ending the launcher's child leaves that Runner holding its state
// lock, and the next Runner could not start. It is found by the lock it holds.
test('a Runner started in a group of its own (codefly) is ended by the lock it holds; its session host survives', async t => {
  const dir = mkdtempSync(join(tmpdir(), 'runner-lock-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const lockFile = join(dir, 'runner.lock');
  writeFileSync(lockFile, '');
  const runnerScript = `
    const fs = require('node:fs'), { spawn } = require('node:child_process');
    const lock = fs.openSync(${JSON.stringify(lockFile)}, 'r+');
    const host = spawn(process.execPath, ['-e', 'setInterval(() => {}, 1000)'], { detached: true, stdio: 'ignore' });
    host.unref();
    process.on('SIGINT', () => {});
    console.log(process.pid + ' ' + host.pid);
    setInterval(() => lock, 1000);`;
  // The stand-in for codefly: it leaves on SIGINT, its Runner does not.
  const codeflyScript = `
    const { spawn } = require('node:child_process');
    const runner = spawn(process.execPath, ['-e', ${JSON.stringify(runnerScript)}], { detached: true, stdio: ['ignore', 'pipe', 'inherit'] });
    runner.stdout.pipe(process.stdout);
    process.on('SIGINT', () => process.exit(0));
    setInterval(() => {}, 1000);`;
  const codefly = spawnProcessGroup(process.execPath, ['-e', codeflyScript], { stdio: ['ignore', 'pipe', 'inherit'] });
  const [line] = await once(codefly.stdout, 'data');
  const [runnerPid, host] = String(line).trim().split(' ').map(Number);
  const finished = new Promise(resolve => codefly.once('exit', (code, signal) => resolve({ code, signal })));
  const logged = [];
  try {
    await stopRunner(codefly, finished, { limitMs: 500, lockFile, log: message => logged.push(message) });
    assert.throws(() => process.kill(runnerPid, 0), /ESRCH/, 'the Runner holding the lock is ended');
    assert.match(logged.join('\n'), new RegExp(`pid ${runnerPid}\\) still holds`));
    assert.doesNotThrow(() => process.kill(host, 0), 'the session host keeps running');
  } finally {
    for (const pid of [runnerPid, host]) { try { process.kill(pid, 'SIGKILL'); } catch { /* gone */ } }
  }
});
