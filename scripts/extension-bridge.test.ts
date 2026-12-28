// The extension bridge (EXTENSIONS.md): the host side's parsing, grant checks,
// limits and error mapping; what the projections let out; the bridge client
// (lazybox.js), its types (lazybox.d.ts), the Runner's grants and icons and
// the content policies in step with it.
import { create } from '@bufbuild/protobuf';
import { CollectionSchema, CommandStatusSchema, ExtensionSchema, PlannedMissionSchema, SessionSchema, TelemetryReportSchema, type Session } from '@lazybox/protocol';
import { ConnectError, Code } from '@connectrpc/connect';
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { BRIDGE_PROTOCOL, BridgeRefusal, bridgeMethods, createBridgeHost, grantFor, parseBridgeRequest, rateLimiter, type BridgeHandlers } from '../packages/surfaces/src/extension-bridge.ts';
import { attentionRevision, projectAttention, projectCommands, projectConversations, projectPlannedMissions, projectUsage } from '../packages/surfaces/src/extension-data.ts';
import { describeGrant, widening, extensionHasGrant, reviewRequest } from '../packages/surfaces/src/extension-grants.ts';
import { extensionPanelLinks } from '../packages/surfaces/src/extension-panels.ts';

test('managed commands distinguish queue, workspace and pipe without revealing arguments or queue reasons', () => {
  const { commands } = projectCommands([
    create(CommandStatusSchema, { sessionId: 'session', collectionId: 'alpha', queued: 'private reason', argv: ['private'] }),
    create(CommandStatusSchema, { collectionId: 'alpha', done: true, exitCode: 0, report: { piped: true } }),
  ]);
  assert.equal(commands[0].queued, true);
  for (const [fields, state] of [[{ queued: '' }, 'running'], [{ queued: 'private reason', done: true, signal: 'interrupt' }, 'stopped']] as const) {
    const [updated] = projectCommands([create(CommandStatusSchema, fields)]).commands;
    assert.equal(updated.queued, undefined);
    assert.equal(updated.state, state);
  }
  assert.equal(commands[0].workspace, undefined);
  assert.equal(commands[1].workspace, true);
  assert.equal(commands[1].piped, true);
  assert.ok(!JSON.stringify(commands).includes('private'));
});

test('panel discovery follows runnable extension state and keeps every panel identity', () => {
  const extensions = ['new', 'enabled', 'review', 'disabled', 'broken'].map(state => create(ExtensionSchema, {
    id: state, name: `${state} extension`, state,
    panels: [{ id: 'one', title: 'Overview' }, { id: 'two', title: 'Details', icon: 'agent' }],
  }));
  extensions.push(create(ExtensionSchema, { id: 'background', name: 'Background policy', state: 'enabled' }));
  const links = extensionPanelLinks(extensions);
  assert.deepEqual(links.map(link => link.choice), [
    { id: 'enabled', panel: 'two' }, { id: 'review', panel: 'two' },
    { id: 'enabled', panel: 'one' }, { id: 'review', panel: 'one' },
  ]);
  assert.equal(links[0].icon, 'agent');
  assert.equal(links[2].icon, 'puzzle');
  assert.equal(links[0].extension, 'enabled extension');
  assert.deepEqual(extensionPanelLinks(), []);
});

const runtime = (name: string) => readFileSync(new URL(`../services/runner/code/internal/power/extensions/runtime/${name}`, import.meta.url), 'utf8');
const goSource = readFileSync(new URL('../services/runner/code/internal/power/extensions.go', import.meta.url), 'utf8');
const req = (method: string, params: object = {}, id = 'r1') => ({ lazybox: 1, id, method, params });
const handlers = (over: Partial<BridgeHandlers> = {}): BridgeHandlers => Object.fromEntries(Object.keys(bridgeMethods).map(m => [m, over[m as keyof BridgeHandlers] || (async () => ({ ok: m }))])) as BridgeHandlers;

