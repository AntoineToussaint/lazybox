import { useEffect, useLayoutEffect, useMemo, useRef, useState, type RefObject } from 'react';
import { createPortal } from 'react-dom';
import { frameUpload } from '../frame-upload';
import { Icon } from '../Icons';
import { useRunner } from '../RunnerContext';
import { humanError } from '../human-error';
import { loadFaceDetector, type Detect } from './face-detector';
import { steadyFaceTrack } from './face-track';
import type { TranscriptMessage } from '../transcript-model';
import { correctionExcerpt, draftVocabulary, localWandSuggestion } from './draft-correction';
import { mergeDictation } from './voice-model';

// Keep camera results outside the speech-command path. Even a transcript that
// says "send" is only text, and the draft is untouched until explicit insertion.
type ChatContext = { workspace: string; title: string; messages: readonly TranscriptMessage[] };
export function SilentDictation({ textarea, value, onCommit, context }: {
  context: ChatContext;
  textarea: RefObject<HTMLTextAreaElement | null>; value: string; onCommit(text: string): void;
}) {
  const { info } = useRunner();
  const available = info?.silentStreamAvailable && !!navigator.mediaDevices?.getUserMedia && typeof HTMLCanvasElement.prototype.toBlob === 'function';
  const [selection, setSelection] = useState<{ original: string; from: number; to: number }>();
  const pending = useRef<{ text: string; start?: number; end: number } | undefined>(undefined);
  useLayoutEffect(() => {
    const caret = pending.current;
    pending.current = undefined;
    const box = textarea.current;
    if (box && caret?.text === value) {
      box.focus();
      box.setSelectionRange(caret.start ?? caret.end, caret.end);
    }
  }, [selection, textarea, value]);
  useLayoutEffect(() => {
    if (selection && (selection.original !== value || !available)) setSelection(undefined);
  }, [available, selection, value]);
  if (!available) return null;
  const open = () => {
    const box = textarea.current;
    if (!box) return;
    const focused = document.activeElement === box;
    const to = focused ? box.selectionEnd : value.length;
    const from = focused && box.dataset.vimMode !== 'normal' ? box.selectionStart : to;
    setSelection({ original: value, from, to });
  };
  return <>
    <button type="button" className="icon-button" aria-label="Magic wand" title="Magic wand" onMouseDown={event => event.preventDefault()} onClick={open}><Icon name="wand"/></button>
    {selection && selection.original === value && <Capture chat={context} draft={value} onClose={() => {
      pending.current = { text: value, start: selection.from, end: selection.to };
      setSelection(undefined);
    }} onInsert={words => {
      const merged = mergeDictation(value.slice(0, selection.from), value.slice(selection.to), words);
      pending.current = merged;
      setSelection(undefined);
      onCommit(merged.text);
    }}/>}
  </>;
}

/** Local web bench. No chat, working directory or agent process is needed. */
export function WandBench() {
  const { info, error, authFailed, connection } = useRunner();
  const [open, setOpen] = useState(true);
  const [value, setValue] = useState('');
  if (!connection.token || authFailed) return <main className="wand-bench">
    <p role="alert">This tab isn't connected. Open the full link printed by the running web command in your browser. The address alone won't sign you in.</p>
  </main>;
  if (!info?.silentStreamAvailable) return <p role="status">{error || 'Waiting for the wand on your Runner…'}</p>;
  if (!navigator.mediaDevices?.getUserMedia) return <p role="alert">Open this page in a local browser with camera access.</p>;
  return <main className="wand-bench">
    <button type="button" className="primary" onClick={() => setOpen(true)}><Icon name="wand"/> Magic wand</button>
    {value && <output>{value}</output>}
    {open && <Capture draft="" onClose={() => setOpen(false)} onInsert={words => { setValue(words); setOpen(false); }} standalone/>}
  </main>;
}

