import { humanError } from './human-error';
import { useState } from 'react';
import type { Collection, Session } from '@lazybox/protocol';
import { ArchiveConversationDialog, ArchiveWorkspaceDialog } from './CloseDialogs';
import { DeleteWorkspaceDialog } from './DeleteWorkspaceDialog';
import { Icon } from './Icons';
import { useRunner } from './RunnerContext';
import { useActions } from './actions';
import { showMenuNotice } from './ContextMenu';
import { useLessonReviews, type LessonClose } from './useLessonReviews';
import './lesson-review.css';

const FINISH: Record<Exclude<LessonClose, ''>, string> = {
  archive_workspace: 'Archive workspace…',
  delete_workspace: 'Delete workspace…',
  archive_conversation: 'Archive conversation…',
};

/**
 * The review conversation's way to finish the close it was started from: a
 * bar above the chat ("Session done? → Delete workspace…") that opens the
 * close's own dialog, as the workspace's menu does.
 */
export function LessonReviewBar({ session, onFinished }: { onFinished?(): void; session: Pick<Session, 'id' | 'lessonReview'> }) {
  const { api } = useRunner();
  const review = session.lessonReview;
  const [open, setOpen] = useState<{ workspace?: Collection; reviewed?: Session }>();
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(false);
  if (!review?.close || !(review.close in FINISH)) return null;
  const close = review.close as Exclude<LessonClose, ''>;
  const finish = async () => {
    setLoading(true); setError('');
    try {
      if (close === 'archive_conversation') {
        const { session: reviewed } = await api.getSession({ sessionId: review.sessionId });
        if (!reviewed) throw new Error('The conversation reviewed is gone.');
        setOpen({ reviewed });
      } else {
        const { collection } = await api.getCollection({ collectionId: review.collectionId });
        if (!collection) throw new Error('The workspace reviewed is gone.');
        setOpen({ workspace: collection });
      }
    } catch (failure) { setError(humanError(failure)); }
    finally { setLoading(false); }
  };
  const done = () => setOpen(undefined);
  return <section className="lesson-review-bar" aria-label="Finish closing the reviewed work">
    <Icon name="notes" size={14}/>
    <span>Session done? Finish closing {review.subject ? <>“{review.subject}”</> : 'the work'}.</span>
    <button type="button" disabled={loading} onClick={() => void finish()}>{FINISH[close]}</button>
    {error && <span className="lesson-review-error" role="alert">{error}</span>}
    {open?.workspace && close === 'archive_workspace' && <ArchiveWorkspaceDialog workspace={open.workspace} endReview={session.id} onArchived={onFinished} offerReview={false} onClose={done}/>}
    {open?.workspace && close === 'delete_workspace' && <DeleteWorkspaceDialog workspace={open.workspace} offerReview={false} onClose={done} onDeleted={onFinished || done}/>}
    {open?.reviewed && <ArchiveConversationDialog session={open.reviewed} onArchived={onFinished} offerReview={false} onClose={done}/>}
  </section>;
}

/**
 * ⌘K "Compound Engineering Session": the page's conversation, or its workspace when
 * none is shown, reviewed for lessons with the person. Only while Compound
 * Engineering is on, and never a review of a review.
 */
export function LessonReviewActions({ workspaceId, session }: { workspaceId: string; session?: Pick<Session, 'id' | 'lessonReview'> }) {
  const { available, start } = useLessonReviews();
  useActions({
    'lessons.review': available && !session?.lessonReview && {
      run: () => void start({ collectionId: workspaceId, sessionId: session?.id }).catch(error => showMenuNotice(`Could not start the Compound Engineering Session: ${humanError(error)}`)),
    },
  });
  return null;
}
