import { useEffect, useRef } from 'react';
import type { Session } from '@lazybox/protocol';
import { ActionMenu } from './ActionMenu';
import { ActionMenuItems } from './ActionMenuItems';
import { runAction } from './actions';
import { requestReviewTray } from './ChangesPanel';
import { Icon } from './Icons';
import { LiveIndicator } from './LiveIndicator';
import type { MenuItem } from './context-menu-model';
import { blockedReviewer, showConversation, useReviewLauncher, type ReviewLauncher } from './review-client';
import { reviewButtonTitle, reviewInProgress, type ReviewerChoice } from './review-model';
import { useCancelReview } from './ReviewCancel';
import { showMenuNotice } from './ContextMenu';
import { useWorkspaceReview } from './useWorkspaceReview';
import './review-agents.css';

/**
 * Review from the chat (GITHUB.md, "Agent review"): the conversation header's
 * Review button, its ⋯ item and its chevron start the same review that
 * Changes → Review starts — the workspace's changes since it started,
 * committed, uncommitted and untracked — with the default reviewer (the
 * other agent, by default) or one picked for this run. The review shows in
 * the conversation (its card) and as a background tab beside it.
 */
export function useChatReview({ session, sessionID, onError }: { session?: Session; sessionID: string; onError(message: string): void }) {
  const workspaceId = session?.collectionId || '';
  const runs = useWorkspaceReview(workspaceId).review?.runs;
  // A review conversation is never itself reviewed (its `/review` reviews the
  // work it reviews); an assistant has no work to review.
  const asReviewer = runs?.find(run => run.reviewerSessionId === sessionID || run.reviewerSessionId === session?.conversationId);
  const isReviewer = !!asReviewer;
  const coding = !!session && (!session.purpose || session.purpose === 'coding');
  // One launcher per chat: the header's button, its ⋯ item and `/review`
  // (useSlashCommands.tsx) share it, and so its busy state: never two reviews at once.
  const launcher = useReviewLauncher(workspaceId, asReviewer ? { id: asReviewer.sourceSessionId, profileId: '', provider: asReviewer.sourceProvider } : coding ? session : undefined);
  const latest = useRef(onError); latest.current = onError;
  useEffect(() => { if (launcher.error) { latest.current(`Could not start the review: ${launcher.error}`); launcher.setError(''); } }, [launcher.error]);
  const shown = !!workspaceId && coding && !isReviewer && launcher.choices.length > 0;
  const conversationSessions = [sessionID, session?.conversationId, session?.previousExecutionId].filter(Boolean);
  const active = runs?.filter(run => conversationSessions.includes(run.sourceSessionId) && reviewInProgress(run));
  const running = active?.find(run => run.scope === 'changes' && !run.compare);
  const start = (choice?: ReviewerChoice, focus = '') => {
    if (launcher.unavailable) { showMenuNotice(launcher.unavailable); return; }
    const reviewer = choice || launcher.choices[0];
    if (!reviewer) return;
    // Out of capacity, signed out: nothing is started, and the notice says who and why.
    if (reviewer.blocked && !(reviewer.resetAt && reviewer.resetAt * 1000 <= Date.now())) { showMenuNotice(`${choice ? '' : 'No agent can review now: '}${blockedReviewer(reviewer)}`); return; }
    if (!launcher.activeFor({ scope: 'changes' })) showMenuNotice(`Starting ${reviewer.label}’s review…`);
    void launcher.start({ scope: 'changes' }, reviewer, focus);
  };
  // The review this conversation can cancel: the one it is the reviewer of, or its own newest one under way.
  const underWay = asReviewer ? (reviewInProgress(asReviewer) ? asReviewer : undefined) : active?.[0];
  const visible = coding && !isReviewer ? active : undefined;
  const cancelling = useCancelReview(workspaceId);
  /** The ⋯ menu's items: Review (the button folds into it in a slim panel), and Cancel review while one is under way. */
  const menuItems: MenuItem[] = [
    ...(shown ? [{ label: `Review with ${launcher.choices[0].label}`, icon: 'review', disabled: running ? 'Review already in progress' : launcher.busy ? 'A review is starting' : launcher.choices[0].blocked ? `No agent can review now: ${blockedReviewer(launcher.choices[0])}` : false, run: () => start() }] : []),
    ...(underWay ? [{ label: 'Cancel review', icon: 'stop', run: () => cancelling.request(underWay) }] : []),
  ];
  return { visible, launcher, shown, running, start, menuItems, workspaceId, asReviewer, underWay, dialog: cancelling.dialog };
}
export type ChatReview = ReturnType<typeof useChatReview>;

/**
 * The header's Review button and its chevron: one click reviews with the
 * default reviewer; the chevron picks another for this run, or opens the
 * tray. While this conversation's review runs, the button says so and shows
 * the reviewer's tab.
 */
export function ReviewChatButton({ review, keys }: { review: ChatReview; keys: string }) {
  const { launcher, shown, running, start, workspaceId } = review;
  if (!shown) return null;
  const [first] = launcher.choices;
  const busy = !!launcher.busy;
  const items: MenuItem[] = [
    ...launcher.choices.map(choice => ({ label: `Review with ${choice.label}`, icon: 'review', note: choice.blocked ? blockedReviewer(choice).slice(choice.label.length + 1) : choice.isDefault ? 'Default' : undefined, disabled: running ? 'Review already in progress' : busy ? 'A review is starting' : choice.blocked ? blockedReviewer(choice) : false, run: () => start(choice) })),
    'separator',
    { label: 'Open the review tray', icon: 'eye', run: () => { requestReviewTray(workspaceId); if (!runAction('changes.show')) showMenuNotice('Open the Changes panel to see the review tray'); } },
  ];
  return <span className="chat-review review-with" role="group" aria-label="Review this conversation's work">
    {running
      ? <button type="button" className="chat-review-button" title={`${running.reviewerLabel} is reviewing ${running.scopeLabel.toLowerCase()}: show its conversation`} onClick={() => showConversation({ collectionId: workspaceId, sessionId: running.reviewerSessionId })}>
        <LiveIndicator tone="busy"/><span>Reviewing</span>
      </button>
      : <button type="button" className="chat-review-button" disabled={busy || !!first.blocked} title={first.blocked ? `No agent can review now: ${blockedReviewer(first)}` : reviewButtonTitle(first, keys)} aria-label={`Review with ${first.label}`} onClick={() => start()}>
        <Icon name="review" size={14}/><span>{busy ? 'Starting…' : 'Review'}</span>
      </button>}
    <ActionMenu className="review-with-more chat-review-more" label="Choose the reviewer" title="Choose the reviewer for this run" summary={<Icon name="chevron" size={12}/>}>
      <ActionMenuItems icons items={items}/>
    </ActionMenu>
  </span>;
}
