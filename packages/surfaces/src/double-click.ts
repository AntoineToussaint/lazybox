import type { MouseEvent } from 'react';

// Where the first press of the latest click (or double-click) landed. A page
// can move between the two presses, and the second then lands on another row.
let first: EventTarget | null = null;
if (typeof document !== 'undefined') {
  document.addEventListener('mousedown', event => { if (event.detail <= 1) first = event.target; }, true);
}

/**
 * Props for a row whose double-click does what its dialog's main button does
 * with it. Both presses must land on that row, and the second selects no
 * text; text can still be selected by dragging. Without `activate` the row
 * cannot be chosen, and nothing happens.
 */
export function doubleClickTo(activate: (() => void) | undefined) {
  return {
    onMouseDown: (event: MouseEvent) => { if (event.detail > 1 && !(event.target instanceof HTMLInputElement)) event.preventDefault(); },
    onDoubleClick: (event: MouseEvent) => { if (activate && first instanceof Node && event.currentTarget.contains(first)) activate(); },
  };
}
