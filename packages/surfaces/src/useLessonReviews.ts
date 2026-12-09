import { useCallback } from 'react';
import { showMenuNotice } from './ContextMenu';
import { conversationOpeners } from './conversation-requests';
import { extensionHasGrant } from './extension-grants';
import { useRunner } from './RunnerContext';
import { useExtensions } from './useExtensions';

/**
 * Compound Engineering's review of a piece of work for lessons, with the
 * person (EXTENSIONS.md): a conversation in the work's workspace that
 * summarises what happened and proposes instruction edits to discuss and
 * approve (StartLessonReview). Closing work offers it first; choosing it
 * leaves the work as it is, and the review's bar finishes the close.
 */

/** The close the person started, which the review's bar finishes. */
export type LessonClose = '' | 'archive_workspace' | 'delete_workspace' | 'archive_conversation';
/** The work: a workspace, and one of its conversations or none. */
export type LessonWork = { collectionId: string; sessionId?: string };

export const REVIEW_FIRST = 'Start a Compound Engineering Session first';
export const REVIEW_FOR_LESSONS = 'Compound Engineering Session';

/** Whether Lessons (Compound Engineering) is on, and starting a review: it opens as a tab. */
export function useLessonReviews() {
  const { api, refresh } = useRunner();
  const { value } = useExtensions();
  const available = !!value?.extensions.some(extension => extensionHasGrant(extension, 'review:archives'));
  const start = useCallback(async (work: LessonWork, close: LessonClose = '') => {
    const { session } = await api.startLessonReview({ collectionId: work.collectionId, sessionId: work.sessionId || '', close }, { timeoutMs: 120_000 });
    if (!session) throw new Error('The Runner did not start the review.');
    refresh();
    conversationOpeners()?.open({ collectionId: session.collectionId, sessionId: session.id, commandId: '' }, 'tab');
    showMenuNotice(`Opened “${session.title || 'Lessons'}”`);
    return session;
  }, [api, refresh]);
  return { available, start };
}

/**
 * What a close dialog offers before closing: the review, which leaves the
 * work as it is (`onStarted` closes the dialog). Undefined while Compound
 * Engineering is off, or where the close is the review's own finish.
 */
export function useLessonOffer(work: LessonWork | undefined, close: LessonClose, onStarted: () => void, offer = true) {
  const { available, start } = useLessonReviews();
  if (!available || !offer || !work?.collectionId) return undefined;
  const what = close === 'delete_workspace' ? 'Nothing is deleted' : 'Nothing is archived';
  return {
    label: REVIEW_FIRST, working: 'Starting the session…',
    hint: `A Compound Engineering Session is a conversation that reviews this work with you and proposes improvements to the repository instructions, which you then accept in Settings → Learning. ${what} now: when you are done, the bar above that conversation finishes it.`,
    run: async () => { await start(work, close); onStarted(); },
  };
}

