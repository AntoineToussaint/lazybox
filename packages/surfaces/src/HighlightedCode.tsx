import { memo, useMemo } from 'react';
import { highlightCode } from './syntax-highlight';
import './syntax-highlight.css';

export const HighlightedCode = memo(function HighlightedCode({ text, language }: { text: string; language?: string }) {
  const html = useMemo(() => highlightCode(text, language), [text, language]);
  return html === undefined ? <code>{text}</code> : <code dangerouslySetInnerHTML={{ __html: html }}/>;
});
