#!/usr/bin/env node
// Writes services/runner/code/internal/power/shipped_extensions.json: every
// version of every bundled example in main and this build’s ancestry, still shipped or
// retired, by the SHA-256 of each of its files. The Runner compares an
// installed copy with it at start:
//   - power.RefreshShipped replaces an unedited copy of an older version of an
//     example it still ships with the current one, and marks an edited one;
//   - power.RetireUnshipped removes a copy of an example it no longer ships.
//
// A version is the example’s folder at a commit of main or HEAD (source installs
// may ship branch builds), plus the folder as it is in this
// checkout: the files this build embeds always count as a shipped version.
//
// Run it from the repository whenever an example changes, is added or leaves
// the catalog (internal/power's TestShippedCatalogIsCurrent says so), after
// rebasing on main:
//   node scripts/shipped-extensions.mjs
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { readFileSync, readdirSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';

const examples = 'services/runner/code/internal/power/extensions/examples';
const starter = 'services/runner/code/internal/power/extensions/starter';
const out = 'services/runner/code/internal/power/shipped_extensions.json';
const refs = process.env.SHIPPED_EXTENSIONS_REF ? [process.env.SHIPPED_EXTENSIONS_REF] : ['origin/main', 'HEAD'];

const git = (...args) => execFileSync('git', args, { encoding: 'buffer', maxBuffer: 64 << 20 });
const text = (...args) => git(...args).toString('utf8');
const sha = data => createHash('sha256').update(data).digest('hex');
// What go:embed leaves out (a name starting with "." or "_"), Lazybox never shipped.
const embedded = rel => rel.split('/').every(part => !part.startsWith('.') && !part.startsWith('_'));

// The folder at each commit of ref that touched it, oldest first: path → SHA-256.
function history(dir) {
  const versions = [];
  // Follow both sides of merges: a release can have shipped a version that
  // a later merge removed, and Git's default path simplification hides it.
  const commits = text('log', '--full-history', '--reverse', '--format=%H', ...refs, '--', dir).split('\n').filter(Boolean);
  for (const commit of commits) {
    const files = {};
    for (const line of text('ls-tree', '-r', commit, '--', dir).split('\n').filter(Boolean)) {
      const [meta, path] = line.split('\t');
      const rel = path.slice(dir.length + 1);
      if (embedded(rel)) files[rel] = sha(git('cat-file', 'blob', meta.split(' ')[2]));
    }
    if (Object.keys(files).length) versions.push(files);
  }
  return versions;
}

// The folder in this checkout, as this build embeds it.
function checkout(dir) {
  const files = {};
  for (const rel of readdirSync(dir, { recursive: true, withFileTypes: true }).filter(e => e.isFile()).map(e => join(e.parentPath ?? e.path, e.name).slice(dir.length + 1))) {
    if (embedded(rel)) files[rel] = sha(readFileSync(join(dir, rel)));
  }
  return files;
}

const key = files => JSON.stringify(Object.entries(files).sort(([a], [b]) => a.localeCompare(b)));
const live = readdirSync(examples, { withFileTypes: true }).filter(e => e.isDirectory()).map(e => e.name);
const ever = text('log', '--format=', '--name-only', ...refs, '--', examples).split('\n').filter(Boolean)
  .map(path => path.slice(examples.length + 1).split('/')[0]);
const ids = [...new Set([...ever, ...live])].sort();
// What the starter ever wrote is not evidence of the example: a person's own
// extension started from it under the same id shares those bytes.
const starterSums = new Set(history(starter).flatMap(files => Object.values(files)));
const result = { extensions: {} };
for (const id of ids) {
  const dir = `${examples}/${id}`;
  const all = history(dir);
  if (live.includes(id)) all.push(checkout(dir));
  const seen = new Set(), versions = [];
  for (const files of all) if (!seen.has(key(files))) { seen.add(key(files)); versions.push(files); }
  if (!versions.length) throw new Error(`${id} was never a bundled example on ${refs.join(', ')}`);
  const sums = {};
  for (const files of versions) for (const [path, sum] of Object.entries(files)) (sums[path] ??= new Set()).add(sum);
  const entry = { files: {}, starterShared: [], versions: [] };
  for (const path of Object.keys(sums).sort()) entry.files[path] = [...sums[path]].sort();
  entry.starterShared = [...new Set(Object.values(entry.files).flat().filter(sum => starterSums.has(sum)))].sort();
  // A version names, for each of its files, the index of its sum in files.
  entry.versions = versions.map(files => Object.fromEntries(Object.keys(files).sort().map(path => [path, entry.files[path].indexOf(files[path])])));
  result.extensions[id] = entry;
}
writeFileSync(out, JSON.stringify(result, null, 1) + '\n');
console.log(`${out}: ${ids.length} examples, ${ids.filter(id => !live.includes(id)).length} of them retired`);
