import test from 'node:test';
import assert from 'node:assert/strict';
import { roadmapMissionPlan, agentReference, ago, artifactChip, artifactPaletteEntries, authorShort, diffStats, fromConversation, groupByWorkspace, guessKind, hunks, lineDiff, linkedMarkdownFiles, mostlyNamesFile, slug, structuredMarkdown, suggestedPath, titleFromMarkdown, trackableFile, updatedLine, updatedSinceSeen, type FoundArtifact } from '../packages/surfaces/src/artifact-model.ts';

// Artifacts as the Runner lists them, for the finding helpers.
const made = (id: string, collectionId: string, at: number, extra: Record<string, unknown> = {}) => ({ id, collectionId, title: `Title ${id}`, kind: 'plan', trackedPath: '', originSessionId: '', originConversationId: '', updatedAtUnixMillis: BigInt(at), versions: [{ number: 1 }], ...extra }) as never;
const found = (artifact: never, workspace: string): FoundArtifact => ({ artifact, collectionId: (artifact as { collectionId: string }).collectionId, workspace });

test('an artifact is from a conversation when it began there or any version came from it', () => {
  const here = { sessionId: 's1', conversationId: 'c1' };
  assert.equal(fromConversation(made('a', 'w', 1, { originConversationId: 'c1' }), here), true, 'taken from it');
  assert.equal(fromConversation(made('b', 'w', 1, { originSessionId: 's1' }), here), true, 'an older execution of it, by session');
  assert.equal(fromConversation(made('c', 'w', 1, { originConversationId: 'c9', versions: [{ number: 1 }, { number: 2, source: { kind: 'message', sessionId: 's9', conversationId: 'c1' } }] }), here), true, 'updated from one of its messages');
  assert.equal(fromConversation(made('d', 'w', 1, { versions: [{ number: 1, author: { kind: 'agent', sessionId: 's1' }, source: { kind: 'agent' } }] }), here), true, 'published by its agent');
  assert.equal(fromConversation(made('e', 'w', 1, { originConversationId: 'c9', versions: [{ number: 1, source: { kind: 'file', path: 'PLAN.md' } }] }), here), false, 'a file tracked elsewhere');
  assert.equal(fromConversation(made('f', 'w', 1), { sessionId: '', conversationId: '' }), false, 'no conversation matches nothing');
});

test('all workspaces: grouped by workspace, the one changed last first, each newest first', () => {
  const groups = groupByWorkspace([found(made('a1', 'alpha', 10), 'Alpha'), found(made('b1', 'beta', 30), 'Beta'), found(made('a2', 'alpha', 20), 'Alpha'), found(made('b2', 'beta', 5), 'Beta')]);
  assert.deepEqual(groups.map(g => [g.workspace, g.items.map(i => (i.artifact as { id: string }).id)]), [['Beta', ['b1', 'b2']], ['Alpha', ['a2', 'a1']]]);
  assert.deepEqual(groupByWorkspace([]), []);
});

test('the palette lists every workspace\'s artifacts, newest first, with the workspace in the detail', () => {
  const entries = artifactPaletteEntries([
    found(made('A1', 'alpha', 10, { kind: 'report', versions: [{ number: 1 }, { number: 3 }] }), 'Alpha feature'),
    found(made('B1', 'beta', 20, { trackedPath: 'docs/PLAN.md' }), 'Beta release'),
  ], 'alpha');
  assert.deepEqual(entries.map(e => [e.key, e.title, e.detail, e.here]), [
    ['artifact:beta:B1', 'Title B1', 'Plan · v1 · Beta release', false],
    ['artifact:alpha:A1', 'Title A1', 'Report · v3 · This workspace', true],
  ]);
  // The workspace's name and a tracked file find an artifact too.
  assert.match(entries[0].extra, /Beta release/);
  assert.match(entries[0].extra, /docs\/PLAN\.md/);
  assert.equal(entries[0].icon, 'checklist');
  assert.equal(artifactPaletteEntries([found(made('X', 'w', 1, { title: '' }), 'W')], 'w')[0].title, 'Untitled artifact');
});

