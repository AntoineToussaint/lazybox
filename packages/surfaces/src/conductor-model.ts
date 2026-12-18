import { repositoryLabel } from './repository-model';
import type { RunnerClient } from '@lazybox/client-core';
import type { Collection, JournalEvent, Repository, Session } from '@lazybox/protocol';
import { brokenRepositories } from './workspace-health';
import { humanError } from './human-error';

export const planQuestion = 'Please report your current plan, affected APIs and files, dependencies, and any conflicts with other work. Include evidence and what remains open. Reply only. Do not change files or start other work.';
export type Recipient = { session: string; operation: string; workspace: string; conversation: string };
export type Reference = {workspace: string; id: string; version: number};
export const referenceText = (ref: Reference) => 'Check this exact revision with `lazybox artifact get '+ref.id+' --collection '+ref.workspace+' --version '+ref.version+'`. Cite '+ref.id+'@'+ref.version+' and report compatibility or blockers. If you cannot verify it, say so.';
export type Round = { reference?: Reference; id: string; repo: string; time: number; recipients: Recipient[] };
export type Answer = { state: string; text?: string };

export function repositories(collections: Collection[], catalog: Repository[]) {
  const groups = new Map<string, { id: string; name: string; workspaces: Collection[] }>();
  for (const c of collections) for (const member of c.members) {
    const id = member.spec?.repositoryId;
    if (!id) continue;
    const repo = catalog.find(r => r.id === id);
    const name = repo ? repositoryLabel(repo) : member.spec?.name || id;
    const group = groups.get(id) || { id, name, workspaces: [] as Collection[] };
    if (!group.workspaces.includes(c)) group.workspaces.push(c);
    groups.set(id, group);
  }
  return [...groups.values()].sort((a,b) => b.workspaces.length - a.workspaces.length || a.name.localeCompare(b.name));
}

export function unavailable(c: Collection, s: Session) {
  if (c.missionId || (s.purpose && s.purpose !== 'coding')) return 'Managed session';
  if (c.state !== 'ready' || c.ownershipUncertain || c.error || brokenRepositories(c).length) return 'Workspace unavailable';
  if (s.closed || s.historical || s.archivedAtUnixMillis || s.continuedInSessionId || s.successorExecutionId) return 'Closed';
  if (s.fault || s.recoveryRequired || s.resumeBlocked || s.retryableOperationId) return 'Needs recovery';
  if (s.pending.length) return 'Needs input';
  return '';
}

export async function ask(api: RunnerClient, r: Recipient, question: string, c: Collection | undefined): Promise<Answer> {
  try {
    const {session} = await api.getSession({ sessionId: r.session }, { timeoutMs: 8000 });
    if (!session || !c || session.collectionId !== r.workspace || (session.conversationId || session.id) !== r.conversation ||
        unavailable(c, session)) return { state: 'Unavailable' };
    const receipt = await api.apply({ sessionId: r.session, operationId: r.operation,
      operation: { case: 'message', value: { text: question } } }, { timeoutMs: 30000 });
    if (receipt.error || receipt.delivery === 'failed') return { state: 'Failed', text: receipt.error };
    return { state: receipt.delivery === 'queued' ? 'Queued' : 'Sent' };
  } catch (error) {
    // A lost receipt can still mean delivery. Never retry a send on a timer.
    return { state: 'Unconfirmed', text: humanError(error) };
  }
}

// Match the actual root turn, never infer an answer from idle status or a
// newer session preview. A later unrelated turn must not overwrite a reply.
export function answerFor(events: JournalEvent[], operation: string): Answer | undefined {
  let text = '';
  for (const {event, receipt} of events) {
    if (receipt?.operationId === operation && receipt.delivery === 'canceled_before_delivery') return {state:'Canceled'};
    if (!event || (event.agentId && event.agentId !== 'root')) continue;
    if (event.type === 'turn_started' || event.type === 'activity' && event.status === 'tool') text = '';
    if (event.type === 'message_delta') text += event.text;
    if (event.type !== 'turn_ended') continue;
    if (event.operationId === operation) {
      if (!['completed','success'].includes(event.status)) return { state: 'Stopped', text: event.status };
      return text.trim() ? {state:'Replied', text:text.trim()} : {state:'No reply'};
    }
    text = '';
  }
}

// A citation identifies evidence, never agreement. Compare whole artifact
// IDs and versions so e.g. v10 cannot satisfy a request about v1.
export function citation(ref: Reference | undefined, answer: Answer | undefined) {
  if (!ref || answer?.state !== 'Replied') return;
  const versions = new Set<string>();
  for (const match of (answer.text || '').matchAll(/([a-zA-Z0-9_-]+)@([0-9]+)(?![a-zA-Z0-9_-]|\.[0-9])/g)) {
    if (match[1] === ref.id) versions.add(match[2]);
  }
  if (!versions.size) return 'Missing revision citation';
  if (!versions.has(String(ref.version))) return 'Different revision cited';
  return versions.size === 1 ? 'Pinned revision cited' : 'Multiple revisions cited';
}
