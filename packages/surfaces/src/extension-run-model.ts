import type { TerminalStatus } from '@lazybox/protocol';

/** How a run ended, once it has: its terminal ends with its program. An end that says nothing is never a success. */
export function runOutcome(status: Pick<TerminalStatus, 'done' | 'error' | 'signal' | 'exitCode'>): { state: 'done' | 'failed'; problem?: string } | undefined {
  if (!status.done) return undefined;
  if (status.error) return { state: 'failed', problem: status.error };
  if (status.signal) return { state: 'failed', problem: `Ended by ${status.signal}` };
  if (status.exitCode === undefined) return { state: 'failed', problem: 'It ended without saying how' };
  return status.exitCode === 0 ? { state: 'done' } : { state: 'failed', problem: `Exit code ${status.exitCode}` };
}

/** A panel's run among the Runner's terminals: the one running, or else its latest. */
export function panelRun<T extends { run: string; done: boolean; createdAtUnixMillis: bigint }>(terminals: readonly T[], panel: string): T | undefined {
  return terminals.filter(terminal => terminal.run.startsWith(panel + '/'))
    .sort((a, b) => Number(a.done) - Number(b.done) || Number(b.createdAtUnixMillis - a.createdAtUnixMillis))[0];
}
