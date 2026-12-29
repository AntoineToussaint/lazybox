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

/**
 * Keeping the scroll range a held thumb maps its track to (`range`, px) after
 * rows were exchanged under it and the range became `height`: the spacer
 * below the rows takes up the difference as far as it can (`below`, its new
 * height), and what is left when the rows came out taller than assumed and
 * nothing is left below comes out of the spacer above (`above`, px to take
 * from it, with the offset moved up as much), when it holds that much.
 */
export function holdRangePlan(range: number, height: number, below: number, aboveSpacer: number): { below: number; above: number } {
  const next = Math.max(0, below + range - height);
  const over = height - (below - next) - range;
  return { below: next, above: over >= 1 && aboveSpacer >= over ? over : 0 };
}

type HeightFit = { base: number; perChar: number; sample: number };

export function refineHeightFit(previous: HeightFit, next: HeightFit, reset: boolean): HeightFit {
  // Both fits include the older rows. Deliberately damp the full refit by
  // the fraction of new rows so one uneven page has less influence on the
  // unseen history spacer. Measured rows still use their exact heights.
  // Initial measurements and rewrapping start a fresh fit.
  if (reset || !previous.sample || next.sample <= previous.sample) return next;
  const weight = (next.sample - previous.sample) / next.sample;
  return {
    base: previous.base + weight * (next.base - previous.base),
    perChar: previous.perChar + weight * (next.perChar - previous.perChar),
    sample: next.sample,
  };
}
