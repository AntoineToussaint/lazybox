const goal = document.getElementById('goal');
const checks = document.getElementById('checks');
const constraints = document.getElementById('constraints');
const drafts = new Map();
let workspaceId;

function selectWorkspace(workspace) {
  if (!workspaceId) workspaceId = workspace.id;
  if (workspace.id === workspaceId) return;
  drafts.set(workspaceId, { goal: goal.value, checks: checks.value, constraints: constraints.value });
  workspaceId = workspace.id;
  const draft = drafts.get(workspaceId);
  goal.value = draft?.goal ?? '';
  checks.value = draft?.checks ?? '';
  constraints.value = draft?.constraints ?? '';
  document.getElementById('result').textContent = '';
}

function planningRequest() {
  if (!goal.value.trim()) {
    goal.focus();
    throw Error('Enter the outcome to plan.');
  }
  const brief = ['Mission outcome\n' + goal.value.trim()];
  const criteria = checks.value.split('\n').map(line => line.trim()).filter(Boolean);
  if (criteria.length) brief.push('Required acceptance checks\n' + criteria.map(line => '- ' + line).join('\n'));
  if (constraints.value.trim()) brief.push('Dependencies and constraints\n' + constraints.value.trim());

  return `Plan this outcome in the selected workspace. Inspect existing behavior and publish planning artifacts. Leave implementation and worker dispatch pending human approval.

${brief.join('\n\n')}

Trace the current entry point to its owning code, tests and interfaces at the current member commits. Record an observable baseline. Label assumptions and ask about unresolved product decisions.

Publish a delivery-spec (spec.v2) with stable required criterion IDs. Map every requested acceptance check to a criterion. For each proposed behavior describe the actor, input, observable result, relevant failure or compatibility case, and the check that proves it. For work crossing components, include a check of their combined behavior.

Trace the owners, contracts, persistence boundaries and migrations affected. Distinguish generated changes and test churn. Compare with a similar change when available. If a small outcome touches many owners, compare localizing the change, a bounded refactor and deferral before choosing.

Publish a plan artifact with the baseline, alternatives and tasks. For each task name its writable paths, workspace, verification, criterion IDs, effort range, basis and confidence. Identify independent tasks that can proceed together. Record each prerequisite using the predecessor task key and the output the dependent task needs. Surface external blockers separately. Resolve unknowns or dependency cycles before proposing execution. Keep elapsed effort distinct from Mission spend and state what would trigger a new estimate.

When required outcomes, checks and architecture decisions are settled, use the Mission orchestrator's plan-required grant and lazybox mission plan to propose tasks with pinned workspaces, after keys for dependencies, and the exact artifact ID and version as the acceptance contract. If this conversation lacks that grant, leave the artifacts ready and identify the missing grant. Return the artifact IDs and approval state.`;
}

workflow.conversationActions(selectWorkspace, () => [['Plan for approval', planningRequest]], true);
