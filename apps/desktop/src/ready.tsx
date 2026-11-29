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
 * Mounted outside the error boundary, so it reports whatever the app shows.
 */
export function ReportReady({ report }: { report: () => Promise<unknown> }) {
  useEffect(() => {
    const frame = requestAnimationFrame(() => {
      if (pageShowsTheme()) void report().catch(error => console.error('Could not report the page ready', error));
      else console.error('The theme did not apply to this page; the launcher is not told it is ready');
    });
    return () => cancelAnimationFrame(frame);
  }, [report]);
  return null;
}
