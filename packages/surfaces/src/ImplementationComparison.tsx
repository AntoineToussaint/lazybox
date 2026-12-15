import { useEffect, useRef, useState } from 'react';
import type { Collection, DeliveryOutcome, Session } from '@lazybox/protocol';
import { humanError } from './human-error';
import { Icon } from './Icons';
import { useRunner } from './RunnerContext';
import { conversationName, modelName } from './conversation-model';
import { brokenRepositories } from './workspace-health';
import { evidenceLine, stateLabel, verdictLabel } from './delivery-model';
import { comparisonSnapshot, available, currentResult, readOutcome, sharedSpec, startPair } from './comparison';

export function ImplementationComparison({ collections, close, open }: {
  collections: Collection[]; close(): void; open(s: Session): void;
}) {
  const { info } = useRunner();
  const dialog = useRef<HTMLDialogElement>(null);
  const [ids, setIds] = useState(['', '']);
  const [sending, setSending] = useState(false);
  const workspace = (s: Session) => collections.find(c => c.id === s.collectionId);
  const sessions = (info?.sessions || []).filter(s => !s.archivedAtUnixMillis && !s.successorExecutionId && workspace(s));
  const selected = ids.map(id => sessions.find(s => s.id === id));
  const [a, b] = selected;
  const bases = (s: Session) => workspace(s)!.members.map(m => [m.spec?.repositoryId, m.baseCommit].join('@')).sort().join(',');
  const ready = (s: Session) => {
    const c = workspace(s)!;
    return available(s) && c.state === 'ready' && !c.missionId && !c.ownershipUncertain && !c.error && !brokenRepositories(c).length;
  };
  useEffect(() => { dialog.current?.showModal(); }, []);
  return <dialog ref={dialog} className="implementation-comparison" aria-label="Compare implementations"
    onKeyDown={e => e.stopPropagation()} onCancel={e => sending ? e.preventDefault() : close()}>
    <header><strong><Icon name="columns" size={19}/>Compare implementations</strong><button disabled={sending} onClick={close}>Close</button></header>
    <p>Choose two workspaces on this Runner. Start from the same revision for a fair comparison.</p>
    {ids.map((id, i) => <div className="comparison-side" key={i}>
      <strong>{i ? 'B' : 'A'}</strong>
      <select aria-label={'Conversation ' + (i ? 'B' : 'A')} disabled={sending} value={selected[i] ? id : ''}
        onChange={e => setIds(ids.map((old, j) => i === j ? e.target.value : old))}>
        <option value="">Choose conversation</option>
        {sessions.map(s => <option key={s.id} value={s.id} disabled={selected[1-i]?.collectionId === s.collectionId}>
          {workspace(s)?.name} · {conversationName(s)} · {modelName(s.model) || s.provider} · {s.status}
        </option>)}
      </select>
      <button disabled={sending || !selected[i]} onClick={() => { close(); open(selected[i]!); }}>Open</button>
    </div>)}
    {a && b && bases(a) !== bases(b) && <p role="note">The workspaces have different repositories or starting commits.</p>}
    {a && b && <Comparison key={JSON.stringify(ids)} pair={[a,b]} ready={ready(a) && ready(b)} sending={sending} setSending={setSending}/>}
  </dialog>;
}

function Comparison({ pair, ready, sending, setSending }: {
  pair: Session[]; ready: boolean; sending: boolean; setSending(value: boolean): void;
}) {
  const { api } = useRunner();
  const [results, setResults] = useState<(DeliveryOutcome | null)[]>();
  const [error, setError] = useState('');
  const [message, setMessage] = useState('');
  const [goal, setGoal] = useState('');
  const [lines, setLines] = useState('');
  const checks = lines.split('\n').map(s => s.trim()).filter(Boolean);
  const [revision, refresh] = useState(0);
  const [left, right] = pair;
  useEffect(() => {
    if (sending) return;
    let live = true;
    const load = async () => {
      if (document.hidden) return;
      try {
        const next = await Promise.all([left.id, right.id].map(id => readOutcome(api, id)));
        if (live) { setResults(next); setError(''); }
      } catch (e) { if (live) { setResults(undefined); setError(humanError(e)); } }
    };
    void load();
    const timer = setInterval(() => void load(), 10000);
    return () => { live = false; clearInterval(timer); };
  }, [api, left.id, right.id, revision, sending]);
  const start = async () => {
    setMessage('');
    setSending(true);
    try {
      await startPair(api, pair, goal.trim(), checks);
      setMessage('Both briefs sent. Results update as checks finish.');
    } catch (e) { setMessage(humanError(e) + ' Inspect both conversations before retrying.'); }
    finally { setResults(undefined); setSending(false); }
  };
  const [a, b] = results || [];
  const spec = a && b && sharedSpec(a, b);
  return <>
    {message && <p role="status">{message}</p>}
    {error && <p role="alert">{error}</p>}
    {sending ? <p role="status">Preparing and sending both briefs…</p> :
      !results ? !error && <p>Checking specs…</p> :
      !a && !b ? <>
        <label>Shared objective<textarea value={goal} onChange={e => setGoal(e.target.value)}/></label>
        <label>Acceptance checks, one per line<textarea rows={4} value={lines} onChange={e => setLines(e.target.value)}/></label>
        <p>{ready ? 'Saves a spec in each workspace and sends two potentially billable messages with existing permissions.' :
          'Use two idle, open conversations in healthy, non-Mission workspaces to start.'}</p>
        <button className="primary" disabled={!ready || !goal.trim() || !checks.length} onClick={start}>Start both</button>
      </> : spec && a && b ? <Results spec={spec} outcomes={[a,b]}/> :
        <p>Choose two conversations bound to identical specs with named checks. {a ? 'A has a spec.' : 'A has no spec.'} {b ? 'B has a spec.' : 'B has no spec.'}</p>}
    {!sending && <button onClick={() => refresh(n => n+1)}>Refresh</button>}
    {!sending && spec && <Snapshot pair={pair}/>}
  </>;
}

