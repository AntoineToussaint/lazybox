import { withCommands } from './agent-status';
import { nextSendDecision } from './next-send';
import { workspaceSpeaker } from './voice/voice-floor';
import { Icon } from './Icons';
import { useDisplayDetail } from './display-detail';
import { ArtifactsChip } from './ArtifactCard';
import { DetachedArtifacts } from './DetachedArtifacts';
import { AppearanceSync } from './appearance/AppearanceSync';
import { LeaderMenu } from './LeaderMenu';
import { DetachedCommands } from './DetachedCommands';
import { PromptSnippets } from './SnippetPrompt';
import { SnippetPicker } from './SnippetPicker';
import { useKeyboardNavigation, useKeyboardAction, useKeymap, useMenuSnippet, type KeyHint } from './keyboard';
import { continueConversation, conversationReader, confirmMessage } from './transcript-cache';
import { useChatScroll } from './useChatScroll';
import { conversationPermissionLabel, permissionBlocked } from './slash-commands';
import { conversationModels, sessionAccountLabel, conversationProvider, conversationTitle, titleFromMessage, branchSummary } from './conversation-model';
import { useDeleteConversation } from './useDeleteConversation';
import { useFileOpener, type OpenModifiers } from './file-links';
import type { FileLink } from './file-reference';
import { useTranscript } from './useTranscript';
import { useLiveStatus } from './LiveIndicator';
import { useExtensions } from './useExtensions';
import { LessonReviewBar } from './LessonReview';
import { useRestartPreview } from './useRestartPreview';
import { RewindPicker } from './RewindPicker';
import { SecondOpinion } from './SecondOpinion';
import { PromptHistoryDialog } from './PromptHistoryDialog';
import { savePrompt } from './prompt-history';
import { isReviewSnippet, saveSnippetUse } from './snippet-usage';
import { useCallback, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState, type FormEvent } from 'react';
import { flushSync } from 'react-dom';
import { type CommandStatus, type Session } from '@lazybox/protocol';
import type { SurfaceTarget, ViewStateStore } from '@lazybox/platform';
import { readDraft, writeDraft } from './view-state';
import { RunnerProvider, useRunner, type RunnerConnection } from './RunnerContext';
import { AttentionScope, PanelShownContext, useMarkViewed } from './useAttention';
import { conversationName, currentSession } from './conversation-model';
import { useComposeRequests } from './compose';
import { hasAcceptedMessage, queuedMessages } from './transcript-model';
export type { RunnerConnection } from './RunnerContext';
import { CompletionBar } from './CompletionBar';
import { DeliveryVerdict } from './DeliveryVerdict';
import { useDeliveryOutcome } from './useDeliveryOutcome';
import './style.css';
import './chat-header.css';
import { awaitingFirstMessage } from './agent-status';
import { appendToDraft, composeRunMessage, useComposerOffers, useSharedRuns } from './command-runs';
import { useComposerDraft } from './useComposerDraft';
import { useComposerAttachments } from './useComposerAttachments';
import { usePromptRecall } from './usePromptRecall';
import { useSessionRefresh, useSessionWorkspace } from './useSessionPolling';
import { useFileDrop } from './useFileDrop';
import { NewSessionForm, useSessionLauncher, type ConversationCopy, type PendingLaunch } from './NewSessionForm';
import { agentTitle } from './providers';
import { ChatHeader, ChatStatus, SessionHeader, SessionInspection, WindowTopbar, type HeaderStats } from './ChatHeader';
import { showConversation, showReview } from './review-client';
import { ReviewChatButton, useChatReview } from './ReviewFromChat';
import { refreshWorkspaceReview } from './useWorkspaceReview';
import { TelemetryPanel } from './TelemetryPanel';
import { ToolActivity } from './ToolActivity';
import { BrowsingBadge } from './BrowserPanel';
import { useBrowserAutoShow } from './useBrowser';
import { ConversationTitle } from './ConversationTitle';
import { PermissionRestartPrompt, SessionLifecycleButton, SessionMenu, sessionMenuItems, withHandoff } from './SessionMenu';
import { conversationHandoffItems } from './handoff';
import { contextMenu } from './ContextMenu';
import { ResumeBar, TranscriptNotice } from './SessionNotices';
import { useSubagentHost } from './SubagentHost';
import { LiveBar, ActiveRuns } from './LiveBar';
import { QueuedMessages, queueTurnRunning, useQueuedDelivery } from './QueuedMessages';
import { SubagentContext } from './subagent-view';
import { BackgroundWorkButton, DelegationOverview, SubagentAttention } from './SubagentTray';
import { SubagentPanel } from './SubagentPanel';
import { ConversationHandoff, type HandoffMessage, type OpenHandoffConversation } from './ConversationHandoff';
import type { PanelTitle } from './PanelRegistry';
import { TaskNotes } from './TaskNotes';
import { TaskPicker } from './TaskPicker';
import { revealMessage } from './artifact-events';
import { continuationPrompt, recoveryDraft } from './continuation-prompt';
import { ConfirmDialog } from './ConfirmDialog';
import type { TranscriptMessage } from './transcript-model';
import { MessageArea } from './MessageArea';
import { ContinueElsewhereDialog, SubscriptionControls } from './SubscriptionSwitch';
import { Composer } from './Composer';
import { ComposerInfo } from './ComposerInfo';
import { ConsoleWindow, EventLog, SessionCommands } from './SessionCommands';
import { faultSentence, runningSubagents, sessionLimit, stoppedBy, subscriptionName, turnFault } from './subscription-model';
import { ACTIVITY_LABELS, ResponseDetailStore, CurrentChatContext, useConversationActivity } from './activity-detail';
import { bindings, displayBinding, useActions } from './actions';
import { CodeRunContext, CodeRuns, type RunActions } from './code-runs';
import { shellBlocksIn } from './code-run';
import { showMenuNotice } from './ContextMenu';
import { ReplyCommands } from './RichContent';
import { useSlashCommands } from './useSlashCommands';
import { showToast } from './toasts';
import { useReadAloudReplies, latestAgentReply } from './voice/useReadAloudReplies';
import { CatchMeUp } from './voice/CatchMeUp';
import { extensionHasGrant } from './extension-grants';
import { TalkControls } from './voice/TalkControls';
import { speakableText } from './voice/voice-model';
import { dictating, readAloud, voiceState, workspaceVoice } from './voice/voice-session';
import { ItemOriginChip } from './WorkItems';
import { humanError } from './human-error';
import { focusComposerOf, wantsComposerFocus } from './confirm-card';

const HANDOVER_NOTICE = 'Added the compact view of a terminal run. Review it, add what you want, and send.';

export type AgentWindowProps = {
  connection: RunnerConnection;
  purpose?: 'coding' | 'artifact' | 'help' | 'planning' | 'summary';
  artifactPin?: { artifactId: string; artifactVersion: number };
  assistantContext?: string;
  /** Initial choices. Starting a session always requires an explicit click. */
  agent?: 'claude' | 'codex';
  copy?: ConversationCopy;
  workingDirectory?: string;
  emptyWorkspace?: boolean;
  initialSessionId?: string;
  collectionId?: string;
  collectionName?: string;
  embedded?: boolean;
  showCommands?: boolean;
  allowStart?: boolean;
  /** Set only by an explicit Quick start action; never persisted. */
  autoStart?: boolean | import('./view-state').LaunchChoices;
  onLaunching?(pending?: PendingLaunch): void;
  onOpenChat?: () => void;
  initialCommandId?: string;
  initialCommandsOpen?: boolean;
  mode?: 'agent' | 'console';
  viewState?: ViewStateStore;
  onViewChange?: (target: SurfaceTarget) => void | Promise<void>;
  onOpenHandoff?: OpenHandoffConversation;
  onLessonFinished?(): void;
  onMissingSession?(sessionId: string, collectionId: string): void;
  onChatTitle?(title: PanelTitle): void;
  /** Text from a colocated panel, held until this chat’s draft is ready. */
  draftAddition?: { text: string; files?: File[] };
  onDraftAdded?(): void;
  onSessionChange?: (sessionId: string, collectionId?: string) => void;
  onOpenViewer?: (sessionId: string, commandId: string) => void | Promise<void>;
  /** Shows one of this conversation's managed commands in the host's command console. */
  onOpenCommand?: (commandId: string) => void;
  /** Brings the main window forward: the command palette here navigates there. */
  onFocusMain?: () => void;
  /** Shows this conversation's agent browser beside the chat (BrowserPanel.tsx). */
  onShowBrowser?: () => void;
};

/** One independent view of a Runner session. Unmounting disconnects readers,
 * never execution. Changing the connection resets the view and its readers. */

export function AgentWindow(props: AgentWindowProps) {
  // A detached chat is visually embedded but still owns its window's keyboard
  // dispatcher. Workspace-hosted panels use their Workspace's dispatcher.
  const keyboardHint = useKeyboardNavigation(props.viewState);
  // The conversation shown: artifacts opened here are shown beside it, in this window.
  const [sessionId, setSessionId] = useState(props.initialSessionId || '');
  const onSessionChange = useCallback((id: string) => { setSessionId(id); props.onSessionChange?.(id); }, [props.onSessionChange]);
  return <RunnerProvider connection={props.connection}><AppearanceSync store={props.viewState}/>
    <AttentionScope root={props.viewState?.root}>
      <DetachedArtifacts viewState={props.viewState} sessionId={sessionId} onFocusMain={props.onFocusMain}>
        <ChatPanel {...props} onSessionChange={onSessionChange} keyboardHint={keyboardHint}/>
      </DetachedArtifacts>
      <DetachedCommands viewState={props.viewState} collectionId={props.collectionId || ''} sessionId={props.initialSessionId || ''} onFocusMain={props.onFocusMain}/>
    </AttentionScope>
  </RunnerProvider>;
}