test('only protocol-1 requests with an id are answered; the rest is ignored', () => {
  for (const ignored of [null, 'x', {}, { lazybox: 2, id: 'a', method: 'hello' }, { lazybox: 1, method: 'hello' }, { lazybox: 1, id: 'a b', method: 'hello' }, { lazybox: 1, id: 'x'.repeat(65), method: 'hello' }])
    assert.equal(parseBridgeRequest(ignored), undefined, JSON.stringify(ignored));
  assert.equal(parseBridgeRequest(req('nope'))?.reply?.error?.code, 'unknown-method');
  assert.equal(parseBridgeRequest(req('__proto__'))?.reply?.error?.code, 'unknown-method');
  assert.equal(parseBridgeRequest({ lazybox: 1, id: 'a', method: 'hello', params: [1] })?.reply?.error?.code, 'bad-request');
  assert.equal(parseBridgeRequest(req('messages.send', { text: 'x'.repeat(70_000) }))?.reply?.error?.code, 'too-large');
  assert.equal(parseBridgeRequest(req('messages.send', { text: '界'.repeat(24000) }))?.reply?.error?.code, 'too-large');
  const cyclic: Record<string, unknown> = { lazybox: 1, id: 'a', method: 'hello' }; cyclic.params = { self: cyclic };
  assert.equal(parseBridgeRequest(cyclic)?.reply?.error?.code, 'too-large');
  assert.deepEqual(parseBridgeRequest(req('sessions.list', { limit: 3 }))?.request, { id: 'r1', method: 'sessions.list', params: { limit: 3 } });
});

test('every method needs its grant; do needs do:<that action>', async () => {
  assert.equal(grantFor({ method: 'do', params: { action: 'inbox.open' } }), 'do:inbox.open');
  assert.equal(grantFor({ method: 'hello', params: {} }), '');
  const refused: unknown[] = [];
  const host = createBridgeHost({ grants: ['read:attention', 'do:inbox.open'], handlers: handlers(), onRefused: r => refused.push(r) });
  assert.deepEqual(await host(req('attention.list')), { lazybox: 1, id: 'r1', result: { ok: 'attention.list' } });
  assert.deepEqual(await host(req('do', { action: 'inbox.open' })), { lazybox: 1, id: 'r1', result: { ok: 'do' } });
  const sent = await host(req('messages.send', { sessionId: 's', text: 'hi' }));
  assert.equal(sent?.error?.code, 'not-granted');
  assert.equal(sent?.error?.grant, 'send:messages');
  assert.equal((await host(req('do', { action: 'attention.next' })))?.error?.grant, 'do:attention.next');
  assert.equal((await host(req('do', {})))?.error?.code, 'not-granted');
  assert.equal((await host(req('hello')))?.result !== undefined, true, 'hello needs no grant');
  assert.deepEqual((await host(req('access.review')))?.result, { ok: 'access.review' }, 'asking for the approval sheet needs no grant');
  assert.equal((await host(req('hello', { protocol: 2 })))?.error?.code, 'unsupported-protocol');
  assert.equal(refused.length, 4);
  assert.equal(await host({ not: 'ours' }), undefined);
});

test('subagent activity requires its dedicated read grant', async () => {
  const sessionReader = createBridgeHost({ grants: ['read:sessions'], handlers: handlers() });
  assert.equal((await sessionReader(req('subagents.focused')))?.error?.grant, 'read:subagents');
  const activityReader = createBridgeHost({ grants: ['read:subagents'], handlers: handlers() });
  assert.deepEqual((await activityReader(req('subagents.focused')))?.result, { ok: 'subagents.focused' });
  assert.equal((await activityReader(req('sessions.list')))?.error?.grant, 'read:sessions');
});

test('reading mission status and reading contributor messages have separate grants', async () => {
  const summary = createBridgeHost({ grants: ['read:missions'], handlers: handlers() });
  assert.equal((await summary(req('missions.board', { missionId: 'one' })))?.error?.grant, 'read:mission-board');
  const board = createBridgeHost({ grants: ['read:mission-board'], handlers: handlers() });
  assert.deepEqual((await board(req('missions.board', { missionId: 'one' })))?.result, { ok: 'missions.board' });
  assert.equal((await board(req('missions.list')))?.error?.grant, 'read:missions');
});

