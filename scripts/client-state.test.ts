import test from 'node:test';
import assert from 'node:assert/strict';
import { Code, ConnectError } from '@connectrpc/connect';
import { follow } from '../packages/client-core/src/index.ts';
import { readDraft, writeDraft, readLaunchChoices, writeLaunchChoices, readConsoleState, writeConsoleState } from '../packages/surfaces/src/view-state.ts';
import type { ViewStateStore } from '../packages/platform/src/index.ts';

function storage(key: string, items = new Map<string, string>()): ViewStateStore {
  return { key, getItem: name => items.get(name) ?? null, setItem: (name, value) => { items.set(name, value); } };
}

test('drafts and console navigation are independent by window, execution, and command', () => {
  const items = new Map<string, string>();
  const first = storage('authority:main', items), second = storage('authority:console', items);
  const draft = { text: 'unsent\nfollow-up', files: [{ name: 'notes.txt', size: 123, lastModified: 42 }], operationId: 'uncertain-send' };
  writeDraft(first, 'session-a', draft);
  assert.deepEqual(readDraft(first, 'session-a'), draft);
  assert.equal(readDraft(second, 'session-a').text, '');
  assert.equal(readDraft(first, 'session-b').text, '');
  writeConsoleState(second, 'command-a', { search: 'warning', follow: false, scrollTop: 420 });
  assert.deepEqual(readConsoleState(second, 'command-a'), { search: 'warning', follow: false, scrollTop: 420 });
  assert.deepEqual(readConsoleState(first, 'command-a'), { search: '', follow: true, scrollTop: 0 });
  assert.equal(readConsoleState(second, 'command-b').search, '');
  assert.equal([...items.values()].some(value => value.includes('base64') || value.includes('file bytes')), false);
});

test('corrupt state is bounded and a failed save is visible to the caller', () => {
  const store = storage('view');
  store.setItem('view:draft:session', 'broken json');
  assert.equal(readDraft(store, 'session').text, '');
  store.setItem('view:draft:session', JSON.stringify({ text: 'invalid file', files: [{ name: 'x', size: -1, lastModified: 1 }] }));
  assert.equal(readDraft(store, 'session').files.length, 0);
  store.setItem('view:console:command', JSON.stringify({ scrollTop: -50, follow: false }));
  assert.equal(readConsoleState(store, 'command').scrollTop, 0);
  store.setItem('view:draft:session', 'x'.repeat((1 << 20) + 1));
  assert.equal(readDraft(store, 'session').text, '');
  store.setItem = () => { throw new Error('storage unavailable'); };
  assert.throws(() => writeDraft(store, 'session', { text: 'keep in memory', files: [], operationId: '' }), /storage unavailable/);
});

test('a dropped stream resumes after its own last cursor without duplicate output', async () => {
  const opened: bigint[] = [], received: bigint[] = [], statuses: string[] = [];
  const control = new AbortController();
  let calls = 0;
  await follow(async function* (after) {
    opened.push(after);
    if (++calls === 1) { yield { cursor: 1n }; yield { cursor: 2n }; throw new ConnectError('partition', Code.Unavailable); }
    yield { cursor: 2n }; yield { cursor: 3n };
  }, control.signal, event => received.push(event.cursor), status => statuses.push(status));
  assert.deepEqual(opened, [0n, 2n]);
  assert.deepEqual(received, [1n, 2n, 3n]);
  // Disconnected, never with the transport's own words after it.
  assert(statuses.includes('Disconnected'));
  assert(!statuses.some(status => status.includes('partition')));
  assert.equal(statuses.at(-1), 'Complete');
});

test('a heartbeat on an idle stream says Live, after a first connection and after a reconnection', async () => {
  const received: bigint[] = [], statuses: string[] = [];
  const control = new AbortController();
  let calls = 0;
  await follow(async function* (after) {
    // Caught up at once: nothing to replay, the Runner's heartbeat repeats the cursor.
    if (++calls === 1) { yield { cursor: after, heartbeat: true }; throw new ConnectError('the Runner is restarting', Code.Unavailable); }
    yield { cursor: after, heartbeat: true };
    queueMicrotask(() => control.abort());
    await new Promise(resolve => control.signal.addEventListener('abort', resolve, { once: true }));
  }, control.signal, event => received.push(event.cursor), status => statuses.push(status), undefined, 7n);
  assert.deepEqual(received, [], 'a heartbeat is no record');
  assert.deepEqual(statuses.filter(status => !status.startsWith('Disconnected')), ['Connecting', 'Live', 'Reconnecting', 'Live']);
});

