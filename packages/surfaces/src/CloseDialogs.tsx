import { showMenuNotice } from './ContextMenu';
import type { Collection, Session } from '@lazybox/protocol';
import { ConfirmDialog } from './ConfirmDialog';
import { conversationName } from './conversation-model';
import { useRunner } from './RunnerContext';
import { useLessonOffer } from './useLessonReviews';

/**
 * The dialogs that close work without deleting it: archiving a workspace, and
 * a conversation. Each offers Compound Engineering's review first while it is
 * on (useLessonReviews.ts), except where the close is that review's finish.
 */

/** Archiving a workspace asks first; a review that finishes the close is ended with it (`endReview`). */
export function ArchiveWorkspaceDialog({ workspace, endReview, offerReview = true, onClose, onArchived }: {
  workspace: Pick<Collection, 'id' | 'name'>; endReview?: string; offerReview?: boolean; onClose(): void; onArchived?(): void;
}) {
  const { api, refresh } = useRunner();
  const alternative = useLessonOffer({ collectionId: workspace.id }, 'archive_workspace', onClose, offerReview);
  return <ConfirmDialog title="Archive workspace?" subject={workspace.name} confirm="Archive workspace" working="Archiving…" tone="primary" alternative={alternative}
    kept={endReview ? 'This Compound Engineering Session ends first: archiving waits for the workspace’s agents.' : undefined}
    onClose={onClose} onConfirm={async () => {
      if (endReview) await api.closeSession({ sessionId: endReview });
      await api.archiveCollection({ collectionId: workspace.id });
      refresh();
      onClose();
      onArchived?.();
    }}>Archiving keeps the worktrees and artifacts and closes this workspace to new conversations. Active sessions must finish first.</ConfirmDialog>;
}

/** Archiving asks first: it is reversible, but the conversation leaves the lists. */
export function ArchiveConversationDialog({ session, offerReview = true, onClose }: { session: Session; offerReview?: boolean; onClose(): void }) {
  const { api, refresh } = useRunner();
  const alternative = useLessonOffer(session.collectionId ? { collectionId: session.collectionId, sessionId: session.id } : undefined, 'archive_conversation', onClose, offerReview && !session.lessonReview);
  return <ConfirmDialog title="Archive conversation?" label="Archive conversation" closeLabel="Cancel archiving" subject={conversationName(session)} alternative={alternative}
    kept={session.busy && !session.closed ? 'Its agent keeps working on this turn. If it needs you, it comes back to the list.' : undefined}
    tone="primary" confirm="Archive" working="Archiving…" onClose={onClose}
    onConfirm={async () => { await api.archiveConversation({ sessionId: session.id, archived: true }); refresh(); showMenuNotice(`Archived “${conversationName(session, 'conversation')}” · it is in History`); onClose(); }}>
    It leaves Workspaces and Agents. Nothing is deleted: History keeps it, and Unarchive brings it back.
  </ConfirmDialog>;
}
