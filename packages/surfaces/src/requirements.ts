export const requirementLevels = ['must', 'should', 'may'] as const;
export interface Requirement {
  id: string;
  group: string;
  parent?: string;
  level: typeof requirementLevels[number];
  statement: string;
  rationale?: string;
  verifiedBy: string[];
}
export interface RequirementSet {
  schema: 'requirements.v1';
  problem: string;
  groups: { id: string; parent?: string; title: string }[];
  requirements: Requirement[];
  acceptanceCriteria: { id: string; expected: string; required: boolean }[];
}

// A table cell is one line: a pipe or a line break in the author's text would
// otherwise end the cell or the row.
const cell = (text: string) => text.replace(/\|/g, '\\|').replace(/\s*\n\s*/g, ' ').trim();


/** A flat list that nests by parent ID, in reading order: each row follows its parent, siblings keep their listed order. */
export function nested<T extends { id: string; parent?: string }>(rows: T[]) {
  const out: { row: T; depth: number }[] = [];
  const visit = (parent: string | undefined, depth: number) => {
    for (const row of rows) if ((row.parent || undefined) === parent) { out.push({ row, depth }); visit(row.id, depth + 1); }
  };
  visit(undefined, 0);
  return out;
}

/** A requirement set as a document: one table per group, nested groups as deeper headings and child requirements under their parent, then the criteria with the requirements each one verifies. */
export function requirementsMarkdown(set: RequirementSet) {
  const count = (level: string) => set.requirements.filter(r => r.level === level).length;
  const unverified = set.requirements.filter(r => !r.verifiedBy.length).length;
  const summary = requirementLevels.map(level => count(level) + ' ' + level).join(' · ')
    + (unverified ? ' · ' + unverified + ' not yet verified by a criterion' : '');
  const parts = ['## Problem\n\n' + set.problem, '## Requirements\n\n' + summary];
  // A group with no requirement anywhere beneath it has nothing to show.
  const parentOf = new Map(set.groups.map(g => [g.id, g.parent]));
  const shown = new Set<string>();
  for (const r of set.requirements) for (let id: string | undefined = r.group; id && !shown.has(id); id = parentOf.get(id)) shown.add(id);
  for (const { row: group, depth } of nested(set.groups)) {
    if (!shown.has(group.id)) continue;
    const heading = '#'.repeat(Math.min(3 + depth, 6)) + ' ' + group.id + '. ' + group.title;
    const rows = nested(set.requirements.filter(r => r.group === group.id));
    if (!rows.length) { parts.push(heading); continue; }
    const rationale = rows.some(({ row }) => row.rationale?.trim());
    const head = ['ID', 'Level', 'Requirement', ...(rationale ? ['Rationale'] : []), 'Verified by'];
    const body = rows.map(({ row: r, depth: d }) => ['↳ '.repeat(d) + r.id, r.level, cell(r.statement), ...(rationale ? [cell(r.rationale ?? '')] : []), r.verifiedBy.join(', ') || '—']);
    const table = [head, head.map(() => '---'), ...body].map(row => '| ' + row.join(' | ') + ' |').join('\n');
    parts.push(heading + '\n\n' + table);
  }
  if (set.acceptanceCriteria.length) {
    const head = ['ID', 'Expected', 'Required', 'Verifies'];
    const body = set.acceptanceCriteria.map(c => [c.id, cell(c.expected), c.required ? 'yes' : 'no',
      set.requirements.filter(r => r.verifiedBy.includes(c.id)).map(r => r.id).join(', ') || '—']);
    parts.push('## Acceptance criteria\n\n' + [head, head.map(() => '---'), ...body].map(row => '| ' + row.join(' | ') + ' |').join('\n'));
  }
  return parts.join('\n\n');
}
