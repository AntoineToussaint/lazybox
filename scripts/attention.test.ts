import { agentHighlight } from '../packages/surfaces/src/agent-highlight.ts';
import { create } from '@bufbuild/protobuf';
import { AgentEventSchema, ItemLinkSchema, SessionSchema, type Session } from '@lazybox/protocol';
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { applyReads, ageLabel, buildInbox, defaultNotificationPreferences, deriveAttention, isListed, lastLine, markSeen, observeAttention, noticeFor, parseSeen, pullTriggerNotices, reachesInbox, seenAt, seenMark, type Seen } from '../packages/surfaces/src/attention.ts';

const json = (value: unknown) => new TextEncoder().encode(JSON.stringify(value));
type Agent = { id?: string; status?: string; updated?: number; ended?: number; lastTurnStatus?: string; parentId?: string };
function session(id: string, init: Omit<Partial<Session>, 'agents' | 'createdAtUnixMillis'> & { agents?: Agent[]; created?: number } = {}): Session {
  const { agents = [], created = 1_000, ...rest } = init;
  return create(SessionSchema, {
    id, conversationId: `${id}-conversation`, collectionId: 'alpha', title: `Title ${id}`, provider: 'claude', model: 'claude-fable-5', status: 'ready',
    createdAtUnixMillis: BigInt(created),
    agents: agents.map(agent => ({ id: agent.id ?? 'root', parentId: agent.parentId ?? '', status: agent.status ?? 'done', lastTurnStatus: agent.lastTurnStatus ?? '', updatedAtUnixMillis: BigInt(agent.updated ?? 0), turnEndedAtUnixMillis: BigInt(agent.ended ?? 0) })),
    ...rest,
  });
}
const none: Seen = { since: 0, marks: {} };
const question = create(AgentEventSchema, { type: 'question', requestId: 'q1', providerDataJson: json({ questions: [{ question: 'Which **database** should I use?' }] }) });
const approval = create(AgentEventSchema, { type: 'approval', requestId: 'a1', text: 'Bash', providerDataJson: json({ input: { command: 'npm test' } }) });

test('a pending question or approval needs input, whatever was seen', () => {
  const asked = deriveAttention(session('s', { status: 'waiting_input', pending: [question], agents: [{ updated: 5_000 }] }), 9_999_999);
  assert.equal(asked.state, 'needs-input');
  assert.equal(asked.unread, true);
  assert.equal(asked.reason, 'Question');
  assert.equal(asked.line, 'Which database should I use?');
  assert.deepEqual(asked.requests, ['q1']);
  const approve = deriveAttention(session('s', { status: 'waiting_approval', pending: [approval] }));
  assert.equal(approve.reason, 'Approval');
  assert.equal(approve.line, 'Run npm test');
  // A closed conversation cannot answer: its stale requests do not count.
  assert.equal(deriveAttention(session('s', { closed: true, status: 'stopped', pending: [question] })).state, 'idle');
});

test('faults, failed deliveries and provider limits are failures; an unconfirmed exit is not', () => {
  const delivery = deriveAttention(session('s', { fault: 'provider delivery failed; reconcile before continuing', status: 'failed', agents: [{ status: 'failed', updated: 7_000 }] }), 6_000);
  assert.equal(delivery.state, 'failed');
  assert.equal(delivery.unread, true);
  assert.equal(delivery.line, 'A message could not be delivered to the agent');
  assert.equal(deriveAttention(session('s', { fault: 'provider delivery failed; reconcile before continuing', agents: [{ updated: 7_000 }] }), 7_000).unread, false, 'seen failure stays failed but read');
  const limit = deriveAttention(session('s', { fault: 'usage_limit', account: { state: 'exhausted' } }));
  assert.equal(limit.line, 'Subscription limit reached');
  const unconfirmed = deriveAttention(session('s', { closed: true, fault: 'native_exit_unconfirmed', status: 'unknown' }));
  assert.equal(unconfirmed.state, 'unknown');
});