test('the header chip counts this conversation\'s artifacts first, the workspace\'s otherwise, and is absent with none', () => {
  const here = { sessionId: 's1', conversationId: 'c1' };
  assert.equal(artifactChip([], here), undefined);
  const mine = made('a', 'w', 1, { originConversationId: 'c1' }), theirs = made('b', 'w', 1, { originConversationId: 'c2' });
  assert.deepEqual(artifactChip([mine, theirs, theirs], here), { count: 1, mine: true, label: '1 artifact', title: '1 artifact from this conversation · 3 in this workspace' });
  assert.deepEqual(artifactChip([theirs, theirs], here), { count: 2, mine: false, label: '2 artifacts', title: '2 artifacts in this workspace' });
  assert.equal(artifactChip([mine], here)?.title, '1 artifact from this conversation');
});

test('the title is the first heading outside code, else the first prose line', () => {
  assert.equal(titleFromMarkdown('Some intro\n\n# Migration **plan**\n\n## Steps'), 'Migration plan');
  assert.equal(titleFromMarkdown('```md\n# Not this\n```\n## Real [title](http://x)'), 'Real title');
  assert.equal(titleFromMarkdown('Datasource rollout\n===\nbody'), 'Datasource rollout');
  assert.equal(titleFromMarkdown('- Here is the plan:\n- step'), 'Here is the plan');
  assert.equal(titleFromMarkdown('   \n'), 'Untitled');
  assert.equal(titleFromMarkdown('# ' + 'x'.repeat(200)).length, 120);
});

test('a kind is suggested from the title and the shape of the text', () => {
  assert.equal(guessKind('Migration plan'), 'plan');
  assert.equal(guessKind('Security review findings'), 'report');
  assert.equal(guessKind('API design spec'), 'spec');
  assert.equal(guessKind('Meeting notes'), 'notes');
  assert.equal(guessKind('Datasource', '1. Phase one\n2. Phase two'), 'plan');
  assert.equal(guessKind('Hello'), 'other');
});

test('a line diff keeps unchanged lines and numbers both sides', () => {
  const lines = lineDiff('a\nb\nc\nd', 'a\nB\nc\nd\ne');
  assert.deepEqual(lines.map(l => `${l.kind[0]}${l.text}`), ['sa', 'rb', 'aB', 'sc', 'sd', 'ae']);
  assert.deepEqual(diffStats(lines), { added: 2, removed: 1 });
  assert.deepEqual(lines.map(l => [l.before, l.after]), [[1, 1], [2, undefined], [undefined, 2], [3, 3], [4, 4], [undefined, 5]]);
  assert.deepEqual(lineDiff('', 'x').map(l => l.kind), ['add']);
  assert.deepEqual(lineDiff('x', '').map(l => l.kind), ['remove']);
  assert.deepEqual(lineDiff('same', 'same').map(l => l.kind), ['same']);
});

test('a line diff is minimal on interleaved edits and survives its step limit', () => {
  const before = Array.from({ length: 50 }, (_, i) => `line ${i}`);
  const after = before.map((line, i) => i % 10 === 0 ? line + ' changed' : line);
  const lines = lineDiff(before.join('\n'), after.join('\n'));
  assert.deepEqual(diffStats(lines), { added: 5, removed: 5 });
  // Rebuilding both sides from the diff gives the inputs back.
  assert.equal(lines.filter(l => l.kind !== 'add').map(l => l.text).join('\n'), before.join('\n'));
  assert.equal(lines.filter(l => l.kind !== 'remove').map(l => l.text).join('\n'), after.join('\n'));
  const fallback = lineDiff('a\nb\nc', 'x\ny\nz', 1);
  assert.equal(fallback.filter(l => l.kind !== 'add').map(l => l.text).join('\n'), 'a\nb\nc');
  assert.equal(fallback.filter(l => l.kind !== 'remove').map(l => l.text).join('\n'), 'x\ny\nz');
});

test('hunks fold long unchanged runs', () => {
  const before = Array.from({ length: 30 }, (_, i) => String(i)).join('\n');
  const after = before.replace(/^15$/m, 'fifteen');
  const folded = hunks(lineDiff(before, after), 2);
  assert.equal(folded.length, 2);
  assert.equal(folded[0].hiddenBefore, 13);
  assert.deepEqual(folded[0].lines.map(l => l.text), ['13', '14', '15', 'fifteen', '16', '17']);
  assert.equal(folded[1].hiddenBefore, 12);
});

