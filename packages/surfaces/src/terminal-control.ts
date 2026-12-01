import type { TerminalStatus } from '@lazybox/protocol';

/**
 * Who controls each terminal's keyboard, as the Runner last answered this
 * window, and when; and when each list's terminals were asked for. A list asked
 * for before the answer can still say who had it earlier, so the answer wins.
 *
 * Read it when the terminal is drawn, never copied into state: a list handled
 * before the answer can be drawn after it.
 */
const answers = new Map<string, { keyboardControl: string; at: number }>();
const asked = new WeakMap<object, number>();

/** Records when the list these terminals came in was asked for. */
export function listAskedAt(terminals: TerminalStatus[], at: number) {
  for (const terminal of terminals) asked.set(terminal, at);
}

/** Records the Runner's answer to a change of who controls a terminal. */
export function controlAnswered(terminalId: string, keyboardControl: string, at: number) {
  answers.set(terminalId, { keyboardControl, at });
}

/** Who controls the terminal's keyboard, as far as this window knows. */
export function keyboardControlOf(terminal: Pick<TerminalStatus, 'id' | 'keyboardControl'>): string {
  const answer = answers.get(terminal.id), at = asked.get(terminal);
  return answer && at !== undefined && answer.at >= at ? answer.keyboardControl : terminal.keyboardControl;
}
