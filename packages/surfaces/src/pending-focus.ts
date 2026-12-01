/**
 * A focus the app asks for once the layout it needs is shown (a conversation
 * opened, a panel docked). That can take a while: a task started on another
 * Runner shows once that Runner's page loads. If the person goes on meanwhile
 * (focus moves, they press something, choose or type), the request is dropped
 * rather than taking the keyboard back from them. Focus alone does not say so:
 * in WebKit, the desktop app's engine, pressing a button moves none, and a
 * menu's choice can come without any. A key press keeps the request: typed
 * right after opening a conversation, it waits for that message box.
 *
 * Each owner (a workspace view, the dock) keeps its own request, so one never
 * takes or replaces another's; `trackFocus` puts it on the page's list, which
 * focus moved elsewhere clears, and which a closing palette consults before
 * giving focus back.
 */
export class PendingFocus<T> {
  private request: T | null = null;
  /** Asks for focus once the layout settles; a later ask replaces it. */
  ask(request: T) { this.request = request; }
  /** Focus moved: whatever was waiting is dropped. */
  moved() { this.request = null; }
  /** What is waiting, if anything. */
  get waiting(): T | null { return this.request; }
  /** Takes request to run it now: false when it was dropped or replaced since. */
  take(request: T): boolean {
    if (this.request !== request) return false;
    this.request = null;
    return true;
  }
}

const tracked = new Set<PendingFocus<unknown>>();
let listening = false;

/** Puts an owner's request on the page's list until the returned function takes it off (an unmounted view's request goes with it). */
export function trackFocus(focus: PendingFocus<unknown>): () => void {
  if (!listening && typeof document !== 'undefined') {
    listening = true;
    // Focus moved by anything else (the person, another part of the app), or the page used without moving it,
    // drops every waiting request. Heard first (capture): what the press or choice itself asks for is asked after.
    const moved = () => { for (const owner of tracked) owner.moved(); };
    for (const type of ['focusin', 'pointerdown', 'input', 'change']) document.addEventListener(type, moved, true);
  }
  tracked.add(focus);
  return () => { tracked.delete(focus); };
}

/** Whether a focus the app asked for is waiting anywhere on the page. */
export function focusWaiting(): boolean {
  for (const owner of tracked) if (owner.waiting !== null) return true;
  return false;
}

/** Gives focus back to `element` (a palette or overlay closing), unless a focus the app asked for is waiting: that one wins. */
export function restoreFocus(element: HTMLElement | null | undefined) {
  if (!element?.isConnected || focusWaiting()) return;
  element.focus?.({ preventScroll: true });
}