test('times, slugs and paths read naturally', () => {
  const now = Date.UTC(2026, 10, 16, 12);
  assert.equal(ago(now - 10_000, now), 'just now');
  assert.equal(ago(now - 120_000, now), '2 min ago');
  assert.equal(ago(BigInt(now - 3 * 3600_000), now), '3 h ago');
  assert.equal(ago(now - 86400_000, now), '1 day ago');
  assert.equal(ago(0, now), '');
  assert.equal(slug('Datasource: Migration Plan (v2)!'), 'datasource-migration-plan-v2');
  assert.equal(slug('§§§'), 'artifact');
  assert.equal(suggestedPath('api', 'Rollout plan'), 'api/docs/rollout-plan.md');
});

test('the list line says who changed it last', () => {
  const now = Date.UTC(2026, 10, 16, 12);
  const artifact = { versions: [{ number: 1 }, { number: 2, author: { kind: 'file' }, source: { kind: 'file' } }], updatedAtUnixMillis: BigInt(now - 120_000) } as never;
  assert.equal(updatedLine(artifact, now), 'v2 · file changed on disk · 2 min ago');
});

test('send to agent gives a fetchable reference and an outline, not the whole text', () => {
  const content = '# Plan\n\nIntro\n\n## Step one\n```\n# not a heading\n```\n## Step two\n' + 'filler\n'.repeat(500);
  const text = agentReference({ id: 'ART1', title: 'Plan', kind: 'plan', versions: [{ number: 3 }] as never }, content);
  assert.match(text, /^Artifact “Plan” \(plan, v3\)\. Read it in full with `lazybox artifact get ART1 --version 3`\./);
  assert.match(text, /Outline:\n- Plan\n {2}- Step one\n {2}- Step two\n/);
  assert.doesNotMatch(text, /not a heading|filler/);
});

test('the list says who made the latest version, and marks one the person has not seen', () => {
  const agent = { number: 2, createdAtUnixMillis: 2000n, author: { kind: 'agent', sessionId: 's' }, source: { kind: 'agent' } } as never;
  const person = { number: 3, createdAtUnixMillis: 3000n, author: { kind: 'person' }, source: { kind: 'edit' } } as never;
  const file = { number: 4, createdAtUnixMillis: 4000n, author: { kind: 'file' }, source: { kind: 'file', path: 'PLAN.md' } } as never;
  assert.equal(authorShort(agent), 'by an agent');
  assert.equal(authorShort(person), 'by you');
  assert.equal(authorShort(file), 'from the file');
  assert.equal(authorShort({ number: 1, source: { kind: 'message' } } as never), 'from chat');
  const of = (version: never) => ({ updatedAtUnixMillis: 1n, versions: [version] });
  assert.equal(updatedSinceSeen(of(agent), undefined), true, 'never opened');
  assert.equal(updatedSinceSeen(of(agent), '2000'), false, 'seen this version');
  assert.equal(updatedSinceSeen(of(agent), '1000'), true, 'a newer version since');
  assert.equal(updatedSinceSeen(of(file), '1000'), true);
  assert.equal(updatedSinceSeen(of(person), undefined), false, 'your own version is never news');
});

test('a message links the Markdown files its links and inline code name, each once, in order', () => {
  assert.deepEqual(linkedMarkdownFiles('Wrote `docs/PLAN.md`.'), ['docs/PLAN.md']);
  assert.deepEqual(linkedMarkdownFiles('See [the plan](docs/PLAN.md:12) and `README.md`, then [it again](docs/PLAN.md#L3).'), ['docs/PLAN.md', 'README.md']);
  assert.deepEqual(linkedMarkdownFiles('`/Users/me/repo/notes/design.markdown:4` beside ``api/SPEC.mdx``'), ['/Users/me/repo/notes/design.markdown', 'api/SPEC.mdx']);
  // Not Markdown, not a file, an image, a web link, or code in a fence: none of these.
  assert.deepEqual(linkedMarkdownFiles('Changed `src/main.go` and `rate.limit`; ![diagram](docs/flow.md) [site](https://example.com/a.md)\n```\ncat docs/HIDDEN.md `x.md`\n```'), []);
});

