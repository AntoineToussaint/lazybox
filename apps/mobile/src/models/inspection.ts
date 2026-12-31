import type { RunnerClient } from '@lazybox/client-core';
import type { CommandStatus, RepositoryChanges } from '@lazybox/protocol';

// Leave room for a readable transcript when Stage Manager or Dynamic Type changes.
export function sideBySide(width: number, fontScale: number): boolean {
  return width >= 820 * Math.max(1, fontScale);
}

export type ReviewItem = {
  key: string; title: string; detail: string; failed?: boolean;
} & ({ kind: 'command'; id: string; offset: bigint } |
  { kind: 'diff'; member: string; path: string; scope: 'Working tree' | 'Staged' | 'Committed' });

export const tailSize = 8192;
export function commandItems(sessionId: string, commands: CommandStatus[]): ReviewItem[] {
  return commands.filter(c => c.sessionId === sessionId).reverse().map(c => {
    const failed = !!c.captureError || !!c.signal || (c.exitCode != null && c.exitCode !== 0);
    const detail = c.captureError ? 'Capture failed' : c.signal || (!c.done ? (c.queued ? 'Queued' : 'Running')
      : c.exitCode == null ? 'Ended' : c.exitCode === 0 ? 'Passed' : 'Exit ' + c.exitCode);
    return { kind: 'command', key: c.id, id: c.id, title: c.title || c.argv.join(' ') || 'Command', detail, failed,
      offset: c.offset > BigInt(tailSize) ? c.offset - BigInt(tailSize) : 0n };
  });
}

export function fileItems(repos: RepositoryChanges[]) {
  const items: ReviewItem[] = [], warnings: string[] = [];
  for (const repo of repos) {
    const { member } = repo;
    if (repo.error || repo.committedError) warnings.push(member + ' · Some changes could not be loaded');
    if (repo.truncated || repo.committedTruncated) warnings.push(member + ' · Partial file list');
    function add(path: string, scope: 'Working tree' | 'Staged' | 'Committed') {
      items.push({ kind: 'diff', key: JSON.stringify([member, path, scope]), member, path, scope,
        title: path, detail: member + ' · ' + scope });
    }
    for (const file of repo.files) {
      if (file.indexStatus.trim() && file.indexStatus !== '?') add(file.path, 'Staged');
      if (file.worktreeStatus.trim() || file.indexStatus === '?' || !file.indexStatus.trim()) add(file.path, 'Working tree');
    }
    for (const file of repo.committed) add(file.path, 'Committed');
  }
  return { items, warnings };
}

export type Snapshot = { items: ReviewItem[]; warnings: string[]; output?: string };

export async function readInspection(api: RunnerClient, sessionId: string, collectionId: string, files: boolean,
  item: ReviewItem | undefined, signal: AbortSignal): Promise<Snapshot> {
  const options = { signal, timeoutMs: 15000 };
  if (item?.kind === 'command') {
    // Re-read the length so refresh follows a running command's tail.
    const current = commandItems(sessionId, (await api.listCommands({ sessionId }, options)).commands).find(c => c.key === item.key);
    if (current?.kind !== 'command') throw new Error('Command no longer available');
    const result = await api.readCommand({ commandId: current.id, offset: current.offset, limit: tailSize }, options);
    const text = new TextDecoder().decode(result.data).replace(/\x1b\[[0-9;?]*[a-zA-Z]/g, '');
    return { items: [], warnings: [current.detail + (current.offset ? ' · Latest 8 KiB' : '')], output: text || 'No output yet' };
  }
  if (item) {
    const diff = await api.readWorkspaceDiff({ collectionId, member: item.member, path: item.path,
      staged: item.scope === 'Staged', committed: item.scope === 'Committed' }, options);
    const partial = diff.truncated || diff.text.length > 24000;
    return { items: [], warnings: [item.detail, ...(partial ? ['Partial diff · Review the full file on desktop'] : [])],
      output: diff.binary ? 'Binary file' : diff.text.slice(0, 24000) || 'No changes to display' };
  }
  if (files) return fileItems((await api.listWorkspaceChanges({ collectionId }, options)).repositories);
  return { items: commandItems(sessionId, (await api.listCommands({ sessionId }, options)).commands), warnings: [] };
}
