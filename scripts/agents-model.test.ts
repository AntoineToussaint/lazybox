import { create } from '@bufbuild/protobuf';
import { AgentEventSchema, LessonReviewSchema, SessionSchema, type Session } from '@lazybox/protocol';
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { buildInbox, type Seen } from '../packages/surfaces/src/attention.ts';
import { dailyBrief, catchUpRows, agentSections, isArchivedAway, sidebarSubagents, matchesFilter, metaLine, nestByLineage, visibleRows } from '../packages/surfaces/src/agents-model.ts';

type Agent = { kind?: string; activitySummary?: string; id?: string; parentId?: string; name?: string; status?: string; phase?: string; tool?: string; since?: number; updated?: number; ended?: number };
function session(id: string, init: Omit<Partial<Session>, 'agents'> & { agents?: Agent[]; pinned?: number; archived?: number } = {}): Session {
  const { agents = [{ updated: 1_000 }], pinned = 0, archived = 0, ...rest } = init;
  return create(SessionSchema, {
    id, conversationId: id, collectionId: 'alpha', title: `Title ${id}`, provider: 'claude', model: 'claude-fable-5', status: 'ready', createdAtUnixMillis: 1_000n,
    pinnedAtUnixMillis: BigInt(pinned), archivedAtUnixMillis: BigInt(archived),
    agents: agents.map(agent => ({ id: agent.id ?? 'root', kind: agent.kind, activitySummary: agent.activitySummary, parentId: agent.parentId ?? '', name: agent.name ?? '', status: agent.status ?? 'done', phase: agent.phase ?? '', tool: agent.tool ?? '', phaseSinceUnixMillis: BigInt(agent.since ?? 0), updatedAtUnixMillis: BigInt(agent.updated ?? 0), turnEndedAtUnixMillis: BigInt(agent.ended ?? 0) })),
    ...rest,
  });
}
const none: Seen = { since: 0, marks: {} };
const names: Record<string, string> = { alpha: 'Alpha feature', beta: 'Beta release' };
const workspace = (row: { session: Session }) => names[row.session.collectionId] || 'No workspace';
const question = create(AgentEventSchema, { type: 'question', requestId: 'q1', text: 'Which version?' });

const sessions = [
  session('asks', { collectionId: 'beta', status: 'waiting_input', pending: [question] }),
  session('works', { status: 'running', busy: true, agents: [{ status: 'running', updated: 5_000 }] }),
  session('done', { agents: [{ updated: 2_000, ended: 2_000 }], lastMessage: 'All tests pass.' }),
  session('pinned-late', { collectionId: 'beta', pinned: 900 }),
  session('pinned-early', { pinned: 100 }),
  session('archived', { archived: 50 }),
  session('archived-asks', { collectionId: 'beta', archived: 50, status: 'waiting_approval', pending: [question] }),
];
const inbox = buildInbox(sessions, { since: 10_000, marks: {} });

test('a review peer remains visible alongside its own reviewer in Agents', () => {
  const peer = create(SessionSchema, { id: 'peer', lineage: { role: 'review-peer', parentConversationId: 'starter' } });
  const reviewer = create(SessionSchema, { id: 'reviewer', lineage: { role: 'reviewer', parentConversationId: 'peer' } });
  const rows = [session('starter'), peer, reviewer].map(session => ({ ...inbox.rows[0], session }));
  assert.deepEqual(nestByLineage(rows).map(({ row, depth }) => [row.session.id, depth]),
    [['starter', 0], ['peer', 0], ['reviewer', 1]]);
});

test('pinned conversations lead, oldest pin first, then the Inbox order', () => {
  const sections = agentSections(inbox, 'priority', workspace);
  assert.deepEqual(sections.map(section => section.id), ['pinned', 'needs-input', 'working', 'idle']);
  assert.deepEqual(sections[0].rows.map(row => row.session.id), ['pinned-early', 'pinned-late']);
  assert.deepEqual(sections[1].rows.map(row => row.session.id).sort(), ['archived-asks', 'asks']);
});