test('a handler failure is an error reply, never a throw', async () => {
  const host = createBridgeHost({ grants: ['read:sessions', 'read:usage', 'read:missions', 'read:commands'], handlers: handlers({
    'sessions.list': async () => { throw new ConnectError('denied', Code.PermissionDenied); },
    'usage.read': async () => { throw new ConnectError('down', Code.Unavailable); },
    'missions.list': async () => { throw new BridgeRefusal('bad-request', 'sessionId is required'); },
    'commands.list': async () => { throw new Error('boom'); },
  }) });
  assert.equal((await host(req('sessions.list')))?.error?.code, 'refused');
  assert.equal((await host(req('usage.read')))?.error?.code, 'unavailable');
  assert.deepEqual((await host(req('missions.list')))?.error, { code: 'bad-request', message: 'sessionId is required' });
  assert.deepEqual((await host(req('commands.list')))?.error, { code: 'failed', message: 'boom' });
});

test('a flood is rate limited, then allowed again', async () => {
  let now = 0;
  const allow = rateLimiter(() => now, 3, 1);
  assert.deepEqual([allow(), allow(), allow(), allow()], [true, true, true, false]);
  now = 1000;
  assert.deepEqual([allow(), allow()], [true, false]);
  const host = createBridgeHost({ grants: [], handlers: handlers(), now: () => 0 });
  const replies = await Promise.all(Array.from({ length: 30 }, (_, i) => host(req('hello', {}, `r${i}`))));
  assert.equal(replies.filter(r => r?.error?.code === 'rate-limited').length, 10);
});

const session = (id: string, init: Partial<Session> = {}) => create(SessionSchema, { id, conversationId: `${id}-c`, collectionId: 'alpha', title: `Title ${id}`, provider: 'claude', model: 'opus', status: 'ready', lastMessage: 'a secret line', workingDirectory: '/home/me/x', createdAtUnixMillis: 1000n, ...init });
const alpha = [create(CollectionSchema, { id: 'alpha', name: 'Alpha', root: '/home/me/alpha', state: 'ready' })];

test('conversations go out with titles and status, never messages, paths or accounts', () => {
  const { conversations } = projectConversations([session('a'), session('b', { conversationId: 'a-c', createdAtUnixMillis: 500n }), session('h', { purpose: 'help' })], alpha);
  assert.equal(conversations.length, 1, 'one row per conversation; assistants are not work');
  assert.deepEqual(Object.keys(conversations[0]).sort(), ['busy', 'closed', 'conversationId', 'createdAt', 'model', 'provider', 'sessionId', 'status', 'title', 'updatedAt', 'workspaceId', 'workspaceName']);
  assert.equal(conversations[0].workspaceName, 'Alpha');
  assert.doesNotMatch(JSON.stringify(conversations), /secret|\/home/);
});

