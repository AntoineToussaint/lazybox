import { useEffect } from 'react';

/**
 * Whether this page shows the theme: the stylesheet the appearance module
 * creates is applied and its tokens reach the document. A policy that refuses
 * that stylesheet (a nonce in style-src turns 'unsafe-inline' off) leaves the
 * element in place with no sheet and every token unset.
 */
export function pageShowsTheme(doc: Document = document): boolean {
  const style = doc.getElementById('lazybox-appearance') as HTMLStyleElement | null;
  if (!style?.sheet) return false;
  const root = getComputedStyle(doc.documentElement);
  return !!root.getPropertyValue('--bg').trim() && !!root.getPropertyValue('--text').trim();
}

/**
 * Tells the host, once, that a page rendered with its theme. The launcher
 * that started this build waits for it (the host writes its receipt): a
 * window that opens blank or unstyled is then a failed launch, not a success.
 * Mounted outside the error boundary, so it reports whatever the app shows:
 * it says a themed page rendered, not that the workspace in it works.
 */
export function ReportReady({ report }: { report: () => Promise<unknown> }) {
  useEffect(() => {
    // No animation frame: WebKit delivers none to a window that is covered, on
    // another Space or behind a locked screen, and an unattended launch must
    // still report. Reading computed style resolves it whether or not the
    // window is painted. A few tries, for a stylesheet applied a moment late.
    let tries = 0, timer: ReturnType<typeof setTimeout> | undefined;
    const attempt = () => {
      if (pageShowsTheme()) void report().catch(error => console.error('Could not report the page ready', error));
      else if (++tries < READY_TRIES) timer = setTimeout(attempt, 250);
      else console.error(THEME_MISSING);
    };
    attempt();
    return () => clearTimeout(timer);
  }, [report]);
  return null;
}
const READY_TRIES = 8;
/** Logged when the page gives up: the launcher is never told this window is ready. */
export const THEME_MISSING = 'The theme did not apply to this page; the launcher is not told it is ready';
