#!/usr/bin/env node
// Renders Agent Theater's Footsteps map to a PNG from a real touch stream,
// outside the app: the extension's own footsteps.js and theater.css in a bare
// page, fed the touches, screenshotted. Look at the picture before shipping a
// change to the map: invented paths hide what real ones do (a long shared
// prefix, six folders deep, under one member repository).
//
//   node scripts/render-footsteps.mjs --conversation <dir> [options]
//   node scripts/render-footsteps.mjs --touches <file.json> [options]
//
//   --conversation  a recorded Claude Code conversation: the folder beside its
//                   <id>.jsonl, holding subagents/*.jsonl. Its touch stream is
//                   rebuilt by the Runner's own rules: only Read, Edit, Write,
//                   MultiEdit and NotebookEdit calls leave a touch, paths are
//                   relative to the conversation's working directory, and a
//                   file outside it is dropped.
//   --touches       {agents: [{id, name}], touches: [{sequence, path, agentId,
//                   kind, at}]}, as lazybox.subagents.focused() answers.
//   --out FILE      the PNG (default .cache/footsteps.png)
//   --scheme        light (default) or dark
//   --width N       the panel's width in CSS pixels (default 900)
//   --live          also save FILE-live.png, half a second in: flares and comets
//   --extension DIR render another copy of the extension, such as the installed
//                   one (~/.config/lazybox/extensions/agent-theater)
import { existsSync, mkdirSync, readFileSync, readdirSync, writeFileSync } from 'node:fs';
import { dirname, isAbsolute, join, normalize, relative, resolve, sep } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { webkit } from './fixtures/playwright.mjs';
import { collectPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const args = process.argv.slice(2);
const option = (name, fallback) => { const at = args.indexOf('--' + name); return at < 0 ? fallback : args[at + 1]; };
const out = resolve(option('out', join(root, '.cache', 'footsteps.png')));
const scheme = option('scheme', 'light');
const width = Number(option('width', 900));
const extension = resolve(option('extension', join(root, 'services/runner/code/internal/power/extensions/examples/agent-theater')));

const KINDS = { Read: 'read', Edit: 'edit', Write: 'edit', MultiEdit: 'edit', NotebookEdit: 'edit' };
const rows = file => readFileSync(file, 'utf8').split('\n').flatMap(line => { try { return line ? [JSON.parse(line)] : []; } catch { return []; } });

/** The touch stream of a recorded conversation, as the Runner would have served it. */
export function touchesOf(conversation) {
  const main = conversation.replace(/\/$/, '') + '.jsonl';
  let cwd = '';
  const names = new Map(), described = new Map(), events = [];
  let outside = 0;
  for (const row of rows(main)) {
    cwd ||= row.cwd || '';
    const content = Array.isArray(row.message?.content) ? row.message.content : [];
    for (const block of content) if (block.type === 'tool_use' && (block.name === 'Agent' || block.name === 'Task')) described.set(block.id, block.input?.description || '');
    if (row.toolUseResult?.agentId) for (const block of content) if (block.type === 'tool_result' && described.has(block.tool_use_id)) names.set(row.toolUseResult.agentId, described.get(block.tool_use_id));
  }
  const collect = (file, agentId) => {
    for (const row of rows(file)) {
      if (row.message?.role !== 'assistant' || !Array.isArray(row.message.content)) continue;
      for (const block of row.message.content) {
        const path = block.type === 'tool_use' && KINDS[block.name] ? block.input?.file_path || block.input?.notebook_path : '';
        if (!path) continue;
        const inside = relative(cwd, normalize(isAbsolute(path) ? path : join(cwd, path)));
        if (!inside || inside === '..' || inside.startsWith('..' + sep)) { outside++; continue; }
        events.push({ at: Date.parse(row.timestamp) || 0, agentId, kind: KINDS[block.name], path: inside.split(sep).join('/') });
      }
    }
  };
  collect(main, 'root');
  const subagents = join(conversation, 'subagents');
  if (existsSync(subagents)) for (const file of readdirSync(subagents).filter(name => name.endsWith('.jsonl')).sort()) collect(join(subagents, file), file.replace(/^agent-/, '').replace(/\.jsonl$/, ''));
  events.sort((a, b) => a.at - b.at);
  const touches = events.map((event, index) => ({ sequence: index + 1, ...event }));
  const agents = [...new Set(touches.map(touch => touch.agentId))].filter(id => id !== 'root').map(id => ({ id, name: names.get(id) || '' }));
  return { cwd, agents, touches, outside };
}

async function main() {
  const conversation = option('conversation'), file = option('touches');
  if (!conversation && !file) { console.error('Give --conversation <dir> or --touches <file.json> (see the header of this file).'); process.exit(2); }
  const data = conversation ? touchesOf(resolve(conversation)) : JSON.parse(readFileSync(resolve(file), 'utf8'));
  if (!data.touches.length) { console.error('That conversation left no touch inside its working directory.'); process.exit(1); }
  // As the panel sees it at the end of the walk: the last touch is now.
  const shift = Date.now() - Math.max(...data.touches.map(touch => touch.at));
  for (const touch of data.touches) touch.at += shift;
  const tokens = scheme === 'dark'
    ? { surface: '#1c1c22', 'surface-raised': '#24242c', text: '#ececf1', 'text-muted': '#9a9aa8', line: '#34343f', accent: '#a99cf5', warn: '#e0a84a', ok: '#6fcf97', danger: '#f0736f' }
    : { surface: '#fbfbfd', 'surface-raised': '#ffffff', text: '#1f1f28', 'text-muted': '#6d6d7c', line: '#e2e2ea', accent: '#6b5bd6', warn: '#8a5a00', ok: '#1f7a4d', danger: '#c0392b' };
  const section = /<details id="atlas"[\s\S]*?<\/details>/.exec(readFileSync(join(extension, 'index.html'), 'utf8'))?.[0];
  if (!section) throw new Error(`No Footsteps section in ${extension}/index.html`);
  const page = join(dirname(out), '.footsteps-render.html');
  mkdirSync(dirname(out), { recursive: true });
  writeFileSync(page, `<!doctype html><html><head><meta charset="utf-8"><style>
:root{${Object.entries(tokens).map(([key, value]) => `--${key}:${value}`).join(';')}}
body{margin:0;background:var(--surface);color:var(--text);font:13px -apple-system,system-ui,sans-serif}
button{font:inherit;border:1px solid var(--line);border-radius:6px;background:var(--surface-raised);color:var(--text);padding:4px 9px}
</style><style>${readFileSync(join(extension, 'theater.css'), 'utf8')}</style></head><body><main>
<button id="motion" aria-pressed="false" hidden>Pause motion</button>
${section}
</main><script>window.lazybox = { theme: { scheme: ${JSON.stringify(scheme)} }, on() {}, access: { review: async () => ({ shown: true }) } };</script>
<script>${readFileSync(join(extension, 'footsteps.js'), 'utf8')}</script><script>
const data = ${JSON.stringify({ agents: data.agents, touches: data.touches })};
const names = new Map(data.agents.map(agent => [agent.id, agent.name]));
const atlas = createFootsteps(() => {}, id => names.get(id) && names.get(id) !== 'Agent' ? names.get(id) : 'Unnamed agent · ' + id.slice(-8));
atlas.access(true);
atlas.observe({ touches: [] }, true);
// Fed as the Runner's ring serves it: the latest 256, a poll at a time.
for (let i = 0; i < data.touches.length; i += 64) atlas.observe({ touches: data.touches.slice(Math.max(0, i + 64 - 256), i + 64) }, false);
</script></body></html>`);
  const browser = await webkit.launch();
  try {
    const view = await browser.newPage({ viewport: { width, height: 700 }, deviceScaleFactor: 2 });
    const errors = [];
    await collectPageErrors(view, errors);
    await view.goto(pathToFileURL(page).href);
    await view.waitForTimeout(450);
    if (args.includes('--live')) await view.locator('#atlas').screenshot({ path: out.replace(/\.png$/, '-live.png') });
    await view.waitForTimeout(7200); // flares and comets settle
    await view.locator('#atlas').screenshot({ path: out });
    const map = view.locator('#atlas-map');
    console.log(`${out}\n  ${data.touches.length} touches, ${await map.getAttribute('data-stars')} files in ${await map.getAttribute('data-groups')} folders, ${data.agents.length} sub-agents` + (data.outside ? `, ${data.outside} outside the working directory dropped` : ''));
    await drainPageErrors(errors);
    if (errors.length) { console.error('Page errors:\n' + errors.map(String).join('\n')); process.exitCode = 1; }
  } finally { await browser.close(); }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) await main();
