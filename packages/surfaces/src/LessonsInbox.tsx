import { useCallback, useEffect, useMemo, useState } from 'react';
import type { LessonInbox, LessonProposal } from '@lazybox/protocol';
import { Code, ConnectError } from '@lazybox/client-core';
import { conversationOpeners } from './conversation-requests';
import { humanError } from './human-error';
import { applicable, copyableEdit, lessonWhere, OUTCOME_LABEL, STATUS_LABEL } from './lessons-model';
import { useRunner } from './RunnerContext';
import { showToast } from './toasts';
import './lessons-inbox.css';

/**
 * The Learning inbox (Settings → Learning; EXTENSIONS.md, "Lessons"): every
 * lesson the reviews proposed across all workspaces, deleted ones whose
 * artifacts were kept included (ListLessons). Accept applies a repository
 * lesson as a pull request (ApplyLessons; several of one repository go
 * together), or files a personal one in Clone Me / Know Me
 * (AddLessonToKnowMe). Edit changes the exact edit first; Reject is
 * remembered, so no review proposes the same lesson again. A review that
 * found nothing is listed as "Reviewed: no new lessons".
 */

/** The inbox, read when shown and after each decision; undefined until read. */
export function useLessonInbox(enabled: boolean) {
  const { api } = useRunner();
  const [inbox, setInbox] = useState<LessonInbox>();
  const [error, setError] = useState('');
  const [revision, setRevision] = useState(0);
  useEffect(() => {
    if (!enabled) { setInbox(undefined); setError(''); return; }
    const controller = new AbortController();
    api.listLessons({}, { signal: controller.signal, timeoutMs: 15000 }).then(value => {
      if (!controller.signal.aborted) { setInbox(value); setError(''); }
    }, reason => { if (!controller.signal.aborted) setError(humanError(reason)); });
    return () => controller.abort();
  }, [api, enabled, revision]);
  const reload = useCallback(() => setRevision(value => value + 1), []);
  return { inbox, error, reload };
}

/** A repository lesson's pull request goes with the others of its reviewed workspace's repository folder. */
const repositoryOf = (p: LessonProposal) => `${p.collectionId}/${p.path.split('/')[0]}`;
const disconnected = (error: unknown) => ConnectError.from(error).code === Code.FailedPrecondition && /GitHub isn.t connected/.test(ConnectError.from(error).rawMessage);

function Evidence({ proposal }: { proposal: LessonProposal }) {
  return <ul className="lesson-evidence" aria-label={`Evidence for ${proposal.title}`}>{proposal.evidence.map((e, index) => <li key={index}>
    <blockquote>{e.quote}</blockquote>
    <span className="lesson-meta">
      {proposal.collectionDeleted ? <>From a conversation of the deleted workspace “{proposal.collectionName}”</> : <button type="button" className="link-button" aria-label={`Open the conversation quoted in ${proposal.title}`}
        onClick={() => conversationOpeners()?.open({ collectionId: proposal.collectionId, sessionId: e.conversationId, commandId: '' }, 'tab')}>Open conversation</button>}
      {e.turn > 0n && <> · turn {String(e.turn)}</>}
    </span>
  </li>)}</ul>;
}

function EditForm({ proposal, onSave, onCancel }: { proposal: LessonProposal; onSave(find: string, text: string): Promise<void>; onCancel(): void }) {
  const [find, setFind] = useState(proposal.find);
  const [text, setText] = useState(proposal.text);
  const [saving, setSaving] = useState(false);
  return <form className="lesson-edit-form" aria-label={`Edit ${proposal.title}`} onSubmit={async event => { event.preventDefault(); setSaving(true); try { await onSave(find, text); } finally { setSaving(false); } }}>
    {proposal.scope === 'repository' && !proposal.newFile && <label>Replaces (empty: added at the end)<textarea value={find} rows={3} onChange={event => setFind(event.target.value)}/></label>}
    <label>Text<textarea value={text} rows={4} onChange={event => setText(event.target.value)} required/></label>
    <div className="lesson-actions"><button type="submit" className="primary" disabled={saving || !text.trim()}>{saving ? 'Saving…' : 'Save edit'}</button><button type="button" onClick={onCancel} disabled={saving}>Cancel</button></div>
  </form>;
}

