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
  const crops = await page.evaluate(async ({frames, pan}) => {
    const { loadFaceDetector } = await import('/packages/surfaces/src/voice/face-detector.ts');
    const { faceTrack, steadyFaceTrack } = await import('/packages/surfaces/src/voice/face-track.ts');
    const detect = await loadFaceDetector(), track = faceTrack(1920, 1080);
    const source = document.createElement('canvas'), crop = document.createElement('canvas');
    source.width = 1920;
    source.height = 1080;
    crop.width = crop.height = 384;
    const ctx = source.getContext('2d');
    const out = crop.getContext('2d', { willReadFrequently: true });
    const result = [];
    const moving = steadyFaceTrack(1920, 1080, () => {});
    let locked = false, followed = 0;
    let missed = 0;
    for (const [i, frame] of frames.entries()) {
      const dx = pan ? Math.round(285 * Math.sin(i * .22)) : 0;
      const img = new Image();
      img.src = 'data:image/jpeg;base64,' + frame;
      await img.decode();
      ctx.fillStyle = '#888';
      ctx.fillRect(0, 0, 1920, 1080);
      ctx.drawImage(img, 750 + dx, 330, 420, 420);
      if (!pan && i >= 8 && i < 20) ctx.drawImage(img, 55, 295, 360, 360);
      const { faces, image } = detect(source);
      const box = track(faces, image);
      // A second pass follows the same speaker during sideways motion with
      // a short turn and no detector boxes. Do not use it for the excerpt.
      if (!pan && followed < 10) {
        const shift = locked ? (followed + 1) * 15 : 0;
        const angle = Math.sin(shift / 150 * Math.PI) * .08;
        ctx.fillRect(0, 0, 1920, 1080);
        ctx.save();
        ctx.translate(960 + shift, 540);
        ctx.rotate(angle);
        ctx.drawImage(img, -210, -210, 420, 420);
        ctx.restore();
        const sample = detect(source);
        const head = moving(locked || i % 2 ? [] : sample.faces, sample.image, i * 40, false);
        if (locked) {
          if (!head || Math.abs(head.x + head.size / 2 - (960 + shift)) > 85) {
            throw new Error(`Lost moving speaker at frame ${i}`);
          }
          followed++;
        } else if (head) locked = true;
        // Restore the still scene for the recognition check below.
        ctx.fillRect(0, 0, 1920, 1080);
        ctx.drawImage(img, 750 + dx, 330, 420, 420);
        if (!pan && i >= 8 && i < 20) ctx.drawImage(img, 55, 295, 360, 360);
      }
      if (!box) {
        if (!result.length) continue;
        if (++missed > 3) throw new Error('Lost the speaker');
        result.push(result.at(-1));
        continue;
      }
      missed = 0;
      if (box.x < 415 || box.x > 960 + dx || box.x + box.size < 960 + dx) throw new Error('Wrong subject');
      out.drawImage(source, box.x, box.y, box.size, box.size, 0, 0, 384, 384);
      result.push(crop.toDataURL('image/jpeg', 0.92).split(',')[1]);
    }
    if (!pan && followed !== 10) throw new Error('Could not verify motion tracking');
    return result;
  }, {pan: !!process.env.TEST_FACE_PAN, frames: files.map(name => readFileSync(join(input, name), 'base64'))});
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
