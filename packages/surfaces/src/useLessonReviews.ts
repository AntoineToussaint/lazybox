import { useCallback, useEffect, useState } from 'react';
import type { Session } from '@lazybox/protocol';
import { conversationOpeners } from './conversation-requests';
import { extensionHasGrant } from './extension-grants';
import { useRunnerIdentity } from './RunnerDirectory';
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
export type LessonWork = { collectionId: string; sessionId?: string; conversationId?: string };

export const REVIEW_FIRST = 'Review lessons first (Compound Engineering)';
export const REVIEW_FOR_LESSONS = 'Compound Engineering Session';

/** Whether Lessons (Compound Engineering) is on, and starting a review: it opens beside the work in its own dialog. */
export function useLessonReviews() {
  const { id: runner } = useRunnerIdentity();
  const { api, refresh } = useRunner();
  const { value } = useExtensions();
  const available = !!value?.extensions.some(extension => extensionHasGrant(extension, 'review:archives'));
  const start = useCallback(async (work: LessonWork, close: LessonClose = '') => {
    const host = conversationOpeners();
    if (!host) throw new Error('Open Lessons from the workspace window.');
    const { session } = await api.startLessonReview({ collectionId: work.collectionId, sessionId: work.sessionId || '', close }, { timeoutMs: 120_000 });
    if (!session) throw new Error('The Runner did not start the review.');
    refresh();
    host.lessons(session, runner);
    return session;
  }, [api, refresh, runner]);
  return { available, start };
}

/**
 * What a close dialog offers before closing: the review, which leaves the
 * work as it is (`onStarted` closes the dialog). Undefined while Compound
 * Engineering is off, or where the close is the review's own finish.
 */
export function useLessonOffer(work: LessonWork | undefined, close: LessonClose, onStarted: () => void, offer = true) {
  const { available, start } = useLessonReviews();
  const { api, info } = useRunner();
  const collectionId = work?.collectionId;
  const sessionId = work?.sessionId || '';
  const conversation = work?.conversationId || sessionId;
  const key = JSON.stringify([collectionId, conversation]);
  const [eligible, setEligible] = useState('');
  const matches = useCallback((s: Session) => {
    const review = s.lessonReview;
    return !!review && review.collectionId === collectionId &&
      (conversation ? review.conversationId === conversation || review.sessionId === sessionId : !review.conversationId && !review.sessionId);
  }, [collectionId, conversation, sessionId]);
  const check = available && offer && !!collectionId && !info?.sessions.some(matches);
  // Info only contains live agents. Check retained reviews too, including
  // earlier attempts of the same conversation. Never delay the close itself.
  useEffect(() => {
    setEligible('');
    if (!check) return;
    const controller = new AbortController();
    const { signal } = controller;
    void (async () => {
      for (let offset = 0; !signal.aborted; offset += 100) {
        const page = await api.listHistory({ collectionId, offset, limit: 100 }, {signal, timeoutMs: 10000});
        if (signal.aborted || page.sessions.some(matches)) return;
        if (!page.hasMore) { setEligible(key); return; }
      }
    })().catch(() => { /* On uncertain history, Lessons remains available from the menu. */ });
    return () => controller.abort();
  }, [api, check, collectionId, key, matches]);
  if (!check || eligible !== key) return undefined;
  return {
    label: REVIEW_FIRST, confirm: 'Start review', working: 'Starting review…',
    hint: 'Review in a separate panel. Nothing closes until you confirm.',
    run: async () => { await start(work, close); onStarted(); },
  };
}
