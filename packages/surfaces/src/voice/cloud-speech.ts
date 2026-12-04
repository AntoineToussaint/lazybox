import type { RunnerClient } from '@lazybox/client-core';
import type { SpeechSynthesizerHost } from '@lazybox/platform';

export const cloudVoices = ['coral', 'marin', 'cedar'] as const;

export function cloudSpeech(api: RunnerClient): SpeechSynthesizerHost {
  let current: AbortController | undefined;
  return {
    async voices() { return cloudVoices.map(name => ({ id: 'openai:' + name, name, language: '' })); },
    async stop() { current?.abort(); },
    async speak(text, { voice, rate }) {
      current?.abort();
      const control = current = new AbortController();
      const context = new AudioContext();
      const stop = () => { if (context.state !== 'closed') void context.close().catch(() => {}); };
      control.signal.addEventListener('abort', stop);
      try {
        await context.resume();
        // Prefer whitespace boundaries. The last alternative also handles long
        // identifiers and languages without spaces. Each RPC stays bounded.
        for (const part of text.match(/[\s\S]{1,1000}(?:\s|$)|[\s\S]{1,1000}/gu) || []) {
          const { mp3 } = await api.synthesizeReply({ text: part, voice: voice.slice(7), rate }, { signal: control.signal, timeoutMs: 40_000 });
          const buffer = await context.decodeAudioData(new Uint8Array(mp3).buffer);
          if (control.signal.aborted) return;
          const source = context.createBufferSource();
          source.buffer = buffer;
          source.connect(context.destination);
          await new Promise<void>(resolve => {
            const finish = () => { control.signal.removeEventListener('abort', finish); resolve(); };
            source.onended = finish;
            control.signal.addEventListener('abort', finish, { once: true });
            source.start();
          });
          if (control.signal.aborted) return;
        }
      } catch (error) { if (!control.signal.aborted) throw error; }
      finally { control.signal.removeEventListener('abort', stop); stop(); if (current === control) current = undefined; }
    },
  };
}
