// Voice (VOICE.md) against the fake Runner, with a fake speech engine in the
// page: a stand-in for the Web Speech API whose partial and final results the
// test says (window.__speech.say), and a speechSynthesis that records what it
// reads. Covers the live transcript in the message box, editing it, the send
// and cancel commands, Esc, hold and tap of ⌥Space and of Right ⌥ alone, a pause
// that ends the recognition, ⌘↵ while listening (sent now while the agent works), Vim mode, voice commands
// in the palette (with a confirmation), read-aloud, Settings → Voice, and a
// browser without speech recognition. No microphone and no model are used.
import { testViteCache } from './fixtures/vite-cache.mjs';
import { createServer } from './fixtures/vite-cache.mjs';
import react from '@vitejs/plugin-react';
import { webkit, chromium, expect } from './fixtures/playwright.mjs';
import { fileURLToPath } from 'node:url';
import assert from 'node:assert/strict';
import { startRunnerFixture } from './fixtures/runner-ui.mjs';
import { collectContextPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';

import { reviewShot } from './fixtures/review-shot.mjs';
const f = await startRunnerFixture();
f.runner.silentStreamAvailable = true;
const now = Date.now(), ms = value => String(value);
const data = value => Buffer.from(JSON.stringify(value)).toString('base64');
const root = (status, updated) => [{ id: 'root', name: 'Main agent', status, updatedAtUnixMillis: ms(updated) }];
Object.assign(f.sessions[0], { title: 'Index the API', status: 'done', busy: false, agents: root('done', now - 60_000) });
Object.assign(f.sessions[1], { title: 'Ship release notes', status: 'waiting_input', agents: root('waiting_input', now - 300_000),
  pending: [{ type: 'question', requestId: 'q-release', providerDataJson: data({ questions: [{ question: 'Which version should the notes cover?' }] }) }] });
const step = s => ({ when: 'always', ...s });
f.power.setFile({ actions: [{ id: 'continue', title: 'Tell the agent to continue', icon: 'play', key: '', where: ['palette'], confirm: false, steps: [step({ kind: 'send', text: 'Continue.', to: 'current' })] }] });
const applied = text => f.mutations.some(m => m.method === 'Apply' && (m.body.message ?? m.body.sendNow)?.text === text);
const sent = () => f.mutations.filter(m => m.method === 'Apply' && m.body.message).map(m => m.body.message.text);
const alpha = f.openEvents('alpha-session');
alpha.push({ type: 'operation_accepted', text: 'Index the API', turnId: 't0' });
alpha.push({ type: 'message_delta', text: 'Indexed.', turnId: 't0' });
alpha.push({ type: 'turn_ended', turnId: 't0' });

/** The fake speech engine: Web Speech's shape, driven by the test. */
function fakeSpeech({ recognition = true } = {}) {
  Object.defineProperty(navigator, 'platform', { get: () => 'MacIntel' });
  window.__spoken = [];
  window.__packs = location.search.includes('collection=beta');
  const synth = {
    current: null,
    getVoices: () => [
      ...(window.__packs ? [
        { voiceURI: 'local:glados', name: 'GLaDOS', lang: 'en-US' },
        { voiceURI: 'local:hal', name: 'HAL 9000', lang: 'en-US' },
        { voiceURI: 'local:vader', name: 'Darth Vader', lang: 'en-US' },
      ] : []),
      { voiceURI: 'voice-premium', name: 'Ava (Premium)', lang: 'en-US' }, { voiceURI: 'voice-en', name: 'Samantha', lang: 'en-US' }, { voiceURI: 'voice-fr', name: 'Thomas', lang: 'fr-FR' },
      ...Array.from({ length: 178 }, (_, i) => ({ voiceURI: 'extra-' + i, name: 'Extra ' + i, lang: 'ja-JP' }))],
    speak(u) { window.__spoken.push({ text: u.text, rate: u.rate, voice: u.voice?.voiceURI || '' }); this.current = u; },
    cancel() { const u = this.current; this.current = null; u?.onerror?.(); },
    addEventListener() {}, removeEventListener() {},
  };
  window.__finishSpeaking = () => { const u = synth.current; synth.current = null; u?.onend?.(); };
  window.__speaking = () => !!synth.current;
  Object.defineProperty(window, 'speechSynthesis', { value: synth, configurable: true });
  window.SpeechSynthesisUtterance = class { constructor(text) { this.text = text; this.rate = 1; this.voice = null; this.lang = ''; this.onend = null; this.onerror = null; } };
  if (!recognition) { delete window.SpeechRecognition; delete window.webkitSpeechRecognition; Object.defineProperty(window, 'webkitSpeechRecognition', { value: undefined, configurable: true }); return; }
  const result = (text, final) => Object.assign([{ transcript: text }], { isFinal: final });
  class FakeRecognition {
    constructor() { this.results = []; this.lang = ''; this.ended = false; window.__speech.created++; }
    start() { window.__speech.active = this; window.__speech.lang = this.lang; }
    emit(index) { this.onresult?.({ resultIndex: index, results: this.results }); }
    finish() { if (this.ended) return; this.ended = true; if (window.__speech.active === this) window.__speech.active = null; this.onend?.(); }
    // The person stopped: it hears nothing more; what was still being recognized settles, then it ends.
    stop() { if (window.__speech.active === this) window.__speech.active = null; setTimeout(() => { const i = this.results.findIndex(r => !r.isFinal); if (i >= 0) { this.results[i] = result(this.results[i][0].transcript, true); this.emit(i); } this.finish(); }, 40); }
    // Aborted: it hears nothing more at once; its end follows.
    abort() { if (window.__speech.active === this) window.__speech.active = null; setTimeout(() => this.finish(), 0); }
    // The browser ended it on its own after a pause: what was being recognized settles, then it ends.
    pause() { const i = this.results.findIndex(r => !r.isFinal); if (i >= 0) { this.results[i] = result(this.results[i][0].transcript, true); this.emit(i); } this.finish(); }
  }
  window.__speech = {
    active: null, created: 0, lang: '',
    /** What the recognizer heard of the current stretch; `final` settles it and starts the next. */
    say(text, final = false) {
      const r = this.active; if (!r) throw new Error('nothing is listening');
      let i = r.results.findIndex(x => !x.isFinal); if (i < 0) i = r.results.length;
      r.results[i] = result(text, final); r.emit(i);
    },
    /** A pause long enough that the browser ends the recognition by itself. */
    pause() { const r = this.active; if (!r) throw new Error('nothing is listening'); r.pause(); },
  };
  window.SpeechRecognition = FakeRecognition; window.webkitSpeechRecognition = FakeRecognition;
}

f.remote.tailscale = { ...f.remote.tailscale, enabled: true, state: 'serving' };
// Replace only the detector. Real camera playback, cropping, JPEG encoding and
// streaming still run in the browser, with a controllable face at frame center.
const faceFixture = {
  name: 'voice-test-face-detector',
  enforce: 'pre',
  load(id) {
    if (!id.endsWith('/voice/face-detector.ts')) return;
    return `export async function loadFaceDetector() {
      return ({width, height}) => {
        window.__detections++;
        return window.__faceVisible ? [{x: width / 2, y: height / 2, size: Math.min(width, height) * 0.35}] : [];
      };
    }`;
  },
};
const server = await createServer({ ...testViteCache(import.meta.url), configFile: false, logLevel: 'error', root: fileURLToPath(new URL('../apps/web', import.meta.url)), plugins: [faceFixture, react()], server: { host: '127.0.0.1', port: 0, proxy: { '/lazybox.bench.v1.RunnerService/': { target: f.url }, '/remote/v1/': { target: f.url } } } });
let browser;
try {
  await server.listen();
  const origin = `http://127.0.0.1:${server.httpServer.address().port}`;
  browser = await (process.env.TEST_CHROMIUM ? chromium : webkit).launch();
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 } });
  // Linux WebKit stalls on the second canvas.captureStream() playback.
  // Its Playwright mock camera supports repeated capture and real track cleanup.
  const mockDevice = process.platform === 'linux' && !process.env.TEST_CHROMIUM;
  if (mockDevice) await context.grantPermissions(['camera'], { origin });
  const errors = await collectContextPageErrors(context);
  await context.addInitScript(fakeSpeech);
  await context.addInitScript(useMockDevice => {
    const devices = navigator.mediaDevices;
    window.__cameraTracks = [];
    window.__detections = 0;
    window.__faceVisible = false;
    Object.defineProperty(navigator, 'mediaDevices', { configurable: true, value: {
      getUserMedia: async constraints => {
        if (!constraints.video) return { getTracks: () => [{ stop() {} }] };
        if (window.__unsupportedCamera) throw new DOMException('Not supported', 'NotSupportedError');
        window.__cameraConstraints = constraints;
        let stream;
        if (useMockDevice) {
          // Exercise the lower-resolution fallback. Software WebKit in CI
          // can stall generating a second 1080p mock stream.
          stream = await devices.getUserMedia({ audio: false, video: { width: 640, height: 480, frameRate: 25 } });
          if (!stream.getVideoTracks()[0]?.label.startsWith('Mock video device')) {
            stream.getTracks().forEach(track => track.stop());
            throw new Error('Expected Playwright mock camera');
          }
        } else {
          const canvas = document.createElement('canvas');
          canvas.width = 1920;
          canvas.height = 1080;
          const ctx = canvas.getContext('2d');
          stream = canvas.captureStream(25);
          const timer = setInterval(() => {
            if (!stream.active) return clearInterval(timer);
            // Red side panels must never appear in the cropped camera feed.
            ctx.fillStyle = 'red';
            ctx.fillRect(0, 0, canvas.width, canvas.height);
            ctx.fillStyle = 'lime';
            ctx.fillRect(420, 0, 1080, 1080);
          }, 40);
        }
        window.__cameraTracks.push(...stream.getVideoTracks());
        return stream;
      },
    } });
    Object.defineProperty(window, 'MediaRecorder', { configurable: true, value: class {
      state = 'inactive';
      mimeType = 'audio/webm';
      static isTypeSupported() { return false; }
      start() { this.state = 'recording'; }
      stop() {
        this.state = 'inactive';
        this.ondataavailable?.({ data: new Blob(['fixture audio'], { type: this.mimeType }) });
        queueMicrotask(() => this.onstop?.());
      }
    } });

    AudioContext.prototype.createMediaStreamSource = function () {
      const source = this.createOscillator();
      const gain = this.createGain();
      gain.gain.value = 0;
      window.__micGain = gain;
      source.connect(gain);
      source.start();
      return gain;
    };
    const decode = AudioContext.prototype.decodeAudioData;
    AudioContext.prototype.decodeAudioData = function (bytes, ...callbacks) {
      if (new TextDecoder().decode(bytes) !== 'fixture audio') return decode.call(this, bytes, ...callbacks);
      const buffer = this.createBuffer(1, 160, 16000);
      buffer.getChannelData(0).fill(0.3);
      return Promise.resolve(buffer);
    };
  }, mockDevice);
  const page = await context.newPage();
  page.setDefaultTimeout(15000);
  await page.route('**/WisprStatus', route => route.fulfill({ json: { configured: true } }));
  await page.route('**/OpenWisprStream', route => route.fulfill({ json: { token: 'ephemeral' } }));
  let packets = 0, heard = false;
  await page.routeWebSocket('wss://platform-api.wisprflow.ai/**', ws => {
    ws.onMessage(raw => {
      const msg = JSON.parse(raw);
      if (msg.type === 'auth') { assert.equal(msg.access_token, 'ephemeral'); ws.send(JSON.stringify({status: 'auth'})); }
      if (msg.type === 'append') {
        assert.equal(msg.position, packets++);
        assert.equal(Buffer.from(msg.audio_packets.packets[0], 'base64').length, 4096);
        if (msg.audio_packets.volumes[0] > 0.015) heard = true;
      }
      if (msg.type === 'commit') {
        assert.equal(msg.total_packets, packets);
        ws.send(JSON.stringify({status: 'text', final: true, body: {text: 'Streaming Wispr reply'}}));
      }
    });
  });
  let speechRequest;
  await page.route('**/SynthesizeReply', route => {
    speechRequest = route.request().postDataJSON();
    return route.fulfill({ json: { mp3: Buffer.from('fixture audio').toString('base64') } });
  });
  let wisprAudio;
  await page.route('**/TranscribeWispr', route => {
    wisprAudio = route.request().postDataJSON().wav;
    return route.fulfill({ json: { text: 'Direct from Wispr Flow' } });
  });
  await page.goto(`${origin}/?view=workspace&collection=alpha&session=alpha-session#token=${f.token}`);
  const message = page.getByRole('textbox', { name: 'Message', exact: true });
  const pill = page.locator('.voice-pill');
  const live = page.locator('[data-dictation-live]');
  const say = (text, final = false) => page.evaluate(([t, fin]) => window.__speech.say(t, fin), [text, final]);
  const hold = async (key = 'Space', shift = false) => { await page.keyboard.down('Alt'); if (shift) await page.keyboard.down('Shift'); await page.keyboard.down(key); };
  const release = async (key = 'Space', shift = false) => { await page.waitForTimeout(450); await page.keyboard.up(key); if (shift) await page.keyboard.up('Shift'); await page.keyboard.up('Alt'); };
  const listening = () => expect.poll(() => page.evaluate(() => !!window.__speech.active)).toBe(true);
  // A first load from a cold dev server can outlast expect's 5 s: these waits have the page's timeout.
  await expect(message).toBeEnabled({ timeout: 15000 });

  // The opt-in recap never sends a message. Each length has its own revision.
  const recap = page.getByRole('region', { name: 'Catch Me Up' });
  await expect(recap).toHaveCount(0);
  await f.extensions.handle('InstallExampleExtension', { example: 'catch-me-up' });
  await f.extensions.handle('ApproveExtension', { id: 'catch-me-up', grants: ['recap:conversation'] });
  f.runner.recap = { revision: 'r1', short: 'API indexing is complete.',
    medium: 'You wanted a searchable API. The agent indexed the endpoints.',
    long: 'You asked for an API index. The agent indexed the public endpoints and checked each link. Review the index before publishing.' };
  const recapCalls = () => f.mutations.filter(m => m.method === 'RecapConversation');
  await expect(recap).toBeVisible();
  const recapVoice = recap.getByRole('combobox', { name: 'Recap voice' });
  await expect(recapVoice.locator('option[value="voice-en"]')).toHaveCount(1);
  await expect(recapVoice.locator('option')).toHaveCount(6);
  await expect(recapVoice.locator('option[value^="extra-"]')).toHaveCount(0);
  // A cloud choice must not linger in another open chat after opting out.
  const openRecapWindow = async id => {
    const tab = await context.newPage();
    await tab.goto(`${origin}/?view=workspace&collection=${id}&session=${id}-session#token=${f.token}`);
    const picker = tab.getByRole('combobox', { name: 'Recap voice' });
    await expect(picker).toBeVisible({ timeout: 15000 });
    return { tab, picker };
  };
  const same = await openRecapWindow('alpha'), otherWorkspace = await openRecapWindow('beta');
  const billing = recap.getByText('OpenAI · sends text · billed', { exact: true });
  // An inherited workspace preference can refer to another device's voice.
  const inherit = voice => page.evaluate(id => {
    const key = 'lazybox:workspace-voice:alpha';
    if (id) localStorage.setItem(key, id);
    else localStorage.removeItem(key);
    window.dispatchEvent(new Event('lazybox-preference'));
  }, voice);
  const workspaceOption = recapVoice.locator('option[value=""]');
  await inherit('openai:coral');
  await expect(workspaceOption).toHaveText('Workspace · OpenAI · coral');
  await expect(billing).toBeVisible();
  await inherit('removed');
  await expect(workspaceOption).toHaveText('Workspace · Voice unavailable');
  await expect(billing).toHaveCount(0);
  await inherit('');
  await expect(workspaceOption).toHaveText('Workspace · System default');
  await recapVoice.selectOption('openai:marin');
  await expect(same.picker).toHaveValue('openai:marin');
  await expect(billing).toBeVisible();
  await same.picker.selectOption('voice-fr');
  await expect(recapVoice).toHaveValue('voice-fr');
  await expect(billing).toHaveCount(0);
  await expect(otherWorkspace.picker).toHaveValue('');
  await same.tab.close();
  async function removeSelectedPack(tab, picker) {
    const installed = value => tab.evaluate(present => {
      window.__packs = present;
      window.dispatchEvent(new Event('focus'));
    }, value);
    await installed(true);
    await picker.selectOption('local:glados', { timeout: 5000 });
    await installed(false);
    await expect(picker.locator('option:checked')).toHaveText('Voice unavailable');
    await picker.selectOption('');
    await expect(picker).toHaveValue('');
  }
  await expect(otherWorkspace.picker.locator('option')).toHaveCount(6);
  const betaRecap = otherWorkspace.tab.getByRole('region', { name: 'Catch Me Up' });
  const character = betaRecap.getByRole('checkbox', { name: 'In character' });
  const edit = betaRecap.getByRole('button', { name: 'Edit attitude' });
  const prompt = betaRecap.getByRole('textbox', { name: 'Attitude' });
  // The chat pane can be much narrower than the window when a sidebar is open.
  async function checkRecapRow(width, state) {
    await betaRecap.evaluate((bar, w) => { bar.style.width = w + 'px'; }, width);
    await reviewShot(betaRecap, { path: `.cache/recap-${width}-${state}.jpg`, quality: 90 });
    const layout = await betaRecap.locator('.recap-actions').evaluate(row => {
      const centers = Array.from(row.children, child => child.offsetTop + child.offsetHeight / 2);
      return { spread: Math.max(...centers) - Math.min(...centers), overflow: row.scrollWidth - row.clientWidth };
    });
    assert.ok(layout.spread <= 1 && layout.overflow <= 1, `${state} at ${width}px: ${JSON.stringify(layout)}`);
  }
  let custom;
  const narrators = [
    ['local:glados', 'GLaDOS', /test subject.*Aperture/i],
    ['local:vader', 'Darth Vader', /subordinate.*Force.*Empire/i],
    ['local:hal', 'HAL 9000', /mission.*Discovery/i],
  ];
  for (const [id, name, perspective] of narrators) {
    await otherWorkspace.picker.selectOption({ label: name + ' · Local' });
    await expect(character).not.toBeChecked();
    await character.check();
    await edit.click();
    const suggested = await prompt.inputValue();
    assert.ok(suggested.includes(name) && suggested.length <= 240, 'preset must also fit an older Runner');
    const addition = ' Keep the blocker explicit and mention the most relevant verification result.';
    await prompt.evaluate(el => { el.focus(); el.setSelectionRange(el.value.length, el.value.length); });
    await otherWorkspace.tab.keyboard.insertText(addition);
    await expect(prompt).toHaveValue(suggested + addition);
    assert.match(suggested, perspective);
    if (id === 'local:glados') {
      const save = betaRecap.getByRole('button', { name: 'Save', exact: true });
      custom = (suggested + addition).padEnd(1199, 'x') + '🚀';
      await prompt.fill(custom + '!');
      await expect(save).toBeDisabled();
      await expect(betaRecap.getByText('1 over limit')).toBeVisible();
      await prompt.fill(custom);
      await expect(betaRecap.getByText(/^0 of 1,?200 characters left$/)).toBeVisible();
      await expect(save).toBeEnabled();
    } else {
      await prompt.fill(suggested);
    }
    await betaRecap.getByRole('button', { name: 'Save', exact: true }).click();
    if (id === 'local:glados') {
      await checkRecapRow(740, 'ready');
      await checkRecapRow(640, 'ready');
    }
    await otherWorkspace.tab.getByRole('button', { name: 'Preview recap voice' }).click();
    await expect.poll(() => otherWorkspace.tab.evaluate(() => window.__spoken.at(-1)?.voice)).toBe(id);
    assert.equal(await otherWorkspace.tab.evaluate(() => window.__spoken.at(-1).text), name);
    if (id === 'local:glados') await checkRecapRow(640, 'preview');
    await otherWorkspace.tab.getByRole('button', { name: 'Stop preview' }).click();
  }
  assert.equal(recapCalls().length, 0);
  await otherWorkspace.picker.selectOption('local:glados');
  await expect(character).toBeChecked();
  await edit.click();
  await expect(prompt).toHaveValue(custom);
  await betaRecap.getByRole('button', { name: 'Cancel' }).click();
  await expect(recapVoice).toHaveValue('voice-fr');
  const twin = await openRecapWindow('beta');
  const twinCharacter = twin.tab.getByRole('checkbox', { name: 'In character' });
  await expect(twinCharacter).toBeChecked();
  // Disabling the style in a second window stops the superseded reading.
  await betaRecap.getByRole('button', { name: 'Play 10s recap' }).click();
  await expect.poll(() => otherWorkspace.tab.evaluate(() => window.__speaking())).toBe(true);
  assert.equal(recapCalls().at(-1).body.attitude, custom);
  const transcript = betaRecap.getByText(f.runner.recap.short, { exact: true });
  await expect(transcript).toBeVisible();
  await checkRecapRow(640, 'reading');
  await twinCharacter.uncheck();
  await expect.poll(() => otherWorkspace.tab.evaluate(() => window.__speaking())).toBe(false);
  await expect(character).not.toBeChecked();
  await expect(transcript).toHaveCount(0);
  await twin.tab.close();
  await character.check();
  await edit.click();
  await expect(prompt).toHaveValue(custom);
  await betaRecap.getByRole('button', { name: 'Reset' }).click();
  await expect(prompt).toHaveValue(/GLaDOS/);
  const preset = await prompt.inputValue();
  assert.match(preset, /sarcastic/);
  await betaRecap.getByRole('button', { name: 'Save', exact: true }).click();
  const neutralRecap = f.runner.recap;
  // An older Runner ignores durationSeconds and supplies one shared revision.
  f.runner.legacyRecaps = true;
  const styledShort = neutralRecap.medium;
  f.runner.recap = { ...neutralRecap, revision: 'r2', short: styledShort, medium: neutralRecap.short };
  await betaRecap.getByRole('button', { name: 'Play 10s recap' }).click();
  await expect.poll(() => otherWorkspace.tab.evaluate(() => window.__spoken.at(-1)?.text)).toBe(styledShort);
  await expect(betaRecap.getByText(styledShort, { exact: true })).toBeVisible();
  assert.equal(recapCalls().at(-1).body.attitude, preset);
  await betaRecap.getByRole('button', { name: 'Stop recap' }).click();
  await betaRecap.getByRole('button', { name: 'Play 30s recap' }).click();
  await expect.poll(() => otherWorkspace.tab.evaluate(() => window.__spoken.at(-1)?.text)).toBe(neutralRecap.short);
  assert.equal(recapCalls().at(-1).body.knownRevision, 'r2');
  await betaRecap.getByRole('button', { name: 'Stop recap' }).click();
  f.runner.legacyRecaps = false;
  f.runner.recap = neutralRecap;
  await removeSelectedPack(otherWorkspace.tab, otherWorkspace.picker);
  await otherWorkspace.tab.close();
  await recap.getByRole('button', { name: 'Preview recap voice' }).click();
  await expect.poll(() => page.evaluate(() => window.__spoken.at(-1)?.voice)).toBe('voice-fr');
  await recap.getByRole('button', { name: 'Stop preview' }).click();
  await recapVoice.selectOption('voice-en');
  await f.extensions.handle('SetExtensionEnabled', { id: 'catch-me-up', enabled: false });
  await expect(recap).toHaveCount(0);
  await f.extensions.handle('SetExtensionEnabled', { id: 'catch-me-up', enabled: true });
  await expect(recapVoice).toHaveValue('voice-en');
  assert.equal(recapCalls().length, 3);
  for (const [label, field, seconds, known] of [
    ['10s', 'short', 10, ''], ['30s', 'medium', 30, ''], ['10s', 'short', 10, 'r1-10'],
    ['30s', 'medium', 30, 'r1-30'], ['1 min', 'long', 60, ''],
  ]) {
    await recap.getByRole('button', { name: 'Play ' + label + ' recap' }).click();
    await expect.poll(() => page.evaluate(() => window.__spoken.at(-1)?.text)).toContain(f.runner.recap[field]);
    assert.equal(await page.evaluate(() => window.__spoken.at(-1)?.voice), 'voice-en');
    assert.equal(recapCalls().at(-1).body.sessionId, 'alpha-session');
    assert.ok(!recapCalls().at(-1).body.attitude);
    assert.equal(recapCalls().at(-1).body.durationSeconds, seconds);
    assert.equal(recapCalls().at(-1).body.knownRevision || '', known);
    if (field === 'medium') await reviewShot(recap, { path: '.cache/voice-recap.jpg', quality: 85 });
    if (field === 'short') await page.evaluate(() => window.__finishSpeaking());
    else if (field === 'medium') await recap.getByRole('button', { name: 'Stop recap' }).click();
    else await f.extensions.handle('SetExtensionEnabled', { id: 'catch-me-up', enabled: false });
    await expect.poll(() => page.evaluate(() => window.__speaking())).toBe(false);
  }
  await expect(recap).toHaveCount(0);
  assert.deepEqual(sent(), []);

  // Silent video goes only to the recognizer. Even "send" is a draft.
  const stoppedCameras = () => page.evaluate(() =>
    window.__cameraTracks.filter(track => track.readyState === 'ended').length);
  f.runner.silentResult = { text: 'send', alternatives: ['sand'], ambiguous: true };
  const wand = page.getByRole('button', { name: 'Magic wand for silent dictation' });
  await expect(wand).toHaveAttribute('title', 'Magic wand');
  await expect(wand.locator('svg path').first()).toBeVisible();
  const silent = page.getByRole('dialog', { name: 'Silent dictation' });
  const capture = async () => {
    await wand.click();
    await silent.getByText('Start camera').click();
    await expect(silent.getByText('Stop and transcribe')).toBeVisible();
  };
  await message.fill('Please');
  await wand.click();
  await expect(silent).toBeVisible();
  assert.equal(await page.evaluate(() => window.__cameraConstraints), undefined);
  await page.evaluate(() => { window.__unsupportedCamera = true; });
  await silent.getByText('Start camera').click();
  await expect(silent.getByRole('alert')).toContainText('Could not open the camera');
  await expect(silent.getByRole('alert')).toContainText('local browser');
  assert.equal(f.runner.capture?.batches.length ?? 0, 0);
  await page.evaluate(() => { window.__unsupportedCamera = false; });
  await silent.getByText('Cancel').click();
  await wand.click();
  await silent.getByText('Start camera').click();
  await expect(silent.getByText(/Center your face/)).toBeVisible();
  await expect.poll(() => page.evaluate(() => window.__detections)).toBeGreaterThan(4);
  const constraints = await page.evaluate(() => window.__cameraConstraints);
  assert.equal(constraints.audio, false);
  assert.equal(constraints.video.width.ideal, 1920);
  assert.equal(constraints.video.height.ideal, 1080);
  assert.equal(f.runner.capture?.batches.length ?? 0, 0);
  await expect(silent.locator('canvas')).toBeHidden();
  const guide = silent.locator('.silent-guide');
  await expect(guide).toBeVisible();
  const frame = await silent.locator('video').boundingBox();
  const oval = await guide.boundingBox();
  assert.ok(Math.abs((oval.x + oval.width / 2) - (frame.x + frame.width / 2)) < 2);
  assert.ok(Math.abs((oval.y + oval.height / 2) - (frame.y + frame.height / 2)) < 2);
  await page.evaluate(() => { window.__faceVisible = true; });
  await expect(silent.getByText('run desks', { exact: false })).toBeVisible();
  await expect(guide).toBeHidden();
  await expect(silent.locator('canvas')).toBeVisible();
  const first = f.runner.capture;
  assert.deepEqual(first.context, ['Please']);
  assert.ok(first.batches[0].length <= 10);
  const jpeg = Buffer.from(first.batches[0][0], 'base64');
  assert.equal(jpeg.readUInt16BE(), 0xffd8);
  assert.ok(jpeg.length <= 128 * 1024);
  await expect(message).toHaveValue('Please');
  await expect(silent.getByText('Insert into draft')).toHaveCount(0);
  const decoded = await page.evaluate(async base64 => {
    const data = Uint8Array.from(atob(base64), char => char.charCodeAt(0));
    const img = await createImageBitmap(new Blob([data], { type: 'image/jpeg' }));
    const canvas = document.createElement('canvas');
    canvas.width = img.width;
    canvas.height = img.height;
    const ctx = canvas.getContext('2d');
    ctx.drawImage(img, 0, 0);
    img.close();
    return { width: canvas.width, height: canvas.height,
      edges: [5, canvas.width - 5].map(x => [...ctx.getImageData(x, canvas.height / 2, 1, 1).data]) };
  }, first.batches[0][0]);
  assert.equal(decoded.width, 384);
  assert.equal(decoded.height, 384);
  if (!mockDevice) for (const [red, green] of decoded.edges) assert.ok(green > 200 && red < 50);
  await page.keyboard.press('Escape');
  await expect(silent).toHaveCount(0);
  assert.equal(await stoppedCameras(), 1);
  await expect.poll(() => first.closed).toBe(true);
  await expect(message).toHaveValue('Please');
  // Escape can return focus at offset zero in Chromium. This case appends to the draft.
  await message.evaluate(box => box.setSelectionRange(box.value.length, box.value.length));
  await capture();
  await expect(silent.getByText('run desks', { exact: false })).toBeVisible();
  await silent.getByText('Stop and transcribe').click();
  const insert = silent.getByText('Insert into draft');
  await expect(insert).toBeDisabled();
  assert.equal(await stoppedCameras(), 2);
  await expect(message).toHaveValue('Please');
  await silent.getByLabel('send', { exact: true }).check();
  await insert.click();
  await expect(message).toHaveValue('Please send');
  assert.deepEqual(sent(), []);
  await message.fill('');

  f.runner.silentResult = { text: 'run tests', alternatives: ['run desks'] };
  await capture();
  await silent.getByText('Stop and transcribe').click();
  await expect(silent.getByLabel('run tests', { exact: true })).toBeChecked();
  await insert.click();
  await expect(message).toHaveValue('Run tests');
  await message.fill('');
  f.runner.silentError = 'Clip too short';
  await capture();
  await expect(silent.getByRole('alert')).toContainText('Clip too short');
  await silent.getByText('Cancel').click();
  await expect(message).toHaveValue('');
  assert.deepEqual(sent(), []);

  f.runner.silentError = '';
  // An encoder stall must end capture rather than distort the speed of speech.
  await page.evaluate(() => {
    const original = HTMLCanvasElement.prototype.toBlob;
    let first = true;
    HTMLCanvasElement.prototype.toBlob = function (callback, ...args) {
      if (first) {
        first = false;
        return original.call(this, callback, ...args);
      }
      HTMLCanvasElement.prototype.toBlob = original;
      original.call(this, blob => setTimeout(() => callback(blob), 400), ...args);
    };
  });
  await capture();
  await expect(silent.getByRole('alert')).toContainText('Camera frames dropped');
  assert.equal(await stoppedCameras(), 5);
  await silent.getByText('Cancel').click();
  await capture();
  await expect(silent.getByText('run desks', { exact: false })).toBeVisible();
  const lost = f.runner.capture;
  await page.evaluate(() => { window.__faceVisible = false; });
  await expect(silent.getByRole('alert')).toContainText('Face tracking lost');
  await expect.poll(() => lost.closed).toBe(true);
  assert.equal(await stoppedCameras(), 6);
  await expect(silent.getByText('Insert into draft')).toHaveCount(0);
  if (mockDevice) await context.clearPermissions();
  await silent.getByText('Cancel').click();
  await expect(message).toHaveValue('');

  // The mic is in the composer row; its tooltip names the key.
  const mic = page.getByRole('button', { name: 'Dictate', exact: true });
  await expect(mic).toBeVisible();
  await expect(mic).toHaveAttribute('title', /hold Right\s⌥ to talk, tap it twice to keep listening/);

  // Started from the mic before the key ever worked here: the pill says another app may have the key.
  await mic.click();
  await listening();
  await expect(pill.getByRole('note')).toContainText('If Right ⌥ does nothing, another app (ChatGPT, Raycast, Alfred) may use it.');
  await expect(pill.getByRole('note').getByRole('button', { name: 'Pick another key' })).toBeVisible();
  await page.waitForTimeout(200); await reviewShot(page, { path: '/tmp/lazybox-voice-key-tip.png' });
  await page.keyboard.press('Escape');
  await expect(pill).toHaveCount(0);

  // Hold ⌥Space: the pill shows, words appear live (marked) after what was typed, and settle on release.
  await message.fill('Note:');
  await hold();
  await expect(pill).toBeVisible();
  await expect(pill).toContainText('Listening');
  await expect(pill.locator('.voice-pill-dot')).toBeVisible();
  await expect(pill).toContainText('Online', { message: 'browser recognition is never called on-device unless the browser says so' });
  await listening();
  await say('fix the login');
  await expect(message).toHaveValue('Note: fix the login');
  await expect(live).toHaveText('fix the login');
  await expect(message).toHaveAttribute('aria-busy', 'true');
  await page.waitForTimeout(300); await reviewShot(page, { path: '/tmp/lazybox-voice-live.png' });
  await say('fix the login bug', true);
  await expect(message).toHaveValue('Note: fix the login bug');
  await expect(live).toHaveCount(0);
  await say('in the API');
  await expect(live).toHaveText('in the API');
  await release();
  await expect(pill).toHaveCount(0);
  await expect(message).toHaveValue('Note: fix the login bug in the API');
  assert.deepEqual(sent(), [], 'dictation never sends by itself');
  // The result is ordinary text: edit it, then it is the draft.
  await message.press('End');
  await page.keyboard.type(' please');
  await expect(message).toHaveValue('Note: fix the login bug in the API please');

  // A quick tap keeps listening; "new line" goes on, "send" with sending by voice off only stops.
  await message.fill('');
  await page.keyboard.press('Alt+Space');
  await listening();
  await expect(pill).toContainText('Tap Right ⌥ to finish');
  await expect(pill).toContainText('⌘↵ send');
  await say('first line new line', true);
  await say('second line send', true);
  await expect(pill).toHaveCount(0);
  await expect(message).toHaveValue('First line\nSecond line');
  await expect(page.locator('.toast').filter({ hasText: 'Press ↵ to send' })).toBeVisible();
  assert.deepEqual(sent(), []);

  // Esc cancels: the draft is back as it was. "Annule" does the same.
  await message.fill('Keep this');
  await hold();
  await listening();
  await say('and not this');
  await expect(message).toHaveValue('Keep this and not this');
  await page.keyboard.press('Escape');
  await expect(pill).toHaveCount(0);
  await expect(message).toHaveValue('Keep this');
  await page.keyboard.up('Space'); await page.keyboard.up('Alt');
  await page.keyboard.press('Alt+Space');
  await listening();
  await say('pas ça annule', true);
  await expect(pill).toHaveCount(0);
  await expect(message).toHaveValue('Keep this');

  // The pill's own buttons: Stop keeps the words, × cancels.
  await page.keyboard.press('Alt+Space');
  await listening();
  await say('kept by the button');
  await pill.getByRole('button', { name: 'Stop dictation' }).click();
  await expect(pill).toHaveCount(0);
  await expect(message).toHaveValue('Keep this kept by the button');
  await mic.click();
  await listening();
  await expect(page.locator('.composer-mic')).toHaveAccessibleName('Stop dictation');
  await expect(pill.getByRole('note'), 'the key has worked here: no word about other apps').toHaveCount(0);
  await say('dropped');
  const afterCancel = await pill.getByRole('button', {name: 'Cancel dictation'}).evaluate(button =>
    new Promise(resolve => requestAnimationFrame(() => {
      button.click();
      const box = document.querySelector('textarea[data-agent-composer]');
      // Select all immediately after cancel, before another paint. A delayed
      // dictation caret used to collapse that selection and swallow Delete.
      queueMicrotask(() => {
        box.focus(); box.select();
        requestAnimationFrame(() => resolve([box.selectionStart, box.selectionEnd]));
      });
    })));
  await expect(message).toHaveValue('Keep this kept by the button');
  assert.deepEqual(afterCancel, [0, 'Keep this kept by the button'.length]);

  // A pause long enough that the browser ends its recognition: listening goes on in a new one, and the words before the pause stay.
  await message.fill('');
  await expect(message).toHaveValue('');
  await page.keyboard.press('Alt+Space');
  await listening();
  await say('look at the logs');
  await say(' ');
  await expect(message).toHaveValue('Look at the logs');
  const recognitions = await page.evaluate(() => window.__speech.created);
  await page.evaluate(() => { window.__speech.say('', true); window.__speech.pause(); });
  await expect.poll(() => page.evaluate(() => window.__speech.created)).toBe(recognitions + 1);
  await listening();
  await expect(pill).toContainText('Listening');
  await expect(message).toHaveValue('Look at the logs');
  await say('and fix them');
  await expect(message).toHaveValue('Look at the logs and fix them');
  await say('and fix them', true);
  await page.evaluate(() => window.__speech.pause());
  await listening();
  await say('then run the tests');
  await expect(message).toHaveValue('Look at the logs and fix them then run the tests');
  await pill.getByRole('button', { name: 'Stop dictation' }).click();
  await expect(pill).toHaveCount(0);
  await expect(message).toHaveValue('Look at the logs and fix them then run the tests');

  // The microphone button stops listening and keeps an editable draft.
  await message.fill('');
  const dictationButton = page.locator('.composer-mic');
  await mic.click();
  await listening();
  await say('send from the microphone');
  await expect(dictationButton).toHaveAccessibleName('Stop dictation');
  await dictationButton.click();
  await expect(mic).toBeVisible();
  await expect(message).toHaveValue('Send from the microphone');
  assert.equal(applied('Send from the microphone'), false);

  // A second tap of the shortcut also leaves a draft.
  await message.fill('');
  await page.keyboard.press('Alt+Space');
  await listening();
  await say('send with the same shortcut');
  await page.keyboard.press('Alt+Space');
  await expect(pill).toHaveCount(0);
  await expect(message).toHaveValue('Send with the same shortcut');
  assert.equal(applied('Send with the same shortcut'), false);

  // ⌘↵ while listening: the last words settle, then the message goes as with ↵.
  await message.fill('');
  await page.keyboard.press('Alt+Space');
  await listening();
  // The key comes in the same task as the words, before React shows them: what a busy machine does to a
  // real ⌘↵ pressed right after speaking. It still sends them (the real key press is below, while the agent works).
  await page.evaluate(() => { window.__speech.say('ship the fix'); document.activeElement.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', code: 'Enter', metaKey: true, bubbles: true, cancelable: true })); });
  await expect.poll(() => applied('Ship the fix')).toBe(true);
  await expect(pill).toHaveCount(0);
  await expect(message).toHaveValue('');

  // ⌘↵ is Send now: while the agent works, what was said is sent now (the turn stops for it), not queued.
  const busySession = f.sessions[0];
  Object.assign(busySession, { busy: true, status: 'running', queued: 0, queuedMessages: [] });
  const hint = page.locator('.composer .keyboard-hint').first();
  await expect(hint).toHaveText('↵ queues for later · Send now (⌘↵) prioritizes in send order', { timeout: 5000 });
  await message.click();
  await page.keyboard.press('Alt+Space');
  await listening();
  await say('stop and ship it');
  await page.keyboard.press('Meta+Enter');
  await expect.poll(() => applied('Stop and ship it')).toBe(true);
  const priority = f.mutations.filter(m => m.method === 'Apply' && m.body.sendNow?.text === 'Stop and ship it');
  assert.equal(priority.length, 1, 'dictation submits one atomic priority send');
  assert.ok(priority[0].body.operationId);
  assert.equal(f.mutations.some(m => m.body.deliverQueued?.operationId === priority[0].body.operationId), false);
  await expect(pill).toHaveCount(0);
  await expect(message).toHaveValue('');
  Object.assign(busySession, { busy: false, status: 'done' }); delete busySession.queuedMessages;
  await expect(hint).not.toHaveText(/queues/, { timeout: 5000 });

  // Right ⌥ alone: held, it talks; released, the words settle.
  await message.click();
  await page.keyboard.down('AltRight');
  await listening();
  await expect(pill).toContainText('Release to finish');
  await say('right option works', true);
  await page.keyboard.up('AltRight');
  await expect(pill).toHaveCount(0);
  await expect(message).toHaveValue('Right option works');
  // With another key it is an ordinary ⌥ (⌥e, ⌥←): nothing starts, the key goes through.
  const before = await page.evaluate(() => window.__speech.created);
  await page.keyboard.down('AltRight'); await page.keyboard.press('ArrowLeft'); await page.waitForTimeout(400); await page.keyboard.up('AltRight');
  await page.keyboard.press('AltRight'); await page.waitForTimeout(500);
  assert.equal(await page.evaluate(() => window.__speech.created), before, 'Right ⌥ with another key, or tapped once, never listens');
  await expect(pill).toHaveCount(0);
  await expect(message).toHaveValue('Right option works');
  // Held a little long before the other key (a slow ⌥ chord): the dictation it started is dropped.
  await page.keyboard.down('AltRight');
  await listening();
  await page.keyboard.press('ArrowRight');
  await expect(pill).toHaveCount(0);
  await page.keyboard.up('AltRight');
  await expect(message).toHaveValue('Right option works');
  // ⌥→ moved the caret past "works"; the dropped dictation leaves it there, so the next one goes at the end.
  await page.waitForTimeout(100);
  assert.equal(await message.evaluate(box => box.selectionStart), 'Right option works'.length, 'a dropped dictation never moves the caret back');
  // Tapped twice, it keeps listening; tapped once more, it keeps the draft.
  await page.keyboard.press('AltRight'); await page.keyboard.press('AltRight');
  await listening();
  await say('and keeps listening');
  await page.waitForTimeout(500);
  await expect(pill).toContainText('Tap Right ⌥ to finish');
  await page.keyboard.press('AltRight');
  await expect(pill).toHaveCount(0);
  await expect(message).toHaveValue('Right option works and keeps listening');
  assert.equal(applied('Right option works and keeps listening'), false);

  // Typing while listening takes over: the words stay, the microphone closes.
  await message.fill('');
  await page.keyboard.press('Alt+Space');
  await listening();
  await say('typed over');
  await page.keyboard.type('!');
  await expect(pill).toHaveCount(0);
  await expect.poll(() => page.evaluate(() => window.__speech.active)).toBe(null);
  await expect(message).toHaveValue('Typed over!');

  // Settings → Voice: engine, privacy, permissions, commands; turn on sending by voice.
  await page.getByRole('button', { name: 'Settings', exact: true }).click();
  await page.getByRole('tab', { name: 'Voice' }).click();
  const settings = page.locator('.voice-settings');
  await expect(settings.getByRole('heading', { name: 'Voice' })).toBeVisible();
  await expect(settings.getByRole('link', { name: 'Wispr setup' })).toHaveAttribute('href', 'https://api-docs.wisprflow.ai/quickstart');
  const corrections = settings.getByRole('switch', { name: 'Suggest corrections in chat' });
  await expect(corrections).not.toBeChecked();
  await corrections.check();
  await settings.getByLabel('Engine').selectOption('wispr');
  await expect(settings.getByRole('note', { name: 'Privacy' })).toContainText('to Wispr Flow');
  const work = page.getByRole('navigation', { name: 'Pages' }).getByRole('button', { name: 'Work', exact: true });
  await work.click();
  await message.fill('');
  await page.getByRole('button', { name: 'Dictate', exact: true }).click();
  await expect(pill).toContainText('Listening');
  await page.locator('.composer-mic').click();
  await expect(message).toHaveValue('Direct from Wispr Flow');
  assert.equal(Buffer.from(wisprAudio, 'base64').subarray(0, 4).toString(), 'RIFF');
  assert.equal(applied('Direct from Wispr Flow'), false);
  await message.fill('');
  await page.getByRole('button', { name: 'Talk', exact: true }).click();
  await expect(page.locator('.talk-panel')).toContainText('Listening');
  await page.evaluate(() => { window.__micGain.gain.value = 0.2; });
  await expect.poll(() => heard).toBe(true);
  assert.equal(applied('Streaming Wispr reply'), false);
  await page.evaluate(() => { window.__micGain.gain.value = 0; });
  await expect.poll(() => sent().filter(text => text === 'Streaming Wispr reply').length).toBe(1);
  await page.getByRole('button', { name: 'End Talk' }).click();
  await page.getByRole('button', { name: 'Settings', exact: true }).click();
  await page.getByRole('tab', { name: 'Voice' }).click();
  await settings.getByLabel('Engine').selectOption('browser');
  await expect(settings).toContainText('Browser speech recognition');
  await expect(settings.getByRole('note', { name: 'Privacy' })).toContainText('Your browser sends the audio to its speech service');
  await expect(settings.getByRole('note', { name: 'Privacy' })).not.toContainText('On-device');
  await expect(settings.getByRole('switch', { name: 'Send when I say “send”' })).not.toBeChecked();
  await settings.getByRole('switch', { name: 'Send when I say “send”' }).check();
  await expect(settings.getByLabel('Send', { exact: true })).toHaveValue('send, send it, envoie, envoyer, envoie-le');
  await settings.getByLabel('Language').selectOption('fr-FR');
  await reviewShot(page, { path: '/tmp/lazybox-voice-settings.png', fullPage: true });
  // A new dictation key, recorded; a key you type is refused.
  const dictateRow = settings.locator('.settings-row', { hasText: 'Into the message box' });
  await dictateRow.getByRole('button', { name: 'Change…' }).click();
  await page.keyboard.press('v');
  await expect(dictateRow.getByRole('alert')).toContainText('needs one key held');
  await page.keyboard.press('Control+Alt+m');
  await expect(dictateRow.locator('kbd')).toHaveText(['⌃⌥M']);
  // A modifier alone: Right ⌥ is taken, a left one is refused.
  await dictateRow.getByRole('button', { name: 'Change…' }).click();
  await page.keyboard.press('AltLeft');
  await expect(dictateRow.getByRole('alert')).toContainText('Left ⌥ alone is pressed with other keys');
  await page.keyboard.press('AltRight');
  await expect(dictateRow.locator('kbd')).toHaveText(['Right ⌥']);
  await dictateRow.getByRole('button', { name: 'Reset' }).click();
  await expect(dictateRow.locator('kbd')).toHaveText(['Right ⌥', '⌥Space']);
  await expect(dictateRow).toContainText('If ⌥Space does nothing, another app (ChatGPT, Raycast, Alfred) may use it.');
  await page.getByRole('navigation', { name: 'Pages' }).getByRole('button', { name: 'Work', exact: true }).click();

  // Local corrections show the exact edit and wait for an explicit choice.
  const correction = page.getByRole('group', {name: 'Context correction'});
  const sentBeforeCorrection = sent().length;
  const transposed = 'feature'.replace('tu', 'ut');
  const originalDraft = `Review the ${transposed} in this branch`;
  await message.fill(originalDraft);
  await expect(correction.locator('del')).toHaveText(transposed);
  await expect(correction.locator('ins')).toHaveText('feature');
  await expect(message).toHaveValue(originalDraft);
  await reviewShot(page.locator('form.composer'), { path: '.cache/draft-correction.png' });
  await correction.getByText('Apply', {exact:true}).click();
  await expect(message).toHaveValue('Review the feature in this branch');
  await correction.getByText('Undo', {exact:true}).click();
  await expect(message).toHaveValue(originalDraft);
  await expect(correction).toHaveCount(0);
  await message.fill('Open alzybox');
  await expect(correction.locator('ins')).toHaveText('Lazybox');
  await correction.getByText('Dismiss').click();
  await expect(correction).toHaveCount(0);
  await expect(message).toHaveValue('Open alzybox');
  await message.fill('');
  await hold();
  await listening();
  await say('open alzybox');
  await expect(correction.getByText('Apply', {exact:true})).toBeDisabled();
  await release();
  await correction.getByText('Apply', {exact:true}).click();
  await expect(message).toHaveValue('Open Lazybox');
  assert.equal(sent().length, sentBeforeCorrection);

  // Saying "envoie" (in French now) sends: the message without the command word.
  await message.fill('');
  await page.keyboard.press('Alt+Space');
  await listening();
  assert.equal(await page.evaluate(() => window.__speech.lang), 'fr-FR');
  await say('corrige le test virgule puis relance envoie', true);
  await expect.poll(() => applied('Corrige le test, puis relance')).toBe(true);
  await expect(message).toHaveValue('');

  // Vim mode: dictation inserts in normal mode and Esc cancels it without leaving normal mode.
  await page.getByRole('button', { name: 'Settings', exact: true }).click();
  await page.getByRole('tab', { name: 'Shortcuts' }).click();
  await page.getByRole('switch', { name: 'Vim editing in the message box' }).check();
  await page.getByRole('navigation', { name: 'Pages' }).getByRole('button', { name: 'Work', exact: true }).click();
  await message.click();
  await page.keyboard.type('vim text');
  await page.keyboard.press('Escape');
  await expect(message).toHaveAttribute('data-vim-mode', 'normal');
  await page.keyboard.press('Alt+Space');
  await listening();
  await say('plus des mots');
  await page.keyboard.press('Escape');
  await expect(pill).toHaveCount(0);
  await expect(message).toHaveValue('vim text');
  await expect(message).toHaveAttribute('data-vim-mode', 'normal');
  await hold();
  await listening();
  await say('dicté', true);
  await release();
  await expect(message).toHaveValue('vim text dicté');
  await expect(message).toHaveAttribute('data-vim-mode', 'normal');
  await page.getByRole('button', { name: 'Settings', exact: true }).click();
  await page.getByRole('tab', { name: 'Shortcuts' }).click();
  await page.getByRole('switch', { name: 'Vim editing in the message box' }).uncheck();
  await page.getByRole('tab', { name: 'Voice' }).click();
  await settings.getByLabel('Language').selectOption('');
  await page.getByRole('navigation', { name: 'Pages' }).getByRole('button', { name: 'Work', exact: true }).click();

  // Voice commands: hold ⌥⇧Space, say it, release. A clear match runs.
  const palette = page.getByRole('dialog', { name: 'Command palette' });
  const search = palette.getByRole('combobox', { name: 'Search commands' });
  const workspace = page.getByRole('combobox', { name: 'Workspace', exact: true });
  await page.locator('.workspace-brand').click();
  await hold('Space', true);
  await expect(palette).toBeVisible();
  await listening();
  await expect(pill).toContainText('Say a command');
  await say('next agent that needs me');
  await expect(search).toHaveValue('Next agent that needs me');
  await expect(palette.getByRole('option').first()).toContainText('Next conversation that needs you');
  await page.waitForTimeout(300); await reviewShot(page, { path: '/tmp/lazybox-voice-palette.png' });
  await say('next agent that needs me', true);
  await release('Space', true);
  await expect(palette).toHaveCount(0);
  await expect(workspace).toHaveValue('beta');
  await expect(page.locator('.toast').filter({ hasText: 'Next conversation that needs you' })).toContainText('You said “Next agent that needs me”');
  // "switch to alpha" goes to the workspace.
  await hold('Space', true);
  await listening();
  await say('switch to alpha', true);
  await release('Space', true);
  await expect(workspace).toHaveValue('alpha');
  // Something vague stays in the palette for the person to pick.
  await hold('Space', true);
  await listening();
  await say('conversation', true);
  await release('Space', true);
  await expect(palette).toBeVisible();
  await expect(palette.getByRole('status').filter({ hasText: 'Several things match' })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(palette).toHaveCount(0);
  // The person's own action asks first; "yes" runs it.
  await hold('Space', true);
  await listening();
  await say('tell the agent to continue', true);
  await release('Space', true);
  await expect(palette.getByRole('status').filter({ hasText: 'Run “Tell the agent to continue”?' })).toBeVisible();
  assert.equal(applied('Continue.'), false, 'nothing runs before the yes');
  await hold('Space');
  await listening();
  await say('yes', true);
  await release('Space');
  await expect(palette).toHaveCount(0);
  await expect.poll(() => applied('Continue.')).toBe(true);
  // The mic in the palette works too, and Esc while listening cancels the voice, not the palette.
  await page.keyboard.press('Meta+k');
  await palette.getByRole('button', { name: 'Say a command' }).click();
  await listening();
  await say('open set');
  await page.keyboard.press('Escape');
  await expect(palette).toBeVisible();
  await expect(search).toHaveValue('');
  await page.keyboard.press('Escape');
  await expect(palette).toHaveCount(0);

  // Read aloud: the first paragraph of a reply that ends while the conversation is open; Esc stops it.
  await page.getByRole('button', { name: 'Settings', exact: true }).click();
  await page.getByRole('tab', { name: 'Voice' }).click();
  await settings.getByLabel('Agent replies').selectOption('summary');
  await settings.getByRole('switch', { name: 'Conversations that need you' }).check();
  await removeSelectedPack(page, settings.getByLabel('Voice', { exact: true }));
  await settings.getByRole('button', { name: 'Play a sample' }).click();
  await expect.poll(() => page.evaluate(() => window.__speaking() && window.__spoken.at(-1)?.voice)).toBe('');
  await page.evaluate(() => window.__finishSpeaking());
  await settings.getByLabel('Voice', { exact: true }).selectOption('voice-fr');
  await settings.getByRole('button', { name: 'Play a sample' }).click();
  await expect.poll(() => page.evaluate(() => window.__spoken.at(-1))).toEqual({ text: 'Voici comment Lazybox lira les réponses de vos agents.', rate: 1, voice: 'voice-fr' });
  await page.evaluate(() => window.__finishSpeaking());
  await settings.getByLabel('Voice', { exact: true }).selectOption('');
  await page.getByRole('navigation', { name: 'Pages' }).getByRole('button', { name: 'Work', exact: true }).click();
  await expect(message).toBeVisible();
  const spokenBefore = await page.evaluate(() => window.__spoken.length);
  alpha.push({ type: 'operation_accepted', text: 'Why is the login test flaky?', turnId: 't1' });
  alpha.push({ type: 'message_delta', text: '## Found it\n\nThe **login** test raced the `session` cache.\n\nI added a wait and ran it 50 times.', turnId: 't1' });
  alpha.push({ type: 'turn_ended', turnId: 't1' });
  await expect.poll(() => page.evaluate(() => window.__spoken.at(-1)?.text)).toBe('Alpha feature. Found it. The login test raced the session cache.');
  assert.equal(await page.evaluate(() => window.__spoken.length), spokenBefore + 1, 'the replayed history is never read');
  await expect(page.locator('.voice-pill.is-reading')).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(page.locator('.voice-pill.is-reading')).toHaveCount(0);
  assert.equal(await page.evaluate(() => window.__speaking()), false);
  // Never while dictating.
  await message.click();
  await page.keyboard.press('Alt+Space');
  await listening();
  alpha.push({ type: 'message_delta', text: 'Another reply.', turnId: 't2' });
  alpha.push({ type: 'turn_ended', turnId: 't2' });
  await page.waitForTimeout(600);
  assert.equal(await page.evaluate(() => window.__spoken.length), spokenBefore + 1);
  await page.keyboard.press('Escape');

  // A fresh question waits for dictation to end, then reads the question and its short choices.
  await page.keyboard.press('Alt+Space');
  await listening();
  const releaseSession = f.sessions[1];
  Object.assign(releaseSession, { agents: root('waiting_input', Date.now()), pending: [{
    type: 'question', requestId: 'q-build', providerDataJson: data({ questions: [{
      question: 'Which build should I verify?', options: [{ label: 'Dev' }, { label: 'Working' }],
    }] }),
  }] });
  await expect(page.locator('.agent-row').filter({ hasText: 'Ship release notes' })).toContainText('Which build should I verify?', { timeout: 15000 });
  assert.equal(await page.evaluate(() => window.__spoken.length), spokenBefore + 1);
  await page.keyboard.press('Escape');
  const announcement = 'Beta release. Ship release notes. Which build should I verify? Choices: Dev or Working.';
  await expect.poll(() => page.evaluate(() => window.__spoken.at(-1)?.text)).toBe(announcement);
  await page.evaluate(() => window.__finishSpeaking());
  await page.keyboard.press('Meta+k');
  await search.fill('>repeat last announcement');
  await palette.getByRole('option').first().click();
  await expect.poll(() => page.evaluate(() => window.__spoken.length)).toBe(spokenBefore + 3);
  await page.evaluate(() => window.__finishSpeaking());
  await page.keyboard.press('Meta+k');
  await search.fill('>read latest reply');
  await palette.getByRole('option').first().click();
  await expect.poll(() => page.evaluate(() => window.__spoken.at(-1)?.text)).toBe('Alpha feature. Another reply.');
  await page.evaluate(() => window.__finishSpeaking());

  // Talk inherits read-aloud, remembers an explicit override, and resumes listening.
  await message.fill('');
  await page.getByRole('button', { name: 'Talk', exact: true }).click();
  await listening();
  await expect(message).toHaveCount(0);
  await say('check the desktop build');
  await expect.poll(() => sent().filter(text => /check the desktop build/i.test(text)).length).toBe(1);
  await expect(page.getByLabel('Talk back', {exact:true})).toBeChecked();
  alpha.push({ type: 'message_delta', text: 'The desktop build passed.', turnId: 'talk1' });
  alpha.push({ type: 'turn_ended', turnId: 'talk1' });
  await expect.poll(() => page.evaluate(() => window.__spoken.at(-1)?.text)).toBe('The desktop build passed.');
  await page.getByLabel('Talk back', {exact:true}).uncheck();
  await listening();
  await page.getByRole('button', {name:'End Talk'}).click();
  await page.getByRole('button', {name:'Talk', exact:true}).click();
  await expect(page.getByLabel('Talk back', {exact:true})).not.toBeChecked();
  await listening();
  await page.getByLabel('Talk back', {exact: true}).check();
  await removeSelectedPack(page, page.getByLabel('Workspace voice'));
  await page.getByLabel('Workspace voice').selectOption('voice-fr');
  await say('check the tests');
  await expect.poll(() => sent().filter(text => /check the tests/i.test(text)).length).toBe(1);
  alpha.push({ type: 'message_delta', text: 'Tests passed.', turnId: 'talk2' });
  alpha.push({ type: 'turn_ended', turnId: 'talk2' });
  await expect.poll(() => page.evaluate(() => window.__spoken.at(-1)?.text)).toBe('Tests passed.');
  assert.equal(await page.evaluate(() => window.__spoken.at(-1)?.voice), 'voice-fr');
  await page.evaluate(() => window.__finishSpeaking());
  await listening();
  await page.getByLabel('Workspace voice').selectOption('openai:marin');
  await say('read the results');
  await expect.poll(() => sent().some(text => /read the results/i.test(text))).toBe(true);
  alpha.push({ type: 'message_delta', text: 'Tests passed.', turnId: 'talk3' });
  alpha.push({ type: 'turn_ended', turnId: 'talk3' });
  await expect.poll(() => speechRequest?.voice).toBe('marin');
  assert.equal(speechRequest.text, 'Tests passed.');
  await listening();
  await page.getByRole('button', { name: 'End Talk' }).click();
  await expect(message).toBeVisible();
  await expect.poll(() => page.evaluate(() => !!window.__speech.active)).toBe(false);

  // The registry: palette entries and the shortcuts overlay list the voice actions with their keys.
  await page.keyboard.press('Meta+k');
  await search.fill('>dictate');
  await expect(palette.getByRole('option').first()).toContainText('Dictate');
  await expect(palette.getByRole('option').first().locator('kbd')).toHaveText(['Right ⌥']);
  await page.keyboard.press('Escape');
  await hold('Space', true);
  await listening();
  await say('open that', true);
  await release('Space', true);
  await expect(page.getByRole('heading', { name: 'Ship release notes' })).toBeVisible();
  await drainPageErrors(errors);assert.deepEqual(errors, []);

  // A browser without speech recognition: no mic button, and Settings says what to use instead.
  const plain = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  await collectContextPageErrors(plain, errors);
  await plain.addInitScript(fakeSpeech, { recognition: false });
  const other = await plain.newPage();
  await other.goto(`${origin}/?view=workspace&collection=alpha&session=alpha-session#token=${f.token}`);
  await expect(other.getByRole('textbox', { name: 'Message', exact: true })).toBeEnabled({ timeout: 15000 });
  await expect(other.getByRole('button', { name: 'Dictate', exact: true })).toHaveCount(0);
  await other.getByRole('button', { name: 'Settings', exact: true }).click();
  await other.getByRole('tab', { name: 'Voice' }).click();
  await expect(other.locator('.voice-settings')).toContainText('This browser has no speech recognition');
  // ⌥Space says so instead of failing silently.
  await other.getByRole('navigation', { name: 'Pages' }).getByRole('button', { name: 'Work', exact: true }).click();
  await other.getByRole('textbox', { name: 'Message', exact: true }).click();
  await other.keyboard.press('Alt+Space');
  await expect(other.locator('.voice-pill.is-error')).toContainText('no speech recognition');
  await drainPageErrors(errors);
  await plain.close();
  // The paired phone uses the same stop-and-review flow, with a separate Send button.
  f.remote.phoneUrl = origin;
  const offer = await fetch(`${f.url}/lazybox.bench.v1.RunnerService/BeginDevicePairing`, {
    method: 'POST', headers: { authorization: `Bearer ${f.token}`, 'content-type': 'application/json' }, body: JSON.stringify({ grants: ['respond'] }),
  });
  const phoneContext = await browser.newContext({ viewport: { width: 390, height: 844 } });
  await collectContextPageErrors(phoneContext, errors);
  await phoneContext.addInitScript(fakeSpeech);
  const phone = await phoneContext.newPage();
  await phone.goto((await offer.json()).url);
  await phone.getByRole('textbox', { name: 'Name this phone' }).fill('Dictation phone');
  await phone.getByRole('button', { name: 'Pair this phone' }).click();
  await phone.getByRole('button', { name: 'Open inbox' }).click();
  await phone.locator('.remote-row').filter({ hasText: 'Index the API' }).locator('.remote-row-open').click();
  await phone.getByRole('button', { name: 'Read latest reply' }).click();
  await expect.poll(() => phone.evaluate(() => window.__spoken.at(-1)?.text)).toBe('Tests passed.');
  await phone.getByRole('button', { name: 'Stop reading reply' }).click();
  const phoneMic = phone.locator('.remote-mic');
  await phoneMic.click();
  await expect.poll(() => phone.evaluate(() => !!window.__speech.active)).toBe(true);
  await phone.evaluate(() => window.__speech.say('draft from the phone'));
  await phoneMic.click();
  await expect(phone.getByRole('textbox', { name: 'Message' })).toHaveValue('Draft from the phone');
  await expect(phoneMic).toHaveAccessibleName('Dictate');
  assert.equal(applied('Draft from the phone'), false);
  await phone.getByRole('button', { name: 'Send message' }).click();
  await expect.poll(() => applied('Draft from the phone')).toBe(true);
  await expect(phone.getByRole('textbox', { name: 'Message' })).toHaveValue('');
  await phoneMic.click();
  await expect.poll(() => phone.evaluate(() => !!window.__speech.active)).toBe(true);
  await phone.evaluate(() => window.__speech.say('keep this with the original conversation'));
  await phone.getByRole('button', { name: 'Back to inbox' }).click();
  await phone.locator('.remote-row').filter({ hasText: 'Ship release notes' }).locator('.remote-row-open').click();
  await expect(phone.getByRole('textbox', { name: 'Message', exact: true })).toHaveValue('');
  await phone.getByRole('button', { name: 'Back to inbox' }).click();
  await phone.locator('.remote-row').filter({ hasText: 'Index the API' }).locator('.remote-row-open').click();
  await expect(phone.getByRole('textbox', { name: 'Message', exact: true })).toHaveValue('Keep this with the original conversation');
  assert.equal(applied('Keep this with the original conversation'), false);
  await drainPageErrors(errors);
  assert.deepEqual(errors, [], 'no page errors on the speechless browser or the phone');
  await phoneContext.close();
  // Two real windows share the floor: a reply from another workspace waits
  // its turn and is then read in the window showing it.
  const team = await browser.newContext({ viewport: { width: 1440, height: 900 } });
  await collectContextPageErrors(team, errors);
  await team.addInitScript(fakeSpeech);
  Object.assign(f.sessions[1], { status: 'done', busy: false, pending: [], agents: root('done', Date.now()) });
  const beta = f.openEvents('beta-session');
  const desktop = await team.newPage(), mobile = await team.newPage();
  // The workspace list already has both names. A slow details request
  // must not remove the speaker label from the first reply.
  let releaseDetails;
  const details = new Promise(resolve => { releaseDetails = resolve; });
  await desktop.route('**/GetCollection', async route => {
    await details;
    await route.continue();
  });
  for (const [tab, id] of [[desktop, 'alpha'], [mobile, 'beta']]) {
    await tab.goto(`${origin}/?view=workspace&collection=${id}&session=${id}-session#token=${f.token}`);
    await expect(tab.getByRole('textbox', {name:'Message', exact:true})).toBeVisible();
  }
  // Voice is never narrowed to one workspace: no focus picker in the header.
  await expect(desktop.getByLabel('Voice focus')).toHaveCount(0);
  await mobile.getByRole('button', {name:'Talk', exact:true}).click();
  await expect(mobile.getByLabel('Allow quick questions from this agent')).toHaveCount(0);
  await mobile.getByRole('button', {name:'End Talk'}).click();
  await desktop.getByRole('button', {name:'Settings', exact:true}).click();
  await desktop.getByRole('tab', {name:'Voice'}).click();
  await desktop.getByLabel('Agent replies').selectOption('full');
  await desktop.getByRole('navigation', {name:'Pages'}).getByRole('button', {name:'Work', exact:true}).click();
  const result = (stream, id, text) => {
    stream.push({type:'message_delta', turnId:id, text});
    stream.push({type:'turn_ended', turnId:id});
  };
  result(alpha, 'floor-a', 'First update.');
  await expect.poll(() => desktop.evaluate(() => window.__spoken.at(-1)?.text)).toBe('Alpha feature. First update.');
  releaseDetails();
  result(beta, 'floor-b', 'Second update.');
  await expect.poll(() => mobile.evaluate(() => navigator.locks.query().then(locks => locks.pending.length))).toBeGreaterThan(0);
  assert.equal(await mobile.evaluate(() => window.__speaking()), false);
  await desktop.evaluate(() => window.__finishSpeaking());
  await expect.poll(() => mobile.evaluate(() => window.__spoken.at(-1)?.text)).toBe('Beta release. Second update.');
  await mobile.evaluate(() => window.__finishSpeaking());
  result(alpha, 'floor-two', 'First sentence. Second sentence.');
  await expect.poll(() => desktop.evaluate(() => window.__spoken.at(-1)?.text.trim())).toBe('Alpha feature. First sentence. Second sentence.');
  await desktop.evaluate(() => window.__finishSpeaking());
  // Keep the microphone permission query in flight. Return its result in
  // the same event that yields the startup to the reader, before React
  // commits the next capture. No scheduling delays or real prompts required.
  await mobile.goto(`${origin}/?view=workspace&workspaceWindow=1&collection=alpha&session=alpha-session#token=${f.token}`);
  await mobile.evaluate(() => {
    const original = navigator.permissions.query.bind(navigator.permissions);
    navigator.permissions.query = descriptor => {
      if (descriptor.name !== 'microphone') return original(descriptor);
      navigator.permissions.query = original;
      window.__checkingMicrophone = true;
      return new Promise(resolve => {
        const released = event => {
          if (event.key !== 'lazybox:voice-floor:yield') return;
          window.removeEventListener('storage', released);
          resolve({state:'granted'});
        };
        window.addEventListener('storage', released);
      });
    };
  });
  await mobile.getByRole('button', {name:'Talk', exact:true}).click();
  await expect.poll(() => mobile.evaluate(() => window.__checkingMicrophone)).toBe(true);
  await desktop.keyboard.press('Meta+k');
  const commands = desktop.getByRole('dialog', {name:'Command palette'});
  await commands.getByRole('combobox', {name:'Search commands'}).fill('>read latest reply');
  await commands.getByRole('option').first().click();
  await expect.poll(() => desktop.evaluate(() => window.__speaking() && window.__spoken.at(-1)?.text.trim())).toMatch(/First sentence\. Second sentence\.$/);
  await desktop.evaluate(() => window.__finishSpeaking());
  await expect(mobile.locator('.talk-panel [role=status]')).toHaveText('Listening');

  // Each pending card pauses the same Talk session, announces why and
  // releases the microphone. Resolving the final card resumes listening.
  await mobile.getByLabel('Talk back', {exact:true}).check();
  for (const request of [
    {type:'question', requestId:'talk-question', providerDataJson:data({questions:[{id:'target',question:'Which target should I build?'}]})},
    {type:'approval', requestId:'talk-permission', text:'Read project files'},
  ]) {
    f.sessions[0].pending = [request];
    const status = mobile.locator('.talk-panel [role=status]');
    await expect(status).toContainText('Talk paused.');
    await expect(mobile.locator('.request.' + request.type + '-card')).toBeVisible();
    await expect.poll(() => mobile.evaluate(() => !!window.__speech.active)).toBe(false);
    await expect.poll(() => mobile.evaluate(() => window.__spoken.at(-1)?.text)).toMatch(/^(Alpha feature\. )?Talk paused\. .*(Which target|Read project files)/);
    await mobile.evaluate(() => window.__finishSpeaking());
    f.sessions[0].pending = [];
    await expect(status).toHaveText('Listening');
    await expect.poll(() => mobile.evaluate(() => !!window.__speech.active)).toBe(true);
  }
  await mobile.setViewportSize({ width: 390, height: 844 });
  await mobile.getByLabel('Page actions', {exact:true}).click();
  await expect(mobile.getByLabel('Voice focus')).toHaveCount(0);
  assert.ok(await mobile.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
  await drainPageErrors(errors);
  assert.deepEqual(errors, [], "no page errors during cross-window Talk");
  await team.close();
  console.log('voice: dictation, commands, palette, read-aloud and settings passed');
} finally {
  await browser?.close();
  await server.close();
  await f.close();
}
