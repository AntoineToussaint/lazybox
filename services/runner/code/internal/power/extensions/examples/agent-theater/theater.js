const $ = selector => document.querySelector(selector);
const cast = $('#cast');
const actors = new Map();
const states = new Map([
  ['starting', ['Starting', 'active', 'working']],
  ['running', ['Working', 'active', 'working']],
  ['switching_profile', ['Switching account', 'active', 'working']],
  ['waiting_input', ['Needs input', 'warn', 'attention']],
  ['waiting_approval', ['Needs approval', 'warn', 'attention']],
  ['failed', ['Failed', 'bad', 'attention']],
  ['done', ['Finished', 'good', 'finished']],
  ['ready', ['Idle', 'quiet', 'other']],
  ['interrupted', ['Interrupted', 'warn', 'other']],
  ['stopped', ['Stopped', 'quiet', 'other']],
]);
const phase = state => states.get(state) || ['Not reported', 'quiet', 'other'];
const terminal = new Set(['done', 'failed', 'stopped', 'interrupted']);
const steps = new Map([['requesting', 'Calling the model'], ['thinking', 'Thinking'], ['responding', 'Writing'], ['compacting', 'Compacting']]);
let snapshot = { sessionId: '', agents: [] };
let selectedId = '';
let order = [];
let filter = 'all';
let view = 'list';
let access = { names: false, messages: false, files: false };
const collapsed = new Set();
const motion = createMotion();
const network = createAgentNetwork(id => select(id, true), motion);
const lanes = createTimeline(id => select(id, true));
const agentName = id => actors.has(id) ? taskName(actors.get(id).agent) : '';
const footsteps = createFootsteps(id => select(id, true), agentName, motion);
const operations = createOperations(id => {
  select(id);
  $('#detail').scrollIntoView({ block: 'nearest', behavior: 'instant' });
  $('#detail').focus({ preventScroll: true });
}, agentName, motion, network, footsteps);
let spendSamples = [];

