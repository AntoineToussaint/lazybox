import { useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import type { RunnerClient } from '@lazybox/client-core';
import type { Session } from '@lazybox/protocol';
import type { OpenModifiers } from './file-links';
import type { FileLink } from './file-reference';
import { ConversationSourceContext, currentConversationSource } from './conversation-source';
import { humanError } from './human-error';
import type { HandoffMessage, OpenHandoffConversation } from './ConversationHandoff';
import { LiveHandoffs, useLiveHandoffs, waitingPrompt } from './TerminalHandoffCard';
import { ConversationLoading, MessageList } from './MessageList';
import { canCloseFrom } from './conversation-batch';
import { MessageScopeProvider } from './MessageArtifactActions';
import { useFileLinkTracking } from './FileArtifactActions';
import { revealMessage, useRevealRequests, type RevealMessageRequest } from './artifact-events';
import { useBackgroundRunning } from './SubagentTray';
import { PinnedPrompt, PromptNavigator } from './PromptNavigator';
import { RequestCard } from './session-parts';
import { LiveEditLines, ToolLineContext } from './ToolLine';
import { latestPlanId, type ActivityDetail } from './tool-lines';
import { exitFault, faultSentence, transportFault } from './subscription-model';
import type { useChatScroll } from './useChatScroll';
import type { TerminalHandoff, TranscriptMessage } from './transcript-model';
import type { useTranscript } from './useTranscript';
import { PanelShownContext } from './useAttention';
import { RememberChipsContext } from './RememberChip';
import { chipsByMessage } from './remember-chip-model';

type ChatScroll = ReturnType<typeof useChatScroll>;
type Transcript = ReturnType<typeof useTranscript>;

/**
 * The conversation pane: the prompt navigator on its edge, the messages and
 * the agent's pending requests (and a subscription limit) in the scrolling pane, and a way back to the
 * latest message once the reader scrolled away from it.
 */
export function MessageArea({ api, session, sessionID, transcript, scroll, spoken, agentName, limited, onContinueTurn, nameFor, onOpenFile, onError, onHandoff, onOpenHandoff, onBranch, onOpinion, onEdit, editComposer, editBlocked, editKey, subscription, enableFullAccess, detail = 'quiet', alwaysShowTime }: {
  api: RunnerClient;
  alwaysShowTime?: boolean;
  session?: Session;
  sessionID: string;
  transcript: Transcript;
  scroll: ChatScroll;
  /** Something was said: a conversation that only saw Runner restarts is still empty. */
  spoken: boolean;
  agentName: string;
  /** At a subscription limit: the limit card stands in for the fault. */
  limited: boolean;
  onContinueTurn?: () => Promise<boolean>;
  /** A subscription's name by profile ID, for switch lines. */
  nameFor(id: string): string;
  onOpenFile?(reference: FileLink, how: OpenModifiers): void;
  onError(message: string): void;
  onHandoff?(message: HandoffMessage): void;
  enableFullAccess?(exitPlanRequestId?: string): Promise<boolean>;
  onOpinion?(text:string): void;
  onBranch?(message: TranscriptMessage, sideQuestion?: boolean): void;
  /** Replace one of the person's messages, and the conversation after it, with a revised one. */
  editComposer?: React.RefObject<HTMLTextAreaElement | null>;
  editBlocked?: string;
  editKey?: string;
  onEdit?(message: TranscriptMessage, text: string): Promise<void>;
  onOpenHandoff?: OpenHandoffConversation;
  /** The subscription limit card and switch dialog, after the requests. */
  subscription?: ReactNode;
  /** How much of the agent's tool activity to show. */
  detail?: ActivityDetail;
}) {
  const conversation = transcript.messages;
  const approvals = (session?.pending ?? []).filter(request => request.type === 'terminal_handoff').map(request => ({
    waiting: false, requestId: request.requestId,
    messageId: conversation.findLast(message => message.terminalHandoff?.id === request.requestId)?.id,
  }));
  const running = conversation.flatMap(({ id, terminalHandoff: handoff }) =>
    handoff?.status === 'running' && handoff.terminalId ? [{ id, handoff }] : []);
  // Track the latest interactive command even after it exits. Device sign-ins
  // often print a URL without ever asking for keyboard input.
  const latest = conversation.findLast(message => message.terminalHandoff?.terminalId &&
    ['running', 'finished'].includes(message.terminalHandoff.status));
  const handoff = latest?.terminalHandoff;
  const tracked = running.map(item => item.handoff);
  if (handoff?.status === 'finished') tracked.push(handoff);
  const { live, opened, openTerminal } = useLiveHandoffs(api, tracked);
  const [seenOutput, setSeenOutput] = useState('');
  for (const { id, handoff } of running) {
    const terminal = live.get(handoff.terminalId!);
    if (terminal && opened.get(terminal.id) !== terminal.offset && waitingPrompt(terminal) && !approvals.some(item => item.requestId === handoff.id)) {
      approvals.push({ waiting: true, requestId: handoff.id, messageId: id });
    }
  }
  const terminal = handoff?.terminalId && live.get(handoff.terminalId);
  const finished = handoff?.status === 'finished' || !!terminal && terminal.done;
  const shortcut = terminal && (!finished || seenOutput !== terminal.id) && !approvals.length ? latest : undefined;
  async function revealTerminalRequest(messageId: string, waiting: boolean) {
    if (!waiting) return scroll.revealMessage(messageId);
    const item = running.find(item => item.id === messageId);
    if (item) await open(item.handoff, true);
  }
  async function open(target: TerminalHandoff, requirePrompt: boolean) {
    try {
      const shown = await openTerminal(target, requirePrompt);
      if (!requirePrompt && !shown) onError('This terminal is no longer available.');
      if (shown && !requirePrompt && finished && target.terminalId) setSeenOutput(target.terminalId);
    } catch (error) { onError(humanError(error)); }
  }
  const approvalIds = JSON.stringify([...approvals.map(request => request.messageId), shortcut?.id]);
  const [visibleApprovals, setVisibleApprovals] = useState<string[]>([]);
  useEffect(() => {
    const pane = scroll.paneRef.current;
    const visible = new Set<string>();
    setVisibleApprovals([]);
    if (!pane) return;
    const observer = new IntersectionObserver(entries => {
      for (const entry of entries) {
        const id = (entry.target as HTMLElement).dataset.terminalDecision!;
        if (entry.intersectionRatio >= 1) visible.add(id); else visible.delete(id);
      }
      setVisibleApprovals([...visible]);
    }, { root: pane, threshold: 1 });
    for (const id of JSON.parse(approvalIds) as (string | null)[]) {
      const control = id && pane.querySelector(`[data-terminal-decision="${CSS.escape(id)}"]`);
      if (control) observer.observe(control);
    }
    return () => observer.disconnect();
  }, [approvalIds, scroll.paneRef, scroll.end, scroll.visibleMessages]);
  const offscreen = approvals.filter(request => !request.messageId || !visibleApprovals.includes(request.messageId));
  const showShortcut = shortcut && !visibleApprovals.includes(shortcut.id);
  // Artifact actions on agent messages, and "Open source message" from an artifact.
  const canCloseOthers = !!session && session.id === sessionID && canCloseFrom(session);
  const artifactScope = useMemo(() => session?.collectionId ? { canCloseOthers, collectionId: session.collectionId, sessionId: sessionID, conversationId: session.conversationId } : undefined, [canCloseOthers, session?.collectionId, session?.conversationId, sessionID]);
  // A file an agent named is tracked from its link, as from the Files tree.
  const fileTracking = useFileLinkTracking(artifactScope?.collectionId, scroll.paneRef);
  const shown = useContext(PanelShownContext);
  useRevealRequests(sessionID, shown && !transcript.loading && !transcript.partial && conversation.length > 0, scroll.revealMessage);
  const handoffWorkspace = session?.collectionId;
  // "Remember?" chips under the person's messages, as the session lists them.
  const chipList = session?.rememberChips;
  const rememberChips = useMemo(() => ({ chips: chipsByMessage(chipList), api, onError }), [chipList, api, onError]);
  const sourceHost = useRef({ api, handoffWorkspace, onOpenHandoff, onError });
  sourceHost.current = { api, handoffWorkspace, onOpenHandoff, onError };
  const openSource = useCallback(async (source: RevealMessageRequest) => {
    const { api, handoffWorkspace, onOpenHandoff, onError } = sourceHost.current;
    if (!handoffWorkspace || !onOpenHandoff) return;
    try {
      const original = await currentConversationSource(api, handoffWorkspace, source);
      const latest = sourceHost.current;
      if (latest.api !== api || latest.handoffWorkspace !== handoffWorkspace || !latest.onOpenHandoff) return;
      if (!original) {
        onError('The source message is unavailable in this workspace.');
        return;
      }
      if (latest.onOpenHandoff({ collectionId: handoffWorkspace, sessionId: original.sessionId, commandId: '' })) revealMessage(original);
      else onError('Could not open the source conversation here.');
    } catch (error) { onError('Could not open the source message. ' + humanError(error)); }
  }, []);
  // Coding turns are checkpointed: each gets a marker to show or revert its changes.
  const coding = !!session && (!session.purpose || session.purpose === 'coding');
  // Tool lines show paths relative to the conversation's folder, and open files.
  const latestPlan = useMemo(() => latestPlanId(conversation), [conversation]);
  const toolScope = useMemo(() => ({ root: session?.workingDirectory || '', onOpenFile, latestPlan, detail }), [session?.workingDirectory, onOpenFile, latestPlan, detail]);
  const checkpoints = useMemo(() => coding ? { sessionId: sessionID, workspaceId: session!.collectionId, busy: !!session!.busy, provider: session!.provider, profileId: session!.profileId } : undefined, [coding, sessionID, session?.collectionId, session?.busy, session?.provider, session?.profileId]);
  return <>
    <div className="messages-frame">
      <PinnedPrompt messages={spoken ? conversation : []} paneRef={scroll.paneRef} onReveal={scroll.revealMessage}/>
      <PromptNavigator messages={conversation} paneRef={scroll.paneRef} onReveal={scroll.revealMessage}/>
      <div className="messages" tabIndex={-1} ref={scroll.paneRef} onScroll={scroll.onScroll}>
        <div className="messages-content" ref={scroll.contentRef}>
          {transcript.loading && !conversation.length && <ConversationLoading replay={transcript.replay}/>}
          {!transcript.loading && !transcript.error && !spoken && <EmptyConversation agentName={agentName}/>}
          {/* Unmounted history keeps its height: the scrollbar covers the whole conversation. */}
          {spoken && <div className="history-space" aria-hidden="true" ref={scroll.beforeRef} style={{ height: scroll.before }}/>}
          <LiveHandoffs.Provider value={live}><MessageScopeProvider scope={artifactScope}><RememberChipsContext.Provider value={rememberChips}><ToolLineContext.Provider value={toolScope}><ConversationSourceContext.Provider value={onOpenHandoff && handoffWorkspace ? openSource : undefined}><MessageList conversationId={session?.conversationId || sessionID} key={session?.conversationId || sessionID} messages={spoken ? conversation : []} visible={scroll.visibleMessages} end={scroll.end} agentName={agentName} onOpenFile={onOpenFile} onShowEarlier={scroll.showEarlier} nameFor={nameFor} checkpoints={checkpoints} sessionId={sessionID} onReveal={scroll.revealMessage} onHandoff={onHandoff} onOpinion={onOpinion} onBranch={onBranch} onEdit={onEdit} editComposer={editComposer} editBlocked={editBlocked} revealForEdit={scroll.revealForEdit} editKey={editKey} detail={detail} alwaysShowTime={alwaysShowTime} loadingEarlier={transcript.partial && transcript.loading}/></ConversationSourceContext.Provider>{spoken && scroll.end >= conversation.length && <LiveEditLines edits={transcript.live?.edits}/>}</ToolLineContext.Provider></RememberChipsContext.Provider></MessageScopeProvider></LiveHandoffs.Provider>
          {scroll.end<conversation.length && <button type="button" className="show-earlier" onClick={scroll.showLater}>Show later messages</button>}
          {spoken && <div className="history-space" aria-hidden="true" ref={scroll.afterRef} style={{ height: scroll.after }}/>}
          {session?.fault && !limited && !(session.closed && session.fault === 'provider startup failed') && <FaultBanner key={JSON.stringify([sessionID, session.fault, conversation.findLast(message => message.type === 'failure')?.id])} onContinueTurn={onContinueTurn} api={api} session={session} sessionID={sessionID} onError={onError}/>}
          <PendingRequests enableFullAccess={enableFullAccess} api={api} session={session} sessionID={sessionID} agentName={agentName} onError={onError}/>
          {subscription}
        </div>
      </div>
      {(showShortcut || offscreen.length > 0 || (!scroll.followingLatest && conversation.length > 0)) && <div className="chat-scroll-actions">
        {showShortcut && handoff && <button type="button" onClick={() => void open(handoff, false)}>Show terminal{finished ? ' · finished' : ''}</button>}
        {offscreen.map(({ requestId, messageId, waiting }) => <button key={requestId} disabled={!messageId} onClick={() => messageId && void revealTerminalRequest(messageId, waiting)}>{waiting ? 'Terminal waiting for you' : messageId ? 'Review terminal request' : 'Loading terminal request…'}{approvals.length > 1 && ` ${approvals.findIndex(request => request.requestId === requestId) + 1}`}</button>)}
        {!scroll.followingLatest && <button className="jump-to-latest" onClick={scroll.jumpToLatest}>Jump to latest</button>}
      </div>}
    </div>
    {fileTracking.element}
  </>;
}

/**
 * Why the conversation cannot go on. It follows the Runner's fault, so it is
 * gone as soon as the Runner settles it (a re-adopted agent, Resume). A lost
 * stream offers Resume: the Runner re-attaches the live agent in place and
 * never starts a second one. An agent whose process exited offers it too:
 * its conversation goes on in a new process.
 */
function FaultBanner({ api, session, sessionID, onError, onContinueTurn }: { onContinueTurn?: () => Promise<boolean>; api: RunnerClient; session: Session; sessionID: string; onError(message: string): void }) {
  const running = useBackgroundRunning();
  const [continued, setContinued] = useState(false);
  const [resuming, setResuming] = useState(false);
  const resume = async () => {
    if (resuming) return;
    setResuming(true); onError('');
    try { await api.resumeSession({ sessionId: sessionID }); }
    catch (error) { onError(`Could not resume the conversation: ${error instanceof Error ? error.message : String(error)}`); }
    finally { setResuming(false); }
  };
  return <div className="error" role="alert">
    {continued ? <span role="status">Continuation sent.</span> : faultSentence(session.fault, running > 0)}
    {!continued && session.fault === 'unknown' && onContinueTurn && <button type="button" onClick={async () => { if (await onContinueTurn()) setContinued(true); }}>Continue from here</button>}
    {(transportFault(session.fault) || exitFault(session.fault)) && !session.closed && <button disabled={resuming} onClick={() => void resume()}>{resuming ? 'Resuming…' : 'Resume'}</button>}
  </div>;
}

function EmptyConversation({ agentName }: { agentName: string }) {
  return <div className="empty"><span>READY TO WORK</span><h2>What are we building?</h2><p>Send {agentName} a message to get started.</p></div>;
}

/** Questions and approvals the agent waits on, answered in place. */
function PendingRequests({ api, session, sessionID, agentName, onError, enableFullAccess }: { api: RunnerClient; enableFullAccess?(exitPlanRequestId?: string): Promise<boolean>; session?: Session; sessionID: string; agentName: string; onError(message: string): void }) {
  // Terminal handoffs have a dedicated transcript card and decision RPC.
  const pending = session?.pending.filter(request => request.type !== 'terminal_handoff');
  const count = pending?.length || 0;
  return <>{session && pending?.map((p, index) => <RequestCard workspace={session.collectionId} enableFullAccess={session.workflow !== 'plan' ? enableFullAccess :
    enableFullAccess && session.provider === 'claude' && p.type === 'approval' && p.text === 'ExitPlanMode' && (!p.agentId || p.agentId === 'root') ? () => enableFullAccess(p.requestId) : undefined} key={p.requestId} request={p} api={api} session={sessionID} onError={onError} root={session.workingDirectory} agentName={agentName} position={{ index, count }}/>)}</>;
}
