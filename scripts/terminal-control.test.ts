import test from 'node:test';
import assert from 'node:assert/strict';
import type { TerminalStatus } from '@lazybox/protocol';
import { controlAnswered, keyboardControlOf, listAskedAt } from '../packages/surfaces/src/terminal-control';

const listed = (id: string, keyboardControl: string, at: number) => {
  const terminal = { id, keyboardControl } as TerminalStatus;
  listAskedAt([terminal], at);
  return terminal;
};

test('the answer wins over a list asked for before it, however late that list is drawn', () => {
  const before = listed('race', 'agent', 10);
  assert.equal(keyboardControlOf(before), 'agent');
  controlAnswered('race', 'person', 20);
  // The same list, handled before the answer and drawn after it.
  assert.equal(keyboardControlOf(before), 'person');
  // One asked for while the request was under way, and one at the same moment.
  assert.equal(keyboardControlOf(listed('race', 'agent', 15)), 'person');
  assert.equal(keyboardControlOf(listed('race', 'agent', 20)), 'person');
});

test('a list asked for after the answer wins, as when another window took control', () => {
  controlAnswered('newer', 'person', 20);
  assert.equal(keyboardControlOf(listed('newer', 'agent', 21)), 'agent');
  controlAnswered('newer', 'agent', 30);
  assert.equal(keyboardControlOf(listed('newer', 'person', 25)), 'agent');
});

test('an answer is for its own terminal, and one that came in no list is used as it is', () => {
  controlAnswered('mine', 'person', 20);
  assert.equal(keyboardControlOf(listed('other', 'agent', 10)), 'agent');
  assert.equal(keyboardControlOf({ id: 'mine', keyboardControl: 'private' }), 'private');
});
