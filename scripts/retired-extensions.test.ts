import test from 'node:test';
import assert from 'node:assert/strict';
import { create } from '@bufbuild/protobuf';
import { RetiredExtensionSchema } from '../packages/protocol/src/index.ts';
import { readRetiredSeen, retiredSummary, unseenRetired, writeRetiredSeen } from '../packages/surfaces/src/retired-extensions.ts';

const retired = (id: string, at: number, keptAt = '') => create(RetiredExtensionSchema, { id, name: id, edited: !!keptAt, keptAt, retiredAtUnixMillis: BigInt(at) });

test('retired extensions are shown once per Runner, until dismissed, and again for a later retirement', () => {
  const items = new Map<string, string>();
  const storage = { getItem: (k: string) => items.get(k) ?? null, setItem: (k: string, v: string) => { items.set(k, v); } };
  const first = [retired('mailbox', 100), retired('reminders', 100, '/x/.retired/reminders-2026-12-07')];
  assert.equal(unseenRetired(first, readRetiredSeen('/dev/extensions', storage)).length, 2);
  assert.equal(retiredSummary(first), 'Lazybox retired 2 extensions it no longer ships.');
  assert.equal(writeRetiredSeen('/dev/extensions', first, storage), 100n);
  assert.deepEqual(unseenRetired(first, readRetiredSeen('/dev/extensions', storage)), []);
  // Another Runner's folder has its own.
  assert.equal(unseenRetired(first, readRetiredSeen('/working/extensions', storage)).length, 2);
  const later = [...first, retired('runner-radar', 200)];
  assert.deepEqual(unseenRetired(later, readRetiredSeen('/dev/extensions', storage)).map(r => r.id), ['runner-radar']);
  assert.equal(retiredSummary(later.slice(2)), 'Lazybox retired 1 extension it no longer ships.');
  // Storage that fails still answers the mark, for the window to keep.
  assert.equal(writeRetiredSeen('/dev/extensions', later, { setItem: () => { throw new Error('full'); } }), 200n);
  assert.equal(readRetiredSeen('/dev/extensions', { getItem: () => { throw new Error('denied'); } }), 0n);
});
