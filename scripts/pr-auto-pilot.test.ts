import assert from 'node:assert/strict';
import test from 'node:test';
import { reviewerNames, validPilotSelection } from '../packages/surfaces/src/pr-auto-pilot.ts';
import { extractDraft } from '../packages/surfaces/src/pull-request-model.ts';

test('gates reviewer-only work and accepts an empty reviewer suggestion', () => {
  assert.equal(validPilotSelection(false, false, []), false);
  assert.equal(validPilotSelection(true, false, ['foo_bar']), false);
  assert.equal(validPilotSelection(false, false, ['org/team_x']), true);
  assert.equal(extractDraft('```lazybox-reviewers\n\n```', 'reviewers'), '');
});

test('normalizes reviewer names', () => assert.deepEqual(reviewerNames('@alice, org/team @alice'), ['alice','org/team']));
