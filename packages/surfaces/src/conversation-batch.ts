import type { RunnerClient } from '@lazybox/client-core';
import type { Session, Snippet } from '@lazybox/protocol';
import { COMMAND_NAME, everyLazyboxCommand, findCommand, parseSlash, snippetCommands } from './slash-commands';

export function selectionRange(order: string[], anchor: string, end: string) {
  const a = order.indexOf(anchor), b = order.indexOf(end);
  if (b < 0) return [];
  return a < 0 ? [end] : order.slice(Math.min(a, b), Math.max(a, b) + 1);
}

type Plan = { kind: 'message' | 'provider' | 'snippet'; text: string } |
  { kind: 'stop' | 'compact' } | { kind: 'invalid'; reason: string };

/** Only commands with per-session semantics can run away from the active composer. */
export function batchPlan(input: string, snippets: readonly Snippet[], sessions: readonly Session[]): Plan {
  const text = input.trim();
  const slash = parseSlash(text);
  if (!slash || !COMMAND_NAME.test(slash.name)) return { kind: 'message', text };
  const name = slash.name.toLowerCase();
  const command = findCommand(everyLazyboxCommand(), name);
  if (command) {
    if (command.name === 'stop' && !slash.args.trim()) return { kind: 'stop' };
    if (command.name === 'compact' && !slash.args.trim()) {
      if (sessions.every(s => ['claude', 'codex'].includes(s.provider))) return { kind: 'compact' };
      return { kind: 'invalid', reason: 'Select only Claude or Codex conversations to compact.' };
    }
    return { kind: 'invalid', reason: 'Use this command in an individual conversation.' };
  }
  const snippet = findCommand(snippetCommands(snippets), name);
  if (snippet?.body) return slash.args.trim() ? { kind: 'invalid', reason: 'Choose a snippet without arguments.' } : { kind: 'snippet', text: snippet.body };
  if (name.startsWith('snippet:') || name.startsWith('lazybox:')) return { kind: 'invalid', reason: 'Unknown saved or local command.' };
  return { kind: 'provider', text: name.startsWith('agent:') ? '/' + text.slice(7) : text };
}

export function batchOperation(plan: Exclude<Plan, { kind: 'invalid' }>, session: Session): Parameters<RunnerClient['apply']>[0]['operation'] {
  if (plan.kind === 'stop') return { case: 'interrupt', value: {} } as const;
  if (plan.kind === 'compact' && session.provider === 'codex') return { case: 'compactContext', value: {} } as const;
  return { case: 'message' as const, value: { text: 'text' in plan ? plan.text : '/compact', attachments: [] } };
}
