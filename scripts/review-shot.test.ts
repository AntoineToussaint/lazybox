import test from 'node:test';
import assert from 'node:assert/strict';
import { chromium } from './fixtures/playwright.mjs';
import { reviewShot } from './fixtures/review-shot.mjs';

// A review screenshot the renderer cannot produce within the step's time does
// not fail the gate (new-task failed CI that way with every assertion passed);
// a plain screenshot does, which is the reproduction.
test('a review screenshot the renderer cannot produce in time is skipped, not a failed gate', async () => {
  const browser = await chromium.launch();
  try {
    const page = await browser.newPage({ viewport: { width: 640, height: 400 } });
    page.setDefaultTimeout(1500);
    await page.setContent('<h1>Start something</h1>');
    // The renderer cannot produce a frame while the page's main thread is busy, as on a starved runner.
    const busy = () => page.evaluate(() => { setTimeout(() => { const end = Date.now() + 3000; while (Date.now() < end); }, 0); });
    await busy();
    await assert.rejects(page.screenshot(), { name: 'TimeoutError' });
    await page.waitForFunction(() => true, undefined, { timeout: 10000 });
    await busy();
    assert.equal(await reviewShot(page, {}), undefined);
    // An element screenshot (a Locator) is a review screenshot too.
    await page.waitForFunction(() => true, undefined, { timeout: 10000 });
    await busy();
    assert.equal(await reviewShot(page.locator('h1'), {}), undefined);
    // Once it can draw again, both are captured as before.
    await page.waitForFunction(() => true, undefined, { timeout: 10000 });
    assert.ok((await reviewShot(page, {}))?.length);
    assert.ok((await reviewShot(page.locator('h1'), {}))?.length);
  } finally {
    await browser.close();
  }
});

test('any other screenshot failure still fails the gate', async () => {
  const broken = { screenshot: async () => { throw Object.assign(new Error('Target page, context or browser has been closed'), { name: 'Error' }); } };
  await assert.rejects(reviewShot(broken, { path: '.cache/x.png' }), /has been closed/);
});
