// Footsteps: a map of the code the agents are working in, drawn from the
// folder tree of the files they touch. Each folder that holds a touched file
// is a labelled cluster of stars around the map; branches join clusters under
// the folder they share, and the part of the path every file has in common is
// the root at the centre. Reads are cool, edits are warm and stay warm; a
// comet follows each agent from file to file and a ring names where it stands.
// A view of the live touch ring, not a journal: what happened before the
// panel opened is drawn without motion and never replayed. Where things go is
// decided in geometry.js; this file paints it. The canvas carries a sentence
// that says what the map shows, and the list under it names the latest touches.
function createFootsteps(selectAgent, agentName, motion) {
  const panel = document.querySelector('#network');
  const canvas = document.querySelector('#atlas-map');
  const ctx = canvas.getContext('2d');
  const list = document.querySelector('#atlas-list');
  const eventLabel = document.querySelector('#atlas-event');
  const selection = document.querySelector('#atlas-selection');
  const empty = document.querySelector('#atlas-empty');
  const MAX_STARS = 1200, FLARE_MS = 1600, TRAIL_MS = 6000, TRAVEL_MS = 900, STANDING_MS = 180_000;
  const stars = new Map(), walkers = new Map(), hues = new Map();
  let trails = [], recent = [], lastSeq = -1, cleared = -1, selected = '', frame = 0, hover = null, described = null, walks = 0;
  let size = { w: 900, h: 460 }, colors = {}, plan = layoutFootsteps([], size), stale = true;

  const css = name => getComputedStyle(document.documentElement).getPropertyValue(name).trim();
  const readColors = () => { colors = { read: css('--accent') || '#8ab4ff', edit: css('--warn') || '#e8a33d', muted: css('--text-muted') || '#888', text: css('--text') || '#ddd', line: css('--line') || '#333', ground: css('--surface') || '#111' }; };
  const animating = () => !motion.still() && panel.open && !$('#atlas').hidden;
  const name = id => id === 'root' ? 'Main agent' : agentName(id) || 'An agent';
  const many = (count, one, more = one + 's') => `${count} ${count === 1 ? one : more}`;
  const ago = at => { const s = Math.max(0, Math.round((Date.now() - at) / 1000)); return s < 60 ? s + 's ago' : s < 3600 ? Math.floor(s / 60) + 'm ago' : Math.floor(s / 3600) + 'h ago'; };
  function hue(agentId) {
    if (agentId === 'root') return colors.read;
    if (!hues.has(agentId)) hues.set(agentId, (205 + hues.size * 53) % 360);
    return `hsl(${hues.get(agentId)} 85% ${lazybox.theme?.scheme === 'light' ? 40 : 68}%)`;
  }

  // The places come from geometry.js; a star drifts to a new one, or is put
  // there when nothing may move.
  function layout() {
    stale = false;
    plan = layoutFootsteps([...stars.keys()], size);
    for (const [path, at] of plan.at) {
      const star = stars.get(path);
      star.tx = at.x; star.ty = at.y;
      if (star.x === undefined || !animating()) { star.x = at.x; star.y = at.y; }
    }
    if (!described) describe(null);
  }
  // Agents whose last touch is recent enough to say where they stand.
  const standing = () => [...walkers].filter(([, { star, at }]) => stars.get(star.path) === star && star.x !== undefined && Date.now() - at < STANDING_MS).map(([id, { star }]) => [id, star]);
  const folded = () => plan.folded ? `${many(plan.folded, 'folder')} ${plan.folded === 1 ? 'is' : 'are'} drawn inside ${plan.folded === 1 ? 'its' : 'their'} parent to fit the map.` : '';
  // What the picture shows, in words: a canvas says nothing by itself.
  function summarize() {
    const here = standing().map(([agentId]) => markName(name(agentId)));
    const summary = !stars.size ? 'No file activity yet.'
      : `${many(stars.size, 'file')} touched in ${many(plan.groups.length + plan.folded, 'folder')}${plan.root ? ' under ' + plan.root : ''}.${folded() && ' ' + folded()}${here.length ? ' Recent file requests by ' + here.join(', ') + '.' : ''}`;
    if (canvas.getAttribute('aria-label') !== summary) canvas.setAttribute('aria-label', summary);
  }

  function reset() {
    stars.clear(); walkers.clear(); hues.clear();
    trails = []; recent = []; lastSeq = cleared = -1; described = null; hover = null; walks = 0; stale = true;
    selection.textContent = '';
    eventLabel.textContent = 'Watching for file activity.';
    empty.hidden = false;
    renderList(); schedule();
  }

  function observe(next, changed, quiet) {
    if (changed) reset();
    const touches = (next.touches || []).filter(t => t.sequence > cleared);
    if (quiet) { trails = []; for (const star of stars.values()) star.flare = 0; }
    // A sequence only grows, also across a Runner restart: every one past the last drawn is new.
    const top = touches.at(-1)?.sequence || 0;
    const baseline = lastSeq < 0;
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
      const from = walkers.get(touch.agentId)?.star;
      walkers.set(touch.agentId, { star, at: touch.at });
      if (baseline || quiet) continue; // Opening a snapshot is not live traffic.
      latest = touch;
      if (!lively) continue;
      star.flare = now;
      star.flareKind = touch.kind;
      if (from && from !== star) { trails.push({ from, to: star, agent: touch.agentId, start: now }); walks++; }
    }
    lastSeq = Math.max(lastSeq, top, 0);
    recent = touches.slice(-8).reverse();
    if (latest) say(eventLabel, `${name(latest.agentId)} ${latest.kind === 'edit' ? 'asked to edit' : 'asked to read'} ${latest.path}`);
    if (quiet && !baseline) say(eventLabel, 'File activity refreshed.');
    if (baseline && stars.size) say(eventLabel, `${many(stars.size, 'file')} touched before you opened this. New activity will animate.`);
    canvas.dataset.stars = String(stars.size);
    canvas.dataset.walks = String(walks);
    empty.hidden = stars.size > 0;
    renderList();
    schedule();
    return touches;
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
        const path = document.createElement('span'); path.className = 'atlas-path'; path.textContent = pathTail(touch.path, 3); path.title = touch.path;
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
      const label = `${name(touch.agentId)} ${touch.kind === 'edit' ? 'asked to edit' : 'asked to read'} it ${ago(touch.at)}`;
      if (row.lastElementChild.textContent !== label) row.lastElementChild.textContent = label;
      row.setAttribute('aria-label', `${touch.path} — ${label}`);
    });
  }

  // One line each, cut with an ellipsis: the whole text is the tooltip.
  const say = (node, text) => { node.textContent = text; node.title = text; };
  // The line under the map: the file pointed at, else what the map leaves out.
  function describe(star) {
    described = star;
    say(selection, star ? `${star.path} · ${many(star.count, 'touch', 'touches')} · last ${star.kind} requested by ${name(star.agent)}` : folded());
  }

  function draw() {
    frame = 0;
    if (stale) layout();
    summarize();
    const now = performance.now(), lively = animating(), { w, h } = size;
    ctx.clearRect(0, 0, w, h);
    ctx.shadowBlur = 0;
    const font = getComputedStyle(document.body).fontFamily || 'sans-serif';
    // Words never sit on other words: each claims its box, a later one moves or goes unsaid.
    const taken = [], blobs = [];
    const bounds = { left: 2, top: 2, right: w - 2, bottom: h - 2 };
    // Writes text at the first of spots [x, y, align] that is free, and says which one it took.
    const write = (text, spots, color, weight = '500', sizePx = 11) => {
      ctx.font = `${weight} ${sizePx}px ${font}`;
      const width = ctx.measureText(text).width;
      const boxes = spots.map(([x, y, align]) => ({ x: (align === 'right' ? x - width : align === 'center' ? x - width / 2 : x) - 3, y: y - sizePx / 2 - 3, w: width + 6, h: sizePx + 6 }));
      const index = firstFit(boxes, bounds, taken, blobs);
      if (index < 0) return null;
      const [x, y, align] = spots[index], box = boxes[index];
      taken.push(box);
      ctx.textAlign = align; ctx.textBaseline = 'middle';
      ctx.lineJoin = 'round'; ctx.lineWidth = 3.5; ctx.strokeStyle = colors.ground; ctx.globalAlpha = 1; ctx.strokeText(text, x, y);
      ctx.fillStyle = color; ctx.fillText(text, x, y);
      return { x, y, align, box, index };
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
    const here = standing();
    for (const [agentId, star] of here) {
      ctx.globalAlpha = 1; ctx.strokeStyle = hue(agentId); ctx.lineWidth = 2;
      ctx.beginPath(); ctx.arc(star.x, star.y, 9, 0, Math.PI * 2); ctx.stroke();
    }
    // The words, most useful first: the folders, then who stands where, then the root.
    for (const group of plan.groups) blobs.push({ x: group.x, y: group.y, r: group.reach + 4 });
    for (const [, star] of here) blobs.push({ x: star.x, y: star.y, r: 11 });
    for (const group of plan.groups) {
      const out = Math.atan2(group.y - plan.cy, group.x - plan.cx), reach = group.reach + 13;
      const side = Math.cos(out) > 0.25 ? 'left' : Math.cos(out) < -0.25 ? 'right' : 'center';
      const count = group.folders > 1 ? `  ${group.count} in ${group.folders} folders` : group.count > 1 ? `  ${group.count}` : '';
      const lift = Math.sin(out) < 0 ? -1 : 1;
      // Just outside the cluster first; then farther out in tiers, so neighbours stack instead of colliding.
      const spots = [];
      for (const tier of [0, 18, 36, 54]) spots.push([group.x + Math.cos(out) * (reach + tier * Math.abs(Math.cos(out))), group.y + Math.sin(out) * reach + lift * tier * (side === 'center' ? 1 : 0.9), side]);
      let put = null;
      for (const label of group.labels) if ((put = write(label + count, spots, colors.text, '600'))) break;
      // A label moved out along its own side is tied back to its cluster. Only
      // when no wording fits there does it go inside the track, where there is
      // room, or cross to another side.
      const tied = put && put.index > 0;
      const within = [0, 16, 32].map(tier => [group.x - Math.cos(out) * (reach + tier), group.y - Math.sin(out) * (reach + tier), side === 'left' ? 'right' : side === 'right' ? 'left' : 'center']);
      put ||= write(group.labels.at(-1) + count, [...within, [group.x, group.y + lift * (reach + 2), 'center'], [group.x, group.y - lift * (reach + 2), 'center'], [group.x + reach, group.y, 'left'], [group.x - reach, group.y, 'right']], colors.text, '600');
      if (tied) {
        const edge = put.align === 'left' ? put.box.x : put.align === 'right' ? put.box.x + put.box.w : put.x;
        ctx.globalAlpha = 0.45; ctx.strokeStyle = colors.muted; ctx.lineWidth = 1;
        ctx.beginPath(); ctx.moveTo(group.x + Math.cos(out) * group.reach, group.y + Math.sin(out) * group.reach); ctx.lineTo(edge, put.y - lift * 8); ctx.stroke();
      }
    }
    for (const [agentId, star] of here) {
      const label = markName(name(agentId)), text = label.length > 24 ? label.slice(0, 23) + '…' : label;
      // Toward the centre first: the outside belongs to the folders' names.
      const dx = plan.cx - star.x, dy = plan.cy - star.y, far = Math.hypot(dx, dy) || 1, align = Math.abs(dx) < far * 0.35 ? 'center' : dx > 0 ? 'left' : 'right';
      write(text, [
        ...[20, 36, 52, 68, 84].map(step => [star.x + dx / far * step, star.y + dy / far * step, align]),
        [star.x + 13, star.y - 12, 'left'], [star.x - 13, star.y - 12, 'right'], [star.x + 13, star.y + 13, 'left'], [star.x - 13, star.y + 13, 'right'],
        [star.x + 13, star.y - 26, 'left'], [star.x - 13, star.y - 26, 'right'], [star.x + 13, star.y + 27, 'left'], [star.x - 13, star.y + 27, 'right'],
      ], hue(agentId), '600', 10.5);
    }
    if (plan.groups.length) write(plan.root ? pathTail(plan.root, 2) : 'workspace', [[plan.cx, plan.cy - 12, 'center'], [plan.cx, plan.cy + 13, 'center']], colors.muted, '600', 10.5);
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
    cleared = lastSeq; recent = []; renderList();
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
  motion.onChange(() => {
    trails = [];
    for (const star of stars.values()) star.flare = 0;
    schedule();
  });
  panel.addEventListener('toggle', schedule);
  // Lazybox decides whether its sheet opens (not twice for one request, and an
  // older app has no such call): either way the person is told where it is.
  const elsewhere = () => { document.querySelector('#atlas-elsewhere').hidden = false; };
  document.querySelector('#atlas-allow').addEventListener('click', () => { lazybox.access.review().then(result => { if (!result.shown) elsewhere(); }, elsewhere); });
  lazybox.on('theme', () => { readColors(); schedule(); });
  readColors();

  return {
    observe, redraw: schedule,
    anchor(op) {
      const walker = walkers.get(op.agentId);
      if (!walker || walker.at > op.at || Date.now() - walker.at >= STANDING_MS) return;
      const { star } = walker;
      if (stars.get(star.path) !== star || star.tx === undefined) return;
      const box = canvas.getBoundingClientRect();
      return visiblePoint(canvas.parentElement, { x: box.x + star.tx, y: box.y + star.ty, width: 0, height: 0 });
    },
    select(id) { if (id !== selected) { selected = id; schedule(); } },
    access(granted) { document.querySelector('#atlas-locked').hidden = granted; document.querySelector('#atlas-body').hidden = !granted; },
  };
}
