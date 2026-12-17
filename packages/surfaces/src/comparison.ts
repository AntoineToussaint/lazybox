import { usageBreakdown, dollars } from './usage-model';
import { durationLabel } from './tool-activity';
import { Code, ConnectError, type RunnerClient } from '@lazybox/client-core';
import { humanError } from './human-error';
import type { DeliveryOutcome, Session } from '@lazybox/protocol';

export async function readOutcome(api: RunnerClient, sessionId: string) {
  try {
    return await api.getDeliveryOutcome({ sessionId }, { timeoutMs: 8000 });
  } catch (error) {
    const e = ConnectError.from(error);
    if (e.code === Code.FailedPrecondition && e.rawMessage.startsWith('no delivery contract')) return null;
    throw e;
  }
}

export function sharedSpec(a: DeliveryOutcome, b: DeliveryOutcome) {
  const spec = a.contract;
  return spec?.digest && spec.criteria.length && spec.digest === b.contract?.digest ? spec : undefined;
}

export function currentResult(o: DeliveryOutcome) {
  return o.current ? o.candidates.find(c => c.current && c.candidate === o.current) : undefined;
}

export function available(s: Session) {
  return ['idle', 'done', 'ready'].includes(s.status) && !s.closed && !s.historical && !s.busy && !s.fault &&
    !s.pending.length && !s.queued && !s.successorExecutionId && !s.recoveryRequired && !s.resumeBlocked &&
    !s.retryableOperationId && !s.archivedAtUnixMillis && !s.continuedInSessionId && !s.purpose;
}

// Both sides finish a stage before either moves on. A lost reply could mean
// success, so never automatically resend a message or replace a binding.
async function both<T>(pair: Session[], run: (s: Session) => Promise<T>, stage: string) {
  const results = await Promise.allSettled(pair.map(run));
  if (results.some(r => r.status === 'rejected')) {
    throw new Error(stage + ' · ' + results.map((r, i) => (i ? 'B ' : 'A ') +
      (r.status === 'fulfilled' ? 'confirmed' : 'unconfirmed — ' + humanError(r.reason))).join(' · '));
  }
  return results.map(r => (r as PromiseFulfilledResult<T>).value);
}

export async function startPair(api: RunnerClient, pair: Session[], objective: string, checks: string[]) {
  if (pair.length !== 2 || pair[0].collectionId === pair[1].collectionId || !objective.trim() || !checks.length)
    throw new Error('Choose two workspaces and enter the goal and checks.');
  const verify = async (s: Session) => {
    const { session } = await api.getSession({ sessionId: s.id }, { timeoutMs: 8000 });
    if (!session || session.collectionId !== s.collectionId || !available(session)) throw new Error('Conversation is unavailable or busy.');
    return readOutcome(api, s.id);
  };
  const before = await both(pair, verify, 'Readiness');
  if (before.some(Boolean)) throw new Error('A conversation already has a spec.');
  const acceptanceCriteria = checks.map((expected, i) => ({ id: 'check-' + (i + 1), expected, required: true }));
  const content = JSON.stringify({ schema: 'spec.v2', problem: objective, requirements: [], acceptanceCriteria });
  const opts = { timeoutMs: 15000 };
  const docs = await both(pair, s => api.putArtifact({ collectionId: s.collectionId, title: 'Comparison · ' + objective.slice(0, 72),
    kind: 'spec', format: 'json', content }, opts), 'Save specs');
  const bindings = await both(pair, async s => {
    const doc = docs[pair.indexOf(s)];
    if (await verify(s)) throw new Error('A spec was added while preparing.');
    return api.bindDelivery({ sessionId: s.id, artifactId: doc.id, version: doc.contentVersion }, opts);
  }, 'Bind specs');
  const digest = bindings[0].digest;
  if (!digest || digest !== bindings[1].digest) throw new Error('The saved specs differ.');
  const after = await both(pair, verify, 'Check bindings');
  if (after.some(o => o?.contract?.digest !== digest)) throw new Error('A spec changed before launch.');
  const text = [objective, '', 'Implement independently in this workspace. Do not publish or merge.',
    'Verify each acceptance criterion using lazybox run --check <id> -- <command> on the final files.',
    ...acceptanceCriteria.map(c => c.id + ' — ' + c.expected)].join('\n');
  await both(pair, async s => {
    const receipt = await api.apply({ sessionId: s.id, operationId: crypto.randomUUID(),
      operation: { case: 'message', value: { text } } }, { timeoutMs: 30000 });
    if (receipt.error || receipt.delivery === 'failed') throw new Error(receipt.error || 'Message delivery failed.');
  }, 'Send briefs');
}

// Workspace files and comments span conversations. Keep these supplemental
// reads separate from evidence bound to a specific candidate and spec.
export async function comparisonSnapshot(api: RunnerClient, session: Session, signal: AbortSignal) {
  const options = { signal, timeoutMs: 10000 };
  const collectionId = session.collectionId;
  const [changes, review, usage] = await Promise.allSettled([
    api.listWorkspaceChanges({ collectionId }, options),
    api.listReviewComments({ collectionId }, options),
    api.getTelemetry(session.conversationId ? { conversation: session.conversationId } : { execution: session.id }, options),
  ]);
  const repos = changes.status === 'fulfilled' ? changes.value.repositories : [];
  const paths = new Set(repos.flatMap(repo => [...repo.files, ...repo.committed].map(file => [repo.member, file.path].filter(Boolean).join('/'))));
  const incomplete = repos.some(repo => repo.error || repo.committedError || repo.truncated || repo.committedTruncated);
  const comments = review.status === 'fulfilled' ? review.value.comments.filter(c => c.disposition === 'open' || c.disposition === 'sent') : undefined;
  const groups = usage.status === 'fulfilled' ? usage.value.groups : [];
  const cost = usageBreakdown(groups);
  const partial = cost.incomplete || cost.unpriced.length || groups.some(g => g.nanos === undefined);
  const root = session.agents.find(agent => agent.id === 'root');
  const start = Number(root?.turnStartedAtUnixMillis), end = Number(root?.turnEndedAtUnixMillis);
  return {
    files: repos.length ? [...paths].sort() : undefined, incomplete, comments: comments?.length,
    cost: cost.nanos === undefined ? 'Unknown' : dollars(cost.nanos) + (partial ? ' (partial)' : ''),
    duration: start && end >= start ? durationLabel(end - start) : 'Unknown',
    scope: session.conversationId ? 'Conversation' : 'Execution',
  };
}