test('an archived conversation leaves the list, unless it waits for the person', () => {
  const ids = agentSections(inbox, 'priority', workspace).flatMap(section => section.rows.map(row => row.session.id));
  assert.ok(!ids.includes('archived'));
  assert.ok(ids.includes('archived-asks'));
  assert.equal(isArchivedAway(sessions[5]), true);
  assert.equal(isArchivedAway(sessions[6]), false);
});

test('by workspace, each workspace is a section in urgency order', () => {
  const sections = agentSections(inbox, 'workspace', workspace);
  assert.deepEqual(sections.map(section => section.title), ['Pinned', 'Beta release', 'Alpha feature']);
  assert.deepEqual(sections[1].rows.map(row => row.session.id), ['archived-asks', 'asks']);
});

test('the filter matches title, workspace, reason and every word', () => {
  const asks = inbox.rows.find(row => row.session.id === 'asks')!;
  assert.equal(matchesFilter(asks, 'Beta release', 'beta'), true);
  assert.equal(matchesFilter(asks, 'Beta release', 'title ASKS'), true);
  assert.equal(matchesFilter(asks, 'Beta release', 'question'), true);
  assert.equal(matchesFilter(asks, 'Beta release', 'alpha'), false);
  const sections = agentSections(inbox, 'priority', workspace, 'pinned');
  assert.deepEqual(sections.flatMap(section => section.rows.map(row => row.session.id)), ['pinned-early', 'pinned-late']);
  assert.deepEqual(agentSections(inbox, 'priority', workspace, 'nothing like this'), []);
});

test('folded sections are skipped by the keyboard walk', () => {
  const sections = agentSections(inbox, 'priority', workspace);
  assert.deepEqual(visibleRows(sections, ['pinned', 'idle']).map(row => row.session.id).sort(), ['archived-asks', 'asks', 'works']);
});

test('active children precede recent outcomes and exclude background shells', () => {
  const parent = session('p', { status: 'running', busy: true, agents: [
    { status: 'running' },
    { id: 'a', parentId: 'root', name: 'Find the flaky test', status: 'running', phase: 'tool', tool: 'Bash', since: 3_000 },
    { id: 'b', parentId: 'root', name: 'Read the docs', status: 'waiting_approval', since: 4_000 },
    { id: 'c', parentId: 'root', name: 'Finished', status: 'done', activitySummary: '**Passed**', ended: 5_000 },
    { id: 'cmd', parentId: 'root', kind: 'local_bash', status: 'running' },
  ] });
  const { rows } = sidebarSubagents(parent);
  assert.deepEqual(rows.map(row => [row.id, row.tone]), [['b', 'waiting'], ['a', 'busy'], ['c', 'saved']]);
  assert.equal(rows[2].detail, 'Passed');
  assert.equal(rows[1].name, 'Find the flaky test');
  assert.notEqual(rows[1].detail, 'Working', 'a tool step says which tool');
  assert.deepEqual(sidebarSubagents(session('closed', { closed: true, agents: [{ id: 'a', parentId: 'root', status: 'running' }] })).rows, []);
  // The filter finds a conversation by its sub-agent's task.
  const row = buildInbox([parent], none).rows[0];
  assert.equal(matchesFilter(row, '', 'flaky'), true);
});

test('the meta line has a separator between workspace and reason', () => {
  const asks = inbox.rows.find(row => row.session.id === 'asks')!;
  assert.equal(metaLine(asks, 'Beta release', true), 'Beta release · Question · Which version?');
  assert.equal(metaLine(asks, 'Beta release', false), 'Question · Which version?');
  const done = inbox.rows.find(row => row.session.id === 'works')!;
  assert.equal(metaLine(done, 'Alpha feature', true), 'Alpha feature · Working');
});

test('catch up prioritizes pending decisions, unread failures and impact across workspaces', () => {
  const rows = buildInbox([
    session('ordinary', { pinned: 50, agents: [{ended: 4000}] }),
    session('old', { archived: 10, agents: [{ended: 5000}] }),
    session('change', { lastMessage: '**API added** GET /tokens', agents: [{ended: 2000}] }),
    session('waiting', { pending: [question] }),
    session('failure', { status: 'failed' }),
    session('read', { status: 'failed' }),
  ], none).rows.map(row => row.session.id === 'read' ? {...row, unread: false} : row);
  assert.deepEqual(catchUpRows(rows).map(row => row.session.id), ['waiting', 'failure', 'change', 'ordinary']);
  const midnight = new Date(2026, 11, 17).getTime();
  const queue = catchUpRows(rows).map(row => ({ ...row, at: row.session.id === 'change' ? midnight : midnight - 1 }));
  assert.deepEqual(dailyBrief(queue, midnight + 1000).map(row => row.session.id), ['waiting', 'failure', 'change']);
});

