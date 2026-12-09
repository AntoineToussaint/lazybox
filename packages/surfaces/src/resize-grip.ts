/**
 * A window resized from its corner (`resize: both`). The browser grows a
 * centred window on both sides, so its corner would move at half the
 * pointer's speed; a press on the corner first pins the window where it is,
 * so the corner follows the pointer.
 */

/** How close to a window's bottom-right corner a press is on its resize corner, in pixels. */
export const GRIP = 18;

/** Whether a press at (x, y) is on the window's resize corner. */
export function onResizeGrip(node: Element, x: number, y: number): boolean {
  if (getComputedStyle(node).resize === 'none') return false;
  const bounds = node.getBoundingClientRect();
  return x >= bounds.right - GRIP && x <= bounds.right && y >= bounds.bottom - GRIP && y <= bounds.bottom;
}

/** Pins the window at its current place (left and top, no margin), so it grows only to the right and down. */
export function pinForResize(node: HTMLElement): void {
  const bounds = node.getBoundingClientRect();
  Object.assign(node.style, { margin: '0', left: `${bounds.left}px`, top: `${bounds.top}px`, right: 'auto', bottom: 'auto' });
}