test('planned missions go out in the legacy shape: plan tasks, dependencies, states and latest owners', () => {
  const plan = { schema: 'mission-plan.v1', summary: 'private summary', doneWhen: [], tasks: [
    { id: 'a', title: 'Migrate', brief: 'private brief', members: ['api'], dependsOn: [] },
    { id: 'b', title: 'Verify', brief: '', members: ['api'], dependsOn: ['a'] },
    { id: 'c', title: 'Publish', brief: '', members: ['api'], dependsOn: ['b'] },
    { id: 'd', title: 'Announce', brief: '', members: ['api'], dependsOn: [] },
    { id: 'e', title: 'Retry', brief: '', members: ['api'], dependsOn: [] },
  ] };
  const mission = create(PlannedMissionSchema, { id: 'm', title: 'Upgrade', goal: 'private goal', status: 'running', approvedPlan: { content: JSON.stringify(plan) },
    attempts: [
      { id: 'a1', taskId: 'a', status: 'stale', sessionId: 'old', workspaceId: 'private-workspace' },
      { id: 'a2', taskId: 'a', status: 'running', sessionId: 'current' },
      { id: 'b1', taskId: 'b', status: 'reported', sessionId: 'verifier' },
      { id: 'e1', taskId: 'e', status: 'stopped', sessionId: '' },
    ],
    repairs: [{ id: 'r1', criterion: 'tests', brief: 'private repair', member: 'api', dependsOn: ['b'] }] });
  const view = projectPlannedMissions([mission], id => id === 'current' ? 'Engineer' : '').missions[0];
  assert.deepEqual([view.canceled, view.accepted, view.unreadable, view.awaitingReview], [false, false, false, 1]);
  assert.deepEqual(view.tasks.map(t => [t.id, t.status, t.blockedBy]), [
    ['a', 'working', []], ['b', 'needs_you', ['a']], ['c', 'blocked', ['b']], ['d', 'ready', []], ['e', 'failed', []], ['r1', 'blocked', ['b']]]);
  assert.deepEqual(view.tasks[0].owner, { title: 'Engineer', role: '', sessionId: 'current', ended: false, canOpen: true });
  assert.deepEqual(view.tasks[4].owner, { title: '', role: '', sessionId: '', ended: true, canOpen: false });
  assert.equal(view.tasks[2].owner, undefined);
  assert.doesNotMatch(JSON.stringify(view), /private/);
  const broken = projectPlannedMissions([create(PlannedMissionSchema, { id: 'x', title: 'Broken', status: 'cancelled', proposedPlan: { content: '{' } })]).missions[0];
  assert.deepEqual([broken.canceled, broken.unreadable, broken.tasks], [true, true, []]);
  assert.deepEqual(projectPlannedMissions([create(PlannedMissionSchema, { id: 'n', title: 'New', status: 'draft' })]).missions[0].tasks, []);
  const cycle = { ...plan, tasks: [{ id: 'x', title: 'X', dependsOn: ['y'] }, { id: 'y', title: 'Y', dependsOn: ['x'] }] };
  assert.deepEqual(projectPlannedMissions([create(PlannedMissionSchema, { id: 'c', title: 'Cycle', approvedPlan: { content: JSON.stringify(cycle) } })]).missions[0].tasks.map(t => t.status), ['blocked', 'blocked']);
});

test('attention goes out as the Inbox shows it', () => {
  const { items, counts } = projectAttention([session('w', { status: 'waiting_input' })], alpha, { since: 0, marks: {} });
  assert.equal(items[0].state, 'needs-input');
  assert.equal(counts['needs-input'], 1);
  assert.doesNotMatch(JSON.stringify(items), /\/home/);
});

test('usage sums priced groups in dollars and counts the unpriced', () => {
  const report = create(TelemetryReportSchema, { groups: [
    { scope: { workspace: 'alpha', conversation: 'a-c', provider: 'claude' }, model: 'opus', nanos: 1_500_000_000n, records: 2n, tokens: { input: 10n, output: 5n, cacheRead: 3n, cacheWrite5m: 1n } },
    { scope: { workspace: 'alpha' }, model: 'other', records: 1n, unpriced: 1n },
  ] });
  const usage = projectUsage([{ workspaceId: 'alpha', report }], alpha);
  assert.equal(usage.totalUsd, 1.5);
  assert.equal(usage.unpriced, 1);
  assert.deepEqual(usage.groups[0], { workspaceId: 'alpha', workspaceName: 'Alpha', conversationId: 'a-c', model: 'opus', provider: 'claude', inputTokens: 10, outputTokens: 5, cacheReadTokens: 3, cacheWriteTokens: 1, usd: 1.5, unpriced: 0, records: 2 });
  assert.equal(usage.groups[1].usd, null);
  assert.equal('series' in usage, false, 'no series unless asked');
});

