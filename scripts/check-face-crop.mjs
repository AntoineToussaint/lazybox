// Opt-in prerecorded smoke test. Use a consenting, tightly cropped speaker.
// Keep clips out of browser traces and delete temporary crops even on failure.
import { chromium, webkit } from '@playwright/test';
import { createServer, testViteCache } from './fixtures/vite-cache.mjs';
import { mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { execFileSync } from 'node:child_process';
import assert from 'node:assert/strict';

const input = process.env.LAZYBOX_TEST_SILENT_FRAMES;
assert.ok(input && process.env.LAZYBOX_TEST_SILENT_EXCERPT, 'Set the sample directory and expected excerpt (VOICE.md).');
const files = readdirSync(input).filter(name => name.endsWith('.jpg')).sort();
assert.ok(files.length >= 20 && files.length <= 200);
const server = await createServer({
  ...testViteCache(import.meta.url), configFile: false, logLevel: 'error',
  server: { host: '127.0.0.1', port: 0 },
});
let browser;
const dir = mkdtempSync(join(tmpdir(), 'silent-crops-'));
try {
  await server.listen();
  browser = await (process.env.TEST_CHROMIUM ? chromium : webkit).launch();
  const page = await browser.newPage();
  await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/packages/surfaces/package.json`);
  const crops = await page.evaluate(async frames => {
    const { loadFaceDetector } = await import('/packages/surfaces/src/voice/face-detector.ts');
    const { faceTrack } = await import('/packages/surfaces/src/voice/face-track.ts');
    const detect = await loadFaceDetector(), track = faceTrack(1920, 1080);
    const source = document.createElement('canvas'), crop = document.createElement('canvas');
    source.width = 1920;
    source.height = 1080;
    crop.width = crop.height = 384;
    const ctx = source.getContext('2d');
    const out = crop.getContext('2d', { willReadFrequently: true });
    const result = [];
    let missed = 0;
    for (const [i, frame] of frames.entries()) {
      const img = new Image();
      img.src = 'data:image/jpeg;base64,' + frame;
      await img.decode();
      ctx.fillStyle = '#888';
      ctx.fillRect(0, 0, 1920, 1080);
      ctx.drawImage(img, 750, 330, 420, 420);
      if (i >= 8 && i < 20) ctx.drawImage(img, 55, 295, 360, 360);
      const box = track(detect(source));
      if (!box) {
        if (!result.length) continue;
        if (++missed > 3) throw new Error('Lost the speaker');
        result.push(result.at(-1));
        continue;
      }
      missed = 0;
      if (box.x < 415 || box.x > 960 || box.x + box.size < 960) throw new Error('Wrong subject');
      out.drawImage(source, box.x, box.y, box.size, box.size, 0, 0, 384, 384);
      result.push(crop.toDataURL('image/jpeg', 0.92).split(',')[1]);
    }
    return result;
  }, files.map(name => readFileSync(join(input, name), 'base64')));
  assert.ok(crops.length >= files.length - 7, 'Expected a stable lock in the first eight frames');
  crops.forEach((frame, i) => writeFileSync(join(dir, String(i).padStart(3, '0') + '.jpg'), frame, 'base64'));
  execFileSync(process.execPath, ['../../../scripts/go-test-guard.mjs', '-count=1', '-run', '^TestSilentSample$', './internal/transport'], {
    cwd: 'services/runner/code', env: { ...process.env, LAZYBOX_TEST_SILENT_FRAMES: dir }, stdio: 'inherit',
  });
} finally {
  rmSync(dir, { recursive: true, force: true });
  await browser?.close();
  await server.close();
}
