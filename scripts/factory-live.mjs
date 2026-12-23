// The operator owns the disposable repository and verification contract.
// The provider supplies the plan, implementation and account of its experience.
import assert from 'node:assert/strict';

export const liveGoal = `Repair signed addition in the math repository. Keep verify.mjs unchanged. This is a local Factory exercise. Do not open PRs, publish externally, create other agents or access unrelated files. Only work in your assigned workspace. The operator manages dispatch and acceptance.
Propose one code task with id add, member math, no dependencies, one coordinator signoff and no task checks. The single delivery criterion sum must have person signoff and this exact check: {"member":"math","argv":["node","verify.mjs"],"inputs":["verify.mjs"],"timeout":"10s"}.
Your worker brief must require a commit changing only add.mjs and a new FRICTION.md describing one concrete obstacle using Lazybox or what went smoothly, and a suggested improvement. Do not include private data. Ask the worker to report its commit via lazybox factory report. As coordinator publish the plan via lazybox factory plan put and stop. Do not implement it yourself.`;

export function validateLivePlan(plan, check) {
  assert.equal(plan.schema, 'mission-plan.v1');
  assert.equal(plan.tasks.length, 1);
  const [task] = plan.tasks;
  assert.equal(task.kind, 'code');
  assert.equal(task.id, 'add');
  assert.deepEqual(task.members, ['math']);
  assert.deepEqual(task.dependsOn ?? [], []);
  assert.match(task.brief, /FRICTION[.]md/);
  assert.equal(task.doneWhen.length, 1);
  assert.equal(task.doneWhen[0].signoff, 'coordinator');
  assert.ok(!task.doneWhen[0].check);
  assert.equal(plan.doneWhen.length, 1);
  const [criterion] = plan.doneWhen;
  assert.equal(criterion.id, 'sum');
  assert.equal(criterion.signoff, 'person');
  assert.deepEqual(criterion.check, check);
  assert.ok(!plan.requireMerged?.length);
}