test('usage hour by hour, oldest first, when asked', () => {
  const hour = 1_763_283_600_000;
  const report = create(TelemetryReportSchema, { series: [
    { hourUnixMillis: BigInt(hour + 3_600_000), conversation: 'a-c', provider: 'claude', model: 'opus', nanos: 250_000_000n, records: 1n, tokens: { input: 4n, cacheRead: 6n, cacheWrite1h: 2n } },
    { hourUnixMillis: BigInt(hour), conversation: 'a-c', provider: 'claude', model: 'mystery', records: 1n, unpriced: 1n, tokens: { output: 3n } },
  ] });
  const { series } = projectUsage([{ workspaceId: 'alpha', report }], alpha, { series: true });
  assert.deepEqual(series?.map(b => b.at), [hour, hour + 3_600_000]);
  assert.deepEqual(series?.[1], { at: hour + 3_600_000, workspaceId: 'alpha', workspaceName: 'Alpha', conversationId: 'a-c', model: 'opus', provider: 'claude', inputTokens: 4, outputTokens: 0, cacheReadTokens: 6, cacheWriteTokens: 2, usd: 0.25, records: 1, unpriced: 0 });
  assert.equal(series?.[0].usd, null);
});

test('the bridge client, its types and the Runner agree on every method and grant', () => {
  const sdk = runtime('lazybox.js'), types = runtime('lazybox.d.ts');
  const called = new Set([...sdk.matchAll(/call\('([a-z.]+)'/g)].map(m => m[1]));
  assert.deepEqual([...called].sort(), Object.keys(bridgeMethods).sort());
  assert.match(sdk, new RegExp(`var PROTOCOL = ${BRIDGE_PROTOCOL};`));
  const goGrants = [...goSource.matchAll(/Grant\w+\s+= "([a-z:-]+)"/g)].map(m => m[1]).filter(g => g !== 'do:');
  const bridgeGrants = [...new Set(Object.values(bridgeMethods).filter(g => g && g !== 'do:'))];
  // The Runner itself acts on these, not a panel: it schedules scan:disk and serves its report
  // on the content origin, answers routine questions (Know Me) and reviews archives (Compound Engineering).
  const runnerGrants = ['scan:disk', 'answer:preferences', 'review:archives', 'edit:messages', 'fill:login', 'workspace:instructions', 'recap:conversation'];
  // Additive fields require their own approval as well as the method's read grant.
  const projectionGrants = ['read:subagent-names', 'read:subagent-messages', 'read:subagent-files', 'read:operations'];
  assert.deepEqual(goGrants.sort(), [...bridgeGrants, ...runnerGrants, ...projectionGrants].sort(), 'each fixed grant has a bridge method, projection or Runner workflow');
  for (const grant of projectionGrants) assert.ok(types.includes(grant), `lazybox.d.ts documents ${grant}`);
  for (const grant of [...bridgeGrants, 'do:']) assert.ok(types.includes(grant), `lazybox.d.ts documents ${grant}`);
  for (const grant of goGrants) assert.notEqual(describeGrant(grant).icon, 'alert', `the sheet describes ${grant}`);
  assert.equal(describeGrant('do:inbox.open').title, 'Run “Open the inbox”');
});

test('every icon an extension may name is one the app draws', () => {
  const icons = readFileSync(new URL('../packages/surfaces/src/Icons.tsx', import.meta.url), 'utf8');
  const allowed = /ExtensionIcons = \[\]string\{([^}]*)\}/.exec(goSource)![1].match(/"([a-z-]+)"/g)!.map(s => s.slice(1, -1));
  for (const icon of allowed) assert.match(icons, new RegExp(`^\\s+'?${icon}'?: \\[`, 'm'), icon);
});

test('the content policies never loosen: no inline code, no same-origin, network only as approved', () => {
  const policy = JSON.parse(runtime('policy.json'));
  for (const text of [policy.shell, policy.extension]) {
    assert.match(text, /^default-src 'none';/);
    assert.match(text, /sandbox allow-scripts/);
    assert.match(text, /webrtc 'block';/);
    for (const never of ["'unsafe-inline'", "'unsafe-eval'", "'self'", 'allow-same-origin', 'allow-top-navigation', 'allow-popups', 'allow-forms', ' *', 'data: ;']) assert.ok(!text.includes(never), never);
  }
  assert.match(policy.shell, /frame-src \{base\};/);
  assert.match(policy.extension, /connect-src \{hosts\};/);
  assert.match(policy.extension, /frame-src 'none'/);
});

