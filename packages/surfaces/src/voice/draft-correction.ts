import type { TranscriptMessage } from '../transcript-model';

export type Correction = { start: number; original: string; replacement: string; source: string };

// One typo, including a transposition. Longer substitutions are too noisy
// outside an established phrase.
function near(a: string, b: string) {
  if (Math.abs(a.length - b.length) > 1) return false;
  if (a.length > b.length) return near(b, a);
  let i = 0;
  while (i < a.length && a[i] === b[i]) i++;
  if (a.length < b.length) return a.slice(i) === b.slice(i + 1);
  return a.slice(i + 1) === b.slice(i + 1) ||
    (a[i] === b[i + 1] && a[i + 1] === b[i] && a.slice(i + 2) === b.slice(i + 2));
}

// Keep the vocabulary small and local to this conversation. Ignore code,
// paths, mentions, URLs, slash commands and identifiers in the draft.
const token = /```[\s\S]*?(?:```|$)|`[^`\n]*(?:`|$)|\S+/gu;
function prose(text: string) {
  return Array.from(text.matchAll(token), match => {
    const raw = match[0];
    const word = raw.replace(/[.,!?;:]+$/, '');
    return { word, key: word.toLowerCase(), start: match.index!, plain: /^\p{L}{1,40}$/u.test(word) };
  });
}

export function draftVocabulary(workspace: string, title: string, messages: readonly TranscriptMessage[]) {
  const words = new Map<string, { spelling: string; source: string; after: Set<string> }>();
  function add(text: string, source: string) {
    let previous = '';
    for (const { word, key, plain } of prose(text.slice(0, 1800))) {
      if (!plain) { previous = ''; continue; }
      if (key.length >= 5 && !words.has(key)) words.set(key, { spelling: word, source, after: new Set() });
      if (previous) words.get(key)?.after.add(previous);
      previous = key;
    }
  }
  add('Lazybox', 'App name');
  add(workspace, 'Workspace');
  add(title, 'Conversation title');
  for (const message of messages.slice(-12).reverse()) {
    if (!message.origin && !message.command && (message.type === 'operation_accepted' || message.type === 'message_delta')) {
      add(message.text, 'Recent conversation');
    }
  }
  return words;
}

export function suggestCorrection(text: string, words: ReturnType<typeof draftVocabulary>): Correction | undefined {
  if (text.length > 2000 || /^\s*[/!$]/.test(text)) return;
  let previous = '';
  for (const { word, key, plain, start } of prose(text)) {
    if (!plain) { previous = ''; continue; }
    const prior = previous;
    previous = key;
    if (word.length < 5 || words.has(key) || !/^\p{Lu}?\p{Ll}+$/u.test(word)) continue;
    let best: Correction | undefined, score = 0;
    for (const [candidate, entry] of words) {
      if (Math.abs(candidate.length - key.length) > 1) continue;
      const phrase = entry.after.has(prior);
      // Allow two substitutions in a known phrase, e.g. "run desks" → "run tests".
      const close = near(key, candidate);
      if (!close && !(phrase && candidate.length === key.length &&
        [...key].filter((letter, i) => letter !== candidate[i]).length <= 2)) continue;
      const rank = (phrase ? 2 : 0) + Number(close);
      if (rank < score) continue;
      if (rank === score) { best = undefined; continue; }
      score = rank;
      const replacement = entry.spelling === candidate && word !== key
        ? candidate[0].toUpperCase() + candidate.slice(1) : entry.spelling;
      best = { start, original: word, replacement, source: entry.source };
    }
    if (best) return best;
  }
}

// Snapshot only recent conversational prose on explicit opt-in. Omit tool
// results, commands, code blocks, links, paths and identifier-like tokens.
export function correctionExcerpt(messages: readonly TranscriptMessage[], draft: string) {
  const lines: string[] = [];
  for (const message of messages.slice(-12)) {
    if (!message.origin && !message.command && (message.type === 'operation_accepted' || message.type === 'message_delta')) {
      lines.push(message.text);
    }
  }
  return [...lines.slice(-4), draft].map(text => {
    const words = prose(text.slice(0, 4000)).filter(token => token.plain).map(token => token.word);
    return Array.from(words.join(' ')).slice(-500).join('').trim();
  }).filter(Boolean);
}

export function localWandSuggestion(original: string, vocabulary: ReturnType<typeof draftVocabulary>) {
  const edit = suggestCorrection(original, vocabulary);
  if (!edit) return '';
  return original.slice(0, edit.start) + edit.replacement + original.slice(edit.start + edit.original.length);
}