test('a live event goes to its own callback, never moves the cursor, and is not a gap', async () => {
  const received: bigint[] = [], live: string[] = [];
  const control = new AbortController();
  await follow(async function* (after) {
    yield { cursor: after + 1n };
    // At the last record's cursor: no record, and no replay gap either.
    yield { cursor: after + 1n, live: true, text: 'preview' };
    yield { cursor: after + 2n };
  }, control.signal, event => received.push(event.cursor), () => {}, undefined, 4n, { live: event => live.push(event.text!) });
  assert.deepEqual(received, [5n, 6n]);
  assert.deepEqual(live, ['preview']);
});

// The stuck conversation of 2026-12-05: the window's stream stopped
// delivering, without an error, at a record 72 h old. Its bar said "Writing ·
// nothing new for 72h" and offered an Interrupt the Runner (idle) refused.
test('a stream that heartbeats and then goes silent, never settling its read, is reopened from its cursor', async () => {
  const opened: bigint[] = [], received: bigint[] = [], statuses: string[] = [];
  const control = new AbortController();
  let calls = 0;
  await follow(async function* (after) {
    opened.push(after);
    if (++calls === 1) {
      yield { cursor: 1n }; yield { cursor: 1n, heartbeat: true };
      // A read that never settles and ignores its signal: a webview that stopped reading the body.
      await new Promise(() => {});
    }
    yield { cursor: 2n };
    queueMicrotask(() => control.abort());
  }, control.signal, event => received.push(event.cursor), status => statuses.push(status), undefined, 0n, { delay: () => 0, quietLimit: 60 });
  assert.deepEqual(opened, [0n, 1n]);
  assert.deepEqual(received, [1n, 2n]);
  // It says it reconnects, never why in a transport's or watchdog's words.
  assert(statuses.includes('Disconnected') && statuses.includes('Reconnecting'), statuses.join(' | '));
});

test('a stream that asked for heartbeats is watched from the start: a stall after a record, before the first heartbeat, is reopened', async () => {
  const opened: bigint[] = [], received: bigint[] = [];
  const control = new AbortController();
  let calls = 0;
  await follow(async function* (after) {
    opened.push(after);
    if (++calls === 1) { yield { cursor: 1n }; await new Promise(() => {}); }
    yield { cursor: after, heartbeat: true }; yield { cursor: 2n };
    queueMicrotask(() => control.abort());
  }, control.signal, event => received.push(event.cursor), () => {}, undefined, 0n, { delay: () => 0, quietLimit: 60, heartbeats: true });
  assert.deepEqual(opened, [0n, 1n]);
  assert.deepEqual(received, [1n, 2n]);
});

test('a stream that asked for heartbeats and never says anything, not even at connection, is reopened', async () => {
  const control = new AbortController();
  let calls = 0;
  await follow(async function* (after) {
    if (++calls === 1) await new Promise(() => {});
    yield { cursor: after, heartbeat: true };
    queueMicrotask(() => control.abort());
  }, control.signal, () => {}, () => {}, undefined, 0n, { delay: () => 0, quietLimit: 60, heartbeats: true });
  assert.equal(calls, 2);
});

test('a Runner that sends no heartbeats costs two quiet reconnects, then its idle stream is left open', async () => {
  const control = new AbortController();
  const quietLimit = 30;
  let calls = 0;
  await follow(async function* (after, signal) {
    calls++;
    if (after === 0n) yield { cursor: 1n };
    // The third subscription is not cut: abort the reader well after it would have been.
    if (calls === 3) setTimeout(() => control.abort(), quietLimit * 6);
    await new Promise(resolve => signal.addEventListener('abort', resolve, { once: true }));
    throw new ConnectError('aborted', Code.Canceled);
  }, control.signal, () => {}, () => {}, undefined, 0n, { delay: () => 0, quietLimit, heartbeats: true });
  assert.equal(calls, 3);
});