test('an update that asks for more names exactly what is new', () => {
  assert.deepEqual(widening({ grants: ['read:sessions', 'send:messages'], hosts: ['https://a.com'], approvedGrants: ['read:sessions'], approvedHosts: [] }), { grants: ['send:messages'], hosts: ['https://a.com'] });
});

test('a panel raises the approval sheet only for a pending ask, and once', () => {
  const asking = { grants: ['read:subagents', 'read:subagent-files'], hosts: ['https://a.com'], approvedGrants: ['read:subagents'], approvedHosts: [] };
  const first = reviewRequest(asking, '');
  assert.deepEqual(first, { ask: 'read:subagent-files https://a.com', opens: true });
  // The person closed it: the same ask does not open it again, however often the panel asks.
  assert.equal(reviewRequest(asking, first.ask).opens, false);
  // A wider manifest is another ask, and theirs to see once.
  assert.equal(reviewRequest({ ...asking, grants: [...asking.grants, 'read:sessions'] }, first.ask).opens, true);
  // Nothing to decide: nothing opens.
  assert.deepEqual(reviewRequest({ ...asking, approvedGrants: asking.grants, approvedHosts: asking.hosts }, ''), { ask: '', opens: false });
});

test('editing needs a running extension with the requested and approved grant', () => {
  const extension = { state: 'enabled', grants: ['edit:messages'], approvedGrants: ['edit:messages'] };
  assert.equal(extensionHasGrant(extension, 'edit:messages'), true);
  for (const state of ['new', 'disabled', 'broken']) assert.equal(extensionHasGrant({ ...extension, state }, 'edit:messages'), false);
  assert.equal(extensionHasGrant({ ...extension, state: 'review' }, 'edit:messages'), true);
  assert.equal(extensionHasGrant({ ...extension, approvedGrants: [] }, 'edit:messages'), false);
  assert.equal(extensionHasGrant({ ...extension, grants: [] }, 'edit:messages'), false);
});

test('hello reports host support independently of permission to use a method', async () => {
  const host = createBridgeHost({ grants: [], handlers: handlers() });
  const info = (await host(req('hello')))?.result as { supportedMethods: string[]; supportedEvents: string[] };
  assert.deepEqual(info.supportedMethods, Object.keys(bridgeMethods));
  assert.deepEqual(info.supportedEvents, ['theme', 'visibility', 'attention.changed']);
  assert.equal((await host(req('messages.send')))?.error?.code, 'not-granted');
});

test('SDK polling pauses for hidden windows and dock tabs and never overlaps', async () => {
  const { runInNewContext } = await import('node:vm');
  const document = Object.assign(new EventTarget(), { visibilityState: 'hidden' });
  const window = new EventTarget() as EventTarget & { lazybox: { every(ms: number, fn: () => unknown, refreshOn?: string): () => void } };
  const send = (data: object) => window.dispatchEvent(Object.assign(new Event('message'), { source: parent, data: { lazybox: 1, ...data } }));
  const errors: string[] = [];
  const parent = { postMessage({ id, event, data }: { id: string; event?: string; data?: { message: string } }) {
    if (event === 'error') errors.push(data!.message);
    else send({ id, result: {} });
  } };
  const timers = new Set<() => void>();
  runInNewContext(runtime('lazybox.js'), { document, window, parent,
    setTimeout(fn: () => void) { timers.add(fn); return fn; }, clearTimeout(fn: () => void) { timers.delete(fn); } });
  const flush = () => new Promise<void>(resolve => setImmediate(resolve));
  let calls = 0, finish!: () => void;
  const stop = window.lazybox.every(1000, () => { calls++; return new Promise<void>(resolve => { finish = resolve; }); }, 'attention.changed');
  await flush();
  assert.equal(calls, 0);
  document.visibilityState = 'visible';
  document.dispatchEvent(new Event('visibilitychange'));
  await flush();
  assert.equal(calls, 1);
  const tab = (data: boolean) => send({ event: 'visibility', data });
  tab(false); tab(true);
  await flush();
  assert.equal(calls, 1);
  finish(); await flush();
  assert.equal(calls, 2);
  tab(false); finish(); await flush();
  assert.equal(timers.size, 0);
  tab(true); await flush();
  assert.equal(calls, 3);
  finish(); await flush();
  send({ event: 'attention.changed' }); await flush();
  assert.equal(calls, 4);
  stop(); finish(); tab(false); tab(true); send({ event: 'attention.changed' }); await flush();
  assert.equal(calls, 4);
  assert.equal(timers.size, 0);

  let failure: Error | undefined = new Error('refresh broke');
  const stopRetry = window.lazybox.every(1000, () => { if (failure) throw failure; }, 'refresh');
  const retry = async () => { send({ event: 'refresh' }); await flush(); };
  await flush();
  await retry();
  assert.deepEqual(errors, ['refresh broke']);
  failure = undefined;
  await retry();
  failure = new Error('refresh broke');
  await retry();
  failure = Object.assign(new Error('denied'), {name:'LazyboxError', code:'not-granted'});
  await retry();
  failure = Object.assign(new Error('no reply'), {name:'LazyboxError', code:'timeout'});
  await retry();
  await retry();
  assert.deepEqual(errors, ['refresh broke', 'refresh broke', 'no reply']);
  stopRetry();
});

