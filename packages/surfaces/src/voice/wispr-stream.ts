import type { RunnerClient } from '@lazybox/client-core';
import type { RecognitionEvent, RecognitionSession } from '@lazybox/platform';

export async function startWisprStream(api: RunnerClient, language: string, listener: (event: RecognitionEvent) => void): Promise<RecognitionSession> {
  const context = new AudioContext({ sampleRate: 16000 });
  const control = new AbortController();
  let tracks: MediaStream | undefined, socket: WebSocket | undefined, capture: AudioWorkletNode | undefined;
  let timer: ReturnType<typeof setTimeout>;
  let authenticated = false, stopped = false, flushed = false, committed = false, speaking = false, position = 0;
  const queue: { audio: string; volume: number }[] = [];
  const releaseMic = () => {
    tracks?.getTracks().forEach(track => track.stop());
    capture?.disconnect();
    if (context.state !== 'closed') void context.close().catch(() => {});
  };
  const close = () => {
    clearTimeout(timer);
    control.abort();
    releaseMic();
    socket?.close();
    queue.length = 0;
  };
  const fail = (message: string) => {
    if (control.signal.aborted) return;
    close();
    listener({ kind: 'error', code: 'wispr-flow', message });
  };
  const drain = () => {
    if (!authenticated || socket?.readyState !== WebSocket.OPEN || committed) return;
    for (const packet of queue.splice(0)) {
      socket.send(JSON.stringify({ type: 'append', position: position++, audio_packets: {
        packets: [packet.audio], volumes: [packet.volume], packet_duration: 2048 / 16000, audio_encoding: 'wav', byte_encoding: 'base64',
      } }));
    }
    if (flushed) {
      committed = true;
      socket.send(JSON.stringify({ type: 'commit', total_packets: position }));
    }
  };
  const stop = async () => {
    if (stopped || control.signal.aborted) return;
    stopped = true;
    capture?.port.postMessage('flush');
    clearTimeout(timer);
    timer = setTimeout(() => fail('Wispr Flow did not finish this turn.'), 25_000);
  };
  try {
    await context.resume();
    tracks = await navigator.mediaDevices.getUserMedia({ audio: { channelCount: 1, echoCancellation: true } });
    await context.audioWorklet.addModule(new URL('./wispr-capture.js?no-inline', import.meta.url));
    capture = new AudioWorkletNode(context, 'wispr-capture', { channelCount: 1, channelCountMode: 'explicit' });
    context.createMediaStreamSource(tracks).connect(capture);
    capture.connect(context.destination); // The processor emits silence.
    capture.port.onmessage = ({ data }: MessageEvent<Int16Array | null>) => {
      if (control.signal.aborted || flushed) return;
      if (!data) { flushed = true; releaseMic(); drain(); return; }
      let energy = 0;
      for (const sample of data) energy += (sample / 32768) ** 2;
      const volume = Math.sqrt(energy / data.length);
      const active = volume > 0.015;
      if (active !== speaking) { speaking = active; listener({ kind: 'activity', speaking }); }
      queue.push({ audio: btoa(String.fromCharCode(...new Uint8Array(data.buffer))), volume });
      drain();
    };
    timer = setTimeout(() => fail('Wispr Flow did not connect.'), 12_000);
    void api.openWisprStream({}, { signal: control.signal, timeoutMs: 8000 }).then(({ token }) => {
      if (control.signal.aborted) return;
      socket = new WebSocket('wss://platform-api.wisprflow.ai/api/v1/dash/client_ws?client_key=' + encodeURIComponent('Bearer ' + token));
      socket.onopen = () => socket?.send(JSON.stringify({ type: 'auth', access_token: token, language: language ? [language.split('-')[0]] : [] }));
      socket.onerror = socket.onclose = () => fail('The Wispr Flow audio connection closed.');
      socket.onmessage = event => {
        if (control.signal.aborted) return;
        try {
          const message = JSON.parse(event.data);
          if (message.status === 'auth') {
            authenticated = true;
            if (!stopped) { clearTimeout(timer); timer = setTimeout(() => void stop(), 60_000); }
            drain();
          } else if (message.status === 'text') {
            if (typeof message.body?.text !== 'string') throw Error();
            if (message.final && committed) {
              close();
              listener({ kind: 'result', text: message.body.text, final: true, segment: 0 });
              listener({ kind: 'end' });
            }
          } else if (message.status === 'error') fail('Wispr Flow rejected this audio stream.');
        } catch { fail('Wispr Flow returned an invalid stream response.'); }
      };
    }).catch(() => fail('Could not open Wispr Flow. Check the Runner’s Wispr API key.'));
  } catch (error) { close(); throw error; }
  return { stop, cancel: async () => close() };
}
