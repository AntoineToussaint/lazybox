import { SupervisionDialog } from './Supervision';
import { NoteLine } from './WorkspaceNote';
import type { NoteView } from './workspace-notes';
import { humanError } from './human-error';
import { ArchiveWorkspaceDialog } from './CloseDialogs';
import { REVIEW_FOR_LESSONS, useLessonReviews } from './useLessonReviews';
import { peekProps } from './peek-model';
import { ActionMenu } from './ActionMenu';
import { ActionMenuItems } from './ActionMenuItems';
import { contextMenu, showMenuNotice } from './ContextMenu';
import type { MenuItem } from './context-menu-model';
import { useEffect, useRef, useState } from "react";
import type { Collection, ItemLink, Session, WorkspaceGitSummary } from "@lazybox/protocol";
import { branchSummary } from "./conversation-model";
import { agentLine, type RowGit } from "./workspace-row-model";
import { GitLine } from "./WorkspaceGitLine";
import { Icon } from "./Icons";
import { useRunner } from "./RunnerContext";
import { workspaceTerminalItem } from "./handoff";
import { useUnread } from "./useAttention";
import { ConversationProviderIcon, SessionMark, useLiveStatus } from "./LiveIndicator";
import { generatedName, repositoryGroups, suggestWorkspaceName } from "./repository-model";
import { useWorkspaceHover, WorkspaceHoverCard } from "./WorkspaceHover";
import { OwnershipDialog } from "./OwnershipPanel";
import { brokenRepositories, healthBadgeTitle } from "./workspace-health";
import "./inbox.css";

/**
 * A workspace's repositories on one line, whatever their number: the owner
 * once, then short names, "+N" for the rest ("codefly-dev · authority, cli,
 * core +2"). The full list is the tooltip, and the workspace's repository
 * dialog. Screen readers (and copy) get every "owner/name".
 */
export function RepositorySummary({ names, limit = 3 }: { names: readonly string[]; limit?: number }) {
  // Not "empty": the app-wide .empty style (a centred, padded placeholder) would make this one row tall.
  if (!names.length) return <small className="workspace-repo-names is-empty">No repositories</small>;
  const { owner, repositories } = repositoryGroups(names);
  const shown = repositories.length <= limit + 1 ? repositories : repositories.slice(0, limit);
  const hidden = repositories.length - shown.length;
  return <small className="workspace-repo-names" title={repositories.map(repo => repo.full).join("\n")}>
    <span className="sr-only">Repositories: {repositories.map(repo => repo.full).join(", ")}</span>
    <span aria-hidden="true">{owner && <span className="workspace-repo-owner">{owner} · </span>}{shown.map(repo => repo.short).join(", ")}{hidden > 0 && <span className="workspace-repo-more"> +{hidden}</span>}</span>
  </small>;
}

