import { test } from 'node:test';
import assert from 'node:assert/strict';
import { nextSendDecision } from '../packages/surfaces/src/next-send.ts';

const request = { session: 's1', text: 'one\ntwo' };
const ready = { sending: false, session: 's1', message: 'one\ntwo', uncertainSend: false, canSend: true };

test('a message asked to go after the one being sent waits for it, then goes', () => {
  assert.equal(nextSendDecision(undefined, ready), 'none');
  assert.equal(nextSendDecision(request, { ...ready, sending: true }), 'wait');
  assert.equal(nextSendDecision(request, ready), 'send');
});

test('a request that cannot go yet is kept, never dropped: a passing condition does not leave the message unsent', () => {
  // The send just confirmed, but the conversation is refreshing or an uncertain send settles:
  // the request waits for the next render, when it can go.
  assert.equal(nextSendDecision(request, { ...ready, canSend: false }), 'wait');
  assert.equal(nextSendDecision(request, { ...ready, uncertainSend: true }), 'wait');
});

test('a request that no longer applies is withdrawn: another conversation, or the draft edited', () => {
  assert.equal(nextSendDecision(request, { ...ready, session: 's2' }), 'drop');
  assert.equal(nextSendDecision(request, { ...ready, message: 'one\ntwo, edited' }), 'drop');
});
