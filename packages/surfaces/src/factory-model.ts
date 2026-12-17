import type { PlannedMission } from '@lazybox/protocol';
import type { MissionPlanDocument } from './mission-plan';

function readPlan(content?: string): MissionPlanDocument | undefined {
  if (!content) return;
  try {
    const plan = JSON.parse(content);
    if (plan?.schema === 'mission-plan.v1' && Array.isArray(plan.tasks) && Array.isArray(plan.doneWhen)) return plan;
  } catch {
    // A missing or unreadable pin must never fall back to a different revision.
  }
}

export function factoryProgress(m: PlannedMission) {
  const approved = readPlan(m.approvedPlan?.content);
  const proposed = readPlan(m.proposedPlan?.content);
  const attempts = new Map(m.attempts.map(a => [a.taskId, a]));
  const tasks = approved ? [
    ...approved.tasks,
    ...m.repairs.map(r => ({
      id: r.id, brief: r.brief, title: 'Repair ' + r.criterion, members: [r.member],
      dependsOn: r.dependsOn, doneWhen: [{ id: r.id, text: 'Accept corrected output', signoff: 'coordinator' }],
    })),
  ] : [];
  const titles = new Map(tasks.map(t => [t.id, t.title]));
  const rows = tasks.map(t => {
    const attempt = attempts.get(t.id);
    const inputs = (t.dependsOn || []).map(id => ({
      id, title: titles.get(id) || id, accepted: attempts.get(id)?.status === 'done',
    }));
    const waiting = inputs.filter(input => !input.accepted);
    const state = attempt?.status === 'done' ? 'Output accepted'
      : attempt?.status === 'reported' ? 'Review output'
      : waiting.length ? 'Waiting for ' + waiting.map(i => i.title).join(', ')
      : attempt?.status || 'Planned';
    return { ...t, inputs, waiting, attempt, state };
  });
  const count = rows.filter(t => t.attempt?.status === 'done').length;
  const review = rows.find(t => t.attempt?.status === 'reported');
  const active = rows.find(t => ['starting', 'running', 'retaining'].includes(t.attempt?.status || ''));
  const next = rows.find(t => !t.waiting.length && t.attempt?.status !== 'done');
  const status = m.status === 'accepted' ? 'Delivery accepted'
    : m.status === 'cancelled' ? 'Cancelled'
    : m.held ? 'On hold'
    : (m.approvedPlan && !approved) || (m.proposedPlan && !proposed) ? 'Plan unavailable'
    : m.proposedPlan ? 'Plan awaiting approval'
    : !approved ? 'Planning'
    : review ? 'Review output · ' + review.title
    : active ? 'In progress · ' + active.title
    : m.candidate?.status === 'repair-required' ? 'Repair required'
    : next ? 'Next · ' + next.title
    : rows.length && count === rows.length ? 'Delivery pending'
    : 'Waiting for inputs';
  return { approved, proposed, rows, count, status };
}

export function handoffDraft(task: ReturnType<typeof factoryProgress>['rows'][number], revision: number) {
  return [
    'Plan v' + revision + ' · ' + task.title + ' (' + task.id + ')',
    task.brief,
    ...task.inputs.map(i => 'Input · ' + i.title + ' (' + i.id + ') · ' + (i.accepted ? 'accepted' : 'pending')),
    ...task.doneWhen.map(c => 'Done when · ' + c.text),
    'Reply on the Board with evidence for each criterion, remaining blockers and who needs to act next.',
  ].join('\n');
}
