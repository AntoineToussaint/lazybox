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
    assert.deepEqual(view.data[0], { file: 'services/api/handler.go', openable: true, line: 155, summary: 'The retry loop never resets its backoff.', failureScenario: 'After one 503 every later request waits 30 s.', severity: 'important' });
    assert.equal(view.data[1].category, 'correctness');
    assert.equal(view.data[1].verdict, 'confirmed');
    assert.equal(view.data[2].line, undefined);
  }
  // title or description name it as well as summary; camelCase scenario; null optional fields are absent.
  assert.deepEqual(matchFindings([{ file: 'a.go', title: 'T', failureScenario: 'S', line: null, severity: null }]), [{ file: 'a.go', openable: true, summary: 'T', failureScenario: 'S' }]);
  assert.deepEqual(matchFindings([{ file: 'a.go', description: 'D', verdict: 'PLAUSIBLE' }]), [{ file: 'a.go', openable: true, summary: 'D', verdict: 'PLAUSIBLE' }]);
  // Under a findings key, the key says what they are: no severity, scenario or verdict needed.
  assert.deepEqual(matchFindings({ findings: [{ file: 'a.go', title: 'T' }] }), [{ file: 'a.go', openable: true, summary: 'T' }]);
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
    ['no summary, title or description', [{ file: 'a.go', line: 1, severity: 'nit' }]],
    ['an empty file', [{ file: ' ', summary: 'x', severity: 'nit' }]],
    ['a file that is not a string', [{ file: 3, summary: 'x', severity: 'nit' }]],
    // A file catalogue an explorer returns: files and what they are, nothing wrong with them.
    ['a catalogue of files with descriptions', [{ file: 'src/auth.ts', description: 'Handles login' }, { file: 'src/db.ts', description: 'The pool' }]],
    ['a catalogue of files with titles', [{ file: 'a.ts', title: 'Entry point', lines: 200 }]],
    ['a catalogue of files with summaries', [{ file: 'a.ts', summary: 'Exports the router', category: 'routing' }]],
    ['a list where only some entries are findings', [{ file: 'a.go', summary: 'x', severity: 'nit' }, { file: 'b.go', summary: 'y' }]],
    ['a line that is a string', [{ file: 'a.go', line: '12', summary: 'x', severity: 'nit' }]],
    ['a fractional line', [{ file: 'a.go', line: 1.5, summary: 'x', severity: 'nit' }]],
    ['a severity that is a number', [{ file: 'a.go', summary: 'x', severity: 2 }]],
    ['a scenario that is an object', [{ file: 'a.go', summary: 'x', failure_scenario: { steps: [] } }]],
    ['a mixed array', [{ file: 'a.go', summary: 'x', severity: 'nit' }, { name: 'other' }]],
    ['a mixed array with a string', [{ file: 'a.go', summary: 'x', severity: 'nit' }, 'and more']],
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
  assert.equal(findingsHeader([{ file: 'a', openable: true, summary: 'b' }]), '1 finding');
  assert.equal(severityTone('Critical'), 'blocker');
  assert.equal(severityTone('important'), 'major');
  assert.equal(severityTone('low'), 'minor');
  assert.equal(severityTone('nit'), 'nit');
  assert.equal(severityTone('pre_existing'), 'minor');
  assert.equal(findingsHeader([{ file: 'a', openable: true, summary: 'b', severity: 'pre_existing' }]), '1 finding · 1 pre existing');
  assert.equal(severityTone('whatever'), '');
  assert.equal(findingText(first), '[important] services/api/handler.go:155: The retry loop never resets its backoff.\nFailure scenario: After one 503 every later request waits 30 s.');
  const fix = findingFixMessage(first);
  assert.match(fix, /^Verify this finding against the current workspace/);
  assert.match(fix, /\*\*Important: The retry loop never resets its backoff\.\*\* \(services\/api\/handler\.go:155\)/);
  assert.match(fix, /Failure scenario: After one 503/);
  assert.match(findingFixMessage(nit), /\*\*Nit: Unused import\.\*\* \(packages\/web\/src\/form\.tsx\)/);
});

test('a finding\'s file is read as the chat reads a file reference', () => {
  // A line written into the path is the line: the row links services/api/handler.go, line 155.
  const [suffixed] = matchFindings([{ file: 'services/api/handler.go:155', summary: 'x', severity: 'important' }])!;
  assert.deepEqual([suffixed.file, suffixed.line, suffixed.openable], ['services/api/handler.go', 155, true]);
  const [anchored] = matchFindings([{ file: 'services/api/handler.go#L12', summary: 'x', severity: 'nit' }])!;
  assert.deepEqual([anchored.file, anchored.line], ['services/api/handler.go', 12]);
  // An explicit line wins over one in the path.
  assert.equal(matchFindings([{ file: 'services/api/handler.go:155', line: 7, summary: 'x', severity: 'nit' }])![0].line, 7);
  // Header, Copy and Fix show the same normalised place, never "handler.go:155:155".
  assert.match(findingText(suffixed), /^\[important\] services\/api\/handler\.go:155: x$/);
  assert.match(findingFixMessage(suffixed), /\(services\/api\/handler\.go:155\)/);
  // A URL, or a path with a newline, names no file: still a finding, but shown as written, not a link.
  const [url] = matchFindings([{ file: 'https://example.com/a.go', summary: 'x', severity: 'nit' }])!;
  assert.deepEqual([url.file, url.openable], ['https://example.com/a.go', false]);
  const [newline] = matchFindings([{ file: 'a.go\nb.go', summary: 'x', severity: 'nit' }])!;
  assert.equal(newline.openable, false);
});