function Results({ spec, outcomes }: { spec: NonNullable<DeliveryOutcome['contract']>; outcomes: DeliveryOutcome[] }) {
  const candidates = outcomes.map(currentResult);
  return <table>
    <caption>{spec.title} · Current files</caption>
    <thead><tr><th>Acceptance check</th>{candidates.map((c,i) => <th key={i}>{i ? 'B' : 'A'} · {c ? verdictLabel[c.verdict] || c.verdict :
      outcomes[i].candidates.length ? 'Earlier files only' : 'Not checked'}</th>)}</tr></thead>
    <tbody>{spec.criteria.map(check => <tr key={check.id}>
      <th scope="row">{check.expected}{!check.required && ' (optional)'}</th>
      {candidates.map((c,i) => {
        const row = c?.criteria.find(r => r.id === check.id);
        return <td key={i} data-result={row?.state}>{row ? stateLabel[row.state] || row.state : '—'}
          {!!row?.evidence.length && <details><summary>Evidence</summary>{row.evidence.map(e => <p key={e.id}>{evidenceLine(e)}</p>)}</details>}
        </td>;
      })}
    </tr>)}</tbody>
  </table>;
}

function Snapshot({ pair }: { pair: Session[] }) {
  const { api } = useRunner();
  const [revision, setRevision] = useState(0);
  const [snapshot, setSnapshot] = useState<{ at: string; sides: Awaited<ReturnType<typeof comparisonSnapshot>>[] }>();
  useEffect(() => {
    if (!revision) return;
    const control = new AbortController();
    const at = new Date().toLocaleTimeString();
    void Promise.all(pair.map(s => comparisonSnapshot(api, s, control.signal))).then(sides => {
      if (!control.signal.aborted) setSnapshot({ at, sides });
    });
    return () => control.abort();
    // The parent is keyed by both session IDs. Only explicit refreshes read these totals.
  }, [api, revision]);
  const busy = !!revision && !snapshot;
  return <>
    <button disabled={busy} onClick={() => { setSnapshot(undefined); setRevision(r => r + 1); }}>
      {busy ? 'Reading workspaces…' : snapshot ? 'Refresh snapshot' : 'Compare files, reviews and cost'}
    </button>
    {snapshot && <table>
      <caption>Snapshot at {snapshot.at} · Includes work outside this comparison</caption>
      <thead><tr><th>Scope</th><th>A</th><th>B</th></tr></thead>
      <tbody>
        <tr><th scope="row">Workspace files</th>{snapshot.sides.map((s,i) => <td key={i}>{s.files ?
          <details><summary>{s.files.length} changed{s.incomplete && ' (partial)'}</summary>{s.files.map(file => <p key={file}>{file}</p>)}</details> : 'Unknown'}</td>)}</tr>
        <tr><th scope="row">Unresolved workspace comments</th>{snapshot.sides.map((s,i) => <td key={i}>{s.comments ?? 'Unknown'}</td>)}</tr>
        <tr><th scope="row">Estimated cost</th>{snapshot.sides.map((s,i) => <td key={i}>{s.scope} · {s.cost}</td>)}</tr>
        <tr><th scope="row">Latest turn</th>{snapshot.sides.map((s,i) => <td key={i}>{s.duration}</td>)}</tr>
      </tbody>
    </table>}
  </>;
}