function Capture({ standalone, chat, draft, onClose, onInsert }: { chat?: ChatContext; standalone?: boolean; draft: string; onClose(): void; onInsert(words: string): void }) {
  const { api, info } = useRunner();
  const [vertex, setVertex] = useState(false);
  const [topic, setTopic] = useState('');
  const [chatWords] = useState(() => draftVocabulary(chat?.workspace ?? '', chat?.title ?? '', chat?.messages ?? []));
  type Request = { candidates: string[]; context: string[] };
  const [request, setRequest] = useState<Request>();
  const [correction, setCorrection] = useState<{key: Request; text: string; failed?: boolean}>();
  useEffect(() => {
    if (!request) return;
    const control = new AbortController();
    const timer = window.setTimeout(async () => {
      try {
        const answer = await api.correctDraft(request, { signal: control.signal, timeoutMs: 9000 });
        if (!control.signal.aborted) setCorrection({key: request, text: answer.suggestion});
      } catch {
        if (!control.signal.aborted) setCorrection({key: request, text: '', failed: true});
      }
    }, 180);
    return () => { clearTimeout(timer); control.abort(); };
  }, [api, request]);
  const dialog = useRef<HTMLDialogElement>(null);
  const crop = useRef<HTMLCanvasElement>(null);
  const video = useRef<HTMLVideoElement>(null);
  const capture = useRef<AbortController | null>(null);
  const stop = useRef<(() => void) | null>(null);
  const framing = useRef<'auto' | 'preview' | 'fixed'>('auto');
  const [manual, setManual] = useState(false);
  const [cropReady, setCropReady] = useState(false);
  const [hint, setHint] = useState('');
  const [seconds, setSeconds] = useState(25);
  const [countdown, setCountdown] = useState(0);
  const [remaining, setRemaining] = useState(8);
  const [received, setReceived] = useState(0);
  const [lostTrack, setLostTrack] = useState(false);
  const [skipped, setSkipped] = useState(false);
  const [paused, setPaused] = useState(false);
  const [preview, setPreview] = useState('');
  const [phase, setPhase] = useState<'ready' | 'opening' | 'framing' | 'recording' | 'reading' | 'review' | 'error'>('ready');
  const [result, setResult] = useState('');
  const [options, setOptions] = useState<string[]>([]);
  const [ambiguous, setAmbiguous] = useState(false);
  useLayoutEffect(() => {
    const node = dialog.current!;
    node.showModal();
    return () => { capture.current?.abort(); node.close(); };
  }, []);
  const start = async (fixed = false) => {
    const control = new AbortController();
    capture.current = control;
    const { signal } = control;
    let streamOpened = false;
    let startupError = 'Could not open the camera. Check camera permission or open this chat in a local browser with camera access.';
    const fail = (error: unknown) => {
      if (signal.aborted) return;
      control.abort();
      const message = humanError(error).replace(/silent dictation/gi, 'Magic wand');
      const denied = error instanceof DOMException && error.name === 'NotAllowedError';
      setResult(denied && !streamOpened
        ? 'Camera access is blocked. Allow Camera for this site in your browser and for your browser in System Settings → Privacy & Security → Camera. Then try again.'
        : [startupError, message].filter(Boolean).join(' '));
      setRequest(undefined);
      setPhase('error');
    };
    framing.current = fixed ? 'preview' : 'auto';
    setManual(fixed);
    setCropReady(false);
    setHint('Looking for a face…');
    setCountdown(0);
    setRemaining(8);
    setReceived(0);
    setSeconds(25);
    setLostTrack(false);
    setSkipped(false);
    setPreview('');
    setRequest(undefined);
    setCorrection(undefined);
    const useVertex = vertex && info?.draftCorrectionAvailable;
    const excerpt = useVertex ? correctionExcerpt(chat?.messages ?? [], standalone ? topic : draft) : [];
    setPaused(false);
    setPhase('opening');
    try {
      // Ask from the click itself, before any asynchronous model loading.
      const stream = await navigator.mediaDevices.getUserMedia({ video: { facingMode: 'user', width: { ideal: 1920 }, height: { ideal: 1080 }, frameRate: { ideal: 30 } }, audio: false });
      streamOpened = true;
      const camera = video.current;
      const release = () => {
        signal.removeEventListener('abort', release);
        for (const track of stream.getTracks()) track.stop();
        if (camera) camera.srcObject = null;
      };
      if (signal.aborted || !camera) return release();
      signal.addEventListener('abort', release, { once: true });
      startupError = 'Could not load the face detector on this device.';
      const opening = window.setTimeout(() => fail(new Error('Startup timed out.')), 15000);
      signal.addEventListener('abort', () => clearTimeout(opening), { once: true });
      const detect = await loadFaceDetector();
      if (signal.aborted) return;
      startupError = 'Could not start the camera preview on this device.';
      camera.srcObject = stream;
      await camera.play();
      if (signal.aborted) return;
      startupError = 'Could not start the wand on your Runner.';
      const context = draft ? [Array.from(draft).slice(-500).join('')] : [];
      let id = '';
      for await (const update of api.streamSilent({ context }, { signal, timeoutMs: 90000 })) {
        if (signal.aborted) return;
        if (!id) {
          if (!update.id) throw new Error('Could not start the wand.');
          id = update.id;
          clearTimeout(opening);
          startupError = '';
          setPhase('framing');
          stop.current = streamFrames(camera, crop.current!, detect, signal, {
            countdown: setCountdown, remaining: setRemaining, gap: () => setSkipped(true),
            mode: () => framing.current, hint: setHint, seconds: setSeconds, ready: () => setCropReady(true),
          }, () => setPhase('recording'), paused => {
            setPaused(paused);
            if (paused) setLostTrack(true);
          }, async (frames, finish) => {
            await api.pushSilent({ id, frames, finish }, { signal, timeoutMs: 15000 });
            if (!signal.aborted && frames.length) setReceived(n => n + frames.length);
          }, () => {
            release();
            setPhase('reading');
          }, fail);
        }
        const choices = [...new Set([update.text, ...update.alternatives].map(word => word.trim()).filter(Boolean))];
        if (useVertex && choices.length) {
          const candidates = choices.slice(0, 4);
          setRequest(previous => previous && previous.candidates.length === candidates.length &&
            candidates.every((value, i) => value === previous.candidates[i]) ? previous : { candidates, context: excerpt });
        }
        if (!update.final) {
          if (update.text) setPreview(update.text);
          continue;
        }
        if (!choices.length) throw new Error('No words recognized. Try again with better lighting.');
        control.abort();
        setOptions(choices);
        setAmbiguous(update.ambiguous);
        setResult(update.ambiguous ? '' : choices[0]);
        setPhase('review');
        return;
      }
      throw new Error('The wand stopped before the result was ready.');
    } catch (error) { fail(error); }
  };
  const current = request && correction?.key === request ? correction : undefined;
  const original = phase === 'review' ? options[0] : preview;
  const words = useMemo(() => standalone ? draftVocabulary('', topic, []) : chatWords, [standalone, topic, chatWords]);
  const local = localWandSuggestion(original, words);
  const suggested = current?.text || local;
  const source = current?.text ? 'Vertex' : standalone ? 'Topic' : 'Conversation';
  const showCrop = (phase === 'recording' && !paused) || (phase === 'framing' && (manual || countdown > 0));
  return createPortal(<dialog ref={dialog} className="silent-dictation" aria-label="Magic wand" onCancel={onClose}>
    <strong>Magic wand</strong>
    <div className="wand-cue" data-live={phase === 'recording' && !paused}>
      <strong role="status">{phase === 'recording' ? (paused ? 'Video paused' : remaining > 6 ? 'Recording · Start now' : 'Recording')
        : phase === 'framing' && countdown ? `Get ready · ${countdown}`
        : phase === 'framing' ? 'Framing · Not recording'
        : phase === 'opening' ? 'Starting camera…'
        : phase === 'reading' ? 'Recording stopped'
        : phase === 'review' ? 'Review your result'
        : phase === 'error' ? 'Camera off' : 'Ready when you are'}</strong>
      {phase === 'recording' && <span>{remaining}s left</span>}
    </div>
    <div className="silent-framing" hidden={phase !== 'opening' && phase !== 'framing' && phase !== 'recording'}>
      <video ref={video} autoPlay playsInline muted className={showCrop ? 'tracking' : ''}/>
      {((phase === 'framing' && !showCrop) || (phase === 'recording' && paused)) && <span className="silent-guide" aria-hidden="true"/>}
      <canvas ref={crop} width={384} height={384} hidden={!showCrop} aria-label="Crop sent to your Runner"/>
    </div>
    <div className="wand-details">
      {phase === 'ready' && <p>Wait for the countdown. Start when you see “Recording”. Your device sends up to 8 seconds of cropped video without audio{draft && ' and the last 500 characters of your draft'} to your Runner. {standalone ? 'No message will be sent.' : 'You choose what goes into your draft.'}</p>}
      {(phase === 'ready' || phase === 'error') && <>
        {standalone && <label>Topic<input value={topic} maxLength={500} onChange={event => setTopic(event.target.value)} placeholder="Optional context"/></label>}
        {info?.draftCorrectionAvailable && <>
          <label><input type="checkbox" checked={vertex} onChange={event => setVertex(event.target.checked)}/>Use Vertex suggestions</label>
          {vertex && <small>Sends candidate words{standalone ? ' and the optional topic' : ', draft prose and up to four recent chat excerpts'} to Gemini. No video. Usage may incur charges.</small>}
        </>}
      </>}
      {phase === 'framing' && <>
        <p>{countdown ? 'Wait for “Recording” before you begin.' : manual ? 'Only the square will be sent. Keep your face inside it and other people out.' : hint}</p>
        <small>No video sent{!countdown && ` · ${seconds}s left to frame`}</small>
      </>}
      {phase === 'recording' && paused && <p>Return to the guide. This view stays on your device.</p>}
      {phase === 'recording' && <small>{received ? `${received} frames received` : 'Sending first frames…'}{!preview && received > 0 && ' · Waiting for preview…'}</small>}
      {received > 0 && (phase === 'review' || phase === 'error') && <small>
        {received} frames received · {manual ? 'Fixed view' : lostTrack ? 'Tracking interrupted' : 'No tracking pauses'}
      </small>}
      {skipped && <p>Some frames were skipped. Check the result.</p>}
      {phase === 'reading' && <p role="status">Working…</p>}
      {(phase === 'recording' || phase === 'reading') && preview && <p aria-live="polite"><strong>Preview</strong> {preview}</p>}
      {(phase === 'recording' || phase === 'reading') && suggested && <p aria-live="polite"><strong>{source}</strong> {suggested}</p>}
      {request && !current && <small role="status">Checking wording…</small>}
      {current?.failed && <small role="status">Vertex unavailable. Original words kept.</small>}
      {phase === 'error' && <p role="alert">{result}</p>}
      {phase === 'review' && <>
        <p>{ambiguous ? 'Choose a match or cancel.' : 'Choose a result.'}</p>
        {[...new Set([...options, suggested, result].filter(Boolean))].map(option =>
          <label key={option}><input type="radio" name="transcript" aria-label={option} checked={option === result} onChange={() => setResult(option)}/>
            <span>{option}{suggested && option === suggested && <small> · {source} suggestion</small>}{suggested && option === original && <small> · Original</small>}</span>
          </label>)}
      </>}
    </div>
    <footer>
      <button type="button" onClick={onClose}>Cancel</button>
      {(phase === 'ready' || phase === 'error') && <button type="button" onClick={() => start(true)}>Frame manually</button>}
      {phase === 'error' && <button type="button" className="primary" onClick={() => start()}>Try again</button>}
      {phase === 'ready' && <button type="button" className="primary" onClick={() => start()}>Start camera</button>}
      {phase === 'framing' && !countdown && <button type="button" className="primary" disabled={manual && !cropReady} onClick={() => {
        if (!manual) {
          framing.current = 'preview';
          setManual(true);
        } else {
          framing.current = 'fixed';
        }
      }}>{manual ? 'Start recording' : 'Frame manually'}</button>}
      {phase === 'recording' && <button type="button" className="primary" onClick={() => stop.current?.()}>Finish</button>}
      {phase === 'review' && <button type="button" className="primary" disabled={!result} onClick={() => onInsert(result)}>{standalone ? 'Keep result' : 'Insert into draft'}</button>}
    </footer>
  </dialog>, document.body);
}

