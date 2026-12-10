import { test } from 'node:test';
import assert from 'node:assert/strict';
import { findingFixMessage, findingsHeader, findingText, jsonDocument, matchFindings, matchResultView, parseResult, resultViews, severityTone } from '../packages/surfaces/src/result-views.ts';

// The shape a code-review skill hands back, as the user saw it in a sub-agent card.
const REVIEW = [
  { file: 'services/api/handler.go', line: 155, summary: 'The retry loop never resets its backoff.', failure_scenario: 'After one 503 every later request waits 30 s.', severity: 'important' },
  { file: 'services/api/store.go', line: 42, summary: 'The cache key ignores the tenant.', failure_scenario: 'Two tenants read each other\'s rows.', severity: 'important', category: 'correctness', verdict: 'confirmed' },
  { file: 'packages/web/src/form.tsx', summary: 'Unused import.', severity: 'nit' },
];

test('the findings view accepts the shape a review skill returns, bare, fenced or wrapped', () => {
  for (const text of [JSON.stringify(REVIEW), JSON.stringify(REVIEW, null, 2), '```json\n' + JSON.stringify(REVIEW, null, 2) + '\n```', '```\n' + JSON.stringify(REVIEW) + '\n```', JSON.stringify({ findings: REVIEW })]) {
    const view = matchResultView(text);
    assert.equal(view?.id, 'findings', text.slice(0, 40));
    assert.equal(view.data.length, 3);
    assert.deepEqual(view.data[0], { file: 'services/api/handler.go', line: 155, summary: 'The retry loop never resets its backoff.', failureScenario: 'After one 503 every later request waits 30 s.', severity: 'important' });
    assert.equal(view.data[1].category, 'correctness');
    assert.equal(view.data[1].verdict, 'confirmed');
    assert.equal(view.data[2].line, undefined);
  }
  // title or description name it as well as summary; camelCase scenario; null optional fields are absent.
  assert.deepEqual(matchFindings([{ file: 'a.go', title: 'T', failureScenario: 'S', line: null, severity: null }]), [{ file: 'a.go', summary: 'T', failureScenario: 'S' }]);
  assert.deepEqual(matchFindings([{ file: 'a.go', description: 'D' }]), [{ file: 'a.go', summary: 'D' }]);
  // What Claude's ReportFindings tool takes and returns: {level, findings} and {count, level, findings}.
  const reported = { level: 'high', findings: [{ file: 'a.go', line: 3, summary: 'S', short_summary: 's', failure_scenario: 'F', severity: 'pre_existing', verdict: 'CONFIRMED' }] };
  assert.equal(matchFindings(reported)?.[0].severity, 'pre_existing');
  assert.equal(matchFindings({ count: 1, ...reported })?.length, 1);
  // An empty list, explicitly of findings, is "no findings".
  assert.deepEqual(matchResultView('{"findings":[]}'), { id: 'findings', data: [] });
  assert.equal(findingsHeader([]), 'No findings');
});

test('near misses are not findings: they stay a JSON block', () => {
  const near: [string, unknown][] = [
    ['a bare empty array', []],
    ['no file', [{ summary: 'x' }]],
    ['no summary, title or description', [{ file: 'a.go', line: 1 }]],
    ['an empty file', [{ file: ' ', summary: 'x' }]],
    ['a file that is not a string', [{ file: 3, summary: 'x' }]],
    ['a line that is a string', [{ file: 'a.go', line: '12', summary: 'x' }]],
    ['a fractional line', [{ file: 'a.go', line: 1.5, summary: 'x' }]],
    ['a severity that is a number', [{ file: 'a.go', summary: 'x', severity: 2 }]],
    ['a scenario that is an object', [{ file: 'a.go', summary: 'x', failure_scenario: { steps: [] } }]],
    ['a mixed array', [{ file: 'a.go', summary: 'x' }, { name: 'other' }]],
    ['a mixed array with a string', [{ file: 'a.go', summary: 'x' }, 'and more']],
    ['an array of strings', ['a.go', 'b.go']],
    ['a wrapper with other keys', { findings: [{ file: 'a.go', summary: 'x' }], total: 1 }],
    ['a wrapper whose level is not a string', { findings: [{ file: 'a.go', summary: 'x' }], level: 3 }],
    ['a wrapper whose findings is not a list', { findings: { file: 'a.go', summary: 'x' } }],
    ['one finding, not in a list', { file: 'a.go', summary: 'x' }],
    ['a number', 3], ['null', null],
  ];
  for (const [what, value] of near) assert.equal(matchFindings(value), undefined, what);
  for (const view of resultViews) assert.equal(view.match(undefined), undefined);
});

test('only a whole JSON document is parsed: prose around it, or broken JSON, is not', () => {
  assert.equal(parseResult('Here are the findings:\n' + JSON.stringify(REVIEW)), undefined);
  assert.equal(parseResult('```json\n' + JSON.stringify(REVIEW) + '\n```\nThat is all.'), undefined);
  assert.equal(parseResult('[{"file": "a.go", "summary": "x"'), undefined);
  assert.equal(parseResult('## Findings\n\n- a.go: x'), undefined);
  assert.equal(matchResultView('[{"file":"a.go","summary":"x"}] trailing'), undefined);
  assert.equal(jsonDocument('```json\n[1]\n```'), '[1]');
  assert.equal(jsonDocument('prose'), undefined);
});

test('findings in words: the header, the tone, Copy and Fix', () => {
  const [first, second, nit] = matchFindings(REVIEW)!;
  assert.equal(findingsHeader([first, second, nit]), '3 findings · 2 important · 1 nit');
  assert.equal(findingsHeader([nit, first]), '2 findings · 1 important · 1 nit', 'most severe first');
  assert.equal(findingsHeader([{ file: 'a', summary: 'b' }]), '1 finding');
  assert.equal(severityTone('Critical'), 'blocker');
  assert.equal(severityTone('important'), 'major');
  assert.equal(severityTone('low'), 'minor');
  assert.equal(severityTone('nit'), 'nit');
  assert.equal(severityTone('pre_existing'), 'minor');
  assert.equal(findingsHeader([{ file: 'a', summary: 'b', severity: 'pre_existing' }]), '1 finding · 1 pre existing');
  assert.equal(severityTone('whatever'), '');
  assert.equal(findingText(first), '[important] services/api/handler.go:155: The retry loop never resets its backoff.\nFailure scenario: After one 503 every later request waits 30 s.');
  const fix = findingFixMessage(first);
  assert.match(fix, /^Verify this finding against the current workspace/);
  assert.match(fix, /\*\*Important: The retry loop never resets its backoff\.\*\* \(services\/api\/handler\.go:155\)/);
  assert.match(fix, /Failure scenario: After one 503/);
  assert.match(findingFixMessage(nit), /\*\*Nit: Unused import\.\*\* \(packages\/web\/src\/form\.tsx\)/);
});