test('a Runner restart is a failure only when it interrupted a running turn', () => {
  const interrupted = deriveAttention(session('s', { historical: true, closed: true, status: 'interrupted', agents: [{ status: 'interrupted', updated: 4_000 }] }));
  assert.equal(interrupted.state, 'failed');
  assert.equal(interrupted.reason, 'Interrupted');
  // Restored after a restart with nothing running: the root kept its finished turn.
  const nothing = session('s', { historical: true, closed: true, status: 'interrupted', agents: [{ status: 'done', updated: 4_000, ended: 4_000 }] });
  assert.equal(deriveAttention(nothing, 4_000).state, 'idle');
});

test('working, ready for review until seen, then done', () => {
  assert.equal(deriveAttention(session('s', { busy: true, status: 'running', agents: [{ status: 'running', updated: 3_000 }] })).state, 'working');
  assert.equal(deriveAttention(session('s', { queued: 1 })).state, 'waiting');
  const finished = session('s', { status: 'done', lastMessage: 'Changed three files.\n\n**All tests pass.**', agents: [{ status: 'done', updated: 9_000, ended: 8_000 }] });
  const review = deriveAttention(finished, 7_000);
  assert.equal(review.state, 'review');
  assert.equal(review.line, 'All tests pass.');
  assert.equal(seenMark(review), 9_000);
  assert.equal(deriveAttention(finished, 8_000).state, 'idle', 'a later status report alone does not make a seen turn new');
  // Runners before turn_ended_at: a finished turn falls back to its update time.
  const older = session('s', { status: 'done', agents: [{ status: 'done', lastTurnStatus: 'completed', updated: 9_000 }] });
  assert.equal(deriveAttention(older, 8_999).state, 'review');
  assert.equal(deriveAttention(session('s', { status: 'ready', agents: [{ status: 'ready', updated: 9_000 }] }), 0).state, 'idle', 'no turn ended yet');
});

test('the inbox has one row per conversation, grouped by need, newest first, without Ask Lazybox assistants', () => {
  const inbox = buildInbox([
    session('idle-old', { agents: [{ updated: 1_000, ended: 1_000 }] }),
    session('working', { busy: true, status: 'running', agents: [{ status: 'running', updated: 5_000 }] }),
    session('review-new', { agents: [{ updated: 6_000, ended: 6_000 }] }),
    session('review-old', { agents: [{ updated: 3_000, ended: 3_000 }] }),
    session('asks', { pending: [question], status: 'waiting_input', agents: [{ updated: 2_000 }] }),
    session('broken', { fault: 'delivery_failed', agents: [{ updated: 4_000 }] }),
    session('helper', { purpose: 'help', pending: [question] }),
  ], { since: 0, marks: { 'idle-old-conversation': 1_000 } });
  assert.deepEqual(inbox.rows.map(row => row.session.id), ['asks', 'broken', 'review-new', 'review-old', 'working', 'idle-old']);
  assert.deepEqual(inbox.groups.map(group => group.state), ['needs-input', 'failed', 'review', 'working', 'idle']);
  assert.equal(inbox.counts['needs-input'], 1);
  assert.equal(inbox.counts.review, 2);
  assert.equal(inbox.unread, 4);
});

