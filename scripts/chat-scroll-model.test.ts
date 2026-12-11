import { test } from 'node:test';
import assert from 'node:assert/strict';
import { settleableDebt } from '../packages/surfaces/src/chat-scroll-model.ts';

test('a correction kept in the spacer goes back only as far as the offset can scroll: nothing on screen jumps', () => {
  // Home landed at the very top while the spacer held 45 px: none of it can go, or the text jumps up 45 px.
  assert.equal(settleableDebt(45, 0), 0);
  // Part of the way down: what the offset can give goes, the rest waits for the reader to scroll on.
  assert.equal(settleableDebt(45, 30), 30);
  assert.equal(settleableDebt(45, 30.6), 30);
  // Far enough down: all of it.
  assert.equal(settleableDebt(45, 75), 45);
  // A spacer short of its history grows first and the offset follows down: always whole.
  assert.equal(settleableDebt(-45, 0), -45);
  assert.equal(settleableDebt(0, 120), 0);
});
