// Provider requests belong to agents. A workspace snapshot may also reflect
// work by a person or another conversation. Never infer an actor from timing.
function createOperations(selectAgent, agentName, motion) {
  const panel = $('#operations'), list = $('#ops-list'), warning = $('#ops-warn');
  const stations = {
    git: ['Git', 'M6 3v12m0 0a3 3 0 1 0 .01 0M6 14c0-5 12 0 12-8m0 0a3 3 0 1 0-.01 0'],
    run: ['Execution', 'M3 5l7 7-7 7m9-1h9'],
    local: ['Local', 'M2 4h20v13H2zM8 21h8m-4-4v4'],
    delivery: ['Delivery', 'M12 16V3m-6 6 6-6 6 6M3 14v7h18v-7'],
    devbox: ['Devbox', 'M12 2 3 7v10l9 5 9-5V7zM3 7l9 5 9-5m-9 5v10'],
  };
  const notes = {
    git: 'Local Git snapshot across the workspace. Ahead and behind use the last known upstream.',
    run: 'Managed runs and agent requests can show the same work. Titles may include command text.',
    local: 'Workspace services and setup. Preview and logs open in Lazybox.',
    delivery: 'Tracked workspace pull requests and deployment alerts from GitHub.',
    devbox: 'Inspections are snapshots from Devbox status or check with JSON output. A deployment request alone cannot confirm readiness.',
  };
  const tiles = new Map();
  let granted = false, selected = '', session = '', workspace = '', operations = [], cache = {}, signature;
  const clock = at => at ? new Date(at).toLocaleTimeString() : '';
  function element(tag, value) {
    const node = document.createElement(tag);
    if (value) node.textContent = value;
    return node;
  }
  for (const [key, [name, path]] of Object.entries(stations)) {
    const tile = element('button'), badge = element('span');
    const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
    const icon = document.createElementNS(svg.namespaceURI, 'path');
    svg.setAttribute('viewBox', '0 0 24 24');
    svg.setAttribute('aria-hidden', 'true');
    icon.setAttribute('d', path);
    svg.append(icon);
    tile.append(svg, element('strong', name), badge);
    tile.addEventListener('click', () => choose(selected === key ? '' : key));
    tile.addEventListener('animationend', () => tile.classList.remove('arrival'));
    $('.ops-stations').append(tile);
    tiles.set(key, { tile, badge });
  }
  function stop() { for (const { tile } of tiles.values()) tile.classList.remove('arrival'); }
  motion.onChange(stop);
  function choose(key) {
    selected = key;
    list.scrollTop = 0;
    warning.hidden = true;
    refresh();
    render();
  }
  $('#ops-all').addEventListener('click', () => choose(''));
  $('#ops-review').addEventListener('click', async () => {
    try { if ((await lazybox.access.review()).shown) return; } catch {}
    $('#ops-elsewhere').hidden = false;
  });

  // Keep setup approvals visible. Only the selected detail requests other data. Release Watch may query
  // GitHub. Keep each response with the conversation that requested it.
  function refresh() {
    if (!session || !panel.open || document.hidden) return;
    function read(key, seconds, load) {
      const previous = cache[key];
      if (previous?.pending || previous?.next > Date.now()) return;
      const entry = cache[key] = { pending: true, value: previous?.value };
      load().then(value => { entry.value = value; }, () => { entry.value = null; }).finally(() => {
        entry.pending = false;
        entry.next = Date.now() + seconds * 1000;
        if (cache[key] === entry) render();
      });
    }
    if (selected === 'run') read('runs', 6, () => lazybox.commands.list(session));
    if (!workspace) return;
    if (selected === 'git') read('git', 20, () => lazybox.git.focused());
    read('local', selected === 'local' ? 6 : 20, () => lazybox.runtime.read(workspace));
    if (selected === 'delivery') {
      read('pulls', 20, () => lazybox.pulls.list(workspace));
      read('alerts', 60, () => lazybox.releases.list(workspace));
    } else if (cache.alerts?.next <= Date.now()) {
      delete cache.alerts;
      delete cache.pulls;
    }
  }
  function row(title, detail, tone = '', actions = []) {
    const item = element('li'), label = element('div'), buttons = element('div');
    item.dataset.tone = tone;
    label.append(element('strong', title), element('span', detail));
    item.append(label);
    for (const [caption, action] of actions) {
      const button = element('button', caption);
      const scope = cache;
      button.addEventListener('click', async () => {
        warning.hidden = true;
        try { await action(); }
        catch { if (cache === scope) { warning.hidden = false; text(warning, 'Could not open this item. Check that the workspace and target are still available.'); } }
      });
      buttons.append(button);
    }
    if (buttons.childElementCount) item.append(buttons);
    list.append(item);
  }
  function source(key, name, display) {
    const value = cache[key]?.value;
    if (!value) return row(name, value === null ? 'Unavailable. Will retry.' : 'Loading…', value === null ? 'warn' : '');
    display(value);
    if (value.truncated) row(name, 'Partial results', 'warn');
  }
  function heading(title) {
    const item = element('li', title);
    item.className = 'ops-heading';
    list.append(item);
  }
  function details() {
    if (selected === 'run') heading('Managed runs');
    if (selected === 'run') source('runs', 'Managed runs', ({ commands }) => {
      if (!commands.length) row('No managed runs', 'Shell requests may still appear below.');
      for (const c of commands.sort((a, b) => b.startedAt - a.startedAt).slice(0, 20)) {
        const state = c.queued ? 'Queued' : c.piped ? 'Piped · exit unknown' : c.state;
        row(c.title || 'Command', [c.workspace ? 'Workspace' : 'Conversation', clock(c.startedAt), state,
          c.piped || c.exitCode == null ? '' : 'exit ' + c.exitCode].filter(Boolean).join(' · '), c.state === 'failed' ? 'bad' : '');
      }
      if (commands.length > 20) row('Showing 20 most recent runs', 'Open the console for more.');
    });
    if (!workspace && ['git', 'local', 'delivery'].includes(selected)) return row('No workspace selected', 'Select a workspace to see status.');
    if (selected === 'git') source('git', 'Git status', ({ workspaceId, repositories }) => {
      if (workspaceId !== workspace || !repositories.length) return row('No repository status available', '');
      for (const r of repositories) {
        if (r.unavailable) { row(r.member, 'Status unavailable', 'warn'); continue; }
        const changes = r.dirty || r.dirtyTruncated ? r.dirty + (r.dirtyTruncated ? '+' : '') + ' changed' : 'Clean';
        row(r.member + ' · ' + (r.branch || 'Detached HEAD'), [r.head.slice(0, 9), changes, r.upstream ?
          r.ahead + ' ahead · ' + r.behind + ' behind ' + r.upstream : 'No upstream'].filter(Boolean).join(' · '));
      }
    });
    if (selected === 'local') source('local', 'Workspace runtime', ({ services, setups }) => {
      if (!services.length && !setups.length) row('No workspace services configured', 'Other commands appear under Execution.');
      const open = (kind, id) => () => lazybox.runtime.show(workspace, kind, id);
      for (const s of setups.toSorted((a, b) => Number(b.pendingApproval) - Number(a.pendingApproval))) row(s.member + ' setup', s.pendingApproval ? 'Needs approval' : s.state,
        s.pendingApproval ? 'warn' : s.state === 'failed' ? 'bad' : '', [['Setup', open('setup', s.member)]]);
      for (const s of services) {
        const buttons = [['Service', open('service', s.id)]];
        if (s.preview) buttons.push(['Preview', open('preview', s.id)]);
        if (s.hasLog) buttons.push(['Logs', open('logs', s.id)]);
        row(s.name, [s.member, s.state, s.port && 'port ' + s.port].filter(Boolean).join(' · '), s.state === 'failed' ? 'bad' : '', buttons);
      }
    });
    if (selected === 'delivery') {
      const link = (title, url) => [title, () => lazybox.github.open(url)];
      source('alerts', 'Deployments', ({ items, truncated }) => {
        if (!items.length) row(truncated ? 'No alerts in partial results' : 'No reported deployment alerts', '');
        for (const a of items) row(a.repository + ' · ' + a.environment, a.reason.replaceAll('_', ' '), 'warn', a.url ? [link('Open', a.url)] : []);
      });
      source('pulls', 'Pull requests', ({ pulls, error }) => {
        if (error) row('GitHub tracking unavailable', 'Saved results may be outdated.', 'warn');
        else if (!pulls.length) row('No tracked pull requests', '');
        for (const p of pulls) {
          const buttons = p.url ? [link('Open', p.url)] : [];
          if (p.checkUrl) buttons.push(link('Check', p.checkUrl));
          row(p.repository + ' #' + p.number + ' · ' + p.title, [p.status, p.detail, p.checks].filter(Boolean).join(' · '),
            p.failingChecks.length ? 'bad' : '', buttons);
        }
      });
    }
  }
  function summary(key, last) {
    if (key === 'local') {
      const runtime = cache.local?.value;
      if (runtime?.setups.some(s => s.pendingApproval)) return ['Setup approval', 'warn'];
      if (runtime?.setups.some(s => s.state === 'failed') || runtime?.services.some(s => s.state === 'failed')) return ['Failed', 'bad'];
    }
    if (key === 'delivery') {
      const alerts = cache.alerts;
      if (alerts?.value?.items.length) {
        return alerts.value.items.some(a => a.reason === 'deployment_approval') ? ['Deploy approval', 'warn'] : ['Deploy failed', 'bad'];
      }
      if (cache.pulls?.value?.pulls.some(p => p.failingChecks.length)) return ['Checks failed', 'bad'];
      if (alerts?.value === null || alerts?.value?.truncated) return ['Check coverage', 'warn'];
      if (!alerts && last?.state !== 'failed') return ['Check alerts', ''];
    }
    if (last?.state === 'failed') return ['Failed', 'bad'];
    if (last?.observation) {
      const counts = last.observation.match(/(\d+) of (\d+) workloads ready/);
      if (counts) return [counts[1] + '/' + counts[2] + ' ready', counts[1] === counts[2] ? '' : 'warn'];
      return [last.observation.split(' · ').at(-1), last.observation.includes('passed') ? '' : 'warn'];
    }
    return [last?.label || 'Details', last?.state === 'requested' ? 'active' : ''];
  }
  function render() {
    if (!session) return;
    const rows = operations.filter(op => !selected || selected === op.station).map(op => ({ ...op, agent: agentName(op.agentId) }));
    for (const [key, { tile, badge }] of tiles) {
      const last = operations.find(op => op.station === key);
      tile.setAttribute('aria-pressed', String(selected === key));
      const [summaryText, tone] = summary(key, last);
      tile.dataset.tone = tone;
      text(badge, summaryText);
      tile.title = [summaryText, last && last.label + ' · ' + last.state, last && clock(last.at), notes[key]].filter(Boolean).join(' — ');
    }
    const next = JSON.stringify([selected, rows, Object.values(cache).map(entry => entry.value)]);
    if (signature === next) return;
    signature = next;
    $('#ops-all').hidden = !selected;
    text($('#ops-title'), selected ? stations[selected][0] : 'Recent agent requests');
    text($('#ops-note'), notes[selected] || 'Select a category for details. Results apply to the entire shell call.');
    list.replaceChildren();
    details();
    if (selected && selected !== 'devbox') heading('Agent requests · whole shell result');
    if (!rows.length) row('No recent agent requests' + (selected ? ' here' : ''), 'Only reported shell calls appear here.');
    for (const op of rows) {
      const actor = op.agent || (op.agentId === 'root' ? 'Main agent' : 'Agent ' + op.agentId.slice(-8));
      row(actor + ' · ' + op.label, [clock(op.at), 'Shell ' + op.state, op.observation].filter(Boolean).join(' · '),
        op.state === 'failed' ? 'bad' : op.state === 'requested' ? 'active' : '', op.agent ? [['Inspect agent', () => selectAgent(op.agentId)]] : []);
    }
  }
  function disconnect() {
    session = workspace = selected = '';
    operations = []; cache = {}; signature = undefined;
    stop(); list.replaceChildren(); warning.hidden = true;
    $('#ops-body').hidden = true;
  }
  return {
    access(grants) {
      granted = grants.includes('read:operations');
      $('#ops-lock').hidden = granted;
    },
    observe(next) {
      if (!granted) return;
      if (next.sessionId !== session || next.workspaceId !== workspace) disconnect();
      if (!next.sessionId) return;
      const recent = [...(next.operations || [])].reverse();
      if (session && panel.open && !motion.still()) {
        for (const op of recent) {
          const old = operations.find(item => item.sequence === op.sequence);
          if (!old || old.state !== op.state) tiles.get(op.station)?.tile.classList.add('arrival');
        }
      }
      session = next.sessionId; workspace = next.workspaceId;
      operations = recent;
      $('#ops-body').hidden = false;
      refresh();
      render();
    },
    disconnect,
  };
}
