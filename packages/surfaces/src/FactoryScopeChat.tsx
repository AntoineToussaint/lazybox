import { useState } from 'react';
import type { ViewStateStore } from '@lazybox/platform';
import type { RepositoryCatalogEntry } from '@lazybox/protocol';
import { ChatPanel } from './AgentWindow';
import { scopeRecommendations } from './factory-model';
import { useRunner } from './RunnerContext';
import { useTranscript } from './useTranscript';

type Choice = Pick<RepositoryCatalogEntry, 'identity' | 'name'>;

export function FactoryScopeChat({ sessionId, choices, entries, viewState, onFinish }: {
  sessionId: string;
  choices: Choice[];
  entries: Choice[];
  viewState?: ViewStateStore;
  onFinish(repositories: string[]): void;
}) {
  const { api, info } = useRunner();
  // Subscribe to the same reader as the chat. Only assistant replies can
  // propose choices, and only a click can put one in the project draft.
  const { messages, turnRunning } = useTranscript(api, sessionId, !!info);
  const last = messages.findLast(m => m.type === 'message_delta' || m.type === 'operation_accepted');
  const candidates = !turnRunning && last?.type === 'message_delta'
    ? scopeRecommendations(last.text, choices, entries) : [];
  const [picked, setPicked] = useState<Choice[]>([]);
  const selected = picked.filter(p => entries.some(e => e.identity === p.identity && e.name === p.name));
  const options = [...selected, ...candidates.filter(c => !selected.includes(c))];
  return <section className="factory-scope-chat" aria-label="Repository chat">
    <header>
      <strong>Choose repositories</strong>
      <span>Read-only advice · Leaving ends this chat. No project has started.</span>
    </header>
    {choices.length < entries.length && <p>Only part of the catalog fits in chat. Search all repositories in the picker.</p>}
    <ChatPanel purpose="planning" initialSessionId={sessionId} embedded showCommands={false}
      allowStart={false} viewState={viewState} onSessionChange={id => { if (!id) onFinish([]); }} />
    <footer>
      {!options.length && last?.type === 'message_delta' && !turnRunning &&
        <span>Reply with more detail or search the full catalog in the picker.</span>}
      {options.map(choice => <label key={choice.identity}>
        <input type="checkbox" checked={selected.includes(choice)}
          onChange={e => setPicked(e.target.checked ? [...selected, choice] : selected.filter(s => s !== choice))} />
        {choice.name} · {choice.identity}
      </label>)}
      <div>
        <button type="button" onClick={() => onFinish([])}>{options.length ? 'None of these' : 'Use repository picker'}</button>
        <button type="button" className="primary" disabled={!selected.length}
          onClick={() => onFinish(selected.map(s => s.identity))}>Review selection</button>
      </div>
    </footer>
  </section>;
}
