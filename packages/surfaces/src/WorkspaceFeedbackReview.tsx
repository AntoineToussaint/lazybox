import { useEffect, useRef, useState } from 'react';
import { isListed } from './attention';
import { conversationName } from './conversation-model';
import { useRunner } from './RunnerContext';
import { SettingsGroup, SettingsRow, settingsError } from './settings-parts';

type Chat = { id: string; title: string };
type Signals = { failures: number; interruptions: number; approvals: number; questions: number };
type Finding = Chat & { counts?: Signals; partial?: boolean };
const empty = (): Signals => ({ failures: 0, interruptions: 0, approvals: 0, questions: 0 });
const describe = (counts: Signals) => Object.entries(counts).filter(([,n]) => n)
  .map(([key,n]) => n + ' ' + (n === 1 ? key.slice(0,-1) : key)).join(' · ') || 'No matching events';

function summarize(events: readonly {event?: {type: string; status: string}}[]) {
  const counts = empty();
  for (const {event} of events) {
    if (event?.type === 'failure') counts.failures++;
    if (event?.type === 'approval') counts.approvals++;
    if (event?.type === 'question') counts.questions++;
    if (event?.type === 'turn_ended' && ['interrupted','cancelled','canceled','stopped'].includes(event.status)) counts.interruptions++;
  }
  return counts;
}

// Explicit local inspection. Keep only counters and navigation targets in React state.
export function WorkspaceFeedbackReview({workspaces, inspect}: {
  workspaces?: readonly {id:string; name:string}[];
  inspect(chat: Chat): void;
}) {
  const {api} = useRunner();
  const [workspace, choose] = useState('');
  const [results, setResults] = useState<Finding[]>();
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const active = useRef<AbortController | undefined>(undefined);
  useEffect(() => () => active.current?.abort(), [api]);
  const review = async () => {
    active.current?.abort();
    const controller = new AbortController();
    active.current = controller;
    const signal = controller.signal;
    setBusy(true); setResults(undefined); setError('');
    try {
      const page = await api.listHistory({collectionId: workspace, limit: 20}, {signal, timeoutMs: 8000});
      const rows: Finding[] = [];
      for (const session of page.sessions.slice(0,20)) {
        if (signal.aborted) return;
        if (session.collectionId !== workspace || !isListed(session)) continue;
        const chat = {id: session.id, title: conversationName(session, session.id)};
        try {
          const tail = await api.readSessionTail({sessionId: session.id, maxBytes: 128 << 10}, {signal, timeoutMs: 5000});
          rows.push({...chat, counts: summarize(tail.events), partial: tail.start > 1n});
        } catch {
          rows.push(chat);
        }
      }
      if (!signal.aborted) setResults(rows);
    } catch (e) {
      if (!signal.aborted) setError(settingsError(e, 'load'));
    } finally {
      if (!signal.aborted) setBusy(false);
    }
  };
  const total = empty();
  for (const row of results || []) {
    if (!row.counts) continue;
    for (const key of Object.keys(total) as (keyof Signals)[]) total[key] += row.counts[key];
  }
  const read = results?.filter(row => row.counts).length || 0;
  return <SettingsGroup title="Review workspace conversations" description="Look for recurring friction before archiving. This local review reads up to 128 KiB from each of 20 recent entries. No messages or commands are included in the results. Nothing is sent to an agent.">
    <SettingsRow label="Workspace to review" htmlFor="dev-review-workspace" stacked>
      <div className="dev-review-controls">
        <select id="dev-review-workspace" value={workspace} disabled={!workspaces} onChange={e => {
          active.current?.abort(); setBusy(false); choose(e.target.value); setResults(undefined); setError('');
        }}>
          <option value="">Choose a workspace…</option>
          {workspaces?.map(ws => <option key={ws.id} value={ws.id}>{ws.name || ws.id}</option>)}
        </select>
        <button type="button" disabled={!workspace} onClick={() => {
          if (busy) { active.current?.abort(); setBusy(false); }
          else void review();
        }}>{busy ? 'Cancel review' : results ? 'Review again' : 'Review conversations'}</button>
      </div>
      {busy && <p role="status">Reviewing recent conversations…</p>}
      {error && <p role="alert">{error}</p>}
      {results && <div role="status" className="dev-review-result">
        <strong>{!results.length ? 'No recent conversations found' : !read ? 'No histories available' : describe(total)}</strong>
        {!!results.length && <span>Reviewed {read} of {results.length} {results.length === 1 ? 'conversation' : 'conversations'}. Counts cover recent events only.</span>}
        {!!total.failures && <span>Inspect failures first. Check whether Lazybox explained the cause and offered a retry.</span>}
        {!!total.interruptions && <span>Check whether interrupted work was easy to resume.</span>}
        {!!(total.approvals || total.questions) && <span>Look for repeated prompts after a decision was already made.</span>}
      </div>}
    </SettingsRow>
    {results?.map(row => <SettingsRow key={row.id} label={row.title}
      description={row.counts ? describe(row.counts) + (row.partial ? ' · Partial history' : '') : 'History unavailable'}>
      <button type="button" onClick={() => inspect(row)}>Inspect trace</button>
    </SettingsRow>)}
  </SettingsGroup>;
}
