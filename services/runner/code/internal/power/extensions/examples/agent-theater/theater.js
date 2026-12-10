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
let sessionId = '';
let nextNumber = 1;

const actorName = actor => actor.agent?.name && actor.agent.name !== 'Agent' ? actor.agent.name : `Subagent ${actor.number}`;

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
  lead.querySelector('.state').textContent = mainLabel;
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
    const [label, tone] = phase(agent.status);
    const parent = actors.get(agent.parentId);
    actor.element.querySelector('.name').textContent = actorName(actor);
    actor.element.querySelector('.inspect').setAttribute('aria-label', `Inspect ${actorName(actor)}`);
    const children = parent?.element.querySelector(':scope > .children');
    const group = children && !actor.element.contains(children) ? children : cast;
    if (actor.element.parentElement !== group) group.append(actor.element);
    const sender = parent ? actorName(parent) : agent.parentId === 'root' ? 'main agent' : 'another subagent';
    actor.element.querySelector('.sender').textContent = (agent.status === 'done' ? 'Back to ' : 'From ') + sender;
    actor.element.querySelector('.state').textContent = label;
    actor.element.dataset.tone = tone;
    actor.element.toggleAttribute('data-working', tone === 'active');
    const started = tone === 'active' && (!previous || phase(previous.status)[1] !== 'active' || agent.startedAt !== previous.startedAt);
    const ended = terminal.has(agent.status) && (!previous || previous.status !== agent.status || agent.endedAt !== previous.endedAt);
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
