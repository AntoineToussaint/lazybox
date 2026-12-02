# Public site

This directory owns the Lazybox product homepage. Edit its semantic HTML and
CSS here. Screenshots and the logo come from the same files the guides use.

Run `npm ci` and `npm run site:build` from the repository root. The single
Pages artifact in `.cache/site` contains the homepage at `/` and the
VitePress documentation at `/guide/`. Old guide addresses (`/guides/chat`,
`/docs/`) redirect with their query string and fragment.

For a project Pages site use `DOCS_BASE=/lazybox/ npm run site:build`.
The workflow takes the path and absolute public URL from GitHub Pages.
`node scripts/test-site.mjs` exercises the built site in Chromium. Supply
the same `DOCS_BASE` used for the build. Install Playwright Chromium first
if it is missing. The build itself checks internal links, anchors and assets.

## Domain

`lazybox.ai` is this repository's GitHub Pages custom domain (Settings →
Pages, HTTPS enforced), deployed by the Docs workflow
(`.github/workflows/docs.yml`). The domain lives in the repository settings,
so the artifact carries no `CNAME` file.

The homepage and chat guide share the drawing demo in `docs-site/public/demos/`.
With Chromium installed for Playwright and `ffmpeg` and `cwebp` on PATH,
run `node scripts/record-drawing-demo.mjs` to record it again against fixture data.
