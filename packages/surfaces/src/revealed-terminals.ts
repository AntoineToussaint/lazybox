import { useSyncExternalStore } from 'react';

/**
 * A terminal running an extension's command (`TerminalStatus.run`) is shown in
 * that extension's panel. The Terminal panel lists it only once the person asks
 * for it there, in this window, so one starting, here or in another window,
 * never changes what they are looking at.
 */
const revealed = new Set<string>();
const listeners = new Set<() => void>();
const emit = () => { for (const listener of listeners) listener(); };

export const listedInTerminalPanel = (terminal: { id: string; run: string }) => !terminal.run || revealed.has(terminal.id);
export function revealTerminal(id: string) { if (!revealed.has(id)) { revealed.add(id); emit(); } }
export function concealTerminal(id: string) { if (revealed.delete(id)) emit(); }
/** A Terminal panel closed or went to another workspace: the runs it showed are their own panels' again. */
export function concealAll(terminals: readonly { id: string; run: string }[]) { for (const terminal of terminals) if (terminal.run) concealTerminal(terminal.id); }
export function useRevealed(id: string): boolean {
  return useSyncExternalStore(listener => { listeners.add(listener); return () => { listeners.delete(listener); }; }, () => revealed.has(id));
}
