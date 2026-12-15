import { useEffect, useState } from 'react';
import type { DeliveryOutcome, Session } from '@lazybox/protocol';
import { useRunner } from './RunnerContext';
import { useArtifacts } from './useArtifacts';
import { useBackgroundRunning } from './SubagentTray';
import { useTrackedItems } from './useTrackedPulls';
import { completion, readChecklist } from './completion';
import './completion.css';

type Props = {
  session: Session; running: boolean; commands?: number; requestedAt: number;
  disconnected: boolean; delivery?: DeliveryOutcome | null;
};

export function CompletionBar({ session, running, commands, requestedAt, disconnected, delivery }: Props) {
  const { api } = useRunner();
  const background = useBackgroundRunning();
  const tracked = useTrackedItems();
  const { artifacts, loaded, error, reload } = useArtifacts(session.collectionId);
  const list = artifacts.find(a => a.kind === 'todo-list' && a.title === 'Definition of done' &&
    (a.originSessionId === session.id || (session.conversationId && a.originConversationId === session.conversationId)));
  const id = list?.id, version = list?.versions.at(-1)?.number;
  const [record, setRecord] = useState<{id: string; version?: number; items?: ReturnType<typeof readChecklist>}>();
  useEffect(() => {
    if (!id) return;
    const control = new AbortController();
    let retry: ReturnType<typeof setTimeout>;
    async function load(artifactId: string) {
      try {
        const result = await api.getArtifact({ collectionId: session.collectionId, artifactId, version }, { signal: control.signal, timeoutMs: 8000 });
        const items = readChecklist(result.content);
        if (!control.signal.aborted) setRecord({id: artifactId, version, items});
      } catch {
        if (control.signal.aborted) return;
        setRecord({id: artifactId, version});
        retry = setTimeout(() => void load(artifactId), 10000);
      }
    }
    void load(id);
    return () => { control.abort(); clearTimeout(retry); };
  }, [api, id, version, session.collectionId]);
  const tasks = record && record.id === id && record.version === version ? record.items : undefined;
  const result = completion({session, tasks, commands, background, running, delivery, links: tracked.links,
    trackingError: !!tracked.trackingError || !tracked.loaded, stale: !!list && requestedAt > Number(list.updatedAtUnixMillis),
    unavailable: disconnected || !!error || !loaded || (!!list && !tasks)});
  return <details className="completion" data-tone={result.tone} onToggle={event => { if (event.currentTarget.open) reload(); }}>
    <summary title={result.hint}>
      <span className="completion-meter" aria-hidden="true" style={{background: `conic-gradient(currentColor ${result.count / result.steps.length}turn, var(--line) 0)`}}/>
      <strong role="status">{result.label}</strong>
      <span className="completion-count">{result.count}/{result.steps.length}</span>
      <span className="completion-next">{result.hint}</span>
      <span className="completion-toggle" aria-hidden="true">⌄</span>
    </summary>
    <div className="completion-body">
      <strong>Definition of done{version ? ' · v' + version : ''}</strong>
      <ol>{result.steps.map((step, index) => <li key={index} data-done={step.done} data-attention={step.blocked || (step.person && !step.done)}>
        <span aria-label={step.done ? 'Complete' : 'Open'}>{step.done ? '✓' : '○'}</span>
        <span>{step.text}</span>{step.detail && <small>{step.detail}</small>}
      </li>)}</ol>
    </div>
  </details>;
}
