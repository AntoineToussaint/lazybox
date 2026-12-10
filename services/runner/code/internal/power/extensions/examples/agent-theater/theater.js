const status = document.querySelector('#status');
const stage = document.querySelector('#stage');
const notice = document.querySelector('#notice');
const partial = document.querySelector('#partial');
const lead = document.querySelector('.lead');
const cast = document.querySelector('#cast');
const conversation = document.querySelector('#conversation');
const template = document.querySelector('#agent');
const actors = new Map();

const states = new Map([
  ['starting', ['Starting', 'active']],
  ['ready', ['Ready', 'quiet']],
  ['running', ['Working', 'active']],
  ['waiting_input', ['Waiting for input', 'warn']],
  ['waiting_approval', ['Waiting for approval', 'warn']],
  ['switching_profile', ['Switching account', 'warn']],
  ['done', ['Finished', 'good']],
  ['interrupted', ['Interrupted', 'warn']],
  ['stopped', ['Stopped', 'warn']],
  ['failed', ['Failed', 'bad']],
]);
const phase = agentStatus => states.get(agentStatus) || ['Outcome unknown', 'quiet'];
const terminal = new Set(['done', 'failed', 'stopped', 'interrupted']);
const steps = new Map([
  ['working', 'Working'],
  ['requesting', 'Calling the model'],
  ['thinking', 'Thinking'],
  ['responding', 'Writing'],
  ['compacting', 'Compacting'],
]);
let sessionId = '';
let nextNumber = 1;

const actorName = actor => actor.agent?.name && actor.agent.name !== 'Agent' ? actor.agent.name : `Subagent ${actor.number}`;

