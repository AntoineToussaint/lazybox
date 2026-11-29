import { useEffect, useSyncExternalStore } from 'react';
import { Code, ConnectError, type RunnerClient } from '@lazybox/client-core';
import type { TerminalStatus } from '@lazybox/protocol';
import { panelRun, runOutcome } from './extension-run-model';
import { showToast } from './toasts';

/**
 * The commands Lazybox runs for an extension's panel when the person asks
 * (EXTENSIONS.md, "How an extension's command runs"). The Runner owns them:
 * this window names one, and reads its state from the Runner's terminals, so
 * every window agrees and a reload, a closed panel or another workspace never
 * loses one. Starting one never opens, focuses or rearranges another panel.
 */
export type ExtensionRunState = 'starting' | 'running' | 'stopping' | 'done' | 'failed' | 'stopped';
export type ExtensionRun = {
  id: string;
  title: string;
  interactive: boolean;
  state: ExtensionRunState;
  terminal?: TerminalStatus;
  startedAt: number;
  /** When this window saw it end; unknown for one that had ended before. */
  endedAt?: number;
  problem?: string;
};
/** `run` is the Runner's name for it, "<panel>/<command>". */
export type ExtensionCommand = { run: string; title: string; interactive: boolean };

export const runActive = (run?: ExtensionRun) => !!run && ['starting', 'running', 'stopping'].includes(run.state);

/** One panel's runs on one Runner. */
type Entry = { panel: string; api: RunnerClient; commands: readonly ExtensionCommand[]; run?: ExtensionRun; viewers: number; timer?: ReturnType<typeof setTimeout>; reading?: Promise<void>; /** Changes with every action here: a list asked for before one says nothing about after it. */ version: number; /** Started here, so this window says when it ends. */ mine?: string;
  /** The run the Runner last listed, and the one listed when a start here was asked for. */ latest?: string; before?: string;
  /** A start here that has no answer yet: the next new run of this name is it. */ awaiting?: string };
const entries = new Map<string, Entry>();
const listeners = new Set<() => void>();
const put = (entry: Entry, run?: ExtensionRun) => { entry.run = run; for (const listener of listeners) listener(); };
class UserError extends Error {}
const reason = (error: unknown) => error instanceof UserError ? error.message : ConnectError.from(error).rawMessage;

function apply(entry: Entry, terminals: readonly TerminalStatus[]) {
  const previous = entry.run, terminal = panelRun(terminals, entry.panel);
  entry.latest = terminal?.id;
  if (previous?.state === 'starting' || previous?.state === 'stopping') return;
  // A failed start, or a stop here, is not hidden by the run that came before it.
  if (previous && !previous.terminal && terminal && terminal.id === entry.before) return;
  if (terminal && entry.awaiting === terminal.run && terminal.id !== entry.before) { entry.mine = terminal.id; entry.awaiting = undefined; }
  if (!terminal) {
    // Gone: stopped or dismissed in another window. What has no terminal (a failed start, a stop here) stays until dismissed.
    if (previous?.terminal) put(entry, runActive(previous) ? { ...previous, state: 'stopped', endedAt: Date.now(), terminal: undefined } : undefined);
    return;
  }
  const same = previous?.id === terminal.id ? previous : undefined, outcome = runOutcome(terminal);
  if (same && !runActive(same)) return;
  const command = entry.commands.find(value => value.run === terminal.run);
  put(entry, {
    id: terminal.id, title: terminal.title, interactive: !!command?.interactive, terminal: same?.terminal || terminal, startedAt: Number(terminal.createdAtUnixMillis),
    state: outcome?.state || 'running', problem: outcome?.problem, endedAt: outcome && same ? Date.now() : undefined,
  });
  if (outcome && entry.mine === terminal.id) {
    entry.mine = undefined;
    showToast({ id: `extension-run:${terminal.id}`, tone: outcome.state === 'done' ? 'info' : 'failed', title: `${terminal.title}: ${outcome.state === 'done' ? 'finished' : 'failed'}`, body: outcome.problem, timeout: 8000 });
  }
}

