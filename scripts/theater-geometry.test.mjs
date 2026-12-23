// Agent Theater's geometry (examples/agent-theater/geometry.js): what the
// Footsteps map promises of its layout, held without a browser. The panel
// loads the file as a plain script, so it is run here the same way.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

const source = readFileSync(new URL('../services/runner/code/internal/power/extensions/examples/agent-theater/geometry.js', import.meta.url), 'utf8');
const { layoutFootsteps, firstFit, folderWordings, pathTail } = new Function(`${source}\nreturn { layoutFootsteps, firstFit, folderWordings, pathTail };`)();

const sizes = [{ w: 900, h: 460 }, { w: 640, h: 460 }, { w: 1400, h: 460 }, { w: 390, h: 365 }];
/** Services with the same inner folders: the names that are easiest to confuse. */
const services = (count, files) => Array.from({ length: count }, (_, s) => ['src/core', 'src/core/handlers', 'tests'].flatMap(folder =>
  Array.from({ length: files }, (_, f) => `backend/services/service_${s}/${folder}/file_${f}.py`))).flat();
const pairs = list => list.flatMap((a, i) => list.slice(i + 1).map(b => [a, b]));

/** The promises of geometry.js, for any set of paths. */
function holds(paths, size) {
  const plan = layoutFootsteps(paths, size);
  for (const [a, b] of pairs(plan.groups)) {
    assert.ok(Math.hypot(a.x - b.x, a.y - b.y) >= a.reach + b.reach, `${a.path || 'top'} overlaps ${b.path || 'top'} at ${size.w}×${size.h} with ${plan.groups.length} clusters`);
    assert.deepEqual(a.labels.filter(label => b.labels.includes(label)), [], `${a.path} and ${b.path} can be labelled alike`);
  }
  for (const group of plan.groups) {
    assert.ok(group.labels.length > 0 && group.labels.every(Boolean), `${group.path} has no label`);
    assert.ok(group.x - group.reach >= 0 && group.x + group.reach <= size.w && group.y - group.reach >= 0 && group.y + group.reach <= size.h, `${group.path} leaves the map`);
    for (const path of group.files) { const at = plan.at.get(path); assert.ok(Math.hypot(at.x - group.x, at.y - group.y) <= group.reach, `${path} lies outside its cluster`); }
  }
  assert.equal(plan.at.size, new Set(paths).size, 'every file has one place');
  assert.equal(plan.groups.reduce((sum, group) => sum + group.count, 0), paths.length, 'every file is in one cluster');
  return plan;
}

test('a few folders each get their own cluster, spread across the map', () => {
  // Real paths share a long prefix and run deep: the prefix is the root, and
  // the clusters are not piled into one corner.
  const paths = ['services/billing/src/billing_service/invoice_worker.py', 'services/billing/src/billing_service/store.py', 'services/billing/tests/test_worker.py',
    'services/gateway/src/gateway_service/tools/session_tokens.py', 'services/gateway/tests/test_session_tokens.py',
    'clients/python/src/acme_sdk/client.py', 'clients/python/src/acme_sdk/cli/commands.py', 'clients/python/tests/test_cli_admin.py',
    'libraries/metrics/src/acme_metrics/measures.py', 'libraries/metrics/tests/test_measures.py', 'tools/bench/tests/test_runner.py'].map(path => 'home/someone/work/backend/' + path);
  for (const size of sizes) {
    const plan = holds(paths, size);
    assert.equal(plan.root, 'home/someone/work/backend');
    assert.equal(plan.groups.length, 10);
    assert.equal(plan.folded, 0);
    const xs = plan.groups.map(group => group.x), ys = plan.groups.map(group => group.y);
    assert.ok(Math.max(...xs) - Math.min(...xs) >= size.w * 0.4 && Math.max(...ys) - Math.min(...ys) >= size.h * 0.4, 'the clusters span the map');
  }
});

test('more folders than fit are drawn inside their parent, never on top of each other', () => {
  for (const size of sizes) for (const [count, files] of [[15, 5], [40, 3], [100, 4], [8, 60]]) {
    const paths = services(count, files), plan = holds(paths, size);
    assert.ok(plan.groups.length >= 1 && plan.groups.length + plan.folded === count * 3, 'folded says how many folders have no cluster of their own');
    assert.equal(plan.groups.reduce((sum, group) => sum + group.folders, 0), count * 3, 'each cluster says how many folders it holds');
  }
  // 45 folders of 5 files do not fit a 900 px map: some are folded, and what is shown still holds.
  assert.ok(holds(services(15, 5), sizes[0]).folded > 0);
  // A handful fit as they are.
  assert.equal(holds(services(3, 5), sizes[0]).folded, 0);
});

test('one folder, one file, no file', () => {
  const lone = holds(['a/b/c.go'], sizes[0]);
  assert.deepEqual([lone.root, lone.groups.length, lone.groups[0].labels], ['a/b', 1, ['top level']]);
  assert.deepEqual(lone.at.get('a/b/c.go'), { x: lone.groups[0].x, y: lone.groups[0].y }, 'a lone file is its cluster\'s centre');
  const flat = holds(['README.md', 'main.go'], sizes[0]);
  assert.deepEqual([flat.root, flat.groups.length], ['', 1]);
  assert.deepEqual(holds(Array.from({ length: 1200 }, (_, i) => `src/file_${i}.go`), sizes[1]).groups.length, 1, 'a folder of 1,200 files stays one bounded cluster');
  const none = layoutFootsteps([], sizes[0]);
  assert.deepEqual([none.groups, none.links, none.at.size, none.folded], [[], [], 0, 0]);
});

test('a folder is said whole when short, and loses its middle when long', () => {
  assert.deepEqual(folderWordings(''), ['top level']);
  assert.deepEqual(folderWordings('docs'), ['docs']);
  assert.deepEqual(folderWordings('docs/guides'), ['docs/guides', '…/guides']);
  assert.deepEqual(folderWordings('services/billing/src/billing_service/handlers'), ['services/billing/…/handlers', 'services/…/handlers', '…/billing_service/handlers', '…/handlers']);
  assert.deepEqual(folderWordings('a/an_extremely_long_folder_name_here/c'), ['a/an_extremely_long…/c', 'a/…/c', '…/an_extremely_long…/c', '…/c']);
  assert.equal(pathTail('a/b/c/d', 2), '…/c/d');
  assert.equal(pathTail('c/d', 2), 'c/d');
});

test('a label takes the first place that is on the map and on nothing else', () => {
  const bounds = { left: 2, top: 2, right: 98, bottom: 98 }, box = (x, y) => ({ x, y, w: 20, h: 10 });
  assert.equal(firstFit([box(0, 0), box(10, 10)], bounds, []), 1, 'the first lies off the map');
  assert.equal(firstFit([box(10, 10), box(40, 40)], bounds, [box(15, 12)]), 1, 'the first lies on another label');
  assert.equal(firstFit([box(10, 10), box(40, 40)], bounds, [], [{ x: 35, y: 15, r: 6 }]), 1, 'the first lies on a cluster');
  assert.equal(firstFit([box(10, 10)], bounds, [], [{ x: 37, y: 15, r: 6 }]), 0, 'a cluster beside it is no obstacle');
  assert.equal(firstFit([box(10, 10)], bounds, [box(15, 12)]), -1, 'nowhere to go: it goes unsaid');
});