test('an agent that is not listed still reaches the inbox when it needs you: a companion, a reviewer', () => {
  // The Runner's types (agent/types.go): a companion and a reviewer can act, so their requests reach the inbox.
  const typed = (name: string, listed: boolean, reachesInbox: boolean) => ({ agentType: { name, label: name, listed, reachesInbox, closeWhenDelivered: name === 'reviewer', workspace: name !== 'help', delegates: name === 'coding', ui: name } as Session['agentType'] });
  const companion = session('companion', { purpose: 'artifact', pending: [approval], status: 'waiting_approval', ...typed('artifact', false, true) });
  const reviewer = session('reviewer', { purpose: 'reviewer', pending: [question], status: 'waiting_input', ...typed('reviewer', false, true) });
  const helper = session('helper', { purpose: 'help', pending: [question], ...typed('help', false, false) });
  const author = session('author', { purpose: 'coding', ...typed('coding', true, true) });
  const inbox = buildInbox([companion, reviewer, helper, author], none);
  assert.deepEqual(inbox.groups[0].rows.map(row => row.session.id).sort(), ['companion', 'reviewer']);
  assert.equal(inbox.counts['needs-input'], 2);
  assert.ok(!inbox.rows.some(row => row.session.id === 'helper'));
  assert.deepEqual([companion, reviewer, helper, author].filter(isListed).map(s => s.id), ['author']);
  // A Runner from before types: the same answers from the purpose alone, a companion included.
  const legacy = session('old-companion', { purpose: 'artifact', pending: [question] });
  assert.equal(reachesInbox(legacy), true);
  assert.equal(buildInbox([legacy], none).groups[0].rows[0].reason, 'Question');
  assert.equal(isListed(legacy), false, 'a companion stays out of the sidebar, as before types');
  assert.equal(isListed(session('old-helper', { purpose: 'help' })), false);
  assert.equal(reachesInbox(session('old-helper', { purpose: 'help' })), false);
});

test('seen marks only move forward; the first look and pruning never flood the inbox', () => {
  let seen: Seen = { since: 100, marks: {} };
  seen = markSeen(seen, 'a', 500);
  assert.equal(seenAt(seen, 'a'), 500);
  assert.equal(markSeen(seen, 'a', 400), seen, 'an older mark is ignored');
  assert.equal(markSeen(seen, 'b', 50), seen, 'before `since` everything is already seen');
  assert.equal(seenAt(seen, 'unknown'), 100);
  // A conversation that finished before the inbox existed is not "ready for review".
  const before = buildInbox([session('s', { agents: [{ updated: 90, ended: 90 }] })], { since: 100, marks: {} });
  assert.equal(before.rows[0].state, 'idle');
  let many: Seen = { since: 0, marks: {} };
  for (let i = 1; i <= 2001; i++) many = markSeen(many, `c${i}`, i);
  assert.equal(Object.keys(many.marks).length, 2000);
  assert.equal(many.since, 1, 'the dropped oldest mark is covered by since');
  assert.equal(seenAt(many, 'c1'), 1);
  assert.deepEqual(parseSeen('{broken', 42), { since: 42, marks: {} });
  assert.deepEqual(parseSeen(null, 42), { since: 42, marks: {} });
  assert.deepEqual(parseSeen(JSON.stringify({ since: 7, marks: { a: 9, bad: 'x' } }), 42), { since: 7, marks: { a: 9 } });
});

