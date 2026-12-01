import test from 'node:test';
import assert from 'node:assert/strict';
import { ViewStateWriter } from '../apps/desktop/src/view-state-writer.ts';

function deferred() {
  let resolve!: () => void;
  const promise = new Promise<void>(done => { resolve = done; });
  return { promise, resolve };
}

test('rapid character input keeps only the latest draft while a native save is busy', async () => {
  const first = deferred();
  const saved: string[] = [];
  const writer = new ViewStateWriter(async (_key, value) => {
    saved.push(value);
    if (saved.length === 1) await first.promise;
  }, async () => {}, assert.fail);
  writer.save('draft', 'a');
  await Promise.resolve();
  for (let length = 2; length <= 300; length++) writer.save('draft', 'a'.repeat(length));
  const drained = writer.flush();
  assert.deepEqual(saved, ['a']);
  first.resolve();
  await drained;
  assert.deepEqual(saved, ['a', 'a'.repeat(300)]);
  writer.save('draft', '');
  await writer.flush();
  assert.equal(saved.at(-1), '', 'sending must persist the cleared draft');
});

test('different windows and preference sharing retain their write order', async () => {
  const calls: string[] = [];
  const writer = new ViewStateWriter(async (key, value) => { calls.push(`save ${key} ${value}`); },
    async (key, value) => { calls.push(`share ${key} ${value}`); }, assert.fail);
  writer.save('first', 'draft');
  writer.save('second', 'draft');
  writer.save('theme', 'dark');
  writer.share('theme', 'dark');
  writer.save('theme', 'light');
  writer.share('theme', 'light');
  await writer.flush();
  assert.deepEqual(calls, ['save first draft', 'save second draft', 'save theme dark', 'share theme dark', 'save theme light', 'share theme light']);
});

test('a failed save reports its error and the newest pending draft still saves', async () => {
  const first = deferred();
  const failure = new Error('disk full');
  const errors: unknown[] = [];
  const saved: string[] = [];
  const writer = new ViewStateWriter(async (_key, value) => {
    if (value === 'first') { await first.promise; throw failure; }
    saved.push(value);
  }, async () => { throw new Error('window closed'); }, error => errors.push(error));
  writer.save('draft', 'first');
  await Promise.resolve();
  writer.save('draft', 'latest');
  writer.share('theme', 'dark');
  first.resolve();
  await writer.flush();
  assert.deepEqual(errors, [failure]);
  assert.deepEqual(saved, ['latest']);
  writer.save('draft', 'after recovery');
  await writer.flush();
  assert.equal(saved.at(-1), 'after recovery');
});
