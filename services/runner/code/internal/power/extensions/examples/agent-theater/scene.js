// Draw only the Runner's attributed requests. Workspace snapshots have no
// actor. A completion updates the original request, which keeps its start time.
const destinations = {
  files: ['Files', '#ecae42', 'M12 17V9h13l5 5h17v19H12z M12 33l5-15h34l-5 15z M22 13V5h16v8'],
  git: ['Git', '#f68168', 'M21 28V12m0 14c0-10 17-3 17-12 M21 4a4 4 0 1 0 .01 0 M38 6a4 4 0 1 0 .01 0 M21 25a4 4 0 1 0 .01 0'],
  run: ['Tests & runs', '#bb92ff', 'M24 5h12m-10 0v11L16 30q-2 4 3 4h22q5 0 3-4L34 16V5 M22 23q4-3 8 0t8 0 M27 29h1m7-2h1 M43 6v8m-4-4h8'],
  local: ['Local', '#4ec7c0', 'M13 9q0-3 3-3h28q3 0 3 3v18H13z M13 27l-5 6h44l-5-6 M21 17l5-4 5 4v5H21z M36 14h5m-5 5h5'],
  delivery: ['Delivery', '#70aaff', 'M21 27Q21 6 43 3q1 21-19 27Z M22 18l-8 1-3 7 10-2m12 3-2 7-7 2 2-7 M34 10a3 3 0 1 0 .01 0 M18 30l-5 5m9-3-3 4'],
  devbox: ['Devbox', '#73ce87', 'M14 12l16-8 16 8-16 8z M14 12v15l16 8 16-8V12M30 20v15 M19 19l6 3m-6 2 6 3m11-2 5-3m-5 8 5-3'],
};

function sceneSVG(parent, tag, attributes = {}) {
  const node = document.createElementNS('http://www.w3.org/2000/svg', tag);
  for (const [key, value] of Object.entries(attributes)) node.setAttribute(key, value);
  parent.append(node);
  return node;
}
function curve(from, to) {
  const dx = to.x - from.x, dy = to.y - from.y;
  return `M ${from.x} ${from.y} Q ${(from.x + to.x) / 2 - dy * .16} ${(from.y + to.y) / 2 + dx * .07} ${to.x} ${to.y}`;
}
function drawRobot(parent) {
  sceneSVG(parent, 'path', { d: 'M0-10v-5M-15-2v5M15-2v5M-7 12h3m8 0h3', class: 'node-eyes' });
  sceneSVG(parent, 'circle', { cy: -15, r: 2, fill: 'currentColor' });
  sceneSVG(parent, 'rect', { x: -12, y: -10, width: 24, height: 20, rx: 7, class: 'node-face' });
  sceneSVG(parent, 'path', { d: 'M-5-3v3M5-3v3M-2 4q2 2 4 0', class: 'node-eyes' });
}
function drawStation(tile, key) {
  const [, color, icon] = destinations[key];
  tile.dataset.station = key;
  tile.style.setProperty('--tint', color);
  const svg = sceneSVG(tile, 'svg', { viewBox: '0 0 60 48', 'aria-hidden': 'true' });
  sceneSVG(svg, 'ellipse', { cx: 30, cy: 36, rx: 27, ry: 9, fill: 'currentColor', opacity: .14 });
  sceneSVG(svg, 'path', { d: 'M5 33q25 12 50 0v4q-25 14-50 0Z', fill: 'currentColor', opacity: .54 });
  sceneSVG(svg, 'path', { d: icon, class: 'building' });
  sceneSVG(svg, 'path', { d: 'M7 9v6m-3-3h6M53 21v4m-2-2h4', stroke: 'currentColor', opacity: .75 });
}

