import { humanError } from './human-error';
import { useMemo, useSyncExternalStore } from 'react';
import type { RunnerClient } from '@lazybox/client-core';
import type { AddReviewCommentRequest, ReviewComment, ReviewRun, WorkspaceReview } from '@lazybox/protocol';
import { reviewMessage } from './review-model';
import { conversationName } from './conversation-model';
import { useRunner } from './RunnerContext';


/** One workspace's review comments, shared by every panel of the window (the
 * diff and the tray read the same snapshot) and kept current with the Runner,
 * which holds them for every window: re-read every few seconds while the
 * window is visible, at once when it regains focus, and after each change. */
type PendingReview = { key: string; source: string; label: string };
type Snapshot = { starting: PendingReview[]; review?: WorkspaceReview; error: string; loaded: boolean };
const POLL_MS = 4000;

class ReviewSource {
  snapshot: Snapshot = { starting: [], error: '', loaded: false };

  private listeners = new Set<() => void>();
  private timer?: ReturnType<typeof setInterval>;
  private loading = false;
  // A read that started before a change must not undo it on screen.
  private changes = 0;
  constructor(readonly api: RunnerClient, readonly workspaceId: string) {}
  private set(next: Partial<Snapshot>) { this.snapshot = { ...this.snapshot, ...next }; for (const listener of this.listeners) listener(); }
  private wake = () => { if (document.visibilityState === 'visible') void this.load(); };
  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    if (this.listeners.size === 1) {
      void this.load();
      this.timer = setInterval(() => { if (document.visibilityState === 'visible') void this.load(); }, POLL_MS);
      window.addEventListener('focus', this.wake); document.addEventListener('visibilitychange', this.wake);
    }
    return () => {
      this.listeners.delete(listener);
      if (!this.listeners.size) { clearInterval(this.timer); window.removeEventListener('focus', this.wake); document.removeEventListener('visibilitychange', this.wake); }
    };
  };
  get = () => this.snapshot;
  async load() {
    if (this.loading || !this.workspaceId) return;
    this.loading = true;
    const before = this.changes;
    try { const review = await this.api.listReviewComments({ collectionId: this.workspaceId }, { timeoutMs: 15000 }); if (before === this.changes) this.set({ review, error: '', loaded: true }); }
    catch (error) { if (before === this.changes) this.set({ error: humanError(error), loaded: true }); }
    finally { this.loading = false; }
  }
  // No synthetic session ID enters saved layouts or transcript requests.
  begin(pending: PendingReview) {
    if (this.snapshot.starting.some(item => item.key === pending.key)) return false;
    this.set({ starting: [...this.snapshot.starting, pending] });
    return true;
  }
  finish(pending: PendingReview, run?: ReviewRun) {
    const starting = this.snapshot.starting.filter(item => item !== pending);
    const review: WorkspaceReview = this.snapshot.review ?? { $typeName: 'lazybox.bench.v1.WorkspaceReview', comments: [], autoResolve: false, addedId: '', runs: [] };
    // A poll can already have newer findings or even a completed review.
    if (!run || review.runs.some(item => item.id === run.id)) { this.set({ starting }); return; }
    this.changes++;
    this.set({ starting, review: { ...review, runs: [run, ...review.runs] } });
  }
  /** Runs a change; the reply is the whole review, so every panel updates at once. */
  async change(call: (api: RunnerClient) => Promise<WorkspaceReview>) {
    const review = await call(this.api);
    this.changes++;
    this.set({ review, error: '', loaded: true });
    return review;
  }
}
// Workspace IDs are local to one Runner. A late start receipt belongs to the
// client that launched it, even after reconnecting or changing Runners.
const sources = new WeakMap<RunnerClient, Map<string, ReviewSource>>();
export function reviewSource(api: RunnerClient, workspaceId: string) {
  let workspaces = sources.get(api);
  if (!workspaces) { workspaces = new Map(); sources.set(api, workspaces); }
  let source = workspaces.get(workspaceId);
  if (!source) { source = new ReviewSource(api, workspaceId); workspaces.set(workspaceId, source); }
  return source;
}
export function refreshWorkspaceReview(api: RunnerClient, workspaceId: string) { void sources.get(api)?.get(workspaceId)?.load(); }

