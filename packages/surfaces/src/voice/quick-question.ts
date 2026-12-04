import type { RunnerClient } from '@lazybox/client-core';
import type { RecognitionSession, SpeechRecognizerHost, ViewStateStore } from '@lazybox/platform';
import type { Attention } from '../attention';
import { chipAnswer, rowPlan } from '../remote/row-plan';
import { showToast } from '../toasts';
import { cloudSpeech } from './cloud-speech';
import { announceSpeaker, floorLock, focus, quickEnabled, quickKey, releaseSpeaker, requestQuietMicrophone, subscribe, withFloor, type Speaker } from './voice-floor';
import { chosenRecognizer, claimReading, readVoicePreferences, synthesizer, workspaceVoice } from './voice-session';
import { wisprRecognizer } from './wispr-recognizer';

const normalized = (text: string) => text.trim().toLowerCase().replace(/[.!?]+$/u, '').trim();

// One fresh capture per prompt. Silence, cancellation and recognition errors
// leave the original request in the inbox.
async function listen(engine: SpeechRecognizerHost, options: Parameters<SpeechRecognizerHost['start']>[0], signal: AbortSignal) {
  let recording: RecognitionSession | undefined, settled = false, stopping = false;
  let pause: ReturnType<typeof setTimeout> | undefined;
  const segments = new Map<number, string>();
  let finish!: (text: string) => void;
  const heard = new Promise<string>(resolve => { finish = text => { settled = true; resolve(text); }; });
  const cancel = () => finish('');
  const deadline = setTimeout(cancel, 15_000);
  signal.addEventListener('abort', cancel);
  const silence = () => {
    clearTimeout(pause);
    pause = setTimeout(() => { if (!stopping) { stopping = true; void recording?.stop().catch(cancel); } }, 1000);
  };
  try {
    if (signal.aborted) return '';
    recording = await engine.start(options, event => {
      if (settled) return;
      if (event.kind === 'result') { segments.set(event.segment, event.text); silence(); }
      if (event.kind === 'activity') { if (event.speaking) clearTimeout(pause); else silence(); }
      if (event.kind === 'end') finish([...segments.values()].join(' ').trim());
      if (event.kind === 'error') cancel();
    });
    return await heard;
  } finally {
    clearTimeout(deadline); clearTimeout(pause);
    signal.removeEventListener('abort', cancel);
    await recording?.cancel().catch(() => {});
  }
}

export async function quickQuestion(row: Attention, requestID: string, speaker: Speaker, api: RunnerClient, store: ViewStateStore | undefined, pending: () => boolean) {
  const originalFocus = focus();
  const permission = quickKey(speaker, row.session.conversationId || row.session.id);
  const eligible = () => !!originalFocus && originalFocus !== speaker.id && focus() === originalFocus && quickEnabled(permission) && pending();
  const plan = rowPlan(row, true);
  if (!eligible() || plan.kind !== 'question' || plan.count !== 1 || plan.request.requestId !== requestID) return;
  const q = plan.question;
  if (q.secret || q.multi || q.text.length > 140 || q.options.length > 2 || q.options.some(o => o.preview || o.label.length > 32)) return;
  const control = new AbortController();
  const changed = subscribe(() => { if (!eligible()) control.abort(); });
  try {
    const turn = withFloor(floorLock, control.signal, async () => {
      if (!eligible() || !claimReading(JSON.stringify(['quick', speaker.id, row.session.id, requestID]))) return;
      const prefs = readVoicePreferences(store);
      const engine = chosenRecognizer(prefs, wisprRecognizer(api, true));
      const voice = workspaceVoice(store, row.session.collectionId) || prefs.voice;
      const synth = voice.startsWith('openai:') ? cloudSpeech(api) : synthesizer();
      if (!synth || !engine) return;
      const options = { language: prefs.language, punctuation: prefs.autoPunctuation, allowServer: prefs.allowServer };
      const stop = () => { void synth.stop(); };
      control.signal.addEventListener('abort', stop);
      try {
        announceSpeaker(speaker);
        await synth.speak(speaker.name + ' has a quick question. Hear it?', { voice, rate: prefs.rate });
        if (!eligible() || normalized(await listen(engine, options, control.signal)) !== 'yes' || !eligible()) return;
        await synth.speak([q.text, q.options.map(o => o.label).join(' or ')].filter(Boolean).join(' '), { voice, rate: prefs.rate });
        if (!eligible()) return;
        const heard = await listen(engine, options, control.signal);
        const answer = q.options.length ? q.options.find(o => normalized(o.label) === normalized(heard))?.label : heard;
        if (!answer || normalized(heard) === 'later' || !eligible()) return;
        const { session } = await api.getSession({ sessionId: row.session.id }, { signal: control.signal });
        if (!eligible() || !session?.pending.some(p => p.type === 'question' && p.requestId === requestID)) return;
        await api.apply({ sessionId: row.session.id, operationId: crypto.randomUUID(), operation: { case: 'answer', value: { requestId: requestID, answers: chipAnswer(q, [answer]) } } }, { signal: control.signal, timeoutMs: 10000 });
      } finally { control.signal.removeEventListener('abort', stop); releaseSpeaker(); }
    });
    requestQuietMicrophone();
    await turn;
  } catch (error) {
    if (!control.signal.aborted) showToast({ id: 'voice:question', tone: 'info', title: 'Check the question in your inbox', body: String(error) });
  } finally { changed(); }
}
