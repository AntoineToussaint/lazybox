// A conversation's commands are read once for every view that asks at about
// the same time (command-list.ts): six polls of one session were six reads,
// each one a ps and lsof on the Runner and, on the desktop, a new connection.
import test from 'node:test';
import assert from 'node:assert/strict';
import type { RunnerClient } from '@lazybox/client-core';
import type { ListCommandsResponse } from '@lazybox/protocol';
import { listSessionCommands, SHARED_FOR_MS } from '../packages/surfaces/src/command-list.ts';

function fake() {
  const reads: string[] = [];
  let fail = false;
  const resolvers: (() => void)[] = [];
  const read = (_api: RunnerClient, id: string) => {
    reads.push(id);
    return new Promise<ListCommandsResponse>((resolve, reject) => resolvers.push(() => fail ? reject(new Error('refused')) : resolve({ commands: [] } as unknown as ListCommandsResponse)));
  };
  return { reads, read, settle: () => { for (const done of resolvers.splice(0)) done(); }, set fail(value: boolean) { fail = value; } };
}

test('views polling one session share one read, and an answer for a moment', async () => {
  const api = {} as RunnerClient, runner = fake();
  let clock = 0; const now = () => clock;
  const views = Array.from({ length: 6 }, () => listSessionCommands(api, 'session', undefined, { now, read: runner.read }));
  runner.settle(); await Promise.all(views);
  assert.deepEqual(runner.reads, ['session'], 'six views made more than one read');
  clock += SHARED_FOR_MS / 2;
  await listSessionCommands(api, 'session', undefined, { now, read: runner.read });
  assert.equal(runner.reads.length, 1, 'a fresh answer was read again');
  clock += SHARED_FOR_MS;
  const later = listSessionCommands(api, 'session', undefined, { now, read: runner.read }); runner.settle(); await later;
  assert.equal(runner.reads.length, 2, 'an old answer was kept');
  // Another session is its own read; another window (another client) too.
  const other = listSessionCommands(api, 'other', undefined, { now, read: runner.read }); const elsewhere = listSessionCommands({} as RunnerClient, 'session', undefined, { now, read: runner.read });
  runner.settle(); await Promise.all([other, elsewhere]);
  assert.equal(runner.reads.length, 4);
});

test('a failed read is not kept, and a reader that gives up stops waiting without ending the read for others', async () => {
  const api = {} as RunnerClient, runner = fake(); const now = () => 0;
  runner.fail = true;
  const failed = listSessionCommands(api, 'session', undefined, { now, read: runner.read }); runner.settle();
  await assert.rejects(failed);
  runner.fail = false;
  const control = new AbortController();
  const leaving = listSessionCommands(api, 'session', control.signal, { now, read: runner.read });
  const staying = listSessionCommands(api, 'session', undefined, { now, read: runner.read });
  assert.equal(runner.reads.length, 2, 'the failure was kept');
  control.abort(new Error('view closed'));
  await assert.rejects(leaving, /view closed/);
  runner.settle();
  await staying;
});
