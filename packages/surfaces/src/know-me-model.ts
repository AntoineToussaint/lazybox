import type { CloneAnswerActivity, ClonePreference, CloneProfile } from '@lazybox/protocol';

/**
 * Know Me (the clone-me extension): the person's coding preferences as
 * items, in three sections, each with where it came from; and the log of the
 * routine questions it answered for them (EXTENSIONS.md, "Know Me").
 */
export const KNOW_ME_SECTIONS = [
  { id: 'style', title: 'Style', hint: 'How you like code written.' },
  { id: 'testing', title: 'Verification', hint: 'How you want work checked before an agent calls it done.' },
  { id: 'ask_when', title: 'Ask me about', hint: 'Decisions agents bring to you rather than make.' },
] as const;
export type KnowMeSection = typeof KNOW_ME_SECTIONS[number]['id'];

/** A section the Runner named, or Style for one it does not know. */
export const sectionOf = (section: string): KnowMeSection => KNOW_ME_SECTIONS.some(s => s.id === section) ? section as KnowMeSection : 'style';
export const sectionTitle = (section: string) => KNOW_ME_SECTIONS.find(s => s.id === sectionOf(section))!.title;

/** The conversation a learned preference came from. */
export type LearnedFrom = { collectionId: string; sessionId: string; conversationId: string; conversationTitle: string };

const same = (a: string, b: string) => a.trim().toLowerCase() === b.trim().toLowerCase();

export function preference(section: KnowMeSection, text: string, from?: LearnedFrom): ClonePreference {
  return { $typeName: 'lazybox.bench.v1.ClonePreference', id: '', section, text: text.trim(), source: from ? 'learned' : 'written', collectionId: from?.collectionId || '', sessionId: from?.sessionId || '', conversationId: from?.conversationId || '', conversationTitle: from?.conversationTitle || '', addedAtUnixMillis: 0n };
}

export const itemsIn = (items: readonly ClonePreference[], section: string) => items.filter(item => sectionOf(item.section) === section);

/** Whether the list already holds text, in any section. */
export const holds = (items: readonly ClonePreference[], text: string) => items.some(item => same(item.text, text));

/** The list with one more item; one line, and never twice. */
export function addPreference(items: readonly ClonePreference[], section: KnowMeSection, text: string, from?: LearnedFrom): ClonePreference[] {
  const line = text.replace(/\s*[\r\n]+\s*/g, ' ').trim();
  if (!line || holds(items, line)) return [...items];
  return [...items, preference(section, line, from)];
}

/** The list with item id's words changed; it keeps where it came from. Empty text removes it. */
export function editPreference(items: readonly ClonePreference[], id: string, text: string): ClonePreference[] {
  const line = text.replace(/\s*[\r\n]+\s*/g, ' ').trim();
  if (!line) return removePreference(items, id);
  return items.map(item => item.id === id ? { ...item, text: line } : item);
}

export const removePreference = (items: readonly ClonePreference[], id: string) => items.filter(item => item.id !== id);

/** Where an item came from, as its line says: "You wrote this", or the conversation it was learned from. */
export function provenance(item: Pick<ClonePreference, 'source' | 'conversationTitle' | 'sessionId'>): { text: string; open: boolean } {
  if (item.source !== 'learned') return { text: 'You wrote this', open: false };
  return { text: item.conversationTitle ? `Learned from “${item.conversationTitle}”` : 'Learned from a conversation', open: !!item.sessionId };
}

/** An answer to a question learning asked, as the preference it becomes. */
export const answerAsPreference = (question: string, answer: string) => [question.trim(), answer.trim()].filter(Boolean).join(' ');

/**
 * What "Don't answer this kind of question again" changes: the preference
 * the answer rested on goes, or the remembered answer it reused is
 * forgotten. Undefined when Know Me no longer uses either.
 */
export function stopAnswering(profile: Pick<CloneProfile, 'preferences' | 'rememberedAnswers'>, entry: Pick<CloneAnswerActivity, 'preferenceId' | 'rememberedId' | 'declined'>): { preferences: ClonePreference[]; forget: string[] } | undefined {
  if (entry.declined) return;
  if (entry.rememberedId && profile.rememberedAnswers.some(a => a.id === entry.rememberedId)) return { preferences: [...profile.preferences], forget: [entry.rememberedId] };
  if (entry.preferenceId && profile.preferences.some(p => p.id === entry.preferenceId)) return { preferences: removePreference(profile.preferences, entry.preferenceId), forget: [] };
  return;
}

/** What an entry of the log says Know Me did. */
export const activityOutcome = (entry: Pick<CloneAnswerActivity, 'declined' | 'answer'>) => entry.declined ? 'Left to you' : `Answered ${entry.answer}`;

/** The name a conversation shows for an answer Know Me gave (named Clone Me before). */
export const KNOW_ME = 'Know Me';
export const isKnowMeAnswer = (from?: string) => from === KNOW_ME || from === 'Clone Me';
