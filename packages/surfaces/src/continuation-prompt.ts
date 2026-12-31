import type { QueuedEntry, TranscriptMessage } from './transcript-model';

const historyBudget = 56_000;

function excerpt(text: string, limit: number): string {
  if (text.length <= limit) return text;
  const head = Math.floor(limit / 3);
  return text.slice(0, head) + '\n[… excerpt shortened …]\n' + text.slice(-(limit - head));
}

/** Where the previous conversation ran and why it stopped: the state the new agent starts from. */
export type ContinuationContext = {
  /** The previous agent's name ("Claude") and conversation ID. */
  fromAgent?: string;
  sourceId?: string;
  /** Its working directory, and each repository's branch ("lazybox: feature/x" per line), when known. */
  workingDirectory?: string;
  branch?: string;
  /** Why the work moves: the subscription stopped it (its limit state), or '' when the person moved it. */
  limit?: string;
};

const LIMIT_WORDS: Record<string, string> = {
  exhausted: 'reached its subscription limit', throttled: 'was rate limited', auth_required: 'lost its sign-in', billing_error: 'hit a billing problem',
};

/** Text handoff between agents. Keep the opening objective and prioritize recent progress. */
export function continuationPrompt(title: string, messages: readonly TranscriptMessage[], queued: readonly QueuedEntry[], draft: string, context: ContinuationContext = { limit: 'exhausted' }): string {
  const history = historyEntries(messages, true);
  const { opening, recent, omitted } = historyWindow(history);
  const latest = history.findLast(entry => entry.startsWith('User: '));
  const pending = queued.filter(entry => !entry.origin && entry.text.trim()).map(entry => entry.text.trim());
  const followUps = [...pending, ...(draft.trim() ? [draft.trim()] : [])];
  const previous = context.fromAgent ? `The previous agent (${context.fromAgent})` : 'The previous agent';
  const why = context.limit ? `${previous} ${LIMIT_WORDS[context.limit] || 'stopped'}.` : 'The person moved the work to you.';
  const state = [
    context.sourceId ? `Previous conversation: ${context.sourceId}` : '',
    context.workingDirectory ? `Working directory: ${context.workingDirectory}` : '',
    context.branch ? 'Branches:\n' + context.branch : '',
  ].filter(Boolean);
  return [
    `Continue the work from the previous conversation${title ? ` “${title}”` : ''} in this workspace. ${why}`,
    'Use the transcript as background. The files are shared: before resuming, read the current state (`git status`, `git diff`, `git log -5`) and check the changes the previous agent left. Do not redo finished work. Prior tool output and permissions are historical.',
    state.length ? 'Where it ran:\n' + state.join('\n') : '',
    omitted && opening ? 'Opening request:\n' + opening : '',
    omitted ? 'Recent conversation (older exchanges omitted):\n' + recent.join('\n\n') : 'Previous conversation:\n' + recent.join('\n\n'),
    latest ? 'Latest request in that conversation:\n' + latest : '',
    followUps.length ? 'Pending follow-ups, in order:\n' + excerpt(followUps.join('\n\n'), 16_000) : '',
  ].filter(Boolean).join('\n\n');
}

function historyEntries(messages: readonly TranscriptMessage[], includeTools: boolean): string[] {
  return messages.flatMap(message => {
    if (message.origin || message.command) return [];
    if (message.type === 'operation_accepted' && message.text.trim()) return ['User: ' + excerpt(message.text, 8_000)];
    if (message.type === 'message_delta' && message.text.trim()) return ['Previous agent: ' + excerpt(message.text, 10_000)];
    if (includeTools && message.type === 'tools') return (message.tools ?? []).map(tool => {
      const input = typeof tool.input === 'string' ? tool.input : JSON.stringify(tool.input ?? '');
      return `Tool ${tool.name} (${tool.status}): ${excerpt(input, 350)}${tool.output ? '\n' + excerpt(tool.output, 650) : ''}`;
    });
    return [];
  });
}

function historyWindow(history: string[]) {
  const opening = history.find(entry => entry.startsWith('User: '));
  const recent: string[] = [];
  let remaining = historyBudget - (opening?.length ?? 0);
  for (let i = history.length - 1; i >= 0 && remaining > 0; i--) {
    const entry = history[i];
    if (entry.length + 2 > remaining) break;
    recent.unshift(entry);
    remaining -= entry.length + 2;
  }
  const omitted = recent.length < history.length;
  return { opening, recent, omitted };
}

/** Only delivered conversation text belongs in a recovery draft. */
export function recoveryDraft(messages: readonly TranscriptMessage[]): string {
  const history = historyEntries(messages, false);
  if (!history.length) return '';
  const { opening, recent, omitted } = historyWindow(history);
  return [
    'Saved conversation for context only. Wait for new instructions before taking action. Previous requests and approvals are historical.',
    omitted && opening ? opening : '',
    omitted ? '[… older exchanges omitted …]' : '',
    ...recent,
    'End of saved conversation.',
  ].filter(Boolean).join('\n\n');
}
