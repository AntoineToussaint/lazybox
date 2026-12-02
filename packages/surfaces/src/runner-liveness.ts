import { Code, ConnectError } from '@lazybox/client-core';

/**
 * What a window concludes when its Runner's snapshot (Info) fails.
 *
 * Info reads every conversation the Runner holds, so on a busy machine it can
 * take longer than its limit while the Runner still answers everything else:
 * streams run, the workspace list refreshes. A late snapshot is therefore not
 * an absent Runner. The window asks the Runner one thing it answers without
 * reading anything (Version); an answer means "slow", and the window says so
 * without calling itself disconnected. Only a Runner that answers nothing,
 * three snapshots in a row, or one that refuses the connection, is unreachable.
 */
export type RunnerLiveness = {
  /** Snapshots that timed out in a row with no other answer from the Runner. */
  timeouts: number;
  slow: boolean;
  unreachable: boolean;
  /** The Runner answered after the snapshot timed out: whatever outage was shown is over. */
  answered: boolean;
};

/** Snapshots that may time out in a row, with no other answer, before the Runner counts as unreachable. */
export const SNAPSHOT_TIMEOUTS_BEFORE_UNREACHABLE = 3;

/**
 * `timeouts` is the count so far, `failure` what the snapshot threw, and `ask`
 * the cheap question, asked only after a timeout. A Runner too old to know the
 * question still answers that it does not.
 */
export async function afterSnapshotFailure(timeouts: number, failure: unknown, ask: () => Promise<unknown>): Promise<RunnerLiveness> {
  if (ConnectError.from(failure).code !== Code.DeadlineExceeded) return { timeouts: 0, slow: false, unreachable: true, answered: false };
  const answered = await ask().then(() => true, refusal => ConnectError.from(refusal).code === Code.Unimplemented);
  if (answered) return { timeouts: 0, slow: true, unreachable: false, answered };
  const next = timeouts + 1;
  return { timeouts: next, slow: true, unreachable: next >= SNAPSHOT_TIMEOUTS_BEFORE_UNREACHABLE, answered };
}