test('the sidebar counts all finished children and lists the five newest after active agents', () => {
  const children = Array.from({ length: 20 }, (_, i) => ({ id: String(i), parentId: 'root', status: 'done', ended: 1000 + i }));
  const commands = ['bash', 'shell', 'local_bash', 'command'].map(kind => ({ id: kind, kind, parentId: 'root', status: 'running' }));
  const all = sidebarSubagents(session('p', { agents: [...children, ...commands] }));
  assert.equal(all.total, 20);
  assert.equal(all.label, '20 sub-agents finished');
  assert.equal(all.limitNote, 'Showing 5 of 20 finished');
  assert.deepEqual(all.rows.map(row => row.id), ['19', '18', '17', '16', '15']);
  const mixed = sidebarSubagents(session('p', { agents: [...children, ...commands, { id: 'live', parentId: 'root', status: 'running' }] }));
  assert.equal(mixed.total, 21);
  assert.equal(mixed.label, '21 sub-agents · 1 active');
  assert.equal(mixed.active, 1);
  assert.equal(mixed.rows[0].id, 'live');
});

test('a live tool leads the sidebar even when a progress summary is available', () => {
  const parent = session('p', { agents: [{ id: 'child', parentId: 'root', status: 'running', phase: 'tool', tool: 'Grep', activitySummary: 'Checking retry timing' }] });
  assert.equal(sidebarSubagents(parent).rows[0].detail, 'Searching the code · Checking retry timing');
});

test('a provider shell waiting on CI never appears as a working sub-agent', () => {
  const s = create(SessionSchema,{status:'done',agents:[{id:'watch',parentId:'root',kind:'local_bash',name:'Wait for CI',status:'running'}]});
  assert.deepEqual(sidebarSubagents(s).rows,[]);
});

test('waiting children are not counted as working when the list has no finished rows', () => {
  const child = { id: 'wait', parentId: 'root', status: 'waiting_input' };
  assert.equal(sidebarSubagents(session('p', { agents: [child] })).label, '1 sub-agent waiting');
  assert.equal(sidebarSubagents(session('p', { agents: [child, { ...child, id: 'run', status: 'running' }] })).label, '2 sub-agents');
});

test('lineage keeps grandchildren and never borrows a parent from another Runner', () => {
  const row = (runner: string, id: string, parentConversationId = '') => ({
    ...inbox.rows[0], runner, key: runner + id, session: create(SessionSchema, { id, lineage: { parentConversationId } }),
  });
  const rows = [row('a', '1'), row('b', '3', '2'), row('b', '1'), row('b', '2', '1')];
  assert.deepEqual(nestByLineage(rows).map(({ row, depth }) => [row.key, depth]), [['a1', 0], ['b1', 0], ['b2', 1], ['b3', 1]]);
});

test('Agents and Inbox leave finished lesson reviews to Lessons but keep questions and failures', () => {
  const lessonReview = create(LessonReviewSchema);
  const ended = [{ ended: 1000, updated: 1000 }];
  const list = buildInbox([
    session('normal', { agents: ended }),
    session('lesson', { lessonReview, agents: ended }),
    session('question', { lessonReview, pending: [question] }),
    session('failure', { lessonReview, status: 'failed', fault: 'failed' }),
  ], none);
  assert.equal(list.rows.find(row => row.key === 'lesson')?.unread, true);
  const expected = ['failure', 'normal', 'question'];
  assert.deepEqual(catchUpRows(list.rows).map(row => row.key).sort(), expected);
  assert.deepEqual(agentSections(list, 'priority', workspace).flatMap(group => group.rows.map(row => row.key)).sort(), expected);
});
