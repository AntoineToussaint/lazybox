import { showToast } from './toasts';
import { closeOthersLine } from './conversation-batch';
import { CloseOthersOffer } from './CloseOthers';
import { imeKey, useKeyboardAction } from './keyboard';
import { canEditPrompt, canRestartPrompt } from './transcript-model';
import { ActivityTime, exactTime, localDay, validActivityTime } from './ActivityTime';
import type { OpenModifiers } from './file-links';
import { Fragment, memo, type ReactNode, useContext, useEffect, useMemo, useRef, useState } from 'react';
import type { HandoffMessage } from './ConversationHandoff';
import { contextMenu, copyText, showContextMenuFor, type ContextMenuContext } from './ContextMenu';
import type { MenuItem } from './context-menu-model';
import { messageItems, messageRole, promptBefore, type MessageMenuDetail } from './chat-context-menu';
import { SnippetChip, useSnippetParts } from './SnippetPrompt';
import { RichContent } from './RichContent';
import { CardBox, TextViewer } from './AttachmentBox';
import { SentAttachments } from './AttachmentThumbnail';
import './message-list.css';
import type { FileLink } from './file-reference';
import type { TranscriptMessage } from './transcript-model';
import type { ReplayProgress } from './transcript-cache';
import { switchedLine } from './subscription-model';
import { useCheckpointUI, type CheckpointScope } from './TurnCheckpoints';
import { MessageArtifactActions } from './MessageArtifactActions';
import { SubagentCard } from './SubagentCard';
import { ACTIVITY_LABELS, useResponseDetails } from './activity-detail';
import { ToolLineContext, ToolLines } from './ToolLine';
import { ACTIVITY_DETAILS, turnActivity, type ActivityDetail, type ToolEntry, type TurnCache } from './tool-lines';
import { AnsweredLine } from './RequestCards';
import { Icon } from './Icons';
import { ReviewAlert, ReviewCard, ReviewExchange } from './ReviewLauncher';
import { InlineRuns, RunMessageContext } from './code-runs';
import { TerminalHandoffCard } from './TerminalHandoffCard';
import { RestartMark, RunnerNoticeLine, SystemEvent } from './SystemEvents';
import { isSystemEvent } from './system-events';
import { LineageLine } from './AgentMessages';
import { splitItemContext } from './item-context';
import { QuotedItemChip } from './WorkItems';
import { McpServersCard } from './McpServersCard';
import { RememberChipSlot } from './RememberChip';

const ownName = (id: string) => id;
/** The start of a message, for its accessible name. */
const ownSummary = (text: string) => { const line = text.trim().replace(/\s+/g, ' '); return line.length > 80 ? `${line.slice(0, 79)}…` : line; };

/**
 * A message's words; in one the person sent, an issue it carries (quoted by
 * the Runner as external content) shows as the issue's chip, which opens to
 * exactly what the agent received.
 */
function PersonText({ text, quoted, onOpenFile }: { text: string; quoted: boolean; onOpenFile?(reference: FileLink, how: OpenModifiers): void }) {
  const parts = quoted ? splitItemContext(text) : undefined;
  const findings = quoted && !parts && /^(?:Please address this review comment|Please address these (\d+) review comments) on the workspace’s changes\./.exec(text);
  const [open, setOpen] = useState(false);
  const snippets = useSnippetParts(quoted && !parts && !findings ? text : '');
  if (findings && text.includes('\n\n### 1. ')) {
    const count = findings[1] || '1';
    const title = count === '1' ? '1 review comment' : count + ' review comments';
    return <><CardBox icon="review" variant="sent" title={title} subtitle="Review findings" label={'Open ' + title} onOpen={() => setOpen(true)}/>
      {open && <TextViewer name={title} text={text} language="Markdown" details="Review findings" onClose={() => setOpen(false)}/>}</>;
  }
  if (snippets) return <>{snippets.map((part, i) => typeof part === 'string'
    ? <RichContent key={i} text={part} onOpenFile={onOpenFile}/>
    : <SnippetChip key={i} snippet={part}/>)}</>;
  if (!parts) return <RichContent text={text} onOpenFile={onOpenFile}/>;
  return <>
    {parts.before && <RichContent text={parts.before} onOpenFile={onOpenFile}/>}
    <QuotedItemChip item={parts.item}/>
    {parts.after && <RichContent text={parts.after} onOpenFile={onOpenFile}/>}
  </>;
}

