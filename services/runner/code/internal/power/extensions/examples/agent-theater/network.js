// A view of the existing snapshot, not a second message journal. No content is
// retained beyond the previous poll, and opening/reconnecting never replays it.
function createAgentNetwork(selectAgent) {
  const svg = document.querySelector('#network-map');
  const panel = document.querySelector('#network');
  const motion = document.querySelector('#motion');
  const eventLabel = document.querySelector('#network-event');
  const viewport = document.querySelector('.network-viewport');
  const reduced = matchMedia('(prefers-reduced-motion: reduce)');
  const nodes = new Map();
  let previous = new Map(), pending = [], paused = false, connected = true, layoutKey = '', selectedNetworkId = '', labelsEnabled = true, lastRender;
  const make = (tag, attributes = {}, parent = svg) => {
    const node = document.createElementNS('http://www.w3.org/2000/svg', tag);
    for (const [key, value] of Object.entries(attributes)) node.setAttribute(key, value);
    parent.append(node);
    return node;
  };
  const edges = make('g', { class: 'network-edges', 'aria-hidden': 'true' });
  const sprites = make('g');
  const signals = make('g', { class: 'network-signals', 'aria-hidden': 'true' });
  const canAnimate = () => connected && !paused && !reduced.matches && panel.open && !document.hidden;
  const clearSignals = () => { signals.replaceChildren(); pending = []; };
  const updateMotion = () => {
    clearSignals();
    panel.classList.toggle('still', !canAnimate());
    motion.textContent = reduced.matches ? 'Reduced motion' : paused ? 'Resume motion' : 'Pause motion';
    motion.disabled = reduced.matches;
    motion.setAttribute('aria-pressed', String(paused || reduced.matches));
  };
  motion.addEventListener('click', () => { paused = !paused; updateMotion(); });
  panel.addEventListener('toggle', updateMotion);
  reduced.addEventListener('change', updateMotion);
  document.addEventListener('visibilitychange', updateMotion);
  updateMotion();

  function centerSelected() {
    const node = nodes.get(selectedNetworkId)?.group.querySelector('.node-face');
    if (!node || !panel.open) return;
    const bounds = node.getBoundingClientRect(), frame = viewport.getBoundingClientRect();
    viewport.scrollLeft += bounds.x + bounds.width / 2 - frame.x - frame.width / 2;
  }
  document.querySelector('#center-network').addEventListener('click', centerSelected);
  new ResizeObserver(() => { if (lastRender) render(...lastRender); centerSelected(); }).observe(viewport);

  document.querySelector('#activity-labels').addEventListener('click', () => {
    labelsEnabled = !labelsEnabled;
    document.querySelector('#activity-labels').setAttribute('aria-pressed', String(labelsEnabled));
    document.querySelector('#labels-hint').hidden = !labelsEnabled;
    if (lastRender) render(...lastRender);
  });

  function observe(snapshot, reset) {
    if (!connected) { connected = true; updateMotion(); }
    const next = new Map(snapshot.agents.map(agent => [agent.id, agent]));
    pending = [];
    if (reset) {
      clearSignals();
      eventLabel.textContent = 'Watching for new activity. Earlier work is not replayed.';
    } else for (const agent of next.values()) {
      const before = previous.get(agent.id);
      // Discovery describes the relationship, not when a message was sent.
      // Claude child starts do not necessarily carry a run timestamp.
      const kind = !before && ['starting', 'running', 'waiting_input', 'waiting_approval', 'switching_profile'].includes(agent.status) ? 'delegation' : before && agent.outcome && agent.outcome !== before.outcome ? 'report' :
        before && agent.detail && agent.detail !== before.detail ? 'progress' : '';
      if (kind) pending.push({ id: agent.id, parent: agent.parentId, kind });
    }
    previous = next;
  }
  function point(index, count) {
    // Stable, deterministic orbits; no force simulation that rearranges tasks.
    const rings = Math.ceil(count / 20), ring = Math.floor(index / 20);
    const size = Math.min(20, count - ring * 20);
    const angle = index % 20 / size * Math.PI * 2 - Math.PI / 2 + ring * .19;
    const radius = (ring + 1) / rings;
    return { x: 450 + Math.cos(angle) * (170 + radius * 235), y: 123 + Math.sin(angle) * (35 + radius * 66) };
  }
  function curve(from, to) {
    const dx = to.x - from.x, dy = to.y - from.y;
    return `M ${from.x} ${from.y} Q ${(from.x + to.x) / 2 - dy * .16} ${(from.y + to.y) / 2 + dx * .07} ${to.x} ${to.y}`;
  }
  function robot(id) {
    const decoration = make('g', { class: 'network-actor' }, sprites);
    const group = make('g', { class: 'network-node', 'data-agent': id }, decoration);
    const title = make('title', {}, group);
    make('circle', { r: 19, class: 'node-halo' }, group);
    const pulse = make('circle', { r: 17, class: 'node-pulse', 'aria-hidden': 'true' }, decoration);
    decoration.insertBefore(pulse, group);
    make('rect', { x: -12, y: -10, width: 24, height: 20, rx: 7, class: 'node-face' }, group);
    make('path', { d: 'M 0 -10 v -5 M -5 -2 v 3 M 5 -2 v 3', class: 'node-eyes' }, group);
    if (id !== 'root') {
      group.setAttribute('role', 'button'); group.setAttribute('tabindex', '0');
      group.addEventListener('click', () => selectAgent(id));
      group.addEventListener('keydown', event => {
        if (event.key === 'Enter' || event.key === ' ') { event.preventDefault(); selectAgent(id); }
      });
    } else {
      const label = make('text', { y: 29, 'text-anchor': 'middle', class: 'node-label' }, group);
      label.textContent = 'Main agent';
    }
    const caption = make('text', { class: 'node-caption', 'aria-hidden': 'true', display: 'none' }, decoration);
    const task = make('tspan', { class: 'node-task' }, caption);
    const activity = make('tspan', { class: 'node-activity', dy: 13 }, caption);
    if (id !== 'root') caption.addEventListener('click', () => selectAgent(id));
    return { decoration, group, title, caption, task, activity };
  }
  function short(value, max = 22) {
    const compact = value.trim().split(/\s+/).slice(0, 3).join(' ');
    return compact.length > max ? compact.slice(0, max - 1) + '…' : compact + (compact !== value.trim() ? '…' : '');
  }
  function renderLabels(agents, selectedId, positions) {
    for (const node of nodes.values()) node.caption.setAttribute('display', 'none');
    if (!labelsEnabled) return;
    const overlaps = (a, b) => a.x < b.x + b.w && a.x + a.w > b.x && a.y < b.y + b.h && a.y + a.h > b.y;
    const bounds = svg.getBoundingClientRect();
    const scale = Math.max(.1, Math.min(bounds.width / 900, bounds.height / 250));
    const fontSize = 11 / scale, lineHeight = 14 / scale;
    const occupied = [...positions.values()].map(p => ({ x: p.x - 21, y: p.y - 21, w: 42, h: 42 }));
    // Keep the main-agent caption clear too. All measurements are SVG view units.
    occupied.push({ x: 412, y: 143, w: 76, h: 16 });
    const priority = agents.slice().sort((a, b) => (a.id === selectedId ? 0 : a.working ? 1 : 2) - (b.id === selectedId ? 0 : b.working ? 1 : 2));
    let count = 0;
    for (const agent of priority) {
      if (count >= 12 || (!agent.matches && agent.id !== selectedId)) continue;
      const p = positions.get(agent.id), node = nodes.get(agent.id);
      const task = agent.label.startsWith('Unnamed agent · ') ? 'Agent · ' + agent.id.slice(-8) : short(agent.label);
      const activity = short(agent.activity);
      node.caption.style.fontSize = fontSize + 'px';
      node.caption.setAttribute('display', 'inline');
      node.task.textContent = task; node.activity.textContent = activity;
      node.activity.setAttribute('dy', String(lineHeight));
      const w = Math.max(node.task.getComputedTextLength(), node.activity.getComputedTextLength()) + 10, h = lineHeight * 2 + 4;
      node.caption.setAttribute('display', 'none');
      const candidates = [
        { x: p.x + 25, y: p.y - 13 }, { x: p.x - w - 25, y: p.y - 13 },
        { x: p.x - w / 2, y: p.y + 24 }, { x: p.x - w / 2, y: p.y - h - 24 },
      ];
      const box = candidates.map(candidate => ({ ...candidate, w, h })).find(candidate => candidate.x >= 4 && candidate.x + w <= 896 && candidate.y >= 4 && candidate.y + h <= 246 && !occupied.some(other => overlaps(candidate, other)));
      if (!box) continue;
      occupied.push(box); count++;
      node.caption.setAttribute('display', 'inline');
      node.caption.setAttribute('transform', `translate(${box.x - p.x + 4} ${box.y - p.y + fontSize})`);
      node.task.setAttribute('x', '0'); node.activity.setAttribute('x', '0');
    }
  }
  function render(agents, selectedId, main) {
    lastRender = [agents, selectedId, main];
    // Bound SVG work even when the Runner returns a large or partial snapshot.
    const shown = agents.slice(0, 60);
    const selected = agents.find(agent => agent.id === selectedId);
    if (selected && !shown.includes(selected)) shown[shown.length - 1] = selected;
    const positions = new Map([['root', { x: 450, y: 123 }]]);
    shown.forEach((agent, index) => positions.set(agent.id, point(index, shown.length)));
    const nextLayout = JSON.stringify([...positions]);
    if (nextLayout !== layoutKey) { signals.replaceChildren(); layoutKey = nextLayout; }
    for (const [id, node] of nodes) if (!positions.has(id)) { node.decoration.remove(); nodes.delete(id); }
    const root = { id: 'root', label: 'Main agent', ...main, matches: true };
    for (const agent of [root, ...shown]) {
      if (!nodes.has(agent.id)) nodes.set(agent.id, robot(agent.id));
      const { decoration, group, title } = nodes.get(agent.id), p = positions.get(agent.id);
      decoration.setAttribute('transform', `translate(${p.x} ${p.y})`);
      group.dataset.tone = decoration.dataset.tone = agent.tone;
      group.dataset.working = decoration.dataset.working = String(!!agent.working);
      group.classList.toggle('selected', agent.id === selectedId);
      decoration.classList.toggle('dimmed', !agent.matches);
      group.setAttribute('aria-label', `${agent.label} — ${agent.state}${agent.id === 'root' ? '' : '. Select task'}`);
      if (agent.id !== 'root') group.setAttribute('aria-pressed', String(agent.id === selectedId));
      title.textContent = `${agent.label} · ${agent.activity || agent.state}`;
    }
    renderLabels(shown, selectedId, positions);
    edges.replaceChildren();
    for (const agent of shown) {
      const parent = positions.get(agent.parentId);
      if (!parent || agent.parentId === agent.id) continue;
      make('path', { d: curve(parent, positions.get(agent.id)), class: agent.id === selectedId || agent.parentId === selectedId ? 'connected' : '' }, edges);
    }
    document.querySelector('#network-selection').textContent = selected ? `${selected.label} · ${selected.state}` : 'Agents appear here when work is delegated.';
    const limit = document.querySelector('#network-limit');
    limit.hidden = agents.length <= 60;
    limit.textContent = `Showing ${shown.length} of ${agents.length} agents in the constellation. All agents remain in the task list; selecting one brings it here.`;
    for (const event of pending) {
      const agent = agents.find(candidate => candidate.id === event.id);
      const parent = event.parent === 'root' ? 'Main agent' : agents.find(candidate => candidate.id === event.parent)?.label;
      if (!agent) continue;
      const delegation = event.kind === 'delegation';
      eventLabel.textContent = delegation ? event.parent === event.id ? `Agent observed: ${agent.label} (parent relationship unavailable)` : `Delegation observed: ${parent || 'Parent outside snapshot'} → ${agent.label}` : `${event.kind === 'report' ? 'Report updated' : 'Progress updated'}: ${agent.label}`;
      const from = positions.get(event.parent), to = positions.get(event.id);
      if (!canAnimate() || !to || signals.childElementCount >= 16) continue;
      if (!delegation) {
        // A changed excerpt has no recipient in this API. Keep its activity local.
        const ripple = make('circle', { cx: to.x, cy: to.y, r: 17, class: 'activity-ripple', 'data-kind': event.kind, 'data-agent': event.id }, signals);
        const expand = make('animate', { attributeName: 'r', from: '17', to: '35', dur: '2.4s', begin: 'indefinite' }, ripple);
        const fade = make('animate', { attributeName: 'opacity', from: '.8', to: '0', dur: '2.4s', begin: 'indefinite' }, ripple);
        expand.beginElement(); fade.beginElement();
        setTimeout(() => ripple.remove(), 2400);
        continue;
      }
      if (!from || event.id === event.parent) continue;
      const comet = make('g', { class: 'comet', 'data-kind': event.kind, 'data-from': event.parent, 'data-to': event.id }, signals);
      // A small tapered tail follows the curve; every comet makes one trip.
      for (let tail = 0; tail < 4; tail++) {
        const dot = make('circle', { r: 3.8 - tail * .75, opacity: 1 - tail * .22 }, comet);
        const animation = make('animateMotion', { path: curve(from, to), dur: '2.4s', begin: 'indefinite', fill: 'freeze', keyPoints: `${.075 - tail * .025};1`, keyTimes: '0;1', calcMode: 'linear' }, dot);
        animation.beginElement();
      }
      setTimeout(() => comet.remove(), 2450);
    }
    pending = [];
    if (selectedNetworkId !== selectedId) { selectedNetworkId = selectedId; centerSelected(); }
    document.querySelector('#center-network').disabled = !selectedId;
  }
  return { observe, render, disconnect() { connected = false; updateMotion(); eventLabel.textContent = 'Disconnected — activity animation stopped.'; } };
}
