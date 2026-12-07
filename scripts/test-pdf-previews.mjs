// Fixture only: a PDF's first page, in the message box and in a sent message.
// A real PDF (Chromium prints it); a damaged one, and one the Runner refuses
// (a phone's answer), keep the icon and can still be sent and shown.
import { testViteCache, createServer } from './fixtures/vite-cache.mjs';
import react from '@vitejs/plugin-react';
import { chromium, webkit, expect } from './fixtures/playwright.mjs';
import { fileURLToPath } from 'node:url';
import { mkdir, readFile } from 'node:fs/promises';
import assert from 'node:assert/strict';
import { pdfAssets } from './pdf-assets.mjs';
import { startRunnerFixture } from './fixtures/runner-ui.mjs';
import { collectContextPageErrors, collectPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';

import { reviewShot } from './fixtures/review-shot.mjs';
// The desktop's policy for what drawing a PDF uses (Vite's dev page needs its own scripts).
const desktop = JSON.parse(await readFile(new URL('../apps/desktop/src-tauri/tauri.conf.json', import.meta.url), 'utf8'));
const policy = desktop.app.security.csp.split(';').map(value => value.trim()).filter(value => /^(img|font|worker)-src /.test(value)).join('; ');
assert.equal(policy.split(';').length, 3, 'desktop declares image, font and worker policies');
const fixture = await startRunnerFixture();
const server = await createServer({ ...testViteCache(import.meta.url), configFile: false, logLevel: 'error', root: fileURLToPath(new URL('../apps/web', import.meta.url)), plugins: [react(), pdfAssets()], server: { host: '127.0.0.1', port: 0, proxy: { '/lazybox.bench.v1.RunnerService/': { target: fixture.url } } } });
const reads = () => fixture.calls.filter(call => call.method === 'ReadAttachment' && call.body.path.endsWith('.pdf')).length;
// A scanned page as scanners write one: a red JPEG 2000 picture (its top half)
// and a black fax (CCITT G4) one. pdf.js reads both with decoders it loads.
const stream = (dictionary, data) => Buffer.concat([Buffer.from(`<< ${dictionary} /Length ${data.length} >>\nstream\n`), data, Buffer.from('\nendstream')]);
/** A one-page PDF: `page` is its page's entries, `rest` its objects from 4 on. */
function pdf(rest, page) {
  const objects = ['<< /Type /Catalog /Pages 2 0 R >>', '<< /Type /Pages /Kids [3 0 R] /Count 1 >>', `<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] ${page} >>`, ...rest];
  let out = Buffer.from('%PDF-1.7\n');
  const offsets = objects.map((object, i) => { const at = out.length; out = Buffer.concat([out, Buffer.from(`${i + 1} 0 obj\n`), Buffer.from(object), Buffer.from('\nendobj\n')]); return at; });
  const xref = `xref\n0 ${objects.length + 1}\n0000000000 65535 f \n${offsets.map(at => `${String(at).padStart(10, '0')} 00000 n \n`).join('')}trailer << /Size ${objects.length + 1} /Root 1 0 R >>\nstartxref\n${out.length}\n%%EOF`;
  return [...Buffer.concat([out, Buffer.from(xref)])];
}
function scan() {
  const jpx = Buffer.from('AAAADGpQICANCocKAAAAFGZ0eXBqcDIgAAAAAGpwMiAAAAAtanAyaAAAABZpaGRyAAAAIAAAACAAAwcHAAAAAAAPY29scgEAAAAAABAAAACvanAyY/9P/1EALwAAAAAAIAAAACAAAAAAAAAAAAAAACAAAAAgAAAAAAAAAAAAAwcBAQcBAQcBAf9SAAwAAAABAQUEBAAB/1wAE0BASEhQSEhQSEhQSEhQSEhQ/2QAJQABQ3JlYXRlZCBieSBPcGVuSlBFRyB2ZXJzaW9uIDIuNS40/5AACgAAAAAAKAAB/5PH1AQIe4DfgBADb4CAgICAgICAgICAgICAgP/Z', 'base64');
  const fax = Buffer.from('JqB4b/////////////////////gAgAg=', 'base64');
  return pdf([
    stream('', Buffer.from('q 200 0 0 100 0 100 cm /J Do Q q 200 0 0 100 0 0 cm /F Do Q')),
    stream('/Type /XObject /Subtype /Image /Width 32 /Height 32 /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /JPXDecode', jpx),
    stream('/Type /XObject /Subtype /Image /Width 64 /Height 64 /ColorSpace /DeviceGray /BitsPerComponent 1 /Filter /CCITTFaxDecode /DecodeParms << /K -1 /Columns 64 /Rows 64 >>', fax),
  ], '/Contents 4 0 R /Resources << /XObject << /J 5 0 R /F 6 0 R >> >>');
}
// A page may take as long to draw as the app allows (pdf-page.ts, 15 s): a
// loaded machine takes over 5 s, the default wait, to draw one.
const DRAWN = { timeout: 20_000 };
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
  const pdfModule = `/@fs${fileURLToPath(new URL('../packages/surfaces/src/pdf-page.ts', import.meta.url))}`;
  // A context each: a draft one page leaves unsent is restored by the next page that shares its storage.
  const open = async () => {
    const context = await browser.newContext({ viewport: { width: 1280, height: 800 } });
    await collectContextPageErrors(context, errors);
    await context.route(base + '/?*', async route => {
      const response = await route.fetch();
      await route.fulfill({ response, headers: { ...response.headers(), 'content-security-policy': policy } });
    });
    context.on('request', request => { if (/^https?:/.test(request.url()) && !request.url().startsWith(base)) outside.push(request.url()); });
    // The WebKit macOS 12 came with has neither.
    await context.addInitScript(() => { delete AbortSignal.prototype.throwIfAborted; delete AbortSignal.prototype.reason; });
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
  const pixel = (image, down = 0.1) => image.evaluate(async (node, down) => {
    await node.decode();
    const canvas = document.createElement('canvas'); canvas.width = node.naturalWidth; canvas.height = node.naturalHeight;
    const draw = canvas.getContext('2d'); draw.drawImage(node, 0, 0);
    return [...draw.getImageData(canvas.width / 2, canvas.height * down, 1, 1).data].slice(0, 3);
  }, down);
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
  await expect(box.locator('img')).toBeVisible(DRAWN);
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
  await reviewShot(page, { path: '.cache/pdf-preview-composer.png' });
  await page.mouse.move(5, 5);
  await expect(preview).toHaveCount(0);

  // Sent: read back once, and drawn again; the damaged one is still there with its icon.
  await composer.fill('Read these'); await composer.press('Enter');
  await expect(attached).toHaveCount(0);
  const sentBox = sent.getByRole('button', { name: /^report\.pdf, PDF · 2 pages · / });
  await expect(sentBox.locator('img')).toBeVisible(DRAWN);
  assert.ok(isRed(await pixel(sentBox.locator('img'))), 'the first page is in the sent message');
  await expect(sent.getByRole('button', { name: /^damaged\.pdf, PDF/ }).locator('svg')).toBeVisible();
  assert.equal(reads(), 2, 'each sent PDF is read once');
  await sentBox.hover();
  await expect(preview.getByRole('img', { name: 'First page' })).toBeVisible();
  await expect(preview).toContainText('report.pdf');
  await page.waitForTimeout(200);
  await reviewShot(page, { path: '.cache/pdf-preview-sent.png' });
  await page.context().close();

  // A scanned page is its pictures: both are drawn, not a blank sheet.
  {
    const { page, composer, attached } = await open();
    await drop(composer, [['scan.pdf', scan()]]);
    const image = attached.locator('img');
    await expect(image).toBeVisible(DRAWN);
    const top = await pixel(image, 0.25), bottom = await pixel(image, 0.75);
    assert.ok(isRed(top), `the JPEG 2000 picture is drawn: ${top}`);
    assert.ok(bottom.every(value => value < 40), `the fax picture is drawn: ${bottom}`);

    // A window that gets no animation frames (hidden) still draws, and a file
    // that never finishes reading does not hold up the next once it is removed.
    const pages = await page.evaluate(async ([path, report]) => {
      const { pdfFirstPage } = await import(path);
      window.requestAnimationFrame = () => 0;
      const stuck = new Blob(), removed = new AbortController();
      stuck.arrayBuffer = () => new Promise(() => {});
      const first = pdfFirstPage(stuck, { signal: removed.signal }).then(() => 'drawn', () => 'stopped');
      const second = pdfFirstPage(new Blob([new Uint8Array(report)]));
      setTimeout(() => removed.abort(), 300);
      return [await first, (await Promise.race([second, new Promise((_, reject) => setTimeout(() => reject(new Error('the next PDF was held up')), 20000))])).pages];
    }, [pdfModule, report]);
    assert.deepEqual(pages, ['stopped', 2]);
    await page.context().close();
  }

  // One being attached goes before those waiting (the conversation's own sent
  // PDFs may be drawing too); a worker too busy to answer
  // is stopped; drawing gives the window (and so typing) its turn between slices.
  {
    const { page } = await open();
    const order = await page.evaluate(async ([path, report]) => {
      const { pdfFirstPage } = await import(path);
      const done = [], file = () => new Blob([new Uint8Array(report)]);
      await Promise.all([['first', true], ['sent'], ['attached', true]].map(([name, urgent]) => pdfFirstPage(file(), { urgent }).then(() => done.push(name))));
      return done;
    }, [pdfModule, report]);
    assert.deepEqual(order, ['first', 'attached', 'sent']);

    const many = pdf([stream('', Buffer.from('1 0 0 rg 10 10 50 50 re f\n'.repeat(600)))], '/Contents 4 0 R');
    const slices = await page.evaluate(async ([path, many]) => {
      const { pdfFirstPage } = await import(path);
      // The window's turns, counted by a message it keeps sending itself, and
      // the turn each shape is drawn in. Not timed: a busy machine is slow.
      let turn = 0, counting = true;
      const turns = new MessageChannel(), drawnIn = [];
      turns.port1.onmessage = () => { turn++; if (counting) turns.port2.postMessage(null); };
      turns.port2.postMessage(null);
      const fill = CanvasRenderingContext2D.prototype.fill;
      CanvasRenderingContext2D.prototype.fill = function (...args) {
        drawnIn.push(turn);
        const until = performance.now() + 2; while (performance.now() < until);
        return fill.apply(this, args);
      };
      try { await pdfFirstPage(new Blob([new Uint8Array(many)])); } finally { counting = false; CanvasRenderingContext2D.prototype.fill = fill; }
      // The shapes are the last 600: something else may be drawn first.
      return { fills: drawnIn.length, turns: new Set(drawnIn.slice(-600)).size };
    }, [pdfModule, many]);
    assert.ok(slices.fills >= 600, `every shape is drawn: ${JSON.stringify(slices)}`);
    assert.ok(slices.turns > 10, `the window gets its turn while the page is drawn: ${JSON.stringify(slices)}`);

    const stopped = await page.evaluate(async ([path, report]) => {
      const { pdfFirstPage } = await import(path);
      const Real = window.Worker;
      let terminated = false, started;
      const busy = new Promise(resolve => { started = resolve; });
      window.Worker = class extends Real {
        constructor() { super(URL.createObjectURL(new Blob(['postMessage("busy"); for (;;);'], { type: 'text/javascript' }))); this.addEventListener('message', event => { if (event.data === 'busy') { event.stopImmediatePropagation(); started(); } }); }
        terminate() { terminated = true; super.terminate(); }
      };
      const removed = new AbortController();
      const result = pdfFirstPage(new Blob([new Uint8Array(report)]), { signal: removed.signal }).then(() => 'drawn', () => 'stopped');
      await busy; window.Worker = Real; removed.abort();
      const outcome = await result;
      for (const until = performance.now() + 5000; !terminated && performance.now() < until;) await new Promise(resolve => setTimeout(resolve, 50));
      return [outcome, terminated];
    }, [pdfModule, report]);
    assert.deepEqual(stopped, ['stopped', true], 'a busy worker is stopped');

    // Nor does a worker that never answers leave the PDF's fonts behind.
    const fonts = await page.evaluate(async ([path, report]) => {
      const { pdfFirstPage } = await import(path);
      const Real = window.Worker, add = document.fonts.add;
      const added = [];
      document.fonts.add = function (face) { added.push(face); return add.call(this, face); };
      window.Worker = class extends Real { postMessage(message, ...rest) { if (message?.action !== 'Terminate') super.postMessage(message, ...rest); } };
      try { await pdfFirstPage(new Blob([new Uint8Array(report)]), { urgent: true }); } finally { window.Worker = Real; document.fonts.add = add; }
      const left = () => added.filter(face => document.fonts.has(face)).length;
      for (const until = performance.now() + 5000; left() && performance.now() < until;) await new Promise(resolve => setTimeout(resolve, 50));
      return { added: added.length, left: left() };
    }, [pdfModule, report]);
    assert.ok(fonts.added > 0, 'the PDF has fonts of its own');
    assert.equal(fonts.left, 0, `its fonts are let go: ${JSON.stringify(fonts)}`);
    await page.context().close();
  }

  // A sent PDF whose read never ends does not hold up the one after it.
  {
    const { page, composer, attached, sent } = await open();
    await page.route('**/ReadAttachment', route => route.request().postData()?.includes('stalled.pdf') ? undefined : route.continue());
    await drop(composer, [['stalled.pdf', [...report, 10]], ['after.pdf', [...report, 10, 10]]]);
    await expect(attached.locator('img')).toHaveCount(2, DRAWN);
    await composer.fill('Both'); await composer.press('Enter');
    await expect(sent.getByRole('button', { name: /^after\.pdf/ }).locator('img')).toBeVisible(DRAWN);
    const stalled = page.getByRole('button', { name: /^stalled\.pdf/ });
    await expect(stalled.locator('svg')).toBeVisible();
    // Scrolled past while it loads, it is given up; scrolled back to, it is read again.
    const isRead = request => request.url().endsWith('/ReadAttachment') && !!request.postData()?.includes('stalled.pdf');
    const givenUp = page.waitForEvent('requestfailed', { predicate: isRead, timeout: 20_000 });
    fixture.eventsOf('alpha-session').push({ type: 'message_delta', text: Array.from({ length: 80 }, (_, i) => `Paragraph ${i + 1}.`).join('\n\n'), turnId: 'after-pdfs' });
    await expect(page.getByText('Paragraph 80.')).toHaveCount(1);
    await page.getByText('Paragraph 80.').scrollIntoViewIfNeeded();
    await givenUp;
    const readAgain = page.waitForRequest(isRead, { timeout: 20_000 });
    await stalled.scrollIntoViewIfNeeded();
    await readAgain;
    await page.context().close();
  }

  // A Runner that refuses the file (as it does a phone): the icon, and no error.
  {
    const { page, composer, attached, sent } = await open();
    await page.route('**/ReadAttachment', route => route.fulfill({ status: 400, json: { code: 'failed_precondition', message: 'cannot be previewed' } }));
    await drop(composer, [['refused.pdf', report]]);
    await expect(attached.locator('img')).toBeVisible(DRAWN);
    const asked = page.waitForResponse('**/ReadAttachment');
    await composer.fill('Read this'); await composer.press('Enter');
    await asked;
    const refused = sent.getByRole('button', { name: /^refused\.pdf, PDF/ });
    await expect(refused.locator('svg')).toBeVisible();
    await expect(refused.locator('img')).toHaveCount(0);
    await page.context().close();
  }
  // WebKit, the desktop app's engine: a printed page and a scanned one.
  {
    const engine = await webkit.launch();
    try {
      const page = await engine.newPage(); page.setDefaultTimeout(20000);
      await collectPageErrors(page, errors, { label: 'webkit' });
      await page.goto(`${base}/?view=chat&session=alpha-session&collection=alpha#token=${fixture.token}`);
      const composer = page.getByRole('textbox', { name: 'Message', exact: true });
      await expect(composer).toBeEnabled();
      await drop(composer, [['report.pdf', report], ['scan.pdf', scan()]]);
      const box = name => page.getByRole('list', { name: 'Attached files' }).getByRole('listitem').filter({ hasText: name }).locator('img');
      await expect(box('report.pdf')).toBeVisible(DRAWN); await expect(box('scan.pdf')).toBeVisible(DRAWN);
      assert.ok(isRed(await pixel(box('report.pdf'))), 'WebKit draws the printed page');
      assert.ok(isRed(await pixel(box('scan.pdf'), 0.25)), 'WebKit draws the JPEG 2000 picture');
      assert.ok((await pixel(box('scan.pdf'), 0.75)).every(value => value < 40), 'WebKit draws the fax picture');
    } finally { await engine.close(); }
  }
  assert.deepEqual(outside, [], 'nothing left the window to draw a PDF');
  await drainPageErrors(errors); assert.deepEqual(errors, []);
  console.log('PASS: PDF previews — library loaded only for a PDF, first page and true page count in the box, larger on hover, a damaged PDF keeps its icon, sent PDFs read once and drawn, a refused one keeps its icon, scanned pages (JPEG 2000, fax) drawn, no animation frames needed, a stuck file or read does not hold up the next, one being attached goes first, a busy worker is stopped and its fonts let go, a sent one scrolled past is given up, the window gets its turn while a page is drawn, and in WebKit, under the desktop image, font and worker policy. Fake RPC.');
} finally {
  await browser?.close(); await server.close(); await fixture.close();
}