type MessageMenu = (context: ContextMenuContext<MessageMenuDetail>) => MenuItem[];
const MessageRow = memo(function MessageRow({ latestReply, message: m, agentName, onOpenFile, nameFor = ownName, sessionId = '', menu, turn, turnControl, editor, alwaysShowTime }: { latestReply: boolean; message: TranscriptMessage; /** Stands in for the message's text while the person edits it. */ editor?: ReactNode; agentName: string; onOpenFile?(reference: FileLink, how: OpenModifiers): void; nameFor?(id: string): string; sessionId?: string; menu?: MessageMenu; turnControl?: ReactNode; alwaysShowTime?: boolean; /** Quiet: every tool call of the turn this run of calls opens. */ turn?: ToolEntry[] }) {
  if (m.type === 'switched' && m.switched) return <div className="subscription-switched" role="note"><span>{switchedLine(m.switched, nameFor)}</span></div>;
  if (m.type === 'subagent' && m.agentId) return <div className="subagent-anchor" data-message-id={m.id}><SubagentCard id={m.agentId}/></div>;
  if (m.type === 'tools') return m.tools ? <ToolLines entries={m.tools} turn={turn}/> : null;
  if (m.type === 'answered' && m.answered) return <AnsweredLine note={m.answered}/>;
  if (m.type === 'command' && m.mcp) return <div className="mcp-card-anchor" data-message-id={m.id}><McpServersCard list={m.mcp} sessionId={sessionId} agentName={agentName}/></div>;
  if (m.type === 'command' && m.link) return <div className="command-line" role="note" data-message-id={m.id}><Icon name="external" size={12}/><span>{m.text} · <a href={m.link.url} target="_blank" rel="noreferrer">{m.link.label}</a></span></div>;
  if (m.type === 'command') return <div className="command-line" role="note" data-message-id={m.id}><Icon name="check" size={12}/><span>{m.text}</span></div>;
  // A turn Send now stopped: one quiet line, not an error.
  if (m.type === 'stopped') return <div className="command-line stopped-line" role="note" data-message-id={m.id}><Icon name="stop" size={12}/><span>{m.text}</span></div>;
  if (m.origin) return <SystemEvent message={m} agentName={agentName} onOpenFile={onOpenFile} onContextMenu={menu && contextMenu<MessageMenuDetail>('message', menu, { message: m, role: messageRole(m), sessionId }, 'Message actions')}/>;
  if (m.terminalHandoff) return <TerminalHandoffCard messageId={m.id} key={m.terminalHandoff.id} handoff={m.terminalHandoff}/>;
  if (m.type === 'notice') return <RunnerNoticeLine message={m}/>;
  if (m.type === 'operation_accepted' && m.command) return <div className="command-line command-sent" role="note" data-message-id={m.id} title="You ran this command" onContextMenu={menu && contextMenu<MessageMenuDetail>('message', menu, { message: m, role: messageRole(m), sessionId }, 'Message actions')}><Icon name="chevronRight" size={12}/><code>{m.text.trim()}</code></div>;
  if (m.type === 'review' && m.review) return <div className="review-card-anchor" data-message-id={m.id}><ReviewCard data={m.review}/></div>;
  if (m.type === 'exchange') return <ReviewExchange text={m.text} id={m.id}/>;
  if (m.type === 'lineage' && m.lineage) return <LineageLine message={m} note={m.lineage}/>;
  if (m.type === 'review-alert') return <ReviewAlert text={m.text} id={m.id} note={m.review}/>;
  if (m.type === 'reattached') return <RestartMark message={m}/>;
  // The person's own message needs no name over it: it is theirs (screen readers still hear "You").
  // The conversation header identifies the main agent. Sub-agents and system events have their own cards.
  const own = m.type === 'operation_accepted';
  const reply = m.type === 'message_delta';
  const at = validActivityTime(m.at) ? m.at : undefined;
  const context = m.promptContext;
  const info = own ? [agentName, at ? exactTime(at) : 'Acceptance time unreported', 'Model: ' + (m.promptModel || 'Unreported'),
    'Last reported context: ' + (context ? context.used.toLocaleString() + (context.capacity ? ' / ' + context.capacity.toLocaleString() : '') + ' tokens' : 'Unreported')].filter(Boolean).join(' · ') : undefined;
  return <article title={info} className={'message ' + m.type} data-message-id={m.id} data-time-visible={alwaysShowTime || undefined} aria-label={own ? `You${m.delegationRequested ? ', sub-agent requested' : m.steered ? ', steered' : ''}: ${ownSummary(m.text)}` : undefined}
    onContextMenu={menu && contextMenu<MessageMenuDetail>('message', menu, { message: m, role: messageRole(m), sessionId }, 'Message actions')}>
    {/* A message steered into a running turn says so, where it reached the agent. */}
    {own
      ? <>{m.steered && <span className="message-tag" title={`Given to ${agentName} inside its running turn`}>{m.delegationRequested ? 'sub-agent requested' : 'steered'}</span>}
          <div className="message-byline">{at !== undefined && <ActivityTime at={at} className="prompt-sent-time" description={info}/>} <details className="prompt-metadata" onKeyDown={event => {
            if (event.key === 'Escape' && event.currentTarget.open) {
              event.currentTarget.open = false;
              event.currentTarget.querySelector('summary')?.focus();
              event.stopPropagation();
            }
          }}><summary aria-label="Prompt details">Details</summary><p>{info}</p></details> {turnControl}{m.text && <button type="button" className="icon-button message-copy" aria-label="Copy message" title="Copy message" onClick={() => void copyText(m.text, 'Copied message')}><Icon name="copy" size={14}/></button>}</div></>
      : (!reply || at !== undefined) && <div className="message-byline">
        {!reply && <span className="eyebrow">{m.type === 'failure' ? 'Stopped' : agentName}</span>}
        {reply && at !== undefined && <ActivityTime at={at} className="message-time"/>}
      </div>}
    {/* Only an agent's own words offer to run their commands. */}
    {editor ? editor : m.type === 'message_delta' ? <RunMessageContext.Provider value={m}><RichContent agentReply text={m.text} onOpenFile={onOpenFile}/><InlineRuns messageId={m.id}/></RunMessageContext.Provider> : <PersonText text={m.text} quoted={m.type === 'operation_accepted'} onOpenFile={onOpenFile}/>}
    {m.files?.length ? <SentAttachments files={m.files}/> : null}
    {/* What the provider said, for whoever reports it: never the line itself. */}
    {m.type === 'failure' && m.detail ? <details className="failure-detail"><summary>Details</summary><pre>{m.detail}</pre></details> : null}
    {latestReply && reply && closeOthersLine(m.text) && <CloseOthersOffer/>}
    {reply && menu && m.text.trim() && <div className="reply-actions">
      <button type="button" className="icon-button reply-more" aria-label="More reply actions" aria-haspopup="menu"
        title="More reply actions" onClick={event => showContextMenuFor(event.currentTarget, event.detail === 0)}><Icon name="more" size={15}/></button>
    </div>}
    <MessageArtifactActions message={m}/>
  </article>;
});