// Friendly names for display labels, never a second shell parser. In particular
// a script containing a test cannot tell us whether the test even ran.
function actionName(op) {
  if (op.station === 'files') return (op.kind === 'edit' ? 'Edit ' : 'Read ') + pathTail(op.path, 1);
  const names = {
    'git status': 'Check for changes', 'git diff': 'Compare changes', 'git log': 'View history',
    'git push': 'Push commits', 'git pull': 'Pull changes', 'git add': 'Stage changes', 'git commit': 'Save a commit',
    'git fetch': 'Fetch updates', 'git merge': 'Merge branches', 'git switch': 'Switch branch',
    'gh pr': 'Pull request', 'gh run': 'GitHub run', 'gh workflow': 'GitHub workflow',
    'gh release': 'GitHub release', 'gh issue': 'GitHub issue',
    'devbox deploy': 'Deploy to Devbox', 'devbox status': 'Check Devbox readiness', 'devbox check': 'Check Devbox health',
    'devbox up': 'Start Devbox', 'devbox down': 'Stop Devbox', 'devbox build': 'Build for Devbox',
    'Shell command': 'Run a command', pytest: 'Run tests',
  };
  const verbs = { test: 'Run tests', lint: 'Check code style', vet: 'Check code', check: 'Run checks', typecheck: 'Check types',
    install: 'Install', build: 'Build', dev: 'Start local development', start: 'Start locally', serve: 'Serve locally', playground: 'Open playground' };
  const label = op.label.replace(/^Script with /, '');
  const action = names[label] || verbs[label.split(' ')[1]] || label;
  return label === op.label ? action : 'Script including “' + action + '”';
}
function resultOf(op) {
  if (op.station === 'files') return ['Requested', 'active'];
  if (op.state === 'failed') return ['Command failed', 'bad'];
  if (op.state === 'requested') return ['Requested', 'active'];
  if (op.observation) {
    const counts = op.observation.match(/(\d+) of (\d+) workloads ready/);
    if (counts) return [counts[1] + '/' + counts[2] + ' ready', counts[1] === counts[2] ? 'good' : 'warn'];
    if (op.observation.startsWith('HTTPS')) return [op.observation.split(' · ')[0], op.observation.includes('passed') ? 'good' : 'bad'];
    return [op.observation.split(' · ').at(-1), 'warn'];
  }
  return ['Command finished', 'good'];
}
function visiblePoint(viewport, box) {
  const clip = viewport.getBoundingClientRect();
  const x = box.x + box.width / 2, y = box.y + box.height / 2;
  if (clip.width && x >= clip.left && x <= clip.right && y >= clip.top && y <= clip.bottom) return { x, y };
}

function createScene(motion, network, footsteps, tiles) {
  const panel = $('#network'), flights = $('#flights');
  let files = false, focus, animationFrame;
  function stop() {
    cancelAnimationFrame(animationFrame);
    flights.replaceChildren();
    for (const { tile } of tiles.values()) tile.classList.remove('arrival');
  }
  function view(showFiles) {
    files = showFiles;
    $('#sky').hidden = $('#sky-info').hidden = files;
    $('#atlas').hidden = !files;
    $('#file-info').hidden = !files || $('#atlas-body').hidden;
    $('#show-agents').setAttribute('aria-pressed', String(!files));
    $('#show-files').setAttribute('aria-pressed', String(files));
    network.updateMotion();
    footsteps.redraw();
    redraw();
  }
  $('#show-agents').onclick = () => view(false);
  $('#show-files').onclick = () => view(true);
  function route(op, live) {
    const target = tiles.get(op.station)?.tile;
    if (!target || target.hidden || !panel.open) return;
    if (live) {
      target.classList.remove('arrival');
      void target.offsetWidth; // consecutive snapshots can arrive mid-animation
      target.classList.add('arrival');
    }
    const point = files ? footsteps.anchor(op) : network.anchor(op.agentId);
    if (!point) return;
    const box = flights.getBoundingClientRect(), icon = target.querySelector('svg').getBoundingClientRect();
    const path = curve({ x: point.x - box.x, y: point.y - box.y }, { x: icon.x + icon.width / 2 - box.x, y: icon.y - box.y + 4 });
    const group = sceneSVG(flights, 'g', { class: live ? 'flight' : 'route', 'data-agent': op.agentId, 'data-station': op.station, 'data-tone': resultOf(op)[1] });
    sceneSVG(group, 'path', { d: path, class: 'trail' });
    if (!live) return;
    const traveler = sceneSVG(group, 'g');
    drawRobot(traveler);
    const movement = sceneSVG(traveler, 'animateMotion', { path, dur: '1.45s', begin: 'indefinite', fill: 'freeze', calcMode: 'spline', keyTimes: '0;1', keyPoints: '0;1', keySplines: '.36 0 .24 1' });
    movement.beginElement();
    setTimeout(() => group.remove(), 1800);
  }
  function redraw() {
    stop();
    if (focus) animationFrame = requestAnimationFrame(() => route(focus, false));
  }
  motion.onChange(redraw);
  panel.addEventListener('toggle', redraw);
  // A badge can wrap below its station without moving the route's endpoints.
  // Only a map resize or pan changes the coordinates used for travel.
  const bounds = new ResizeObserver(redraw);
  for (const viewport of document.querySelectorAll('.network-viewport')) {
    bounds.observe(viewport);
    viewport.addEventListener('scroll', redraw);
  }
  return {
    view,
    reset() { focus = null; stop(); },
    show(latest, fresh) {
      focus = latest;
      cancelAnimationFrame(animationFrame);
      animationFrame = requestAnimationFrame(() => {
        flights.querySelector('.route')?.remove();
        if (focus) route(focus, false);
        if (motion.still() || !panel.open) return;
        for (const event of fresh) {
          if (flights.childElementCount >= 13) break;
          route(event, true);
        }
      });
    },
  };
}
