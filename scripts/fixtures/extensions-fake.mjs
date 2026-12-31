// An explicitly fake set of extensions (EXTENSIONS.md) for the browser
// fixture: the extension folders are real (a temporary directory, the
// bundled examples copied into it), and so is the content origin — a loopback
// server of its own that serves Lazybox's runtime files and each extension's
// own files under /x/<token>/ with the Runner's two policies, read from the
// same policy.json. What the fake leaves out is the Runner's parser (a small
// one reads the manifests' subset here; the Go tests cover the real one) and
// its persistence: approvals live in memory.
import { createServer } from 'node:http';
import { cp, mkdtemp, mkdir, readdir, readFile, rename, rm, stat, writeFile } from 'node:fs/promises';
import { existsSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, extname, normalize } from 'node:path';
import { createHash, randomBytes } from 'node:crypto';
import { fileURLToPath } from 'node:url';

const power = fileURLToPath(new URL('../../services/runner/code/internal/power/extensions/', import.meta.url));
const runtimeDir = join(power, 'runtime'), examplesDir = join(power, 'examples');
const policy = JSON.parse(await readFile(join(runtimeDir, 'policy.json'), 'utf8'));
const types = { '.html': 'text/html; charset=utf-8', '.js': 'text/javascript; charset=utf-8', '.mjs': 'text/javascript; charset=utf-8', '.css': 'text/css; charset=utf-8', '.json': 'application/json', '.svg': 'image/svg+xml', '.png': 'image/png' };
const runtimeFiles = ['shell.html', 'shell.js', 'shell.css', 'lazybox.js', 'lazybox.css', 'workflow.js', 'disk-report.js', 'attention-pages.js'];