test('notifications: only watched transitions with new agent activity, never for the conversation on screen', () => {
  const prefs = defaultNotificationPreferences;
  const working = deriveAttention(session('s', { busy: true, status: 'running', agents: [{ status: 'running', updated: 1_000 }] }));
  const asks = deriveAttention(session('s', { status: 'waiting_input', pending: [question], agents: [{ status: 'waiting_input', updated: 2_000 }] }));
  assert.equal(noticeFor(undefined, asks, prefs, false), undefined, 'the first observation is a baseline');
  const notice = noticeFor(working, asks, prefs, false, 'Alpha feature');
  assert.equal(notice?.kind, 'needs-input');
  assert.equal(notice?.title, 'Question · Title s');
  assert.equal(notice?.body, 'Alpha feature · Which database should I use?');
  assert.equal(notice?.sessionId, 's');
  assert.equal(notice?.speech?.requestId, 'q1');
  assert.match(notice?.speech?.text || '', /Which \*\*database\*\* should I use\?/);
  assert.equal(noticeFor(working, asks, prefs, true), undefined, 'on screen');
  assert.equal(noticeFor(working, asks, { ...prefs, needsInput: false }), undefined);
  assert.equal(noticeFor(asks, asks, prefs, false), undefined, 'the same request is announced once');
  const second = deriveAttention(session('s', { status: 'waiting_approval', pending: [question, approval], agents: [{ updated: 2_500 }] }));
  const nextNotice = noticeFor(asks, second, prefs, false);
  assert.equal(nextNotice?.kind, 'needs-input', 'a new request while one waits');
  assert.equal(nextNotice?.speech?.requestId, 'a1');
  assert.match(nextNotice?.speech?.text || '', /Approval needed. Run npm test/);
  assert.notEqual(nextNotice?.speech?.id, notice?.speech?.id);

  const idle = deriveAttention(session('s', { agents: [{ status: 'done', updated: 1_000, ended: 1_000 }] }), 1_000);
  const relabelled = deriveAttention(session('s', { fault: 'provider_failure', agents: [{ status: 'done', updated: 1_000, ended: 1_000 }] }));
  assert.equal(noticeFor(idle, relabelled, prefs, false), undefined, 'a fault without new activity (a restart) is quiet');
  const failed = deriveAttention(session('s', { fault: 'provider_failure', agents: [{ status: 'failed', updated: 3_000 }] }));
  assert.equal(noticeFor(working, failed, prefs, false)?.kind, 'failed');
  const restartedIdle = deriveAttention(session('s', { historical: true, closed: true, status: 'interrupted', agents: [{ status: 'done', updated: 1_000, ended: 1_000 }] }), 1_000);
  assert.equal(noticeFor(idle, restartedIdle, prefs, false), undefined, 'a restart that interrupted nothing');
  const restartedWorking = deriveAttention(session('s', { historical: true, closed: true, status: 'interrupted', agents: [{ status: 'interrupted', updated: 1_000 }] }));
  assert.equal(noticeFor(working, restartedWorking, prefs, false)?.title, 'Interrupted · Title s');

  const review = deriveAttention(session('s', { lastMessage: 'Done.', agents: [{ status: 'done', updated: 4_000, ended: 4_000 }] }), 1_000);
  assert.equal(noticeFor(working, review, prefs, false), undefined, 'ready for review is opt-in');
  assert.equal(noticeFor(working, review, { ...prefs, review: true }, false)?.body, 'Done.');
  assert.equal(noticeFor(working, review, { ...prefs, review: true }, false)?.speech, undefined);
});

test('rows read well: last line and age', () => {
  assert.equal(lastLine('Intro\n\n- **Fixed** the `parser`\n\n```\n'), 'Fixed the parser');
  assert.equal(lastLine('x'.repeat(200), 20), 'x'.repeat(19) + '…');
  assert.equal(ageLabel(0, 10), '');
  assert.equal(ageLabel(1_000, 20_000), 'now');
  assert.equal(ageLabel(0 + 1, 5 * 60_000), '5m');
  assert.equal(ageLabel(1, 3 * 3_600_000), '3h');
  assert.equal(ageLabel(1, 2 * 86_400_000), '2d');
});

test('a live terminal handoff raises an approval notice once, and clears on expiry', () => {
  const idle = deriveAttention(session('s', { busy: true }));
  const pending = create(AgentEventSchema, { type: 'terminal_handoff', requestId: 'tty-1' });
  const waiting = deriveAttention(session('s', { busy: true, pending: [pending] }));
  assert.equal(waiting.state, 'needs-input');
  const notice = noticeFor(idle, waiting, defaultNotificationPreferences, false);
  assert.equal(notice?.speech?.requestId, 'tty-1');
  assert.equal(notice?.body, 'Review the interactive command in the conversation.');
  assert.equal(noticeFor(waiting, waiting, defaultNotificationPreferences, false), undefined);
  assert.equal(noticeFor(waiting, idle, defaultNotificationPreferences, false), undefined);
});

