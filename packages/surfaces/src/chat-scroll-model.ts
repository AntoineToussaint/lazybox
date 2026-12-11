/**
 * The pure arithmetic of the chat pane's scrolling (useChatScroll.ts).
 */

/**
 * How much of a correction kept in the history spacer (`owed`, px; positive:
 * the spacer holds more than the history it stands for) can go back into the
 * scroll offset now without moving anything on screen. Moving it means
 * scrolling up by it and shrinking the spacer as much; the offset cannot go
 * above the top of the range, so at `scrollTop` 0 (Home, a fling to the top)
 * nothing of a positive debt can go: the browser would clamp the scroll while
 * the spacer still shrank, and the text would jump up. A negative debt grows
 * the spacer first and scrolls down after it, so it always goes whole.
 */
export function settleableDebt(owed: number, scrollTop: number): number {
  if (!owed) return 0;
  if (owed < 0) return owed;
  return Math.min(owed, Math.max(0, Math.floor(scrollTop)));
}
