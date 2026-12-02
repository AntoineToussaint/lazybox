# Public site

This directory owns the Lazybox product homepage. Edit its semantic HTML and
CSS here, with `site.js` for what moves. The hero screenshot and the logo come
from the same files the guides use.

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

## Recordings

Every video on the homepage is a scenario (`scenarios/*.scenario.ts`): a user
story played on the real app against the fake Runner, which is also an
end-to-end test (see [scenarios/README.md](../scenarios/README.md)). Nobody
screen-records. `site/demos/` holds each one encoded for the web, with the
poster shown before it plays.

With Chromium installed for Playwright and `ffmpeg` on PATH:

```sh
node scripts/site-demos.mjs                # record every demo again, then encode
node scripts/site-demos.mjs agent-review   # only this one
node scripts/site-demos.mjs --encode-only  # encode what .cache/scenarios holds
```

Record a demo again when the screen it shows changes, and commit the new
files. To add one, write its scenario, list it in `scripts/site-demos.mjs`,
and give it a `<video>` in `index.html` (a headline) or a tab under "Watch it
work". The page is dark only, because the recordings are.

The chat guide's drawing demo lives in `docs-site/public/demos/`;
`node scripts/record-drawing-demo.mjs` records it again (it also needs `cwebp`).
