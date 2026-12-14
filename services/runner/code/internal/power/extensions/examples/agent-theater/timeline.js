// The time lane: one horizontal bar per agent from its reported start to its
// reported end (or to now while it works), with the phase changes this panel
// observed while open. A view of the snapshots, not a journal: transitions
// before the panel opened are not replayed, and the semantic twin stays the
// Tasks list.
function createTimeline(selectAgent) {
  const svg = document.querySelector('#lane-map');
  const note = document.querySelector('#lane-note');
  const WIDTH = 900, LABEL = 168, RIGHT = 56, ROW = 22, TOP = 26, AXIS = 18;
  const WINDOW_MS = 30 * 60_000, MAX_LANES = 40;
  // Phase transitions observed across polls, per agent: [{at, step}], bounded.
  const seen = new Map();
  const make = (tag, attributes = {}, parent = svg) => {
    const node = document.createElementNS('http://www.w3.org/2000/svg', tag);
    for (const [key, value] of Object.entries(attributes)) node.setAttribute(key, value);
    parent.append(node);
    return node;
  };
  const clock = at => new Date(at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' });

  function observe(rows, now) {
    for (const row of rows) {
      const step = row.terminal ? '' : row.step;
      const trail = seen.get(row.id) || [];
      if (!seen.has(row.id)) seen.set(row.id, trail);
      if ((trail.at(-1)?.step || '') !== step) trail.push({ at: now, step });
      if (trail.length > 120) trail.splice(0, trail.length - 120);
    }
  }

  function render(rows, selectedId) {
    const now = Date.now();
    observe(rows, now);
    for (const id of [...seen.keys()]) if (!rows.some(row => row.id === id)) seen.delete(id);
    const lanes = rows.slice(0, MAX_LANES);
    const timed = lanes.filter(row => row.startedAt > 0);
    const earliest = timed.length ? Math.min(...timed.map(row => row.startedAt)) : now - 60_000;
    const start = Math.max(earliest, now - WINDOW_MS);
    const span = Math.max(now - start, 30_000);
    const x = at => LABEL + ((Math.min(Math.max(at, start), now) - start) / span) * (WIDTH - LABEL - RIGHT);
    const height = TOP + lanes.length * ROW + AXIS;
    svg.setAttribute('viewBox', `0 0 ${WIDTH} ${height}`);
    svg.style.blockSize = height + 'px';
    svg.replaceChildren();
    // The axis: the window's edges and quarters, then the moving "now" line.
    for (let i = 0; i <= 4; i++) {
      const at = start + (span * i) / 4;
      make('line', { x1: x(at), y1: TOP - 12, x2: x(at), y2: height - AXIS, class: 'lane-grid' });
      make('text', { x: x(at), y: 12, 'text-anchor': i === 0 ? 'start' : i === 4 ? 'end' : 'middle', class: 'lane-axis' }).textContent = i === 4 ? 'now' : clock(at);
    }
    lanes.forEach((row, index) => {
      const y = TOP + index * ROW;
      const group = make('g', {
        class: 'lane' + (row.id === selectedId ? ' selected' : ''), 'data-agent': row.id, 'data-tone': row.tone,
        role: 'button', tabindex: '0',
        'aria-label': `${row.label} — ${row.state}` + (row.startedAt > 0 ? `, started ${clock(row.startedAt)}` : ', no reported start') + (row.tokens ? `, ${row.tokensLabel} tokens` : ''),
      });
      group.addEventListener('click', () => selectAgent(row.id));
      group.addEventListener('keydown', event => { if (event.key === 'Enter' || event.key === ' ') { event.preventDefault(); selectAgent(row.id); } });
      make('rect', { x: 0, y: y - 14, width: WIDTH, height: ROW, class: 'lane-hit' }, group);
      const label = make('text', { x: 4, y, class: 'lane-label' }, group);
      label.textContent = row.label.length > 24 ? row.label.slice(0, 23) + '…' : row.label;
      if (row.startedAt > 0) {
        const until = row.terminal && row.endedAt >= row.startedAt ? row.endedAt : now;
        const left = x(row.startedAt), right = Math.max(x(until), left + 2);
        if (row.startedAt < start) make('text', { x: LABEL - 7, y, class: 'lane-axis' }, group).textContent = '…';
        make('rect', { x: left, y: y - 5, width: right - left, height: 7, rx: 2, class: 'lane-bar' + (row.terminal ? '' : ' running') }, group);
        for (const mark of seen.get(row.id) || []) {
          if (mark.at < start || mark.at < row.startedAt || !mark.step) continue;
          const tick = make('rect', { x: x(mark.at), y: y - 9, width: 1.6, height: 4, class: 'lane-tick' }, group);
          make('title', {}, tick).textContent = clock(mark.at) + ' · ' + mark.step;
        }
        const tail = make('text', { x: Math.min(right + 5, WIDTH - 4), y, class: 'lane-tokens' }, group);
        tail.textContent = row.tokens ? row.tokensLabel : '';
      } else {
        make('text', { x: LABEL, y, class: 'lane-axis' }, group).textContent = 'no reported run time';
      }
    });
    make('line', { x1: x(now), y1: TOP - 12, x2: x(now), y2: height - AXIS, class: 'lane-now' });
    const clamped = timed.some(row => row.startedAt < start);
    note.textContent = [
      rows.length > lanes.length ? `Showing the first ${MAX_LANES} of ${rows.length} agents; narrow the filter for the rest.` : '',
      clamped ? 'The window shows the last 30 minutes; earlier starts run off the left edge.' : '',
      'Phase ticks cover only what this panel observed while open.',
    ].filter(Boolean).join(' ');
  }

  return { render, reset: () => seen.clear() };
}
