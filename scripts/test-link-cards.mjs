// Fixture only: a pasted link's card. Nothing is asked of the Runner (which
// would contact the site) until Show preview; then the page's picture and
// title, its icon, no picture, or why not. Removing a card keeps the link.
import { testViteCache, createServer } from './fixtures/vite-cache.mjs';
import react from '@vitejs/plugin-react';
import { chromium, expect } from './fixtures/playwright.mjs';
import { fileURLToPath } from 'node:url';
import { mkdir, readFile } from 'node:fs/promises';
import assert from 'node:assert/strict';
import { startRunnerFixture } from './fixtures/runner-ui.mjs';
import { collectContextPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';

import { reviewShot } from './fixtures/review-shot.mjs';
// The desktop's image policy: a card's picture must not need the site.
const desktop = JSON.parse(await readFile(new URL('../apps/desktop/src-tauri/tauri.conf.json', import.meta.url), 'utf8'));
const imagePolicy = desktop.app.security.csp.split(';').find(directive => directive.trim().startsWith('img-src '));
assert.ok(imagePolicy, 'desktop declares an image policy');
const fixture = await startRunnerFixture();
const server = await createServer({ ...testViteCache(import.meta.url), configFile: false, logLevel: 'error', root: fileURLToPath(new URL('../apps/web', import.meta.url)), plugins: [react()], server: { host: '127.0.0.1', port: 0, proxy: { '/lazybox.bench.v1.RunnerService/': { target: fixture.url } } } });
const asked = () => fixture.calls.filter(call => call.method === 'PreviewLink').map(call => call.body.url);
let browser;
try {
  await server.listen(); await mkdir('.cache', { recursive: true });
  const base = `http://127.0.0.1:${server.httpServer.address().port}`;
  browser = await chromium.launch({ headless: true });
  const errors = [];
  const context = await browser.newContext({ viewport: { width: 1280, height: 800 }, permissions: ['clipboard-read', 'clipboard-write'] });
  await collectContextPageErrors(context, errors);
  await context.route(base + '/?*', async route => {
    const response = await route.fetch();
    await route.fulfill({ response, headers: { ...response.headers(), 'content-security-policy': imagePolicy.trim() } });
  });
  const outside = [];
  context.on('request', request => { if (/^https?:/.test(request.url()) && !request.url().startsWith(base)) outside.push(request.url()); });
  const page = await context.newPage(); page.setDefaultTimeout(15000);
  await page.goto(`${base}/?view=chat&session=alpha-session&collection=alpha#token=${fixture.token}`);
  const composer = page.getByRole('textbox', { name: 'Message', exact: true });
  await expect(composer).toBeEnabled();
  const cards = page.getByRole('list', { name: 'Link previews' }).getByRole('listitem');
  const card = host => cards.filter({ hasText: host });
  const paste = async text => {
    await page.evaluate(value => navigator.clipboard.writeText(value), text);
    await composer.focus(); await page.keyboard.press('ControlOrMeta+V');
  };
  const picture = await page.evaluate(() => {
    const canvas = document.createElement('canvas'); canvas.width = 1200; canvas.height = 630;
    const draw = canvas.getContext('2d'), gradient = draw.createLinearGradient(0, 0, 1200, 630);
    gradient.addColorStop(0, '#3b6fd8'); gradient.addColorStop(1, '#d8743b'); draw.fillStyle = gradient; draw.fillRect(0, 0, 1200, 630);
    return canvas.toDataURL('image/png').split(',')[1];
  });

  // A typed link and a pasted local one have no card; a pasted one does, and is not asked about.
  await composer.fill('https://typed.example/ ');
  await composer.press('End');
  await paste('http://localhost:3000/ ');
  await expect(composer).toHaveValue('https://typed.example/ http://localhost:3000/ ');
  await expect(cards).toHaveCount(0);
  const repo = 'https://github.com/example-org/sample-desktop';
  const github = `also look ${repo} ${repo}/pull/42/files ${repo}/issues/17`;
  await composer.fill('');
  await paste(github);
  await expect(composer).toHaveValue(github);
  await expect(cards.locator('.attachment-box-title')).toHaveText(Array(3).fill('example-org/sample-desktop'));
  await expect(cards.locator('small')).toHaveText(['GitHub · Repository', 'GitHub · PR #42', 'GitHub · Issue #17']);
  await expect(page.getByRole('button', { name: `Show preview: ${repo}`, exact: true })).toHaveAttribute('title', 'Contacts github.com');
  assert.deepEqual(asked(), [], 'GitHub labels require no lookup');
  await composer.fill('Look at ');
  await composer.press('End');
  const link = 'https://site.example/guide?token=once';
  await paste(link);
  await expect(composer).toHaveValue(`Look at ${link}`);
  await expect(cards).toHaveCount(1);
  await expect(card('site.example')).toContainText('/guide');
  await composer.pressSequentially(' and tell me');
  await reviewShot(page, { path: '.cache/link-card-idle.png' });
  assert.deepEqual(asked(), [], 'a paste contacts nothing');

  // Show preview asks once, for that link, and shows the page's picture and title.
  const answer = Promise.withResolvers();
  fixture.runner.linkPreviews = { [link]: () => answer.promise };
  const show = page.getByRole('button', { name: `Show preview: ${link}` });
  await show.focus(); await page.keyboard.press('Enter');
  await expect(card('site.example')).toContainText('Loading preview…');
  await expect(show).toBeDisabled();
  await expect(show).toBeFocused();
  await page.keyboard.press('Enter'); // Already loading: not asked again.
  answer.resolve({ title: 'A guide to small sites', image: picture, imageMediaType: 'image/png' });
  await expect(card('A guide to small sites')).toContainText('site.example');
  await expect(card('A guide to small sites')).toBeFocused();
  await page.keyboard.press('Enter'); // One press too many removes nothing.
  await expect(card('A guide to small sites')).toHaveCount(1);
  const image = cards.locator('.link-card-picture.is-image img');
  await expect.poll(() => image.evaluate(node => node.complete && node.naturalWidth)).toBeGreaterThan(0);
  assert.match(await image.getAttribute('src'), /^blob:/);
  assert.deepEqual(asked(), [link]);
  await reviewShot(page, { path: '.cache/link-card-ready.png' });

  // Deleting the link removes its card; removing a card keeps its link and returns to the message.
  await composer.fill('Never mind');
  await expect(cards).toHaveCount(0);
  await composer.fill('');
  await paste(link);
  await page.getByRole('button', { name: `Remove the card for ${link}` }).click();
  await expect(cards).toHaveCount(0);
  await expect(composer).toHaveValue(link);
  await expect(composer).toBeFocused();

  // An icon, a picture the browser cannot show, and a site that fails, then answers.
  await composer.fill('');
  const [icon, broken, down] = ['https://icon.example/', 'https://broken.example/', 'https://down.example/page'];
  fixture.runner.linkPreviews = { [icon]: { title: 'Icon only', image: picture, imageMediaType: 'image/png', icon: true }, [broken]: { title: 'Broken picture', image: Buffer.from('nope').toString('base64'), imageMediaType: 'image/png' } };
  await paste(`${icon} ${broken} ${down}`);
  await expect(cards).toHaveCount(3);
  for (const url of [icon, broken, down]) await page.getByRole('button', { name: `Show preview: ${url}` }).click();
  await expect(card('Icon only').locator('img')).toBeVisible();
  await expect(card('Icon only').locator('.is-image')).toHaveCount(0);
  await expect(card('Broken picture')).toContainText('No picture');
  await expect(card('Broken picture').locator('img')).toHaveCount(0);
  await expect(card('down.example')).toContainText('No preview available');
  await reviewShot(page, { path: '.cache/link-card-states.png' });
  fixture.runner.linkPreviews[down] = { title: 'Back again' };
  await page.getByRole('button', { name: `Try again: ${down}` }).click();
  await expect(card('Back again')).toContainText('No picture');

  // On a narrow window the cards stay inside the message box.
  await page.setViewportSize({ width: 390, height: 800 });
  for (const item of await cards.all()) {
    const box = await item.boundingBox();
    assert.ok(box.x >= 0 && box.x + box.width <= 390, `the card fits: ${JSON.stringify(box)}`);
  }
  await reviewShot(page, { path: '.cache/link-card-narrow.png' });

  // Sending sends the text alone, and the cards go with it.
  const text = await composer.inputValue();
  await composer.press('Enter');
  await expect(cards).toHaveCount(0);
  await expect.poll(() => fixture.calls.some(call => call.method === 'Apply' && call.body.message?.text === text)).toBe(true);
  const sent = fixture.calls.find(call => call.method === 'Apply' && call.body.message?.text === text);
  assert.ok(!sent.body.message.attachments?.length, 'a card is not an attachment');

  // A link pasted into the next draft while a message is on its way has its card.
  const release = Promise.withResolvers();
  await page.route('**/Apply', async route => { await release.promise; await route.continue(); });
  await composer.fill('First'); await composer.press('Enter');
  await expect(page.getByRole('button', { name: 'Sending…' })).toBeVisible();
  await paste("https://next.example/Moore's_law");
  await expect(card('next.example')).toContainText("/Moore's_law");
  release.resolve();
  await expect(page.getByRole('button', { name: 'Sending…' })).toHaveCount(0);
  await expect(composer).toHaveValue("https://next.example/Moore's_law");
  await expect(card('next.example')).toHaveCount(1);
  // Each conversation keeps its cards while another is shown, in the main window.
  {
    const page = await context.newPage(); page.setDefaultTimeout(15000);
    await page.goto(`${base}/?view=workspace&session=alpha-session&collection=alpha#token=${fixture.token}`);
    const box = page.locator('.embedded-chat:visible').first().getByRole('textbox', { name: 'Message', exact: true });
    const shown = page.locator('.link-card:visible');
    const go = name => page.locator('.workspace-row').filter({ hasText: name }).locator('button').first().click();
    const put = async url => { await expect(box).toBeEnabled(); await box.fill(''); await page.evaluate(value => navigator.clipboard.writeText(value), url); await box.focus(); await page.keyboard.press('ControlOrMeta+V'); };
    await put('https://alpha.example/a'); await expect(shown).toContainText('alpha.example');
    await go('Beta release'); await expect(box).not.toHaveValue(/alpha\.example/); await expect(shown).toHaveCount(0);
    await put('https://beta.example/b'); await expect(shown).toContainText('beta.example');
    await go('Alpha feature'); await expect(box).toHaveValue('https://alpha.example/a');
    await expect(shown).toHaveCount(1); await expect(shown).toContainText('alpha.example');
    await page.close();
  }
  assert.deepEqual(outside, [], 'the window itself never contacts a site');

  await drainPageErrors(errors); assert.deepEqual(errors, []);
  console.log('PASS: link cards — nothing asked on paste, picture and title on Show preview, icon, no picture, failure and retry, removal keeps the link, narrow window, sent as text alone, a link pasted during a send, cards kept per conversation, keyboard focus kept. Fake RPC, isolated clipboard.');
} finally {
  await browser?.close(); await server.close(); await fixture.close();
}
