#!/usr/bin/env node
// Writes services/runner/code/internal/power/retired_extensions.json: for each
// bundled example Lazybox no longer ships, the SHA-256 of every file any of
// its shipped versions had. The Runner compares an installed copy with it at
// start (power.RetireUnshipped): a copy whose every file is one Lazybox
// shipped is removed, an edited one is moved aside.
//
// Run it from the repository when an example leaves the catalog, naming it:
//   node scripts/retired-extensions.mjs [id …]
// The ids already listed are kept and recomputed from the history of main.
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { readFileSync, writeFileSync, existsSync } from 'node:fs';

const examples = 'services/runner/code/internal/power/extensions/examples';
const starter = 'services/runner/code/internal/power/extensions/starter';
const out = 'services/runner/code/internal/power/retired_extensions.json';
const ref = process.env.RETIRED_EXTENSIONS_REF || 'origin/main';

const git = (...args) => execFileSync('git', args, { encoding: 'buffer', maxBuffer: 64 << 20 });
const text = (...args) => git(...args).toString('utf8');

// Every file (path → set of SHA-256) a folder held, at every commit of ref that touched it.
function shipped(dir) {
  const files = new Map();
  const commits = text('log', '--format=%H', ref, '--', dir).split('\n').filter(Boolean);
  for (const commit of commits) {
    for (const line of text('ls-tree', '-r', commit, '--', dir).split('\n').filter(Boolean)) {
      const [meta, path] = line.split('\t');
      const blob = meta.split(' ')[2];
      const sum = createHash('sha256').update(git('cat-file', 'blob', blob)).digest('hex');
      const rel = path.slice(dir.length + 1);
      if (!files.has(rel)) files.set(rel, new Set());
      files.get(rel).add(sum);
    }
  }
  return files;
}

const current = existsSync(out) ? JSON.parse(readFileSync(out, 'utf8')) : { extensions: {} };
const ids = [...new Set([...Object.keys(current.extensions), ...process.argv.slice(2)])].sort();
const live = new Set(text('ls-tree', '--name-only', `${ref}:${examples}`).split('\n').filter(Boolean));
// What the starter ever wrote is not evidence of the example: a person's own
// extension started from it under the same id shares those bytes.
const starterSums = new Set([...shipped(starter).values()].flatMap(set => [...set]));
const result = { extensions: {} };
for (const id of ids) {
  if (live.has(id)) throw new Error(`${id} is still in the catalog on ${ref}`);
  const files = shipped(`${examples}/${id}`);
  if (files.size === 0) throw new Error(`${id} was never a bundled example on ${ref}`);
  const entry = { files: {}, starterShared: [] };
  for (const [path, sums] of [...files].sort(([a], [b]) => a.localeCompare(b))) {
    entry.files[path] = [...sums].sort();
    for (const sum of sums) if (starterSums.has(sum)) entry.starterShared.push(sum);
  }
  entry.starterShared.sort();
  result.extensions[id] = entry;
}
writeFileSync(out, JSON.stringify(result, null, 1) + '\n');
console.log(`${out}: ${ids.length} retired extensions`);