/** Reads the runs now, then again while one is active or a panel shows them. */
function read(entry: Entry): Promise<void> {
  clearTimeout(entry.timer);
  return entry.reading ||= (async () => {
    const version = entry.version;
    // The Runner may be restarting: its terminals outlive it, so ask again.
    const listed = await entry.api.listTerminals({}, { timeoutMs: 8000 }).catch(() => undefined);
    entry.reading = undefined;
    if (listed && version === entry.version) apply(entry, listed.terminals);
    clearTimeout(entry.timer);
    if (runActive(entry.run) || entry.viewers) entry.timer = setTimeout(() => void read(entry), runActive(entry.run) ? 1000 : 4000);
  })();
}

/** The run of `panel` on this Runner, whichever window started it. */
export function useExtensionRun(owner: string, api: RunnerClient, panel: string, commands: readonly ExtensionCommand[]): ExtensionRun | undefined {
  useEffect(() => {
    if (!panel) return;
    const entry = entries.get(owner) || { panel, api, commands, viewers: 0, version: 0 };
    entries.set(owner, entry);
    entry.api = api; entry.viewers++;
    void read(entry);
    return () => { entry.viewers--; };
  }, [owner, api, panel, commands]);
  return useSyncExternalStore(listener => { listeners.add(listener); return () => { listeners.delete(listener); }; }, () => entries.get(owner)?.run);
}

/** Starts a command. A failure to start is the run's own, shown in its panel. */
export async function startExtensionRun(owner: string, workspaceId: string, command: ExtensionCommand) {
  const entry = entries.get(owner);
  if (!entry || runActive(entry.run)) return;
  const id = crypto.randomUUID();
  entry.version++;
  entry.before = entry.run?.terminal?.id || entry.latest;
  entry.awaiting = undefined;
  put(entry, { id, title: command.title, interactive: command.interactive, state: 'starting', startedAt: Date.now() });
  try {
    if (!workspaceId) throw new UserError('Create a workspace first: the command belongs to one.');
    const terminal = await entry.api.openTerminal({ collectionId: workspaceId, run: command.run, cols: 100, rows: 30, requestKey: id }, { timeoutMs: 45_000 }); // longer than the Runner takes to give up (20 s), and a wait for its lock
    if (terminal.run !== command.run) {
      // A Runner from before extension commands opened a shell instead.
      await entry.api.closeTerminal({ terminalId: terminal.id }).catch(() => {});
      throw new UserError('Update this Runner to run commands from an extension.');
    }
    entry.mine = terminal.id;
    entry.version++;
    put(entry, { id: terminal.id, title: terminal.title, interactive: command.interactive, state: 'running', terminal, startedAt: Number(terminal.createdAtUnixMillis) });
  } catch (error) {
    entry.version++;
    // No answer is not a refusal: it may still start, and this window still says how it ends.
    if ([Code.DeadlineExceeded, Code.Unavailable, Code.Canceled, Code.Unknown].includes(ConnectError.from(error).code) && !(error instanceof UserError)) entry.awaiting = command.run;
    put(entry, { ...entry.run!, state: 'failed', problem: reason(error), endedAt: Date.now() });
  }
  void read(entry);
}

/** Hangs up the run's program. Throws when the Runner could not: it goes on. */
export async function stopExtensionRun(owner: string) {
  const entry = entries.get(owner), run = entry?.run;
  if (!entry || !run?.terminal || run.state !== 'running') return;
  entry.version++;
  put(entry, { ...run, state: 'stopping' });
  try {
    await entry.api.closeTerminal({ terminalId: run.terminal.id });
    entry.mine = undefined;
    entry.version++;
    put(entry, { ...run, state: 'stopped', endedAt: Date.now(), terminal: undefined });
  } catch (error) {
    entry.version++;
    put(entry, run);
    throw error;
  } finally { void read(entry); }
}

/** Clears a run that ended, and its terminal, in every window. */
export async function dismissExtensionRun(owner: string) {
  const entry = entries.get(owner), run = entry?.run;
  if (!entry || !run || runActive(run)) return;
  entry.version++;
  put(entry);
  if (run.terminal) await entry.api.closeTerminal({ terminalId: run.terminal.id }).catch(() => { /* already gone, or shown again by the next read */ });
  entry.version++;
  void read(entry);
}
