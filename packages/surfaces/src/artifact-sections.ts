import { structuredMarkdown } from './artifact-model';

// Source lines let the reader group the generated fields without mistaking a
// heading written by the author inside a requirement for a new schema field.
export type ArtifactSection = { line: number; field: string; label: string; count?: number };

export function typedFieldDocument(fields: Record<string, unknown>) {
  const spec = fields.schema === 'spec.v1' || fields.schema === 'spec.v2';
  const report = fields.schema === 'report.v1';
  const notes = fields.schema === 'notes.v1';
  if (!spec && !report && !notes && fields.schema !== 'plan.v1') return;
  const reportFields = [['findings', 'Findings'], ['verificationGaps', 'Verification gaps'], ['evidence', 'Evidence'], ['scope', 'Scope']];
  // Fall back to the generic projection rather than lose an unfamiliar field.
  const layout = notes ? [['topic', 'Topic'], ['entries', 'Entries']] : report ? reportFields : spec
    ? [['problem', 'Problem'], ['requirements', 'Requirements'], ['acceptanceCriteria', 'Acceptance criteria']]
    : [['goal', 'Goal'], ['steps', 'Steps'], ['completionChecks', 'Completion checks']];
  if (typeof fields.executiveSummary === 'string') layout.unshift(['executiveSummary','Executive summary']);
  if (Object.keys(fields).some(k => k !== 'schema' && !layout.some(([name]) => name === k))) return;
  const sections: ArtifactSection[] = [];
  const parts: string[] = [];
  let line = 1;
  for (const [field, label] of layout) {
    const value = fields[field];
    if (report && (value === undefined || (Array.isArray(value) && !value.length))) continue;
    if (typeof value !== 'string' && !Array.isArray(value)) return;
    // A note entry owns its continuation lines, including blank lines,
    // lists and fenced code. Keep each inside its own Markdown list item.
    const part = notes && field === 'entries' && Array.isArray(value) && value.every(item => typeof item === 'string')
      && value.some(item => /[\r\n]/.test(item))
      ? '## ' + label + '\n\n' + value.map(item => '- ' + item.replace(/\r\n?|\n/g, '\n  ')).join('\n\n')
      : field === 'steps' && Array.isArray(value)
      ? '## ' + label + '\n\n' + value.map((step, i) => `${i + 1}. ${step}`).join('\n')
      : structuredMarkdown({ [field]: value });
    sections.push({ field, label, line, ...(report && Array.isArray(value) ? {count:value.length} : {}) });
    parts.push(part);
    line += part.split('\n').length + 1;
  }
  return { markdown: parts.join('\n\n'), sections };
}
