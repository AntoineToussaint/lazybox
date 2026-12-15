// The theater's geometry: where things go, with no page to draw them on.
// The drawings paint what these functions place, and node tests the rules
// they promise (scripts/theater-geometry.test.mjs).

// The first of boxes that lies inside bounds, on none of the taken boxes and
// in none of the blocked circles; -1 when none does. A label claims its box,
// and a later one moves or goes unsaid: words never sit on other words.
function firstFit(boxes, bounds, taken, blocked = []) {
  const { left = 0, top = 0, right, bottom } = bounds;
  return boxes.findIndex(box => box.x >= left && box.x + box.w <= right && box.y >= top && box.y + box.h <= bottom &&
    !taken.some(o => box.x < o.x + o.w && o.x < box.x + box.w && box.y < o.y + o.h && o.y < box.y + box.h) &&
    !blocked.some(o => { const nx = Math.max(box.x, Math.min(o.x, box.x + box.w)), ny = Math.max(box.y, Math.min(o.y, box.y + box.h)); return (o.x - nx) ** 2 + (o.y - ny) ** 2 < o.r * o.r; }));
}

// The last `keep` steps of a path, marked when steps were left out.
function pathTail(path, keep = 2) {
  const parts = path.split('/');
  return parts.length > keep ? '…/' + parts.slice(-keep).join('/') : path;
}

// How a folder may be said on the map, longest first. A long step is clipped
// and a long path loses its middle.
function folderWordings(path) {
  if (!path) return ['top level'];
  const parts = path.split('/').map(part => part.length > 20 ? part.slice(0, 17) + '…' : part), last = parts.at(-1), whole = parts.join('/');
  const ends = parts[0] + '/…/' + last, start = parts.length > 3 ? parts[0] + '/' + parts[1] + '/…/' + last : ends;
  if (parts.length < 3) return parts.length === 1 ? [whole] : [whole, '…/' + last];
  return [...new Set([whole.length <= 34 ? whole : start.length <= 34 ? start : ends, ends, '…/' + parts.at(-2) + '/' + last, '…/' + last])];
}

