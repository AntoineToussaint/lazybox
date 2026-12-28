import { PullTriggers, conversationPulls } from './PullTriggers';
import { useLessonReviews } from './useLessonReviews';
import { humanError } from './human-error';
import { currentPlan } from './tool-lines';
import { useEffect, useMemo, useState } from 'react';
import type { DeliveryOutcome, Session } from '@lazybox/protocol';
import { useRunner } from './RunnerContext';
import { useArtifacts } from './useArtifacts';
import { useBackgroundRunning } from './SubagentTray';
import { useTrackedItems } from './useTrackedPulls';
import { completion, readChecklist } from './completion';
import { agentHighlight } from './agent-highlight';
import type { TranscriptMessage } from './transcript-model';
import './completion.css';

type Props = {
  workspaceWindow: boolean;
  messages: readonly TranscriptMessage[];
  onContinue?(): void;
  onSession(session: Session): void;
  onChecklist?(): void;
  reveal(id: string): void;
  session: Session; running: boolean; commands?: number; queuedCommands?: number; requestedAt: number;
  disconnected: boolean; delivery?: DeliveryOutcome | null;
};

export function CompletionBar({ workspaceWindow, onSession, onContinue, onChecklist, messages, reveal, session, running, commands, queuedCommands, requestedAt, disconnected, delivery }: Props) {
  const { api, refresh } = useRunner();
  const follow = session.followThrough;
  const [saving,setSaving] = useState(false);
  const [problem,setProblem] = useState('');
  async function toggleFollow() {
    setSaving(true);
    setProblem('');
    try {
      const result = await api.setFollowThrough({sessionId:session.id, enabled:!follow?.enabled});
      if (result.session) onSession(result.session);
      refresh();
    } catch (error) { setProblem(humanError(error)); }
    finally { setSaving(false); }
  }
  const [expanded, setExpanded] = useState(false);
  // Index only the loaded transcript, and only while the checklist is open.
  // Replaying or rewinding the conversation also updates the source links.
  const highlights = useMemo(() => {
    if (!expanded) return [];
    return messages.flatMap(message => {
      if (message.type !== 'message_delta' || !message.text.includes('**')) return [];
      const entry = agentHighlight(message.text);
      return entry ? [{...entry, id: message.id}] : [];
    }).reverse();
  }, [expanded, messages]);
  const background = useBackgroundRunning();
  const tracked = useTrackedItems();
  const pulls = conversationPulls(tracked.links, session);
  const watching = pulls.reduce((n, link) => n + (link.triggers?.filter(t => t.active).length || 0), 0);
  const { artifacts, loaded, error, reload } = useArtifacts(session.collectionId);
  const list = artifacts.find(a => a.kind === 'todo-list' && a.title === 'Definition of done' &&
    (a.originSessionId === session.id || (session.conversationId && a.originConversationId === session.conversationId)));
  const id = list?.id, version = list?.versions.at(-1)?.number;
  // A session refresh can arrive before the next artifact poll. Immediately
  // invalidate the old verdict when the Runner has a newer checklist.
  const latest = session.checklistProgress;
  const behind = !!latest && (latest.artifactId !== id || latest.version > (version ?? 0));
  useEffect(() => {
    if (behind && loaded) reload();
  }, [behind, loaded, latest?.artifactId, latest?.version, reload]);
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
  const [filteredSession, setFilteredSession] = useState<string>();
  const tasks = record && record.id === id && record.version === version ? record.items : undefined;
  const missing = loaded && !error && !behind && !list && !disconnected && !delivery;
  const plan = useMemo(() => missing ? currentPlan(messages) : [], [missing, messages]);
  const request = missing && messages.findLast(m => m.type === 'operation_accepted' && !m.origin && m.text.trim());
  const result = completion({session, tasks, plan, commands, queuedCommands, background, running, delivery, links: tracked.links,
    trackingError: !!tracked.trackingError || !tracked.loaded, stale: !!list && requestedAt > Number(list.updatedAtUnixMillis),
    unavailable: behind || disconnected || !!error || !loaded || (!!list && !tasks)});
  const progress: typeof result.steps = tasks || delivery ? result.steps : plan;
  const count = tasks || delivery ? result.count : plan.filter(step => step.done).length;
  const mixed = count > 0 && count < progress.length;
  const ask = missing && request && onChecklist && !running && !background && commands === 0 && delivery === null &&
    !session.pending.length && !session.queuedMessages.length && !session.fault && !session.recoveryRequired &&
    !['failed','waiting_input','waiting_approval'].includes(session.status);
  const requestPreview = request && 'Your request · ' + request.text.slice(0, 240);
  const automatic = commands === 0 && result.label !== 'Unconfirmed' && follow?.enabled && !follow.workspacePaused && !!follow.state && follow.state !== 'done' && !running && !session.pending.length && !disconnected;
  const hint = automatic ? [follow.reason,follow.nextAction].filter(Boolean).join(' · ') : requestPreview && result.hint === 'No checklist yet' && running ? requestPreview : result.hint;
  const remainingOnly = mixed && filteredSession === session.id;
  return <details className="completion" data-tone={automatic && result.tone === 'done' ? 'open' : result.tone} onToggle={event => { setExpanded(event.currentTarget.open); if (event.currentTarget.open) reload(); }}>
    <summary title={hint}>
      {progress.length > 0 && <span className="completion-meter" aria-hidden="true" style={{background: `conic-gradient(currentColor ${count / progress.length}turn, var(--line) 0)`}}/>}
      <strong role="status">{automatic && result.label === 'Done' ? 'Unconfirmed' : result.label}</strong>
      {progress.length > 0 && <span className="completion-count">{plan.length > 0 && 'Plan '}{count}/{progress.length}</span>}
      <span className="completion-next">{hint}</span>
      {watching > 0 && <span className="completion-count">{watching} waiting</span>}
      <span className="completion-toggle" aria-hidden="true">⌄</span>
      {!expanded && !follow?.enabled && result.canContinue && onContinue && <button type="button" className="completion-resume"
        aria-label="Continue remaining work" title="Continue authorized work without answering pending questions"
        onClick={event => { event.preventDefault(); event.stopPropagation(); onContinue(); }}>
        <svg aria-hidden="true" viewBox="0 0 16 16" width="13" height="13" fill="currentColor"><path d="M4 2.6a.6.6 0 0 1 .92-.51l8.1 5.4a.61.61 0 0 1 0 1.02l-8.1 5.4a.6.6 0 0 1-.92-.51Z"/></svg>
        <span>Continue</span>
      </button>}
    </summary>
    {expanded && <div className="completion-body">
      <div className="completion-title">
        <strong>{missing ? plan.length ? 'Agent plan' : 'Work status' : 'Definition of done'}{version ? ' · v' + version : ''}</strong>
        {mixed && <button type="button" aria-pressed={remainingOnly} onClick={() => setFilteredSession(remainingOnly ? undefined : session.id)}>Remaining only</button>}
      </div>
      {pulls.map(link => <PullTriggers key={JSON.stringify([session.id, link.item?.ref?.key, link.item?.pullRequest?.headSha, link.item?.pullRequest?.base])} link={link} session={session}/>)}
      {follow && (follow.enabled || follow.supervised || follow.workspacePaused) && <div className="supervision-summary">
        <strong>{follow.workspacePaused ? 'Workspace supervision paused' : follow.supervised ? 'Supervised workspace' : 'Continue until done'}</strong>
        {follow.enabled && <span>{follow.attempts || 0}/6 extra turns{follow.stalls ? ' · Checking for progress' : ''}</span>}
        {follow.archiveWhenDone && <span>Archive after sessions close</span>}
      </div>}
      {follow && <div className="completion-continue">
        <button type="button" disabled={saving || disconnected || (follow.workspacePaused && !follow.enabled)} onClick={toggleFollow}>
          {follow.enabled ? 'Stop automatic continuation' : follow.state === 'paused' ? 'Resume until done' : 'Continue until done'}
        </button>
        <span>{problem || (follow.workspacePaused ? 'Resume supervision from the workspace menu.' : '') || [follow.reason,follow.nextAction].filter(Boolean).join(' · ') || 'Up to six automatic turns, even with chat closed. Uses your account and existing permissions.'}</span>
      </div>}
      {missing && <div className="completion-missing">
        {request && <button type="button" title="Jump to your request" onClick={event => {
          const details = event.currentTarget.closest('details');
          if (details) details.open = false;
          reveal(request.id);
        }}>{requestPreview} ↗</button>}
        <span>{plan.length ? 'Plan progress only. No outcome checklist yet.' : 'No outcome checklist yet.'}</span>
        {ask && <button type="button" className="completion-ask" onClick={onChecklist}>Ask agent for checklist</button>}
      </div>}
      {progress.length > 0 && progress.length <= 12 && <div className="completion-track" aria-hidden="true">
        {progress.map((step,index) => <span key={index} data-step={step.done ? 'done' : step.blocked || step.person ? 'attention' : 'open'}/>)}
      </div>}
      {result.steps.length > 0 && <ol>{result.steps.map((step, index) => remainingOnly && step.done ? null : <li key={index} data-done={step.done} data-attention={step.blocked || (step.person && !step.done)}>
        <span aria-label={step.done ? 'Complete' : 'Open'}>{step.done ? '✓' : '○'}</span>
        <span>{step.text}</span>{step.done && !step.detail && tasks && <small>Self-reported</small>}{step.detail && <small>{step.detail}</small>}
      </li>)}</ol>}
      {!follow?.enabled && result.canContinue && onContinue && <div className="completion-continue">
        <button type="button" onClick={event => {
          const details = event.currentTarget.closest('details');
          if (details) {
            details.open = false;
            details.querySelector('summary')?.focus({preventScroll:true});
          }
          onContinue();
        }}>Continue remaining work</button>
        <span>Leaves decisions and approvals pending.</span>
      </div>}
      {highlights.length > 0 && <div className="completion-highlights" role="group" aria-label="Conversation highlights">
        <strong>Conversation highlights · {highlights.length}</strong>
        {highlights.map(entry => <button type="button" key={entry.id} onClick={event => {
          const details = event.currentTarget.closest('details');
          if (details) {
            details.open = false;
            details.querySelector('summary')?.focus({preventScroll:true});
          }
          reveal(entry.id);
        }}>
          <span className="agent-highlight-label" data-agent-highlight={entry.tone}>{entry.label}</span>
          <span>{entry.summary}</span><span aria-hidden="true">↗</span>
        </button>)}
      </div>}
      {workspaceWindow && !disconnected && session.collectionId && session.agentType?.listed !== false && highlights.some(entry => entry.tone === 'lesson') &&
        <ReviewLessons session={session}/>}
    </div>}
  </details>;
}

// One review per conversation, even if several replies highlight a lesson.
// Only subscribe to the extension while the person is looking at highlights.
function ReviewLessons({ session }: { session: Session }) {
  const { available, start } = useLessonReviews();
  const [opening, setOpening] = useState(false);
  const [error, setError] = useState('');
  if (!available) return null;
  return <div className="completion-continue">
    <button type="button" disabled={opening} onClick={async event => {
      const details = event.currentTarget.closest('details');
      setOpening(true);
      setError('');
      try {
        await start({ collectionId: session.collectionId, sessionId: session.id });
        if (details) details.open = false;
      } catch (failure) {
        setError(humanError(failure));
      } finally { setOpening(false); }
    }}>{opening ? 'Opening…' : 'Review lessons'}</button>
    {error ? <span role="alert">{error}</span> : <span>Open a Compound Engineering session for this conversation.</span>}
  </div>;
}
