import type { Collection, CollectionMemberHealth, RepositoryCheckpoint } from '@lazybox/protocol';

/**
 * A workspace's repositories that do not work, as the Runner's health check
 * last found them (services/runner/code/internal/runner/collections/health.go).
 * The Runner sends only the broken ones; an older Runner sends none.
 */
export function brokenRepositories(workspace?: Pick<Collection, 'health'>): CollectionMemberHealth[] {
  return (workspace?.health || []).filter(entry => entry.state && entry.state !== 'healthy');
}

/** The cause in a few words, for a badge or a heading. */
export function healthHeadline(entry: Pick<CollectionMemberHealth, 'state'>): string {
  switch (entry.state) {
    case 'source_missing': return 'Its source clone is gone';
    case 'foreign_worktree': return 'Its checkout belongs to another repository';
    case 'separate_clone': return 'A separate clone replaced its checkout';
    case 'link_missing': return 'Its link to Git is missing';
    case 'folder_missing': return 'Its folder is gone';
    default: return 'Git refuses it';
  }
}

/** One sentence per broken repository: "api: the clone it belongs to … is gone, so Git cannot open it." */
export function healthSentence(entry: Pick<CollectionMemberHealth, 'member' | 'detail' | 'state'>): string {
  return `${entry.member}: ${entry.detail || `${healthHeadline(entry).toLowerCase()}.`}`;
}

/** The row's warning: which repositories, and what to do. */
export function healthBadgeTitle(broken: readonly CollectionMemberHealth[]): string {
  const repair = broken.some(entry => entry.repairable);
  return [
    `${broken.length === 1 ? 'A repository' : `${broken.length} repositories`} in this workspace ${broken.length === 1 ? 'does' : 'do'} not work:`,
    ...broken.map(healthSentence),
    repair ? 'Open the workspace to repair or delete it.' : 'Open the workspace to see what to do.',
  ].join('\n');
}

/**
 * Why a turn could not checkpoint a repository: the health check's plain
 * words when it knows the repository is broken, Git's own text otherwise.
 */
export function checkpointCause(repo: Pick<RepositoryCheckpoint, 'member' | 'error'>, health: readonly CollectionMemberHealth[]): string {
  const known = health.find(entry => entry.member === repo.member && entry.state !== 'healthy');
  return known ? healthSentence(known) : `${repo.member}: ${repo.error}`;
}
