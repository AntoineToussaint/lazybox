import { createContext, useContext, useLayoutEffect, useMemo, useRef } from 'react';
import type { Snippet } from '@lazybox/protocol';
import { CardBox } from './AttachmentBox';
import './snippet-prompt.css';

export const PromptSnippets = createContext<readonly Snippet[]>([]);

/** Recognize verbatim catalog entries, keeping surrounding words in their original order. */
export function useSnippetParts(text: string, draftId?: string) {
  const entries = useContext(PromptSnippets);
  const previous = useRef<{ id: string; text: string; ranges: {start: number; end: number; key: string}[] } | undefined>(undefined);
  const parts = useMemo(() => {
    // An insertion immediately beside an existing chip still leaves that chip
    // intact. Preserve only spans wholly outside the changed portion.
    const known = new Map<number,string>();
    const old = previous.current;
    if (draftId && old?.id === draftId) {
      let prefix = 0, suffix = 0;
      const limit = Math.min(text.length, old.text.length);
      while (prefix < limit && text[prefix] === old.text[prefix]) prefix++;
      while (suffix < limit-prefix && text[text.length-1-suffix] === old.text[old.text.length-1-suffix]) suffix++;
      for (const range of old.ranges) {
        if (range.end <= prefix) known.set(range.start, range.key);
        else if (range.start >= old.text.length-suffix) known.set(range.start+text.length-old.text.length, range.key);
      }
    }
    const parts: (string | Snippet)[] = [];
    let start = 0;
    while (start < text.length) {
      let best: Snippet | undefined;
      let at = text.length;
      for (const entry of entries) {
        if (!entry.body.trim()) continue;
        let index = text.indexOf(entry.body, start);
        while (index >= 0) {
          const end = index + entry.body.length;
          if (known.get(index) === entry.key) break;
          if ((index === 0 || /\s/u.test(text[index - 1])) && (end === text.length || /\s/u.test(text[end]))) break;
          index = text.indexOf(entry.body, index + 1);
        }
        if (index >= 0 && (index < at || (index === at && entry.body.length > (best?.body.length ?? 0)))) {
          best = entry;
          at = index;
        }
      }
      if (!best) break;
      if (at > start) parts.push(text.slice(start, at));
      parts.push(best);
      start = at + best.body.length;
    }
    if (!parts.length) return undefined;
    if (start < text.length) parts.push(text.slice(start));
    return parts;
  }, [entries, text, draftId]);
  useLayoutEffect(() => {
    if (!draftId || !parts) { previous.current = undefined; return; }
    let offset = 0;
    const ranges = parts.flatMap(part => {
      const start = offset;
      offset += typeof part === 'string' ? part.length : part.body.length;
      return typeof part === 'string' ? [] : [{start, end: offset, key: part.key}];
    });
    previous.current = {id:draftId, text, ranges};
  }, [draftId, text, parts]);
  return parts;
}

export function SnippetChip({ snippet, draft = false, onRemove, disabled }: { snippet: Snippet; draft?: boolean; onRemove?(): void; disabled?: boolean }) {
  return <span className="prompt-snippet"><CardBox icon="snippets" variant={draft ? 'composer' : 'sent'} title={snippet.key}
    subtitle="Snippet" label={`Preview snippet ${snippet.key}`} interactive clickPreviewOnly onRemove={onRemove} disabled={disabled} removeLabel={`Remove snippet ${snippet.key}`} previewSize={{ width: 440, height: 320 }}
    preview={<div className="prompt-snippet-preview"><strong>{snippet.key}</strong><p>{snippet.body}</p></div>}/></span>;
}
