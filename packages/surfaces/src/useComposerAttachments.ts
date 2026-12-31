import { useLayoutEffect, useEffect, useRef, useState, type RefObject } from 'react';
import { DraftHistory } from './draft-history';
import { inheritKey } from './attachment-images';
import { admitFiles, insertText, moveItem, pastedTextFile, type AttachmentLimits, type RejectedFile } from './attachment-boxes';
import type { FileReference, ReviewDraft } from './view-state';

/** The draft state the boxes change, owned by the chat (useComposerDraft). */
type Draft = {
  draftSnippet: RefObject<{key: string; text: string} | undefined>;
  reviewDrafts: RefObject<ReviewDraft[]>;
  message: string; setMessage(text: string): void;
  files: File[]; setFiles(files: File[]): void;
  missingFiles: FileReference[]; setMissingFiles(files: FileReference[]): void;
  uncertainSend: string; setUncertainSend(id: string): void;
  sendAttempt: RefObject<unknown>;
  persistDraft(text: string, files: File[], missing: FileReference[], operationId?: string): void;
};

/**
 * The attachment boxes of a message being written: files chosen, dropped or
 * pasted, a large text paste as a box of its own, the error boxes of files
 * over a limit, and the box actions (remove, move, edit, insert inline, undo
 * a paste). The Runner's limits apply to every box alike: a pasted text is
 * one attachment.
 */
export function useComposerAttachments({ draft, limits, restoring, canAttach, textarea, sessionID, onError }: { draft: Draft; restoring: boolean; limits?: { maxFiles: number; maxFileBytes: bigint; maxMessageBytes: bigint }; canAttach: boolean; textarea: RefObject<HTMLTextAreaElement | null>; sessionID: string; onError(message: string): void }) {
  const { draftSnippet, reviewDrafts, message, setMessage, files, setFiles, missingFiles, setMissingFiles, uncertainSend, setUncertainSend, sendAttempt, persistDraft } = draft;
  const [rejected, setRejected] = useState<RejectedFile[]>([]);
  const history = useRef(new DraftHistory());
  const inputType = useRef('');
  const reset = () => { history.current = new DraftHistory(); inputType.current = ''; };
  useEffect(() => { setRejected([]); reset(); }, [sessionID]);
  useLayoutEffect(() => {
    if (restoring || uncertainSend) { reset(); return; }
    const node = textarea.current;
    history.current.record({ text: message, files, missing: missingFiles, rejected,
      snippet: draftSnippet.current, reviews: [...reviewDrafts.current],
      start: node?.selectionStart ?? message.length, end: node?.selectionEnd ?? message.length }, performance.now(), inputType.current);
    inputType.current = '';
  }, [message, files, missingFiles, rejected, restoring, uncertainSend, textarea]);
  const undo = (redo: boolean) => {
    const step = history.current.move(redo);
    if (step === undefined) return false;
    if (!step) return true;
    sendAttempt.current = null;
    onError('');
    draftSnippet.current = step.snippet; reviewDrafts.current = [...(step.reviews ?? [])];
    setMessage(step.text); setFiles(step.files); setMissingFiles(step.missing); setRejected(step.rejected);
    persistDraft(step.text, step.files, step.missing);
    const node = textarea.current;
    if (node) {
      node.value = step.text;
      node.focus({ preventScroll: true });
      node.setSelectionRange(step.start, step.end);
    }
    return true;
  };
  const bounds: AttachmentLimits | undefined = limits && { maxFiles: limits.maxFiles, maxFileBytes: Number(limits.maxFileBytes), maxMessageBytes: Number(limits.maxMessageBytes) };
  // A changed set of files is a new message: a retry of the last send no longer applies.
  const changed = (next: File[], missing = missingFiles, text = message) => { history.current.rememberSelection(textarea.current); setFiles(next); setUncertainSend(''); sendAttempt.current = null; persistDraft(text, next, missing); };
  const caret = (at: number) => requestAnimationFrame(() => { const node = textarea.current; if (node) { node.focus(); node.setSelectionRange(at, at); } });

  /** Files chosen, dropped or pasted: those that fit are attached, the rest become error boxes. */
  const select = (selected: FileList | File[] | null, text = message) => {
    if (!bounds) return false;
    history.current.rememberSelection(textarea.current);
    const incoming = Array.from(selected || []);
    // A file a reloaded draft names, chosen again, takes its place.
    const remaining = [...missingFiles];
    let fresh = false;
    for (const file of incoming) {
      const index = remaining.findIndex(saved => saved.name === file.name && saved.size === file.size && saved.lastModified === file.lastModified);
      if (index >= 0) remaining.splice(index, 1); else fresh = true;
    }
    // Different client files can share a name, size, and modification time.
    // Keep the selected bytes; the Runner deduplicates by content.
    const { accepted, rejected: over } = admitFiles([...files, ...remaining], incoming, bounds);
    setRejected(current => [...current, ...over]);
    if (!accepted.length && remaining.length === missingFiles.length) { if (text !== message) persistDraft(text, files, remaining); return false; }
    const next = [...files, ...accepted];
    if (fresh) { setUncertainSend(''); sendAttempt.current = null; }
    setFiles(next); setMissingFiles(remaining); onError(''); persistDraft(text, next, remaining, fresh ? '' : uncertainSend);
    return accepted.length === incoming.length;
  };

  /**
   * A large text paste as a box; false leaves the paste to the message box
   * (the conversation takes no file now, or one more would cross a limit).
   */
  const pasteText = (text: string, start: number, end: number): boolean => {
    if (!bounds || !canAttach) return false;
    const file = pastedTextFile(text);
    if (admitFiles([...files, ...missingFiles], [file], bounds).rejected.length) return false;
    // Undo the automatic boxing first, then undo the paste itself.
    history.current.rememberSelection(textarea.current);
    const inline = insertText(message, text, start, end);
    history.current.record({ text: inline.message, files, missing: missingFiles, rejected,
      snippet: draftSnippet.current, reviews: [...reviewDrafts.current],
      start: inline.caret, end: inline.caret }, performance.now());
    changed([...files, file]);
    return true;
  };

  /** A box's text put in the message at the caret, instead of attached. */
  const inline = (index: number, text: string) => {
    const node = textarea.current;
    const { message: next, caret: at } = insertText(message, text, node?.selectionStart ?? message.length, node?.selectionEnd ?? message.length);
    setMessage(next); changed(files.filter((_, i) => i !== index), missingFiles, next); caret(at);
  };

  return {
    files, rejected, select, pasteText, undo, inline,
    noteInput: (type: string) => { inputType.current = type; },
    remove: (index: number) => { changed(files.filter((_, i) => i !== index)); textarea.current?.focus({ preventScroll: true }); },
    move: (from: number, to: number) => changed(moveItem(files, from, to)),
    replace: (index: number, file: File) => {
      if (!bounds) return false;
      const others = files.filter((_, position) => position !== index);
      const { rejected: over } = admitFiles([...others, ...missingFiles], [file], bounds);
      if (over.length) { setRejected(current => [...current, ...over]); return false; }
      inheritKey(files[index], file);
      changed(files.map((current, i) => i === index ? file : current));
      return true;
    },
    dismiss: (index: number) => setRejected(current => current.filter((_, i) => i !== index)),
    /** After a send: the error boxes went with the message that left them out. */
    clearRejected: () => { setRejected([]); reset(); },
  };
}

export type ComposerAttachments = ReturnType<typeof useComposerAttachments>;