test('a short message that names a file prefers the file; a long reply or a code block does not', () => {
  assert.equal(mostlyNamesFile('Wrote `docs/PLAN.md`.'), true);
  assert.equal(mostlyNamesFile('Updated the rollout plan in [PLAN.md](docs/PLAN.md) with the new phases.'), true);
  assert.equal(mostlyNamesFile('Wrote docs/PLAN.md'), false);
  assert.equal(mostlyNamesFile('Here is the plan in full. ' + 'Words of prose. '.repeat(12) + 'It is also in `docs/PLAN.md`.'), false);
  assert.equal(mostlyNamesFile('Wrote `docs/PLAN.md`:\n```md\n# Plan\n```'), false);
  assert.equal(trackableFile('docs/PLAN.MD'), true);
  assert.equal(trackableFile('src/main.go'), false);
});

test('mission export carries the definition and pinned evidence, rejects broken dependency graphs', () => {
  const milestone = (key: string, deps = '') => [
    '## Ship ' + key, '- Milestone: ' + key, '- Deliverable: Package', '- Depends on: ' + deps,
    '- Definition of done: Build passes', '- Verification evidence: CI receipt',
  ].join('\n');
  const exportPlan = (body: string) => roadmapMissionPlan(body, 'Ship', 'art', 3);
  const plan = exportPlan(milestone('A') + '\n' + milestone('B', 'A'));
  assert.deepEqual(plan.tasks[1].after, ['A']);
  assert.match(plan.tasks[1].brief, /Build passes[\s\S]*CI receipt[\s\S]*art v3/);
  assert.throws(() => exportPlan(milestone('B', 'A')), /Unknown milestone/);
  assert.throws(() => exportPlan(milestone('A', 'A')), /cycle/);
  assert.throws(() => exportPlan(milestone('A') + '\n' + milestone('A')), /unique/);
  assert.throws(() => exportPlan(milestone('A').replace('Build passes', '')), /definition of done/);
});

