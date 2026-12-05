import { humanError } from './human-error';
import { useEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react';
import type { Mission, MissionEvent } from '@lazybox/protocol';
import { useRunner } from './RunnerContext';
import { Icon } from './Icons';
import { useConversationSession, useOpenConversation } from './AgentMessages';
import { lanesOf, messageThreads, type Lane } from './orchestration-model';
import { ago } from './missions-model';
import './orchestration.css';

export type MissionTab = 'board' | 'timeline' | 'messages' | 'leases';
const TABS: { key: MissionTab; label: string }[] = [{ key: 'board', label: 'Tasks' }, { key: 'messages', label: 'Discussion' }, { key: 'timeline', label: 'Timeline' }, { key: 'leases', label: 'Leases' }];

/** The board's views, as tabs: ←/→ move between them, Home/End jump. */
export function MissionTabs({ mission, tab, onTab }: { mission: Mission; tab: MissionTab; onTab(tab: MissionTab): void }) {
  const refs = useRef<Record<string, HTMLButtonElement | null>>({});
  const counts: Partial<Record<MissionTab, number>> = { messages: mission.messages.length, leases: mission.leases.length + mission.overlaps.length };
  const key = (event: KeyboardEvent<HTMLDivElement>) => {
    const i = TABS.findIndex(t => t.key === tab);
    const next = event.key === 'ArrowRight' ? (i + 1) % TABS.length : event.key === 'ArrowLeft' ? (i + TABS.length - 1) % TABS.length : event.key === 'Home' ? 0 : event.key === 'End' ? TABS.length - 1 : -1;
    if (next < 0) return;
    event.preventDefault();
    onTab(TABS[next].key);
    refs.current[TABS[next].key]?.focus();
  };
  return <div className="mission-tabs" role="tablist" aria-label="Mission views" onKeyDown={key}>
    {TABS.map(t => <button key={t.key} ref={node => { refs.current[t.key] = node; }} type="button" role="tab" id={`mission-tab-${t.key}`} aria-selected={tab === t.key} aria-controls={`mission-view-${t.key}`} tabIndex={tab === t.key ? 0 : -1} onClick={() => onTab(t.key)}>
      {t.label}{counts[t.key] ? <span>{counts[t.key]}</span> : null}
    </button>)}
  </div>;
}

/**
 * Every event of the mission across every agent, oldest first: one lane per
 * actor (you, Lazybox and rules, each orchestrator and agent), a dot where
 * each acted, and what an event reacts to one click away. Nobody else shows
 * a causal timeline across parent, children and messages.
 */
export function MissionTimeline({ mission, now }: { mission: Mission; now: number }) {
  const events = useMemo(() => [...mission.events].sort((a, b) => Number(a.seq - b.seq)), [mission.events]);
  const lanes = useMemo(() => lanesOf(mission, events), [mission, events]);
  const [lit, setLit] = useState('');
  const {api} = useRunner();
  const [chain, setChain] = useState<MissionEvent[]>([]);
  const [error, setError] = useState('');
  const request = useRef(0);
  const explain = async (id: string) => {
    if (!api) return;
    const current = ++request.current;
    setError('');
    try {
      const result = await api.getMission({missionId: mission.id, eventId: id});
      if (current === request.current) setChain(result.events);
    } catch (err) { if (current === request.current) setError(humanError(err)); }
  };
  const byId = useMemo(() => new Map(events.map(e => [e.id, e])), [events]);
  const open = useOpenConversation();
  const resolveSession = useConversationSession();
  const available = useMemo(() => new Set(lanes.filter(l => l.conversation && resolveSession(l.conversation)).map(l => l.key)), [lanes, resolveSession]);
  const show = (id: string) => {
    setLit(id);
    document.getElementById(`timeline-${id}`)?.scrollIntoView({ block: 'nearest', behavior: 'smooth' });
  };
  if (!events.length) return <p className="mission-muted">Nothing has happened yet.</p>;
  return <>
    {error && <p role="alert">{error}</p>}
    {chain.length > 0 && <section className="mission-gate-card" aria-label="Event cause chain">
      <h4>Why this happened</h4><ol>{chain.map(e => <li key={e.id}>{e.type} · {e.summary}
        {e.rulePath && <details open><summary>{e.rulePath}</summary><pre>{e.ruleText}</pre></details>}
      </li>)}</ol>
      <button type="button" onClick={() => setChain([])}>Close explanation</button>
    </section>}
    <div className="mission-timeline"  data-many-actors={lanes.length > 8 || undefined} role="table" aria-label="Mission timeline" style={{ ['--lanes' as string]: lanes.length }}>
    <div className="timeline-head" role="row">
      <span role="columnheader" aria-label="When" className="timeline-when"/>
      {lanes.map(l => <span key={l.key} role="columnheader" className={`timeline-lane-head tone-${l.tone}`} title={l.title}>
        {available.has(l.key) ? <button type="button" onClick={() => open(l.conversation!)} aria-label={`Open ${l.title}`}>{l.short}</button> : <span>{l.short}</span>}
      </span>)}
      <span role="columnheader" className="timeline-what">What happened</span>
    </div>
    <ol className="timeline-rows">{events.map(e => {
      const lane = laneOf(lanes, e);
      const actor = lanes[lane];
      const cause = e.causedBy ? byId.get(e.causedBy) : undefined;
      return <li key={e.id || String(e.seq)} id={`timeline-${e.id}`} role="row" className={`timeline-row${lit === e.id ? ' lit' : ''}${e.known ? '' : ' unknown'}`}>
        <time role="cell" title={new Date(Number(e.atUnixMillis)).toLocaleString()}>{ago(e.atUnixMillis, now)}</time>
        {lanes.map((l, i) => <span key={l.key} role="cell" className={`timeline-cell${i === lane ? ` on tone-${l.tone}` : ''}`} aria-label={i === lane ? l.title : undefined}>{i === lane && <span className="timeline-dot" aria-hidden="true"/>}</span>)}
        <span role="cell" className="timeline-summary">
          <span className="timeline-actor">{available.has(actor.key)
            ? <button type="button" className="link-button" onClick={() => open(actor.conversation!)}>{actor.title}</button>
            : actor.key === 'lazybox' ? 'Lazybox' : actor.title}</span>
          <span>{e.summary}</span>
          {(e.causedBy || e.rulePath) && <button type="button" className="timeline-cause" aria-label={`Explain event ${e.seq}`} onClick={() => void explain(e.id)}>Why?</button>}
          {cause && <button type="button" className="timeline-cause" onClick={() => show(cause.id)} title={`Caused by: ${cause.summary}`}><Icon name="back" size={10}/> after #{String(cause.seq)}</button>}
        </span>
      </li>;
    })}</ol>
  </div></>;
}

function laneOf(lanes: Lane[], e: MissionEvent): number {
  const i = lanes.findIndex(l => l.match(e));
  return i < 0 ? lanes.length - 1 : i;
}

/** Every message between the mission's agents, one thread per pair, with who sent what. */
export function MissionMessages({ mission, now, post, postTarget }: { postTarget: string; mission: Mission; now: number; post(text: string, tasks: string[], replyTo: string): Promise<unknown> }) {
  const threads = useMemo(() => messageThreads(mission.messages.filter(m => m.kind !== 'board')), [mission.messages]);
  const open = useOpenConversation();
  const [text, setText] = useState('');
  const [tasks, setTasks] = useState<string[]>([]);
  const [sending, setSending] = useState(false);
  const [reply, setReply] = useState('');
  const input = useRef<HTMLTextAreaElement>(null);
  const posts = mission.messages.filter(m => m.kind === 'board');
  const byId = new Map(posts.map(m => [m.id, m]));
  const target = useRef<HTMLElement>(null);
  const found = byId.has(postTarget);
  useEffect(() => { if (found) target.current?.focus(); }, [found, postTarget]);
  const groups = new Map<string, typeof posts>();
  for (const m of [...posts].reverse()) {
    let root = m;
    while (root.replyTo && byId.has(root.replyTo)) {
      const parent = byId.get(root.replyTo)!;
      if (parent.seq >= root.seq) break;
      root = parent;
    }
    const key = root.replyTo || root.id;
    const group = groups.get(key) || [];
    group.push(m);
    groups.set(key, group);
  }
  const available = mission.tasks.filter(t => !['done', 'accepted', 'canceled'].includes(t.status));
  const selected = tasks.filter(id => available.some(t => t.id === id));
  return <div className="mission-messages">
    {!mission.canceled && <form className="mission-form" onSubmit={async e => {
      e.preventDefault();
      if (sending || !text.trim()) return;
      setSending(true);
      try { await post(text.trim(), selected, reply); setText(''); setReply(''); }
      catch { /* MissionBoard displays the Runner error and preserves the draft. */ }
      finally { setSending(false); }
    }}>
      <fieldset disabled={sending}><legend>Notify tasks</legend>{available.map(t => <label key={t.id}><input type="checkbox" checked={selected.includes(t.id)} onChange={e => setTasks(e.target.checked ? [...selected, t.id] : selected.filter(id => id !== t.id))}/>{t.title}</label>)}</fieldset>
      {reply && <p>Replying to #{String(byId.get(reply)?.seq || reply)} <button type="button" disabled={sending} onClick={() => setReply('')}>Cancel reply</button></p>}
      <label>Mission message<textarea ref={input} disabled={sending} value={text} onChange={e => setText(e.target.value)}/></label>
      <button disabled={sending || !text.trim()}>{reply ? 'Post reply' : 'Post message'}</button>
    </form>}
    {postTarget && !found && <p role="status">This post is outside the current discussion history.</p>}
    {[...groups.entries()].reverse().map(([key, group]) => <section className="board-thread" key={key} aria-label="Board discussion">
      {group.map(m => <article key={m.id} ref={m.id === postTarget ? target : undefined} tabIndex={-1}>
        <strong>{m.fromConversationId ? m.fromLabel : 'You'} · #{String(m.seq)}</strong>
        {m.replyTo && <small> · Reply to {byId.has(m.replyTo) ? '#' + String(byId.get(m.replyTo)!.seq) : m.replyTo}</small>}
        <p>{m.text}</p>
        <ul>{m.recipients.map(r => <li key={r.taskId || r.conversationId}>{r.label || mission.tasks.find(t => t.id === r.taskId)?.title || r.taskId || 'Orchestrator'} · {r.status}</li>)}</ul>
        {!mission.canceled && <button type="button" disabled={sending} onClick={() => { setReply(m.id); setTasks([]); input.current?.focus(); }}>Reply</button>}
      </article>)}
    </section>)}
    {threads.map(t => <section key={t.key} className="message-thread" aria-label={`${t.a.label} and ${t.b.label}`}>
    <h5><button type="button" className="link-button" onClick={() => open(t.a.conversation)}>{t.a.label}</button><Icon name="send" size={11}/><button type="button" className="link-button" onClick={() => open(t.b.conversation)}>{t.b.label}</button><span>{t.messages.length}</span></h5>
    <ol>{t.messages.map(m => <li key={m.id} className={`thread-message kind-${m.kind}${m.fromConversationId === t.a.conversation ? ' side-a' : ' side-b'}`}>
      <span className="thread-from">{m.fromLabel || 'Agent'}{m.kind === 'report' && <b> reported</b>}<time>{ago(m.atUnixMillis, now)}</time></span>
      <p>{m.text}</p>
    </li>)}</ol>
  </section>)}</div>;
}

/** Who leased which paths, and where agents' changes met. */
export function MissionLeases({ mission }: { mission: Mission }) {
  const title = (id: string) => mission.tasks.find(t => t.id === id)?.title || id;
  return <div className="mission-leases">
    <h5>Leases <span>advisory: nothing is locked</span></h5>
    {!mission.leases.length ? <p className="mission-muted">No leases. An agent claims the paths its task will change with <code>lazybox lease claim &lt;path&gt; [--exclusive]</code>.</p>
      : <table><thead><tr><th>Path</th><th>Mode</th><th>Task</th><th>Until</th></tr></thead><tbody>{mission.leases.map(l => <tr key={l.id}>
        <td><code>{l.path}</code></td><td><span className={`lease-mode mode-${l.mode}`}>{l.mode}</span></td><td title={l.reason}>{l.taskTitle}</td><td>{new Date(Number(l.expiresAtUnixMillis)).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}</td>
      </tr>)}</tbody></table>}
    <h5>Overlaps <span>seen after each turn, from what each agent changed</span></h5>
    {!mission.overlaps.length ? <p className="mission-muted">None so far.</p>
      : <ul className="overlap-list">{mission.overlaps.map((o, i) => <li key={i}><Icon name="alert" size={12}/><span><b>{o.taskIds.map(title).join(' and ')}</b> {o.kind === 'lease' ? 'met in an exclusive lease:' : 'both changed'} {o.paths.map(p => <code key={p}>{p}</code>)}</span></li>)}</ul>}
    <p className="mission-muted">Overlaps are flagged, never blocked: the orchestrator is told and decides to sequence, merge or hand off.</p>
  </div>;
}