/**
 * One of the person's messages being edited, where it stands. Sending
 * replaces it and everything after it (AgentWindow `editMessage`); Enter
 * sends, Shift+Enter breaks the line, Escape gives up. Sending cannot be
 * undone, so it never sends the message unchanged, nor anything but what the
 * field shows.
 */
function PromptEditor({ id, drafts, text, onCancel, onSubmit }: { id: string; drafts: Map<string, string>; text: string; onCancel(): void; onSubmit(text: string): Promise<void> }) {
  const [initial] = useState(() => drafts.get(id) ?? text);
  const [draft, setDraft] = useState(initial);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  // The caret starts after the text, once.
  const field = useRef<HTMLTextAreaElement>(null);
  useEffect(() => { const area = field.current; if (area) { area.focus(); area.setSelectionRange(area.value.length, area.value.length); } }, []);
  // A field's line breaks are always \n, whatever the message's are (a paste or a file can bring \r\n).
  const plain = (value: string) => value.replace(/\r\n?/g, '\n').trim();
  const unchanged = (value: string) => plain(value) === plain(text);
  const submit = async () => {
    if (busy) return;
    // What the person sees is what goes, whatever this render holds.
    const shown = field.current?.value ?? draft;
    if (!shown.trim()) return;
    if (plain(shown) !== plain(draft)) setDraft(shown);
    if (unchanged(shown)) { setError('Nothing was sent: the message has not changed. Edit it, or cancel.'); return; }
    setBusy(true); setError('');
    try { await onSubmit(shown); }
    catch (failure) { setError(failure instanceof Error ? failure.message : String(failure)); setBusy(false); }
  };
  return <form className="prompt-editor" onSubmit={event => { event.preventDefault(); void submit(); }}>
    {/* The browser owns the live edit. Transcript renders must not restore a
        stale draft between a native edit and its input event. */}
    <textarea aria-label="Edit message" ref={field} disabled={busy} defaultValue={initial} rows={Math.min(12, Math.max(2, draft.split('\n').length))}
      onChange={event => {
        const value = event.target.value;
        if (value === text.replace(/\r\n?/g, '\n')) drafts.delete(id);
        else drafts.set(id, value);
        setDraft(value); setError('');
      }}
      onKeyDown={event => {
        // An input method's own keys: the Enter that accepts its text sends nothing, its Escape closes nothing.
        if (imeKey(event.nativeEvent)) return;
        if (event.key === 'Escape') { event.stopPropagation(); if (!busy) onCancel(); }
        else if (event.key === 'Enter' && !event.shiftKey) { event.preventDefault(); void submit(); }
      }}/>
    {error && <p className="prompt-editor-error" role="alert">{error}</p>}
    <div className="prompt-editor-actions">
      <small>Sending replaces this message and removes what came after it from the conversation. Files are not changed.</small>
      <button type="button" disabled={busy} onClick={onCancel}>Cancel</button>
      <button type="submit" className="primary" disabled={busy || !draft.trim() || unchanged(draft)} title={unchanged(draft) ? 'Change the message to send it' : undefined}>{busy ? 'Sending…' : 'Send'}</button>
    </div>
  </form>;
}

