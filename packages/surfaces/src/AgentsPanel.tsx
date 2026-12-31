import { NoteInbox } from './WorkspaceNote';
import { useNoteInbox } from './workspace-notes';
import { useTrackedItems } from './useTrackedPulls';
import { Conductor } from './Conductor';
import { agentHighlight } from './agent-highlight';
import './agent-highlight.css';
import { useEffect, useLayoutEffect, useMemo, useRef, useState, type FocusEvent, type KeyboardEvent } from 'react';
import type { Collection, Session } from '@lazybox/protocol';
import type { ViewStateStore } from '@lazybox/platform';
import { Icon } from './Icons';
import { AttentionIcon, LiveText } from './Inbox';
import { conversationDetails, conversationName } from './conversation-model';
import { brokenRepositories, healthBadgeTitle } from './workspace-health';
import { ageLabel, attentionOrder, type AttentionState, attentionTitle, conversationKey, seenMark, type Attention } from './attention';
import { AgentCatchUp } from './AgentCatchUp';
import { selectSubagent } from './SubagentHost';
import { catchUpRows, eligibleAgent, matchesFilter, agentSections, isPinned, lineageLabel, sidebarSubagents, metaLine, nestByLineage, visibleRows, type Grouping } from './agents-model';
import { useRunner } from './RunnerContext';
import { RunnerBadge, RunnerScope, useMergedInbox, useRunnerActionHosts, useRunnerDirectory } from './RunnerDirectory';
import { healthLabel, rowTarget, type RunnerRow } from './runner-directory';
import { readPreference, writePreference } from './view-state';
import { contextMenu } from './ContextMenu';
import { peekProps } from './peek-model';
import { InlineConversationRename, useConversationActions } from './ConversationActions';
import { conversationRowGestures, useAgentsFocusRequests } from './conversation-requests';
import { LiveIndicator } from './LiveIndicator';
import { GitHubInboxSections, useGitHubInboxCount } from './Mailbox';
import { PullRequestInboxSection, usePullInboxCount } from './PullRequestInbox';
import type { ViewTarget } from './workspace-model';
import { ImplementationComparison } from './ImplementationComparison';
import './agents-panel.css';

const read = <T,>(store: ViewStateStore | undefined, name: string, fallback: T): T => { try { const value = JSON.parse(readPreference(store, name) || 'null'); return value ?? fallback; } catch { return fallback; } };
const write = (store: ViewStateStore | undefined, name: string, value: unknown) => { try { writePreference(store, name, JSON.stringify(value)); } catch { /* a convenience */ } };
type Scope = AttentionState | 'inbox' | 'pinned' | 'highlights' | 'unfinished' | 'supervised' | undefined;
const strings = (value: unknown) => Array.isArray(value) ? value.filter((key): key is string => typeof key === 'string') : [];

/**
 * Agents: every conversation across workspaces, most urgent first (needs you,
 * failed, ready for review, working, done), always on screen under
 * Workspaces. Pins are the Runner's, so the phone shows them too; a
 * conversation's running sub-agents nest under it. Type to filter; j/k move,
 * Enter opens, Space peeks, p pins, m marks read, F2 renames, → shows
 * sub-agents, / filters.
 */