test('only an explicit final change paragraph is a highlight', () => {
  const prefix = 'Checked.\r\n\r\n';
  assert.deepEqual(agentHighlight(prefix + '**API added** GET /orders\n'), {label:'API added',tone:'added',summary:'GET /orders',start:prefix.length});
  assert.deepEqual(agentHighlight(prefix + '**Lesson learned** Document the fixture reset in AGENTS.md.'), {
    label:'Lesson learned', tone:'lesson', summary:'Document the fixture reset in AGENTS.md.', start:prefix.length,
  });
  for (const label of ['Blocker', 'BLOCKER']) {
    assert.deepEqual(agentHighlight(prefix + '**' + label + '** Restore registry access.'), {
      label:'Blocker', tone:'blocker', summary:'Restore registry access.', start:prefix.length,
    });
  }
  for (const label of ['Risk','Breaking change','Decision needed','Migration required','API changed']) {
    assert.equal(agentHighlight('**' + label + '** Details')?.label,label);
  }
  for (const text of ['**Blocker**', '**Blocker** waiting\n\nResolved.', '**Lesson learned**', 'Example\n**Lesson learned** text', '**Lesson learned** text\n\n**Risk**', 'Added an API.', '**Risk**', '**Routine** done', '**constructor** x', '> **Risk** quote', 'Example\n**Risk** x','~~~\n**Risk** x\n~~~','**API added** x\n\nLater']) {
    assert.equal(agentHighlight(text), undefined, text);
  }
});

test('reading a finished turn leaves its open checklist visible without another unread alert', () => {
  const s = session('unfinished',{agents:[{ended:2000,lastTurnStatus:'completed'}]});
  s.checklistProgress = create(SessionSchema,{checklistProgress:{open:3,manual:1,version:1,artifactId:'todo'}}).checklistProgress;
  const row = deriveAttention(s,3000);
  assert.equal(row.state,'review');
  assert.equal(row.unread,false);
  assert.equal(row.reason,'3 open · 1 for you');
  assert.equal(deriveAttention({...s,busy:true}).state,'working');
  assert.equal(deriveAttention({...s,status:'waiting_input'}).state,'needs-input');
  assert.equal(deriveAttention({...s,closed:true},3000).state,'idle');
});

test('follow-through waits quietly, alerts once for actionable pauses and only completes a matching checklist', () => {
  const prefs = { ...defaultNotificationPreferences, review: true };
  const row = (state: string, reason = '', version = 2) => deriveAttention(create(SessionSchema, {
    id: 's', title: 'Ship', status: 'done', agents: [{ id: 'root', status: 'done', turnEndedAtUnixMillis: 50n }],
    followThrough: { state, reason, artifactId: 'list', version },
    checklistProgress: { artifactId: 'list', version: 2 },
  }));
  const waiting = row('waiting'), paused = row('paused', 'Evidence unavailable'), done = row('done');
  assert.equal(noticeFor(row('working'), waiting, prefs, false), undefined);
  assert.equal(noticeFor(waiting, row('paused', 'Stopped by you'), prefs, false), undefined);
  assert.equal(noticeFor(waiting, paused, prefs, false)?.kind, 'needs-input');
  assert.equal(noticeFor(paused, paused, prefs, false), undefined);
  assert.equal(noticeFor(waiting, row('done', '', 1), prefs, false), undefined);
  assert.equal(noticeFor(waiting, done, defaultNotificationPreferences, false), undefined);
  assert.match(noticeFor(waiting, done, prefs, false)!.body, /self-reported/);
  const stale = row('done');
  stale.session.checklistProgress!.artifactId = 'other';
  assert.equal(noticeFor(waiting, stale, prefs, false), undefined);
  assert.equal(noticeFor(stale, done, prefs, false)?.kind, 'review');
  assert.equal(noticeFor(done, done, prefs, false), undefined);
  const stopped = row('paused', 'Stopped by you');
  const manual = row('paused', 'Stopped by you');
  manual.session.agents[0].turnEndedAtUnixMillis = 100n;
  assert.match(noticeFor(stopped, deriveAttention(manual.session), prefs, false)!.title, /Ready for review/);
  // Current Runners clear follow-through on Stop. Two observations may miss the working turn.
  stopped.session.followThrough = manual.session.followThrough = undefined;
  assert.match(noticeFor(deriveAttention(stopped.session), deriveAttention(manual.session), prefs, false)!.title, /Ready for review/);
  const rechecking = observeAttention(waiting, observeAttention(done, waiting));
  assert.equal(noticeFor(rechecking, done, prefs, false), undefined);
  const newer = row('done', '', 3);
  newer.session.checklistProgress!.version = 3;
  assert.equal(noticeFor(rechecking, newer, prefs, false)?.kind, 'review');
  done.session.pending = [question];
  assert.match(noticeFor(waiting, deriveAttention(done.session), prefs, false)!.title, /Question/);
});

