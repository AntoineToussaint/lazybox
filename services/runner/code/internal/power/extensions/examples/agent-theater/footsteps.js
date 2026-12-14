// Footsteps: a star map of the code, drawn by the agents' own walk. The map
// starts dark. Each file an agent reads or changes while the panel watches
// becomes a star in its top-level folder's sector: reads flare cool, edits
// burn warm and stay warm. A comet follows each agent from file to file, and
// touched files stay faintly lit, so an hour of work composes into a picture.
// A view of the live touch ring, not a journal: what happened before the
// panel opened is drawn as quiet embers and never replayed as motion. The
// list under the map is its accessible twin.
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
  const SLOTS = 16, MAX_STARS = 1200, FLARE_MS = 1600, TRAIL_MS = 6000, TRAVEL_MS = 900, STANDING_MS = 180_000;
  // How far from the root each path depth orbits, as a share of the map.
  const ORBITS = [0, 0.3, 0.48, 0.63, 0.76, 0.87, 0.95];
  const stars = new Map(), sectors = new Map(), walkers = new Map(), hues = new Map();
  let trails = [], recent = [], lastSeq = -1, selected = '', frame = 0, hover = null, walks = 0;
  let size = { w: 900, h: 300 }, colors = {};

  const css = name => getComputedStyle(document.documentElement).getPropertyValue(name).trim();
  const readColors = () => { colors = { read: css('--accent') || '#8ab4ff', edit: css('--warn') || '#e8a33d', muted: css('--text-muted') || '#888', text: css('--text') || '#ddd', line: css('--line') || '#333', ground: css('--surface') || '#111' }; };
  // Words stay readable over stars and over each other: a ground-coloured edge under the fill.
  const write = (text, x, y) => { ctx.lineJoin = 'round'; ctx.lineWidth = 3; ctx.strokeStyle = colors.ground; ctx.strokeText(text, x, y); ctx.fillText(text, x, y); };
  const animating = () => !reduced.matches && !document.hidden && panel.open && motion.getAttribute('aria-pressed') !== 'true';
  const name = id => id === 'root' ? 'Main agent' : agentName(id) || 'An agent';
  const short = path => { const parts = path.split('/'); return parts.length > 3 ? '…/' + parts.slice(-3).join('/') : path; };
  const ago = at => { const s = Math.max(0, Math.round((Date.now() - at) / 1000)); return s < 60 ? s + 's ago' : s < 3600 ? Math.floor(s / 60) + 'm ago' : Math.floor(s / 3600) + 'h ago'; };
  function hue(agentId) {
    if (agentId === 'root') return colors.read;
    if (!hues.has(agentId)) hues.set(agentId, (205 + hues.size * 53) % 360);
    return `hsl(${hues.get(agentId)} 85% ${lazybox.theme?.scheme === 'light' ? 42 : 68}%)`;
  }

  // A star's place depends only on its folder's discovery order and its own
  // order inside it, so the map only ever grows: nothing already lit moves.
  function place(path) {
    const parts = path.split('/');
    const top = parts.length > 1 ? parts[0] : '·';
    if (!sectors.has(top)) sectors.set(top, { slot: sectors.size % SLOTS, lap: Math.floor(sectors.size / SLOTS), files: 0 });
    const sector = sectors.get(top), k = sector.files++;
    let spread = 0, weight = 0.5;
    for (let n = k + 1; n; n >>= 1, weight /= 2) spread += weight * (n & 1);
    const depth = Math.min(parts.length, 6);
    const radius = Math.min(0.98, ORBITS[depth] + (((k * 0.618034) % 1) - 0.5) * 0.085 + sector.lap * 0.02);
    sector.reach = Math.max(sector.reach || 0, radius);
    return { folder: top, depth, angle: -Math.PI / 2 + (sector.slot + (spread - 0.5) * 0.82) * (2 * Math.PI / SLOTS), radius };
  }

  function reset() {
    stars.clear(); sectors.clear(); walkers.clear(); hues.clear();
    trails = []; recent = []; lastSeq = -1; hover = null; walks = 0;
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
        stars.set(touch.path, star = { path: touch.path, ...place(touch.path), count: 0, edited: false, flare: 0 });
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
    if (latest) eventLabel.textContent = `${name(latest.agentId)} ${latest.kind === 'edit' ? 'changed' : 'read'} ${latest.path}`;
    if (baseline && stars.size) eventLabel.textContent = `${stars.size} ${stars.size === 1 ? 'file' : 'files'} touched before you opened this. New activity will animate.`;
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

  function describe(star) {
    selection.textContent = star ? `${star.path} · ${star.count} ${star.count === 1 ? 'touch' : 'touches'} · last ${star.kind === 'edit' ? 'changed' : 'read'} by ${name(star.agent)}` : '';
  }

  function draw() {
    frame = 0;
    const now = performance.now(), lively = animating(), { w, h } = size;
    const cx = w / 2, cy = h / 2, rx = w / 2 - 74, ry = h / 2 - 20;
    const at = star => [cx + Math.cos(star.angle) * star.radius * rx, cy + Math.sin(star.angle) * star.radius * ry];
    ctx.clearRect(0, 0, w, h);
    ctx.shadowBlur = 0;
    // The ground: the root at the centre, and each folder's name on the rim.
    ctx.globalAlpha = 0.55;
    ctx.fillStyle = colors.read;
    ctx.beginPath(); ctx.arc(cx, cy, 2.5, 0, Math.PI * 2); ctx.fill();
    // The orbits of the depths that hold a star.
    const deepest = Math.max(0, ...[...stars.values()].map(star => star.depth));
    ctx.strokeStyle = colors.line; ctx.lineWidth = 1;
    for (let depth = 1; depth <= deepest; depth++) {
      ctx.globalAlpha = 0.5;
      ctx.beginPath(); ctx.ellipse(cx, cy, ORBITS[depth] * rx, ORBITS[depth] * ry, 0, 0, Math.PI * 2); ctx.stroke();
    }
    // Each folder's files, threaded in the order they were found: a constellation.
    const figures = new Map();
    for (const star of stars.values()) { if (!figures.has(star.folder)) figures.set(star.folder, []); figures.get(star.folder).push(star); }
    ctx.strokeStyle = colors.muted; ctx.lineWidth = 0.8; ctx.globalAlpha = 0.28;
    for (const figure of figures.values()) {
      if (figure.length < 2) continue;
      ctx.beginPath();
      figure.forEach((star, index) => { const [x, y] = at(star); if (index) ctx.lineTo(x, y); else ctx.moveTo(x, y); });
      ctx.stroke();
    }
    ctx.font = '600 10.5px ' + (getComputedStyle(document.body).fontFamily || 'sans-serif');
    ctx.textBaseline = 'middle';
    ctx.fillStyle = colors.muted;
    ctx.globalAlpha = 0.95;
    for (const [folder, sector] of sectors) {
      if (!figures.has(folder)) continue;
      const angle = -Math.PI / 2 + sector.slot * (2 * Math.PI / SLOTS), reach = Math.min(1.02, (sector.reach || 0.3) + 0.1);
      const x = cx + Math.cos(angle) * reach * rx, y = cy + Math.sin(angle) * reach * ry;
      ctx.textAlign = Math.abs(Math.cos(angle)) < 0.2 ? 'center' : Math.cos(angle) > 0 ? 'left' : 'right';
      write(folder.length > 16 ? folder.slice(0, 15) + '…' : folder, x, y);
    }
    let alive = false;
    // The walks: a comet from the agent's last file to this one, then a fading thread.
    trails = lively ? trails.filter(trail => now - trail.start < TRAIL_MS) : [];
    for (const trail of trails) {
      const age = now - trail.start, travel = Math.min(1, age / TRAVEL_MS);
      const [x0, y0] = at(trail.from), [x1, y1] = at(trail.to);
      const mx = (x0 + x1) / 2 + (cx - (x0 + x1) / 2) * 0.35, my = (y0 + y1) / 2 + (cy - (y0 + y1) / 2) * 0.35;
      const point = t => [(1 - t) * (1 - t) * x0 + 2 * (1 - t) * t * mx + t * t * x1, (1 - t) * (1 - t) * y0 + 2 * (1 - t) * t * my + t * t * y1];
      ctx.strokeStyle = hue(trail.agent);
      ctx.lineWidth = 1.2;
      ctx.globalAlpha = travel < 1 ? 0.85 : Math.max(0, 0.5 * (1 - (age - TRAVEL_MS) / (TRAIL_MS - TRAVEL_MS)));
      ctx.beginPath(); ctx.moveTo(x0, y0);
      for (let step = 1; step <= 18; step++) { const [x, y] = point(travel * step / 18); ctx.lineTo(x, y); }
      ctx.stroke();
      if (travel < 1) {
        const [x, y] = point(travel);
        ctx.globalAlpha = 1; ctx.fillStyle = hue(trail.agent); ctx.shadowColor = hue(trail.agent); ctx.shadowBlur = 10;
        ctx.beginPath(); ctx.arc(x, y, 2.6, 0, Math.PI * 2); ctx.fill();
        ctx.shadowBlur = 0;
      }
      alive = true;
    }
    // The stars: embers for what was touched, a flare for what is touched now.
    for (const star of stars.values()) {
      const [x, y] = at(star);
      const color = star.edited ? colors.edit : colors.read;
      const ember = 2 + Math.min(3, Math.log2(star.count + 1) * 0.9);
      const progress = lively && star.flare ? (now - star.flare) / FLARE_MS : 1;
      ctx.fillStyle = color;
      if (progress < 1) {
        alive = true;
        const heat = 1 - progress;
        ctx.globalAlpha = 1; ctx.shadowColor = color; ctx.shadowBlur = heat * 16;
        ctx.beginPath(); ctx.arc(x, y, ember + heat * 5, 0, Math.PI * 2); ctx.fill();
        ctx.shadowBlur = 0;
        if (star.flareKind === 'edit') {
          ctx.globalAlpha = heat * 0.7; ctx.strokeStyle = color; ctx.lineWidth = 1.4;
          ctx.beginPath(); ctx.arc(x, y, 4 + progress * 14, 0, Math.PI * 2); ctx.stroke();
        }
      } else {
        const warmth = Math.min(1, star.count / 6);
        const halo = ctx.createRadialGradient(x, y, 0, x, y, ember * 4.5);
        halo.addColorStop(0, color); halo.addColorStop(1, 'transparent');
        ctx.globalAlpha = 0.16 + warmth * 0.2; ctx.fillStyle = halo;
        ctx.beginPath(); ctx.arc(x, y, ember * 4.5, 0, Math.PI * 2); ctx.fill();
        ctx.globalAlpha = 0.62 + warmth * 0.33; ctx.fillStyle = color;
        ctx.beginPath(); ctx.arc(x, y, ember, 0, Math.PI * 2); ctx.fill();
      }
      if (star === hover || (selected && star.agent === selected)) {
        ctx.globalAlpha = star === hover ? 0.9 : 0.55; ctx.strokeStyle = star === hover ? colors.text : hue(star.agent); ctx.lineWidth = 1;
        ctx.beginPath(); ctx.arc(x, y, ember + 3.5, 0, Math.PI * 2); ctx.stroke();
      }
      star.x = x; star.y = y;
    }
    // Where each agent stands: its last file, while the touch is recent.
    const standing = [...walkers].filter(([, star]) => stars.get(star.path) === star && Date.now() - star.at < STANDING_MS).slice(-6);
    ctx.font = '10px ' + (getComputedStyle(document.body).fontFamily || 'sans-serif');
    for (const [agentId, star] of standing) {
      const label = name(agentId), right = star.x < w - 150;
      ctx.globalAlpha = 0.95; ctx.strokeStyle = hue(agentId); ctx.lineWidth = 1.6;
      ctx.beginPath(); ctx.arc(star.x, star.y, 7.5, 0, Math.PI * 2); ctx.stroke();
      ctx.fillStyle = hue(agentId); ctx.textAlign = right ? 'left' : 'right';
      write(label.length > 22 ? label.slice(0, 21) + '…' : label, star.x + (right ? 12 : -12), star.y - 9);
    }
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
    stars.clear(); sectors.clear(); trails = []; walkers.clear(); hover = null;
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
    schedule();
  }).observe(canvas);
  for (const target of [reduced, null]) (target || document).addEventListener(target ? 'change' : 'visibilitychange', schedule);
  panel.addEventListener('toggle', schedule);
  motion.addEventListener('click', () => setTimeout(schedule));
  document.querySelector('#atlas-allow').addEventListener('click', () => { lazybox.access.review().catch(() => {}); });
  lazybox.on('theme', () => { readColors(); schedule(); });
  readColors();

  return {
    observe,
    select(id) { if (id !== selected) { selected = id; schedule(); } },
    access(granted) { document.querySelector('#atlas-locked').hidden = granted; document.querySelector('#atlas-body').hidden = !granted; },
  };
}
