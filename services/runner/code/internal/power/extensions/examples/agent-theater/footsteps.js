// Footsteps: a map of the code the agents are working in, drawn from the
// folder tree of the files they touch. Each folder that holds a touched file
// is a labelled cluster of stars around the map; branches join clusters under
// the folder they share, and the part of the path every file has in common is
// the root at the centre. Reads are cool, edits are warm and stay warm; a
// comet follows each agent from file to file and a ring names where it stands.
// A view of the live touch ring, not a journal: what happened before the
// panel opened is drawn without motion and never replayed. The list under
// the map is its accessible twin.
function createFootsteps(selectAgent, agentName) {
  const panel = document.querySelector('#atlas');
  const canvas = document.querySelector('#atlas-map');
  const ctx = canvas.getContext('2d');
  const list = document.querySelector('#atlas-list');
  const eventLabel = document.querySelector('#atlas-event');
  const selection = document.querySelector('#atlas-selection');
  const motion = document.querySelector('#motion');
  const empty = document.querySelector('#atlas-empty');
  const reduced = matchMedia('(prefers-reduced-motion: reduce)');
  const MAX_STARS = 1200, FLARE_MS = 1600, TRAIL_MS = 6000, TRAVEL_MS = 900, STANDING_MS = 180_000;
  const stars = new Map(), walkers = new Map(), hues = new Map();
  let trails = [], recent = [], lastSeq = -1, selected = '', frame = 0, hover = null, walks = 0;
  let size = { w: 900, h: 360 }, colors = {}, plan = { root: '', groups: [], joints: [], links: [] }, stale = true;

  const css = name => getComputedStyle(document.documentElement).getPropertyValue(name).trim();
  const readColors = () => { colors = { read: css('--accent') || '#8ab4ff', edit: css('--warn') || '#e8a33d', muted: css('--text-muted') || '#888', text: css('--text') || '#ddd', line: css('--line') || '#333', ground: css('--surface') || '#111' }; };
  const animating = () => !reduced.matches && !document.hidden && panel.open && motion.getAttribute('aria-pressed') !== 'true';
  const name = id => id === 'root' ? 'Main agent' : agentName(id) || 'An agent';
  const short = path => { const parts = path.split('/'); return parts.length > 3 ? '…/' + parts.slice(-3).join('/') : path; };
  const tail = (path, keep = 2) => { const parts = path.split('/'); return parts.length > keep ? '…/' + parts.slice(-keep).join('/') : path; };
  // A folder's name on the map: whole when short, else its first and last steps, so two "tests" never read alike.
  const clip = part => part.length > 20 ? part.slice(0, 17) + '…' : part;
  const folder = path => {
    const parts = path.split('/').map(clip);
    if (parts.join('/').length <= 34 || parts.length < 3) return parts.join('/');
    const two = parts[0] + '/' + parts[1] + '/…/' + parts[parts.length - 1];
    return two.length <= 34 && parts.length > 3 ? two : parts[0] + '/…/' + parts[parts.length - 1];
  };
  const ago = at => { const s = Math.max(0, Math.round((Date.now() - at) / 1000)); return s < 60 ? s + 's ago' : s < 3600 ? Math.floor(s / 60) + 'm ago' : Math.floor(s / 3600) + 'h ago'; };
  function hue(agentId) {
    if (agentId === 'root') return colors.read;
    if (!hues.has(agentId)) hues.set(agentId, (205 + hues.size * 53) % 360);
    return `hsl(${hues.get(agentId)} 85% ${lazybox.theme?.scheme === 'light' ? 40 : 68}%)`;
  }

  // The map follows the folder tree of the touched files alone. The folders
  // every file shares are the root; a chain of folders with nothing else in it
  // is one step; each folder that holds touched files is a cluster. Clusters
  // sit evenly around the map in tree order, so neighbours are siblings.
  function layout() {
    stale = false;
    const { w, h } = size, cx = w / 2, cy = h / 2, rx = Math.max(120, w / 2 - Math.min(205, w * 0.27)), ry = Math.max(70, h / 2 - 84);
    const all = [...stars.values()];
    if (!all.length) { plan = { root: '', groups: [], joints: [], links: [] }; return; }
    const dirs = all.map(star => star.path.split('/').slice(0, -1));
    let shared = dirs[0];
    for (const dir of dirs) { let i = 0; while (i < shared.length && dir[i] === shared[i]) i++; shared = shared.slice(0, i); }
    const top = { name: shared.join('/'), children: new Map(), files: [] };
    all.forEach((star, index) => {
      let node = top;
      for (const part of dirs[index].slice(shared.length)) {
        if (!node.children.has(part)) node.children.set(part, { name: part, children: new Map(), files: [] });
        node = node.children.get(part);
      }
      node.files.push(star);
    });
    const squash = node => {
      for (const [key, child] of node.children) {
        let next = child;
        while (!next.files.length && next.children.size === 1) { const only = [...next.children.values()][0]; only.name = next.name + '/' + only.name; next = only; }
        node.children.set(key, next);
        squash(next);
      }
    };
    squash(top);
    const weigh = node => { node.weight = (node.files.length ? node.files.length + 2 : 0) + [...node.children.values()].reduce((sum, child) => sum + weigh(child), 0); return node.weight; };
    weigh(top);
    const height = node => 1 + Math.max(0, ...[...node.children.values()].map(height));
    const levels = height(top);
    // Even spacing along the ellipse's edge, not by angle: a wide map would
    // otherwise crowd its left and right tips.
    const STEPS = 360, arc = [0];
    for (let i = 1; i <= STEPS; i++) { const a = (i - 0.5) / STEPS * Math.PI * 2; arc.push(arc[i - 1] + Math.hypot(rx * Math.sin(a), ry * Math.cos(a))); }
    const angleAt = share => {
      const want = ((share % 1) + 1) % 1 * arc[STEPS];
      let i = 1; while (i < STEPS && arc[i] < want) i++;
      return -Math.PI / 2 + ((i - 1 + (want - arc[i - 1]) / (arc[i] - arc[i - 1] || 1)) / STEPS) * Math.PI * 2;
    };
    const groups = [], joints = [], links = [];
    const spot = (share, reach) => { const a = angleAt(share); return { x: cx + Math.cos(a) * rx * reach, y: cy + Math.sin(a) * ry * reach, a }; };
    const place = (node, from, to, level, parent, trail = '') => {
      const path = node === top ? '' : trail ? trail + '/' + node.name : node.name;
      const here = node === top ? { x: cx, y: cy, a: 0 } : spot((from + to) / 2, 0.5 * level / Math.max(1, levels - 1));
      const branches = node.children.size + (node.files.length ? 1 : 0);
      const joint = node === top || branches > 1 ? { ...here, label: node === top ? '' : node.name } : null;
      const anchor = joint || parent;
      if (joint && node !== top) { joints.push(joint); links.push([parent, joint]); }
      let cursor = from;
      const span = to - from;
      if (node.files.length) {
        const share = span * (node.files.length + 2) / node.weight, at = spot(cursor + share / 2, 1);
        // The same folder said three ways, longest first: a label is shortened before it is moved off its side.
        const parts = path.split('/').map(clip);
        const said = path ? [...new Set([folder(path), parts.length > 2 ? parts[0] + '/…/' + parts[parts.length - 1] : folder(path), parts.length > 1 ? '…/' + parts[parts.length - 1] : parts[0]])] : ['top level'];
        const group = { ...at, labels: said, files: node.files, reach: 9 * Math.sqrt(node.files.length) + 4 };
        groups.push(group); links.push([anchor, group]);
        // A sunflower of stars around the cluster's centre, in the order found.
        node.files.forEach((star, index) => {
          const r = node.files.length === 1 ? 0 : 9 * Math.sqrt(index + 0.6), t = index * 2.399963;
          star.tx = at.x + Math.cos(t) * r; star.ty = at.y + Math.sin(t) * r;
          if (star.x === undefined || !animating()) { star.x = star.tx; star.y = star.ty; }
        });
        cursor += share;
      }
      for (const child of node.children.values()) { const share = span * child.weight / node.weight; place(child, cursor, cursor + share, level + 1, anchor, path); cursor += share; }
    };
    place(top, 0, 1, 0, null);
    plan = { root: top.name, groups, joints, links, cx, cy };
    // For a test: how many clusters there are, and how much of the map's width they span.
    const xs = groups.map(group => group.x);
    canvas.dataset.groups = String(groups.length);
    canvas.dataset.spread = groups.length > 1 ? ((Math.max(...xs) - Math.min(...xs)) / w).toFixed(2) : '0';
    canvas.dataset.first = Math.round(all[0].tx) + ',' + Math.round(all[0].ty);
  }

  function reset() {
    stars.clear(); walkers.clear(); hues.clear();
    trails = []; recent = []; lastSeq = -1; hover = null; walks = 0; stale = true;
    selection.textContent = '';
    eventLabel.textContent = 'Watching for file activity.';
    empty.hidden = false;
    renderList(); schedule();
  }

  function observe(next, changed) {
    if (changed) reset();
    const touches = next.touches || [];
    const top = touches.length ? touches[touches.length - 1].sequence : 0;
    const baseline = lastSeq < 0;
    // The Runner's count starts over when it restarts: what it holds is new.
    if (top < lastSeq) lastSeq = 0;
    const now = performance.now(), lively = animating();
    let latest = null;
    for (const touch of touches) {
      if (!baseline && touch.sequence <= lastSeq) continue;
      let star = stars.get(touch.path);
      if (!star) {
        if (stars.size >= MAX_STARS) stars.delete(stars.keys().next().value);
        stars.set(touch.path, star = { path: touch.path, count: 0, edited: false, flare: 0 });
        stale = true;
      }
      star.count++;
      star.edited ||= touch.kind === 'edit';
      star.agent = touch.agentId;
      star.kind = touch.kind;
      star.at = touch.at;
      const from = walkers.get(touch.agentId);
      walkers.set(touch.agentId, star);
      if (baseline) continue; // Opening a snapshot is not live traffic.
      latest = touch;
      if (!lively) continue;
      star.flare = now;
      star.flareKind = touch.kind;
      if (from && from !== star) { trails.push({ from, to: star, agent: touch.agentId, start: now }); walks++; }
    }
    lastSeq = Math.max(lastSeq, top, 0);
    recent = touches.slice(-8).reverse();
    if (latest) say(eventLabel, `${name(latest.agentId)} ${latest.kind === 'edit' ? 'changed' : 'read'} ${latest.path}`);
    if (baseline && stars.size) say(eventLabel, `${stars.size} ${stars.size === 1 ? 'file' : 'files'} touched before you opened this. New activity will animate.`);
    canvas.dataset.stars = String(stars.size);
    canvas.dataset.walks = String(walks);
    empty.hidden = stars.size > 0;
    renderList();
    schedule();
  }

  function renderList() {
    const key = recent.map(touch => touch.sequence).join(',');
    if (list.dataset.key !== key) {
      list.dataset.key = key;
      list.replaceChildren(...recent.map(touch => {
        const item = document.createElement('li');
        const row = document.createElement('button');
        row.type = 'button';
        row.className = 'atlas-row';
        row.dataset.kind = touch.kind;
        row.dataset.agent = touch.agentId;
        const path = document.createElement('span'); path.className = 'atlas-path'; path.textContent = short(touch.path); path.title = touch.path;
        const who = document.createElement('span'); who.className = 'atlas-who';
        row.append(path, who);
        row.addEventListener('click', () => {
          const star = stars.get(touch.path);
          if (star && animating()) { star.flare = performance.now(); star.flareKind = touch.kind; schedule(); }
          describe(star);
          selectAgent(touch.agentId);
        });
        item.append(row);
        return item;
      }));
    }
    [...list.children].forEach((item, index) => {
      const touch = recent[index], row = item.firstElementChild;
      const label = `${name(touch.agentId)} ${touch.kind === 'edit' ? 'changed' : 'read'} it ${ago(touch.at)}`;
      if (row.lastElementChild.textContent !== label) row.lastElementChild.textContent = label;
      row.setAttribute('aria-label', `${touch.path} — ${label}`);
    });
  }

  // One line each, cut with an ellipsis: the whole text is the tooltip.
  const say = (node, text) => { node.textContent = text; node.title = text; };
  function describe(star) {
    say(selection, star ? `${star.path} · ${star.count} ${star.count === 1 ? 'touch' : 'touches'} · last ${star.kind === 'edit' ? 'changed' : 'read'} by ${name(star.agent)}` : '');
  }

  function draw() {
    frame = 0;
    if (stale) layout();
    const now = performance.now(), lively = animating(), { w, h } = size;
    ctx.clearRect(0, 0, w, h);
    ctx.shadowBlur = 0;
    const font = getComputedStyle(document.body).fontFamily || 'sans-serif';
    // Words never sit on other words: each claims its box, a later one moves or goes unsaid.
    const taken = [], blobs = [];
    const fits = box => box.x >= 2 && box.x + box.w <= w - 2 && box.y >= 2 && box.y + box.h <= h - 2 &&
      !taken.some(o => box.x < o.x + o.w && o.x < box.x + box.w && box.y < o.y + o.h && o.y < box.y + box.h) &&
      !blobs.some(o => { const nx = Math.max(box.x, Math.min(o.x, box.x + box.w)), ny = Math.max(box.y, Math.min(o.y, box.y + box.h)); return (o.x - nx) ** 2 + (o.y - ny) ** 2 < o.r * o.r; });
    const write = (text, spots, color, weight = '500', sizePx = 11) => {
      ctx.font = `${weight} ${sizePx}px ${font}`;
      const width = ctx.measureText(text).width;
      for (const [x, y, align] of spots) {
        const box = { x: (align === 'right' ? x - width : align === 'center' ? x - width / 2 : x) - 3, y: y - sizePx / 2 - 3, w: width + 6, h: sizePx + 6 };
        if (!fits(box)) continue;
        taken.push(box);
        ctx.textAlign = align; ctx.textBaseline = 'middle';
        ctx.lineJoin = 'round'; ctx.lineWidth = 3.5; ctx.strokeStyle = colors.ground; ctx.globalAlpha = 1; ctx.strokeText(text, x, y);
        ctx.fillStyle = color; ctx.fillText(text, x, y);
        return { x, y, align, box, moved: spots.indexOf(spots.find(spot => spot[0] === x && spot[1] === y)) > 0 };
      }
      return null;
    };
    let alive = false;
    // Stars drift to their place when the tree makes room for a new file.
    for (const star of stars.values()) {
      if (star.tx === undefined) continue;
      const dx = star.tx - star.x, dy = star.ty - star.y;
      if (!lively || Math.abs(dx) + Math.abs(dy) < 0.4) { star.x = star.tx; star.y = star.ty; } else { star.x += dx * 0.2; star.y += dy * 0.2; alive = true; }
    }
    // The branches: the root, the folders clusters share, and each cluster.
    ctx.strokeStyle = colors.muted; ctx.lineWidth = 1;
    for (const [from, to] of plan.links) {
      if (!from) continue;
      ctx.globalAlpha = 0.3;
      ctx.beginPath(); ctx.moveTo(from.x, from.y);
      ctx.quadraticCurveTo((from.x + to.x) / 2 + (plan.cx - (from.x + to.x) / 2) * 0.18, (from.y + to.y) / 2 + (plan.cy - (from.y + to.y) / 2) * 0.18, to.x, to.y);
      ctx.stroke();
    }
    ctx.fillStyle = colors.muted;
    for (const joint of [{ x: plan.cx, y: plan.cy }, ...plan.joints]) {
      if (!plan.groups.length) break;
      ctx.globalAlpha = 0.75; ctx.beginPath(); ctx.arc(joint.x, joint.y, 2.4, 0, Math.PI * 2); ctx.fill();
    }
    // The walks: a comet from the agent's last file to this one, then a fading thread.
    trails = lively ? trails.filter(trail => now - trail.start < TRAIL_MS && stars.get(trail.from.path) === trail.from && stars.get(trail.to.path) === trail.to) : [];
    for (const trail of trails) {
      const age = now - trail.start, travel = Math.min(1, age / TRAVEL_MS);
      const x0 = trail.from.x, y0 = trail.from.y, x1 = trail.to.x, y1 = trail.to.y;
      const mx = (x0 + x1) / 2 + (plan.cx - (x0 + x1) / 2) * 0.3, my = (y0 + y1) / 2 + (plan.cy - (y0 + y1) / 2) * 0.3;
      const point = t => [(1 - t) * (1 - t) * x0 + 2 * (1 - t) * t * mx + t * t * x1, (1 - t) * (1 - t) * y0 + 2 * (1 - t) * t * my + t * t * y1];
      ctx.strokeStyle = hue(trail.agent);
      ctx.lineWidth = 1.4;
      ctx.globalAlpha = travel < 1 ? 0.85 : Math.max(0, 0.5 * (1 - (age - TRAVEL_MS) / (TRAIL_MS - TRAVEL_MS)));
      ctx.beginPath(); ctx.moveTo(x0, y0);
      for (let step = 1; step <= 18; step++) { const [x, y] = point(travel * step / 18); ctx.lineTo(x, y); }
      ctx.stroke();
      if (travel < 1) {
        const [x, y] = point(travel);
        ctx.globalAlpha = 1; ctx.fillStyle = hue(trail.agent); ctx.shadowColor = hue(trail.agent); ctx.shadowBlur = 10;
        ctx.beginPath(); ctx.arc(x, y, 3, 0, Math.PI * 2); ctx.fill();
        ctx.shadowBlur = 0;
      }
      alive = true;
    }
    // The stars: a soft glow for what was touched, a flare for what is touched now.
    for (const star of stars.values()) {
      if (star.x === undefined) continue;
      const { x, y } = star, color = star.edited ? colors.edit : colors.read;
      const ember = 3 + Math.min(2.5, Math.log2(star.count + 1) * 0.8);
      const progress = lively && star.flare ? (now - star.flare) / FLARE_MS : 1;
      if (progress < 1) {
        alive = true;
        const heat = 1 - progress;
        ctx.globalAlpha = 1; ctx.fillStyle = color; ctx.shadowColor = color; ctx.shadowBlur = heat * 16;
        ctx.beginPath(); ctx.arc(x, y, ember + heat * 5, 0, Math.PI * 2); ctx.fill();
        ctx.shadowBlur = 0;
        if (star.flareKind === 'edit') {
          ctx.globalAlpha = heat * 0.7; ctx.strokeStyle = color; ctx.lineWidth = 1.4;
          ctx.beginPath(); ctx.arc(x, y, 4 + progress * 14, 0, Math.PI * 2); ctx.stroke();
        }
      } else {
        const warmth = Math.min(1, star.count / 6);
        const halo = ctx.createRadialGradient(x, y, 0, x, y, ember * 3.2);
        halo.addColorStop(0, color); halo.addColorStop(1, 'transparent');
        ctx.globalAlpha = 0.14 + warmth * 0.2; ctx.fillStyle = halo;
        ctx.beginPath(); ctx.arc(x, y, ember * 3.2, 0, Math.PI * 2); ctx.fill();
        ctx.globalAlpha = 0.85 + warmth * 0.15; ctx.fillStyle = color;
        ctx.beginPath(); ctx.arc(x, y, ember, 0, Math.PI * 2); ctx.fill();
      }
      if (star === hover || (selected && star.agent === selected)) {
        ctx.globalAlpha = star === hover ? 0.9 : 0.6; ctx.strokeStyle = star === hover ? colors.text : hue(star.agent); ctx.lineWidth = 1.2;
        ctx.beginPath(); ctx.arc(x, y, ember + 3.5, 0, Math.PI * 2); ctx.stroke();
      }
    }
    // Where each agent stands: a ring on its last file, while the touch is recent.
    const standing = [...walkers].filter(([, star]) => stars.get(star.path) === star && star.x !== undefined && Date.now() - star.at < STANDING_MS);
    for (const [agentId, star] of standing) {
      ctx.globalAlpha = 1; ctx.strokeStyle = hue(agentId); ctx.lineWidth = 2;
      ctx.beginPath(); ctx.arc(star.x, star.y, 9, 0, Math.PI * 2); ctx.stroke();
    }
    // The words, most useful first: the folders, then who stands where, then the root.
    for (const group of plan.groups) blobs.push({ x: group.x, y: group.y, r: group.reach + 4 });
    for (const [, star] of standing) blobs.push({ x: star.x, y: star.y, r: 11 });
    for (const group of plan.groups) {
      const out = Math.atan2(group.y - plan.cy, group.x - plan.cx), reach = group.reach + 13;
      const side = Math.cos(out) > 0.25 ? 'left' : Math.cos(out) < -0.25 ? 'right' : 'center';
      const count = group.files.length > 1 ? `  ${group.files.length}` : '';
      const lift = Math.sin(out) < 0 ? -1 : 1;
      // Just outside the cluster first; then farther out in tiers, so neighbours stack instead of colliding.
      const spots = [];
      for (const tier of [0, 18, 36, 54]) spots.push([group.x + Math.cos(out) * (reach + tier * Math.abs(Math.cos(out))), group.y + Math.sin(out) * reach + lift * tier * (side === 'center' ? 1 : 0.9), side]);
      let put = null;
      for (const label of group.labels) if ((put = write(label + count, spots, colors.text, '600'))) break;
      // Only when no wording fits on its own side does a label cross to another.
      put ||= write(group.labels[group.labels.length - 1] + count, [[group.x, group.y + lift * (reach + 2), 'center'], [group.x, group.y - lift * (reach + 2), 'center'], [group.x + reach, group.y, 'left'], [group.x - reach, group.y, 'right']], colors.text, '600');
      if (put?.moved && spots.some(spot => spot[0] === put.x && spot[1] === put.y)) {
        // A label moved away from its cluster is tied back to it.
        const edge = put.align === 'left' ? put.box.x : put.align === 'right' ? put.box.x + put.box.w : put.x;
        ctx.globalAlpha = 0.45; ctx.strokeStyle = colors.muted; ctx.lineWidth = 1;
        ctx.beginPath(); ctx.moveTo(group.x + Math.cos(out) * group.reach, group.y + Math.sin(out) * group.reach); ctx.lineTo(edge, put.y - lift * 8); ctx.stroke();
      }
    }
    for (const [agentId, star] of standing) {
      const label = name(agentId).replace(/^Unnamed agent · /, 'agent '), text = label.length > 24 ? label.slice(0, 23) + '…' : label;
      write(text, [
        [star.x + 13, star.y - 12, 'left'], [star.x - 13, star.y - 12, 'right'], [star.x + 13, star.y + 13, 'left'], [star.x - 13, star.y + 13, 'right'],
        [star.x + 13, star.y - 26, 'left'], [star.x - 13, star.y - 26, 'right'], [star.x + 13, star.y + 27, 'left'], [star.x - 13, star.y + 27, 'right'],
      ], hue(agentId), '600', 10.5);
    }
    if (plan.groups.length) write(plan.root ? tail(plan.root, 2) : 'workspace', [[plan.cx, plan.cy - 12, 'center'], [plan.cx, plan.cy + 13, 'center']], colors.muted, '600', 10.5);
    ctx.globalAlpha = 1;
    if (alive && lively) frame = requestAnimationFrame(draw);
  }
  function schedule() { if (!frame) frame = requestAnimationFrame(draw); }

  function nearest(event) {
    const box = canvas.getBoundingClientRect();
    const x = (event.clientX - box.x) * (size.w / box.width), y = (event.clientY - box.y) * (size.h / box.height);
    let best = null, reach = 10 * 10;
    for (const star of stars.values()) {
      const d = (star.x - x) ** 2 + (star.y - y) ** 2;
      if (d < reach) { best = star; reach = d; }
    }
    return best;
  }
  canvas.addEventListener('mousemove', event => {
    const star = nearest(event);
    if (star === hover) return;
    hover = star;
    canvas.style.cursor = star ? 'pointer' : 'default';
    describe(star);
    schedule();
  });
  canvas.addEventListener('mouseleave', () => { if (hover) { hover = null; describe(null); schedule(); } });
  canvas.addEventListener('click', event => { const star = nearest(event); if (star) selectAgent(star.agent); });
  document.querySelector('#atlas-clear').addEventListener('click', () => {
    stars.clear(); trails = []; walkers.clear(); hover = null; stale = true;
    canvas.dataset.stars = '0'; describe(null); empty.hidden = false;
    eventLabel.textContent = 'Map cleared. Watching for file activity.';
    schedule();
  });

  new ResizeObserver(() => {
    const box = canvas.getBoundingClientRect(), ratio = window.devicePixelRatio || 1;
    if (!box.width) return;
    size = { w: box.width, h: box.height };
    canvas.width = Math.round(box.width * ratio); canvas.height = Math.round(box.height * ratio);
    ctx.setTransform(ratio, 0, 0, ratio, 0, 0);
    stale = true;
    for (const star of stars.values()) star.x = undefined; // a resize is not a drift
    schedule();
  }).observe(canvas);
  for (const target of [reduced, null]) (target || document).addEventListener(target ? 'change' : 'visibilitychange', schedule);
  panel.addEventListener('toggle', schedule);
  motion.addEventListener('click', () => setTimeout(schedule));
  // Lazybox decides whether its sheet opens (not twice for one request, and an
  // older app has no such call): either way the person is told where it is.
  const elsewhere = () => { document.querySelector('#atlas-elsewhere').hidden = false; };
  document.querySelector('#atlas-allow').addEventListener('click', () => { lazybox.access.review().then(result => { if (!result.shown) elsewhere(); }, elsewhere); });
  lazybox.on('theme', () => { readColors(); schedule(); });
  readColors();

  return {
    observe,
    select(id) { if (id !== selected) { selected = id; schedule(); } },
    access(granted) { document.querySelector('#atlas-locked').hidden = granted; document.querySelector('#atlas-body').hidden = !granted; },
  };
}
