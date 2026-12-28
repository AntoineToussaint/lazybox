import { create } from '@bufbuild/protobuf';
import { ItemLinkSchema, RepositoryGitSummarySchema, SessionSchema, WorkspaceGitSummarySchema, type RepositoryGitSummary } from '@lazybox/protocol';
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { workspaceConversations, agentLine, featuredConversation, pullTone, repositoryLine, rowGit } from '../packages/surfaces/src/workspace-row-model.ts';

const repo = (value: Partial<RepositoryGitSummary>) => create(RepositoryGitSummarySchema, { member: 'api', branch: 'feature/x', head: 'a'.repeat(40), defaultBranch: 'origin/main', ...value } as never);
const summary = (...repositories: RepositoryGitSummary[]) => create(WorkspaceGitSummarySchema, { collectionId: 'w', repositories });

test('review peers follow their starter without a PR, and never disappear with an absent parent or a pin', () => {
  const starter = create(SessionSchema, { id: 'continued', conversationId: 'author', collectionId: 'w' });
  const peer = create(SessionSchema, { id: 'peer', collectionId: 'w', status: 'waiting_input', title: 'Review · Fable preview',
    lineage: { role: 'review-peer', parentConversationId: 'author' } });
  const group = workspaceConversations('w', [peer, starter], []);
  assert.deepEqual(group.rows, [starter]);
  assert.deepEqual(group.listed, [peer, starter]);
  assert.equal(featuredConversation([...group.listed].reverse()), peer);
  assert.deepEqual(group.reviewsOf(starter), [peer]);
  assert.deepEqual(workspaceConversations('w', [peer], []).rows, [peer]);
  const pinned = { ...peer, pinnedAtUnixMillis: 1n };
  assert.deepEqual(workspaceConversations('w', [starter, pinned], []).rows, [starter, pinned]);
  const nested = create(SessionSchema, { id: 'nested', collectionId: 'w', lineage: { role: 'review-peer', parentConversationId: 'peer' } });
  for (const rows of [[peer, nested, starter], [nested, peer, starter]]) {
    const tree = workspaceConversations('w', rows, []);
    assert.deepEqual(tree.rows, [peer, starter]);
    assert.deepEqual(tree.reviewsOf(peer), [nested]);
  }
});

test('PR review chats need one tracked author and keep their own session identity', () => {
  const author = create(SessionSchema, { id: 'latest', conversationId: 'author', collectionId: 'w', title: 'Fix queue' });
  const chat = create(SessionSchema, { id: 'chat', collectionId: 'w', title: 'Review #397 · Repository additions' });
  const link = create(ItemLinkSchema, { collectionId: 'w', role: 'delivers', sessionId: 'old', conversationId: 'author',
    item: { kind: 'pull_request', ref: { key: 'org/repo#397' } } });
  const group = workspaceConversations('w', [chat, author], [link]);
  assert.deepEqual(group.rows, [author]);
  assert.deepEqual(group.listed, [author]);
  assert.equal(group.reviewsOf(author)[0], chat);
  assert.equal(chat.lineage, undefined);
  const other = create(ItemLinkSchema, { ...link, item: { kind: 'pull_request', ref: { key: 'org/other#397' } } });
  for (const links of [[], [link, other], [{ ...link, role: 'mentions' }], [{ ...link, collectionId: 'elsewhere' }]]) {
    assert.deepEqual(workspaceConversations('w', [chat, author], links).rows, [chat, author]);
  }
  assert.deepEqual(workspaceConversations('w', [chat], [link]).rows, [chat]);
  for (const row of [{ ...chat, pinnedAtUnixMillis: 1n }, { ...chat, title: 'Review #397 later' }]) {
    assert.deepEqual(workspaceConversations('w', [row, author], [link]).rows, [row, author]);
  }
});

test('before the Runner answers there is no git line', () => {
  assert.equal(rowGit(undefined), undefined);
});

test('a clean pushed branch shows the branch and nothing to do', () => {
  const git = rowGit(summary(repo({ upstream: 'origin/feature/x' })))!;
  assert.equal(git.branch, 'feature/x');
  assert.equal(git.more, '');
  assert.deepEqual(git.badges, []);
  assert.deepEqual(git.pulls, []);
  assert.equal(git.label, 'Branch feature/x');
  assert.equal(git.title, 'api · feature/x');
});

test('uncommitted, unpushed, to pull and behind the default branch, summed across repositories', () => {
  const git = rowGit(summary(
    repo({ dirty: 2, ahead: 1, upstream: 'origin/feature/x', behind: 1, behindDefault: 3 }),
    repo({ member: 'web', dirty: 1, ahead: 2, behindDefault: 1 }),
  ))!;
  assert.deepEqual(git.badges.map(b => [b.kind, b.text]), [['dirty', '3'], ['ahead', '↑3'], ['behind', '↓1'], ['behind-default', '⇣4']]);
  assert.equal(git.label, 'Branch feature/x, 3 uncommitted files, 3 commits not pushed, 1 pushed commit not pulled, 4 commits behind main');
  assert.equal(git.title, [
    'api · feature/x · 2 uncommitted · 1 not pushed · 1 behind origin/feature/x · 3 behind main',
    'web · feature/x · 1 uncommitted · 2 commits, never pushed · 1 behind main',
  ].join('\n'));
});

