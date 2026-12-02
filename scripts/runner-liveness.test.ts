import { test } from 'node:test';
import assert from 'node:assert/strict';
import { Code, ConnectError } from '@lazybox/client-core';
import { afterSnapshotFailure, SNAPSHOT_TIMEOUTS_BEFORE_UNREACHABLE } from '../packages/surfaces/src/runner-liveness.ts';

const late = new ConnectError('the snapshot took too long', Code.DeadlineExceeded);

test('a Runner whose snapshot is late but which answers is slow, never reconnecting, however long it lasts', async () => {
  let timeouts = 0, asked = 0;
  for (let poll = 0; poll < 3 * SNAPSHOT_TIMEOUTS_BEFORE_UNREACHABLE; poll++) {
    const liveness = await afterSnapshotFailure(timeouts, late, async () => { asked++; return {}; });
    assert.deepEqual(liveness, { timeouts: 0, slow: true, unreachable: false, answered: true });
    timeouts = liveness.timeouts;
  }
  assert.equal(asked, 3 * SNAPSHOT_TIMEOUTS_BEFORE_UNREACHABLE, 'asked once per late snapshot');
});

test('an older Runner that does not know the question has still answered', async () => {
  const liveness = await afterSnapshotFailure(2, late, async () => { throw new ConnectError('unknown method', Code.Unimplemented); });
  assert.deepEqual(liveness, { timeouts: 0, slow: true, unreachable: false, answered: true });
});

test('a Runner that answers nothing is unreachable after three late snapshots in a row', async () => {
  let timeouts = 0;
  const silent = async () => { throw new ConnectError('no answer', Code.DeadlineExceeded); };
  for (let poll = 1; poll <= SNAPSHOT_TIMEOUTS_BEFORE_UNREACHABLE; poll++) {
    const liveness = await afterSnapshotFailure(timeouts, late, silent);
    assert.deepEqual(liveness, { timeouts: poll, slow: true, unreachable: poll === SNAPSHOT_TIMEOUTS_BEFORE_UNREACHABLE, answered: false });
    timeouts = liveness.timeouts;
  }
  // The answer may be lost for another reason: that is no answer either.
  const refused = await afterSnapshotFailure(2, late, async () => { throw new ConnectError('connection refused', Code.Unavailable); });
  assert.equal(refused.unreachable, true);
});

test('a refused connection is unreachable at once, and nothing more is asked of it', async () => {
  let asked = false;
  const liveness = await afterSnapshotFailure(0, new ConnectError('connection refused', Code.Unavailable), async () => { asked = true; });
  assert.deepEqual(liveness, { timeouts: 0, slow: false, unreachable: true, answered: false });
  assert.equal(asked, false);
});
