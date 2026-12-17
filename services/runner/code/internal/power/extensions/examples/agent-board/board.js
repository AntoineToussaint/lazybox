const picker = document.getElementById('mission');
const board = document.getElementById('board');
const summary = document.getElementById('summary');
const notice = document.getElementById('notice');
const refresh = document.getElementById('refresh');
let missions = [];
let snapshot;
let loading = false;
let refreshRequested = false;

function node(tag, text, className) {
  const element = document.createElement(tag);
  element.textContent = text;
  if (className) element.className = className;
  return element;
}

const taskColumns = new Map([
  ['ready', 'Ready'],
  ['working', 'In progress'],
  ['needs_you', 'Needs you'],
  ['verifying', 'In review'],
  ['changes_requested', 'Changes requested'],
  ['failed', 'Failed'],
  ['blocked', 'Waiting on tasks'],
  ['claimed_done', 'Reported done'],
  ['done', 'Finished'],
  ['canceled', 'Finished'],
]);
const columns = [...new Set([...taskColumns.values(), 'Other'])];
const group = task => taskColumns.get(task.status) ?? 'Other';

function showNotice(text) {
  notice.hidden = !text;
  notice.textContent = text;
}

function taskCard(task, tasks, downstream) {
  const row = document.createElement('li');
  row.append(node('strong', task.title));
  row.dataset.status = task.status;
  const hasAssignments = Array.isArray(task.blockedBy);
  const pending = group(task) === 'Finished' ? [] : (task.blockedBy || []).filter(id => tasks.get(id)?.status !== 'done');
  if (task.reason && (task.status !== 'blocked' || !pending.length)) row.append(node('span', task.reason, 'reason'));
  if (pending.length) {
    const names = pending.map(id => {
      const dependency = tasks.get(id);
      return dependency?.status === 'canceled' ? dependency.title + ' (canceled)' : dependency?.title || id;
    });
    row.append(node('span', 'Depends on: ' + names.join(', ')));
  }
  if (downstream.length) row.append(node('span', 'Unblocks: ' + downstream.map(t => t.title).join(', ')));
  if (!task.owner && hasAssignments) row.append(node('small', 'Unassigned'));
  if (task.owner) {
    const owner = task.owner;
    const title = [owner.title || 'Conversation', owner.role].filter(Boolean).join(' · ');
    const canOpen = owner.canOpen ?? (!owner.ended && !!owner.sessionId);
    if (!canOpen) row.append(node('small', (owner.ended ? 'Last owner: ' : 'Owner: ') + title));
    else {
      const open = node('button', (owner.ended ? 'Open last owner: ' : 'Open ') + title);
      open.type = 'button';
      open.dataset.task = task.id;
      const errorMessage = node('small', '', 'open-error');
      errorMessage.setAttribute('role', 'alert');
      errorMessage.hidden = true;
      open.onclick = async () => {
        open.disabled = true;
        errorMessage.hidden = true;
        try {
          await lazybox.conversations.show(owner.sessionId);
        } catch (error) {
          errorMessage.textContent = error.message;
          errorMessage.hidden = false;
        } finally {
          open.disabled = false;
        }
      };
      row.append(open, errorMessage);
    }
  }
  return row;
}

function render() {
  const mission = missions.find(item => item.id === picker.value);
  const focusedTask = document.activeElement?.dataset.task;
  board.replaceChildren();
  if (!mission || mission.unreadable || !mission.tasks.length) {
    if (!mission) summary.textContent = 'Start a planned mission to see its tasks and owners here.';
    else summary.textContent = mission.unreadable ? 'The Runner could not read this mission.' : 'This mission has no tasks yet.';
    return;
  }
  const tasks = new Map(mission.tasks.map(t => [t.id, t]));
  const downstream = new Map(mission.tasks.map(t => [t.id, []]));
  for (const task of mission.tasks) {
    if (group(task) === 'Finished') continue;
    for (const id of task.blockedBy || []) {
      if (tasks.get(id)?.status !== 'done') downstream.get(id)?.push(task);
    }
  }
  const completed = mission.tasks.filter(task => task.status === 'done').length;
  summary.textContent = [mission.canceled ? 'Canceled' : mission.accepted ? 'Accepted' : '', `${completed} of ${tasks.size} tasks complete`].filter(Boolean).join(' · ');
  if (mission.tasks.some(task => !Array.isArray(task.blockedBy))) {
    summary.textContent += ' · Update your Lazybox client to see owners and dependencies.';
  }
  for (const name of columns) {
    const members = mission.tasks.filter(task => group(task) === name);
    if (!members.length) continue;
    members.sort((a, b) => downstream.get(b.id).length - downstream.get(a.id).length);
    const section = document.createElement('section');
    section.className = 'column';
    section.setAttribute('aria-label', name);
    const heading = node('h2', name);
    heading.append(node('span', String(members.length)));
    const cards = document.createElement('ul');
    cards.className = 'cards';
    cards.append(...members.map(task => taskCard(task, tasks, downstream.get(task.id))));
    section.append(heading, cards);
    board.append(section);
  }
  if (focusedTask) Array.from(board.querySelectorAll('button')).find(button => button.dataset.task === focusedTask)?.focus();
}

async function load() {
  if (loading) return;
  loading = true;
  refresh.setAttribute('aria-busy', 'true');
  try {
    const result = await lazybox.missions.list();
    showNotice('');
    const next = JSON.stringify(result.missions);
    if (snapshot === next) return;
    snapshot = next;
    const selected = picker.value;
    missions = result.missions;
    picker.replaceChildren(...missions.map(m => new Option(m.title, m.id)));
    picker.disabled = !missions.length;
    const active = missions.filter(m => !m.canceled && !m.accepted && !m.unreadable);
    const preferred = missions.find(m => m.id === selected) ||
      active.find(m => m.tasks.some(task => group(task) !== 'Finished')) || active[0] || missions[0];
    picker.value = preferred?.id || '';
    render();
  } catch (error) {
    if (!snapshot) summary.textContent = '';
    showNotice([error.message, snapshot ? 'Showing the last loaded board.' : 'Use Refresh to try again.'].join(' '));
  } finally {
    loading = false;
    if (refreshRequested) {
      refreshRequested = false;
      void load();
    } else {
      refresh.removeAttribute('aria-busy');
    }
  }
}
picker.onchange = render;
// Coalesce manual clicks during a read. Periodic ticks can still be skipped.
refresh.onclick = () => {
  if (loading) refreshRequested = true;
  else void load();
};
lazybox.every(10000, load);