// Footsteps: the map of the files the agents touch. It follows the folder
// tree of those files alone. The folders every file shares are the root at the
// centre; a chain of folders with nothing else in it is one step; each folder
// that holds touched files is a cluster on a track around the map, in tree
// order, so neighbours are siblings. What it promises, and the test holds it
// to:
//
//   - No two clusters overlap, and each lies inside the map. When there are
//     too many folders for that, clusters first draw their files closer
//     together; then the deepest folders are drawn inside their parent until
//     the rest fit. A cluster says how many `folders` it holds, and the plan
//     how many are `folded`, with no cluster of their own.
//   - No two clusters can be labelled alike: a wording that two folders share
//     is not offered to either.
//   - Every file has one place (`at`).
function layoutFootsteps(paths, { w, h }) {
  // The distances between a cluster's files that are tried, widest first.
  const SPACINGS = [9, 7.5, 6, 5], PAD = 4, GAP = 10, MAX_REACH = 64;
  // The track is a running track, not an ellipse: two straights joined by
  // half circles, so it never turns tighter than its own half height. On an
  // ellipse a wide map's ends are so tight that neighbours there collide.
  const cx = w / 2, cy = h / 2, turn = Math.min(Math.max(120, w / 2 - Math.min(205, w * 0.27)), Math.max(70, h / 2 - 84));
  const straight = Math.max(0, w / 2 - Math.min(205, w * 0.27) - turn), lap = 4 * straight + 2 * Math.PI * turn;
  const plan = { root: '', groups: [], joints: [], links: [], cx, cy, at: new Map(), folded: 0 };
  if (!paths.length) return plan;

  const dirs = paths.map(path => path.split('/').slice(0, -1));
  let shared = dirs[0];
  for (const dir of dirs) { let i = 0; while (i < shared.length && dir[i] === shared[i]) i++; shared = shared.slice(0, i); }
  const top = { name: shared.join('/'), children: new Map(), files: [], folders: 0 };
  plan.root = top.name;
  paths.forEach((path, index) => {
    let node = top;
    for (const part of dirs[index].slice(shared.length)) {
      if (!node.children.has(part)) node.children.set(part, { name: part, children: new Map(), files: [], folders: 0 });
      node = node.children.get(part);
    }
    node.files.push(path);
  });
  const squash = node => {
    for (const [key, child] of node.children) {
      let next = child;
      while (!next.files.length && next.children.size === 1) { const only = [...next.children.values()][0]; only.name = next.name + '/' + only.name; next = only; }
      node.children.set(key, next);
      squash(next);
    }
  };
  let spacing = SPACINGS[0];
  const reach = node => Math.min(spacing * Math.sqrt(node.files.length), MAX_REACH) + PAD;
  // How many folders' files a node's cluster holds: its own, and those folded into it.
  const holds = node => node.folders || (node.files.length ? 1 : 0);
  // The room a subtree's clusters need along the ellipse.
  const weigh = node => { node.weight = (node.files.length ? 2 * reach(node) + GAP : 0) + [...node.children.values()].reduce((sum, child) => sum + weigh(child), 0); return node.weight; };
  const height = node => 1 + Math.max(0, ...[...node.children.values()].map(height));
  // The point a share (0 to 1) of the way round the track, clockwise from the
  // middle of the top straight, and `out` of the way there from the centre.
  const spot = (share, out) => {
    let d = ((share % 1) + 1) % 1 * lap, x, y;
    const half = Math.PI * turn;
    if (d < straight) [x, y] = [d, -turn];
    else if ((d -= straight) < half) [x, y] = [straight + Math.sin(d / turn) * turn, -Math.cos(d / turn) * turn];
    else if ((d -= half) < 2 * straight) [x, y] = [straight - d, turn];
    else if ((d -= 2 * straight) < half) [x, y] = [-straight - Math.sin(d / turn) * turn, Math.cos(d / turn) * turn];
    else [x, y] = [d - half - straight, -turn];
    return { x: cx + x * out, y: cy + y * out };
  };

  let groups, joints, links;
  const place = () => {
    squash(top); weigh(top);
    const levels = height(top);
    groups = []; joints = []; links = [];
    const walk = (node, from, to, level, parent, trail) => {
      const path = node === top ? '' : trail ? trail + '/' + node.name : node.name;
      const here = node === top ? { x: cx, y: cy } : spot((from + to) / 2, 0.5 * level / Math.max(1, levels - 1));
      const branches = node.children.size + (node.files.length ? 1 : 0);
      const joint = node === top || branches > 1 ? here : null, anchor = joint || parent;
      if (joint && node !== top) { joints.push(joint); links.push([parent, joint]); }
      let cursor = from;
      const span = to - from;
      if (node.files.length) {
        const share = span * (2 * reach(node) + GAP) / node.weight;
        const group = { ...spot(cursor + share / 2, 1), path, files: node.files, count: node.files.length, folders: holds(node), reach: reach(node) };
        groups.push(group); links.push([anchor, group]);
        cursor += share;
      }
      for (const child of node.children.values()) { const share = span * child.weight / node.weight; walk(child, cursor, cursor + share, level + 1, anchor, path); cursor += share; }
    };
    walk(top, 0, 1, 0, null, '');
    // Room along the track is not yet room on the map: in a turn two
    // neighbours are closer than the track between them is long.
    return top.weight <= lap && groups.every((a, i) => groups.every((b, j) => j <= i || Math.hypot(a.x - b.x, a.y - b.y) >= a.reach + b.reach));
  };
  // Too many folders, however close their files are drawn: the deepest folder
  // that still has folders in it takes their files (the one with the fewest,
  // so the least is hidden), until what is left fits. A lone cluster always
  // does.
  const fold = () => {
    let pick = null;
    const visit = (node, depth) => {
      if (!node.children.size) return node.files.length;
      const files = node.files.length + [...node.children.values()].reduce((sum, child) => sum + visit(child, depth + 1), 0);
      if (!pick || depth > pick.depth || (depth === pick.depth && files < pick.files)) pick = { node, depth, files };
      return files;
    };
    visit(top, 0);
    const into = pick.node;
    into.folders = holds(into);
    const gather = node => { for (const child of node.children.values()) { gather(child); into.folders += holds(child); into.files.push(...child.files); } };
    gather(into);
    pick.node.children.clear();
  };
  const shown = () => { let n = 0; const count = node => { n += node.files.length ? 1 : 0; node.children.forEach(count); }; count(top); return n; };
  const before = shown();
  while (!SPACINGS.some(tried => place(spacing = tried))) fold();
  plan.folded = before - groups.length;

  // A wording two folders would share is offered to neither; the path whole,
  // which only one has, is what is left.
  const offers = groups.map(group => folderWordings(group.path)), uses = new Map();
  for (const wording of offers.flat()) uses.set(wording, (uses.get(wording) || 0) + 1);
  groups.forEach((group, index) => {
    const own = offers[index].filter(wording => uses.get(wording) === 1);
    group.labels = own.length ? own : [group.path];
    // A sunflower of files around the cluster's centre, in the order found.
    const spread = group.count > 1 ? (group.reach - PAD) / Math.sqrt(group.count) : 0;
    group.files.forEach((path, i) => { const r = spread * Math.sqrt(i + 0.6), t = i * 2.399963; plan.at.set(path, { x: group.x + Math.cos(t) * r, y: group.y + Math.sin(t) * r }); });
  });
  return Object.assign(plan, { groups, joints, links });
}
