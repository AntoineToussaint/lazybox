import type { DeliveryOutcome, ItemLink, Session } from '@lazybox/protocol';
import { sessionWork, commandSummary, workLabel } from './agent-status';
import { requestSummary } from './attention';
import { headline, summary } from './delivery-model';
import { pullStatus, statusLabel } from './pull-requests-model';

type Task = { id?: string; owner?: string; dependsOn?: string[]; blockedBy?: string; evidence?: string; head?: string; text: string; status: 'done' | 'todo' };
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
  plan?: readonly Step[];
  commands?: number; queuedCommands?: number; background?: number; stale: boolean; unavailable: boolean;
};

// Only explicit merge goals require a merge. Opening a PR alone never expands
// the person's request. An unrelated workspace or a matching number in a
// different repository cannot satisfy a step.
export function completion({ session, tasks, plan, links, trackingError, delivery, running, commands, queuedCommands = 0, background, stale, unavailable }: Work) {
  const pulls = links.filter(link => link.collectionId === session.collectionId && link.item?.pullRequest && link.item.ref?.provider === 'github');
  const steps: Step[] = (tasks || []).map(({text, status, owner, blockedBy, evidence, head}) => {
    const match = /^(Merge|Checks pass on) ([\w.-]+\/[\w.-]+#\d+)$/i.exec(text.trim());
    if (!match || owner === 'you') return {
      text, done: status === 'done', person: owner === 'you' || /^You:/i.test(text.trim()),
      pending: status !== 'done' && !!blockedBy, detail: status === 'done' && evidence ? 'Reported · ' + evidence : blockedBy,
    };
    const link = pulls.find(p => p.role !== 'mentions' && p.item?.ref?.key.toLowerCase() === match[2].toLowerCase());
    if (!link || trackingError) return { text, done: false, unknown: true, detail: 'PR status unavailable' };
    if (head && link.item?.pullRequest?.headSha?.toLowerCase() !== head.toLowerCase()) {
      return {text, done:false, unknown:true, detail:'The tracked PR changed revision'};
    }
    const follow = session.followThrough;
    const list = session.checklistProgress;
    const verified = !follow?.state && !follow?.enabled || (list && follow.artifactId === list.artifactId &&
      follow.version === list.version && follow.verifiedRows.includes(text.trim()));
    const revision = {text, done:false, unknown:true, detail:follow?.state === 'paused' ? 'PR revision not rechecked while paused' : 'Waiting for current PR revision'};
    const state = pullStatus(link);
    // A merged PR can still have pending or failed checks. Use the evidence
    // named by the step, independent of the overall pull request badge.
    if (match[1].toLowerCase() !== 'merge') {
      switch (link.item?.pullRequest?.checks) {
        case 'success': return verified ? {text, done: true, detail: 'Checks passed'} : revision;
        case 'failure': return {text, done: false, blocked: true, detail: 'Checks failed'};
        case 'pending': return {text, done: false, pending: true, detail: 'Checks running'};
        case 'incomplete': return {text, done: false, unknown: true, detail: 'Check results incomplete'};
        default: return {text, done: false, unknown: true, detail: 'No checks reported'};
      }
    }
    const done = state === 'merged';
    if (done && !verified) return revision;
    return { text, done, detail: statusLabel[state],
      blocked: !done && ['closed', 'conflicts', 'checks-failed', 'changes-requested'].includes(state) };
  });
  // Resolve prerequisites in any row order, using the verified PR result
  // above instead of the checkbox in the artifact.
  if (tasks?.some(task => task.dependsOn?.length)) {
    const ids = new Map(tasks.map((task,index) => [task.id, index]));
    const visited = new Set<number>();
    const resolve = (index: number): boolean => {
      const step = steps[index];
      if (visited.has(index)) return step.done;
      visited.add(index);
      const dependency = tasks[index].dependsOn?.find(id => {
        const before = ids.get(id);
        return before === undefined || !resolve(before);
      });
      if (dependency) {
        const before = ids.get(dependency);
        steps[index] = {text:step.text, done:false, pending:true, detail:'After ' + (before === undefined ? dependency : tasks[before].text)};
      }
      return steps[index].done;
    };
    tasks.forEach((_,index) => resolve(index));
  }
  if (!tasks) {
    if (plan) steps.push(...plan);
    for (const link of pulls) {
      if (link.role === 'mentions' || link.role === 'origin') continue;
      if (link.sessionId !== session.id && !(session.conversationId && link.conversationId === session.conversationId)) continue;
      const state = pullStatus(link);
      steps.push({ text: link.item?.ref?.key || 'Pull request', detail: trackingError ? 'Status unavailable' : statusLabel[state],
        done: !trackingError && state === 'merged', blocked: !trackingError && ['checks-failed','changes-requested','conflicts','closed'].includes(state) });
    }
  }
  if (delivery) {
    const c = headline(delivery);
    steps.push({ text: 'Verify delivery', detail: summary(delivery), done: !!c?.current && c.verdict === 'passed' && delivery.decision !== 'rejected',
      blocked: delivery.decision === 'rejected' || c?.verdict === 'failed' || c?.verdict === 'blocked' });
  }
  const pending = session.pending[0];
  const failed = session.status === 'failed' || !!session.fault || session.recoveryRequired;

  const remaining = steps.filter(s => !s.done);
  const person = remaining.find(s => s.person);
  const blocker = remaining.find(s => s.blocked);
  const next = remaining[0];
  const work = sessionWork(session);
  const canContinue = work === 'idle' && !!tasks && !unavailable && !stale && !failed && !pending &&
    !['waiting_input','waiting_approval'].includes(session.status) && !running && !session.queuedMessages.length &&
    !background && commands === 0 && delivery !== undefined &&
    remaining.some(step => !step.person && !step.pending && !step.unknown && !step.blocked);
  const state = (label: string, hint: string, tone = 'open') => ({label, hint, tone, steps, canContinue, count: steps.length - remaining.length});
  if (unavailable) return state('Unconfirmed', 'Waiting for current status');
  if (pending || ['waiting_input','waiting_approval'].includes(session.status)) return state('Needs you', pending ? requestSummary(pending) : 'Reply to the agent', 'attention');
  if (work === 'unknown') return state('Unconfirmed', 'Agent status unknown');
  if (failed || blocker) return state('Blocked', blocker ? blocker.detail + ' · ' + blocker.text : 'Agent stopped unexpectedly', 'attention');
  if (person) return state('Needs you', person.text.replace(/^You:\s*/i, ''), 'attention');
  if (running || work === 'working') return state('Working', next?.text || (tasks || delivery ? 'Finishing the current request' : 'No checklist yet'));
  if (commands) return state(commands === queuedCommands ? 'Queued' : 'Waiting', workLabel(session) || commandSummary(commands - queuedCommands, queuedCommands));
  if (work === 'queued' || work === 'waiting') return state(work === 'queued' ? 'Queued' : 'Waiting', workLabel(session));
  if (background) return state('Waiting', 'Background work still running');
  if (next?.unknown || next?.pending) return state(next.unknown ? 'Unconfirmed' : 'Waiting', next.detail + ' · ' + next.text);
  // A provider plan describes activity. Neither that plan nor a tracked
  // PR establishes the outcomes the person actually requested.
  if (!tasks && !delivery) {
    const merged = steps.filter(s => s.detail === 'Merged').length;
    if (next) return state('Unconfirmed', next.detail ? next.detail + ' · ' + next.text : next.text);
    if (merged) return state('Unconfirmed', merged + ' merged · No checklist yet');
    return state('Unconfirmed', plan?.length ? 'Plan finished · Outcome unverified' : 'No checklist yet');
  }
  if (next) return state('Not done', next.detail ? next.detail + ' · ' + next.text : next.text);
  // Freshness affects the verdict, never the published checklist's row count.
  if (stale) return state('Unconfirmed', 'Checklist predates the latest request');
  if (commands === undefined || delivery === undefined) return state('Unconfirmed', 'Checking background work and delivery');
  return state('Done', steps.find(s => s.detail === 'Merged')?.text.replace(/^Merge /i, 'Merged ') || 'All steps complete', 'done');
}
