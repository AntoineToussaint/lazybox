#!/usr/bin/env node
// Rebuilds the file touches of a recorded Claude Code conversation, to look at
// Agent Theater's Footsteps map with real paths before shipping a change to
// it. Invented paths hide what real ones do: a long shared prefix, six folders
// deep, dozens of folders.
//
//   node --import tsx scripts/conversation-touches.mjs <conversation> > .cache/touches.json
//   npm run review:extensions -- agent-theater --touches .cache/touches.json
//
// <conversation> is the folder beside a conversation's <id>.jsonl, holding its
// subagents/*.jsonl. The second command draws them in the real panel, with the
// app's own frame and theme, and saves .cache/extension-review/agent-theater-footsteps.png.
//
// Claude only: it reads Claude Code's transcripts, and which calls name a file
// is the Claude worker's own rule (toolFiles). Paths are made relative to the
// conversation's working directory and one outside it is dropped, as the
// Runner serves them. The output holds real paths: keep it out of the tree.
import { existsSync, readFileSync, readdirSync } from 'node:fs';
import { isAbsolute, join, relative, resolve, sep } from 'node:path';
import { toolFiles } from '../workers/claude-sdk/src/status.ts';

const rows = file => readFileSync(file, 'utf8').split('\n').flatMap(line => { try { return line ? [JSON.parse(line)] : []; } catch { return []; } });

const conversation = process.argv[2] && resolve(process.argv[2]);
if (!conversation || !existsSync(conversation + '.jsonl')) { console.error('Give the folder beside a recorded conversation\'s <id>.jsonl (see the header of this file).'); process.exit(2); }
let cwd = '', outside = 0;
const names = new Map(), described = new Map(), events = [];
for (const row of rows(conversation + '.jsonl')) {
  cwd ||= row.cwd || '';
  const content = Array.isArray(row.message?.content) ? row.message.content : [];
  for (const block of content) if (block.type === 'tool_use' && (block.name === 'Agent' || block.name === 'Task')) described.set(block.id, block.input?.description || '');
  if (row.toolUseResult?.agentId) for (const block of content) if (block.type === 'tool_result' && described.has(block.tool_use_id)) names.set(row.toolUseResult.agentId, described.get(block.tool_use_id));
}
const collect = (file, agentId) => {
  for (const row of rows(file)) {
    if (row.message?.role !== 'assistant' || !Array.isArray(row.message.content)) continue;
    for (const block of row.message.content) for (const { path, kind } of block.type === 'tool_use' ? toolFiles(block.name, block.input).files || [] : []) {
      const inside = relative(cwd, isAbsolute(path) ? path : join(cwd, path));
      if (!inside || inside === '..' || inside.startsWith('..' + sep)) { outside++; continue; }
      events.push({ at: Date.parse(row.timestamp) || 0, agentId, kind, path: inside.split(sep).join('/') });
    }
  }
};
collect(conversation + '.jsonl', 'root');
const subagents = join(conversation, 'subagents');
if (existsSync(subagents)) for (const file of readdirSync(subagents).filter(name => name.endsWith('.jsonl')).sort()) collect(join(subagents, file), file.replace(/^agent-/, '').replace(/\.jsonl$/, ''));
events.sort((a, b) => a.at - b.at);
const touches = events.map((event, index) => ({ sequence: index + 1, ...event }));
const agents = [...new Set(touches.map(touch => touch.agentId))].filter(id => id !== 'root').map(id => ({ id, name: names.get(id) || '' }));
console.error(`${touches.length} touches of ${new Set(touches.map(touch => touch.path)).size} files by ${agents.length} sub-agents` + (outside ? `; ${outside} outside the working directory dropped` : ''));
process.stdout.write(JSON.stringify({ agents, touches }) + '\n');
