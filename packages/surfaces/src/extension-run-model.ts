import type { TerminalStatus } from '@lazybox/protocol';

/** How the program ended, once it has: its terminal's exit, or the shell's own mark when the program could not start. */
export function runOutcome(status: Pick<TerminalStatus, 'done' | 'error' | 'signal' | 'exitCode' | 'commandEnds' | 'lastCommandStatus'>, commandEnds: bigint): { state: 'done' | 'failed'; problem?: string } | undefined {
  if (status.done) {
    if (status.error) return { state: 'failed', problem: status.error };
    if (status.signal) return { state: 'failed', problem: `Ended by ${status.signal}` };
    if (status.exitCode === undefined) return { state: 'failed', problem: 'It ended without saying how' };
    return status.exitCode === 0 ? { state: 'done' } : { state: 'failed', problem: `Exit code ${status.exitCode}` };
  }
  // Its program replaces the shell (exec). A prompt again means it never started.
  if (status.commandEnds > commandEnds) return { state: 'failed', problem: `It could not start (exit code ${status.lastCommandStatus})` };
  return undefined;
}
