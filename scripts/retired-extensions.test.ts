import test from 'node:test';
import assert from 'node:assert/strict';
import { create } from '@bufbuild/protobuf';
import { RetiredExtensionSchema, UpdatedExtensionSchema } from '../packages/protocol/src/index.ts';
import { noticeLabel, readRetiredSeen, retiredSummary, unseenRetired, unseenUpdated, updatedLine, updatedSummary, writeRetiredSeen } from '../packages/surfaces/src/retired-extensions.ts';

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

const updated = (id: string, at: number, change: Partial<{ oldName: string; oldVersion: string; name: string; version: string; needsApproval: boolean }> = {}) =>
  create(UpdatedExtensionSchema, { id, oldName: id, oldVersion: '1.0.0', name: id, version: '1.1.0', updatedAtUnixMillis: BigInt(at), ...change });

test('updated extensions share the notice: said once, old to new, dismissed with the retired ones', () => {
  const items = new Map<string, string>();
  const storage = { getItem: (k: string) => items.get(k) ?? null, setItem: (k: string, v: string) => { items.set(k, v); } };
  const renamed = updated('clone-me', 300, { oldName: 'Clone Me', oldVersion: '1.1.0', name: 'Know Me', version: '1.2.0', needsApproval: true });
  const list = [renamed, updated('agent-board', 300, { oldName: 'Agent board', name: 'Agent board', oldVersion: '1.0.0', version: '2.0.0' })];
  assert.equal(updatedSummary(list), 'Lazybox updated 2 extensions.');
  assert.equal(updatedSummary(list.slice(1)), 'Lazybox updated 1 extension.');
  assert.equal(updatedLine(renamed), 'Clone Me 1.1.0 → Know Me 1.2.0');
  assert.equal(updatedLine(list[1]), 'Agent board 1.0.0 → 2.0.0');
  assert.equal(noticeLabel(0, 2), 'Updated extensions');
  assert.equal(noticeLabel(1, 2), 'Updated and retired extensions');
  assert.equal(noticeLabel(1, 0), 'Retired extensions');
  const retiredBefore = [retired('mailbox', 100)];
  assert.equal(unseenUpdated(list, readRetiredSeen('/dev/extensions', storage)).length, 2);
  // One Dismiss marks both kinds seen.
  assert.equal(writeRetiredSeen('/dev/extensions', retiredBefore, storage, list), 300n);
  assert.deepEqual(unseenUpdated(list, readRetiredSeen('/dev/extensions', storage)), []);
  assert.deepEqual(unseenRetired(retiredBefore, readRetiredSeen('/dev/extensions', storage)), []);
  assert.deepEqual(unseenUpdated([...list, updated('mission-planning', 400)], readRetiredSeen('/dev/extensions', storage)).map(u => u.id), ['mission-planning']);
});