/** The manifests' YAML subset: scalars, `key: [a, b]`, lists of scalars and of `- id: …` mappings. */
export function parseManifest(text) {
  const out = {}; let list = null, item = null;
  const scalar = v => { v = v.trim(); if (/^".*"$/.test(v)) return JSON.parse(v); if (v.startsWith('[') && v.endsWith(']')) return v.slice(1, -1).split(',').map(s => s.trim()).filter(Boolean); return v; };
  for (const raw of text.split('\n')) {
    const line = raw.replace(/\s+#.*$/, '').replace(/^#.*$/, '');
    if (!line.trim()) continue;
    let m;
    if ((m = /^([\w-]+):\s*(.*)$/.exec(line))) { list = null; item = null; if (m[2]) out[m[1]] = scalar(m[2]); else { out[m[1]] = []; list = out[m[1]]; } continue; }
    if (list && (m = /^\s+-\s+([\w-]+):(?:\s+(.*))?$/.exec(line))) { item = { [m[1]]: scalar(m[2] || '') }; list.push(item); continue; }
    if (list && (m = /^\s+-\s+(.*)$/.exec(line))) { item = null; list.push(scalar(m[1])); continue; }
    if (item && (m = /^\s+([\w-]+):(?:\s+(.*))?$/.exec(line))) item[m[1]] = scalar(m[2] || '');
  }
  return out;
}

const subset = (a, b) => a.every(v => b.includes(v));

async function listing(folder, manifest) {
  const image = await readFile(join(folder,'preview.jpg')).catch(() => undefined);
  return {category:manifest.category, keywords:manifest.keywords, caption:manifest.caption, previewJpeg:image?.toString('base64')};
}

export async function createExtensionsFake({ mutations }) {
  let diskReport = 'Waiting for the first scan.';
  const dir = await mkdtemp(join(tmpdir(), 'lazybox-extensions-'));
  const approvals = new Map(), sessions = new Map(), creds = new Map();
  // Know Me (the clone-me extension), as the Runner keeps it (know_me.go): items with where each came from,
  // proposals, remembered answers, the switch and the answer log. Tests seed `knowMe` directly.
  const knowMe = {
    profile: {rememberedAnswers:[{id:'w/naming',workspace:'Workspace A',question:'Naming convention?',answer:'camelCase'}],preferences:[],autoAnswer:true,revision:'0',activity:[]},
    // What the person wrote lately that reads like a preference, and what learning proposes.
    proposals: [{text:'I prefer explicit errors.',section:'style',collectionId:'alpha',sessionId:'alpha-session',conversationId:'alpha-session',conversationTitle:'Fix the parser'}],
    learned: {proposals:[{text:'I prefer explicit errors.',section:'style',collectionId:'alpha',sessionId:'alpha-session',conversationId:'alpha-session',conversationTitle:'Fix the parser'},{text:'Never push without asking me.',section:'ask_when',collectionId:'alpha',sessionId:'alpha-session',conversationId:'alpha-session',conversationTitle:'Fix the parser'}],
      interview:[{question:'How should agents test error paths?',section:'testing'}],
      aboutSuggestions:[{field:'expertise',text:'Go',level:'expert',evidence:'I have shipped Go services for ten years'},{field:'communication',text:'Short answers.',evidence:'keep it short'}]},
    dismissed: [],
  };
  let nextItem = 1;
  const lines = (items, section) => items.filter(i => i.section === section).map(i => i.text).join('\n');
  const fresh = list => list.filter(p => !knowMe.dismissed.includes(p.text.toLowerCase()) && !knowMe.profile.preferences.some(i => i.text.toLowerCase() === p.text.toLowerCase()));
  const view = () => { const p = knowMe.profile; return {...p, style:lines(p.preferences,'style'), testing:lines(p.preferences,'testing'), askWhen:lines(p.preferences,'ask_when'), proposals:fresh(knowMe.proposals), suggestions:fresh(knowMe.proposals).map(s => s.text)}; };
  let revision = 1, origin = '';
  const examples = [];
  for (const id of await readdir(examplesDir)) { const m = parseManifest(await readFile(join(examplesDir, id, 'extension.yaml'), 'utf8')); examples.push({ id, listing: await listing(join(examplesDir,id),m), name: m.name, description: m.description || '' }); }

  async function scan(id) {
    const folder = join(dir, id);
    const files = await readdir(folder, { recursive: true });
    let digest = '';
    for (const f of files.sort()) { const s = await stat(join(folder, f)); if (s.isFile()) digest += `${f}:${s.size}:${s.mtimeMs};`; }
    const text = await readFile(join(folder, 'extension.yaml'), 'utf8').catch(() => '');
    const m = parseManifest(text);
    const panels = (m.panels || []).map(p => ({ id: p.id, title: p.title, icon: p.icon || 'puzzle', entry: p.entry || 'index.html', description: p.description || '' }));
    const a = approvals.get(id);
    const grants = m.grants || [], hosts = m.network || [];
    const issues = [];
    for (const [i, g] of grants.entries()) if (!/^(read:(workspaces|sessions|subagents|subagent-names|subagent-messages|subagent-files|operations|git|attention|commands|missions|usage|runtime|pulls|releases|artifacts|mailbox)|show:(conversations|runtime|github)|manage:reminders|answer:preferences|review:archives|scan:disk|draft:artifact|send:messages|edit:messages|workspace:instructions|recap:conversation|fill:login|switch:(claude|codex)|continue:(claude|codex|acp:[a-z0-9][a-z0-9._-]*)|models:https:\/\/[^/?#*@\s]+\/[^?#*\s]+|do:[\w.-]+)$/.test(g)) issues.push({ path: `grants[${i}]`, line: 1, message: `there is no grant "${g}"`, severity: 'error' });
    // An account policy (EXTENSIONS.md): the subset parser keeps its key; its two fields are read from the text.
    const accountPolicy = m.accountPolicy !== undefined ? { providers: grants.filter(g => g.startsWith('switch:')).map(g => g.slice(7)), switchOnLimit: /^\s+switchOnLimit:\s*true\b/m.test(text), accounts: (text.match(/^\s+accounts:\s*\[([^\]]*)\]/m)?.[1] || '').split(',').map(v => v.trim()).filter(Boolean), continueIn: (text.match(/^\s+continueIn:\s*\[([^\]]*)\]/m)?.[1] || '').split(',').map(v => v.trim()).filter(Boolean) } : undefined;
    const state = issues.length || !m.name ? 'broken' : !a ? 'new' : !a.enabled ? 'disabled' : !subset(grants, a.grants) || !subset(hosts, a.hosts) ? 'review' : 'enabled';
    return { id, listing: await listing(folder,m), name: m.name || '', version: m.version || '', description: m.description || '', author: m.author || '', homepage: '', path: folder, state, panels, grants, hosts, ...(accountPolicy ? { accountPolicy } : {}), approvedGrants: a?.grants || [], approvedHosts: a?.hosts || [], approvedAtUnixMillis: a ? String(a.at) : '0', error: m.name ? '' : 'the manifest needs a name', issues, ...(fake.shippedUpdates[id] ? { shippedUpdate: fake.shippedUpdates[id] } : {}), digest: createHash('sha256').update(digest).digest('hex').slice(0, 16) };
  }
  async function list() {
    const extensions = [];
    for (const entry of (await readdir(dir, { withFileTypes: true })).filter(e => e.isDirectory() && !e.name.startsWith('.')).sort((a, b) => a.name.localeCompare(b.name))) extensions.push(await scan(entry.name));
    // Sessions whose grants no longer hold are revoked, as the Runner does.
    for (const [token, s] of sessions) {
      const ext = extensions.find(e => e.id === s.id);
      const effective = ext && (ext.state === 'enabled' || ext.state === 'review') ? [ext.grants.filter(g => ext.approvedGrants.includes(g)).join(), ext.hosts.filter(h => ext.approvedHosts.includes(h)).join()].join('|') : '';
      if (effective !== s.signature) { sessions.delete(token); creds.delete(s.credential); }
    }
    return { directory: dir, extensions, examples: examples.map(x => ({ ...x, installed: extensions.some(e => e.id === x.id) })), retired: fake.retired, updated: fake.updated, revision: String(revision++), protocol: 1 };
  }

  const server = createServer(async (req, res) => {
    const headers = { 'X-Content-Type-Options': 'nosniff', 'Cache-Control': 'no-store', 'Referrer-Policy': 'no-referrer' };
    const url = new URL(req.url, 'http://x');
    const [, x, token, ...rest] = url.pathname.split('/');
    const s = x === 'x' ? sessions.get(token) : undefined;
    if (!s) { res.writeHead(410, headers); res.end('closed'); return; }
    const file = rest.join('/');
    headers['Access-Control-Allow-Origin'] = '*';
    const base = `${origin}/x/${token}/`;
    const extensionPolicy = policy.extension.replaceAll('{base}', base).replaceAll('{hosts}', s.hosts.length ? s.hosts.join(' ') : "'none'");
    if (file.startsWith('_lazybox/')) {
      const name = file.slice('_lazybox/'.length);
      if (name === 'disk-report.html' && s.grants.includes('scan:disk')) {
        res.writeHead(200, { ...headers, 'Content-Type': types['.html'], 'Content-Security-Policy': extensionPolicy });
        res.end(diskReport);
        return;
      }
      if (!runtimeFiles.includes(name)) { res.writeHead(404, headers); res.end(); return; }
      const ancestors = /^https?:\/\//.test(s.origin) ? `; frame-ancestors ${s.origin}` : '';
      headers['Content-Security-Policy'] = name === 'shell.html' ? policy.shell.replaceAll('{base}', base).replaceAll('{frameAncestors}', ancestors) : extensionPolicy;
      res.writeHead(200, { ...headers, 'Content-Type': types[extname(name)] }); res.end(await readFile(join(runtimeDir, name))); return;
    }
    const clean = normalize(file);
    if (!file || clean !== file || clean.startsWith('..') || clean.split('/').some(p => p.startsWith('.')) || clean === 'extension.yaml' || !types[extname(clean)]) { res.writeHead(404, headers); res.end(); return; }
    try { const data = await readFile(join(dir, s.id, clean)); res.writeHead(200, { ...headers, 'Content-Type': types[extname(clean)], 'Content-Security-Policy': extensionPolicy }); res.end(data); }
    catch { res.writeHead(404, headers); res.end(); }
  });
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
  origin = `http://127.0.0.1:${server.address().port}`;

  const fake = {
    dir, origin, approvals, sessions, creds, knowMe,
    /** Installed extensions the Runner retired at start (no longer shipped). */
    retired: [],
    /** Installed copies the Runner updated to the shipped version at start. */
    updated: [],
    /** Copies the person edited, by id: the shipped version on offer ({ name, version }). The Go tests decide which. */
    shippedUpdates: {},
    async showSampleDiskReport() { diskReport = await readFile(join(power, '../testdata/disk-report.html'), 'utf8'); },
    /** RPCs extension credentials made, and those refused. */
    calls: [], denied: [],
    /** Writes an extension folder (a test's own, such as a malicious one). */
    async addFolder(id, files) { await mkdir(join(dir, id), { recursive: true }); for (const [name, text] of Object.entries(files)) await writeFile(join(dir, id, name), text); },
    /** A save in an editor: the panel reloads. */
    async writeFile(id, name, text) { await writeFile(join(dir, id, name), text); },
    /** Seed an existing installation without adding it to the catalog. */
    async installLegacy(id) {
      await cp(join(power, '../../extensiontest/testdata', id), join(dir, id), {recursive: true});
    },
    /** The grants an extension credential holds, or undefined for a forged or revoked one. */
    scope(credential) { return creds.get(credential); },
    /** The providers an enabled extension's account policy switches (RunnerSettings.automaticSwitchingProviders). */
    async switching() {
      const on = (await list()).extensions.filter(e => (e.state === 'enabled' || e.state === 'review') && e.accountPolicy?.switchOnLimit);
      return ['claude', 'codex'].filter(p => on.some(e => e.grants.includes(`switch:${p}`) && e.approvedGrants.includes(`switch:${p}`)));
    },
    async handle(method, body) {
      switch (method) {
        case 'GetCloneProfile': {
          if (!body.learnFromHistory) return {value:view()};
          const l = knowMe.learned;
          return {value:{...view(), proposals:fresh(l.proposals), suggestions:fresh(l.proposals).map(s => s.text), interview:l.interview, questions:l.interview.map(q => q.question), aboutSuggestions:l.aboutSuggestions}};
        }
        case 'SaveCloneProfile': {
          const p = knowMe.profile, sent = body.profile || {};
          if (String(sent.revision || '0') !== String(p.revision)) return {error:{code:'failed_precondition', message:'profile changed; reopen Know Me'}};
          mutations.push({method,body});
          // The whole list (a Know Me page), or an older client's text, a line per item.
          const items = body.items ? (sent.preferences || []) : ['style','testing','ask_when'].flatMap(section => String(sent[section === 'ask_when' ? 'askWhen' : section] || '').split('\n').filter(t => t.trim()).map(text => p.preferences.find(i => i.section === section && i.text === text) || {section,text,source:'written'}));
          p.preferences = items.map(i => ({...i, id:i.id || `p-${nextItem++}`, source:i.source || 'written', addedAtUnixMillis:p.preferences.find(x => x.id === i.id)?.addedAtUnixMillis || String(Date.now())}));
          if (sent.autoAnswer !== undefined) p.autoAnswer = sent.autoAnswer;
          for (const text of body.dismissSuggestions || []) knowMe.dismissed.push(text.toLowerCase());
          p.rememberedAnswers = p.rememberedAnswers.filter(item => !body.forgetAnswerIds?.includes(item.id));
          if (sent.aboutYou) p.aboutYou = sent.aboutYou;
          p.revision = String(Number(p.revision) + 1);
          return {value:view()};
        }
        case 'ListExtensions': return { value: await list() };
        case 'InstallGithubExtension': {
          mutations.push({method, body});
          const id = 'gh-acme-tools-reader';
          await fake.addFolder(id, {
            'extension.yaml': 'lazybox: 1\nname: Public reader\nversion: 1.0.0\npanels:\n  - id: reader\n    title: Reader\n    entry: index.html\ngrants: [read:sessions]\n',
            'index.html': '<p>Reader</p>',
          });
          return {value: {id, catalog: await list()}};
        }
        case 'InstallExampleExtension': {
          mutations.push({ method, body });
          if (!examples.some(x => x.id === body.example)) return { error: { code: 'failed_precondition', message: `there is no example "${body.example}"` } };
          if (body.replaceEdited) {
            // The edited copy is kept aside, the approval stays (refresh.go, ReplaceWithShipped).
            await mkdir(join(dir, '.retired'), { recursive: true });
            await rename(join(dir, body.example), join(dir, '.retired', `${body.example}-2026-12-07`));
            await cp(join(examplesDir, body.example), join(dir, body.example), { recursive: true });
            delete fake.shippedUpdates[body.example];
            return { value: await list() };
          }
          if (existsSync(join(dir, body.example))) return { error: { code: 'failed_precondition', message: 'already exists; an existing extension is never replaced' } };
          await cp(join(examplesDir, body.example), join(dir, body.example), { recursive: true });
          return { value: await list() };
        }
        case 'ApproveExtension': {
          mutations.push({ method, body });
          const ext = (await list()).extensions.find(e => e.id === body.id);
          if (!ext) return { error: { code: 'not_found', message: 'there is no such extension' } };
          const grants = body.grants || [], hosts = body.hosts || [];
          if (ext.state === 'broken' || !subset(grants, ext.grants) || !subset(ext.grants, grants) || !subset(hosts, ext.hosts) || !subset(ext.hosts, hosts)) return { error: { code: 'failed_precondition', message: `${ext.name} asks for something else now (its manifest changed); review it again` } };
          approvals.set(body.id, { grants: ext.grants, hosts: ext.hosts, enabled: true, at: Date.now() });
          return { value: await list() };
        }
        case 'SetExtensionEnabled': {
          mutations.push({ method, body });
          const a = approvals.get(body.id), ext = (await list()).extensions.find(e => e.id === body.id);
          if (!a || !ext) return { error: { code: 'failed_precondition', message: 'review what it asks for first' } };
          if (body.enabled && (!subset(ext.grants, a.grants) || !subset(ext.hosts, a.hosts))) return { error: { code: 'failed_precondition', message: `${ext.name} asks for more than you approved; review it first` } };
          a.enabled = !!body.enabled;
          return { value: await list() };
        }
        case 'DiffShippedExtension': {
          const example = examples.find(x => x.id === body.id);
          if (!example || !existsSync(join(dir, body.id))) return { error: { code: 'not_found', message: 'there is no such extension' } };
          const names = async folder => (await readdir(folder, { recursive: true, withFileTypes: true })).filter(e => e.isFile()).map(e => join(e.parentPath, e.name).slice(folder.length + 1));
          const mine = await names(join(dir, body.id)), theirs = await names(join(examplesDir, body.id));
          const files = [];
          for (const path of [...new Set([...mine, ...theirs])].sort()) {
            const a = mine.includes(path) ? await readFile(join(dir, body.id, path)) : undefined, b = theirs.includes(path) ? await readFile(join(examplesDir, body.id, path)) : undefined;
            if (a && b && a.equals(b)) continue;
            const binary = !path.endsWith('.yaml') && !path.endsWith('.html') && !path.endsWith('.js') && !path.endsWith('.css');
            files.push({ path, change: !a ? 'added' : !b ? 'removed' : 'changed', installed: binary || !a ? '' : a.toString('utf8'), shipped: binary || !b ? '' : b.toString('utf8'), binary });
          }
          const m = parseManifest(await readFile(join(examplesDir, body.id, 'extension.yaml'), 'utf8'));
          return { value: { id: body.id, name: m.name, version: m.version, files } };
        }
        case 'RemoveExtension': {
          mutations.push({ method, body });
          await rm(join(dir, body.id), { recursive: true, force: true }); approvals.delete(body.id);
          return { value: await list() };
        }
        case 'OpenExtensionPanel': {
          const ext = (await list()).extensions.find(e => e.id === body.id);
          if (!ext) return { error: { code: 'not_found', message: 'there is no such extension' } };
          if (ext.state !== 'enabled' && ext.state !== 'review') return { error: { code: 'failed_precondition', message: `${ext.name} is not approved yet: review what it asks for in Settings → Extensions` } };
          const panel = ext.panels.find(p => p.id === body.panel) || ext.panels[0];
          const grants = ext.grants.filter(g => ext.approvedGrants.includes(g)), hosts = ext.hosts.filter(h => ext.approvedHosts.includes(h));
          const token = randomBytes(18).toString('base64url'), credential = `lbx-ext.${randomBytes(24).toString('base64url')}`;
          const s = { id: ext.id, token, credential, grants, hosts, origin: body.origin || '', signature: [grants.join(), hosts.join()].join('|') };
          sessions.set(token, s); creds.set(credential, s);
          return { value: { url: `${origin}/x/${token}/_lazybox/shell.html?entry=${encodeURIComponent(panel.entry)}`, contentOrigin: origin, credential, grants, hosts, digest: ext.digest, protocol: 1 } };
        }
      }
      return undefined;
    },
    async close() { server.closeAllConnections(); await new Promise(resolve => server.close(resolve)); await rm(dir, { recursive: true, force: true }); },
  };
  // A disconnected browser can still have a catalog poll reading the folders.
  // Drain those requests before tearing down the fixture directory.
  const handle = fake.handle.bind(fake);
  const close = fake.close.bind(fake);
  let pending = Promise.resolve(), closing = false;
  fake.handle = (method, body) => {
    if (closing) return Promise.resolve(undefined);
    const request = pending.then(() => handle(method, body));
    pending = request.catch(() => {});
    return request;
  };
  fake.close = async () => { closing = true; await pending; await close(); };
  return fake;
}

/**
 * What an extension credential may call, by grant (transport/extension_auth.go,
 * mirrored): the fixture refuses everything else, as the Runner does.
 */
export function extensionAllows(grants, method, body) {
  const has = g => grants.includes(g);
  switch (method) {
    case 'ListWorkspaceGitSummaries': return has('read:git') && body.collectionIds?.length === 1 && !!body.collectionIds[0] && !body.changes;
    case 'ListSubagentActivity': return has('read:subagents') && !!body.sessionId;
    case 'ListHistory': return has('read:sessions') || has('read:attention');
    case 'ListCollections': return has('read:workspaces');
    case 'ListCommands': return has('read:commands') && !!body.sessionId;
    case 'GetWorkspaceRuntime': return has('read:runtime') && !!body.collectionId;
    case 'ListLinks': return has('read:pulls') && !body.sessionId && !body.focused && !!(body.all || body.collectionId);
    case 'ListArtifacts': return has('read:artifacts') && !!body.collectionId && !body.includeRetired;
    case 'ListReleaseWatch': return has('read:releases');
    case 'ListMailbox': return has('read:mailbox');
    case 'ListPlannedMissions': return has('read:missions');
    case 'GetTelemetry': return has('read:usage');
    case 'Apply': return has('send:messages') && !!body.message && Object.keys(body).every(k => ['sessionId', 'operationId', 'message'].includes(k));
    case 'PostUiRequest':
      if (body.kind === 'open') return has('show:conversations') && !!(body.sessionId || body.collectionId) && !body.file && !body.panel && !body.line;
      return body.kind === 'do' && has(`do:${body.actionId}`);
    case 'WaitUiRequest': return grants.some(g => g === 'show:conversations' || g.startsWith('do:'));
  }
  return false;
}