test('attention changes on decisions, not token streaming or row ordering', () => {
  const seen = { since: 0, marks: {} };
  const running = session('a', { status: 'running' });
  const other = session('b', { status: 'running' });
  const before = attentionRevision([running, other], seen);
  assert.equal(attentionRevision([other, { ...running, lastMessage: 'more text', updatedAtUnixMillis: 9000n }], seen), before);
  assert.notEqual(attentionRevision([other, { ...running, status: 'waiting_approval' }], seen), before);
  assert.notEqual(attentionRevision([other, { ...running, status: 'failed' }], seen), before);
});

test('the starter detects event support and falls back on older hosts', async () => {
  const { runInNewContext } = await import('node:vm');
  for (const supportedEvents of [undefined, ['attention.changed']]) {
    const calls: unknown[][] = [];
    const lazybox = { ready: Promise.resolve({ supportedEvents }), every: (...args: unknown[]) => calls.push(args) };
    runInNewContext(runtime('../starter/app.js'), { document: { getElementById() { return {}; } }, lazybox });
    await new Promise(resolve => setImmediate(resolve));
    assert.equal(calls.length, 1);
    assert.equal(calls[0][0], supportedEvents ? 60000 : 5000);
    assert.equal(calls[0][2], 'attention.changed');
  }
});

test('the decision starter opens the exact conversation only with host support and a grant', async () => {
  const { runInNewContext } = await import('node:vm');
  for (const [supported, granted] of [[true, true], [false, true], [true, false]]) {
    const opened: string[] = [];
    const buttons: { onclick?: () => Promise<void> }[] = [];
    const element = () => ({ append() {}, replaceChildren() {} });
    const document = { getElementById: element, createElement(name: string) {
      const node = { ...element(), onclick: undefined };
      if (name === 'button') buttons.push(node);
      return node;
    } };
    let refresh!: () => Promise<void>;
    const lazybox = {
      ready: Promise.resolve({ supportedMethods: supported ? ['conversations.show'] : [], grants: granted ? ['show:conversations'] : [] }),
      every(_ms: number, fn: typeof refresh) { refresh = fn; },
      attention: { list: async () => ({items: [{state:'needs-input', sessionId:'waiting'}, {state:'review', sessionId:'done'}]}) },
      conversations: { show: async (id: string) => opened.push(id) },
    };
    runInNewContext(runtime('../starter/app.js'), { document, lazybox });
    await new Promise(resolve => setImmediate(resolve));
    await refresh();
    assert.deepEqual(opened, []);
    assert.equal(buttons.length, supported && granted ? 1 : 0);
    await buttons[0]?.onclick?.();
    assert.deepEqual(opened, supported && granted ? ['waiting'] : []);
  }
});