export function ChatPanel({ onMissingSession, onLessonFinished, purpose = 'coding', assistantContext = '', artifactPin, agent, copy, workingDirectory = '', emptyWorkspace = false, initialSessionId = '', collectionId = '', collectionName = '', embedded = false, showCommands = true, allowStart = true, autoStart = false, onLaunching, onOpenChat, initialCommandId = '', initialCommandsOpen, mode = 'agent', viewState, onViewChange, onSessionChange, onOpenViewer, onOpenCommand, onShowBrowser, onOpenHandoff, onChatTitle, draftAddition, onDraftAdded, keyboardHint = null }: Omit<AgentWindowProps, 'connection'> & { keyboardHint?: KeyHint | null }) {
  const { api, info, connecting, error: connectionMessage, down: runnerDown, authFailed: runnerRefused, refresh, revision } = useRunner();
  // Only an outage that lasted, or a refused credential, is this window's alarm; a blip is the header's quiet Reconnecting.
  const connectionError = runnerDown || runnerRefused ? connectionMessage : '';
  const keymap = useKeymap(viewState);
  const composer = useRef<HTMLTextAreaElement>(null);
  const composerFocused = () => document.activeElement === composer.current || document.querySelector('[data-agent-composer]') === composer.current;

  // Snippets: the picker, and a ]] menu entry. A menu entry sends its snippet
  // to the conversation being typed in, or inserts it when there is already a
  // draft (never overwriting one).
  const [snippetsOpen, setSnippetsOpen] = useState(false);
  useKeyboardAction('snippets.open', () => { if (canCompose && !sendingRef.current && composerFocused()) setSnippetsOpen(true); });
  useMenuSnippet(entry => {
    if (!canCompose || sendingRef.current || !composerFocused()) return;
    // A slash command, as if typed: run on an empty box; with a draft or attachments (or to take its arguments) put in the box, never sent.
    if (entry.command) {
      const typed = `/${entry.command}`;
      if (entry.mode === 'send' && !message.trim() && !files.length && !missingFiles.length && !sending) { if (!slash.intercept(typed)) void send(undefined, typed); return; }
      // With a draft, the command goes in front and the draft becomes its arguments, still editable; attachments stay.
      const next = message.trim() ? `${typed} ${message.trimStart()}` : `${typed} `;
      setMessage(next); persistDraft(next, files, missingFiles); requestAnimationFrame(() => composer.current?.focus());
      return;
    }
    void api.listSnippets({}).then(result => {
      if (sendingRef.current) return;
      slash.updateSnippetCatalog(result.snippets);
      const snippet = result.snippets.find(row => row.key === entry.snippet);
      if (!snippet) { setError(`Snippet "${entry.snippet}" no longer exists. Update the ]] menu in Settings → Keyboard.`); return; }
      saveSnippetUse(viewState, snippet.key);
      if (entry.mode === 'send' && !message.trim() && !files.length && !missingFiles.length && !sending) void send(undefined, snippet.body, snippet.key);
      else { const next = message + (message && !message.endsWith('\n') ? '\n' : '') + snippet.body; draftSnippet.current = next === snippet.body ? {key:snippet.key, text:next} : undefined; setMessage(next); persistDraft(next, files, missingFiles); requestAnimationFrame(() => composer.current?.focus()); }
    }, error => setError(humanError(error)));
  });
  // The next draft is editable while the previous send awaits its receipt.
  // While a message is being confirmed the box holds the next one: Enter asks to send it next (send()).
  useKeyboardAction('chat.send', () => { const focused = document.activeElement as HTMLTextAreaElement; if (focused === composer.current && (sendingRef.current ? !!followUp.current.trim() : (canSend || missingFiles.length > 0 || !!message.trim()))) focused.form?.requestSubmit(); });

  const assistant = purpose !== 'coding' && purpose !== 'artifact';
  const [sessionID, setSessionID] = useState(initialSessionId);
  // A conversation in a tab behind another holds no stream: it catches up from
  // its cursor when brought to the front. A browser allows six connections to
  // the Runner, and a workspace's tabs, each streaming, took them all: every
  // other read of the window (its review, its sessions) then waited forever.
  const shown = useContext(PanelShownContext);
  const transcript = useTranscript(api, sessionID, !!info, shown);
  const [opinion,setOpinion] = useState<{id:string; text:string}>();
  useEffect(() => setOpinion(undefined),[sessionID]);
  const [branchSelection, setBranchSelection] = useState<{ message: TranscriptMessage; source: string; sideQuestion?: boolean }>();
  const branchMessage = branchSelection?.source === sessionID ? branchSelection.message : undefined;
  const preview = useRestartPreview(api, sessionID, branchMessage);
  const [retryDraft, setRetryDraft] = useState('');
  const [branchFromCheckpoint, setBranchFromCheckpoint] = useState(false);
  const [handoffMessage, setHandoffMessage] = useState<HandoffMessage>();
  const [heldSession, setSession] = useState<Session | undefined>(transcript.reader.session);
  const session = currentSession(sessionID, heldSession, transcript.reader.session);
  const workingTurn = queueTurnRunning(session, transcript.turnRunning);
  useMarkViewed(session, mode === 'agent');
  const voiceWorkspace = session?.collectionId || collectionId;
  const replyVoice = () => workspaceVoice(viewState, voiceWorkspace);
  const workspace = useSessionWorkspace(api, session?.collectionId || collectionId, !!info, revision);
  // Workspace details refresh independently of the chat. Keep the list's
  // name available during that gap, only for the same workspace.
  const workspaceName = workspace?.id === voiceWorkspace ? workspace.name
    : voiceWorkspace === collectionId ? collectionName : '';
  const speaker = workspaceSpeaker(info?.runnerId, voiceWorkspace, workspaceName);
  const { recent: events, messages: conversation, status: stream } = transcript;
  const scroll = useChatScroll(transcript.reader, conversation, session?.pending.length, shown);
  const { jumpToLatest } = scroll;
  const [error, setError] = useState('');
  const { followUp, followUpText, setFollowUp, editFollowUp, snippet: draftSnippet, reviewDrafts, restoring, message, setMessage, files, setFiles, missingFiles, setMissingFiles, uncertainSend, setUncertainSend, sendAttempt, persistDraft } = useComposerDraft(viewState, sessionID, setError);
  const [commandsOpen, setCommandsOpen] = useState(initialCommandsOpen ?? !!initialCommandId);
  const [sending, setSending] = useState(false);
  const sendError = useRef<{id: string; detail: string} | undefined>(undefined);
  const [outgoing, setOutgoing] = useState<{id: string; session: string; text: string; confirmed: boolean}[]>([]);
  const [commands, setCommands] = useState<CommandStatus[]>([]);
  const [command, setCommand] = useState(initialCommandId);
  // A failed refresh of the session is current state, not an event: the next
  // successful refresh clears it (a Runner restart must not leave a stale alarm).
  const [refreshError, setRefreshError] = useState('');
  const deletion = useDeleteConversation(sessionID);
  const [switchingSubscription, setSwitchingSubscription] = useState(false);
  // "Continue in another agent…": the ⋯ menu's and the limit card's picker.
  const [continuingElsewhere, setContinuingElsewhere] = useState<'draft' | 'send' | false>(false);
  useEffect(() => setContinuingElsewhere(false), [sessionID]);
  const fileLinks = useFileOpener(session?.collectionId, viewState);
  // Stable, so the memoized messages do not re-render when the opener does.
  const openFileRef = useRef(fileLinks.open); openFileRef.current = fileLinks.open;
  const openFile = useCallback((reference: FileLink, how: OpenModifiers) => void openFileRef.current(reference, how), []);
  const sendingRef = useRef(false);
  const lifetime = useRef<AbortController | null>(null);
  const fileInput = useRef<HTMLInputElement>(null);
  const canResumeOnSend = !!session?.closed && !session.resumeBlocked && !session.recoveryRequired && !!session.providerReference && !!session.capabilities?.resume;
  const [permissionRestarting, setPermissionRestarting] = useState(false);
  const [clearing, setClearing] = useState(false);
  const activeSession = useRef(sessionID);
  activeSession.current = sessionID;
  const [recovering, setRecovering] = useState(false);
  const canCompose = !recovering && !clearing && !restoring && !permissionRestarting && !!session && (!session.closed || canResumeOnSend);
  const canAttach = !!session?.capabilities?.files && !!info?.attachmentLimits && canCompose && !sending;
  const boxes = useComposerAttachments({ restoring, draft: { draftSnippet, reviewDrafts, message, setMessage, files, setFiles, missingFiles, setMissingFiles, uncertainSend, setUncertainSend, sendAttempt, persistDraft }, limits: info?.attachmentLimits, canAttach, textarea: composer, sessionID, onError: setError });
  // At a subscription limit a message waits and is sent once the conversation continues.
  const limited = !!sessionLimit(session);
  // After a provider error ends a turn, the next message continues the conversation.
  const continuesAfterError = !!session && !session.closed && turnFault(session.fault);
  const canSend = canCompose && !draftAddition?.files?.length && (!session?.fault || canResumeOnSend || limited || continuesAfterError) && !sending && missingFiles.length === 0 && (!!message.trim() || files.length > 0);

  // A run handed over from a terminal joins the draft, after anything already
  // typed, and the cursor goes to its end: the person adds a line and sends.
  const [handedOver, setHandedOver] = useState('');
  // An emptied draft drops the notice. Adjusted during render, not in an effect
  // keyed on the text: that effect queued a second render for every key typed
  // into a blank box, and fast keys piled them up into "Maximum update depth exceeded".
  if (handedOver && !message.trim()) setHandedOver('');
  useEffect(() => setHandedOver(''), [sessionID]);
  const addToDraft = (text: string, notice: string) => {
    const next = appendToDraft(message, text);
    setMessage(next); setUncertainSend(''); sendAttempt.current = null; persistDraft(next, files, missingFiles); setHandedOver(notice);
    requestAnimationFrame(() => { const box = composer.current; if (box) { box.focus(); box.setSelectionRange(next.length, next.length); box.scrollTop = box.scrollHeight; } });
  };
  useComposerOffers(canCompose && !sending && !assistant ? sessionID : '', text => addToDraft(text, HANDOVER_NOTICE));
  const activeCommands = useSharedRuns(api, assistant ? '' : sessionID, session?.conversationId || session?.id || '', (claimedFor, command, view) => {
    const text = composeRunMessage(command, view);
    if (claimedFor === sessionID && !sending) { addToDraft(text, `“${command.title}” was shared from your terminal. Review it, add what you want, and send.`); return; }
    // The view moved on after the claim: keep the run in that conversation's draft.
    try { const draft = readDraft(viewState, claimedFor); writeDraft(viewState, claimedFor, { ...draft, text: appendToDraft(draft.text, text) }); }
    catch (e) { setError(`Could not keep the shared run in its draft: ${humanError(e)}`); }
  });
  // Another panel (Changes: failing checks, Quote in reply, Ask to fix) puts
  // text after any draft, for the person to review and send; it is never sent
  // for them. The saved draft is current (every edit persists it) even when
  // this render has not seen it yet, and saving now survives this view
  // remounting. While a send is in flight the text waits: the send empties the
  // box when it is confirmed, and would erase it (and the draft it retries).
  const appendPanelDraft = (text: string, reviews?: typeof reviewDrafts.current, incoming?: File[]) => {
    if (reviews) reviewDrafts.current.push(...reviews);
    const current = viewState ? readDraft(viewState, sessionID).text : message;
    const next = current + (current.trim() ? '\n\n' : '') + text;
    setMessage(next);
    if (incoming?.length && canAttach) boxes.select(incoming, next);
    else { persistDraft(next, files, missingFiles); if (incoming?.length) setError('This conversation cannot accept drawing attachments.'); }
    setUncertainSend(''); sendAttempt.current = null;
    requestAnimationFrame(() => { const node = composer.current; if (node) { node.focus(); node.setSelectionRange(node.value.length, node.value.length); } });
  };
  const draftReady = shown && canCompose && !sending;
  useComposeRequests(sessionID, draftReady, appendPanelDraft, api);
  const lastDraftAddition = useRef<typeof draftAddition>(undefined);
  useEffect(() => {
    if (session?.id !== sessionID || !draftReady || !draftAddition || lastDraftAddition.current === draftAddition) return;
    if (draftAddition.files?.length && !canAttach) {
      if (info && session && !session.capabilities?.files) setError('Choose a conversation that accepts files to send this drawing.');
      return;
    }
    lastDraftAddition.current = draftAddition;
    appendPanelDraft(draftAddition.text, undefined, draftAddition.files);
    onDraftAdded?.();
  });

  useEffect(() => {
    const control = new AbortController(); lifetime.current = control;
    return () => { control.abort(); lifetime.current = null; };
  }, []);

  const { refreshSession, missing, delayed, commandError } = useSessionRefresh({
    api, sessionID, connected: !!info, showCommands, requestCursor: transcript.requestCursor, reader: transcript.reader, sending: sendingRef, setSession, setCommands, setRefreshError,
    onSuccessor: next => { setSessionID(next.id); onSessionChange?.(next.id); },
  });
  const unavailable = missing && transcript.missing && info && !session && !info.sessions.some(value => value.id === sessionID)
    && !transcript.messages.length && !restoring && !followUpText && !message && !files.length && !missingFiles.length && !sending && !uncertainSend;
  useEffect(() => {
    if (unavailable) onMissingSession?.(sessionID, collectionId);
  }, [unavailable, onMissingSession, sessionID, collectionId]);
  const launcher = useSessionLauncher({
    api, info, viewState, agent, copy, workingDirectory, purpose, assistantContext, artifactPin, collectionId, emptyWorkspace, allowStart, autoStart, sessionID, lifetime,
    onError: setError,
    onStarted: (id, workspace) => { setSessionID(id); setCommand(''); onSessionChange?.(id, workspace); },
  });

  const send = async (event?: FormEvent, snippetText?: string, snippetKey?: string) => {
    event?.preventDefault();
    // ⌘↵ (chat.send-now) submits this same form, after dictation's last words
    // settle when it was listening: the message it sends goes now.
    const intent = immediateSend.current;
    immediateSend.current = undefined;
    const delivery = !snippetText && intent && Date.now() - intent.at < 15_000 ? intent.delivery : 'message';
    if (sendingRef.current || sending) {
      // Sent while the previous message is still being confirmed: the box already
      // holds this next draft, and it goes right after, as Send now's does. Never
      // dropped: an Enter that did nothing left a typed message unsent.
      if (event && !snippetText && followUp.current.trim()) setNextPriority({session: sessionID, text: followUp.current, delivery});
      return false;
    }
    if (draftAddition?.files?.length) return false;
    // `/command`: Lazybox's runs here, an unknown one asks first; the agent's goes on as the prompt.
    if (!snippetText && !files.length && !missingFiles.length && slash.intercept(message)) return false;
    const text = snippetText ?? message;
    // Never swallow Enter: say what is in the way.
    if (!snippetText && missingFiles.length && (message.trim() || files.length)) { setError(`Attach ${missingFiles.length === 1 ? missingFiles[0].name : 'the files'} again, or remove ${missingFiles.length === 1 ? 'it' : 'them'}, to send.`); return false; }
    // Any other refusal says why: a message that cannot go must never look sent.
    if (!snippetText && (message.trim() || files.length) && !canSend) {
      const why = !session ? 'Still connecting to this conversation…'
        : !canCompose ? (session.recoveryRequired ? 'A previous Lazybox left this conversation’s processes unconfirmed: settle that above first.' : session.resumeBlocked ? 'This conversation cannot be continued from here.' : 'This conversation has ended.')
        : session.fault ? `${faultSentence(session.fault)} Resume it or start a new conversation to continue.`
        : '';
      if (why) setError(why);
      return false;
    }
    if (!(snippetText ? canCompose && (!session?.fault || limited || continuesAfterError) && !message.trim() && !files.length && !missingFiles.length : canSend)) return false;
    sendingRef.current = true; setSending(true); setError(''); jumpToLatest();
    const signal = lifetime.current!.signal;
    composer.current?.focus();
    const finishDraft = (destination = sessionID) => {
      const next = followUp.current;
      setFollowUp('');
      setMessage(next);
      setUncertainSend('');
      if (destination !== sessionID) persistDraft('', [], []);
      persistDraft(next, [], [], '', destination);
    };
    try {
      const reviewKey = snippetKey ?? (draftSnippet.current?.text === text ? draftSnippet.current.key : undefined);
      let prWorkflow = uncertainSend.startsWith('review-pr-ci-');
      if (!uncertainSend && reviewKey === 'review-pr-ci') {
        const catalog = await api.listSnippets({});
        prWorkflow = catalog.snippets.some(row => row.key === reviewKey && row.origin === 'workflow' && row.body === text);
      }
      if ((prWorkflow || uncertainSend.startsWith('review-') || (reviewKey && isReviewSnippet(reviewKey))) && !files.length) {
        const launcher = chatReview.launcher;
        if (launcher.unavailable) { setError(launcher.unavailable); return false; }
        const active = launcher.activeFor({scope: 'changes'});
        if (active && !uncertainSend) {
          showReview({collectionId: chatReview.workspaceId, reviewId: active.id});
          return false;
        }
        const requestKey = uncertainSend || (prWorkflow ? 'review-pr-ci-' : 'review-') + crypto.randomUUID();
        draftSnippet.current = {key: reviewKey || "review", text};
        setUncertainSend(requestKey);
        setMessage(text);
        persistDraft(text, [], [], requestKey);
        const started = await launcher.start({ scope: 'changes' }, undefined, prWorkflow ? '' : text, prWorkflow ? 'review-pr-ci-v1' : 'code-review-v1', requestKey);
        if (!started?.run) return false;
        if (started.run.state === 'failed') {
          if (!signal.aborted) { setUncertainSend(''); persistDraft(text, [], []); }
          return false;
        }
        if (!signal.aborted) finishDraft();
        return true;
      }
      const previous = sendAttempt.current;
      const attempt = previous?.text === text && previous.files.length === files.length && files.every((file, i) => file === previous.files[i]) ? previous : { id: uncertainSend || crypto.randomUUID(), text, files };
      setOutgoing(rows => [...rows.filter(row => row.id !== attempt.id), {
        id: attempt.id, session: sessionID, text: [text, ...files.map(file => file.name)].filter(Boolean).join('\n'), confirmed: false,
      }]);
      sendAttempt.current = attempt;
      setUncertainSend(attempt.id); persistDraft(text, files, [], attempt.id);
      const attachments = await Promise.all(files.map(async file => ({ name: file.name, mediaType: file.type, data: new Uint8Array(await file.arrayBuffer()) })));
      let destination = sessionID;
      if (session?.closed) {
        const resumed = await api.resumeSession({ sessionId: sessionID }, { signal });
        if (!resumed.session) throw new Error('Runner did not return the resumed conversation');
        continueConversation(api, sessionID, resumed.session);
        destination = resumed.session.id;
        // A view may close while delivery is in flight. Retain the same draft
        // and operation identity under the successor before sending any bytes.
        persistDraft(text, files, [], attempt.id, destination);
      }
      // A delivery that never answers (a Runner restarting mid-request) must not
      // block sending forever. The operation id is kept, so sending again cannot
      // deliver the message twice.
      const deadline = AbortSignal.timeout(30_000);
      const reader = conversationReader(api, destination);
      try {
        const request = api.apply({ sessionId: destination, operationId: attempt.id, operation: { case: delivery, value: { text, attachments } } }, { signal: AbortSignal.any([signal, deadline]) });
        // Send now's receipt also reports whether the interrupt succeeded.
        // For an ordinary send either channel can confirm the queue entry.
        const receipt = delivery === 'message' ? await confirmMessage(reader, attempt.id, request) : await request;
        if (receipt?.delivery === 'queued_stop_failed') setError('Message queued. The agent could not be interrupted. You can retry Send now from the queue.');
        if (receipt?.error || receipt?.delivery === 'failed') throw new Error(receipt.error || 'The message failed to send.');
      } catch (e) {
        if (signal.aborted || !deadline.aborted) throw e;
        if (!hasAcceptedMessage(reader.getSnapshot(), attempt.id)) throw new Error('Message delivery is unconfirmed. Your draft is saved. Press Enter to retry the same message.');
      }
      // Delivered from here on: a bookkeeping failure below is reported as such, never as "not sent",
      // and the draft is still cleared, so sending again cannot deliver the message twice.
      setOutgoing(rows => rows.map(row => row.id === attempt.id ? {...row, session: destination, confirmed: true} : row));
      let afterDelivery = '';
      const ids = [...new Set(reviewDrafts.current.filter(review => text.includes(review.text)).flatMap(review => review.ids))];
      if (ids.length && session?.collectionId) {
        try { await api.setReviewDisposition({ collectionId: session.collectionId, ids, disposition: 'sent', sessionId: destination, sessionTitle: conversationName(session, '') }); }
        catch (e) { afterDelivery = `Sent. The review findings could not be marked as sent: ${humanError(e)}`; }
        refreshWorkspaceReview(api, session.collectionId);
      }
      savePrompt(viewState, text, session?.conversationId || sessionID); recall.reset();
      // Queued behind a busy turn, it shows above the box now, not at the next poll.
      refreshSession();
      if (!signal.aborted) {
        finishDraft(destination);
        setFiles([]);
        boxes.clearRejected();
        sendAttempt.current = null;
        if (destination !== sessionID) {
          setSessionID(destination); onSessionChange?.(destination); refresh();
        }
        if (afterDelivery) setError(afterDelivery);
      }
      return !signal.aborted;
    } catch (e) {
      if (!signal.aborted) {
        const id = sendAttempt.current?.id;
        const detail = humanError(e);
        if (id) sendError.current = {id, detail};
        setOutgoing(rows => rows.filter(row => row.id !== id));
        setError(detail);
        if (snippetText) setMessage(text);
      }
      return false;
    }
    finally { if (!signal.aborted) { sendingRef.current = false; setSending(false); } }
  };
  // Files chosen, dropped or pasted: those over a limit become error boxes (useComposerAttachments).
  const selectFiles = boxes.select;
  const interrupt = async () => {
    try { await api.apply({ sessionId: sessionID, operationId: crypto.randomUUID(), operation: { case: 'interrupt', value: {} } }); }
    catch (e) { setError(humanError(e)); }
  };
  const [restartTo, setRestartTo] = useState('');
  // An agent whose worker predates live permission changes restarts in the new
  // mode between turns; the same provider conversation continues.
  const restartWithPermission = async (mode: string) => {
    if (permissionRestarting) return;
    setPermissionRestarting(true);
    try {
      const result = await api.restartWithPermission({ sessionId: sessionID, mode });
      if (!result.session) throw new Error('Runner did not return the restarted conversation');
      adopt(result.session);
    } catch (e) { setError(humanError(e)); }
    finally { setRestartTo(''); setPermissionRestarting(false); }
  };
  /** The conversation continues in a new agent (a restart in another mode or model). */
  // The message box has the keyboard again once the new agent can take a message (confirm-card.ts).
  const adopt = (next: Session) => { focusComposerOf(next.id); continueConversation(api, sessionID, next); setSessionID(next.id); onSessionChange?.(next.id); refresh(); };
  // "Give Claude the browser" (BROWSER.md): an agent started without the browser
  // restarts with it and the conversation continues; one off for its workspace gets it back.
  const giveBrowser = async () => {
    try {
      const result = await api.giveBrowser({ sessionId: sessionID });
      if (!result.session) throw new Error('Runner did not return the conversation');
      if (result.session.id !== sessionID) adopt(result.session); else setSession(result.session);
      showMenuNotice(`${agentName} has the browser`);
    } catch (e) { setError(humanError(e)); }
  };
  const setPermission = (mode: string) => { if (session?.capabilities?.livePermission) void changePermission(mode); else setRestartTo(mode); };
  const changePermission = async (mode: string, exitPlanRequestId?: string) => {
    try {
      const receipt = await api.apply({ sessionId: sessionID, operationId: crypto.randomUUID(), operation: { case: 'permission', value: { mode, exitPlanRequestId } } });
      if (receipt.delivery === 'failed') throw new Error(receipt.error || 'Could not change permissions.');
      setSession(current => current?.id === sessionID ? { ...current, permission: mode, workflow: exitPlanRequestId ? 'execute' : current.workflow } : current);
      return true;
    } catch (e) { setError(humanError(e)); return false; }
  };
  const close = async () => {
    try {
      const result = await api.stopSessionResources({ sessionId: sessionID }); setSession(result.session);
      // Ending a reviewer stops its review: its card says so at once.
      if (result.session?.collectionId) refreshWorkspaceReview(api, result.session.collectionId);
    } catch (e) { setError(humanError(e)); }
  };
  const liveOptions = useMemo(() => ({ activity: transcript.activity }), [transcript.activity]);
  const chatSession = useMemo(() => withCommands(session, activeCommands), [session, activeCommands]);
  const activityStatus = useLiveStatus(chatSession, events, liveOptions);
  const live = missing && !session ? { tone: 'failed' as const, label: 'Unavailable', text: 'Unavailable' } : activityStatus;
  // The shortcut uses Steer on capable active turns and Send now otherwise.
  // What waits behind the turn: the Runner's queue and the transcript's, merged (transcript-model.ts).
  const queued = useMemo(() => queuedMessages(session?.queuedMessages, transcript), [session?.queuedMessages, transcript.pending, transcript.messages, transcript.canceled]);
  useEffect(() => {
    if (sending || restoring || !uncertainSend || !hasAcceptedMessage(transcript, uncertainSend)) return;
    const next = followUp.current;
    setFollowUp('');
    setMessage(next);
    setFiles([]);
    setMissingFiles([]);
    setUncertainSend('');
    sendAttempt.current = null;
    persistDraft(next, [], []);
    const failure = sendError.current;
    if (failure?.id === uncertainSend) {
      setError(current => current === failure.detail ? '' : current);
      sendError.current = undefined;
    }
  }, [sending, restoring, sessionID, uncertainSend, transcript.messages, transcript.pending]);
  const visibleOutgoing = outgoing.filter(row => row.session === sessionID &&
    !queued.some(entry => entry.operationId === row.id) &&
    !conversation.some(entry => entry.operationId === row.id) && !transcript.canceled?.has(row.id));
  useEffect(() => {
    if (outgoing.some(row => row.session === sessionID && !visibleOutgoing.includes(row))) {
      setOutgoing(rows => rows.filter(row => row.session !== sessionID || !outgoing.includes(row) || visibleOutgoing.includes(row)));
    }
  }, [outgoing, queued, conversation, transcript.canceled, sessionID]);
  const queuedDelivery = useQueuedDelivery(api, sessionID, queued, transcript.turnBoundary);
  type ImmediateDelivery = 'sendNow' | 'steer';
  // How the next message goes once the one being sent is confirmed: as typed (Enter), now, or steered.
  type NextDelivery = ImmediateDelivery | 'message';
  const immediateSend = useRef<{ at: number; delivery: NextDelivery } | undefined>(undefined);
  const [nextPriority, setNextPriority] = useState<{session: string; text: string; delivery: NextDelivery}>();
  // A second shortcut can arrive before the first receipt. Keep its draft
  // editable; an edit withdraws the request to send that particular text.
  // One that cannot go yet waits (next-send.ts): never dropped on a passing condition.
  useEffect(() => {
    const decision = nextSendDecision(nextPriority, { sending, session: sessionID, message, uncertainSend: !!uncertainSend, canSend });
    if (decision === 'none' || decision === 'wait') return;
    setNextPriority(undefined);
    if (decision === 'drop' || !nextPriority) return;
    immediateSend.current = {at: Date.now(), delivery: nextPriority.delivery};
    composer.current?.form?.requestSubmit();
  }, [sending, nextPriority, sessionID, uncertainSend, message, canSend]);
  const sendNowBinding = bindings(keymap['chat.send-now'])[0];
  const sendNowKey = sendNowBinding ? displayBinding(sendNowBinding).join(' ') : '';
  const draftToSend = () => !!message.trim() || files.length > 0 || missingFiles.length > 0;
  // Words dictated into this box count before `message` shows them: a key pressed right after them can
  // run before that render (a busy machine). The form's submit waits for the last words (Composer).
  const saidHere = () => dictating() && voiceState().kind === 'composer' && !!voiceState().text.trim() && document.activeElement === composer.current;
  const oldest = workingTurn ? queued[0] : undefined;
  const attempt = oldest && queuedDelivery.attemptFor(oldest.operationId);
  const canPromoteOldest = oldest && !oldest.editing && (!attempt || attempt.state === 'failed');
  const sendNow = (delivery: ImmediateDelivery = 'sendNow') => {
    if (sendingRef.current) {
      if (followUp.current.trim()) setNextPriority({session: sessionID, text: followUp.current, delivery});
      return;
    }
    if (draftToSend() || saidHere()) {
      immediateSend.current = {at: Date.now(), delivery};
      composer.current?.form?.requestSubmit();
      return;
    }
    if (canPromoteOldest) { jumpToLatest(); void queuedDelivery.deliver(oldest.operationId, delivery === 'steer' ? 'steer' : 'now'); }
  };
  useActions({
    'chat.send-now': mode === 'agent' && !!sessionID && {
      run: () => sendNow(workingTurn && session?.capabilities?.steer ? 'steer' : 'sendNow'),
      // From the message box always; from the palette, in the chat in front, when there is something to send now.
      enabled: () => document.activeElement === composer.current || (activity.current() && canCompose && workingTurn && (draftToSend() || queued.length > 0)),
    },
  });
  const disconnected = stream.startsWith('Disconnected') || stream === 'Reconnecting';
  const activeProfile = info?.profiles.find(p => p.id === session?.profileId);
  const provider = activeProfile?.provider || session?.provider || launcher.provider;
  const agentName = agentTitle(provider, info?.profiles);
  useLayoutEffect(() => {
    const detach = launcher.detach.current;
    if (!launcher.opening || !detach || !onLaunching) return;
    onLaunching({ agentName, detach });
    return () => onLaunching();
  }, [onLaunching, launcher.opening, launcher.detach, agentName]);
  const currentCommand = command || commands.at(-1)?.id;
  // How much tool activity this conversation shows: the default, or its own.
  const display = useDisplayDetail(viewState);
  const activity = useConversationActivity(viewState, session?.conversationId || sessionID, mode === 'agent' && !!sessionID);
  const [historyOpen, setHistoryOpen] = useState(false);
  const recall = usePromptRecall({
    viewState, sessionID, conversationKey: session?.conversationId || sessionID, conversation,
    onRecall: text => {
      setMessage(text); setUncertainSend(''); sendAttempt.current = null; persistDraft(text, files, missingFiles);
    },
  });
  useEffect(() => {
    if (!onViewChange) return;
    void (async () => { try { await onViewChange({ sessionId: sessionID, commandId: currentCommand || '', commandsOpen }); } catch (e) { setError(`Could not save this window: ${humanError(e)}`); } })();
  }, [onViewChange, sessionID, currentCommand, commandsOpen]);
  const newSession = () => {
    setSessionID(''); setSession(undefined); setCommands([]); setCommand(''); setMessage(''); setFiles([]); setMissingFiles([]); setUncertainSend(''); sendAttempt.current = null; setError(''); onSessionChange?.('');
  };
  const realTitle = conversationTitle(session);
  const chatProvider = session?.id === sessionID ? conversationProvider(session, info?.profiles || []) : '';
  const chatTitleRef = useRef(onChatTitle);
  chatTitleRef.current = onChatTitle;
  useEffect(() => {
    if (sessionID) chatTitleRef.current?.({ text: realTitle, agent: { sessionId: sessionID, provider: chatProvider } });
  }, [sessionID, realTitle, chatProvider]);
  // While only the latest turns are in (the earlier history still loading), the first of them is not the first message.
  const firstPrompt = transcript.partial ? '' : conversation.find(m => m.type === 'operation_accepted' && !m.origin)?.text || '';
  // An assistant conversation is about Lazybox, not the workspace's branches: its header names none.
  const branch = assistant ? undefined : branchSummary(workspace);
  const selectedModel = transcript.selectedModel || session?.selectedModel;
  const accountName = sessionAccountLabel(session, activeProfile);
  const profileList = info?.profiles;
  const nameFor = useCallback((id: string) => subscriptionName(profileList?.find(p => p.id === id), id), [profileList]);
  const shownAccount = accountName === 'Account not reported' || accountName === 'Loading account…' ? '' : accountName;
  // The header names the subscription only when the provider has another one to tell it from.
  const headerAccount = (profileList || []).filter(p => p.provider === provider).length > 1 ? shownAccount : '';
  // A Runner restart while nothing was said yet is not news: an empty
  // conversation stays empty instead of showing "Runner restarted".
  const spoken = conversation.some(m => m.type !== 'reattached');
  // A conversation that opened and waits for its first message takes the keyboard once.
  const focusedFor = useRef('');
  const firstMessage = !!session && awaitingFirstMessage(session) && !spoken;
  useEffect(() => {
    if (!firstMessage || !canCompose || focusedFor.current === sessionID) return;
    focusedFor.current = sessionID;
    const active = document.activeElement;
    if (!active || active === document.body || composer.current?.closest('main')?.contains(active)) composer.current?.focus({ preventScroll: true });
  }, [firstMessage, canCompose, sessionID]);
  // A restart answered from its card (keyboard or not): the conversation continues here, and so does typing.
  useEffect(() => {
    if (!canCompose || !wantsComposerFocus(sessionID)) return;
    const active = document.activeElement;
    if (!active || active === document.body || composer.current?.closest('main')?.contains(active)) composer.current?.focus({ preventScroll: true });
  }, [canCompose, sessionID]);
  const resumeSession = async (processesStopped: boolean) => {
    const result = await api.resumeSession({ sessionId: sessionID, processesStopped }, { signal: lifetime.current!.signal });
    if (!result.session) return false;
    continueConversation(api, sessionID, result.session); setSessionID(result.session.id); onSessionChange?.(result.session.id); refresh();
    return !result.session.closed;
  };
  const drop = useFileDrop({ canAttach, onFiles: selectFiles, onError: setError });
  const insertSnippet = (body: string, key: string) => {
    const node = composer.current, start = node?.selectionStart ?? message.length, end = node?.selectionEnd ?? message.length;
    const before = message.slice(0,start), after = message.slice(end);
    const leading = before && !/\s$/u.test(before) && !/^\s/u.test(body) ? ' ' : '';
    const trailing = after && !/^\s/u.test(after) && !/\s$/u.test(body) ? ' ' : '';
    const next = before + leading + body + trailing + after;
    // The text and the caret after it are placed now, not on a later frame: a
    // frame that came late used to move the caret over whatever the person did
    // next (select all, then Delete, deleted nothing).
    flushSync(() => { setMessage(next); setUncertainSend(''); });
    draftSnippet.current = next === body ? {key, text:body} : undefined;
    persistDraft(next, files, missingFiles); sendAttempt.current = null;
    const caret = start + leading.length + body.length;
    node?.setSelectionRange(caret, caret);
    // Only the focus waits, for the picker to go (it makes the composer inert);
    // a focus already back in the box keeps its own selection.
    requestAnimationFrame(() => { if (node && document.activeElement !== node) node.focus(); });
  };

  // Run on a shell block of the agent's: asking the agent, or running it yourself (code-runs.tsx).
  const codeRuns = useMemo(() => sessionID && !assistant && mode === 'agent' ? new CodeRuns(api, sessionID) : null, [api, sessionID, assistant, mode]);
  useEffect(() => codeRuns?.attach(), [codeRuns]);
  const openCommand = onOpenCommand || (showCommands ? (commandId: string) => { setCommand(commandId); setCommandsOpen(true); } : onOpenViewer ? (commandId: string) => void onOpenViewer(sessionID, commandId) : undefined);
  // The conversation's delivery verdict (its bound spec or Mission task), refreshed as each turn ends.
  const delivery = useDeliveryOutcome(sessionID && !assistant ? { sessionId: sessionID } : undefined, transcript.turnRunning);
  // A Run request goes as its own message, beside any draft: at once, or queued behind the turn in progress.
  const sendRunRequest = async (text: string): Promise<'sent' | 'drafted'> => {
    const ready = !!session && !session.closed && (!session.fault || limited || continuesAfterError);
    if (!ready) {
      if (!canCompose) throw new Error(session ? 'This conversation cannot take a message.' : 'Still connecting to this conversation…');
      addToDraft(text, 'Added to your message: sending it continues the conversation and asks to run it.');
      return 'drafted';
    }
    await api.apply({ sessionId: sessionID, operationId: crypto.randomUUID(), operation: { case: 'message', value: { text, attachments: [] } } }, { signal: AbortSignal.any([lifetime.current!.signal, AbortSignal.timeout(30_000)]) });
    jumpToLatest();
    refreshSession();
    return 'sent';
  };
  const runActions: RunActions = {
    send: sendRunRequest,
    draft: (text, notice) => { if (canCompose && !sending) addToDraft(text, notice); else showMenuNotice(sending ? 'Still sending your previous message…' : 'This conversation cannot take a message.'); },
    openOutput: openCommand,
  };
  useLayoutEffect(() => { codeRuns?.update({ session, workspace, messages: conversation, agentName, actions: runActions }); });
  // The agent's latest shell block, found once per change of the conversation, not on every render (every key typed).
  const lastShellBlock = useMemo(() => {
    for (let i = conversation.length - 1; i >= 0; i--) {
      const m = conversation[i];
      if (m.type !== 'message_delta') continue;
      const block = shellBlocksIn(m.text).at(-1);
      if (block) return { messageId: m.id, ...block };
    }
    return undefined;
  }, [conversation]);
  const lastBlock = useRef(lastShellBlock); lastBlock.current = lastShellBlock;
  const runLast = (myself: boolean) => {
    const block = lastBlock.current;
    if (!codeRuns || !block) return;
    const why = myself && codeRuns.whyNotRunMyself();
    if (why) { showMenuNotice(why); return; }
    scroll.revealMessage(block.messageId);
    // Run opens the Terminal panel with the command at the prompt, as the block's own Run does; never a message to the agent.
    if (myself) codeRuns.openConfirm(block.messageId, block.script, false, block.offset); else void codeRuns.runLastTerminal(block.messageId, block.script, block.offset);
  };
  const canRunLast = () => !!codeRuns && activity.current() && !!lastBlock.current;
  useActions({
    'voice.read-latest': mode === 'agent' && {
      run: () => void readAloud(speakableText(latestAgentReply(transcript.messages), 'full'), replyVoice(), api, speaker),
      enabled: () => activity.current() && !dictating() && !!latestAgentReply(transcript.messages),
    },
    'code.run-last': !!codeRuns && { run: () => runLast(false), enabled: canRunLast },
    'code.run-last-myself': !!codeRuns && { run: () => runLast(true), enabled: canRunLast },
  });

  // Review from the chat: the header's Review button, its ⋯ item, the right-click menu and `/review`.
  const chatReview = useChatReview({ session: assistant ? undefined : session, sessionID });
  // Shows another conversation in this chat, leaving nothing of this one behind.
  const displayHere = (id: string) => {
    setSession(undefined); setCommands([]); setCommand(''); setFiles([]); setMissingFiles([]); setUncertainSend(''); sendAttempt.current = null; setError('');
    setSessionID(id); onSessionChange?.(id); refresh();
  };
  const recoverDraft = session?.closed && session.id === sessionID && allowStart && viewState && session.collectionId &&
    purpose === 'coding' && (!session.purpose || session.purpose === 'coding') && !session.lineage?.missionId && !session.lessonReview && !chatReview.asReviewer
    ? async (profileId: string) => {
      const source = transcript.reader.getSnapshot();
      if (source.loading || source.partial || source.error) throw new Error('Wait for the saved history to load, then try again.');
      const text = recoveryDraft(source.messages);
      if (!text) throw new Error('No saved messages to copy. Start a new conversation instead.');
      const opened = await api.openSession({ profileId, collectionId: session.collectionId,
        options: { permission: 'ask', workflow: 'execute' } }, { signal: lifetime.current!.signal });
      const child = opened.session;
      if (!child || child.closed) throw new Error('Could not start a new conversation. Check the selected account in Settings.');
      writeDraft(viewState, child.id, { text, files: [], operationId: '' });
      if (readDraft(viewState, child.id).text !== text) throw new Error('Could not save the draft. The original history is still available.');
      displayHere(child.id);
    } : undefined;
  const openFreshConversation = async (source: Session, profileId: string) => {
    const sameAccount = source.profileId === profileId;
    const opened = await api.openSession({ profileId, collectionId: source.collectionId, cwd: source.collectionId ? '' : source.workingDirectory,
      options: { model: sameAccount ? source.model : '', effort: sameAccount ? source.effort : '', permission: source.permission, workflow: source.workflow, gatewayId: sameAccount && source.gatewayId !== 'direct' ? source.gatewayId : '', rotationProfileIds: [], instructions: '', noRotation: false } });
    if (!opened.session) throw new Error('Runner did not return the new conversation');
    displayHere(opened.session.id);
  };
  const [rewindSession, setRewindSession] = useState('');
  const escapePress = useRef<{ source: string; at: number } | undefined>(undefined);
  const extensions = useExtensions();
  // Keep the transcript menu callback stable while typing in the composer.
  const openOpinion = useCallback((text: string) => setOpinion({ id: sessionID, text }), [sessionID]);
  const askOpinion = allowStart && !assistant && sessionID ? openOpinion : undefined;
  const opinionFromDraft = () => {
    const selection = document.getSelection();
    const chat = composer.current?.closest('.agent-window');
    const selected = selection?.rangeCount && chat?.contains(selection.getRangeAt(0).commonAncestorContainer)
      ? selection.toString() : '';
    askOpinion?.(selected || message.slice(composer.current?.selectionStart,composer.current?.selectionEnd) || message);
  };
  useKeyboardAction('chat.opinion', opinionFromDraft, () => !!askOpinion && shown && composerFocused());
  const canBranch = allowStart && !assistant && (session?.provider === 'codex' || session?.provider === 'claude');
  const editBinding = bindings(keymap['chat.edit-last'])[0];
  // Never rewind past a queued message or discard an unsent attachment.
  const editComposer = canBranch && canCompose && shown && session?.id === sessionID ? composer : undefined;
  const editBlocked = queued.length ? 'Use Edit on the queued message.'
    : sending || visibleOutgoing.length || uncertainSend ? 'Wait for message delivery to finish.'
    : files.length || missingFiles.length ? 'Remove draft attachments before editing a sent message.' : '';
  const pendingRestartKey = useCallback((id: string, sideQuestion = false) => JSON.stringify(['restart', viewState?.key, sessionID, id, sideQuestion]), [viewState?.key, sessionID]);
  const selectBranch = useCallback((entry: TranscriptMessage, sideQuestion = false) => {
    setRewindSession('');
    setBranchSelection({ message: entry, source: sessionID, sideQuestion });
    const pending = sessionStorage.getItem(pendingRestartKey(entry.id, sideQuestion));
    const saved = pending ? JSON.parse(pending) : undefined;
    setRetryDraft(saved?.text ?? (sideQuestion ? '' : entry.text));
    setBranchFromCheckpoint(saved?.checkpoint ?? (!!session?.collectionId && !!onOpenHandoff));
  }, [sessionID, pendingRestartKey, session?.collectionId, onOpenHandoff]);
  const openBranch = async () => {
    if (!branchMessage || !branchSelection) return;
    const retry = branchMessage.type === 'operation_accepted';
    const boundary = retry
      ? { case: 'beforePromptCursor' as const, value: BigInt(branchMessage.id) }
      : { case: 'afterTurnId' as const, value: branchMessage.turnId };
    const pendingKey = pendingRestartKey(branchMessage.id, branchSelection.sideQuestion);
    const previous = sessionStorage.getItem(pendingKey);
    const remembered = previous && JSON.parse(previous) as { text: string; requestKey: string; checkpoint: boolean };
    const requestKey = remembered && remembered.text === retryDraft && remembered.checkpoint === branchFromCheckpoint ? remembered.requestKey : crypto.randomUUID();
    sessionStorage.setItem(pendingKey, JSON.stringify({ text: retryDraft, requestKey, checkpoint: branchFromCheckpoint }));
    const opened = await api.openSession({ fork: { sourceSessionId: branchSelection.source, boundary, checkpointFiles: branchFromCheckpoint, requestKey } }, { timeoutMs: 90_000 });
    if (!opened.session) throw new Error('Runner did not return the branched conversation');
    const child = opened.session;
    if (retry || branchSelection.sideQuestion) writeDraft(viewState, child.id, { text: retryDraft, files: [], operationId: requestKey });
    if (retry && !branchFromCheckpoint) {
      const stopped = await api.stopSessionResources({ sessionId: branchSelection.source }, { timeoutMs: 90_000 });
      if (!stopped.session?.closed || stopped.session.recoveryRequired) {
        throw new Error('Lazybox could not confirm that the previous continuation stopped.');
      }
    }
    if (retry || branchSelection.sideQuestion) {
      const receipt = await api.apply({ sessionId: child.id, operationId: requestKey,
        operation: { case: 'message', value: { text: retryDraft, attachments: [] } } });
      if (receipt.error || receipt.delivery === "failed") throw new Error(receipt.error || "The Runner could not deliver this message.");
      writeDraft(viewState, child.id, { text: '', files: [], operationId: '' });
      savePrompt(viewState, retryDraft, child.conversationId || child.id);
    }
    sessionStorage.removeItem(pendingKey);
    setBranchSelection(undefined);
    if (!retry || branchFromCheckpoint) {
      if (!onOpenHandoff?.({ collectionId: child.collectionId, sessionId: child.id, commandId: '' })) {
        showMenuNotice('The new conversation is available in History.');
      }
      refresh();
      return;
    }
    setSession(undefined); setCommands([]); setCommand(''); setFiles([]); setMissingFiles([]); setUncertainSend(''); sendAttempt.current = null; setError('');
    setSessionID(opened.session.id); onSessionChange?.(opened.session.id); refresh();
  };
  // Edit a message in place: the Runner stops the agent and continues the
  // same conversation from just before the message; the revised text is then
  // sent as that conversation's next message.
  const editMessageNow = async (message: TranscriptMessage, text: string) => {
    // Read every retained attachment before changing history. A missing file
    // leaves the original conversation and the inline draft intact.
    const attachments = await Promise.all((message.files || []).map(async file => {
      if (!file.path) throw new Error(`The original attachment ${file.name} is unavailable.`);
      const { name, mediaType, data } = await api.readAttachment({ path: file.path });
      return { name, mediaType, data };
    }));
    const rewound = await api.rewindSession({ sessionId: sessionID, beforePromptCursor: BigInt(message.id) }, { timeoutMs: 90_000 });
    const next = rewound.session;
    if (!next) throw new Error('Runner did not return the conversation');
    setCommands([]); setCommand(''); setFiles([]); setMissingFiles([]); setUncertainSend(''); sendAttempt.current = null; setError('');
    adopt(next);
    // The conversation is already cut: a message that cannot be sent goes to
    // the window's error, not back to an editor of a message that is gone.
    // Its text is in the prompt history either way, so it can be recalled.
    savePrompt(viewState, text, next.conversationId || next.id);
    try {
      const receipt = await api.apply({ sessionId: next.id, operationId: crypto.randomUUID(), operation: { case: 'message', value: { text, attachments } } });
      if (receipt.error || receipt.delivery === 'failed') throw new Error(receipt.error || 'The Runner could not deliver this message.');
    } catch (error) {
      setError(`The conversation was rewound, but your edited message was not sent (recall it from the prompt history): ${error instanceof Error ? error.message : String(error)}`);
    }
  };
  // Like file links, message editing is an event handler, not changing row data.
  // Keep its identity stable while using the latest conversation and callbacks.
  const editMessageRef = useRef(editMessageNow); editMessageRef.current = editMessageNow;
  const editMessage = useCallback((message: TranscriptMessage, text: string) => editMessageRef.current(message, text), []);
  const openLinkedConversation = async (id: string, cursor: bigint) => {
    try {
      const { session: source } = await api.getSession({ sessionId: id });
      if (!source) throw new Error('The linked conversation is no longer available.');
      if (!onOpenHandoff?.({ collectionId: source.collectionId, sessionId: source.id, commandId: '' })) {
        setSessionID(source.id); onSessionChange?.(source.id);
      }
      if (cursor) revealMessage({ sessionId: source.id, messageId: cursor.toString() });
    } catch (error) {
      setError(humanError(error));
    }
  };
  // A new conversation in the same workspace, on any subscription of any
  // agent, that starts from this one's context (continuation-prompt.ts).
  // The Runner opens it, links both conversations and delivers the brief as a
  // Lazybox message (ContinueElsewhere; it adds where the work stands). A
  // retry of the same choice and brief is the same request: the Runner
  // returns the conversation it opened, never a second one.
  const continueRequest = useRef<{ key: string; source: string; profileId: string; brief: string }>(undefined);
  const continueElsewhere = session && allowStart && !assistant ? async (profileId: string) => {
    const source = transcript.reader.getSnapshot();
    if (source.loading || source.partial || source.error) throw new Error('The source conversation is still loading or could not be read. Try again once its history is available.');
    const pending = queuedMessages(session.queuedMessages, source);
    const profiles = profileList || [];
    const brief = continuationPrompt(session.title, source.messages, pending, message, {
      fromAgent: agentTitle(session.provider, profiles), sourceId: session.conversationId || session.id,
      workingDirectory: session.workingDirectory, branch: branch?.title, limit: stoppedBy(session),
    });
    const previous = continueRequest.current;
    const requestKey = previous && previous.source === session.id && previous.profileId === profileId && previous.brief === brief ? previous.key : crypto.randomUUID();
    continueRequest.current = { key: requestKey, source: session.id, profileId, brief };
    const result = await api.continueElsewhere({ sourceSessionId: session.id, profileId, brief, requestKey }, { timeoutMs: 90_000 });
    if (!result.session) throw new Error('Runner did not return the new conversation');
    continueRequest.current = undefined;
    // Nothing was sent: the brief waits in the new conversation's message box,
    // and a toast says so wherever that conversation opens (a tab of its own).
    if (result.warning) writeDraft(viewState, result.session.id, { text: brief, files: [], operationId: '' });
    displayHere(result.session.id);
    if (result.warning) showToast({ id: `continuation:${result.session.id}`, tone: 'failed', title: `${agentTitle(profiles.find(p => p.id === profileId)?.provider, profiles, 'The new agent')} did not get the brief`, body: `It is in the new conversation's message box, ready to send. ${result.warning}` });
  } : undefined;
  const handoff = continuingElsewhere === 'draft' ? recoverDraft : continueElsewhere;
  const chooseElsewhere = continueElsewhere ? () => setContinuingElsewhere('send') : undefined;
  // Slash commands: the menu over the message box, and Lazybox's own commands (useSlashCommands.tsx).
  const firstTurn = conversation.find(m => m.type === 'operation_accepted' && !m.origin);
  const clearBlocked = transcript.loading || transcript.partial || transcript.error || disconnected || delayed || refreshError
    ? 'Wait for the full conversation to load'
    : activeCommands == null ? 'Wait for command status before clearing context'
    : workingTurn || sending || !canCompose || queued.length || session?.pending.length || runningSubagents(session).length || activeCommands.length
    ? 'Finish pending work and stop running commands before clearing context'
    : !firstTurn ? 'There are no messages to clear' : undefined;
  const slash = useSlashCommands({
    clearBlocked,
    costDashboard: !!extensions.value?.extensions.some(extension => extension.id === 'cost-dashboard'),
    api, viewState, enabled: mode === 'agent' && !!sessionID, session, sessionID, agentName, provider, catalog: transcript.catalog,
    model: selectedModel || transcript.reportedModel || session?.model || '', conversation, shellBlock: !!codeRuns && !!lastShellBlock, detail: activity.detail,
    subscriptions: (profileList || []).filter(p => p.provider === provider).length, canCompose, message,
    setText: (text, key) => { draftSnippet.current = key ? {key, text} : undefined; setMessage(text); setUncertainSend(''); sendAttempt.current = null; persistDraft(text, files, missingFiles); },
    textarea: composer, front: activity.current, onError: setError, reviewLauncher: chatReview.launcher,
    actions: {
      sendText: async text => {
        const ready = !!session && !session.closed && (!session.fault || limited || continuesAfterError);
        if (!ready) { if (canCompose) addToDraft(text, 'Sending this continues the conversation and runs the command.'); else setError('This conversation cannot take a message now.'); return false; }
        try {
          await api.apply({ sessionId: sessionID, operationId: crypto.randomUUID(), operation: { case: 'message', value: { text, attachments: [] } } }, { signal: AbortSignal.any([lifetime.current!.signal, AbortSignal.timeout(30_000)]) });
          savePrompt(viewState, text, session?.conversationId || sessionID); jumpToLatest(); refreshSession(); return true;
        } catch (e) { setError(humanError(e)); return false; }
      },
      interrupt: () => void interrupt(), setPermission, switchSubscription: () => setSwitchingSubscription(true), adopt, giveBrowser: () => void giveBrowser(),
      clear: async () => {
        if (!session || !firstTurn || clearBlocked) throw new Error(clearBlocked || 'No conversation to clear');
        setClearing(true);
        try {
          // An edit at the very first prompt opens a fresh native agent in this
          // conversation. Recheck activity because rewind can stop the old agent.
          const [{ session: current }, { commands }] = await Promise.all([
            api.getSession({ sessionId: sessionID }, { timeoutMs: 8000 }),
            api.listCommands({ sessionId: sessionID }, { timeoutMs: 8000 }),
          ]);
          if (activeSession.current !== sessionID || !lifetime.current) return;
          if (!current || current.id !== sessionID || current.closed || current.busy || current.pending.length || current.queuedMessages.length || runningSubagents(current).length ||
              commands.some(c => c.sessionId === sessionID && !c.done)) {
            throw new Error('Conversation changed or work is still running. Check the conversation before clearing context.');
          }
          const { session: next } = await api.rewindSession({ sessionId: sessionID, beforePromptCursor: BigInt(firstTurn.id) }, { timeoutMs: 90_000 });
          if (activeSession.current !== sessionID || !lifetime.current) return;
          if (!next) throw new Error('Runner did not return the cleared conversation');
          adopt(next);
          showToast({ tone: 'info', title: 'Agent context cleared', body: 'Same conversation. Workspace files are unchanged.' });
        } finally { setClearing(false); }
      },
      newConversation: async () => {
        if (!session) return;
        await openFreshConversation(session, session.profileId);
        showToast({ tone: 'info', title: 'New conversation', body: 'The previous one is kept in this workspace.' });
      },
      rename: async title => { const result = await api.renameConversation({ sessionId: sessionID, title }); setSession(result.session); refresh(); },
    },
  });
  const model = conversationModels(agentName, slash.modelCatalog, {
    selected: selectedModel,
    observed: transcript.lastObservedModel || (session?.modelReported ? session.model : ''),
    reported: transcript.reportedModel,
    model: session?.model,
    effort: session?.effort,
    busy: session?.busy,
    unavailable: session?.fault === 'model_required',
  });

  // Settings → Voice → Read aloud: a reply that finishes while this conversation is shown.
  const [talkSession, setTalkSession] = useState('');
  const [talkHistory, setTalkHistory] = useState(false);
  const [talkReply, setTalkReply] = useState({ text: '', cursor: 0n });
  const talkAvailable = mode === 'agent' && !!sessionID && canCompose && !session?.closed && !session?.fault
    && !disconnected && !transcript.error;
  const talking = talkAvailable && talkSession === sessionID;
  useEffect(() => { if (!talking && talkSession) setTalkSession(''); }, [talking, talkSession]);
  const pendingTalkRequest = session?.pending[0];
  const compactTalk = talking && !talkHistory && !pendingTalkRequest;
  useReadAloudReplies(mode === 'agent' ? sessionID : '', transcript, talking
    ? (text, cursor) => setTalkReply({ text, cursor }) : undefined, replyVoice(), speaker);
  const subagents = useSubagentHost({ api, sessionID, session, index: transcript.subagents, revealMessage: scroll.revealMessage, openFile: session?.collectionId ? openFile : undefined, onError: setError });
  // The agent starts browsing: its browser shows beside the chat (Settings → Browser).
  useBrowserAutoShow(api, session?.conversationId || session?.id || '', session?.closed ? undefined : session?.browser, onShowBrowser);
  if (mode === 'console') return <ConsoleWindow api={api} command={currentCommand} error={error} viewState={viewState} onError={setError} onOpenFile={session?.collectionId ? openFile : undefined} files={fileLinks.element}/>;

  const title = <ConversationTitle api={api} session={session} sessionID={sessionID} realTitle={realTitle} suggestedTitle={titleFromMessage(firstPrompt)} firstMessage={firstPrompt} firstMessageLoading={!!transcript.partial} branch={branch}
    onRenamed={renamed => { setSession(renamed); refresh(); }} onError={setError}/>;
  const status = <>
    <ChatStatus session={session} live={live}/>
    <span className="chat-status-extras">
      {delayed && !disconnected && !connectionError && <span className="chat-status" role="status" title="Session details may be out of date. Lazybox is retrying automatically.">Retrying…</span>}
      <BrowsingBadge session={session} agentName={agentName} onShow={onShowBrowser}/>
      <SubagentAttention/>
    </span>
  </>;
  const inspection = <><BackgroundWorkButton/><SessionInspection messages={transcript.messages} sessionID={sessionID} session={session} activity={transcript.activity} activityTruncated={transcript.activityTruncated}/></>;
  const canRequestProgress = session && canCompose && !sending && !restoring && !session.busy && !message && !files.length && !missingFiles.length && !uncertainSend && !draftAddition?.files?.length;
  const completion = purpose === 'coding' && session && !session.lessonReview && session.id === sessionID && <CompletionBar workspaceWindow={embedded} key={sessionID} onSession={next => { transcript.reader.session = next; setSession(next); }} session={chatSession ?? session} messages={conversation} reveal={scroll.revealMessage}
    onContinue={canRequestProgress
      ? () => { void send(undefined, 'Continue the remaining work already authorized by my latest instructions. Leave pending decisions and approvals untouched. Verify each outcome and update the Definition of done. Stop only when complete or when nothing else can proceed.'); }
      : undefined}
    onChecklist={canRequestProgress
      ? () => { void send(undefined, 'Create or update the Definition of done checklist for my latest work request. List 2–5 concrete, verifiable outcomes specific to that request. Mark only verified results done. Only update the checklist, without taking further actions or granting any approvals.'); }
      : undefined}
    running={workingTurn || sending} commands={activeCommands?.length} queuedCommands={activeCommands?.filter(c => c.queued).length} delivery={delivery} disconnected={disconnected || delayed || !!refreshError || activeCommands === null}
    requestedAt={conversation.findLast(m => m.type === 'operation_accepted' && !m.origin)?.at || 0}/>;
  const stats: HeaderStats = { background: <BackgroundWorkButton/>, usage: <TelemetryPanel messages={transcript.messages} executionId={sessionID} conversationId={session?.conversationId} compact/>, tools: <ToolActivity sessionId={sessionID} events={transcript.activity} truncated={transcript.activityTruncated}/>,
    artifacts: session?.collectionId ? <ArtifactsChip collectionId={session.collectionId} sessionId={sessionID} conversationId={session.conversationId} title={realTitle}/> : undefined };
  const detailButton = sessionID && <button type="button" className="session-detail-button" title="Cycle conversation activity detail" onClick={() => activity.cycle()}>
    <Icon name="activity" size={13}/> {ACTIVITY_LABELS[activity.detail].label}
  </button>;
  const lifecycle = <SessionLifecycleButton session={session} allowStart={allowStart} onNewSession={newSession} onClose={() => void close()}/>;

  if (unavailable) return <main className="agent-window"><div className="empty" role="status">
    This conversation is unavailable. <button onClick={() => { transcript.retry(); refreshSession(); }}>Retry conversation</button>
  </div></main>;
  const banner = error || connectionError || (refreshError !== transcript.error && refreshError);
  return <main data-session-id={sessionID} className={'agent-window' + (embedded ? ' embedded-chat' : '') + (drop.dragging ? ' file-drag-active' : '')} {...drop.handlers} onFocusCapture={activity.mark} onPointerDownCapture={activity.mark}>
    {!embedded && <LeaderMenu hint={keyboardHint}/>}
    {snippetsOpen && <SnippetPicker activeReviewer={uncertainSend ? undefined : chatReview.running?.reviewerLabel} workspace={session?.collectionId || collectionId} store={viewState} canSend={canCompose && !sending && !message.trim() && !files.length && !missingFiles.length}
      onClose={() => { setSnippetsOpen(false); composer.current?.focus(); }}
      onCatalog={slash.updateSnippetCatalog} onInsert={insertSnippet}
      onSend={(text, key) => send(undefined, text, key)}/>}
    {!embedded && <WindowTopbar connecting={connecting} info={info} sessionID={sessionID} session={session}/>}
    {chatReview.launcher.error && <div className="error" role="alert">
      <span>Could not start the review: {chatReview.launcher.error}</span>
      <button onClick={() => chatReview.launcher.setError('')}>Dismiss</button>
    </div>}
    {banner && !(embedded && connectionError) && <div className={sessionID ? "error" : "error session-launch-error"} role="alert"><span>{banner}</span><button onClick={() => { setError(''); setRefreshError(''); }}>Dismiss</button></div>}
    {!info && !connecting && <div className="connection-retry"><button onClick={refresh}>Retry connection</button></div>}
    {!sessionID && !allowStart
      ? <div className="empty">Select an existing session to view its chat.</div>
      : !sessionID
        ? <NewSessionForm launcher={launcher} info={info} purpose={purpose} emptyWorkspace={emptyWorkspace} collectionId={collectionId} agentName={agentName}/>
        : <SubagentContext.Provider value={subagents}><CurrentChatContext.Provider value={activity.current}><ResponseDetailStore.Provider value={viewState}><PromptSnippets.Provider value={slash.snippetRows}><section className="single-session">
          {onLessonFinished && session?.lessonReview
            ? <div className="lesson-panel-subject"><strong>{session.title}</strong>{status}</div>
            : embedded
            ? <ChatHeader completion={completion} agentName={agentName} session={session} sessionID={sessionID} title={title} status={status} statusText={live.text + (queued.length ? ` · ${queued.length} queued` : '')} statusBusy={live.tone === 'busy' || live.tone === 'waiting'}
              model={model.active} stats={stats} realTitle={realTitle} branch={branch} shownAccount={headerAccount} onOpenChat={onOpenChat} origin={assistant ? undefined : <ItemOriginChip workspace={workspace}/>}
              detailButton={detailButton} review={!assistant && <ReviewChatButton review={chatReview} keys={keymap['review.start']}/>}
              onContextMenu={contextMenu('session', () => [...chatReview.menuItems, onOpenChat && { label: 'Open in its own window', icon: 'external', run: onOpenChat }, 'separator', ...withHandoff(sessionMenuItems({ session, allowStart,
                onChangePermission: mode => void changePermission(mode), onRestartWithPermission: setRestartTo, onSwitchSubscription: () => setSwitchingSubscription(true), onGiveBrowser: () => void giveBrowser(), onContinueElsewhere: chooseElsewhere,
                onNewSession: newSession, onClose: () => void close(), onDelete: () => session && void deletion.remove(session, newSession), activity, models: slash.models, sessionID }), conversationHandoffItems(api, session, info))], { sessionId: sessionID })}
              onPickModel={session && !session.closed ? slash.models.pick : undefined}
              onSwitchSubscription={session && !session.closed ? () => setSwitchingSubscription(true) : undefined}
              menu={<SessionMenu session={session} sessionID={sessionID} accountName={shownAccount} stream={stream} allowStart={allowStart}
                onChangePermission={mode => void changePermission(mode)} onRestartWithPermission={setRestartTo}
                onSwitchSubscription={() => setSwitchingSubscription(true)} onGiveBrowser={() => void giveBrowser()} onContinueElsewhere={chooseElsewhere}
                onNewSession={newSession} onClose={() => void close()} onDelete={() => session && void deletion.remove(session, newSession)} activity={activity} models={slash.models} extra={chatReview.menuItems}/>}/>
            : <SessionHeader agentName={agentName} session={session} sessionID={sessionID} title={title} status={status} model={model.active} inspection={inspection}
              accountName={shownAccount} lifecycle={<>{detailButton}{lifecycle}</>}/>}
          {!embedded && completion}
          {shown && !assistant && !talking && session?.id === sessionID && extensions.value?.extensions.some(ext => extensionHasGrant(ext, 'recap:conversation')) &&
            <CatchMeUp key={JSON.stringify([speaker.id, sessionID])} sessionId={sessionID} workspace={voiceWorkspace} speaker={speaker} store={viewState}/>}
          <DelegationOverview key={`delegation:${sessionID}`}/>
          {talking && <TalkControls key={`talk:${sessionID}`} pending={pendingTalkRequest} workspace={voiceWorkspace} speaker={speaker} sessionID={sessionID} store={viewState} busy={workingTurn}
            send={text => send(undefined, text)} exit={() => setTalkSession('')}
            expanded={talkHistory} expand={() => setTalkHistory(value => !value)} reply={talkReply.text} ended={talkReply.cursor}/>}
          {drop.dragging && <div className="file-drop-hint" role="status">Drop files to attach</div>}
          {session?.closed && <ResumeBar key={session.id} busy={sending || recovering} onBusy={setRecovering} onRecover={recoverDraft && (() => setContinuingElsewhere('draft'))} session={session} canResumeOnSend={canResumeOnSend} onContinue={purpose === 'coding' ? chooseElsewhere : undefined} onResume={resumeSession} onError={setError}/>}
          {deletion.ownership}
          {fileLinks.element}
          {slash.dialogs}
          {chatReview.dialog}
          {chatReview.asReviewer && <div className="reviewer-notice" role="note" aria-label="Review permissions">
            <strong>{conversationPermissionLabel(session?.permission)}</strong>
            {slash.pickPermissions && <button type="button" onClick={slash.pickPermissions}>Change permissions</button>}
            {embedded && <><button type="button" onClick={() => showConversation({ collectionId: chatReview.workspaceId, sessionId: chatReview.asReviewer!.sourceSessionId })}>Open author conversation</button>
              <button type="button" onClick={() => showReview({ collectionId: chatReview.workspaceId, reviewId: chatReview.asReviewer!.id })}>Review tray</button></>}
          </div>}
          {session?.lessonReview && <LessonReviewBar session={session} onFinished={onLessonFinished}/>}
          {transcript.error && <TranscriptNotice error={transcript.error} onRetry={transcript.retry}/>}
          {handoffMessage && session?.collectionId && onOpenHandoff && <ConversationHandoff source={session} message={handoffMessage}
            open={onOpenHandoff} onClose={() => setHandoffMessage(undefined)}/>}
          {rewindSession && rewindSession === sessionID && <RewindPicker messages={conversation} loading={!!(transcript.partial || transcript.loading)} onPick={selectBranch} onClose={() => { setRewindSession(''); requestAnimationFrame(() => composer.current?.focus()); }}/>}
          {branchMessage && <ConfirmDialog title={branchSelection?.sideQuestion ? 'Ask a side question' : branchMessage.type === 'operation_accepted' ? 'Edit and restart here' : 'Fork after this turn'}
            confirm={branchSelection?.sideQuestion ? 'Ask in new conversation' : branchMessage.type === 'operation_accepted' ? 'Restart with revised prompt' : 'Fork conversation'} working="Opening conversation…" tone="primary"
            closeLabel="Close conversation branch" canConfirm={(branchMessage.type !== 'operation_accepted' || (!!preview && !preview.boundaryError && (!branchFromCheckpoint || !preview.fileError))) && ((!branchSelection?.sideQuestion && branchMessage.type !== 'operation_accepted') || !!retryDraft.trim())}
            onClose={() => setBranchSelection(undefined)} onConfirm={openBranch}
            details={busy => <>
              {branchMessage.type === 'operation_accepted' && <p role="status">{!preview ? 'Checking restart point…' : preview.boundaryError || [workspace?.name, preview.members.length ? preview.members.length + (preview.members.length === 1 ? ' repository (' : ' repositories (') + preview.members.join(', ') + ')' : '', preview.fileError].filter(Boolean).join(' · ')}</p>}
              {session?.collectionId && onOpenHandoff && <label>Workspace files<select disabled={busy} value={branchFromCheckpoint ? 'checkpoint' : 'current'} onChange={event => setBranchFromCheckpoint(event.target.value === 'checkpoint')}>
                <option value="checkpoint">New workspace from this turn</option>
                <option value="current">Use current workspace files</option>
              </select></label>}
              {(branchSelection?.sideQuestion || branchMessage.type === 'operation_accepted') && <label>{branchSelection?.sideQuestion ? 'Side question' : 'Revised prompt'}<textarea disabled={busy} value={retryDraft} onChange={event => setRetryDraft(event.target.value)}/></label>}
            </>}>
            {branchSelection?.sideQuestion ? 'Only the new conversation receives your question. Its history ends at this turn.' : branchMessage.type === 'operation_accepted'
              ? branchFromCheckpoint ? 'The revised prompt starts in a separate workspace. The original conversation can keep working.' : 'Restarting stops the previous continuation and sends your revised prompt. The previous continuation remains available in History.'
              : 'The source conversation can keep working while the fork runs.'}
            {' '}
            {branchFromCheckpoint
              ? 'The new worktrees start at the saved repository checkpoint. Ignored files are excluded.'
              : 'This uses the current workspace files.'}
          </ConfirmDialog>}
          {session?.forkedFromSessionId && <button type="button" className="text-button" onClick={() => void openLinkedConversation(session.forkedFromSessionId, session.forkedFromCursor)}>
            Open previous conversation
          </button>}
          {!compactTalk && <ReplyCommands.Provider value={slash}><CodeRunContext.Provider value={codeRuns}><MessageArea
            onContinueTurn={canCompose && continuesAfterError && !session?.busy && !sending && !uncertainSend && !message && !files.length && !missingFiles.length
              ? () => send(undefined, 'Continue from where the turn stopped. Check the existing commands and their results first, then finish the remaining work. Avoid repeating operations that already ran.')
              : undefined}
            onOpinion={askOpinion} onBranch={canBranch ? selectBranch : undefined} onEdit={canBranch ? editMessage : undefined}
            editComposer={editComposer} editBlocked={editBlocked} editKey={editBinding ? displayBinding(editBinding).join(' ') : ''} onOpenHandoff={onOpenHandoff} onHandoff={session?.collectionId && onOpenHandoff && !assistant ? setHandoffMessage : undefined} api={api} session={session} sessionID={sessionID} transcript={transcript} scroll={scroll} spoken={spoken} agentName={agentName} limited={limited} nameFor={nameFor}
            enableFullAccess={session?.capabilities?.livePermission && !session.closed && session.permission !== 'yolo' && !assistant && !permissionBlocked(undefined, 'yolo', session.missionPermissionCeiling) ? requestId => changePermission('yolo', requestId) : undefined}
            onOpenFile={session?.collectionId ? openFile : undefined} onError={setError} detail={activity.detail} alwaysShowTime={display.timestamps}
            subscription={session && <><SubscriptionControls session={session} profiles={profileList || []} viewState={viewState} dialogOpen={switchingSubscription} onCloseDialog={() => { setSwitchingSubscription(false); requestAnimationFrame(() => { const active = document.activeElement; if (!active || active === document.body) composer.current?.focus({ preventScroll: true }); }); }} onSession={next => { transcript.reader.session = next; setSession(next); }} onError={setError} onOpenContinuation={id => void openLinkedConversation(id, 0n)} onContinueElsewhere={continueElsewhere} onChooseElsewhere={chooseElsewhere}/>
            {handoff && continuingElsewhere && <ContinueElsewhereDialog session={session} profiles={profileList || []} draft={continuingElsewhere === 'draft'} onContinue={handoff}
              onClose={() => { setContinuingElsewhere(false); requestAnimationFrame(() => { const active = document.activeElement; if (!active || active === document.body) composer.current?.focus({ preventScroll: true }); }); }}/>}</>}/></CodeRunContext.Provider></ReplyCommands.Provider>}
          {!compactTalk && delivery && !transcript.turnRunning && <DeliveryVerdict outcome={delivery} folded onEvidence={openCommand ? e => openCommand(e.commandId) : undefined}/>}
          {!compactTalk && !transcript.error && <div className="execution-bar"><div className="execution-scroll">
            <LiveBar commands={activeCommands || undefined} onSendDuringWait={canCompose && !sending && (canSend || canPromoteOldest) ? () => sendNow() : undefined} api={api} session={session} sessionID={sessionID} live={live} disconnected={disconnected} activity={transcript.activity} viewState={viewState} onInterrupt={() => void interrupt()}
              onOpenCommand={openCommand} onOpenFile={session?.collectionId ? openFile : undefined}/>
            <ActiveRuns api={api} commands={activeCommands} disconnected={disconnected} onOpen={openCommand} session={session} live={live}/>
          </div></div>}
          {!compactTalk && !transcript.error && !disconnected && <QueuedMessages session={session} queued={queued} turnRunning={transcript.turnRunning} live={live} agentName={agentName} activity={transcript.activity} delivery={queuedDelivery} sendNowKey={sendNowKey}/>}
          {!compactTalk && visibleOutgoing.map(row => <div className="outgoing-message" role="status" key={row.id}>
            <small>{row.confirmed ? 'Sent' : 'Sending…'}</small>
            <div>{row.text}</div>
          </div>)}
          {opinion?.id === sessionID && opinion && <SecondOpinion sessionId={sessionID} key={`SecondOpinion:${sessionID}`} source={opinion.text} provider={provider}
            onClose={() => setOpinion(undefined)} onAdd={draftReady ? text => addToDraft(text, 'Second opinion added. Review it before sending.') : undefined}/>}
          {historyOpen && sessionID && <PromptHistoryDialog key={`PromptHistoryDialog:${sessionID}`} conversationId={session?.conversationId || sessionID} messages={conversation}
            onClose={() => setHistoryOpen(false)} onPick={text => {
              recall.reset(); setMessage(text); setUncertainSend(''); sendAttempt.current = null; persistDraft(text, files, missingFiles);
              setHistoryOpen(false); requestAnimationFrame(() => composer.current?.focus());
            }}/>}
          {chatReview.visible?.map(run => <div key={run.id} className="reviewer-notice" role="note" aria-label="Review in progress">
            <Icon name="review" size={14}/><strong>{run.scopeLabel} in review</strong>
            <span>{run.reviewerLabel}{run.paused ? ' · Paused' : run.phase === 'triage' ? ' · Findings ready' : run.phase === 'fixing' ? ' · Fixes in progress' : ''}</span>
            <button type="button" onClick={() => showReview({collectionId: chatReview.workspaceId, reviewId: run.id})}>View review</button>
          </div>)}
          {nextPriority?.session === sessionID && <p role="status" className="composer-hint">Your next message will send when this delivery is confirmed.</p>}
          {!sending && followUpText && <p className="composer-hint">Next draft saved for after this send: {followUpText}</p>}
          {!talking && purpose === 'coding' && canCompose && session?.collectionId && (provider === 'claude' || provider === 'codex') &&
            <TaskNotes key={`TaskNotes:${sessionID}`} collectionId={session.collectionId} task={transcript.tasks?.names[0]} messages={conversation}
              disabled={!draftReady || !!uncertainSend || workingTurn} onInsert={text => addToDraft(text, 'Workspace note added. Review it before sending.')}/>}
          {!talking && !assistant && transcript.tasks && canCompose && <TaskPicker key={`picker:${sessionID}`} activity={transcript.tasks}
            used={transcript.reportedContext?.used} disabled={!draftReady || !!uncertainSend || workingTurn}
            onPick={name => {
              const text = 'Task: ' + name + '\n' + message.replace(/^\s*task:[^\n]*(?:\n|$)/i, '');
              recall.reset(); setMessage(text); sendAttempt.current = null; persistDraft(text, files, missingFiles);
              requestAnimationFrame(() => composer.current?.focus());
            }}/>}
          {!talking && <Composer correctionContext={{ workspace: workspaceName, title: realTitle, messages: conversation }} workingTurn={workingTurn} textarea={composer} fileInput={fileInput} agentName={agentName} embedded={embedded} session={session} sessionID={sessionID} viewState={viewState} keymap={keymap}
            talkButton={talkAvailable && <button type="button" className="talk-start" aria-label="Talk" title="Talk" disabled={sending || restoring || !!uncertainSend || draftToSend()}
              onClick={() => { setTalkReply({ text: '', cursor: transcript.cursor }); setTalkHistory(false); setTalkSession(sessionID); }}><Icon name="waveform" size={17}/><span>Talk</span></button>}
            limited={limited} message={sending ? followUpText : message} files={files} attachments={boxes} missingFiles={missingFiles} uncertainSend={uncertainSend} handedOver={handedOver}
            sending={sending} canCompose={canCompose} canAttach={canAttach} canSend={canSend}
            permissionPrompt={<>{restartTo && <PermissionRestartPrompt mode={restartTo} restarting={permissionRestarting} busy={!!session?.busy} returnTo={composer} onRestart={() => void restartWithPermission(restartTo)} onCancel={() => setRestartTo('')}/>}{slash.prompt}</>}
            slash={sending ? undefined : slash}
            info={session ? <ComposerInfo permission={session.permission} reportedPermission={transcript.reportedPermission} agentName={agentName} model={model.next} sessionID={sessionID} onPickModel={session.closed ? undefined : slash.models.pick} onPickPermissions={slash.pickPermissions}/> : undefined}
            onSubmit={send}
            onChange={text => {
              if (sendingRef.current) {
                setNextPriority(undefined);
                editFollowUp(text);
                return;
              }
              recall.reset(); setMessage(text); setUncertainSend(''); sendAttempt.current = null; persistDraft(text, files, missingFiles); }}
            onDictate={setMessage}
            onRecallKey={(event, mode) => {
              if (sendingRef.current) return false;
              const previous = escapePress.current;
              escapePress.current = undefined;
              if (canBranch && event.key === 'Escape' && !event.repeat && !event.nativeEvent.isComposing && !event.altKey && !event.metaKey && !event.ctrlKey && !event.shiftKey && !event.currentTarget.value) {
                const at = performance.now();
                if (previous?.source === sessionID && at - previous.at <= 650) {
                  event.preventDefault(); event.stopPropagation(); setRewindSession(sessionID); return true;
                }
                escapePress.current = { source: sessionID, at };
              }
              return recall.onKeyDown(event, mode);
            }}
            onOpinion={askOpinion ? opinionFromDraft : undefined}
            onOpenPromptHistory={canCompose && sessionID ? () => setHistoryOpen(true) : undefined}
            onRemoveMissingFile={i => { const next = missingFiles.filter((_, index) => index !== i); setMissingFiles(next); setUncertainSend(''); setError(''); persistDraft(message, files, next); }}
            onDropMissingFiles={() => { setMissingFiles([]); setUncertainSend(''); setError(''); persistDraft(message, files, []); requestAnimationFrame(() => composer.current?.focus()); }}
            onDismissHandover={() => setHandedOver('')}
            onOpenSnippets={() => setSnippetsOpen(true)}
            onSelectFiles={selectFiles}
            onInterrupt={() => void interrupt()}
            interruptInBar={!transcript.error && !disconnected && !!session?.busy && (live.tone === 'busy' || live.tone === 'external')}
            onError={setError}/>}
          {!compactTalk && showCommands && !assistant && <SessionCommands refreshError={commandError} api={api} session={session} sessionID={sessionID} commands={commands} currentCommand={currentCommand} open={commandsOpen} viewState={viewState}
            onToggle={setCommandsOpen} onSelect={setCommand} onError={setError} onOpenViewer={onOpenViewer}
            onSendToAgent={canCompose && !sending ? text => { addToDraft(text, HANDOVER_NOTICE); return ''; } : undefined}/>}
          {!compactTalk && !embedded && <EventLog events={events}/>}
          <SubagentPanel/>
        </section></PromptSnippets.Provider></ResponseDetailStore.Provider></CurrentChatContext.Provider></SubagentContext.Provider>}
  </main>;
}
