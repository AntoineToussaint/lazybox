import type { DeliveryOutcome, ItemLink, Session } from '@lazybox/protocol';
import { requestSummary } from './attention';
import { headline, summary } from './delivery-model';
import { pullStatus, statusLabel } from './pull-requests-model';

type Task = { text: string; status: 'done' | 'todo' };
type Step = { text: string; done: boolean; detail?: string; blocked?: boolean; person?: boolean; pending?: boolean; unknown?: boolean };
export function readChecklist(content: string): Task[] {
  const { schema, items } = JSON.parse(content);
  if (schema !== 'todo-list.v1' || !Array.isArray(items) || !items.length ||
    !items.every(item => typeof item?.text === 'string' && item.text.trim() && ['todo', 'done'].includes(item.status))) throw Error('Invalid checklist');
  return items;
}

type Work = {
  session: Session; tasks?: Task[]; delivery?: DeliveryOutcome | null;
  links: readonly ItemLink[]; trackingError: boolean; running: boolean;
  commands?: number; background?: number; stale: boolean; unavailable: boolean;
};

// Only explicit merge goals require a merge. Opening a PR alone never expands
// the person's request. An unrelated workspace or a matching number in a
// different repository cannot satisfy a step.
export function completion({ session, tasks, links, trackingError, delivery, running, commands, background, stale, unavailable }: Work) {
  const pulls = links.filter(link => link.collectionId === session.collectionId && link.item?.pullRequest && link.item.ref?.provider === 'github');
  const steps: Step[] = (tasks || []).map(({text, status}) => {
    const match = /^(Merge|Checks pass on) ([\w.-]+\/[\w.-]+#\d+)$/i.exec(text.trim());
    if (!match) return { text, done: status === 'done', person: /^You:/i.test(text.trim()) };
    const link = pulls.find(p => p.item?.ref?.key.toLowerCase() === match[2].toLowerCase());
    if (!link || trackingError) return { text, done: false, unknown: true, detail: 'PR status unavailable' };
    const state = pullStatus(link);
    // A merged PR can still have pending or failed checks. Use the evidence
    // named by the step, independent of the overall pull request badge.
    if (match[1].toLowerCase() !== 'merge') {
      switch (link.item?.pullRequest?.checks) {
        case 'success': return {text, done: true, detail: 'Checks passed'};
        case 'failure': return {text, done: false, blocked: true, detail: 'Checks failed'};
        case 'pending': return {text, done: false, pending: true, detail: 'Checks running'};
        case 'incomplete': return {text, done: false, unknown: true, detail: 'Check results incomplete'};
        default: return {text, done: false, unknown: true, detail: 'No checks reported'};
      }
    }
    const done = state === 'merged';
    return { text, done, detail: statusLabel[state],
      blocked: !done && ['closed', 'conflicts', 'checks-failed', 'changes-requested'].includes(state) };
  });
  if (!tasks) {
    for (const link of pulls) {
      if (link.sessionId !== session.id && !(session.conversationId && link.conversationId === session.conversationId)) continue;
      const state = pullStatus(link);
      steps.push({ text: link.item?.ref?.key || 'Pull request', detail: trackingError ? 'Status unavailable' : statusLabel[state],
        done: !trackingError && state === 'merged', blocked: !trackingError && ['checks-failed','changes-requested','conflicts','closed'].includes(state) });
    }
    if (!steps.length && !delivery) steps.push({text: 'Finish the agent turn', done: !running && session.agents.some(a => !a.parentId && a.lastTurnStatus === 'completed')});
    if (!delivery) steps.push({text: 'Confirm the requested outcome', done: false, detail: 'No checklist yet'});
  }
  if (delivery) {
    const c = headline(delivery);
    steps.push({ text: 'Verify delivery', detail: summary(delivery), done: !!c?.current && c.verdict === 'passed' && delivery.decision !== 'rejected',
      blocked: delivery.decision === 'rejected' || c?.verdict === 'failed' || c?.verdict === 'blocked' });
  }
  if (stale && (tasks || delivery)) steps.push({text: 'Update the checklist for the latest request', done: false});
  const pending = session.pending[0];
  const failed = session.status === 'failed' || !!session.fault || session.recoveryRequired;

  const remaining = steps.filter(s => !s.done);
  const person = remaining.find(s => s.person);
  const blocker = remaining.find(s => s.blocked);
  const next = remaining[0];
  const canContinue = !!tasks && !unavailable && !stale && !failed && !pending &&
    !['waiting_input','waiting_approval'].includes(session.status) && !running && !session.queuedMessages.length &&
    !background && commands === 0 && delivery !== undefined &&
    remaining.some(step => !step.person && !step.pending && !step.unknown && !step.blocked);
  const state = (label: string, hint: string, tone = 'open') => ({label, hint, tone, steps, canContinue, count: steps.length - remaining.length});
  if (unavailable) return state('Unconfirmed', 'Waiting for current status');
  if (pending || ['waiting_input','waiting_approval'].includes(session.status)) return state('Needs you', pending ? requestSummary(pending) : 'Reply to the agent', 'attention');
  if (failed || blocker) return state('Blocked', blocker ? blocker.detail + ' · ' + blocker.text : 'Agent stopped unexpectedly', 'attention');
  if (person) return state('Needs you', person.text.replace(/^You:\s*/i, ''), 'attention');
  if (background && !running) return state('Waiting', 'Background work still running');
  if (running || session.queuedMessages.length) return state('Working', next?.text || 'Finishing the current request');
  if (commands) return state('Waiting', commands + (commands === 1 ? ' command running' : ' commands running'));
  if (next?.unknown || next?.pending) return state(next.unknown ? 'Unconfirmed' : 'Waiting', next.detail + ' · ' + next.text);
  if (next) {
    const merged = steps.filter(s => s.detail === 'Merged').length;
    if (!tasks && !delivery && merged && remaining.length === 1)
      return state('Unconfirmed', merged + ' merged · confirm remaining work');
    return state(!tasks && !delivery && remaining.length === 1 ? 'Unconfirmed' : 'Not done', next.detail ? next.detail + ' · ' + next.text : next.text);
  }
  if (commands === undefined || delivery === undefined) return state('Unconfirmed', 'Checking background work and delivery');
  return state('Done', steps.find(s => s.detail === 'Merged')?.text.replace(/^Merge /i, 'Merged ') || 'All steps complete', 'done');
}