test('Agents shows the Runner wait and next action after review, with approval taking precedence', () => {
  const waiting = create(SessionSchema,{id:'s',status:'ready',followThrough:{
    enabled:true,state:'waiting',reason:'PR status unavailable',nextAction:'Verify the current head'}});
  const row = deriveAttention(waiting,Date.now());
  assert.equal(row.state,'review');
  assert.equal(row.reason,'PR status unavailable');
  assert.equal(row.line,'Verify the current head');
  waiting.followThrough!.reason = 'Checks running · Checks pass on org/api#4';
  assert.equal(deriveAttention(waiting).state,'waiting');
  waiting.followThrough!.workspacePaused = true;
  assert.equal(deriveAttention(waiting).state,'review');
  waiting.pending.push(approval);
  assert.equal(deriveAttention(waiting,Date.now()).state,'needs-input');
});

test('post-turn commands defer review once and queued work never claims a working agent', () => {
  const row = (state:string, runningCommands:number, queuedCommands:number) => deriveAttention(create(SessionSchema,{
    id:'s', status:'done', agents:[{id:'root',status:'done',turnEndedAtUnixMillis:5000n}],
    work:{state, runningCommands, queuedCommands},
  }));
  const prefs = {...defaultNotificationPreferences, review:true};
  let prior = deriveAttention(session('s',{busy:true}));
  for (const next of [row('waiting',2,0), row('waiting',1,1), row('queued',0,1), row('unknown',0,0)]) {
    assert.equal(noticeFor(prior,next,prefs,false),undefined);
    assert.equal(next.state, next.session.work?.state === 'unknown' ? 'unknown' : 'waiting');
    prior = observeAttention(next,prior);
  }
  const idle = row('idle',0,0);
  assert.equal(noticeFor(prior,idle,prefs,false)?.kind,'review');
  assert.equal(noticeFor(observeAttention(idle,prior),idle,prefs,false),undefined);
});

test('one-shot notices survive reconnects and skip waiting and cancelled triggers', () => {
  const link = create(ItemLinkSchema, {collectionId:'alpha',item:{ref:{key:'org/api#4'}},triggers:[
    {id:'a',active:true,status:'Waiting'}, {id:'b',status:'Cancelled'},
    {id:'c',status:'Checks failed',sessionId:'chat',headSha:'abcdef1234'},
  ]});
  const saved = new Set<string>();
  const claim = (key: string) => { if (saved.has(key)) return false; saved.add(key); return true; };
  const read = () => pullTriggerNotices('runner', [link], new Set(), claim);
  assert.deepEqual(read().map(n => [n.kind,n.sessionId,n.title,n.body]), [['failed','chat','org/api#4','Checks failed · abcdef12']]);
  assert.deepEqual(read(), []);
  link.triggers[0].active = false;
  link.triggers[0].status = 'Merged';
  assert.equal(read()[0].kind, 'review');
});

test('bulk undo respects a same-turn view from a second window', () => {
  const entries = ['opened', 'newer', 'untouched'].map(key => ({ key, at: 500 }));
  const batch = applyReads({ since: 1, marks: { untouched: 200 } }, entries, 'batch');
  const other = parseSeen(JSON.stringify(batch.seen), 900);
  const { seen } = applyReads(other, [{ key: 'opened', at: 500 }, { key: 'newer', at: 600 }]);
  const restored = batch.undo(parseSeen(JSON.stringify(seen), 900));
  assert.deepEqual(restored.marks, { opened: 500, newer: 600, untouched: 200 });
  assert.deepEqual(restored.batches, {});
});