export function AgentsPanel({ collections, target, viewState, onShowSession }: { collections: Collection[]; target: ViewTarget; viewState?: ViewStateStore; onShowSession?(target: ViewTarget): void }) {
  // Every Runner the window shows, most urgent first across them; each row acts on its own Runner.
  const inbox = useMergedInbox();
  const directory = useRunnerDirectory();
  const { api, info, refresh } = useRunner();
  const [savedGrouping, setGrouping] = useState<Grouping>(() => { const value = read<string>(viewState, 'agents.grouping', 'priority'); return value === 'workspace' || value === 'runner' || value === 'recent' ? value : 'priority'; });
  const grouping: Grouping = savedGrouping === 'runner' && !inbox.multi ? 'priority' : savedGrouping;
  const [folded, setFolded] = useState<string[]>(() => strings(read<unknown>(viewState, 'agents.folded', ['idle'])));
  const [expanded, setExpanded] = useState<string[]>([]);
  const [catchingUp, catchUp] = useState(false);

  const [conducting, conduct] = useState(false);
  const [comparing, compare] = useState(false);
  const [filter, setFilter] = useState('');
  const [scope, changeScope] = useState<Scope>(() => {
    const saved = read<string>(viewState, 'agents.view', '');
    if (saved === 'working' || saved === 'inbox') return saved;
    return !saved && read(viewState, 'agents.runningOnly', false) ? 'working' : undefined;
  });
  const setScope = (next: Scope) => {
    changeScope(next);
    if (!next || next === 'working' || next === 'inbox') write(viewState, 'agents.view', next || 'all');
  };
  const previous = useRef<{ scope: Scope; filter: string } | undefined>(undefined);
  const clearFilters = () => { setScope(undefined); setFilter(''); };
  const [renaming, setRenaming] = useState('');
  const panel = useRef<HTMLDivElement>(null), filterInput = useRef<HTMLInputElement>(null);
  const open = (row: RunnerRow) => onShowSession?.(row.runner === inbox.here ? { collectionId: row.session.collectionId, sessionId: row.session.id, commandId: '' } : rowTarget(row));
  const openChild = (row: RunnerRow, agentId: string) => {
    const owner = row.runner === inbox.here ? api : directory?.runners.find(runner => runner.id === row.runner)?.state?.api;
    if (owner) selectSubagent({ api: owner, sessionId: row.session.id, agentId });
    open(row);
  };
  const actions = useConversationActions({ onOpen: next => onShowSession?.(next) });
  // Another Runner's rows act through that Runner (its pins, renames, deletes).
  const others = useRunnerActionHosts(() => useConversationActions({ onOpen: next => onShowSession?.(next) }), value => value.dialogs);
  const actionsFor = (row: RunnerRow) => row.runner === inbox.here ? actions : others.get(row.runner);
  // Ages read in minutes: a tick every 30 s, and whenever the rows change.
  const [now, setNow] = useState(Date.now);
  useEffect(() => { const timer = setInterval(() => setNow(Date.now()), 30_000); return () => clearInterval(timer); }, []);
  useEffect(() => { setNow(Date.now()); }, [inbox.rows]);
  const collectionsOf = (row: Attention) => !row.runner || row.runner === inbox.here ? collections : directory?.runners.find(value => value.id === row.runner)?.collections || [];
  const runnerName = (row: Attention) => directory?.runners.find(value => value.id === row.runner)?.label || 'Runner';
  const workspace = (row: Attention) => collectionsOf(row).find(value => value.id === row.session.collectionId)?.name || (row.session.collectionId ? 'Unavailable workspace' : 'No workspace');
  const queue = useMemo(() => catchUpRows(inbox.rows).filter(row => matchesFilter(row, workspace(row), filter)), [inbox, filter, collections, directory?.runners]);
  const matches = useMemo(() => agentSections(inbox, grouping, workspace, filter, runnerName), [inbox, grouping, collections, filter, directory?.runners]);
  // Count the same rows the list can display, once each, including pins.
  const counts = useMemo(() => {
    const result: Record<AttentionState, number> = { working: 0, waiting: 0, unknown: 0, idle: 0, failed: 0, review: 0, 'needs-input': 0 };
    for (const section of matches) for (const row of section.rows) result[row.state]++;
    return result;
  }, [matches]);
  const highlights = useMemo(() => {
    const result = new Map<string, NonNullable<ReturnType<typeof agentHighlight>>>();
    for (const section of matches) for (const row of section.rows) {
      const highlight = agentHighlight(row.session.lastMessage || '');
      if (highlight) result.set(row.key, highlight);
    }
    return result;
  }, [matches]);
  const unfinished = useMemo(() => new Set(matches.flatMap(section => section.rows
    .filter(row => row.state === 'review' && (row.session.checklistProgress?.open || (row.session.followThrough?.state && row.session.followThrough.state !== 'done')))
    .map(row => row.key))), [matches]);
  const supervised = useMemo(() => new Set(matches.flatMap(section => section.rows.filter(({session}) =>
    session.followThrough?.supervised || session.followThrough?.workspacePaused).map(row => row.key))), [matches]);
  const sections = useMemo(() => {
    if (!scope) return matches;
    if (scope === 'inbox') return queue.length ? [{ id: 'inbox', title: 'Inbox', rows: queue }] : [];
    const include = (row: Attention) => {
      switch (scope) {
        case 'pinned': return isPinned(row.session);
        case 'supervised': return supervised.has(row.key);
        case 'highlights': return highlights.has(row.key);
        case 'unfinished': return unfinished.has(row.key);
        default: return row.state === scope;
      }
    };
    return matches.map(section => ({ ...section, rows: section.rows.filter(include) })).filter(section => section.rows.length);
  }, [scope, matches, highlights, unfinished, supervised, queue]);
  const filtering = !!filter.trim() || !!scope;
  // While filtering every match shows: a folded section would hide what was asked for.
  const closed = filtering ? [] : folded;

  // Pins kept in this window before the Runner kept them move to the Runner, once.
  const migrated = useRef(false);
  useEffect(() => {
    if (migrated.current || !info) return;
    migrated.current = true;
    const local = strings(read<unknown>(viewState, 'agents.pinned', []));
    if (!local.length) return;
    const sessions = info.sessions.filter(session => local.includes(conversationKey(session)) && !isPinned(session));
    void Promise.allSettled(sessions.map(session => api.pinConversation({ sessionId: session.id, pinned: true }))).then(results => {
      if (results.every(result => result.status === 'fulfilled')) write(viewState, 'agents.pinned', []);
      refresh();
    });
  }, [info, api, refresh, viewState]);

  const toggleFold = (id: string) => { const next = folded.includes(id) ? folded.filter(value => value !== id) : [...folded, id]; setFolded(next); write(viewState, 'agents.folded', next); };
  const toggleExpanded = (key: string, show = !expanded.includes(key)) => setExpanded(list => show ? [...new Set([...list, key])] : list.filter(value => value !== key));
  const choose = (next: Grouping) => { setGrouping(next); write(viewState, 'agents.grouping', next); };
  const displayed = useMemo(() => visibleRows(sections, filtering ? [] : folded), [sections, filtering, folded]);
  const unread = displayed.filter(row => row.unread && row.state !== 'needs-input');
  const [receipt, setReceipt] = useState<{ count: number; undo(): void }>();
  const markAll = () => {
    const undo = inbox.mark(unread.map(row => ({ key: row.key, at: seenMark(row) })), crypto.randomUUID());
    setReceipt({ count: unread.length, undo });
  };
  useEffect(() => {
    if (!receipt) return;
    const timer = setTimeout(() => setReceipt(undefined), 10000);
    return () => clearTimeout(timer);
  }, [receipt]);
  const rowOf = (key?: string) => inbox.rows.find(row => row.key === key);
  const rowsByKey = useMemo(() => new Map(inbox.rows.map(row => [row.key, row])), [inbox.rows]);
  const runnerRow = (row: Attention) => ({ ...row, runner: rowsByKey.get(row.key)?.runner || inbox.here });
  const focusable = () => [...panel.current?.querySelectorAll<HTMLElement>('.agent-row, .agent-subagent') || []];
  const focusFirst = () => { const first = panel.current?.querySelector<HTMLElement>('.agent-row'); (first || filterInput.current)?.focus({ preventScroll: false }); first?.scrollIntoView({ block: 'nearest' }); };
  const [focusRequest, requestFocus] = useState(0);
  const showInbox = (resetSearch = true) => {
    if (scope !== 'inbox') previous.current = { scope, filter };
    // The header is a temporary jump. Only choosing the view itself changes the preference.
    if (resetSearch) changeScope('inbox');
    else setScope('inbox');
    if (resetSearch) setFilter('');
    requestFocus(n => n + 1);
  };
  useAgentsFocusRequests(showInbox);
  useLayoutEffect(() => { if (focusRequest) focusFirst(); }, [focusRequest]);

  // A row that moves to another group (pinned, or its state changed) is a new
  // element there, and the focus it had is lost with the old one: it goes to
  // the new one, or, when that group is folded, to the row that was next. Only
  // that loss counts: focus moved or left by the person, even while the change
  // is on its way, stays where they put it.
  const focused = useRef<{ element: HTMLElement; key: string; order: string[] } | undefined>(undefined);
  const itemsIn = (root: HTMLElement) => [...root.querySelectorAll<HTMLElement>('[data-key]')];
  const rowFocus = (event: FocusEvent<HTMLElement>) => {
    const key = event.target.matches('.agent-row, .agent-tools button, .agent-subagents-toggle, .agent-subagent') ? event.target.closest<HTMLElement>('[data-key]')?.dataset.key : undefined;
    focused.current = key && panel.current ? { element: event.target, key, order: itemsIn(panel.current).map(item => item.dataset.key!) } : undefined;
  };
  const rowBlur = (event: FocusEvent<HTMLElement>) => {
    // The window losing its focus blurs the row too, which keeps its own: it is still the document's active element.
    // Some engines also blur an element as it is removed; that one is read after the render that removed it.
    const left = event.target;
    queueMicrotask(() => { if (left.isConnected && left.ownerDocument.activeElement !== left && focused.current?.element === left) focused.current = undefined; });
  };
  useLayoutEffect(() => {
    const was = focused.current;
    if (!was || !panel.current) return;
    const items = itemsIn(panel.current);
    if (was.element.isConnected) { was.order = items.map(item => item.dataset.key!); return; }
    focused.current = undefined;
    const doc = panel.current.ownerDocument;
    if (doc.activeElement && doc.activeElement !== doc.body) return;
    const find = (key?: string) => items.find(item => item.dataset.key === key);
    const at = was.order.indexOf(was.key), { element } = was;
    const item = find(was.key);
    const same = element.matches('.agent-subagent') ? [...item?.querySelectorAll<HTMLElement>('.agent-subagent') || []].find(other => other.dataset.agent === element.dataset.agent)
      : element.matches('.agent-subagents-toggle') ? item?.querySelector<HTMLElement>('.agent-subagents-toggle') : undefined;
    const near = item || [...was.order.slice(at + 1), ...was.order.slice(0, at).reverse()].map(find).find(Boolean);
    // The button pressed with the pointer does not scroll the list to the row.
    (same || near?.querySelector<HTMLElement>('.agent-row'))?.focus({ preventScroll: element.matches('.agent-tools button') });
  });

  const keyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (event.metaKey || event.ctrlKey || event.altKey) return;
    const element = event.target as HTMLElement;
    if (event.key === 'Escape' && (scope || filter) && !renaming) {
      event.preventDefault(); event.stopPropagation();
      if (scope === 'inbox' && !filter && previous.current) {
        setScope(previous.current.scope); setFilter(previous.current.filter); previous.current = undefined;
      } else if (scope === 'inbox') setFilter('');
      else clearFilters();
      filterInput.current?.focus(); return;
    }
    if (element === filterInput.current) {
      if (event.key === 'ArrowDown') { event.preventDefault(); focusFirst(); }
      else if (event.key === 'Enter') { event.preventDefault(); const first = visibleRows(sections, closed)[0]; if (first) open(runnerRow(first)); }
      return;
    }
    if (element.matches('input,textarea,select')) return;
    const rows = focusable(), index = rows.indexOf(document.activeElement as HTMLElement);
    const step = ({ j: 1, ArrowDown: 1, k: -1, ArrowUp: -1 } as Record<string, number>)[event.key];
    if (step) { event.preventDefault(); const next = rows[Math.max(0, Math.min(rows.length - 1, index < 0 ? 0 : index + step))]; next?.focus(); next?.scrollIntoView({ block: 'nearest' }); return; }
    if (event.key === 'Home' || event.key === 'End') { event.preventDefault(); (event.key === 'Home' ? rows[0] : rows.at(-1))?.focus(); return; }
    if (event.key === '/') { event.preventDefault(); filterInput.current?.focus(); return; }
    const key = element.closest<HTMLElement>('[data-key]')?.dataset.key, row = rowOf(key), acts = row && actionsFor(row);
    if (!row || !acts) return;
    if (event.key === 'p') { event.preventDefault(); void acts.pin(row.session); }
    else if (event.key === 'm') { if (acts.unread(row.session)) { event.preventDefault(); acts.markRead(row.session); } }
    else if (event.key === 'F2') { event.preventDefault(); setRenaming(row.key); }
    else if (event.key === 'ArrowRight' && sidebarSubagents(row.session).total) { event.preventDefault(); toggleExpanded(row.key, true); }
    else if (event.key === 'ArrowLeft') { event.preventDefault(); toggleExpanded(row.key, false); element.closest<HTMLElement>('[data-key]')?.querySelector<HTMLElement>('.agent-row')?.focus(); }
  };

  const waiting = counts['needs-input'];
  const visibleCount = sections.reduce((sum, section) => sum + section.rows.length, 0);
  const reminders = useNoteInbox(collections, useTrackedItems().links);
  const pulls = usePullInboxCount(), github = useGitHubInboxCount();
  const summary = filtering ? `${visibleCount} of ${inbox.rows.filter(eligibleAgent).length}` : waiting ? `${waiting} waiting` : queue.length ? `${queue.length} to review` : pulls ? `${pulls} ${pulls === 1 ? 'pull request' : 'pull requests'} to look at` : github ? `${github} GitHub items` : reminders.length ? reminders.length + (reminders.length === 1 ? ' workspace reminder' : ' workspace reminders') : inbox.rows.length ? 'Nothing needs you' : '';
  const showExtras = !filter.trim() && (!scope || scope === 'inbox');
  const displayedKeys = new Set(displayed.map(row => row.key));
  const preview = queue.filter(row => displayedKeys.has(row.key));
  const allCount = matches.reduce((sum, section) => sum + section.rows.length, 0);
  const markLabel = `Mark ${unread.length} visible ${unread.length === 1 ? 'update' : 'updates'} as read`;
  return <div ref={panel} className="agents-panel" onKeyDown={keyDown} onFocus={rowFocus} onBlur={rowBlur} data-peek-list>
    <div className="agent-views" role="group" aria-label="Agent views">
      <button aria-label={`Agent inbox (${queue.length})`} aria-pressed={scope === 'inbox'} onClick={() => showInbox(false)}>Inbox <strong>{queue.length}</strong></button>
      <button aria-label={`Running (${counts.working})`} aria-pressed={scope === 'working'} onClick={() => setScope(scope === 'working' ? undefined : 'working')}><span>Running</span> <strong>{counts.working}</strong></button>
      <button aria-pressed={!scope} onClick={() => setScope(undefined)}>All <strong>{allCount}</strong></button>
    </div>
    <header className="agents-heading">
      <label className="agents-filter">
        <Icon name="search" size={13}/>
        <input ref={filterInput} type="search" aria-label="Filter agents" placeholder="Search agents" autoComplete="off" spellCheck={false} value={filter} onChange={event => setFilter(event.target.value)}/>
        {filter && <button type="button" className="icon-button agents-filter-clear" aria-label="Clear filter" title="Clear (Esc)" onClick={() => { setFilter(''); filterInput.current?.focus(); }}><Icon name="close" size={11}/></button>}
      </label>
      <label className="agent-scope" title="Filter by status or pins">
        <Icon name="sliders" size={15}/>
        <select aria-label="Filter by agent status" value={scope || ''} onChange={event => event.target.value === 'inbox' ? showInbox(false) : setScope((event.target.value || undefined) as Scope)}>
          <option value="">All conversations</option>
          <option value="inbox">Inbox ({queue.length})</option>
          <option value="pinned">Pinned</option>
          {attentionOrder.map(state => <option key={state} value={state}>{attentionTitle[state]} ({counts[state]})</option>)}
          <option value="unfinished">Unfinished</option><option value="highlights">Highlights</option><option value="supervised">Supervised</option>
        </select>
      </label>
      {onShowSession && <button className="icon-button" title="Preview unread updates" aria-label="Preview unread updates" disabled={!preview.length} onClick={() => catchUp(true)}><Icon name="eye" size={15}/></button>}
      <button className="icon-button" aria-label="Conductor" title="Conductor · Coordinate by repository" onClick={() => conduct(true)}><Icon name="subagent" size={15}/></button>
      {conducting && <Conductor store={viewState} close={() => conduct(false)}/>}
      <button className="icon-button" title="Compare implementations" aria-label="Compare implementations" onClick={() => compare(true)}><Icon name="columns" size={14}/></button>
      {comparing && <ImplementationComparison collections={collections} close={() => compare(false)}
        open={s => onShowSession?.({ collectionId: s.collectionId, sessionId: s.id, commandId: '' })}/>}
      <button className="icon-button agents-mark-all" aria-label={markLabel} title={markLabel} disabled={!unread.length} onClick={markAll}><Icon name="checkAll" size={14}/></button>
    </header>
    {scope !== 'inbox' && <div className="agents-toolbar">
      <div className="agents-grouping" role="group" aria-label="Group agents">
        <button aria-pressed={grouping === 'priority'} onClick={() => choose('priority')}>Priority</button>
        <button aria-pressed={grouping === 'recent'} onClick={() => choose('recent')}>Recent</button>
        <button aria-pressed={grouping === 'workspace'} onClick={() => choose('workspace')}>{inbox.multi ? 'Workspace' : 'By workspace'}</button>
        {inbox.multi && <button aria-pressed={grouping === 'runner'} onClick={() => choose('runner')}>Runner</button>}
      </div>
      <span className="agents-summary" title={summary} role="status" data-urgent={waiting > 0 || undefined}>{summary}</span>
    </div>}
    {scope && scope !== 'working' && scope !== 'inbox' && <button className="agent-reset" onClick={() => setScope(undefined)}>{attentionTitle[scope as AttentionState] || scope} ×</button>}
    {receipt && <div className="agent-receipt" role="status">{receipt.count} marked read
      <button onClick={() => { receipt.undo(); setReceipt(undefined); }}>Undo</button>
    </div>}
    <div className="agents-list">
    {scope !== 'working' && scope !== 'inbox' && <div className="agent-shortcuts">
    {(supervised.size > 0 || scope === 'supervised') && <button type="button" className="agents-unfinished"
      aria-pressed={scope === 'supervised'} onClick={() => setScope(scope === 'supervised' ? undefined : 'supervised')}>
      <Icon name="checklist" size={13}/>{supervised.size} supervised
      <span>{scope === 'supervised' ? 'Show all' : 'Filter'}</span>
    </button>}
    {(unfinished.size > 0 || scope === 'unfinished') && <button type="button" className="agents-unfinished"
      aria-pressed={scope === 'unfinished'} onClick={() => setScope(scope === 'unfinished' ? undefined : 'unfinished')}>
      <Icon name="checklist" size={13}/>{unfinished.size} unfinished
      <span>{scope === 'unfinished' ? 'Show all' : 'Filter'}</span>
    </button>}
    {(highlights.size > 0 || scope === 'highlights') && <button type="button" className="agents-highlights"
      aria-pressed={scope === 'highlights'} onClick={() => setScope(scope === 'highlights' ? undefined : 'highlights')}>
      <Icon name="sparkle" size={12}/>{highlights.size} {highlights.size === 1 ? 'highlight' : 'highlights'}
      <span>{scope === 'highlights' ? 'Show all' : 'Filter'}</span>
    </button>}
    </div>}
    {catchingUp && <AgentCatchUp rows={preview} now={now} offline={inbox.offline.length}
      location={row => inbox.multi ? workspace(row) + ' · ' + runnerName(row) : workspace(row)}
      close={() => catchUp(false)} open={open} mark={row => inbox.mark([{ key: row.key, at: seenMark(row) }])}/>}
    {showExtras && onShowSession && <NoteInbox rows={reminders} open={collectionId => onShowSession({ collectionId, sessionId: '', commandId: '' })}/>}
    {showExtras && onShowSession && <PullRequestInboxSection collections={collections} onOpen={onShowSession}/>}
    {showExtras && onShowSession && <GitHubInboxSections collections={collections} onOpen={onShowSession}/>}
    {inbox.offline.map(row => <p key={row.id} className="agents-runner-offline" role="status" data-health={row.health}><RunnerBadge runner={row.id}/>{healthLabel[row.health]}. Its agents show here again once it answers.</p>)}
    {!inbox.rows.length && !filtering && <div className="agents-empty"><Icon name="activity" size={20}/><p>Agents from every workspace show up here, the ones that need you first.</p></div>}
    {scope === 'inbox' && !filter.trim() && !visibleCount && !pulls && !github && !reminders.length && <div className="agents-empty"><Icon name="checkAll" size={18}/><p>No pending requests or unread updates on connected runners.</p><button onClick={clearFilters}>View all agents</button></div>}
    {filtering && !(scope === 'inbox' && !filter.trim()) && !visibleCount && <div className="agents-empty"><p>{scope === 'working' && !filter.trim() ? 'No agents running.' : scope ? "No conversations match these filters." : <>No agent matches “{filter.trim()}”.</>}</p><button onClick={clearFilters}>Clear filter</button></div>}
    {sections.map(section => {
      const shut = closed.includes(section.id);
      return <section key={section.id} className="agents-group" data-group={section.id} aria-label={section.title}>
        {scope !== 'inbox' && <button disabled={filtering} className="agents-group-title" aria-expanded={!shut} title={shut ? `Show ${section.title}` : `Fold ${section.title}`} onClick={() => toggleFold(section.id)}>
          <Icon name="chevron" size={11}/>
          {section.state ? <AttentionIcon state={section.state} size={12}/> : section.id === 'pinned' ? <span className="agents-group-pin" aria-hidden="true"><Icon name="pin" size={11}/></span> : null}
          <span className="agents-group-name">{section.title}</span><b>{section.rows.length}</b>
        </button>}
        {!shut && <ul>{(scope === 'inbox' || grouping === 'recent' ? section.rows.map(row => ({ row, depth: 0 })) : nestByLineage(section.rows)).map(({ row: listed, depth }) => {
          const row = runnerRow(listed), acts = actionsFor(row), elsewhere = row.runner !== inbox.here;
          const profiles = elsewhere ? directory?.runners.find(runner => runner.id === row.runner)?.state?.info?.profiles : info?.profiles;
          const details = conversationDetails(row.session, profiles || [], false);
          const title = conversationName(row.session), pinned = isPinned(row.session), dot = row.unread && row.state !== 'needs-input';
          const collection = collectionsOf(row).find(item => item.id === row.session.collectionId);
          const highlight = row.state === 'review' || row.state === 'idle' ? highlights.get(row.key) : undefined;
          const broken = brokenRepositories(collection);
          const warning = collection?.ownershipUncertain ? 'Check workspace ownership' : broken.length ? healthBadgeTitle(broken) : collection?.error;
          const { rows: subagents, active, label: childLabel, limitNote } = sidebarSubagents(row.session);
          const open_ = expanded.includes(row.key);
          const lineage = row.session.lineage, from = depth ? '' : lineageLabel(row.session);
          return <li key={row.key} data-key={row.key} data-state={row.state} data-unread={dot || undefined} data-pinned={pinned || undefined} data-depth={depth || undefined}
            data-runner={inbox.multi ? row.runner : undefined}
            onContextMenu={contextMenu('conversation', () => actionsFor(row)?.items(row.session, { rename: () => setRenaming(row.key) }) || [], { sessionId: row.session.id, workspaceId: row.session.collectionId }, `Conversation ${title}`)}>
            {renaming === row.key
              ? <div className="agent-renaming"><AttentionIcon state={row.state} size={14}/><RunnerScope runner={row.runner} here={!elsewhere}><InlineConversationRename session={row.session} onDone={() => { setRenaming(''); requestAnimationFrame(() => panel.current?.querySelector<HTMLElement>(`[data-key="${CSS.escape(row.key)}"] .agent-row`)?.focus()); }}/></RunnerScope></div>
              : <button className="agent-row" {...peekProps({ kind: 'conversation', sessionId: row.session.id, workspaceId: row.session.collectionId, title: row.session.title, ...(inbox.multi ? { runner: row.runner } : {}) })}
                  aria-current={!elsewhere && row.session.id === target.sessionId ? 'true' : undefined} title={[title, conversationDetails(row.session, profiles || []), row.line].filter(Boolean).join('\n')}
                  {...(elsewhere ? { onClick: () => open(row) } : conversationRowGestures({ collectionId: row.session.collectionId, sessionId: row.session.id, commandId: '' }, () => open(row)))}>
                  <span className="agent-mark">{row.state === 'working' ? <LiveIndicator tone="busy"/> : <AttentionIcon state={row.state} size={14}/>}{dot && <i className="unread-dot"/>}</span>
                  <span className="sr-only">{attentionTitle[row.state]}{dot ? ', unread' : ''}{pinned ? ', pinned' : ''}: </span>
                  <span className="agent-main">
                    <span className="agent-title"><strong>{title}</strong>{pinned && section.id !== 'pinned' && <span className="agent-pinned" aria-hidden="true"><Icon name="pin" size={10}/></span>}
                      {depth > 0 && <span className="agent-role agent-lineage" title={lineageLabel(row.session)}>{lineage?.role || 'agent'}</span>}</span>
                    {warning && <span className="agent-workspace-warning" title={warning}><Icon name="alert" size={11}/> {warning}</span>}
                    {from && <span className="agent-lineage" title={lineageLabel(row.session)}><Icon name="subagent" size={10}/>{from}</span>}
                    <span className="agent-meta" data-unfinished={unfinished.has(row.key) || undefined}>{inbox.multi && (scope === 'inbox' || grouping !== 'runner') && <RunnerBadge runner={row.runner}/>}{scope === 'supervised' && row.session.followThrough?.reason && !row.session.busy ? <span>{row.reason} · {ageLabel(Number(row.session.followThrough.changedAtUnixMillis),now)}</span> : row.state === 'working' ? <>{grouping !== 'workspace' && <span className="agent-workspace">{workspace(row)}</span>}<LiveText session={row.session} subagentsShown={active > 0}/></> : <span>{metaLine(row.reason === 'Turn ended' && row.line && details ? { ...row, reason: details } : row, workspace(row), scope === 'inbox' || grouping !== 'workspace' || section.id === 'pinned')}</span>}</span>
                    {highlight ? <span className="agent-highlight-preview" title={highlight.summary}><span className="agent-highlight-label" data-agent-highlight={highlight.tone}>{highlight.label}</span><span>{highlight.summary}</span></span> : (grouping === 'recent' || row.state !== 'working') && row.state !== 'needs-input' && row.state !== 'failed' && row.line && <span className="agent-recent-line">{row.line}</span>}
                  </span>
                  <time className="agent-age" title={row.at ? new Date(row.at).toLocaleString() : undefined} dateTime={row.at ? new Date(row.at).toISOString() : undefined}>{ageLabel(row.at, now)}</time>
                </button>}
            {renaming !== row.key && <span className="agent-tools">
              {dot && <button className="icon-button agent-seen" tabIndex={-1} aria-label={`Mark ${title} as read`} title="Mark as read (m)" onClick={() => acts?.markRead(row.session)}><Icon name="check" size={12}/></button>}
              <button className="icon-button agent-pin" tabIndex={-1} aria-pressed={pinned} aria-label={`${pinned ? 'Unpin' : 'Pin'} ${title}`} title={pinned ? 'Unpin (p)' : 'Pin to the top (p)'} disabled={!acts} onClick={() => void acts?.pin(row.session)}><Icon name="pin" size={12}/></button>
            </span>}
            {subagents.length > 0 && <button className="agent-subagents-toggle" aria-expanded={open_} onClick={() => toggleExpanded(row.key)} title={open_ ? 'Hide sub-agents (←)' : 'Show sub-agents (→)'}>
              <Icon name={open_ ? 'chevron' : 'chevronRight'} size={10}/><Icon name="subagent" size={11}/>{childLabel}
            </button>}
            {open_ && subagents.length > 0 && <ul className="agent-subagents" aria-label={`Sub-agents of ${title}`}>{limitNote && <li className="agent-subagent-limit">{limitNote}</li>}{subagents.map(agent =>
              <li key={agent.id}><button className="agent-subagent" data-agent={agent.id} data-status={agent.status} title={`${agent.name}\n${agent.detail}`} onClick={() => openChild(row, agent.id)}>
                <LiveIndicator tone={agent.tone}/><span className="agent-subagent-name">{agent.name}</span><span className="agent-subagent-detail">{agent.detail}</span>{agent.since > 0 && <time>{ageLabel(agent.since, now)}</time>}
              </button></li>)}</ul>}
          </li>;
        })}</ul>}
      </section>;
    })}
    </div>
    {actions.dialogs}
    {others.hosts}
  </div>;
}