/** Row actions retain their original workspace identity, independently of navigation. */
export function WorkspaceRow({
  workspace,
  repositoryNames,
  selected,
  onSelect,
  onDelete,
  onClone,
  onManage,
  onAdd,
  onSaved,
  conversation,
  featured = conversation,
  git,
  batchIds,
  conversationCount,
  onNewConversation,
  onArchiveEnded,
  onDeleteConversation,
  fold,
  listedBelow = false,
  note, onNote,
  hover,
}: {
  /** What its hover card shows beyond the row (WorkspaceHover.tsx); without it, no card. */
  hover?: { sessions: readonly Session[]; summary?: WorkspaceGitSummary; links: readonly ItemLink[]; onOpenConversation(sessionId: string): void };
  /** Its conversations listed under it, and whether they are folded away. */
  fold?: { folded: boolean; count: number; toggle(): void };
  /** Its one conversation is listed under it (it has reviews nested under it), so the card does not repeat it. */
  listedBelow?: boolean;
  /** The workspace's only conversation, which the row's menu can delete. */
  conversation?: Session;
  batchIds?: readonly string[];
  /** The conversation the agent line speaks for (WorkspaceRow model: attention, then work, then newest). */
  featured?: Session;
  /** The git line; undefined until the Runner answered. */
  git?: RowGit;
  note?: NoteView;
  onNote?(): void;
  conversationCount: number;
  onNewConversation(): void;
  onArchiveEnded?(): void;
  onDeleteConversation(): void;
  workspace: Collection;
  repositoryNames: string[];
  selected: boolean;
  onSelect(): void;
  onDelete(): void;
  onClone?(): void;
  onManage(): void;
  onAdd(): void;
  onSaved(): void;
}) {
  const { api, info } = useRunner();
  const [supervising, setSupervising] = useState(false);
  const changeSupervision = async (mode: 'paused' | 'off') => {
    try {
      await api.setWorkspaceSupervision({ collectionId: workspace.id, mode, archiveWhenDone: mode === 'paused' && workspace.archiveWhenDone });
      onSaved();
    } catch (error) { showMenuNotice(humanError(error)); }
  };
  const [archiving,setArchiving] = useState(false);
  const [editing, setEditing] = useState(false);
  const [name, setName] = useState("");
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);
  const pending = useRef(false);
  const action = useRef<HTMLDetailsElement>(null);
  const unread = useUnread();
  const card = useWorkspaceHover(workspace.id);
  const marker = featured ? unread(featured) : "";
  const line = featured ? agentLine(featured, info?.profiles || [], Math.max(0, conversationCount - 1)) : undefined;
  const rename = () => { setName(workspace.name); setError(""); setEditing(true); };
  // The rename form leaves (saved, Esc or Cancel) with the focus inside it: the row's link takes it
  // back. Focus the person moved elsewhere meanwhile (during a save) stays where it is; the page, or
  // a panel around the row (where a click on a button leaves it in WebKit), is not "elsewhere".
  const link = useRef<HTMLButtonElement>(null), wasEditing = useRef(false);
  useEffect(() => {
    const node = link.current, row = node?.closest('.workspace-row'), active = document.activeElement;
    const lost = !active || active === document.body || (!!row && (active.contains(row) || row.contains(active)));
    if (wasEditing.current && !editing && lost) node?.focus();
    wasEditing.current = editing;
  }, [editing]);
  // What a previous Lazybox left here unconfirmed: shown and settled first,
  // then the action that waited for it goes on ("then").
  const [settling, setSettling] = useState<{ then(): void }>();
  const newConversation = async () => {
    if (!workspace.ownershipUncertain) return onNewConversation();
    // The Runner clears by itself what it proves stopped: then nothing is asked.
    try {
      if ((await api.getOwnership({ collectionId: workspace.id, sessionId: "" }, { timeoutMs: 30_000 })).settled) { onSaved(); onNewConversation(); return; }
    } catch { /* the dialog says what failed */ }
    setSettling({ then: onNewConversation });
  };
  const lessons = useLessonReviews();
  const reviewLessons = async () => {
    try { await lessons.start({ collectionId: workspace.id }); }
    catch (error) { showMenuNotice(`Could not start the Compound Engineering Session: ${humanError(error)}`); }
  };
  // The ⋯ menu and the row's context menu: one list.
  const items: MenuItem[] = [
    { label: "New conversation", icon: "plus", disabled: workspace.state !== "ready" && "The workspace is not ready", run: newConversation },
    workspace.ownershipUncertain && { label: "Settle unconfirmed processes…", icon: "alert", run: () => setSettling({ then: onSaved }) },
    "separator",
    workspace.state === "ready" && !workspace.missionId && { label: workspace.supervision === "paused" ? "Resume supervision…" : workspace.supervision ? "Supervision settings…" : "Supervise workspace…", icon: "checklist", run: () => setSupervising(true) },
    workspace.supervision === "supervised" && { label: "Pause supervision", icon: "pause", run: () => void changeSupervision("paused") },
    !!workspace.supervision && { label: "Remove supervision", run: () => void changeSupervision("off") },
    { label: "Add repositories…", icon: "repository", run: onAdd },
    { label: "Manage repositories…", icon: "sliders", run: onManage },
    !!onClone && { label: "Clone workspace…", icon: "plus", disabled: workspace.state !== "ready" && "The workspace is not ready", run: onClone },
    !!onNote && { label: note ? "Edit workspace note…" : "Add workspace note…", icon: "notes", shortcut: "Shift+F2", run: () => onNote?.() },
    { label: "Rename workspace", icon: "pencil", shortcut: "F2", run: rename },
    workspaceTerminalItem(api, workspace.id),
    // Compound Engineering, while it is on: a conversation that reviews this workspace's work with the person.
    lessons.available && workspace.state === "ready" && { label: REVIEW_FOR_LESSONS, icon: "notes", run: () => void reviewLessons() },
    "separator",
    !!onArchiveEnded && { label: "Archive ended conversations…", icon: "archive", run: onArchiveEnded },
    conversation && { label: "Delete conversation", danger: true, run: onDeleteConversation },
    workspace.state === "ready" && { label: "Archive workspace…", icon: "history", run: () => setArchiving(true) },
    { label: "Delete workspace…", danger: true, run: onDelete },
  ];
  return (
    <div ref={card.row} className="workspace-row" data-unread={marker || undefined} data-folded={fold?.folded || undefined} onContextMenu={editing ? undefined : contextMenu("workspace", () => items, { workspaceId: workspace.id })} onKeyDown={event => {
      if (event.key === 'F2' && event.shiftKey && !editing && onNote) { event.preventDefault(); onNote(); return; }
      if (event.key === 'F2' && !editing) { event.preventDefault(); setName(workspace.name); setError(''); setEditing(true); }
    }}>
      {editing ? (
        <form
          className="workspace-inline-rename"
          aria-label={`Rename ${workspace.name}`}
          onSubmit={async (event) => {
            event.preventDefault();
            if (pending.current || !name.trim()) return;
            pending.current = true;
            setSaving(true);
            setError("");
            try {
              await api.renameCollection({
                collectionId: workspace.id,
                name: name.trim(),
              });
              setEditing(false);
              onSaved();
            } catch (error) {
              setError(humanError(error));
            } finally {
              pending.current = false;
              setSaving(false);
            }
          }}
        >
          <label>
            <span className="sr-only">Workspace name</span>
            <input
              autoFocus
              aria-label="Workspace name"
              value={name}
              maxLength={128}
              disabled={saving}
              onFocus={(event) => event.target.select()}
              onChange={(event) => setName(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === "Escape" && !saving) {
                  event.preventDefault();
                  setEditing(false);
                }
              }}
            />
          </label>
          <div className="inline-editor-actions">
            <button
              className="rename-save"
              aria-label="Save name"
              disabled={saving || !name.trim()}
            >
              {saving ? "Saving…" : "Save"}
            </button>
            <button
              type="button"
              disabled={saving}
              onClick={() => setEditing(false)}
            >
              Cancel
            </button>
          </div>
          {error && <p role="alert">{error}</p>}
        </form>
      ) : (
        <button
          ref={link}
          className="workspace-link"
          {...(featured ? peekProps({ kind: "conversation", sessionId: featured.id, workspaceId: workspace.id, title: featured.title }) : {})}
          data-navigation-item
          data-session-id={conversation?.id}
          data-batch-id={conversation?.id}
          aria-pressed={conversation && batchIds?.length ? batchIds.includes(conversation.id) : undefined}
          aria-keyshortcuts={conversation ? "Shift+Space Shift+ArrowUp Shift+ArrowDown" : undefined}
          title={conversation ? batchIds?.length ? "Click to toggle · Shift-click to extend · Esc to clear" : "Shift-click to select a range · Shift+Space to toggle" : undefined}
          aria-current={selected ? "page" : undefined}
          onClick={onSelect}
          {...(hover ? { ...card.props, "data-hover-card": "" } : {})}
        >
          <Icon name="folder" size={16} />
          <span className="workspace-label">
            <strong>{workspace.name}{workspace.supervision && workspace.state === "ready" && <small className="supervision-tag" data-paused={workspace.supervision === "paused" || undefined}>{workspace.supervision === "paused" ? "Paused" : "Supervised"}</small>}{workspace.state === "archived" && <small> · Archived</small>}</strong>
            <RepositorySummary names={repositoryNames} />
            <GitLine git={git} fallback={branchSummary(workspace)} empty={!workspace.members.length} />
            {(fold && !fold.folded) || listedBelow ? null : featured && line ? (
              // Its conversations listed under the card say this line already; folded, it speaks for them.
              <small className="workspace-agent" title={line.tooltip}>
                <SessionMark session={featured} unread={marker} />
                {marker && <span className="sr-only">{marker === "failed" ? "Failed, unread" : "Ready for review, unread"}</span>}
                <ConversationProviderIcon session={featured} />
                <span className="workspace-agent-label">{line.title}</span>
                {line.more && <span className="workspace-agent-more" title={`${conversationCount} conversations`}>{line.more}</span>}
                <AgentStatus session={featured} />
              </small>
            ) : (
              // Every card has the same four lines, so the list reads as a grid.
              <small className="workspace-agent workspace-conversation-count">
                <span className="session-mark" aria-hidden="true"><Icon name="chat" size={11} /></span>
                <span className="workspace-agent-label">{conversationCount ? `${conversationCount} ${conversationCount === 1 ? "conversation" : "conversations"}` : "No conversation yet"}</span>
              </small>
            )}
          </span>
          {brokenRepositories(workspace).length > 0 && (
            <span className="workspace-health-warning" role="img" aria-label="Repository broken" title={healthBadgeTitle(brokenRepositories(workspace))}>
              <Icon name="alert" size={12} />
            </span>
          )}
          {workspace.ownershipUncertain && (
            <span className="workspace-owner-uncertain" role="img" aria-label="Owner uncertain" title="Owner uncertain: a previous Lazybox left agents or commands here that it can’t confirm stopped. New conversations and deleting wait until that is settled. New conversation, or Settle unconfirmed processes in this workspace’s menu, shows which and lets you stop them or say they’ve stopped.">
              <Icon name="alert" size={12} />
            </span>
          )}
        </button>
      )}
      {!editing && onNote && <NoteLine view={note} open={onNote} name={workspace.name}/>}
      {!editing && fold && (
        <button
          className="workspace-fold"
          aria-expanded={!fold.folded}
          aria-label={`${fold.folded ? "Show" : "Fold"} the ${fold.count} conversations of ${workspace.name}`}
          title={fold.folded ? `Show ${fold.count} conversations` : "Fold conversations"}
          onClick={fold.toggle}
        >
          <Icon name="chevron" size={13} />
        </button>
      )}
      {!editing && !repositoryNames.length && (
        // In the repository line's slot, so an empty workspace is the same card as any other.
        <button className="workspace-add-repositories" aria-label={`Add repositories to ${workspace.name}`} onClick={onAdd}>Add…</button>
      )}
      {!editing && generatedName(workspace.name) && (
        // A generated name says nothing about the work: one click names it, never a prompt.
        <button
          className="workspace-name-it"
          aria-label={`Name ${workspace.name}`}
          title="Give this workspace a name that says what the work is"
          onClick={() => { setName(suggestWorkspaceName(repositoryNames)); setError(""); setEditing(true); }}
        >
          <Icon name="pencil" size={11} />
          <span>Name it</span>
        </button>
      )}
      {!editing && (
        <button
          className="workspace-new-conversation icon-button"
          aria-label={`New conversation in ${workspace.name}`}
          title="New conversation"
          disabled={workspace.state !== "ready"}
          onClick={newConversation}
        >
          <Icon name="plus" size={15} />
        </button>
      )}
      {supervising && <SupervisionDialog workspace={workspace} current={conversation} close={() => setSupervising(false)} saved={onSaved}/>}
      {archiving && <ArchiveWorkspaceDialog workspace={workspace} onClose={() => setArchiving(false)} onArchived={onSaved}/>}
      {settling && (
        <OwnershipDialog target={{ collectionId: workspace.id }} title="Settle what a previous Lazybox left here" subject={workspace.name}
          what="New conversations and deleting this workspace wait" onClose={() => setSettling(undefined)}
          onSettled={() => { const then = settling.then; setSettling(undefined); onSaved(); then(); }}/>
      )}
      {!editing && (
        <ActionMenu ref={action} label={`Actions for ${workspace.name}`}>
          <ActionMenuItems items={items}/>
        </ActionMenu>
      )}
      {hover && card.open && !editing && (
        <WorkspaceHoverCard open={card.open} workspace={workspace} repositoryNames={repositoryNames} sessions={hover.sessions} summary={hover.summary} links={hover.links}
          onOpen={onSelect} onNewConversation={newConversation} onOpenConversation={hover.onOpenConversation} />
      )}
    </div>
  );
}

/**
 * The agent line's status: its words, then the time the step has taken. One
 * indicator per row (the leading mark); the elapsed time is never cut, the
 * words give way before it, and the title before both.
 */
function AgentStatus({ session }: { session: Session }) {
  const status = useLiveStatus(session);
  const elapsed = status.since !== undefined && status.text.startsWith(status.label + " · ") ? status.text.slice(status.label.length + 3) : "";
  const words = elapsed ? status.label : status.text;
  return <span className="workspace-agent-status" data-tone={status.tone} title={status.text}>
    <span className="workspace-agent-words">{words}</span>
    {elapsed && <span className="workspace-agent-elapsed"> · {elapsed}</span>}
  </span>;
}