function LessonCard({ proposal, githubConnected, selected, groupSize, onSelect, busy, run, onChanged }: {
  proposal: LessonProposal; githubConnected: boolean; selected: boolean; groupSize: number; busy: boolean;
  onSelect(on: boolean): void; run(key: string, act: () => Promise<unknown>): Promise<unknown>; onChanged(): void;
}) {
  const { api } = useRunner();
  const [editing, setEditing] = useState(false);
  const [problem, setProblem] = useState('');
  const [needsGitHub, setNeedsGitHub] = useState(false);
  const [copied, setCopied] = useState(false);
  const repository = proposal.scope === 'repository';
  const open = proposal.status === 'pending' || proposal.status === 'accepted';
  const act = async (work: () => Promise<unknown>) => {
    setProblem('');
    try { await run(proposal.key, work); onChanged(); }
    catch (error) {
      if (disconnected(error)) { setNeedsGitHub(true); onChanged(); return; }
      setProblem(humanError(error));
    }
  };
  const accept = () => act(async () => {
    if (!repository) return api.addLessonToKnowMe({ key: proposal.key }, { timeoutMs: 15000 });
    if (!githubConnected) { setNeedsGitHub(true); return api.decideLesson({ key: proposal.key, decision: 'accept' }, { timeoutMs: 15000 }); }
    const applied = await api.applyLessons({ keys: [proposal.key] }, { timeoutMs: 300_000 });
    showToast({ tone: 'info', title: `Opened pull request #${applied.pullRequestNumber}`, body: applied.branch });
    return applied;
  });
  const copy = () => void navigator.clipboard.writeText(copyableEdit(proposal)).then(() => { setCopied(true); setTimeout(() => setCopied(false), 1500); }, () => setProblem('Could not copy to the clipboard.'));
  return <li className={`lesson-card status-${proposal.status}`} aria-label={proposal.title}>
    <header>
      {repository && open && groupSize > 1 && githubConnected && <input type="checkbox" checked={selected} aria-label={`Include ${proposal.title} in one pull request`} onChange={event => onSelect(event.target.checked)}/>}
      <div className="lesson-heading">
        <strong>{proposal.title}</strong>
        <span className="lesson-meta"><span className={`lesson-chip scope-${proposal.scope}`}>{repository ? 'This repository' : 'About you'}</span> {lessonWhere(proposal)} · {proposal.collectionName}{proposal.collectionDeleted ? ' (deleted workspace)' : ''} · {proposal.reviewTitle}</span>
      </div>
      <span className={`lesson-status status-${proposal.status}`}>{STATUS_LABEL[proposal.status] || proposal.status}{proposal.edited ? ' · edited' : ''}</span>
    </header>
    {editing ? <EditForm proposal={proposal} onCancel={() => setEditing(false)} onSave={async (find, text) => { await act(() => api.decideLesson({ key: proposal.key, decision: 'edit', find, text }, { timeoutMs: 15000 })); setEditing(false); }}/> : <div className="lesson-edit">
      {proposal.find && <><span className="lesson-label">Replace</span><pre className="lesson-removed">{proposal.find}</pre><span className="lesson-label">With</span></>}
      {!proposal.find && repository && <span className="lesson-label">{proposal.newFile ? 'New file' : 'Add at the end'}</span>}
      <pre className="lesson-added">{proposal.text}</pre>
    </div>}
    {proposal.rationale && <p className="lesson-rationale">{proposal.rationale}</p>}
    <Evidence proposal={proposal}/>
    {proposal.previouslyRejected && <p className="lesson-meta">You rejected this lesson in another review.</p>}
    {proposal.status === 'applied' && (proposal.appliedTo === 'pull-request'
      ? <p className="lesson-result">Applied in <a href={proposal.pullRequestUrl} target="_blank" rel="noreferrer">pull request #{String(proposal.pullRequestNumber)}</a> on {proposal.branch}</p>
      : <p className="lesson-result">Added to your profile</p>)}
    {(needsGitHub || (repository && proposal.status === 'accepted' && !githubConnected)) && proposal.status !== 'applied' && <p className="lesson-note" role="note">GitHub isn’t connected, so Lazybox can’t open a pull request. Connect it in Settings → Repositories, or copy the edit and apply it yourself.</p>}
    {problem && <p className="settings-error" role="alert">{problem}</p>}
    {open && !editing && <div className="lesson-actions">
      <button type="button" className="primary" disabled={busy} onClick={() => void accept()}>{busy ? 'Working…' : repository ? (proposal.status === 'accepted' && !githubConnected ? 'Apply as PR' : 'Accept') : 'Add to Know Me'}</button>
      <button type="button" disabled={busy} onClick={() => setEditing(true)}>Edit</button>
      <button type="button" disabled={busy} onClick={() => void act(() => api.decideLesson({ key: proposal.key, decision: 'reject' }, { timeoutMs: 15000 }))}>Reject</button>
      {repository && <button type="button" className="quiet" onClick={copy}>{copied ? 'Copied' : 'Copy edit'}</button>}
    </div>}
  </li>;
}

