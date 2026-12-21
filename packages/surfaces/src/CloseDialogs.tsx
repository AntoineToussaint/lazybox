import { useEffect, useState } from 'react';
import { humanError } from './human-error';
import { showMenuNotice } from './ContextMenu';
import type { Collection, Session } from '@lazybox/protocol';
import { ConfirmDialog, ConfirmWarning } from './ConfirmDialog';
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
  const { api, refresh, info } = useRunner();
  const review = useLessonOffer({ collectionId: workspace.id }, 'archive_workspace', onClose, offerReview);
  const [sessions, setSessions] = useState<string[]>();
  const [error, setError] = useState('');
  const [revision, reload] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    setSessions(undefined);
    setError('');
    void api.getCollection({ collectionId: workspace.id }, { signal: controller.signal }).then(result => {
      if (controller.signal.aborted) return;
      if (result.collection?.ownershipUncertain) setError('Resolve workspace ownership before archiving.');
      else if (result.collection?.state !== 'ready') setError('This workspace is no longer available to archive.');
      else setSessions(result.archiveSessionIds);
    }, err => { if (!controller.signal.aborted) setError(humanError(err)); });
    return () => controller.abort();
  }, [api, workspace.id, revision]);
  const count = sessions?.length ?? 0;
  const names = new Map(info?.sessions.map(session => [session.id, conversationName(session)]));
  return <ConfirmDialog title="Archive workspace?" closeLabel="Cancel archiving" subject={workspace.name}
    confirm={count ? `End ${count} ${count === 1 ? 'session' : 'sessions'} and archive` : 'Archive workspace'}
    working={count ? 'Ending sessions…' : 'Archiving…'} tone={count ? 'danger' : 'primary'} focus="cancel" option={review}
    status={!sessions && !error ? 'Checking open sessions…' : undefined} error={error} canConfirm={!!sessions}
    details={!!count && <ConfirmWarning title={`This ends ${count} open ${count === 1 ? 'session' : 'sessions'}${endReview && sessions?.includes(endReview) ? ', including this review' : ''}`}>
      <p>Any work in progress and commands owned by these sessions will stop.</p>
      <ul className="archive-sessions">{sessions?.map(id => <li key={id}>{names.get(id) || id}</li>)}</ul>
    </ConfirmWarning>}
    onClose={onClose} onConfirm={async () => {
      try {
        await api.archiveCollection({ collectionId: workspace.id, endSessionIds: sessions }, { timeoutMs: 120_000 });
      } catch (err) {
        setSessions(undefined);
        reload(n => n + 1);
        refresh();
        throw err;
      }
      refresh();
      onClose();
      onArchived?.();
    }}>Keep the worktrees, artifacts and conversation history. Archived workspaces are closed to new conversations.</ConfirmDialog>;
}

/** Archiving asks first: it is reversible, but the conversation leaves the lists. */
export function ArchiveConversationDialog({ session, offerReview = true, onClose, onArchived }: { onArchived?(): void; session: Session; offerReview?: boolean; onClose(): void }) {
  const { api, refresh } = useRunner();
  const review = useLessonOffer(session.collectionId ? { collectionId: session.collectionId, sessionId: session.id, conversationId: session.conversationId } : undefined, 'archive_conversation', onClose, offerReview && !session.lessonReview);
  return <ConfirmDialog title="Archive conversation?" label="Archive conversation" closeLabel="Cancel archiving" subject={conversationName(session)} option={review}
    kept={session.busy && !session.closed ? 'Its agent keeps working on this turn. If it needs you, it comes back to the list.' : undefined}
    tone="primary" confirm="Archive" working="Archiving…" onClose={onClose}
    onConfirm={async () => { await api.archiveConversation({ sessionId: session.id, archived: true }); refresh(); showMenuNotice(`Archived “${conversationName(session, 'conversation')}” · it is in History`); onClose(); onArchived?.(); }}>
    It leaves Workspaces and Agents. Nothing is deleted: History keeps it, and Unarchive brings it back.
  </ConfirmDialog>;
}