const UNNAMED = 'Unnamed agent · ';
const formatTokens = n => n >= 1e6 ? (n / 1e6).toFixed(1) + 'M' : n >= 10_000 ? Math.round(n / 1000) + 'k' : n >= 1000 ? (n / 1000).toFixed(1) + 'k' : String(n);
function text(node, value) { if (node.textContent !== value) node.textContent = value; }
function taskName(agent) {
  if (agent.name && agent.name !== 'Agent') return agent.name;
  if (agent.brief) return agent.brief.split('\n')[0].slice(0, 100);
  return UNNAMED + agent.id.slice(-8);
}
// A name short enough to stand beside a mark on a drawing: an agent nobody named goes by its id.
function markName(label) { return label.startsWith(UNNAMED) ? 'Agent · ' + label.slice(UNNAMED.length) : label; }
// One motion policy for every drawing: the person's Pause and the system's
// reduced-motion setting; a hidden page never animates.
function createMotion() {
  const button = document.querySelector('#motion'), reduced = matchMedia('(prefers-reduced-motion: reduce)'), listeners = [];
  let paused = false, visible = true, quiet = true;
  const update = () => {
    button.textContent = reduced.matches ? 'Reduced motion' : paused ? 'Resume motion' : 'Pause motion';
    button.disabled = reduced.matches;
    button.setAttribute('aria-pressed', String(paused || reduced.matches));
    for (const listener of listeners) listener();
  };
  button.addEventListener('click', () => { paused = !paused; update(); });
  reduced.addEventListener('change', update);
  const visibility = () => { quiet = true; update(); };
  lazybox.on('visibility', value => { visible = value; visibility(); });
  document.addEventListener('visibilitychange', visibility);
  update();
  return { still: () => paused || reduced.matches || document.hidden || !visible,
    catchUp() { const baseline = quiet; quiet = false; return baseline; },
    onChange(listener) { listeners.push(listener); } };
}
function duration(agent) {
  const active = ['working', 'attention'].includes(phase(agent.status)[2]) && !terminal.has(agent.status);
  const until = terminal.has(agent.status) ? agent.endedAt : active ? Date.now() : 0;
  if (!(agent.startedAt > 0 && until >= agent.startedAt)) return '—';
  const seconds = Math.floor((until - agent.startedAt) / 1000);
  if (seconds < 60) return seconds + 's';
  const minutes = Math.floor(seconds / 60);
  return minutes < 60 ? minutes + 'm ' + seconds % 60 + 's' : Math.floor(minutes / 60) + 'h ' + minutes % 60 + 'm';
}
function step(agent) { return agent.phase === 'tool' && agent.tool ? 'Running ' + agent.tool : steps.get(agent.phase) || ''; }
function latest(agent) {
  if (terminal.has(agent.status)) return agent.outcome || (access.messages ? 'No report captured. Open the transcript for more.' : 'Report excerpts need access approval.');
  if (agent.detail) return agent.detail;
  if (phase(agent.status)[2] === 'working' && step(agent)) return step(agent);
  return agent.brief || (access.messages ? 'No progress update captured.' : 'Briefs and updates need access approval.');
}
function matches(agent) {
  const query = $('#search').value.trim().toLocaleLowerCase();
  return (filter === 'all' || phase(agent.status)[2] === filter) &&
    (!query || [taskName(agent), agent.id, agent.brief, agent.detail, agent.outcome].some(value => (value || '').toLocaleLowerCase().includes(query)));
}
function prioritize() {
  const priority = agent => ({ waiting_input: 0, waiting_approval: 0, failed: 1, running: 2, starting: 2, switching_profile: 2, unknown: 3, ready: 4, stopped: 4, interrupted: 4, done: 5 })[agent.status] ?? 3;
  order.sort((a, b) => priority(actors.get(a).agent) - priority(actors.get(b).agent));
}
function select(id, focus = false) {
  if (!actors.has(id)) return;
  selectedId = id;
  report('');
  render();
  $('#detail').scrollTop = 0;
  if (focus && matchMedia('(max-width: 850px)').matches) {
    $('#detail').scrollIntoView({ block: 'nearest', behavior: 'instant' });
    $('#detail').focus({ preventScroll: true });
  }
}
function newActor(agent) {
  const row = $('#agent').content.firstElementChild.cloneNode(true);
  const task = row.querySelector('.task');
  task.addEventListener('click', () => select(agent.id, true));
  task.addEventListener('keydown', event => {
    if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) return;
    const shown = [...cast.children].filter(node => !node.hidden);
    const index = shown.indexOf(row);
    const next = event.key === 'Home' ? 0 : event.key === 'End' ? shown.length - 1 : Math.max(0, Math.min(shown.length - 1, index + (event.key === 'ArrowDown' ? 1 : -1)));
    event.preventDefault();
    shown[next]?.querySelector('.task').focus();
  });
  row.querySelector('.branch').addEventListener('click', () => {
    if (collapsed.has(agent.id)) collapsed.delete(agent.id); else collapsed.add(agent.id);
    render();
  });
  return { row, agent };
}
function hierarchy() {
  const children = new Map();
  for (const id of order) {
    const parent = actors.get(id).agent.parentId;
    if (!children.has(parent)) children.set(parent, []);
    children.get(parent).push(id);
  }
  const result = [], visited = new Set();
  const walk = (id, depth, hidden) => {
    if (visited.has(id)) return;
    visited.add(id);
    const childIds = children.get(id) || [];
    result.push({ id, depth, hidden, children: childIds.length });
    for (const child of childIds) walk(child, depth + 1, hidden || (collapsed.has(id) && !$('#search').value.trim() && filter === 'all'));
  };
  for (const id of order) {
    const parent = actors.get(id).agent.parentId;
    if (!actors.has(parent) || parent === id) walk(id, 0, false);
  }
  // Malformed/cyclic reported relationships must not make agents disappear.
  for (const id of order) if (!visited.has(id)) walk(id, 0, false);
  return result;
}
function render() {
  const direct = new Set(order.filter(id => matches(actors.get(id).agent)));
  const visible = new Set(direct);
  if (view === 'tree') for (const id of direct) {
    let parent = actors.get(id).agent.parentId;
    const visited = new Set([id]);
    while (actors.has(parent) && !visited.has(parent)) {
      visible.add(parent); visited.add(parent); parent = actors.get(parent).agent.parentId;
    }
  }
  const rows = view === 'tree' ? hierarchy() : order.map(id => ({ id, depth: 0, hidden: false, children: 0 }));
  let cursor = cast.firstElementChild;
  for (const item of rows) {
    const { row, agent } = actors.get(item.id);
    row.hidden = !visible.has(item.id) || item.hidden;
    row.style.setProperty('--indent', Math.min(item.depth, 12) * 14 + 'px');
    row.dataset.tone = phase(agent.status)[1];
    const branch = row.querySelector('.branch');
    branch.hidden = view !== 'tree' || !item.children;
    branch.setAttribute('aria-label', (collapsed.has(item.id) ? 'Expand ' : 'Collapse ') + taskName(agent));
    branch.setAttribute('aria-expanded', String(!collapsed.has(item.id)));
    text(branch, collapsed.has(item.id) ? '+' : '−');
    const button = row.querySelector('.task');
    button.setAttribute('aria-current', String(item.id === selectedId));
    button.setAttribute('aria-label', taskName(agent) + ' — ' + phase(agent.status)[0]);
    text(row.querySelector('.name'), taskName(agent));
    text(row.querySelector('.latest'), latest(agent));
    text(row.querySelector('.state'), phase(agent.status)[0]);
    text(row.querySelector('.tokens'), agent.tokens ? formatTokens(agent.tokens) : '—');
    text(row.querySelector('.elapsed'), duration(agent));
    if (row !== cursor) cast.insertBefore(row, cursor);
    cursor = row.nextElementSibling;
  }
  $('#empty').hidden = direct.size > 0;
  // Background commands are not agents. Say that they exist rather than show an empty list beside a busy conversation.
  const commands = snapshot.backgroundCommands || 0, counted = commands + ' background ' + (commands === 1 ? 'command' : 'commands');
  const commandsNote = commands ? counted + ' not shown' : '';
  text($('#empty'), actors.size ? 'No agents match this filter.'
    : commands ? 'No subagents in this conversation. Its activity holds ' + counted + ', which are not agents: find them under Background work in the conversation.'
    : 'No subagents yet. Work will appear here when this conversation delegates a task.');
  text($('#results'), direct.size + ' of ' + actors.size + ' agents' + (view === 'tree' && visible.size > direct.size ? ' · parent rows included' : '') + (commandsNote ? ' · ' + commandsNote : ''));
  $('#clear').hidden = filter === 'all' && !$('#search').value;
  const counts = { all: actors.size, attention: 0, working: 0, finished: 0, other: 0 };
  for (const { agent } of actors.values()) counts[phase(agent.status)[2]]++;
  for (const button of document.querySelectorAll('[data-filter]')) {
    text(button.querySelector('strong'), String(counts[button.dataset.filter]));
    button.setAttribute('aria-pressed', String(filter === button.dataset.filter));
  }
  $('#list-view').setAttribute('aria-pressed', String(view === 'list'));
  $('#tree-view').setAttribute('aria-pressed', String(view === 'tree'));
  $('#lane-view').setAttribute('aria-pressed', String(view === 'lanes'));
  cast.hidden = view === 'lanes';
  $('.columns').hidden = view === 'lanes';
  $('#lanes').hidden = view !== 'lanes';
  if (view === 'lanes') lanes.render(order.filter(id => direct.has(id)).map(id => {
    const agent = actors.get(id).agent;
    return { id, label: taskName(agent), state: phase(agent.status)[0], tone: phase(agent.status)[1],
      terminal: terminal.has(agent.status), startedAt: agent.startedAt, endedAt: agent.endedAt,
      step: step(agent) || (phase(agent.status)[2] === 'working' ? 'Working' : ''),
      tokens: agent.tokens || 0, tokensLabel: formatTokens(agent.tokens || 0) };
  }), selectedId);
  renderDetail(direct);
  footsteps.select(selectedId);
  network.render(order.map(id => {
    const agent = actors.get(id).agent;
    return { ...agent, label: taskName(agent), state: phase(agent.status)[0], tone: phase(agent.status)[1], working: agent.status === 'running', activity: agent.status === 'running' ? step(agent) || 'Working' : phase(agent.status)[0], matches: direct.has(id) };
  }), selectedId, { state: phase(snapshot.mainStatus)[0], tone: phase(snapshot.mainStatus)[1], working: snapshot.mainStatus === 'running' });
}
function excerpt(selector, value, fallback) {
  const node = $(selector);
  text(node, value || fallback);
  node.classList.toggle('missing', !value);
}
function renderDetail(direct) {
  const agent = actors.get(selectedId)?.agent;
  $('#choose').hidden = !!agent;
  $('#selected').hidden = !agent;
  if (!agent) return;
  text($('#detail-name'), taskName(agent));
  text($('#detail-state'), [phase(agent.status)[0], phase(agent.status)[2] === 'working' ? step(agent) : '', duration(agent) === '—' ? 'Duration unavailable' : duration(agent) + ' in reported run'].filter(Boolean).join(' · '));
  text($('#detail-id'), agent.id);
  text($('#detail-type'), agent.agentType || '');
  $('#type-line').hidden = !agent.agentType;
  $('#usage-line').hidden = !agent.tokens && !agent.toolUses;
  text($('#detail-usage'), [agent.tokens ? formatTokens(agent.tokens) + ' tokens' : '', agent.toolUses ? agent.toolUses + ' tool calls' : ''].filter(Boolean).join(' · '));
  const parent = actors.get(agent.parentId)?.agent;
  $('#parent').hidden = !parent;
  $('#parent-label').hidden = !!parent;
  text($('#parent'), parent ? taskName(parent) : '');
  $('#parent').onclick = () => select(agent.parentId, true);
  text($('#parent-label'), agent.parentId === 'root' ? 'Main agent' : 'Parent not in this snapshot');
  $('#filtered-selection').hidden = direct.has(selectedId);
  $('#missing-name').hidden = !!agent.name && agent.name !== 'Agent';
  text($('#missing-name'), !access.names ? 'Task names are not approved for this panel.' : 'No task name was captured. The assignment or agent ID is shown instead.');
  excerpt('#brief', agent.brief, access.messages ? 'No assignment was captured in this snapshot.' : 'Assignment excerpts need access approval.');
  excerpt('#progress', agent.detail, access.messages ? (phase(agent.status)[2] === 'working' && step(agent) ? step(agent) : 'No progress update was captured.') : 'Progress excerpts need access approval.');
  const missingReport = terminal.has(agent.status) ? 'No report was captured. Check the agent transcript for available results.' :
    phase(agent.status)[0] === 'Not reported' ? 'No final outcome is recorded in this snapshot.' : 'No final report yet.';
  excerpt('#outcome', agent.outcome, access.messages ? missingReport : 'Reply excerpts need access approval.');
  $('#inspect').setAttribute('aria-label', 'Open recorded transcript for ' + taskName(agent));
}
function show(next) {
  const changed = next.sessionId !== snapshot.sessionId;
  if (changed) {
    actors.clear(); order = []; cast.replaceChildren(); selectedId = ''; collapsed.clear(); report('');
    filter = 'all'; $('#search').value = ''; $('#detail').scrollTop = 0;
    spendSamples = []; lanes.reset();
  }
  const quiet = motion.catchUp() || changed || !!connectionNotice;
  network.observe(next, quiet);
  snapshot = next;
  $('#stage').hidden = !next.sessionId;
  $('#conversation').hidden = !next.sessionId;
  $('#partial').hidden = !next.sessionId || !next.truncated;
  text($('#status'), next.sessionId ? 'Main agent: ' + phase(next.mainStatus)[0] + ' · live activity' : 'Open a conversation to see its delegated work.');
  $('#access').hidden = !next.sessionId || (access.names && access.messages);
  text($('#access'), (!access.names ? 'Task names are hidden. ' : '') + (!access.messages ? 'Assignment, progress and reply excerpts are hidden. ' : '') + 'Use Review access in this panel’s toolbar to allow them. The task list still shows reported states.');
  const current = new Set(next.agents.map(agent => agent.id));
  for (const [id, actor] of actors) if (!current.has(id)) { actor.row.remove(); actors.delete(id); }
  order = order.filter(id => current.has(id));
  for (const agent of next.agents) {
    if (!actors.has(agent.id)) { actors.set(agent.id, newActor(agent)); order.push(agent.id); }
    actors.get(agent.id).agent = agent;
  }
  if (changed) prioritize();
  if (!actors.has(selectedId)) selectedId = order[0] || '';
  // After the agents are known, so a touch can name who walked.
  const touches = footsteps.observe(access.files ? next : {}, changed, quiet);
  // The spend ticker: the agents' reported tokens, and their rise per minute
  // over the last observed minute.
  const total = [...actors.values()].reduce((sum, { agent }) => sum + (agent.tokens || 0), 0);
  const at = Date.now();
  spendSamples.push({ at, total });
  while (spendSamples.length > 1 && at - spendSamples[0].at > 75_000) spendSamples.shift();
  const base = spendSamples[0], span = at - base.at;
  const rise = span > 5000 ? Math.max(0, total - base.total) * 60_000 / span : 0;
  $('#spend').hidden = !next.sessionId || !total;
  text($('#spend'), formatTokens(total) + ' tokens across agents' + (rise >= 50 ? ' · +' + formatTokens(Math.round(rise)) + '/min' : ''));
  render();
  operations.observe(next, touches, quiet);
}
let actionNotice = '', connectionNotice = '';
function report(value) { actionNotice = value; refreshNotice(); }
function refreshNotice() { const value = connectionNotice || actionNotice; text($('#notice'), value); $('#notice').hidden = !value; }
for (const button of document.querySelectorAll('[data-filter]')) button.addEventListener('click', () => { filter = button.dataset.filter; render(); });
$('#search').addEventListener('input', render);
$('#clear').addEventListener('click', () => { filter = 'all'; $('#search').value = ''; render(); $('#search').focus(); });
$('#list-view').addEventListener('click', () => { view = 'list'; render(); });
$('#lane-view').addEventListener('click', () => { view = 'lanes'; render(); });
$('#tree-view').addEventListener('click', () => { view = 'tree'; render(); });
$('#prioritize').addEventListener('click', () => { prioritize(); render(); });
$('#inspect').addEventListener('click', async () => {
  const id = selectedId, session = snapshot.sessionId;
  $('#inspect').disabled = true;
  try {
    const { shown } = await lazybox.subagents.open(id);
    if (session === snapshot.sessionId && id === selectedId) report(shown ? '' : 'The transcript could not be opened. Try the subagent in Background work.');
  } catch { if (session === snapshot.sessionId && id === selectedId) report('Could not open this agent’s transcript.'); }
  finally { $('#inspect').disabled = false; }
});
$('#conversation').addEventListener('click', async () => {
  const session = snapshot.sessionId;
  if (!session) return;
  try { await lazybox.conversations.show(session); } catch { if (session === snapshot.sessionId) report('Could not open this conversation.'); }
});
lazybox.ready.then(hello => {
  access = { names: hello.grants.includes('read:subagent-names'), messages: hello.grants.includes('read:subagent-messages'), files: hello.grants.includes('read:subagent-files') };
  footsteps.access(access.files);
  operations.access(hello.grants);
  lazybox.every(1000, async () => {
    try { show(await lazybox.subagents.focused()); connectionNotice = ''; refreshNotice(); }
    catch (error) {
      // Keep the last readable snapshot and selection during a temporary loss.
      network.disconnect();
      operations.disconnect();
      text($('#status'), 'Activity disconnected');
      connectionNotice = error?.code === 'not-granted' ? 'Subagent activity access is not approved. Review access in the panel toolbar.' : 'Updates are unavailable. Showing the last received snapshot; reconnecting…';
      refreshNotice();
    }
  });
});
