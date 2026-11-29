// The desktop pages as a packaged app serves them, under the policy Tauri
// sends with them.
//
// Dev loads its pages from the Vite server, which Tauri does not rewrite, so
// a page the packaged policy breaks looks fine there. Tauri rewrites the pages
// it embeds: every inline <style> gets a nonce, and each nonce is added to
// style-src (tauri-utils html.rs inject_nonce_token, tauri manager
// replace_csp_nonce). With a nonce in style-src the browser ignores
// 'unsafe-inline', and the theme stylesheet the app creates at runtime
// (appearance/apply.ts) is refused: every colour token is unset and the window
// is black text on a dark background.
//
// This builds the desktop UI as `tauri build` does, serves each built page
// with that rewrite applied to it and to the app's policy, and checks in
// WebKit (the desktop app's engine) that the theme takes effect and nothing
// is refused. It then puts an inline style back and checks that the theme is
// refused, so the harness is known to reproduce the failure it guards.
//
// page-errors-opt-out: the pages are served without a Runner or a Tauri host,
// so the app's own start-up errors are expected; this gate asserts on what the
// policy refuses and on the theme, not on a working app.
import assert from 'node:assert/strict';
import { createServer } from 'node:http';
import { mkdtemp, readFile, readdir, rm } from 'node:fs/promises';
import { rmSync, statSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { extname, join, normalize } from 'node:path';
import { fileURLToPath } from 'node:url';
import { build } from 'vite';
import { webkit, chromium } from './fixtures/playwright.mjs';

const desktop = fileURLToPath(new URL('../apps/desktop', import.meta.url));
const { app: { security: { csp: appCsp } } } = JSON.parse(await readFile(join(desktop, 'src-tauri/tauri.conf.json'), 'utf8'));
const types = { '.html': 'text/html', '.js': 'text/javascript', '.css': 'text/css', '.json': 'application/json', '.svg': 'image/svg+xml', '.woff2': 'font/woff2', '.png': 'image/png', '.webp': 'image/webp' };

/**
 * What Tauri does to an embedded page's styles and to style-src: a nonce per
 * inline style, each allowed in style-src. Only style-src is modelled: Tauri
 * also allows the page's scripts by hash, which `default-src 'self'` covers
 * for the script files the build emits.
 */
export function packaged(html, csp) {
  const nonces = [];
  const page = html.replace(/<style(?=[\s>])(?![^>]*\snonce=)/gi, () => { const nonce = String(1000 + nonces.length); nonces.push(nonce); return `<style nonce="${nonce}"`; });
  if (!nonces.length) return { page, csp, nonces };
  const directives = csp.split(';').map(part => part.trim()).filter(Boolean);
  const index = directives.findIndex(part => part.split(/\s+/)[0] === 'style-src');
  const sources = nonces.map(nonce => `'nonce-${nonce}'`).join(' ');
  if (index < 0) directives.push(`style-src 'self' ${sources}`); else directives[index] += ` ${sources}`;
  return { page, csp: directives.join('; '), nonces };
}

const out = await mkdtemp(join(tmpdir(), 'lazybox-packaged-pages-'));
// A gate stopped at its deadline leaves no build behind.
for (const signal of ['SIGTERM', 'SIGINT']) process.once(signal, () => { rmSync(out, { recursive: true, force: true }); process.exit(1); });
let server, browser;
try {
  await build({ root: desktop, configFile: join(desktop, 'vite.config.ts'), logLevel: 'error', build: { outDir: out, emptyOutDir: true } });
  const pages = (await readdir(out, { recursive: true })).filter(name => name.endsWith('.html')).sort();
  assert.ok(pages.includes('index.html') && pages.includes('popout.html'), `the build holds the main and popout pages: ${pages.join(', ')}`);

  // `tamper` puts back what the regression had: an inline style in the page.
  let tamper = false;
  server = createServer(async (request, response) => {
    let file;
    try {
      const path = normalize(decodeURIComponent(new URL(request.url, 'http://x').pathname));
      file = join(out, path === '/' ? 'index.html' : path);
      if (!file.startsWith(out) || !statSync(file).isFile()) throw new Error('not a file');
    } catch { response.writeHead(404); response.end(); return; }
    const headers = { 'content-type': types[extname(file)] || 'application/octet-stream' };
    let body = await readFile(file);
    if (extname(file) === '.html') {
      let html = body.toString();
      if (tamper) html = html.replace('<head>', '<head><style>html{outline:0}</style>');
      const served = packaged(html, appCsp);
      body = served.page; headers['content-security-policy'] = served.csp;
    }
    response.writeHead(200, headers); response.end(body);
  });
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
  const origin = `http://127.0.0.1:${server.address().port}`;
  browser = await (process.env.TEST_CHROMIUM ? chromium : webkit).launch({ headless: true });

  const open = async path => {
    const context = await browser.newContext({ colorScheme: 'dark' });
    const page = await context.newPage(); page.setDefaultTimeout(15000);
    const refused = [];
    page.on('console', message => { if (/Content Security Policy|Refused to/i.test(message.text()) && /style/i.test(message.text())) refused.push(message.text()); });
    // The colour the last window stored, which the startup stylesheet paints before the theme loads.
    // init-before-page-errors: no collector here (see the opt-out above); this only seeds localStorage.
    await page.addInitScript(() => localStorage.setItem('lazybox:appearance:background', '#123456'));
    const response = await page.goto(origin + path);
    return { page, refused, policy: response.headers()['content-security-policy'], close: () => context.close() };
  };
  const theme = page => page.evaluate(() => {
    const style = document.getElementById('lazybox-appearance'), root = getComputedStyle(document.documentElement);
    return { applied: !!style?.sheet, bg: root.getPropertyValue('--bg').trim(), text: root.getPropertyValue('--text').trim(), color: getComputedStyle(document.body).color };
  });

  // No built page holds an inline style, so Tauri leaves style-src as the app ships it.
  for (const name of pages) {
    const served = packaged(await readFile(join(out, name), 'utf8'), appCsp);
    assert.deepEqual(served.nonces, [], `${name} holds an inline <style>: Tauri adds its nonce to style-src, which turns 'unsafe-inline' off and blocks the theme stylesheet. Move the rules to a stylesheet file.`);
  }
  assert.match(appCsp, /style-src[^;]*'unsafe-inline'/, 'the theme stylesheet is created at runtime: style-src allows inline styles');
  assert.doesNotMatch(appCsp.match(/style-src[^;]*/)[0], /'nonce-|'sha(256|384|512)-/, "a nonce or hash in style-src turns 'unsafe-inline' off");

  // The main page: the theme stylesheet is applied and its tokens reach the page.
  const main = await open('/');
  await main.page.waitForFunction(() => document.getElementById('lazybox-appearance'));
  const shown = await theme(main.page);
  assert.ok(shown.applied, `the theme stylesheet is applied (refused: ${main.refused.join(' | ') || 'nothing'})`);
  assert.match(shown.bg, /^#[0-9a-f]{6}/i, 'the theme sets the background token');
  assert.match(shown.text, /^#[0-9a-f]{6}/i, 'the theme sets the text token');
  assert.notEqual(shown.color, 'rgb(0, 0, 0)', 'body text takes the theme colour, not the browser default');
  assert.deepEqual(main.refused, [], 'no style is refused by the policy');
  await main.close();

  // The popout page, blank until its opener draws into it: painted by the startup stylesheet.
  const popout = await open('/popout.html');
  assert.equal(await popout.page.evaluate(() => getComputedStyle(document.body).backgroundColor), 'rgb(18, 52, 86)', 'the popout paints the stored window background before any panel style arrives');
  assert.equal(await popout.page.evaluate(() => getComputedStyle(document.body).margin), '0px');
  assert.deepEqual(popout.refused, [], 'no style is refused by the policy');
  await popout.close();

  // The regression, put back: an inline style makes the packaged policy refuse the theme.
  tamper = true;
  const broken = await open('/');
  assert.match(broken.policy, /style-src[^;]*'nonce-1000'/, 'the rewrite adds the nonce, as Tauri does');
  await broken.page.waitForFunction(() => document.getElementById('lazybox-appearance'));
  const lost = await theme(broken.page);
  assert.ok(!lost.applied && !lost.bg, 'with an inline style in the page, the theme stylesheet is refused: this check can fail');
  await broken.close();

  console.log(`PASS: packaged desktop pages (${process.env.TEST_CHROMIUM ? 'Chromium' : 'WebKit'}, the app's policy as Tauri serves it): ${pages.join(', ')} hold no inline style; the theme applies on the main page; the popout paints its background; an inline style put back is caught.`);
} finally {
  await browser?.close();
  if (server) { server.close(); server.closeAllConnections(); }
  await rm(out, { recursive: true, force: true });
}
