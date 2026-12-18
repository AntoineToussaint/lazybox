// The Runner validates mission-plan.v1 before it becomes a structured artifact.
interface Criterion {
  id: string;
  text: string;
  signoff?: string;
  check?: { member: string; argv: string[]; timeout: string; inputs: string[] };
}

interface Task {
  milestone?: string;
  id: string;
  title: string;
  brief: string;
  kind: string;
  members: string[];
  dependsOn: string[];
  doneWhen: Criterion[];
}

export interface MissionPlanDocument {
  schema: 'mission-plan.v1';
  summary: string;
  requireMerged?: { member: string; releaseTag?: string; environment?: string }[];
  tasks: Task[];
  doneWhen: Criterion[];
  'x-default'?: Record<string, unknown>;
}

function criteriaText(criteria: Criterion[]) {
  return criteria
    .map((c) => {
      const lines = ['- **' + c.id + '** · ' + c.text];
      if (c.check) {
        lines.push(
          '  - Check in ' + c.check.member + ' (' + c.check.timeout + ') · ' + JSON.stringify(c.check.argv),
        );
        lines.push('  - Verifier inputs · ' + c.check.inputs.join(', '));
      }
      if (c.signoff) lines.push('  - Sign-off · ' + c.signoff);
      return lines.join('\n');
    })
    .join('\n');
}

export function missionPlanMarkdown(plan: MissionPlanDocument) {
  // Only validated task IDs enter Mermaid syntax. Author-written titles and briefs
  // belong to the accessible task list below the graph.
  const graph = ['flowchart TD'];
  for (const task of plan.tasks) {
    graph.push('  task_' + task.id + '["' + task.id + '"]');
    for (const dep of task.dependsOn) graph.push('  task_' + dep + ' --> task_' + task.id);
  }
  const parts = [
    plan.summary,
    '## Mission criteria',
    criteriaText(plan.doneWhen),
    ...(plan.requireMerged || []).map(deliveryRequirement),
    '## Dependencies',
    ['```mermaid', ...graph, '```'].join('\n'),
    '## Tasks',
  ];
  for (const task of plan.tasks) {
    parts.push('### ' + task.title, task.id + ' · ' + task.kind, task.brief);
    if (task.milestone) parts.push('Milestone · ' + task.milestone);
    if (task.members.length) parts.push('Members · ' + task.members.join(', '));
    if (task.dependsOn.length) parts.push('Depends on · ' + task.dependsOn.join(', '));
    parts.push(criteriaText(task.doneWhen));
  }
  if (plan['x-default']) parts.push('## Policy metadata', JSON.stringify(plan['x-default'], null, 2));
  return parts.join('\n\n');
}

export function deliveryRequirement(gate: NonNullable<MissionPlanDocument['requireMerged']>[number]) {
  return [gate.member, 'Merge into default branch', gate.releaseTag && 'Release ' + gate.releaseTag,
    gate.environment && 'Deploy to ' + gate.environment].filter(Boolean).join(' · ');
}
