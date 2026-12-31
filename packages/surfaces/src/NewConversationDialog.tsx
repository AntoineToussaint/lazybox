import { useEffect, useLayoutEffect, useId, useRef, useState } from 'react';
import type { ViewStateStore } from '@lazybox/platform';
import { subscriptionReady, subscriptionDetail } from './subscription-model';
import { conversationDefaults } from './view-state';
import { useRunner } from './RunnerContext';
import { agentTitle } from './providers';
import { Icon } from './Icons';
import { showToast } from './toasts';
import type { ConversationCopy, PendingLaunch } from './NewSessionForm';
import { ChatPanel } from './AgentWindow';
import { DraggableDialog, DialogHeader } from './DraggableDialog';

/** Starting a conversation in the workspace, or in a new one without repositories. */
export function NewConversationDialog({ open, quickStart, copy, workspaceID, workspaceName, viewState, onQuickStart, onClose, onOpen, onStarted }: {
  open: boolean;
  /** Start right away with the last settings. */
  quickStart: boolean | import('./view-state').LaunchChoices;
  copy?: ConversationCopy;
  workspaceID: string;
  workspaceName?: string;
  viewState?: ViewStateStore;
  onQuickStart(): void;
  onClose(): void;
  onOpen(sessionId: string, collectionId: string): void;
  onStarted(sessionId: string, collectionId?: string): void;
}) {
  const { info, refresh } = useRunner();
  const [launching, setLaunching] = useState<PendingLaunch>();
  const openLatest = useRef<typeof onOpen | undefined>(onOpen);
  useLayoutEffect(() => {
    openLatest.current = onOpen;
    return () => { openLatest.current = undefined; };
  }, [onOpen]);
  const startInBackground = () => {
    if (!launching) return;
    launching.detach((id, collectionId) => {
      if (!openLatest.current) return;
      refresh();
      showToast({
        tone: 'info', title: launching.agentName + ' conversation started', body: workspaceName, timeout: 8000,
        button: { label: 'Open conversation', run: () => openLatest.current?.(id, collectionId || workspaceID) },
      });
    });
    onClose();
  };
  const last = conversationDefaults(viewState, info);
  const profile = info?.profiles.find(value => value.id === last.profile);
  const unavailable = profile && !subscriptionReady(profile, Date.now());
  const agent = last.provider ? agentTitle(last.provider, info?.profiles) : "";
  const summary = [agent, profile?.label, last.model].filter(Boolean).join(' · ');
  const dialog = useRef<HTMLDialogElement>(null), titleId = useId();
  useEffect(() => { if (open) dialog.current?.showModal(); else dialog.current?.close(); }, [open]);
  return <DraggableDialog ref={dialog} className="new-session-dialog" onCancel={onClose} onClose={onClose} aria-labelledby={titleId}>
    <DialogHeader><h2 id={titleId}>{copy ? 'Clone conversation' : 'New conversation'}</h2><button aria-label="Close new conversation" onClick={onClose}>×</button></DialogHeader>
    <p className="conversation-scope">{workspaceID ? <>In <strong>{workspaceName || 'this workspace'}</strong></> : 'Starts in a new workspace without repositories.'}</p>
    {open && !quickStart && !copy && <div className="conversation-start-options">
      <button type="button" className="primary quick-start-option" autoFocus disabled={!!launching || unavailable} onClick={onQuickStart}><Icon name="play" size={15}/>Start with last settings</button>
      <p>{unavailable && profile ? `${summary} · ${subscriptionDetail(profile, Date.now())}` : summary || "Reuse your last agent, account, and model."}</p>
    </div>}
    {open && launching && <p className="conversation-scope" role="status">Starting {launching.agentName} in {workspaceID ? workspaceName || 'this workspace' : 'a new workspace'}…{' '}
      <button type="button" onClick={startInBackground}>Start in background</button></p>}
    {open && <ChatPanel onLaunching={setLaunching} key={quickStart ? "last" : "custom"} autoStart={quickStart} copy={copy} viewState={viewState} embedded emptyWorkspace={!workspaceID} collectionId={workspaceID} showCommands={false} onSessionChange={onStarted}/>}
  </DraggableDialog>;
}