// Sample independently of JPEG callback latency. Encode in capture order,
// then drain both queues before finishing.
function streamFrames(
  camera: HTMLVideoElement, canvas: HTMLCanvasElement, detect: Detect, signal: AbortSignal,
  framing: { gap(): void; countdown(value: number): void; remaining(value: number): void; mode(): 'auto' | 'preview' | 'fixed'; hint(message: string): void; seconds(value: number): void; ready(): void },
  onStart: () => void,
  onPause: (paused: boolean) => void,
  push: (frames: Uint8Array[], finish: boolean) => Promise<void>,
  onStop: () => void, fail: (error: unknown) => void,
) {
  // Detect and crop the same frozen frame. Only the preview canvas is encoded.
  const source = document.createElement('canvas');
  source.width = camera.videoWidth;
  source.height = camera.videoHeight;
  let track = steadyFaceTrack(source.width, source.height, framing.hint);
  const size = Math.floor(.8 * Math.min(source.width, source.height));
  const center = { x: Math.floor((source.width - size) / 2), y: Math.floor((source.height - size) / 2), size };
  const full = source.getContext('2d');
  const ctx = canvas.getContext('2d', { willReadFrequently: true });
  if (!full || !ctx || !source.width || !source.height) throw new Error('Camera video unavailable.');
  // Buffer up to three seconds while the local model loads.
  const upload = frameUpload({ signal, push, fail, batchSize: 5, maxBatch: 10, capacity: 75 });
  let started: number | undefined, countdownEnd: number | undefined, recordingEnd = 0;
  const frameUntil = performance.now() + 25000;
  const framingTimeout = () => fail(new Error('Framing timed out. Try again and choose Frame manually.'));
  let deadline = window.setTimeout(framingTimeout, 25000);
  let lastCrop = 0;
  const elapsedFrames = () => started === undefined ? 0 : Math.min(200, Math.round((performance.now() - started) / 40));
  let missingSince: number | undefined;
  let previous: Uint8Array | undefined;
  let capturing = true, count = 0;
  // Only cropped squares enter the queue. Reuse up to 16 buffers (~9 MiB)
  // to absorb a slow encoder without blocking the next camera sample.
  const free: HTMLCanvasElement[] = [];
  let pending = 0;
  let tail = Promise.resolve();
  const queueCrop = (repeats: number) => {
    const snapshot = free.pop() ?? document.createElement('canvas');
    if (snapshot.width !== canvas.width || snapshot.height !== canvas.height) {
      snapshot.width = canvas.width;
      snapshot.height = canvas.height;
    }
    const copy = snapshot.getContext('2d', { willReadFrequently: true });
    if (!copy) throw new Error('Could not copy the camera crop.');
    copy.drawImage(canvas, 0, 0);
    pending++;
    tail = tail.then(async () => {
      if (signal.aborted) return;
      const encode = (quality: number) => new Promise<Blob | null>(resolve => snapshot.toBlob(resolve, 'image/jpeg', quality));
      let blob = await encode(.92);
      if (blob && blob.size > 128 * 1024) blob = await encode(.8);
      if (!blob || blob.type !== 'image/jpeg' || blob.size > 128 * 1024) throw new Error('Could not encode camera video.');
      const frame = new Uint8Array(await blob.arrayBuffer());
      if (signal.aborted) return;
      const frames = Array<Uint8Array>(repeats).fill(previous ?? frame);
      frames.push(frame);
      if (!upload.enqueue(frames)) throw new Error('Video upload is too slow. Try a shorter phrase.');
      previous = frame;
    }).catch(fail).finally(() => {
      pending--;
      free.push(snapshot);
    });
  };
  const sample = () => {
    if (!capturing || signal.aborted) return;
    if (started !== undefined) framing.remaining(Math.max(0, Math.ceil((recordingEnd - performance.now()) / 1000)));
    let due = Math.min(199, elapsedFrames());
    if (due < count || pending >= 16) return;
    // Do not fabricate a long run of frozen frames after a browser stall.
    // Resume with the next live crop, keeping the original wall-clock limit.
    if (due - count > 2 && missingSince === undefined) {
      framing.gap();
      started = performance.now() - count * 40;
      due = count;
    }
    try {
      full.drawImage(camera, 0, 0, source.width, source.height);
      const mode = framing.mode();
      if (started === undefined) framing.seconds(Math.max(0, Math.ceil((frameUntil - performance.now()) / 1000)));
      const detection = mode === 'auto' ? detect(source) : undefined;
      const now = performance.now();
      const recovering = missingSince !== undefined && due - count >= 3;
      const box = detection ? track(detection.faces, detection.image, now, recovering) : center;
      // Detector misses are separate from encoder stalls. Keep the original
      // track and the eight-second deadline. Never switch to a fixed crop automatically.
      if (!box && missingSince !== undefined && now - missingSince >= 4000) {
        if (count >= 20) return stop();
        throw new Error('Camera lost track. Try Frame manually for a fixed view.');
      }
      if (!box) {
        if (countdownEnd !== undefined && now - lastCrop >= 160) {
          track = steadyFaceTrack(source.width, source.height, framing.hint);
          clearTimeout(deadline);
          deadline = window.setTimeout(framingTimeout, Math.max(0, frameUntil - now));
          countdownEnd = undefined;
          framing.countdown(0);
        }
        if (started !== undefined) {
          missingSince ??= now;
          if (due - count >= 3) onPause(true);
        }
        return;
      }
      if (missingSince !== undefined) {
        if (started !== undefined && due - count >= 3) {
          // Resume at the next frame, without padding the pause with frozen video.
          started = now - count * 40;
          due = count;
          onPause(false);
        }
        missingSince = undefined;
      }
      ctx.drawImage(source, box.x, box.y, box.size, box.size, 0, 0, canvas.width, canvas.height);
      // Manual preview is local until the person confirms the visible crop.
      if (mode === 'preview') {
        framing.ready();
        return;
      }
      // Count down locally. Only start the recording clock and uploads
      // once the first crop is encoded. Losing the crop resets the cue.
      if (started === undefined) {
        lastCrop = now;
        if (countdownEnd === undefined) {
          countdownEnd = now + 3000;
          clearTimeout(deadline);
          deadline = window.setTimeout(framingTimeout, Math.max(4000, frameUntil - now));
        }
        const left = Math.ceil((countdownEnd - now) / 1000);
        if (left > 0) {
          framing.countdown(left);
          return;
        }
      }
      queueCrop(due - count);
      if (started === undefined) {
        countdownEnd = undefined;
        started = performance.now();
        recordingEnd = started + 8000;
        clearTimeout(deadline);
        deadline = window.setTimeout(stop, 8000);
        onStart();
      }
      count = due + 1;
      if (count >= 200) stop();
    } catch (error) { fail(error); }
  };
  const cleanup = () => {
    capturing = false;
    clearInterval(interval);
    clearTimeout(deadline);
  };
  const stop = () => {
    if (!capturing) return;
    if (missingSince === undefined && elapsedFrames() - count > 2) framing.gap();
    cleanup();
    onStop();
    void tail.then(() => upload.finish());
  };
  const interval = window.setInterval(sample, 40);
  signal.addEventListener('abort', cleanup, { once: true });
  void sample();
  return stop;
}
