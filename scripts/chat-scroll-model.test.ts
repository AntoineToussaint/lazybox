import { test } from 'node:test';
import assert from 'node:assert/strict';
import { holdRangePlan, refineHeightFit, settleableDebt } from '../packages/surfaces/src/chat-scroll-model.ts';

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

test('a held thumb keeps its scroll range when rows are exchanged under it', () => {
  // Rows came out 73 px shorter than assumed: the spacer below grows by as much.
  assert.deepEqual(holdRangePlan(12026, 11953, 0, 4302), { below: 73, above: 0 });
  // Taller by 60 with 100 px of spacer below: it gives the 60.
  assert.deepEqual(holdRangePlan(12000, 12060, 100, 4000), { below: 40, above: 0 });
  // Taller by 600 at the end of the range (nothing below): the spacer above gives it, the offset following.
  assert.deepEqual(holdRangePlan(12000, 12600, 0, 4000), { below: 0, above: 600 });
  // Part from below, the rest from above.
  assert.deepEqual(holdRangePlan(12000, 12600, 250, 4000), { below: 0, above: 350 });
  // Too little above to give it: nothing is taken (the range grows, as before).
  assert.deepEqual(holdRangePlan(12000, 12600, 0, 300), { below: 0, above: 0 });
  // Unchanged: nothing to do.
  assert.deepEqual(holdRangePlan(12000, 12000, 500, 4000), { below: 500, above: 0 });
});

test('one uneven page refines unseen row heights without a sudden range jump', () => {
  // 40 rows mounted at open, then 30 more in the first wheel page.
  const tail = { base: 90, perChar: 0.1, sample: 40 };
  const page = { base: 120, perChar: 0.13, sample: 70 };
  const fit = refineHeightFit(tail, page, false);
  assert.equal(fit.sample, 70);
  for (const length of [0, 100, 1000]) {
    const oldHeight = tail.base + tail.perChar * length;
    const height = fit.base + fit.perChar * length;
    assert.ok(height > oldHeight && height < oldHeight * 1.25, `unstable estimate for ${length} characters: ${height}`);
  }
  // Remeasuring at another width must discard the old estimate entirely.
  assert.deepEqual(refineHeightFit(tail, page, true), page);
});