/**
 * The latest `visible` messages of a conversation. Only that tail is mounted:
 * opening a long conversation renders what is on screen, and earlier history
 * is added as the reader scrolls toward it. A render of the window that hosts
 * it (a keystroke in the composer) does not touch the rows.
 */
export const MessageList = memo(function MessageList({ messages, visible, end: requestedEnd = messages.length, agentName, onOpenFile, onShowEarlier, nameFor, checkpoints, sessionId, conversationId, onReveal, onHandoff, onBranch, onOpinion, onEdit, editComposer, editBlocked, revealForEdit, editKey, detail = 'verbose', loadingEarlier = false, alwaysShowTime }: { messages: TranscriptMessage[]; visible: number; end?: number; agentName: string; onOpenFile?(reference: FileLink, how: OpenModifiers): void; onShowEarlier(): void; /** A subscription's name by profile ID, for switch lines. */ nameFor?(id: string): string; checkpoints?: CheckpointScope; /** The conversation, for Quote in reply. */ sessionId?: string; conversationId: string; /** Scroll a message into view, mounting earlier history when needed. */ onReveal?(id: string): void; onHandoff?(message: HandoffMessage): void; onOpinion?(text:string): void; onBranch?(message: TranscriptMessage, sideQuestion?: boolean): void; /** Replace a delivered message and continue from it. */ editComposer?: React.RefObject<HTMLTextAreaElement | null>; editBlocked?: string; revealForEdit?(id: string): () => void; editKey?: string; onEdit?(message: TranscriptMessage, text: string): Promise<void>; /** How much tool activity to show. */ detail?: ActivityDetail; /** Only the latest turns are in: the earlier history is being read (transcript `partial`). */ loadingEarlier?: boolean; alwaysShowTime?: boolean }) {
  const end = Math.min(requestedEnd, messages.length);
  const hidden = Math.max(0, end - visible);
  const checkpoint = useCheckpointUI(messages, checkpoints);
  // A rewind reuses cursor IDs. Only the original operation may resume a draft.
  const drafts = useRef(new Map<string, string>()).current;
  const sendingEdits = useRef(new Set<string>()).current;
  const [editState, setEdit] = useState<{operationId: string; restore?: () => void}>();
  const editing = editState?.operationId;
  useEffect(() => {
    if (!editing) return;
    const index = messages.findIndex(m => m.operationId === editing && canEditPrompt(m));
    // Once the editor unmounts, its old ID must not block the next edit.
    if (!onEdit || index < 0) {
      drafts.delete(editing);
      setEdit(undefined);
    } else if (index < hidden || index >= end) {
      if (drafts.has(editing) && !sendingEdits.has(editing)) showToast({ id: 'edit-last', tone: 'info', title: 'Draft kept. Choose Edit on that message to resume.' });
      setEdit(undefined);
    }
  }, [editing, messages, onEdit, hidden, end, drafts, sendingEdits]);
  // Check eligibility after selecting the latest prompt. Skipping a steer or
  // a queued turn here could rewind to an older prompt and remove the new one.
  const lastPrompt = messages.findLast(m => m.type === 'operation_accepted' && !m.origin);
  useKeyboardAction('chat.edit-last', () => {
    const reason = editBlocked || (editComposer?.current?.value ? 'Clear the message box before editing a sent message.'
      : editing ? 'Finish editing the open message first.' : '');
    if (reason || !lastPrompt || !canEditPrompt(lastPrompt)) {
      showToast({ id: 'edit-last', tone: 'info', title: reason || 'The last message cannot be edited.' });
      return;
    }
    setEdit({ operationId: lastPrompt.operationId, restore: revealForEdit?.(lastPrompt.id) });
  }, () => !!onEdit && !!editComposer?.current && document.activeElement === editComposer.current);
  const latest = useRef({ messages, checkpoint, onReveal, onHandoff, onBranch, onOpinion, onEdit });
  latest.current = { messages, checkpoint, onReveal, onHandoff, onBranch, onOpinion, onEdit };
  const [menu] = useState<MessageMenu>(() => (context: ContextMenuContext<MessageMenuDetail>) => {
    const { messages, checkpoint, onReveal, onHandoff, onBranch, onOpinion, onEdit } = latest.current;
    const { message, role } = context.detail;
    const id = message.id;
    const retry = role === 'user' && canRestartPrompt(message);
    const fork = role === 'agent' && !!message.turnId;
    const actions = checkpoint.items(id);
    if (onEdit && role === 'user' && canEditPrompt(message)) actions.push({ label: 'Edit message', run: () => setEdit({ operationId: message.operationId }) });
    if (onBranch && (retry || fork)) actions.push({
      label: retry ? 'Edit and restart here…' : 'Fork after this turn…',
      run: () => onBranch(message),
    });
    if (fork && onBranch) actions.push({ label: 'Ask a side question…', run: () => onBranch(message, true) });
    if (onOpinion && role !== 'notice' && message.text.trim()) {
      const selection = context.selectionInside && context.selection;
      actions.push({label: 'Second opinion…', icon: 'sparkle', run: () => onOpinion(selection || message.text)});
    }
    return messageItems(context, { prompt: promptBefore(messages, id), onReveal, onHandoff, turn: actions });
  });
  // Quiet: a turn's calls are one line, on its first run of calls.
  const turnCache = useRef<TurnCache>(new Map());
  const scope = useContext(ToolLineContext);
  const overrides = useResponseDetails(conversationId);
  const responseModes = useMemo(() => {
    const result = new Map<string, ActivityDetail | 'hidden'>();
    let mode: ActivityDetail | 'hidden' | undefined;
    let turnId = '';
    let start = hidden;
    while (start > 0 && (messages[start].type !== 'operation_accepted' || messages[start].steered)) start--;
    for (let i = start; i < end; i++) {
      const m = messages[i];
      if (m.type === 'operation_accepted' && !m.steered) {
        mode = overrides.read(m.operationId || m.id) || undefined;
        turnId = m.turnId;
      }
      if (!mode || (m.type !== 'tools' && m.type !== 'message_delta')) continue;
      if (turnId && m.turnId && turnId !== m.turnId) { mode = undefined; continue; }
      turnId ||= m.turnId;
      result.set(m.id, mode);
    }
    return result;
  }, [messages, overrides, hidden, end]);
  const hasQuietResponse = useMemo(() => Array.from(responseModes.values()).includes('quiet'), [responseModes]);
  const quiet = detail === 'quiet' || hasQuietResponse;
  const turns = useMemo(() => quiet ? turnActivity(messages, turnCache.current, hidden) : undefined, [messages, quiet, hidden]);
  const days = useMemo(() => messageDays(messages, hidden, end), [messages, hidden, end]);
  const latestMessage = messages.findLast(m => m.type === 'operation_accepted' || m.type === 'message_delta');
  const row = (m: TranscriptMessage) => {
    const mode = responseModes.get(m.id);
    const control = m.type === 'operation_accepted' && !m.steered && !m.command && !m.origin && <select aria-label="Response detail for this prompt" value={overrides.read(m.operationId || m.id)} onChange={e => {
      const value = e.currentTarget.value as ActivityDetail | 'hidden' | '';
      overrides.choose(m.operationId || m.id, value);
    }}>
      <option value="">Session · {ACTIVITY_LABELS[detail].label}</option>
      {ACTIVITY_DETAILS.map(level => <option key={level} value={level}>{ACTIVITY_LABELS[level].label}</option>)}
      <option value="hidden">Hide response</option>
    </select>;
    if (mode === 'hidden') return <Fragment key={m.id}>{checkpoint.marker(m.id)}</Fragment>;
    // Editing happens where the message is; a restart starts a conversation of its own from it.
    const edit = onEdit && canEditPrompt(m) && editing !== m.operationId && <button type="button" className="prompt-edit" aria-label="Edit message" title={m === lastPrompt && editKey ? `Edit last message from the empty message box · ${editKey}` : 'Edit this message and continue the conversation from here'} onClick={() => setEdit({ operationId: m.operationId })}><Icon name="pencil" size={11}/>Edit</button>;
    const editor = onEdit && editing && editing === m.operationId && canEditPrompt(m) ? <PromptEditor key={editing} id={editing} drafts={drafts} text={m.text}
      onCancel={() => {
        drafts.delete(editing);
        setEdit(undefined);
        if (editState?.restore) { editState.restore(); editComposer?.current?.focus({ preventScroll: true }); }
      }}
      onSubmit={async text => {
        sendingEdits.add(editing);
        try {
          await onEdit(m, text);
          // The revised prompt and everything after it leave the active timeline.
          for (const prompt of messages.slice(messages.indexOf(m))) {
            if (prompt.operationId) drafts.delete(prompt.operationId);
          }
          setEdit(current => current?.operationId === editing ? undefined : current);
        } finally {
          sendingEdits.delete(editing);
        }
      }}/> : undefined;
    const content = <MessageRow latestReply={m === latestMessage} editor={editor} turnControl={m.type === 'operation_accepted' && <>{control}{edit}{onBranch && canRestartPrompt(m) && <button type="button" className="text-button" onClick={() => onBranch(m)}>Restart from here…</button>}</>} message={m} agentName={agentName} onOpenFile={onOpenFile} nameFor={nameFor} sessionId={sessionId} menu={menu} turn={turns?.get(m.id)} alwaysShowTime={alwaysShowTime}/>;
    // Under the person's own message: "Remember?" when it states a lasting rule.
    const chip = m.type === 'operation_accepted' && !m.origin && !m.command && (!editing || editing !== m.operationId) && <RememberChipSlot operationId={m.operationId}/>;
    return <Fragment key={m.id}>{mode && m.type === 'tools'
      ? <ToolLineContext.Provider value={{ ...scope, detail: mode }}>{content}</ToolLineContext.Provider>
      : content}{chip}{checkpoint.marker(m.id)}</Fragment>;
  };
  return <>
    {hidden > 0 && <button type="button" className="show-earlier" onClick={onShowEarlier}>Show earlier messages <small>{hidden.toLocaleString()} more</small></button>}
    {!hidden && loadingEarlier && messages.length > 0 && <div className="earlier-loading" role="status">Loading earlier messages…</div>}
    {days.flatMap(({ day, runs }) => {
      const first = runs[0];
      const firstId = Array.isArray(first) ? first[0].id : first.id;
      return [
        day && <div key={`day:${firstId}`} className="message-day" role="separator" aria-label={day}>{day}</div>,
        ...runs.map(run => Array.isArray(run)
          ? <div key={`events:${run[0].id}`} className="system-event-group" role="group" aria-label={`${run.length} events from Lazybox`}>{run.map(row)}</div>
          : row(run)),
      ];
    })}
    {checkpoint.overlay}
  </>;
});

