// Browser smoke test for a built Pages artifact: the homepage, the guides and their redirects.
import assert from 'node:assert/strict';
import { createReadStream, existsSync, statSync } from 'node:fs';
import { createServer } from 'node:http';
import { extname, resolve, sep } from 'node:path';
import { chromium } from 'playwright';
import { collectPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';

const base = process.env.DOCS_BASE || '/';
const root = resolve('.cache/site');
const mime = { '.html': 'text/html', '.js': 'text/javascript', '.css': 'text/css', '.json': 'application/json', '.svg': 'image/svg+xml', '.webp': 'image/webp', '.mp4': 'video/mp4' };
const server = createServer((req, res) => {
  const path = new URL(req.url, 'http://localhost').pathname;
  const file = resolve(root, '.' + path.slice(base.length - 1));
  if (path.startsWith(base) && (file === root || file.startsWith(root + sep))) {
    const asset = [file, file + '.html', resolve(file, 'index.html')].find(p => existsSync(p) && statSync(p).isFile());
    if (asset) {
      res.writeHead(200, { 'content-type': mime[extname(asset)] || 'application/octet-stream' });
      createReadStream(asset).pipe(res);
      return;
    }
  }
  res.writeHead(404).end();
});
await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
let browser;
try {
  const url = 'http://127.0.0.1:' + server.address().port + base;
  browser = await chromium.launch();
  const page = await browser.newPage();
  const errors = await collectPageErrors(page);
  await page.goto(url);
  assert.equal(await page.locator('h1').innerText(), 'One app for all\nyour coding agents.');
  // What the page leads with, in this order: every agent the same way, subscriptions, workspaces, agents working together.
  assert.deepEqual(await page.locator('.feature h2').allInnerTexts().then(titles => titles.slice(0, 4)),
    ['Every agent, the same way.', 'All your subscriptions, managed.', 'Many repositories, one workspace.', 'Agents that check each other.']);
  // Each headline has its recording, made from a scenario (scripts/site-demos.mjs): it loads, and it plays.
  assert.equal(await page.locator('.feature video').count(), 4, 'a recording for each headline');
  for (const video of await page.locator('main video').all()) {
    for (const name of ['src', 'poster']) assert.equal((await page.request.get(new URL(await video.getAttribute(name), url).href)).status(), 200, name + ' of ' + await video.getAttribute('src'));
  }
  const first = page.locator('.feature video').first();
  await first.evaluate(async el => { el.muted = true; await el.play(); });
  await page.waitForFunction(el => el.currentTime > 0 && el.videoWidth > 0, await first.elementHandle());
  // The demos share one player: a tab changes what it plays.
  assert.match(await page.locator('#demo-video').getAttribute('src'), /pr-checks-loop\.mp4$/);
  await page.getByRole('tab', { name: 'Start from an issue' }).click();
  assert.match(await page.locator('#demo-video').getAttribute('src'), /start-from-issue\.mp4$/);
  assert.equal(await page.locator('#demo-caption').innerText(), 'Start a task from a GitHub issue');
  await page.waitForFunction(() => document.getElementById('demo-video').currentTime > 0);
  for (const tab of await page.getByRole('tab').all()) assert.equal((await page.request.get(new URL('product/demos/' + await tab.getAttribute('data-demo') + '.mp4', url).href)).status(), 200);
  for (const img of await page.locator('main img').all()) { await img.scrollIntoViewIfNeeded(); await page.waitForFunction(el => el.complete && el.naturalWidth > 0, await img.elementHandle()); }
  assert.ok(await page.locator('.hero img').evaluate(img => img.complete && img.naturalWidth > 0));
  async function playDrawingDemo() {
    const video = page.locator('video[src$="annotate-diagram.mp4"]');
    await video.evaluate(async el => { el.muted = true; await el.play(); });
    await page.waitForFunction(() => document.querySelector('video[src$="annotate-diagram.mp4"]')?.currentTime > 0);
    assert.ok(await video.evaluate(el => el.videoWidth > 0 && el.controls));
  }
  await page.getByRole('navigation', { name: 'Main navigation' }).getByRole('link', { name: 'Guides', exact: true }).click();
  await page.waitForURL(url + 'guide/');
  await page.goto(url + 'guides/chat#conversation');
  await page.waitForURL(url + 'guide/guides/chat#conversation');
  await playDrawingDemo();
  await page.goto(url + 'docs/');
  await page.waitForURL(url + 'guide/');
  assert.equal((await page.goto(url + 'v1/')).status(), 404, 'there is one Lazybox: no archived site');
  await drainPageErrors(errors);
  assert.deepEqual(errors, [], 'no page errors');
  console.log('Homepage, guides and redirects passed at ' + base);
} finally {
  await browser?.close();
  await new Promise(resolve => server.close(resolve));
}
