import type { LessonProposal } from '@lazybox/protocol';

/**
 * Lessons (Compound Engineering; EXTENSIONS.md): a review's lessons.v1
 * report (runner/artifacts/lessons.go) read as a document, and the Learning
 * inbox's wording. The Runner validates every version; this only renders.
 */

export type LessonsJson = {
  schema: 'lessons.v1';
  outcome: 'proposals' | 'no-lessons' | 'in-progress';
  summary?: string;
  proposals: {
    id: string; title: string; scope: 'repository' | 'personal';
    target?: { path: string; new?: boolean }; section?: string;
    edit: { find?: string; text: string }; rationale?: string;
    evidence: { quote: string; conversation: string; turn?: number }[];
  }[];
};

export const SECTION_LABEL: Record<string, string> = { style: 'Coding style', verification: 'Verification', ask: 'Ask me about' };
/** What a review without a proposal to decide came to (LessonReviewResult.outcome). */
export const OUTCOME_LABEL: Record<string, string> = { 'no-lessons': 'Reviewed: no new lessons', 'in-progress': 'Review in progress', failed: 'Review failed', legacy: 'Older report' };
export const STATUS_LABEL: Record<string, string> = { pending: 'Pending', accepted: 'Accepted', rejected: 'Rejected', applied: 'Applied' };

const fence = (text: string) => {
  const longest = Math.max(2, ...(text.match(/`+/g) || []).map(run => run.length));
  return '`'.repeat(longest + 1);
};
const block = (text: string, language = 'markdown') => { const f = fence(text); return `${f}${language}\n${text.replace(/\n$/, '')}\n${f}`; };
const quote = (text: string) => text.trim().split('\n').map(line => `> ${line}`).join('\n');

/** Where a lesson goes: its file within the repository, or the profile section. */
export function lessonWhere(p: { scope: string; path?: string; section?: string; newFile?: boolean }): string {
  if (p.scope === 'personal') return SECTION_LABEL[p.section || ''] || p.section || '';
  return `${p.path}${p.newFile ? ' (new file)' : ''}`;
}

/** A lessons.v1 report as Markdown: its summary, then each proposal with its exact edit and evidence. */
export function lessonsMarkdown(doc: LessonsJson): string {
  const lines: string[] = [];
  if (doc.outcome === 'no-lessons') lines.push('**Reviewed: no new lessons.**');
  if (doc.outcome === 'in-progress') lines.push('**Review in progress.**');
  if (doc.summary) lines.push('', doc.summary);
  for (const p of doc.proposals) {
    lines.push('', `## ${p.title}`, '', `*${p.scope === 'personal' ? 'About you' : 'This repository'}* · ${lessonWhere({ scope: p.scope, path: p.target?.path, section: p.section, newFile: p.target?.new })}`);
    if (p.edit.find) lines.push('', 'Replace:', '', block(p.edit.find), '', 'With:');
    else if (p.scope === 'repository') lines.push('', p.target?.new ? 'New file:' : 'Add:');
    lines.push('', block(p.edit.text));
    if (p.rationale) lines.push('', p.rationale);
    lines.push('', '**Evidence**');
    for (const e of p.evidence) lines.push('', quote(e.quote), '', `— conversation \`${e.conversation}\`${e.turn ? `, turn ${e.turn}` : ''}`);
  }
  return lines.join('\n').replace(/^\n+/, '');
}

/** The exact edit as text to copy: the file, then the change. */
export function copyableEdit(p: Pick<LessonProposal, 'scope' | 'path' | 'newFile' | 'section' | 'find' | 'text'>): string {
  const where = lessonWhere(p);
  if (p.find) return `${where}\n\nReplace:\n${p.find}\n\nWith:\n${p.text}\n`;
  return `${where}\n\n${p.scope === 'repository' ? (p.newFile ? 'New file:\n' : 'Add at the end:\n') : ''}${p.text}\n`;
}

/** Repository lessons that can go into one pull request: pending or accepted ones of the same reviewed repository folder. */
export function applicable(p: Pick<LessonProposal, 'scope' | 'status'>): boolean {
  return p.scope === 'repository' && (p.status === 'pending' || p.status === 'accepted');
}
