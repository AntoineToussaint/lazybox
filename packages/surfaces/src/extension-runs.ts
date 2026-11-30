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
  /** A start here that got no answer: until then, a new run of this name is it. */ awaiting?: { run: string; before?: string; until: number } };
const entries = new Map<string, Entry>();
const listeners = new Set<() => void>();
const put = (entry: Entry, run?: ExtensionRun) => { entry.run = run; for (const listener of listeners) listener(); };
class UserError extends Error {}
const reason = (error: unknown) => error instanceof UserError ? error.message : ConnectError.from(error).rawMessage;

function apply(entry: Entry, terminals: readonly TerminalStatus[]) {
  const previous = entry.run, terminal = panelRun(terminals, entry.panel);
  entry.latest = terminal?.id;
  if (previous?.state === 'starting' || previous?.state === 'stopping') return;
  if (terminal && entry.awaiting?.run === terminal.run && entry.awaiting.before !== terminal.id) { entry.mine = terminal.id; entry.awaiting = undefined; }
  // A failed start, or a stop here, is not hidden by the run that ended before it. One still running always shows.
  if (previous && !previous.terminal && terminal?.done && terminal.id === entry.before) return;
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

/** Reads the runs once. What it read before an action here is dropped. */
async function sync(entry: Entry) {
  const version = entry.version;
  // The Runner may be restarting: its terminals outlive it, so a failed read says nothing.
  const listed = await entry.api.listTerminals({}, { timeoutMs: 8000 }).catch(() => undefined);
  if (listed && version === entry.version) apply(entry, listed.terminals);
}

/** Reads the runs now, then again while one is active or awaited, or a panel shows them. */
function read(entry: Entry): Promise<void> {
  clearTimeout(entry.timer);
  return entry.reading ||= (async () => {
    const version = entry.version;
    await sync(entry);
    entry.reading = undefined;
    clearTimeout(entry.timer);
    if (entry.awaiting && Date.now() > entry.awaiting.until) entry.awaiting = undefined;
    const soon = runActive(entry.run) || !!entry.awaiting || version !== entry.version;
    if (soon || entry.viewers) entry.timer = setTimeout(() => void read(entry), soon ? 1000 : 4000);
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
  return useSyncExternalStore(listener => { listeners.add(listener); return () => { listeners.delete(listener); }; }, () => panel ? entries.get(owner)?.run : undefined);
}

/** Starts a command. A failure to start is the run's own, shown in its panel. */
export async function startExtensionRun(owner: string, workspaceId: string, command: ExtensionCommand) {
  const entry = entries.get(owner);
  if (!entry || runActive(entry.run)) return;
  // An earlier start with no answer may be running.
  if (entry.awaiting) { await sync(entry); if (runActive(entry.run)) return; }
  const id = crypto.randomUUID();
  entry.version++;
  entry.before = entry.run?.terminal?.id || entry.latest;
  put(entry, { id, title: command.title, interactive: command.interactive, state: 'starting', startedAt: Date.now() });
  try {
    if (!workspaceId) throw new UserError('Create a workspace first: the command belongs to one.');
    const terminal = await entry.api.openTerminal({ collectionId: workspaceId, run: command.run, cols: 100, rows: 30, requestKey: id }, { timeoutMs: 45_000 }); // longer than the Runner takes to give up (20 s), and a wait for its lock
    if (terminal.run !== command.run) {
      // A Runner from before extension commands opened a shell instead.
      await entry.api.closeTerminal({ terminalId: terminal.id }).catch(() => {});
      throw new UserError('Update this Runner to run commands from an extension.');
    }
    entry.mine = terminal.id; entry.awaiting = undefined;
    entry.version++;
    put(entry, { id: terminal.id, title: terminal.title, interactive: command.interactive, state: 'running', terminal, startedAt: Number(terminal.createdAtUnixMillis) });
  } catch (error) {
    entry.version++;
    // No answer is not a refusal: it may still start, and this window still says how it ends.
    if ([Code.DeadlineExceeded, Code.Unavailable, Code.Canceled, Code.Unknown].includes(ConnectError.from(error).code) && !(error instanceof UserError)) entry.awaiting = { run: command.run, before: entry.before, until: Date.now() + 60_000 };
    put(entry, { ...entry.run!, state: 'failed', problem: reason(error), endedAt: Date.now() });
  }
  void read(entry);
}

/** Interrupts the run's program. Throws when it has not ended: it goes on, and its card says so. One that had ended keeps its own result. */
export async function stopExtensionRun(owner: string) {
  const entry = entries.get(owner), run = entry?.run;
  if (!entry || !run?.terminal || run.state !== 'running') return;
  await sync(entry);
  if (entry.run?.id !== run.id || entry.run.state !== 'running') return;
  entry.version++;
  put(entry, { ...run, state: 'stopping' });
  try {
    await entry.api.closeTerminal({ terminalId: run.terminal.id }, { timeoutMs: 15_000 });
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
  // A failed start also clears the ended run it took the place of. One still running is never closed here.
  const ended = run.terminal?.id || (await entry.api.listTerminals({}, { timeoutMs: 8000 }).catch(() => undefined))?.terminals.find(value => value.id === entry.before && value.run && value.done)?.id;
  if (ended) await entry.api.closeTerminal({ terminalId: ended }).catch(() => { /* already gone, or shown again by the next read */ });
  entry.version++;
  void read(entry);
}
