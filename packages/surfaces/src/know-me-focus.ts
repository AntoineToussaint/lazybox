import { useEffect, useState } from 'react';

/**
 * "Answered by Know Me" in a conversation opens the entry of Know Me's
 * answer log that says why. The page may not be mounted yet when it is asked
 * for, so the request waits here until the page reads it.
 */
const FOCUS = 'lazybox-know-me-focus';
let pending = '';

export function focusKnowMeEntry(id: string) {
  pending = id;
  window.dispatchEvent(new CustomEvent<string>(FOCUS, { detail: id }));
}

/** The log entry asked for, if any: read once by the page that shows it. */
export function useKnowMeFocus(): string {
  const [id, setId] = useState(() => { const asked = pending; pending = ''; return asked; });
  useEffect(() => {
    const listener = (event: Event) => { pending = ''; setId((event as CustomEvent<string>).detail); };
    window.addEventListener(FOCUS, listener);
    return () => window.removeEventListener(FOCUS, listener);
  }, []);
  return id;
}