export function useWorkspaceReview(workspaceId: string) {
  const { api } = useRunner();
  const source = reviewSource(api, workspaceId);
  const snapshot = useSyncExternalStore(source.subscribe, source.get);
  const collectionId = workspaceId;
  return useMemo(() => ({
    ...snapshot,
    comments: snapshot.review?.comments || [],
    autoResolve: !!snapshot.review?.autoResolve,
    refresh: () => source.load(),
    add: (request: Omit<AddReviewCommentRequest, 'collectionId' | '$typeName' | '$unknown'>) => source.change(client => client.addReviewComment({ ...request, collectionId })),
    edit: (id: string, body: string) => source.change(client => client.editReviewComment({ collectionId, id, body })),
    remove: (id: string) => source.change(client => client.deleteReviewComment({ collectionId, id })),
    /** `note` is a dismissal's reason. */
    setDisposition: (ids: string[], disposition: string, to?: { sessionId: string; sessionTitle: string }, note = '') =>
      source.change(client => client.setReviewDisposition({ collectionId, ids, disposition, sessionId: to?.sessionId || '', sessionTitle: to?.sessionTitle || '', note })),
    /** `closeReviewers`: end and archive each reviewer this send leaves with nothing to hand on (the Runner decides which). */
    async send(comments: ReviewComment[], sessionId: string, closeReviewers = false) {
      let { session } = await api.getSession({ sessionId });
      const visited = new Set<string>();
      while (session?.collectionId === collectionId && session.successorExecutionId) {
        if (visited.has(session.id)) throw new Error('The destination conversation has an invalid continuation.');
        visited.add(session.id);
        ({ session } = await api.getSession({ sessionId: session.successorExecutionId }));
      }
      if (!session || session.collectionId !== collectionId) throw new Error('The destination conversation is unavailable.');
      if (session.closed) ({ session } = await api.resumeSession({ sessionId: session.id }));
      if (!session || session.collectionId !== collectionId) throw new Error('The destination conversation is unavailable.');
      // A lost receipt or a second click in another window checks the same delivery.
      const revisions = comments.map(c => c.id + ':' + c.updatedAtUnix).sort();
      const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(JSON.stringify(revisions)));
      const operationId = 'review-send-' + Array.from(new Uint8Array(digest), byte => byte.toString(16).padStart(2, '0')).join('');
      const receipt = await api.apply({ sessionId: session.id, operationId, operation: { case: 'message', value: { text: reviewMessage(comments) } } }, { timeoutMs: 30000 });
      if (receipt.error || receipt.delivery === 'failed') throw new Error(receipt.error || 'Could not send the review.');
      const destination = session;
      try {
        await source.change(client => client.setReviewDisposition({ collectionId, ids: comments.map(c => c.id), disposition: 'sent', sessionId: destination.id, sessionTitle: conversationName(destination, ''), closeReviewers }));
      } catch (error) {
        void source.load();
        throw new Error('Sent. The review findings could not be marked as sent: ' + humanError(error));
      }
      return destination.id;
    },
    /** A review's loop: pause, resume, stop, take_over, or loop (with its mode and rounds). */
    updateRun: (reviewId: string, action: string, loop = '', maxRounds = 0) => source.change(client => client.updateReviewRun({ collectionId, reviewId, action, loop, maxRounds })),
    /** Cancel a review under way: its reviewer's turn interrupted and session ended, its findings kept. */
    cancelRun: (reviewId: string) => source.change(client => client.cancelReview({ collectionId, reviewId }, { timeoutMs: 30000 })),
    setAutoResolve: (enabled: boolean) => source.change(client => client.setReviewAutoResolve({ collectionId, enabled })),
  }), [snapshot, source, collectionId, api]);
}
export type WorkspaceReviewState = ReturnType<typeof useWorkspaceReview>;
