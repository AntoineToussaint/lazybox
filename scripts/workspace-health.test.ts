import { create } from '@bufbuild/protobuf';
import { CollectionMemberHealthSchema, CollectionSchema, type CollectionMemberHealth } from '@lazybox/protocol';
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { brokenRepositories, checkpointCause, healthBadgeTitle, healthSentence } from '../packages/surfaces/src/workspace-health.ts';

const entry = (value: Partial<CollectionMemberHealth>) => create(CollectionMemberHealthSchema, { member: 'record-store', state: 'source_missing', detail: 'the clone it belongs to (/repos/record-store.git) is gone, so Git cannot open it.', ...value } as never);

test('a workspace from an older Runner, or a healthy one, has nothing broken', () => {
  assert.deepEqual(brokenRepositories(undefined), []);
  assert.deepEqual(brokenRepositories(create(CollectionSchema, {})), []);
  assert.deepEqual(brokenRepositories(create(CollectionSchema, { health: [entry({ state: 'healthy', detail: '' })] })), []);
});

test('the row says which repositories and what to do', () => {
  const broken = brokenRepositories(create(CollectionSchema, { health: [entry({ repairable: true }), entry({ member: 'web', state: 'folder_missing', detail: '' })] }));
  assert.equal(broken.length, 2);
  const title = healthBadgeTitle(broken);
  assert.match(title, /^2 repositories in this workspace do not work:/);
  assert.match(title, /record-store: the clone it belongs to .* is gone/);
  assert.match(title, /web: its folder is gone\./);
  assert.match(title, /repair or delete/);
  assert.match(healthBadgeTitle([entry({})]), /^A repository in this workspace does not work:[\s\S]*see what to do/);
});

test('a turn that could not checkpoint a broken repository names the cause, not Git’s text', () => {
  const raw = { member: 'record-store', error: "fatal: not a git repository: /work/record-store/.git/worktrees/x" };
  assert.equal(checkpointCause(raw, [entry({})]), healthSentence(entry({})));
  assert.doesNotMatch(checkpointCause(raw, [entry({})]), /fatal/);
  // Unknown to the health check (not yet checked, or another cause): Git's words are all there is.
  assert.equal(checkpointCause(raw, []), `record-store: ${raw.error}`);
  assert.equal(checkpointCause(raw, [entry({ member: 'web' })]), `record-store: ${raw.error}`);
});