function duration(ms) {
  if (!(ms > 0)) return '';
  const s = Math.round(ms / 1000);
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m${String(s % 60).padStart(2, '0')}s`;
  return `${Math.floor(m / 60)}h${String(m % 60).padStart(2, '0')}m`;
}

// One line under the name: status, the step inside the turn, and how long
// it has been at work ("Working · Running Bash · 1m12s").
function stateText(agent) {
  const [label, tone] = phase(agent.status);
  const parts = [label];
  if (tone === 'active') {
    const step = agent.phase === 'tool' && agent.tool ? `Running ${agent.tool}` : steps.get(agent.phase) || '';
    if (step && step !== label) parts.push(step);
  }
  const until = terminal.has(agent.status) ? agent.endedAt : Date.now();
  const span = duration(agent.startedAt > 0 ? until - agent.startedAt : 0);
  if (span) parts.push(span);
  return parts.join(' · ');
}

// A quoted excerpt (the brief, the outcome): hidden without text, clamped to
// a few lines, and the person's click unclamps it.
function quote(button, text) {
  button.hidden = !text;
  if (text && button.textContent !== text) button.textContent = text;
}

function show({ sessionId: nextSession, mainStatus, agents, truncated = false }) {
  const sameSession = nextSession === sessionId;
  if (!sameSession) {
    actors.clear();
    cast.replaceChildren();
    sessionId = nextSession;
    nextNumber = 1;
    report('');
  }
  partial.hidden = !sessionId || !truncated;
  conversation.hidden = !sessionId;
  stage.hidden = !sessionId;
  status.textContent = !sessionId ? 'Open a conversation to watch its subagents.'
    : !agents.length ? 'Waiting for the main agent to delegate.'
    : '';
  if (!sessionId) return;
  const [mainLabel, mainTone] = phase(mainStatus);
  const working = agents.filter(agent => phase(agent.status)[1] === 'active').length;
  const finished = agents.filter(agent => agent.status === 'done').length;
  const failed = agents.filter(agent => agent.status === 'failed').length;
  const tally = agents.length
    ? ` · ${working} working · ${finished} done${failed ? ` · ${failed} failed` : ''}`
    : '';
  lead.querySelector('.state').textContent = mainLabel + tally;
  lead.toggleAttribute('data-working', mainTone === 'active');

  const current = new Set(agents.map(agent => agent.id));
  for (const [id, actor] of actors) {
    if (current.has(id)) continue;
    actor.element.remove();
    actors.delete(id);
  }
  for (const agent of agents) {
    if (!actors.has(agent.id)) {
      const element = template.content.firstElementChild.cloneNode(true);
      const number = nextNumber++;
      const inspect = element.querySelector('.inspect');
      inspect.setAttribute('aria-label', `Inspect Subagent ${number}`);
      inspect.addEventListener('click', () => inspectSubagent(inspect, agent.id));
      for (const opened of element.querySelectorAll('.quote')) {
        opened.addEventListener('click', () => {
          const open = opened.classList.toggle('open');
          opened.setAttribute('aria-expanded', String(open));
        });
      }
      actors.set(agent.id, { element, number, agent: null });
      cast.append(element);
    }
  }
  for (const agent of agents) {
    const actor = actors.get(agent.id);
    actor.previous = actor.agent;
    actor.agent = agent;
  }
  for (const agent of agents) {
    const actor = actors.get(agent.id);
    const previous = actor.previous;
    const [, tone] = phase(agent.status);
    const parent = actors.get(agent.parentId);
    actor.element.querySelector('.name').textContent = actorName(actor);
    actor.element.querySelector('.type').textContent = agent.agentType && agent.agentType !== 'local_agent' ? agent.agentType : '';
    actor.element.querySelector('.inspect').setAttribute('aria-label', `Inspect ${actorName(actor)}`);
    const children = parent?.element.querySelector(':scope > .children');
    const group = children && !actor.element.contains(children) ? children : cast;
    if (actor.element.parentElement !== group) group.append(actor.element);
    const sender = parent ? actorName(parent) : agent.parentId === 'root' ? 'main agent' : 'another subagent';
    actor.element.querySelector('.sender').textContent = (agent.status === 'done' ? 'Back to ' : 'From ') + sender;
    actor.element.querySelector('.state').textContent = stateText(agent);
    quote(actor.element.querySelector('.brief'), agent.brief || '');
    const over = terminal.has(agent.status);
    const detail = actor.element.querySelector('.detail');
    detail.hidden = over || !agent.detail;
    if (!detail.hidden && detail.textContent !== agent.detail) detail.textContent = agent.detail;
    quote(actor.element.querySelector('.outcome'), over ? agent.outcome || '' : '');
    actor.element.dataset.tone = tone;
    actor.element.toggleAttribute('data-working', tone === 'active');
    const started = tone === 'active' && (!previous || phase(previous.status)[1] !== 'active' || agent.startedAt !== previous.startedAt);
    const ended = over && (!previous || previous.status !== agent.status || agent.endedAt !== previous.endedAt);
    if (sameSession && (started || ended)) {
      // Replacing the marker restarts its CSS animation even for consecutive turns in the same direction.
      const marker = actor.element.querySelector('.signal');
      marker.replaceWith(marker.cloneNode(false));
      actor.element.dataset.cue = ended ? 'inbound' : 'outbound';
    }
    actor.agent = agent;
  }
  for (const actor of actors.values()) {
    const children = actor.element.querySelector(':scope > .children');
    children.hidden = !children.childElementCount;
  }
}

function report(text) {
  notice.textContent = text;
  notice.hidden = !text;
}

async function inspectSubagent(button, id) {
  report('');
  button.disabled = true;
  try {
    const { shown } = await lazybox.subagents.open(id);
    if (!shown) report('Try Inspect again when the conversation is ready, or open the subagent from Background work.');
  } catch {
    report('Could not open this subagent.');
  } finally {
    button.disabled = false;
  }
}

conversation.addEventListener('click', async () => {
  if (!sessionId) return;
  conversation.disabled = true;
  try {
    await lazybox.conversations.show(sessionId);
  } catch {
    report('Could not open this conversation.');
  } finally {
    conversation.disabled = false;
  }
});

lazybox.every(1000, async () => {
  try {
    show(await lazybox.subagents.focused());
  } catch (error) {
    show({ sessionId: '', agents: [] });
    status.textContent = error?.code === 'not-granted' ? 'Allow subagent activity in Extensions to open the stage.'
      : 'Subagent activity is unavailable. Reconnecting…';
  }
});
