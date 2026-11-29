import { useEffect, useSyncExternalStore } from 'react';
import { ConnectError, type RunnerClient } from '@lazybox/client-core';
import type { TerminalStatus } from '@lazybox/protocol';
import { runOutcome } from './extension-run-model';
import { openHidden } from './hidden-terminals';
import { reserveShell, whenReady } from './home-shell';
import { showToast } from './toasts';

/**
 * A command Lazybox runs for an extension's panel, when the person asks
 * (EXTENSIONS.md, "How an extension's command runs"). It runs in a terminal
 * of its own that only that panel shows: starting one never opens, focuses or
 * rearranges another panel. Runs are kept here, not in the panel, so one goes
 * on, and is found again, when its panel closes or the workspace changes.
 * An extension's frame has no way to start one.
 */
export type ExtensionRunState = 'starting' | 'running' | 'done' | 'failed' | 'stopped';
export type ExtensionRun = {
  id: string;
  title: string;
  /** The person answers it in its terminal, so its output shows at once. */
  interactive: boolean;
  workspaceId: string;
  state: ExtensionRunState;
  terminal?: TerminalStatus;
  startedAt: number;
  endedAt?: number;
  /** Why it failed. */
  problem?: string;
};
export type ExtensionCommand = { title: string; command: string; interactive: boolean };

export const runActive = (run?: ExtensionRun) => run?.state === 'starting' || run?.state === 'running';

const runs = new Map<string, ExtensionRun>();
/** The window's current client for each owner: a Runner restart makes a new one, and the run outlives it. */
const clients = new Map<string, RunnerClient>();
const listeners = new Set<() => void>();
const put = (owner: string, run?: ExtensionRun) => {
  if (run) runs.set(owner, run); else runs.delete(owner);
  for (const listener of listeners) listener();
};
const change = (owner: string, id: string, next: Partial<ExtensionRun>) => {
  const run = runs.get(owner);
  if (run?.id === id) put(owner, { ...run, ...next });
};
const pause = (ms: number) => new Promise(resolve => setTimeout(resolve, ms));
const reason = (error: unknown) => ConnectError.from(error).rawMessage;

/** The latest run of `owner` (a Runner and an extension). */
export function useExtensionRun(owner: string, api: RunnerClient): ExtensionRun | undefined {
  useEffect(() => { clients.set(owner, api); }, [owner, api]);
  return useSyncExternalStore(listener => { listeners.add(listener); return () => { listeners.delete(listener); }; }, () => runs.get(owner));
}

function finish(owner: string, id: string, outcome: { state: 'done' | 'failed'; problem?: string }) {
  const run = runs.get(owner);
  if (run?.id !== id || !runActive(run)) return;
  change(owner, id, { ...outcome, endedAt: Date.now() });
  showToast({ id: `extension-run:${id}`, tone: outcome.state === 'done' ? 'info' : 'failed',
    title: `${run.title}: ${outcome.state === 'done' ? 'finished' : 'failed'}`, body: outcome.problem, timeout: 8000 });
}

async function watch(owner: string, id: string, workspaceId: string, terminalId: string, commandEnds: bigint) {
  for (;;) {
    await pause(1000);
    if (!runActive(runs.get(owner)) || runs.get(owner)?.id !== id) return;
    // The Runner may be restarting: its terminals outlive it, so keep asking.
    const listed = await clients.get(owner)!.listTerminals({ collectionId: workspaceId }, { timeoutMs: 8000 }).catch(() => undefined);
    if (!listed) continue;
    const status = listed.terminals.find(terminal => terminal.id === terminalId);
    const outcome = status ? runOutcome(status, commandEnds) : { state: 'failed' as const, problem: 'Its terminal was closed' };
    if (outcome) { finish(owner, id, outcome); return; }
  }
}

/** Starts a command; one at a time for each owner. A failure to start is the run's own, shown in its panel. */
export async function startExtensionRun(api: RunnerClient, owner: string, workspaceId: string, command: ExtensionCommand): Promise<void> {
  if (runActive(runs.get(owner))) return;
  await dismissExtensionRun(owner);
  if (runActive(runs.get(owner))) return;
  const id = crypto.randomUUID();
  clients.set(owner, api);
  put(owner, { id, title: command.title, interactive: command.interactive, workspaceId, state: 'starting', startedAt: Date.now() });
  let release = () => {};
  try {
    if (!workspaceId) throw new Error('Create a workspace first: the command runs on its Runner.');
    const terminal = await openHidden(workspaceId, () => api.openTerminal({ collectionId: workspaceId, userHome: true, cols: 100, rows: 30, requestKey: id }, { timeoutMs: 15_000 }));
    release = reserveShell(terminal.id);
    // Stopped while its terminal was opening.
    if (!runActive(runs.get(owner)) || runs.get(owner)?.id !== id) { await api.closeTerminal({ terminalId: terminal.id }); return; }
    change(owner, id, { terminal });
    const ready = await whenReady(api, workspaceId, terminal.id);
    if (!runActive(runs.get(owner)) || runs.get(owner)?.id !== id) return;
    if (!ready || ready.done) throw new Error('The shell closed before it could run the command.');
    // exec: the terminal ends with the program, and its exit code is the program's.
    await api.writeTerminal({ terminalId: terminal.id, data: new TextEncoder().encode(`exec ${command.command}\r`) });
    change(owner, id, { state: 'running' });
    await watch(owner, id, workspaceId, terminal.id, ready.commandEnds);
  } catch (error) { finish(owner, id, { state: 'failed', problem: reason(error) }); }
  finally { release(); }
}

/** Hangs up the run's terminal. Throws when the Runner could not, and the run goes on. */
export async function stopExtensionRun(owner: string) {
  const run = runs.get(owner);
  if (!run || !runActive(run)) return;
  if (run.terminal) await clients.get(owner)!.closeTerminal({ terminalId: run.terminal.id });
  if (runActive(runs.get(owner))) change(owner, run.id, { state: 'stopped', endedAt: Date.now(), terminal: undefined });
}

/** Clears a run that ended, and its terminal. */
export async function dismissExtensionRun(owner: string) {
  const run = runs.get(owner);
  if (!run || runActive(run)) return;
  put(owner);
  if (run.terminal) await clients.get(owner)!.closeTerminal({ terminalId: run.terminal.id }).catch(() => { /* already gone */ });
}
