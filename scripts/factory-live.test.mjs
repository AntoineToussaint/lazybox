import assert from 'node:assert/strict';
import { test } from 'node:test';
import { validateLivePlan } from './factory-live.mjs';

const check = { member: 'math', argv: ['node', 'verify.mjs'], inputs: ['verify.mjs'], timeout: '10s' };
const plan = {
  schema: 'mission-plan.v1',
  tasks: [
    {
      id: 'add',
      kind: 'code',
      members: ['math'],
      brief: 'Repair addition and include FRICTION.md',
      doneWhen: [{ id: 'commit', signoff: 'coordinator' }],
    },
  ],
  doneWhen: [{ id: 'sum', signoff: 'person', check }],
};

test('accepts independent wording within the live trial contract', () => {
  validateLivePlan(plan, check);
});

test('refuses a changed verifier, extra work, missing feedback or changed approval', () => {
  for (const change of [
    (p) => p.doneWhen[0].check.argv.push('extra'),
    (p) => p.doneWhen[0].check.inputs.pop(),
    (p) => p.tasks.push(p.tasks[0]),
    (p) => p.tasks[0].members.push('other'),
    (p) => (p.tasks[0].brief = 'Repair only'),
    (p) => (p.tasks[0].doneWhen[0].check = check),
    (p) => (p.doneWhen[0].signoff = 'reviewer'),
    (p) => (p.requireMerged = [{ member: 'math' }]),
  ]) {
    const copy = structuredClone(plan);
    change(copy);
    assert.throws(() => validateLivePlan(copy, check), assert.AssertionError);
  }
});
