import type { ViewStateStore } from '@lazybox/platform';
import type { ReactNode } from 'react';
import { Icon } from './Icons';
import { bindings, displayBinding, useActionRevision } from './actions';
import { useKeymap } from './keyboard';
import { PullRequestPills } from './PullRequestsPanel';
import { RunControl } from './RunControl';
import { useGitSummaries } from './useGitSummaries';
import { shortcut } from './workbench';

/**
 * New conversation: in the workspace's tools when a workspace is open, beside
 * New task in the window's header when none is (it starts a new workspace).
 * Beside New task it is that split control's icon half.
 */
export function NewConversationButton({ workspaceName, inWorkspace, iconOnly, disabled, viewState, onNewConversation }: {
  workspaceName: string;
  inWorkspace: boolean;
  iconOnly: boolean;
  disabled: boolean;
  viewState?: ViewStateStore;
  onNewConversation(): void;
}) {
  const keymap = useKeymap(viewState);
  useActionRevision();
  const first = bindings(keymap['conversation.new'])[0];
  const keys = first ? displayBinding(first).join('') : '';
  return <button className={`toolbar-action new-conversation-action${iconOnly ? ' icon-only' : ''}`}
    disabled={disabled} aria-label="New conversation"
    title={`${inWorkspace ? `New conversation in ${workspaceName}` : 'New conversation in a new workspace'}${keys ? ` (${keys})` : ''}`}
    onClick={onNewConversation}><Icon name={inWorkspace ? 'chat' : 'plus'}/>{!iconOnly && <span>New conversation</span>}</button>;
}

/**
 * What acts on the open workspace, in the context bar right after its name:
 * its pull requests, files, Run, a terminal and a new conversation, then how
 * the page is arranged (Panels and Layout). The window's header keeps only
 * what is the same for every workspace, so the workspace is named once.
 */
export function WorkspaceTools({ workspaceID, workspaceName, pending, ready, canShowNewSession, terminalReady, iconOnlyConversation, viewState, layoutMenu, onShowChanges, onBrowseFiles, onShowTerminal, onNewConversation, onShowModule }: {
  workspaceID: string;
  workspaceName: string;
  pending: boolean;
  /** The Runner has answered: a new conversation can be asked for. */
  ready: boolean;
  canShowNewSession: boolean;
  terminalReady: boolean;
  /** New task is in the header: New conversation keeps its icon only. */
  iconOnlyConversation: boolean;
  viewState?: ViewStateStore;
  /** The Panels and Layout menus, when the page is shown as a dock. */
  layoutMenu?: ReactNode;
  onShowChanges(): void;
  onBrowseFiles(): void;
  onShowTerminal(): void;
  onNewConversation(): void;
  onShowModule(kind: string): void;
}) {
  // Each repository's current branch: a pill whose pull request is on it opens the PR loop.
  const git = useGitSummaries();
  const branches = new Map((git.byWorkspace.get(workspaceID)?.repositories || []).map(repo => [repo.member, repo.branch]));
  if (!workspaceID && !layoutMenu) return null;
  return <div className="workspace-context-tools">
    {workspaceID && <div className="workspace-tools" role="group" aria-label={workspaceName}>
      <PullRequestPills workspaceId={workspaceID} branches={branches} onShowChanges={onShowChanges} onShowPanel={() => onShowModule('pulls')}/>
      <button className="toolbar-action phone-overflow" aria-label="Browse files" title={`Browse files · Go to file ${shortcut('Mod+P')}`} onClick={onBrowseFiles}><Icon name="folder"/><span>Files</span></button>
      <RunControl workspaceId={workspaceID} disabled={!terminalReady} onShowPanel={onShowModule}/>
      <button className="toolbar-action phone-overflow" disabled={!terminalReady} aria-label="Open terminal" title="Open a terminal in this workspace" onClick={onShowTerminal}><Icon name="terminal"/><span>Terminal</span></button>
      <NewConversationButton workspaceName={workspaceName} inWorkspace iconOnly={iconOnlyConversation} disabled={!ready || pending || !canShowNewSession} viewState={viewState} onNewConversation={onNewConversation}/>
    </div>}
    {/* Panels and Layout: how this page is arranged. */}
    {layoutMenu}
  </div>;
}
