import { useLayoutEffect, useRef, useState, type RefObject } from 'react';
import { createPortal } from 'react-dom';
import { Icon } from '../Icons';
import { useRunner } from '../RunnerContext';
import { humanError } from '../human-error';
import { mergeDictation } from './voice-model';

// Keep camera results outside the speech-command path. Even a transcript that
// says "send" is only text, and the draft is untouched until explicit insertion.
export function SilentDictation({ textarea, value, onCommit }: {
  textarea: RefObject<HTMLTextAreaElement | null>; value: string; onCommit(text: string): void;
}) {
  const { info } = useRunner();
  const available = info?.silentStreamAvailable && !!navigator.mediaDevices?.getUserMedia && typeof HTMLCanvasElement.prototype.toBlob === 'function';
  const [selection, setSelection] = useState<{ original: string; from: number; to: number }>();
  const pending = useRef<{ text: string; end: number } | undefined>(undefined);
  useLayoutEffect(() => {
    const caret = pending.current;
    pending.current = undefined;
    const box = textarea.current;
    if (box && caret?.text === value) {
      box.focus();
      box.setSelectionRange(caret.end, caret.end);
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
    <button type="button" className="icon-button" aria-label="Magic wand for silent dictation" title="Magic wand" onMouseDown={event => event.preventDefault()} onClick={open}><Icon name="wand"/></button>
    {selection && selection.original === value && <Capture draft={value} onClose={() => setSelection(undefined)} onInsert={words => {
      const merged = mergeDictation(value.slice(0, selection.from), value.slice(selection.to), words);
      pending.current = merged;
      setSelection(undefined);
      onCommit(merged.text);
    }}/>}
  </>;
}

function Capture({ draft, onClose, onInsert }: { draft: string; onClose(): void; onInsert(words: string): void }) {
  const { api } = useRunner();
  const dialog = useRef<HTMLDialogElement>(null);
  const video = useRef<HTMLVideoElement>(null);
  const capture = useRef<AbortController | null>(null);
  const stop = useRef<(() => void) | null>(null);
  const [preview, setPreview] = useState('');
  const [phase, setPhase] = useState<'ready' | 'opening' | 'recording' | 'reading' | 'review' | 'error'>('ready');
  const [result, setResult] = useState('');
  const [options, setOptions] = useState<string[]>([]);
  const [ambiguous, setAmbiguous] = useState(false);
  useLayoutEffect(() => {
    const node = dialog.current!;
    node.showModal();
    return () => { capture.current?.abort(); node.close(); };
  }, []);
  const start = async () => {
    const control = new AbortController();
    capture.current = control;
    const { signal } = control;
    const fail = (error: unknown) => {
      if (signal.aborted) return;
      control.abort();
      setResult(humanError(error));
      setPhase('error');
    };
    setPhase('opening');
    try {
      const stream = await navigator.mediaDevices.getUserMedia({ video: { facingMode: 'user', width: 480, height: 360, frameRate: 25 }, audio: false });
      const camera = video.current;
      const release = () => {
        signal.removeEventListener('abort', release);
        for (const track of stream.getTracks()) track.stop();
        if (camera) camera.srcObject = null;
      };
      if (signal.aborted || !camera) return release();
      signal.addEventListener('abort', release, { once: true });
      const opening = window.setTimeout(() => fail(new Error('The camera or recognizer took too long to start.')), 15000);
      signal.addEventListener('abort', () => clearTimeout(opening), { once: true });
      camera.srcObject = stream;
      await camera.play();
      if (signal.aborted) return;
      const context = draft ? [Array.from(draft).slice(-500).join('')] : [];
      let id = '';
      for await (const update of api.streamSilent({ context }, { signal, timeoutMs: 90000 })) {
        if (signal.aborted) return;
        if (!id) {
          if (!update.id) throw new Error('Could not start silent dictation.');
          id = update.id;
          clearTimeout(opening);
          stop.current = streamFrames(camera, signal, async (frames, finish) => {
            await api.pushSilent({ id, frames, finish }, { signal, timeoutMs: 15000 });
          }, () => {
            release();
            setPhase('reading');
          }, fail);
          setPhase('recording');
        }
        if (!update.final) {
          if (update.text) setPreview(update.text);
          continue;
        }
        const choices = [...new Set([update.text, ...update.alternatives].map(word => word.trim()).filter(Boolean))];
        if (!choices.length) throw new Error('No words recognized. Try again with better lighting.');
        control.abort();
        setOptions(choices);
        setAmbiguous(update.ambiguous);
        setResult(update.ambiguous ? '' : choices[0]);
        setPhase('review');
        return;
      }
      throw new Error('The recognizer stopped before returning a final transcript.');
    } catch (error) { fail(error); }
  };
  return createPortal(<dialog ref={dialog} className="silent-dictation" aria-label="Silent dictation" onCancel={onClose}>
    <strong>Silent dictation</strong>
    <video ref={video} autoPlay playsInline muted hidden={phase !== 'recording' && phase !== 'opening'}/>
    {phase === 'ready' && <p>Face the camera and mouth a short phrase. Your Runner streams up to 8 seconds of video without audio{draft && ' and the last 500 characters of your draft'} to the recognizer. Review the text before inserting it.</p>}
    {phase === 'opening' && <p role="status">Starting the camera and recognizer…</p>}
    {phase === 'recording' && <p role="status"><span className="voice-pill-dot"/> Streaming video only · 8 seconds maximum</p>}
    {phase === 'reading' && <p role="status">Reading lips…</p>}
    {(phase === 'recording' || phase === 'reading') && preview && <p aria-live="polite"><strong>Preview</strong> {preview}</p>}
    {phase === 'error' && <p role="alert">{result}</p>}
    {phase === 'review' && <>
      <p>{ambiguous ? 'Unsure what you said. Choose a match or cancel.' : 'Check the text before inserting it.'}</p>
      {options.map(option => <label key={option}><input type="radio" name="transcript" checked={option === result} onChange={() => setResult(option)}/>{option}</label>)}
    </>}
    <footer>
      <button type="button" onClick={onClose}>Cancel</button>
      {phase === 'ready' && <button type="button" className="primary" onClick={start}>Start camera</button>}
      {phase === 'recording' && <button type="button" className="primary" onClick={() => stop.current?.()}>Stop and transcribe</button>}
      {phase === 'review' && <button type="button" className="primary" disabled={!result} onClick={() => onInsert(result)}>Insert into draft</button>}
    </footer>
  </dialog>, document.body);
}

// Send small ordered batches while the camera runs. At most one encoding and one
// upload can be in flight. Stop capture immediately, then drain before finishing.
function streamFrames(
  camera: HTMLVideoElement, signal: AbortSignal,
  push: (frames: Uint8Array[], finish: boolean) => Promise<void>,
  onStop: () => void, fail: (error: unknown) => void,
) {
  const canvas = document.createElement('canvas');
  const scale = Math.min(480 / camera.videoWidth, 360 / camera.videoHeight, 1);
  canvas.width = Math.round(camera.videoWidth * scale);
  canvas.height = Math.round(camera.videoHeight * scale);
  const ctx = canvas.getContext('2d');
  if (!ctx || !canvas.width || !canvas.height) throw new Error('Camera video unavailable.');
  const pending: Uint8Array[] = [];
  const started = performance.now();
  const elapsedFrames = () => Math.min(200, Math.round((performance.now() - started) / 40));
  const tooSlow = () => fail(new Error('Camera frames dropped. Close other apps and try again.'));
  let previous: Uint8Array | undefined;
  let capturing = true, encoding = false, uploading = false, count = 0;
  const drain = async () => {
    if (uploading || signal.aborted) return;
    uploading = true;
    try {
      while (!signal.aborted && (pending.length >= 5 || (!capturing && pending.length))) {
        await push(pending.splice(0, 10), false);
      }
      if (!signal.aborted && !capturing && !encoding) await push([], true);
    } catch (error) { fail(error); }
    finally { uploading = false; }
  };
  const sample = async () => {
    if (!capturing || signal.aborted) return;
    // The recognizer interprets every frame as 40 ms. Repeat the previous frame for
    // small scheduling gaps, but never compress a long stall into one frame.
    const due = Math.min(199, elapsedFrames());
    if (due - count > 3) return tooSlow();
    if (encoding || due < count) return;
    encoding = true;
    try {
      // Allow for initial model loading, bounded to three seconds of video.
      if (pending.length + due - count >= 75) throw new Error('Video upload is too slow. Try a shorter phrase.');
      ctx.drawImage(camera, 0, 0, canvas.width, canvas.height);
      const blob = await new Promise<Blob | null>(resolve => canvas.toBlob(resolve, 'image/jpeg', 0.8));
      if (!blob || blob.type !== 'image/jpeg' || blob.size > 128 * 1024) throw new Error('Could not encode camera video.');
      const frame = new Uint8Array(await blob.arrayBuffer());
      if (signal.aborted) return;
      while (count < due) {
        pending.push(previous ?? frame);
        count++;
      }
      pending.push(frame);
      previous = frame;
      count++;
    } catch (error) { fail(error); }
    finally { encoding = false; }
    if (count >= 200 && capturing) stop();
    else void drain();
  };
  const cleanup = () => {
    capturing = false;
    clearInterval(interval);
    clearTimeout(deadline);
  };
  const stop = () => {
    if (!capturing) return;
    if (elapsedFrames() - count > 3) return tooSlow();
    cleanup();
    onStop();
    void drain();
  };
  const interval = window.setInterval(sample, 40);
  const deadline = window.setTimeout(stop, 8000);
  signal.addEventListener('abort', cleanup, { once: true });
  void sample();
  return stop;
}