/** Local calendar days, with consecutive Lazybox events grouped within each day. */
function messageDays(messages: readonly TranscriptMessage[], from: number, end: number) {
  type Run = TranscriptMessage | TranscriptMessage[];
  const out: { day: string; runs: Run[] }[] = [];
  let current = { day: '', runs: [] as Run[] };
  let run: TranscriptMessage[] = [];
  const flush = () => { if (run.length > 1) current.runs.push(run); else if (run.length) current.runs.push(run[0]); run = []; };
  for (let i = from; i < end; i++) {
    const message = messages[i];
    const day = validActivityTime(message.at) ? localDay(message.at) : current.day;
    if (current.day !== day) {
      flush();
      if (current.runs.length) out.push(current);
      current = { day, runs: [] };
    }
    if (isSystemEvent(message)) { run.push(message); continue; }
    flush(); current.runs.push(message);
  }
  flush();
  if (current.runs.length) out.push(current);
  return out;
}

/** Opening a conversation: how much of its history has arrived, when the Runner says. */
export function ConversationLoading({ replay }: { replay?: ReplayProgress }) {
  const share = replay && replay.total > 0 ? Math.min(1, replay.loaded / replay.total) : undefined;
  return <div className="conversation-loading" role="status">
    <span>Loading conversation…{share !== undefined && ` ${Math.floor(share * 100)}%`}</span>
    {share !== undefined && <progress max={replay!.total} value={replay!.loaded} aria-label="Conversation history loaded"/>}
  </div>;
}
