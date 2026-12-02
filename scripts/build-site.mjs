// Assemble one Pages artifact from the docs and the product page.
import { execFileSync } from 'node:child_process';
import { cpSync, existsSync, mkdirSync, readdirSync, rmSync, writeFileSync } from 'node:fs';
import { dirname, join, relative, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = fileURLToPath(new URL('../', import.meta.url));
process.chdir(root);
const base = process.env.DOCS_BASE || '/';
if (!/^\/(?:[\w.-]+\/)*$/.test(base) || base.split('/').some(part => part === '..' || part === '.')) {
  throw new Error('DOCS_BASE must be a site path with leading and trailing slashes.');
}
const out = resolve('.cache/site');
const docs = resolve('.cache/docs-site');
const guideBase = base + 'guide/';
execFileSync('npm', ['run', 'docs:check'], { env: { ...process.env, DOCS_BASE: guideBase }, stdio: 'inherit' });
rmSync(out, { recursive: true, force: true });
mkdirSync(out, { recursive: true });

function files(dir) {
  return readdirSync(dir, { withFileTypes: true }).flatMap(entry => {
    const path = join(dir, entry.name);
    return entry.isDirectory() ? files(path) : [path];
  });
}

cpSync(docs, join(out, 'guide'), { recursive: true });
cpSync('site/index.html', join(out, 'index.html'));
mkdirSync(join(out, 'product'));
cpSync('docs/images/hero.webp', join(out, 'product/hero.webp'));
// The recordings (scripts/site-demos.mjs makes them from the scenarios) and their posters.
cpSync('site/demos', join(out, 'product/demos'), { recursive: true });
cpSync('site/style.css', join(out, 'product/style.css'));
cpSync('site/site.js', join(out, 'product/site.js'));
cpSync('docs-site/public/logo.svg', join(out, 'product/logo.svg'));

function redirect(path, route) {
  if (existsSync(path)) throw new Error('Route collision at ' + relative(out, path));
  mkdirSync(dirname(path), { recursive: true });
  const href = guideBase + route;
  writeFileSync(path, '<!doctype html><html lang="en"><meta charset="utf-8"><title>Lazybox guides</title>' +
    '<link rel="canonical" href="' + href + '"><script>location.replace(' + JSON.stringify(href) +
    '+location.search+location.hash)</script><meta http-equiv="refresh" content="0;url=' + href +
    '"><a href="' + href + '">Continue to Lazybox guides</a></html>\n');
}
redirect(join(out, 'docs/index.html'), '');
for (const path of files(docs)) {
  const name = relative(docs, path);
  if (name.endsWith('.html') && !['404.html', 'index.html'].includes(name)) {
    redirect(join(out, name), name.slice(0, -5));
  }
}
writeFileSync(join(out, '404.html'), '<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Page not found · Lazybox</title>' +
  '<link rel="icon" type="image/svg+xml" href="' + base + 'product/logo.svg"><link rel="stylesheet" href="' + base + 'product/style.css">' +
  '<main><h1>Page not found</h1><p><a href="' + base + '">Lazybox home</a> · <a href="' + guideBase + '">Guides</a></p></main></html>');
// The sitemap keeps the address search engines already know.
const siteUrl = new URL(process.env.SITE_URL || base, 'https://lazybox.ai');
if (!siteUrl.pathname.endsWith('/')) siteUrl.pathname += '/';
const canonicalPages = ['','guide/', ...files(docs).map(path => relative(docs, path))
  .filter(name => name.endsWith('.html') && !['404.html', 'index.html'].includes(name))
  .map(name => 'guide/' + name.slice(0, -5))];
writeFileSync(join(out, 'sitemap-index.xml'), '<?xml version="1.0" encoding="UTF-8"?><urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">' +
  canonicalPages.map(route => '<url><loc>' + new URL(route, siteUrl).href + '</loc></url>').join('\n') + '</urlset>');
writeFileSync(join(out, 'robots.txt'), 'User-agent: *\nAllow: /\nSitemap: ' + new URL('sitemap-index.xml', siteUrl).href + '\n');
writeFileSync(join(out, 'llms.txt'), '# Lazybox\n\n' + [
  ['Homepage', ''], ['Guides', 'guide/'], ['Install', 'guide/install']
].map(([label, route]) => '- [' + label + '](' + new URL(route, siteUrl).href + ')').join('\n') + '\n');
execFileSync(process.execPath, ['scripts/docs-site-check.mjs', out], { stdio: 'inherit' });