test('phase progress and mission export distinguish accepted work from pending review', async () => {
  const { newMilestone, roadmapMarkdown, typedMissionPlan } = await import('../packages/surfaces/src/roadmap.ts');
  const a = newMilestone('A', 'Foundation'), b = newMilestone('B', 'Review');
  a.phase = b.phase = 'Release';
  a.status = 'accepted';
  b.status = 'awaiting-acceptance';
  b.dependsOn = ['A'];
  b.definitionOfDone = ['Passing receipt'];
  b.deliverable = 'Package';
  const roadmap = { schema: 'roadmap.v1' as const, milestones: [a, b] };
  assert.match(roadmapMarkdown(roadmap), /## Release\n\n1 of 2 accepted · 1 awaiting acceptance/);
  const proposal = typedMissionPlan(roadmap, 'Release', 'art', 4);
  assert.deepEqual(proposal.tasks.map(t => [t.key, t.after]), [['B', []]]);
  assert.match(proposal.tasks[0].brief, /Depends on: A/);
  b.status = 'accepted';
  assert.throws(() => typedMissionPlan(roadmap, 'Release', 'art', 4), /already been accepted/);
});

test('a structured spec reads as sections, with named criteria by ID and requirement level', () => {
  const v1 = structuredMarkdown({ schema: 'spec.v1', problem: 'Reconnect', acceptanceCriteria: ['One row after reconnect'] });
  assert.equal(v1, '## Problem\n\nReconnect\n\n## Acceptance criteria\n\n- One row after reconnect');
  const v2 = structuredMarkdown({ schema: 'spec.v2', acceptanceCriteria: [{ id: 'storage', expected: 'One work item', required: true }, { id: 'docs', expected: 'Guide updated', required: false }] });
  assert.equal(v2, '## Acceptance criteria\n\n- **storage** (required): One work item\n- **docs** (optional): Guide updated');
  assert.doesNotMatch(v2, /object Object/);
});

test('spec.v2 keeps named criteria in the specialized acceptance section', async () => {
  const { typedFieldDocument } = await import('../packages/surfaces/src/artifact-sections.ts');
  const spec = { schema: 'spec.v2', problem: 'Reconnect', requirements: ['Persist the item'], acceptanceCriteria: [
    { id: 'retain-item', required: true, expected: 'One item after reconnect' },
    { id: 'usage-guide', required: false, expected: 'Publish the guide' },
  ] };
  const doc = typedFieldDocument(spec);
  assert.ok(doc);
  assert.equal(doc.markdown, structuredMarkdown(spec));
  assert.deepEqual(doc.sections.map(s => [s.field, doc.markdown.split('\n')[s.line - 1]]), [
    ['problem', '## Problem'], ['requirements', '## Requirements'], ['acceptanceCriteria', '## Acceptance criteria'],
  ]);
});

test('requirements.v1 reads as one table per group with the criteria that verify each requirement', async () => {
  const { requirementsMarkdown } = await import('../packages/surfaces/src/requirements.ts');
  const text = requirementsMarkdown({ schema: 'requirements.v1', problem: 'Govern model calls', groups: [{ id: 'A', title: 'Access' }, { id: 'B', title: 'Cost' }, { id: 'C', title: 'Empty' }],
    requirements: [
      { id: 'A1', group: 'A', level: 'must', statement: 'Forward a|b\nunchanged', rationale: 'No lock-in', verifiedBy: ['passthrough'] },
      { id: 'A2', group: 'A', level: 'should', statement: 'Record the serving model', verifiedBy: [] },
      { id: 'B1', group: 'B', level: 'may', statement: 'Stop a response in progress', verifiedBy: ['passthrough'] },
    ],
    acceptanceCriteria: [{ id: 'passthrough', expected: 'Bytes match', required: true }, { id: 'unused', expected: 'Nothing', required: false }] });
  assert.match(text, /^## Problem\n\nGovern model calls\n\n## Requirements\n\n1 must · 1 should · 1 may · 1 not yet verified by a criterion/);
  assert.match(text, /### A\. Access\n\n\| ID \| Level \| Requirement \| Rationale \| Verified by \|\n\| --- \| --- \| --- \| --- \| --- \|\n\| A1 \| must \| Forward a\\\|b unchanged \| No lock-in \| passthrough \|\n\| A2 \| should \| Record the serving model \|  \| — \|/);
  assert.match(text, /### B\. Cost\n\n\| ID \| Level \| Requirement \| Verified by \|/);
  assert.doesNotMatch(text, /### C\./);
  assert.match(text, /\| passthrough \| Bytes match \| yes \| A1, B1 \|\n\| unused \| Nothing \| no \| — \|$/);
});

test('requirements.v1 nests groups as deeper headings and child requirements under their parent', async () => {
  const { nested, requirementsMarkdown } = await import('../packages/surfaces/src/requirements.ts');
  assert.deepEqual(nested([{ id: 'b', parent: 'a' }, { id: 'c' }, { id: 'a' }, { id: 'd', parent: 'b' }]).map(n => n.row.id + n.depth), ['c0', 'a0', 'b1', 'd2']);
  const text = requirementsMarkdown({ schema: 'requirements.v1', problem: 'P', groups: [{ id: 'D', title: 'Cost' }, { id: 'D-2', parent: 'D-1', title: 'Per run' }, { id: 'D-1', parent: 'D', title: 'Budgets' }, { id: 'E', title: 'Empty' }, { id: 'E-1', parent: 'E', title: 'Also empty' }],
    requirements: [
      { id: 'D2-1', group: 'D-2', parent: 'D2', level: 'should', statement: 'Child', verifiedBy: [] },
      { id: 'D2', group: 'D-2', level: 'must', statement: 'Parent', verifiedBy: [] },
      { id: 'D2-1-1', group: 'D-2', parent: 'D2-1', level: 'may', statement: 'Grandchild', verifiedBy: [] },
    ], acceptanceCriteria: [] });
  assert.match(text, /\n\n### D\. Cost\n\n#### D-1\. Budgets\n\n##### D-2\. Per run\n\n\| ID \|/);
  assert.match(text, /\| D2 \| must \| Parent \| — \|\n\| ↳ D2-1 \| should \| Child \| — \|\n\| ↳ ↳ D2-1-1 \| may \| Grandchild \| — \|$/);
  assert.doesNotMatch(text, /Empty|empty/);
});

// The Runner accepts exactly the property names the reader reads: the starter
// it validates (requirements_test.go) is the document rendered here.
test('the requirements starter the Runner validates renders in the reader', async () => {
  const { readFile } = await import('node:fs/promises');
  const { requirementsMarkdown } = await import('../packages/surfaces/src/requirements.ts');
  const starter = JSON.parse(await readFile(new URL('../services/runner/code/internal/runner/artifacts/templates/requirements.json', import.meta.url), 'utf8'));
  const text = requirementsMarkdown(starter);
  assert.match(text, /1 must · 1 should · 0 may · 1 not yet verified by a criterion/);
  assert.match(text, /\| A1 \| must \| Describe one required behavior \| observable-outcome \|\n\| ↳ A1-1 \| should \|/);
  assert.match(text, /\| observable-outcome \| Describe an observable outcome a check can confirm \| yes \| A1 \|$/);
});

import { factoryProgress, handoffDraft, scopeCatalog, scopeRecommendations, scopeSuggestions, planChanges, issueLaunchKey, decisionSubject, deliveryBlocker } from '../packages/surfaces/src/factory-model.ts';

test('Factory keeps proposed work separate and uses the latest attempt for each input', () => {
  const task = (id: string, dependsOn: string[] = []) => ({
    id, title: id.toUpperCase(), dependsOn, brief: 'Build ' + id, doneWhen: [{ text: 'Tests pass' }],
  });
  const pin = (...tasks: ReturnType<typeof task>[]) => ({
    content: JSON.stringify({ schema: 'mission-plan.v1', tasks, doneWhen: [] }),
  });
  const project = {
    approvedPlan: pin(task('api'), task('client', ['api'])), proposedPlan: pin(task('replacement')),
    repairs: [], attempts: [{ taskId: 'api', status: 'done' }, { taskId: 'api', status: 'stopped' }],
  };
  const pending = factoryProgress(project as never);
  assert.equal(pending.status, 'Plan awaiting approval');
  assert.equal(pending.count, 0);
  assert.deepEqual(pending.blocker, {id:'api', title:'API', count:1});
  const fanout = { ...project, approvedPlan: pin(task('api'), task('client', ['api','api']), task('docs', ['api','client'])) };
  assert.deepEqual(factoryProgress(fanout as never).blocker, {id:'api', title:'API', count:2});
  assert.deepEqual(pending.rows.map(t => t.id), ['api', 'client']);
  assert.equal(pending.rows[1].state, 'Waiting for API');
  assert.match(handoffDraft(pending.rows[1], 4), /Plan v4.*Input · API .*pending.*Tests pass/s);
  const approved = { ...project, proposedPlan: undefined };
  approved.attempts.push({ taskId: 'api', status: 'done' });
  assert.equal(factoryProgress(approved as never).blocker, undefined);
  assert.equal(factoryProgress(approved as never).status, 'Next · CLIENT');
  approved.attempts.push({ taskId: 'client', status: 'retaining' });
  assert.equal(factoryProgress(approved as never).status, 'In progress · CLIENT');
  approved.attempts.push({ taskId: 'client', status: 'reported' });
  assert.equal(factoryProgress(approved as never).status, 'Review output · CLIENT');
  approved.attempts.push({ taskId: 'client', status: 'done' });
  assert.equal(factoryProgress(approved as never).status, 'Delivery pending');
  assert.equal(factoryProgress({ ...approved, held: true } as never).status, 'On hold');
  assert.equal(factoryProgress({ ...approved, status: 'accepted' } as never).status, 'Delivery accepted');
});

test('project scope includes transitive prerequisites once and omits accepted and unrelated work', async () => {
  const { newMilestone, projectScope } = await import('../packages/surfaces/src/roadmap.ts');
  const milestones = ['accepted', 'api', 'client', 'ship', 'extra'].map(id => newMilestone(id, id));
  milestones[0].status = 'accepted';
  milestones[1].dependsOn = ['accepted'];
  milestones[2].dependsOn = ['api'];
  milestones[3].dependsOn = ['client', 'api'];
  assert.deepEqual(projectScope({ schema: 'roadmap.v1', milestones }, ['ship']).map(m => m.id), ['api', 'client', 'ship']);
});

test('a report leads with findings, keeps every detail and anchors its actual fields', async () => {
  const { typedFieldDocument } = await import('../packages/surfaces/src/artifact-sections.ts');
  const doc = typedFieldDocument({schema:'report.v1',scope:'Lab only',findings:['Replay finished. No duplicates.'],evidence:['363 tasks'],verificationGaps:['Cloud']});
  assert.deepEqual(doc?.sections.map(s=>s.field), ['findings','verificationGaps','evidence','scope']);
  assert.ok(doc);
  for (const section of doc.sections) assert.equal(doc.markdown.split('\n')[section.line-1],'## '+section.label);
  assert.match(doc.markdown,/Replay finished. No duplicates./);
});

test('handoffs pin the requested source, omit machine metadata and detect mismatches', async () => {
  const {artifactHandoff} = await import('../packages/surfaces/src/artifact-handoff.ts');
  const {createHash} = await import('node:crypto');
  for (const [format,body] of [['html','<b>Résumé</b>'],['markdown','# Résumé'],['json','{ "schema": "report.v1" }\n']]) {
    const versions = ['first',body,'first'].map((text,i) => ({number:i+1,size:BigInt(Buffer.byteLength(text)),
      digest:createHash('sha256').update(text).digest('hex'),createdAtUnixMillis:10n,author:{kind:'agent',name:'PRIVATE'},
      source:{path:'/PRIVATE'},schema:format==='json'?'report.v1':''}));
    const doc = made('a','w',1,{format,versions,trackedPath:'/PRIVATE'});
    const snapshot = await artifactHandoff('runner',doc,2,body);
    assert.equal(snapshot.content,body);
    assert.deepEqual(snapshot.origin,{runnerId:'runner',collectionId:'w',artifactId:'a',version:2});
    assert.deepEqual(snapshot.parent,{version:1,sha256:versions[0].digest});
    assert.equal(snapshot.revision.sha256,versions[1].digest);
    assert.ok(!JSON.stringify(snapshot).includes('PRIVATE'));
    await assert.rejects(artifactHandoff('runner',doc,2,body+'!'));
    await assert.rejects(artifactHandoff('',doc,2,body));
    await assert.rejects(artifactHandoff('runner',doc,4,body));
  }
});

test('executive summaries lead standard documents without changing old revisions', async () => {
  const {typedFieldDocument} = await import('../packages/surfaces/src/artifact-sections.ts');
  for (const fields of [
    {schema:'report.v1',scope:'Lab',findings:['Stable'],evidence:['Build'],verificationGaps:[]},
    {schema:'plan.v1',goal:'Ship',steps:['Build'],completionChecks:['Test']},
    {schema:'notes.v1',topic:'Release',entries:['Friday']},
    {schema:'spec.v1',problem:'Latency',requirements:['Fast'],acceptanceCriteria:['100ms']},
  ]) {
    const original = typedFieldDocument(fields)?.markdown ?? structuredMarkdown(fields);
    const doc = typedFieldDocument({...fields, executiveSummary:'Release is blocked.\n\n**Owner** needs a decision.'});
    assert.ok(doc);
    assert.equal(doc.markdown,'## Executive summary\n\nRelease is blocked.\n\n**Owner** needs a decision.\n\n'+original);
    for (const section of doc.sections) assert.equal(doc.markdown.split('\n')[section.line-1],'## '+section.label);
  }
});

test('Factory chat keeps private identities local and binds suggestions to the original catalog', () => {
  const entries = [
    { identity: 'local:/private/api', name: 'api', description: 'Orders', topics: ['server'] },
    { identity: 'github:org/api', name: 'org/api' },
  ];
  const { choices, context } = scopeCatalog(entries);
  assert.ok(context.includes('Orders'));
  assert.ok(!context.includes('private'));
  const resolve = (text: string) => scopeRecommendations(text, choices, [...entries].reverse());
  assert.deepEqual(resolve('Consider the service.\nSuggest: R2, R1, R2, R99'), [choices[1], choices[0]]);
  assert.deepEqual(resolve('Suggest: none'), []);
  assert.deepEqual(resolve('Suggest: R1\nActually, no'), []);
  assert.deepEqual(resolve('Suggest: local:/private/api'), []);
  assert.deepEqual(scopeRecommendations('Suggest: R1', choices, [entries[1]!]), []);
  assert.deepEqual(scopeRecommendations('Suggest: R1', choices, [{ ...entries[0]!, name: 'renamed' }]), []);
  const large = scopeCatalog(Array(1000).fill({ ...entries[0], description: '✨'.repeat(300) }));
  assert.ok(large.choices.length > 0 && large.choices.length < 1000);
  assert.ok(new TextEncoder().encode(large.context).length < 50 * 1024);
});

test('Factory ranks local hints without selecting unrelated repositories', () => {
  const description = { identity: 'a', name: 'org/lazybox', description: 'Make Factory simpler' };
  const topic = { identity: 'b', name: 'org/platform', topics: ['factory-tools'] };
  const recent = { identity: 'c', name: 'org/frontend', repositoryId: 'web' };
  const partial = { identity: 'd', name: 'org/my-api' };
  const entries = [description, topic, recent, partial];
  const workspace = { name: 'Factory launch', state: 'ready', createdAtUnixMillis: 1n, members: [{ spec: { repositoryId: 'web' } }] };
  assert.deepEqual(scopeSuggestions('Make the Factory launch simpler', entries, [workspace]), [topic, recent, description]);
  assert.deepEqual(scopeSuggestions('Make my API work', entries), [partial]);
  assert.deepEqual(scopeSuggestions('Launch', entries, [{ ...workspace, state: 'failed' }]), []);
  assert.deepEqual(scopeSuggestions('Launch', entries, [workspace, ...Array(10).fill({ ...workspace, name: 'Other', createdAtUnixMillis: 2n })]), []);
});

test('Factory suggests only matching catalog entries and preserves owner ambiguity', () => {
  const names = ['api', 'client', 'design-kit', 'mobile', 'workers', 'docs', 'orders', 'payments', 'search', 'web'];
  const entries = names.map(name => ({ identity: 'github:org/' + name, name: 'org/' + name }));
  for (const entry of entries) {
    const name = entry.name.split('/')[1]!;
    for (const goal of ['Audit ' + name, 'Fix ' + name.toUpperCase() + '!', 'Improve org/' + name, 'Test ' + name.replace('-', ' ') + ' on Linux']) {
      assert.deepEqual(scopeSuggestions(goal, entries), [entry], goal);
    }
  }
  assert.deepEqual(scopeSuggestions('Review the website and apis', entries), []);
  const both = [entries[0]!, { identity: 'other/api', name: 'other/api' }];
  assert.deepEqual(scopeSuggestions('Audit api', both), both);
  assert.deepEqual(scopeSuggestions('Audit payments and orders', entries), entries.slice(6, 8));
});

test('Factory highlights changed milestones and checks before approval', () => {
  const before = { tasks: [{ id: 'a', title: 'Audit', milestone: 'Start', doneWhen: [] }] };
  const after = { tasks: [{ id: 'a', title: 'Audit', milestone: 'Finish', doneWhen: [{ signoff: 'person' }] }] };
  assert.deepEqual(planChanges(before as never, after as never), ['Audit · changed milestone, doneWhen']);
});

test('Factory issue retry keys survive a reload and distinguish scope changes', async () => {
  const spec = JSON.stringify({ item: 'org/api#1', mode: 'ask' });
  assert.equal(await issueLaunchKey(spec), await issueLaunchKey(spec));
  assert.notEqual(await issueLaunchKey(spec), await issueLaunchKey(spec.replace('ask', 'full')));
});

test('Factory binds decision drafts to review subjects and blocks incomplete delivery', () => {
  const m = { id: 'mission', status: 'approved', candidate: { id: 'one', manifestDigest: 'same', status: 'ready' },
    requiredExceptions: [], attempts: [], pulls: [], blockedActions: { 'delivery-note': 'Sign first' } };
  const subject = (fields: object) => decisionSubject({ ...m, ...fields } as never);
  assert.equal(subject({ generation: 1n }), subject({ generation: 2n }));
  assert.notEqual(subject({}), subject({ candidate: { ...m.candidate, id: 'two' } }));
  assert.notEqual(subject({}), subject({ attempts: [{ id: 'a', status: 'reported', manifestDigest: 'd' }] }));
  assert.notEqual(subject({}), subject({ council: { cycle: 2, round: 1 } }));
  const reason = (fields: object, note = 'Signed') => deliveryBlocker({ ...m, ...fields } as never, note);
  assert.equal(reason({}, '  '), 'Sign first');
  assert.equal(reason({}), '');
  assert.match(reason({ held: true }), /active/);
  assert.match(reason({ council: { state: 'open' } }), /review/);
  assert.match(reason({ pulls: [{ number: 0n }] }), /publication/);
  assert.equal(reason({ blockedActions: { delivery: 'Check failed' } }), 'Check failed');
});