test('a long-lived stream holds nothing per record it delivered', async () => {
  let live = 0, peak = 0;
  await follow(async function* (_after, signal) {
    // Count the abort listeners left on the stream's signal while it delivers.
    const add = signal.addEventListener.bind(signal), remove = signal.removeEventListener.bind(signal);
    signal.addEventListener = ((type: string, listener: any, options?: any) => { if (type === 'abort') peak = Math.max(peak, ++live); add(type, listener, options); }) as typeof signal.addEventListener;
    signal.removeEventListener = ((type: string, listener: any, options?: any) => { if (type === 'abort') live--; remove(type, listener, options); }) as typeof signal.removeEventListener;
    for (let cursor = 1n; cursor <= 1000n; cursor++) yield { cursor };
  }, new AbortController().signal, () => {}, () => {}, undefined, 0n, { delay: () => 0, quietLimit: 60_000 });
  assert(peak <= 2, `abort listeners peaked at ${peak} over 1000 records`);
});

test('a stream that never sent a heartbeat is not cut for being quiet', async () => {
  const control = new AbortController();
  let calls = 0;
  const quietLimit = 30;
  setTimeout(() => control.abort(), quietLimit * 5);
  await follow(async function* (_after, signal) {
    calls++;
    yield { cursor: 1n };
    await new Promise(resolve => signal.addEventListener('abort', resolve, { once: true }));
  }, control.signal, () => {}, () => {}, undefined, 0n, { delay: () => 0, quietLimit });
  assert.equal(calls, 1, 'an older Runner (no heartbeats) or an output stream keeps its one subscription');
});

test('gaps and stale execution identities are explicit terminal outcomes', async () => {
  const received: bigint[] = [], statuses: string[] = [];
  await follow(async function* () { yield { cursor: 2n }; }, new AbortController().signal, event => received.push(event.cursor), status => statuses.push(status));
  assert.deepEqual(received, []);
  assert.match(statuses.at(-1)!, /Replay gap/);
  let attempts = 0;
  await follow(async function* () { attempts++; throw new ConnectError('execution is no longer available', Code.NotFound); }, new AbortController().signal, () => assert.fail('unexpected event'), status => statuses.push(status));
  assert.equal(attempts, 1);
  assert.match(statuses.at(-1)!, /no longer available/);
});

test('canceling a reader ends retry wait without reopening a subscription', async () => {
  const control = new AbortController(); let attempts = 0;
  await follow(async function* () { attempts++; throw new ConnectError('offline', Code.Unavailable); }, control.signal, () => {}, status => {
    if (status === 'Disconnected') queueMicrotask(() => control.abort());
  });
  assert.equal(attempts, 1);
});


test('launch choices follow the Runner across workspaces and windows', () => {
  const items = new Map<string,string>();
  const first = {...storage('main',items),scope:'runner:workspace-a'};
  const second = {...storage('detached',items),scope:'runner:workspace-b'};
  const choices = {provider:'codex',profile:'saved',model:'model',gateway:'metered'};
  first.setItem('runner:workspace-a:launch-choices',JSON.stringify({...choices,permission:'yolo',instructions:'old-context'}));
  assert.deepEqual(readLaunchChoices(first),choices, 'older workspace settings are read safely');
  assert.deepEqual(readLaunchChoices(second),{});
  writeLaunchChoices(first,choices);
  assert.deepEqual(readLaunchChoices(second),choices);
  assert.deepEqual(readLaunchChoices({...second,scope:'another-runner:workspace-b'}),{});
  first.setItem('runner:launch-choices','broken');
  assert.deepEqual(readLaunchChoices(second),{});
});


test('attaching at a cached cursor is not reported as a connection failure',async()=>{
 const statuses:string[]=[];
 await follow(async function* (after){assert.equal(after,7n);yield{cursor:8n};},new AbortController().signal,()=>{},status=>statuses.push(status),undefined,7n);
 assert.deepEqual(statuses,['Connecting','Live','Complete']);
});
