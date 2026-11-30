// Fixture only: a PDF's first page, in the message box and in a sent message.
// A real PDF (Chromium prints it); a damaged one, and one the Runner refuses
// (a phone's answer), keep the icon and can still be sent and shown.
import { testViteCache, createServer } from './fixtures/vite-cache.mjs';
import react from '@vitejs/plugin-react';
import { chromium, expect } from './fixtures/playwright.mjs';
import { fileURLToPath } from 'node:url';
import { mkdir, readFile } from 'node:fs/promises';
import assert from 'node:assert/strict';
import { startRunnerFixture } from './fixtures/runner-ui.mjs';
import { collectContextPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';

// The desktop's policy for what drawing a PDF uses (Vite's dev page needs its own scripts).
const desktop = JSON.parse(await readFile(new URL('../apps/desktop/src-tauri/tauri.conf.json', import.meta.url), 'utf8'));
const policy = desktop.app.security.csp.split(';').map(value => value.trim()).filter(value => /^(img|font|worker)-src /.test(value)).join('; ');
assert.equal(policy.split(';').length, 3, 'desktop declares image, font and worker policies');
const fixture = await startRunnerFixture();
const server = await createServer({ ...testViteCache(import.meta.url), configFile: false, logLevel: 'error', root: fileURLToPath(new URL('../apps/web', import.meta.url)), plugins: [react()], server: { host: '127.0.0.1', port: 0, proxy: { '/lazybox.bench.v1.RunnerService/': { target: fixture.url } } } });
const reads = () => fixture.calls.filter(call => call.method === 'ReadAttachment' && call.body.path.endsWith('.pdf')).length;
let browser;
try {
  await server.listen(); await mkdir('.cache', { recursive: true });
  const base = `http://127.0.0.1:${server.httpServer.address().port}`;
  browser = await chromium.launch({ headless: true });
  const printer = await browser.newPage(); // page-errors-opt-out: prints the test PDF, runs no Lazybox code
  await printer.setContent('<body style="margin:0;font-family:sans-serif"><div style="height:300px;background:#d02020;-webkit-print-color-adjust:exact"></div><h1>Quarterly report</h1><p>First page</p><p style="break-before:page">Second page</p></body>');
  const report = [...await printer.pdf({ format: 'A4', printBackground: true })];
  await printer.close();

  const errors = [], outside = [];
  const context = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  await collectContextPageErrors(context, errors);
  await context.route(base + '/?*', async route => {
    const response = await route.fetch();
    await route.fulfill({ response, headers: { ...response.headers(), 'content-security-policy': policy } });
  });
  context.on('request', request => { if (/^https?:/.test(request.url()) && !request.url().startsWith(base)) outside.push(request.url()); });
  const open = async () => {
    const page = await context.newPage(); page.setDefaultTimeout(20000);
    await page.goto(`${base}/?view=chat&session=alpha-session&collection=alpha#token=${fixture.token}`);
    const composer = page.getByRole('textbox', { name: 'Message', exact: true });
    await expect(composer).toBeEnabled();
    return { page, composer, attached: page.getByRole('list', { name: 'Attached files' }), sent: page.getByRole('list', { name: 'Sent attachments' }).last() };
  };
  const drop = (composer, files) => composer.evaluate((node, files) => {
    const transfer = new DataTransfer();
    for (const [name, bytes] of files) transfer.items.add(new File([new Uint8Array(bytes)], name, { type: 'application/pdf' }));
    node.dispatchEvent(new DragEvent('drop', { dataTransfer: transfer, bubbles: true, cancelable: true }));
  }, files);
  // The page itself was drawn, not a blank sheet: the red band is at its top.
  const pixel = image => image.evaluate(async node => {
    await node.decode();
    const canvas = document.createElement('canvas'); canvas.width = node.naturalWidth; canvas.height = node.naturalHeight;
    const draw = canvas.getContext('2d'); draw.drawImage(node, 0, 0);
    return [...draw.getImageData(canvas.width / 2, canvas.height * 0.1, 1, 1).data].slice(0, 3);
  });
  const isRed = ([r, g, b]) => r > 180 && g < 70 && b < 70;

  fixture.openEvents('alpha-session').push({ type: 'message_delta', text: 'Ready when you are.', turnId: 't0' });
  const { page, composer, attached, sent } = await open();
  const pdfRequests = [];
  page.on('request', request => { if (/pdfjs|pdf\.(min|worker)/.test(request.url())) pdfRequests.push(request.url()); });
  await composer.fill('No PDF yet');
  assert.deepEqual(pdfRequests, [], 'the PDF library waits for a PDF');

  // A damaged PDF first: it keeps its icon, and does not hold up the one after it.
  await drop(composer, [['damaged.pdf', [...Buffer.from('%PDF-1.7\nnot really\x00')]], ['report.pdf', report]]);
  const box = attached.getByRole('button', { name: /^report\.pdf, PDF · 2 pages · / });
  await expect(box.locator('img')).toBeVisible();
  assert.ok(isRed(await pixel(box.locator('img'))), 'the first page is in the box');
  assert.ok(pdfRequests.length > 0, 'the PDF library was loaded for it');
  const damaged = attached.getByRole('button', { name: /^damaged\.pdf, PDF/ });
  await expect(damaged.locator('svg')).toBeVisible();
  await expect(damaged.locator('img')).toHaveCount(0);
  const heights = await attached.locator('li').evaluateAll(items => items.map(item => Math.round(item.getBoundingClientRect().height)));
  assert.equal(new Set(heights).size, 1, `every box is the same height: ${heights}`);

  // Resting on it shows the page larger, inside the window.
  await box.hover();
  const preview = page.getByRole('tooltip');
  await expect(preview.getByRole('img', { name: 'First page' })).toBeVisible();
  await expect(preview).toContainText('PDF · 2 pages');
  assert.ok(isRed(await pixel(preview.locator('img'))));
  const card = await preview.boundingBox();
  assert.ok(card.x >= 0 && card.y >= 0 && card.x + card.width <= 1280 && card.y + card.height <= 800, `the preview fits: ${JSON.stringify(card)}`);
  await page.waitForTimeout(200); // The card's scale-in, for the screenshot.
  await page.screenshot({ path: '.cache/pdf-preview-composer.png' });
  await page.mouse.move(5, 5);
  await expect(preview).toHaveCount(0);

  // Sent: read back once, and drawn again; the damaged one is still there with its icon.
  await composer.fill('Read these'); await composer.press('Enter');
  await expect(attached).toHaveCount(0);
  const sentBox = sent.getByRole('button', { name: /^report\.pdf, PDF/ });
  await expect(sentBox.locator('img')).toBeVisible();
  assert.ok(isRed(await pixel(sentBox.locator('img'))), 'the first page is in the sent message');
  await expect(sent.getByRole('button', { name: /^damaged\.pdf, PDF/ }).locator('svg')).toBeVisible();
  assert.equal(reads(), 2, 'each sent PDF is read once');
  await sentBox.hover();
  await expect(preview.getByRole('img', { name: 'First page' })).toBeVisible();
  await expect(preview).toContainText('report.pdf');
  await page.waitForTimeout(200);
  await page.screenshot({ path: '.cache/pdf-preview-sent.png' });
  await page.close();

  // A Runner that refuses the file (as it does a phone): the icon, and no error.
  {
    const { page, composer, attached, sent } = await open();
    await page.route('**/ReadAttachment', route => route.fulfill({ status: 400, json: { code: 'failed_precondition', message: 'cannot be previewed' } }));
    await drop(composer, [['refused.pdf', report]]);
    await expect(attached.locator('img')).toBeVisible();
    const asked = page.waitForResponse('**/ReadAttachment');
    await composer.fill('Read this'); await composer.press('Enter');
    await asked;
    const refused = sent.getByRole('button', { name: /^refused\.pdf, PDF/ });
    await expect(refused.locator('svg')).toBeVisible();
    await expect(refused.locator('img')).toHaveCount(0);
    await page.close();
  }
  assert.deepEqual(outside, [], 'nothing left the window to draw a PDF');
  await drainPageErrors(errors); assert.deepEqual(errors, []);
  console.log('PASS: PDF previews — library loaded only for a PDF, first page and true page count in the box, larger on hover, a damaged PDF keeps its icon, sent PDFs read once and drawn, a refused one keeps its icon, under the desktop image, font and worker policy. Fake RPC.');
} finally {
  await browser?.close(); await server.close(); await fixture.close();
}