test('repositories on different branches show the first and how many others', () => {
  const git = rowGit(summary(repo({}), repo({ member: 'web', branch: 'other' }), repo({ member: 'cli', branch: '' })))!;
  assert.equal(git.branch, 'feature/x');
  assert.equal(git.more, '+2');
  assert.match(git.label, /^Branches feature\/x, other, detached/);
  assert.equal(git.title, 'api · feature/x · not pushed\nweb · other · not pushed\ncli · detached at aaaaaaaa');
});

test('pull request tones: merged and closed first, then draft, then checks', () => {
  const pr = (value: object) => ({ number: 1n, title: '', url: '', state: 'open', draft: false, checksState: 'none', reviewDecision: '', observedAtUnixMillis: 0n, ...value }) as never;
  assert.equal(pullTone(pr({ state: 'merged', checksState: 'failure' })), 'merged');
  assert.equal(pullTone(pr({ state: 'closed' })), 'closed');
  assert.equal(pullTone(pr({ draft: true, checksState: 'failure' })), 'draft');
  assert.equal(pullTone(pr({ checksState: 'failure' })), 'failure');
  assert.equal(pullTone(pr({ checksState: 'pending' })), 'pending');
  assert.equal(pullTone(pr({ checksState: 'success' })), 'success');
  assert.equal(pullTone(pr({})), 'none');
});

test('a pull request in the line, with its review in words', () => {
  const pushed = repo({ upstream: 'origin/feature/x', pullRequest: { number: 12n, title: 'Harden it', url: 'u', state: 'open', draft: false, checksState: 'failure', reviewDecision: 'changes_requested', observedAtUnixMillis: 1n } as never });
  const git = rowGit(summary(pushed))!;
  assert.deepEqual(git.pulls.map(p => [p.text, p.tone, p.label]), [['#12', 'failure', 'Pull request #12 · checks failing · changes requested — Harden it']]);
  assert.equal(repositoryLine(pushed), 'api · feature/x · Pull request #12 · checks failing · changes requested');
});

test('a pull request with more checks than the Runner reads says so, never "no checks"', () => {
  const big = repo({ upstream: 'origin/feature/x', pullRequest: { number: 13n, title: 'Big matrix', url: 'u', state: 'open', draft: false, checksState: 'incomplete', reviewDecision: '', observedAtUnixMillis: 1n } as never });
  assert.deepEqual(rowGit(summary(big))!.pulls.map(p => [p.tone, p.label]), [['none', 'Pull request #13 · checks not all read — Big matrix']]);
});

test('an unreadable repository is a problem, not a broken line', () => {
  const git = rowGit(summary(repo({ dirty: 1 }), repo({ member: 'web', error: 'worktree missing' })))!;
  assert.equal(git.problem, 'web: worktree missing');
  assert.equal(git.badges[0].count, 1);
  assert.match(git.title, /^web · unavailable: worktree missing$/m);
  const none = rowGit(summary(repo({ error: 'gone' })))!;
  assert.equal(none.label, 'Git state unavailable');
});

test('the featured conversation: waiting on the person, then working, then the newest', () => {
  const s = (id: string, value: object) => create(SessionSchema, { id, createdAtUnixMillis: 0n, ...value } as never);
  const old = s('old', { createdAtUnixMillis: 1n }), recent = s('recent', { createdAtUnixMillis: 5n }), saved = s('saved', { closed: true, createdAtUnixMillis: 9n });
  assert.equal(featuredConversation([old, recent, saved])?.id, 'recent');
  const working = s('working', { busy: true, createdAtUnixMillis: 2n });
  assert.equal(featuredConversation([recent, working])?.id, 'working');
  const asking = s('asking', { status: 'waiting_approval', createdAtUnixMillis: 0n });
  assert.equal(featuredConversation([recent, working, asking])?.id, 'asking');
  assert.equal(featuredConversation([]), undefined);
});

test('the agent line is the task, with provider and model only in the tooltip', () => {
  const session = create(SessionSchema, { id: 's', title: 'Harden the handler', provider: 'claude', model: 'claude-opus-5-5', modelReported: true, workingDirectory: '/w/gentle-copper-otter' } as never);
  const line = agentLine(session, [], 2);
  assert.equal(line.title, 'Harden the handler');
  assert.equal(line.more, '+2');
  assert.equal(line.tooltip, 'Harden the handler\nClaude · Opus 5.5 · Loading account…\n2 other conversations in this workspace');
  // The folder name the Runner starts with is not a title.
  const untitled = create(SessionSchema, { id: 'u', title: 'gentle-copper-otter', workingDirectory: '/w/gentle-copper-otter', provider: 'codex' } as never);
  assert.equal(agentLine(untitled, []).title, 'New conversation');
  assert.equal(agentLine(untitled, []).more, '');
});
