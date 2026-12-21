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
  const available = info?.silentDictationAvailable && !!navigator.mediaDevices?.getUserMedia && typeof MediaRecorder !== 'undefined';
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
    {selection && selection.original === value && <Capture onClose={() => setSelection(undefined)} onInsert={words => {
      const merged = mergeDictation(value.slice(0, selection.from), value.slice(selection.to), words);
      pending.current = merged;
      setSelection(undefined);
      onCommit(merged.text);
    }}/>}
  </>;
}

function Capture({ onClose, onInsert }: { onClose(): void; onInsert(words: string): void }) {
  const { api } = useRunner();
  const dialog = useRef<HTMLDialogElement>(null);
  const video = useRef<HTMLVideoElement>(null);
  const capture = useRef<AbortController | null>(null);
  const recorder = useRef<MediaRecorder | null>(null);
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
      const format = ['video/webm;codecs=vp8', 'video/webm', 'video/mp4']
        .find(type => MediaRecorder.isTypeSupported?.(type));
      if (!format) throw new Error('This browser cannot record WebM or MP4 video. Try another browser.');
      const stream = await navigator.mediaDevices.getUserMedia({ video: { facingMode: 'user', width: 640, height: 480, frameRate: 25 }, audio: false });
      const release = () => stream.getTracks().forEach(track => track.stop());
      if (signal.aborted) return release();
      signal.addEventListener('abort', release, { once: true });
      video.current!.srcObject = stream;
      const recording = new MediaRecorder(stream, { mimeType: format, videoBitsPerSecond: 1500000 });
      const chunks: Blob[] = [];
      recorder.current = recording;
      recording.ondataavailable = event => chunks.push(event.data);
      recording.onerror = () => fail(new Error('Camera recording failed.'));
      recording.onstop = async () => {
        clearTimeout(timer);
        signal.removeEventListener('abort', stop);
        recorder.current = null;
        if (signal.aborted) return;
        signal.removeEventListener('abort', release);
        release();
        if (video.current) video.current.srcObject = null;
        setPhase('reading');
        try {
          // Some browsers clear recorder.mimeType when recording stops.
          const mimeType = chunks.find(chunk => chunk.type)?.type || recording.mimeType || format;
          const clip = new Blob(chunks);
          chunks.length = 0;
          if (!clip.size) throw new Error('Empty video. Try a longer phrase.');
          if (clip.size > 3 * 1024 * 1024) throw new Error('Video too large. Try a shorter phrase.');
          const bytes = new Uint8Array(await clip.arrayBuffer());
          if (signal.aborted) return;
          const response = await api.recognizeSilent({ video: bytes, mimeType }, { signal, timeoutMs: 120000 });
          if (signal.aborted) return;
          const choices = [...new Set([response.text, ...response.alternatives].map(word => word.trim()).filter(Boolean))];
          if (!choices.length) throw new Error('No words recognized. Try again with better lighting.');
          setOptions(choices);
          setAmbiguous(response.ambiguous);
          setResult(response.ambiguous ? '' : choices[0]);
          setPhase('review');
        } catch (error) { fail(error); }
      };
      recording.start();
      setPhase('recording');
      const stop = () => { if (recording.state !== 'inactive') recording.stop(); };
      const timer = window.setTimeout(stop, 8000);
      signal.addEventListener('abort', stop, { once: true });
    } catch (error) { fail(error); }
  };
  return createPortal(<dialog ref={dialog} className="silent-dictation" aria-label="Silent dictation" onCancel={onClose}>
    <strong>Silent dictation</strong>
    <video ref={video} autoPlay playsInline muted hidden={phase !== 'recording'}/>
    {phase === 'ready' && <p>Face the camera and mouth a short phrase. Your Runner receives up to 8 seconds of camera video without audio and processes it with its configured recognizer. Review the text before inserting it.</p>}
    {phase === 'opening' && <p role="status">Waiting for camera access…</p>}
    {phase === 'recording' && <p role="status"><span className="voice-pill-dot"/> Recording video only · 8 seconds maximum</p>}
    {phase === 'reading' && <p role="status">Reading lips…</p>}
    {phase === 'error' && <p role="alert">{result}</p>}
    {phase === 'review' && <>
      <p>{ambiguous ? 'Unsure what you said. Choose a match or cancel.' : 'Check the text before inserting it.'}</p>
      {options.map(option => <label key={option}><input type="radio" name="transcript" checked={option === result} onChange={() => setResult(option)}/>{option}</label>)}
    </>}
    <footer>
      <button type="button" onClick={onClose}>Cancel</button>
      {phase === 'ready' && <button type="button" className="primary" onClick={start}>Start camera</button>}
      {phase === 'recording' && <button type="button" className="primary" onClick={() => recorder.current?.stop()}>Stop and transcribe</button>}
      {phase === 'review' && <button type="button" className="primary" disabled={!result} onClick={() => onInsert(result)}>Insert into draft</button>}
    </footer>
  </dialog>, document.body);
}