export function LessonsInbox({ inbox, error, reload }: { inbox?: LessonInbox; error: string; reload(): void }) {
  const { api } = useRunner();
  const [busy, setBusy] = useState<ReadonlySet<string>>(() => new Set());
  const [selected, setSelected] = useState<ReadonlySet<string>>(() => new Set());
  const [problem, setProblem] = useState('');
  const run = useCallback(async (key: string, act: () => Promise<unknown>) => {
    setBusy(current => new Set(current).add(key));
    try { return await act(); } finally { setBusy(current => { const next = new Set(current); next.delete(key); return next; }); }
  }, []);
  const proposals = inbox?.proposals || [];
  const open = proposals.filter(p => p.status === 'pending' || p.status === 'accepted');
  const decided = proposals.filter(p => p.status === 'applied' || p.status === 'rejected');
  const groups = useMemo(() => {
    const sizes = new Map<string, number>();
    for (const p of open) if (applicable(p)) sizes.set(repositoryOf(p), (sizes.get(repositoryOf(p)) || 0) + 1);
    return sizes;
  }, [open]);
  const chosen = open.filter(p => selected.has(p.key));
  const together = chosen.length > 1 && new Set(chosen.map(repositoryOf)).size === 1;
  const applyTogether = async () => {
    setProblem('');
    const keys = chosen.map(p => p.key);
    try {
      const applied = await run('selection', () => api.applyLessons({ keys }, { timeoutMs: 300_000 })) as { pullRequestNumber: bigint; branch: string };
      showToast({ tone: 'info', title: `Opened pull request #${applied.pullRequestNumber}`, body: applied.branch });
      setSelected(new Set());
    } catch (error) { setProblem(humanError(error)); }
    reload();
  };
  if (error) return <div role="alert" className="lessons-inbox">{error} <button type="button" onClick={reload}>Retry</button></div>;
  if (!inbox) return <p role="status">Loading lessons…</p>;
  const card = (p: LessonProposal) => <LessonCard key={p.key} proposal={p} githubConnected={inbox.githubConnected} busy={busy.has(p.key) || busy.has('selection')}
    selected={selected.has(p.key)} groupSize={groups.get(repositoryOf(p)) || 0} run={run} onChanged={reload}
    onSelect={on => setSelected(current => { const next = new Set(current); if (on) next.add(p.key); else next.delete(p.key); return next; })}/>;
  return <section className="lessons-inbox" aria-label="Lessons inbox">
    <div className="lessons-inbox-heading"><h4>Inbox</h4><span role="status">{inbox.pending ? `${inbox.pending} pending` : 'Nothing pending'}</span></div>
    {chosen.length > 1 && <div className="lessons-selection" role="group" aria-label="Selected lessons">
      <span>{chosen.length} selected</span>
      <button type="button" className="primary" disabled={!together || busy.has('selection')} title={together ? undefined : 'One pull request applies lessons of one repository'} onClick={() => void applyTogether()}>{busy.has('selection') ? 'Opening…' : `Apply ${chosen.length} as one PR`}</button>
    </div>}
    {problem && <p className="settings-error" role="alert">{problem}</p>}
    {open.length ? <ul className="lesson-list" aria-label="Pending lessons">{open.map(card)}</ul>
      : <p className="lessons-empty">No lessons wait for you. Close or archive work and review it for lessons; each proposal appears here.</p>}
    {inbox.reviews.length > 0 && <>
      <h4>Reviews</h4>
      <ul className="lesson-reviews" aria-label="Reviews without proposals">{inbox.reviews.map(r => <li key={`${r.collectionId}/${r.artifactId}`} className={`outcome-${r.outcome}`}>
        <strong>{OUTCOME_LABEL[r.outcome] || r.outcome}</strong>
        <span className="lesson-meta">{r.title} · {r.collectionName}{r.collectionDeleted ? ' (deleted workspace)' : ''} · {new Date(Number(r.atUnixMillis)).toLocaleString()}</span>
      </li>)}</ul>
    </>}
    {decided.length > 0 && <details className="lessons-decided">
      <summary>Decided ({decided.length})</summary>
      <ul className="lesson-list" aria-label="Decided lessons">{decided.map(card)}</ul>
    </details>}
  </section>;
}
