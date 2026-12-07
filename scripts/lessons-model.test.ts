import { test } from 'node:test';
import assert from 'node:assert/strict';
import { applicable, copyableEdit, lessonsMarkdown, lessonWhere } from '../packages/surfaces/src/lessons-model.ts';

test('a lessons.v1 report reads as a document: each proposal, its exact edit and its evidence', () => {
  const md = lessonsMarkdown({ schema: 'lessons.v1', outcome: 'proposals', summary: 'The gate was missed twice.', proposals: [
    { id: 'gate', title: 'Run the gate', scope: 'repository', target: { path: 'api/AGENTS.md' }, edit: { find: 'Run make check.', text: 'Run make check-release.' }, rationale: 'Twice.', evidence: [{ quote: 'Use check-release.\nAlways.', conversation: 'c1', turn: 7 }] },
    { id: 'tables', title: 'Table-driven tests', scope: 'personal', section: 'style', edit: { text: 'I prefer table-driven tests.' }, evidence: [{ quote: 'Make them table-driven.', conversation: 'c2' }] },
  ] });
  assert.match(md, /^The gate was missed twice\./);
  assert.match(md, /## Run the gate\n\n\*This repository\* · api\/AGENTS\.md\n\nReplace:\n\n```markdown\nRun make check\.\n```\n\nWith:\n\n```markdown\nRun make check-release\.\n```/);
  assert.match(md, /> Use check-release\.\n> Always\.\n\n— conversation `c1`, turn 7/);
  assert.match(md, /\*About you\* · Coding style/);
  assert.match(md, /— conversation `c2`$/);
});

test('no lessons, and a review under way, are said, never blank', () => {
  assert.equal(lessonsMarkdown({ schema: 'lessons.v1', outcome: 'no-lessons', proposals: [] }), '**Reviewed: no new lessons.**');
  assert.match(lessonsMarkdown({ schema: 'lessons.v1', outcome: 'in-progress', summary: 'Under way.', proposals: [] }), /^\*\*Review in progress\.\*\*\n\nUnder way\./);
});

test('an edit to copy names its file and the exact change; a fenced edit keeps its own fences', () => {
  assert.equal(copyableEdit({ scope: 'repository', path: 'api/AGENTS.md', newFile: false, section: '', find: '', text: '- Rule.' }), 'api/AGENTS.md\n\nAdd at the end:\n- Rule.\n');
  assert.equal(copyableEdit({ scope: 'repository', path: 'api/AGENTS.md', newFile: false, section: '', find: 'old', text: 'new' }), 'api/AGENTS.md\n\nReplace:\nold\n\nWith:\nnew\n');
  assert.equal(lessonWhere({ scope: 'repository', path: 'api/x/AGENTS.md', newFile: true }), 'api/x/AGENTS.md (new file)');
  assert.match(lessonsMarkdown({ schema: 'lessons.v1', outcome: 'proposals', proposals: [{ id: 'f', title: 'F', scope: 'repository', target: { path: 'a/AGENTS.md' }, edit: { text: '```sh\nmake\n```' }, evidence: [{ quote: 'q', conversation: 'c' }] }] }), /````markdown\n```sh\nmake\n```\n````/);
  assert.equal(applicable({ scope: 'repository', status: 'pending' }), true);
  assert.equal(applicable({ scope: 'personal', status: 'pending' }), false);
  assert.equal(applicable({ scope: 'repository', status: 'applied' }), false);
});
