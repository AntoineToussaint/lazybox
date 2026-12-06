// Screenshots a UI gate saves for review (`.cache/*.png`, uploaded when a CI
// shard fails) are artifacts, not checks: nothing reads them back. Capturing
// one needs the page's renderer to produce a frame. On a loaded CI runner,
// WebKit took longer than the step's timeout to do that after its fonts had
// loaded (new-task, CI run 47587477199: "waiting for fonts to load… fonts
// loaded", then "page.screenshot: Timeout 15000ms exceeded"), and the gate
// failed on how long a picture took, every assertion of the step passed.
//
// reviewShot captures within the step's own timeout, as before. One the
// renderer cannot produce in that time is not saved, and stderr says so; any
// other failure (a closed page, a path that cannot be written) still fails
// the gate. It never waits longer and never retries.
//
//   import { reviewShot } from './fixtures/review-shot.mjs';
//   await reviewShot(page, { path: '.cache/new-sheet-dark.png' });

/** Saves a review screenshot of `target` (a Page or a Locator), or says why it could not in time. */
export async function reviewShot(target, options) {
  try {
    return await target.screenshot(options);
  } catch (error) {
    if (error?.name !== 'TimeoutError') throw error;
    console.error(`review screenshot ${options?.path ?? '(unsaved)'} not captured in time: ${String(error.message).split('\n')[0]}`);
    return undefined;
  }
}
