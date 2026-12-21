import { useEffect, useRef, useState, type RefObject } from 'react';
import { Icon } from '../Icons';
import type { TranscriptMessage } from '../transcript-model';
import { draftVocabulary, suggestCorrection, type Correction } from './draft-correction';

export function DraftCorrection({ value, workspace, title, messages, textarea, listening, onChange }: {
  value: string; workspace: string; title: string; messages: readonly TranscriptMessage[];
  textarea: RefObject<HTMLTextAreaElement | null>; listening: boolean; onChange(text: string): void;
}) {
  // Streaming replies should neither restart the typing timer nor move a
  // suggestion while the person is deciding. Sample context at the pause.
  const context = useRef({ workspace, title, messages });
  useEffect(() => { context.current = { workspace, title, messages }; }, [workspace, title, messages]);
  const [preview, setPreview] = useState<{ draft: string; edit: Correction }>();
  const [applied, setApplied] = useState<{ draft: string; edit: Correction }>();
  const [dismissed, setDismissed] = useState<string>();
  useEffect(() => {
    if (applied && applied.draft !== value) setApplied(undefined);
    if (dismissed !== undefined && dismissed !== value) setDismissed(undefined);
  }, [value, applied, dismissed]);
  useEffect(() => {
    setPreview(undefined);
    if (!value || value === dismissed || value === applied?.draft) return;
    const timer = window.setTimeout(() => {
      const { workspace, title, messages } = context.current;
      const edit = suggestCorrection(value, draftVocabulary(workspace, title, messages));
      if (edit) setPreview({ draft: value, edit });
    }, 300);
    return () => window.clearTimeout(timer);
  }, [value, dismissed, applied]);

  const undo = applied?.draft === value;
  const edit = undo ? applied.edit : preview?.draft === value ? preview.edit : undefined;
  if (!edit || dismissed === value) return null;
  function replace(change: Correction) {
    const { start, original, replacement } = change;
    const box = textarea.current;
    if (!box || box.value !== value || box.disabled || listening) return;
    box.focus({ preventScroll: true });
    box.setRangeText(undo ? original : replacement, start, start + (undo ? replacement : original).length, 'preserve');
    setPreview(undefined);
    setApplied(undo ? undefined : { draft: box.value, edit: change });
    if (undo) setDismissed(box.value);
    onChange(box.value);
  }
  return <div className="draft-correction" role="group" aria-label="Context correction">
    <Icon name="sparkle" size={15}/>
    <span className="draft-edit" aria-live="polite"><del>{edit.original}</del> → <ins>{edit.replacement}</ins></span>
    <small>{undo ? 'Applied' : edit.source}</small>
    <button type="button" disabled={listening} onClick={() => replace(edit)}>{undo ? 'Undo' : 'Apply'}</button>
    <button type="button" className="text-button" onClick={() => {
      if (undo) setApplied(undefined);
      else setDismissed(value);
      textarea.current?.focus({ preventScroll: true });
    }}>{undo ? 'Done' : 'Dismiss'}</button>
  </div>;
}
