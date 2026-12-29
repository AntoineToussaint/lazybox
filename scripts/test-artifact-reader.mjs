// The artifact reader (ARTIFACTS.md → The page): an agent's long design doc
// (fixtures/artifact-sample.mjs) reads as a document. The toolbar names its
// kind; its title block the author, the version and the reading time, and the repeated
// h1 is dropped; the outline follows the reader (scroll-spy) and jumps;
// callouts, tables with status pills, task lists, code, a Mermaid diagram
// that fits the column, and footnotes render. History is closed until H or a
// click opens it, and each window remembers that; an older version comes
// from the version picker; Changes shows the two versions rendered side by
// side with the changed rows marked, and the line diff on demand. Print
// shows the document alone, with a title block, page margins and numbers.
// The Artifacts panel marks an artifact updated since you looked. Then
// screenshots at 1440 and 390, dark and light:
// .cache/artifact-reader-<view>-<width>-<scheme>.png. Fixture only; Chromium
// (print to PDF is Chromium's).
import { createServer } from './fixtures/vite-cache.mjs';
import { drawingAssets } from './drawing-assets.mjs';
import react from '@vitejs/plugin-react';
import { chromium, expect } from './fixtures/playwright.mjs';
import { fileURLToPath } from 'node:url';
import { mkdir, readFile, writeFile } from 'node:fs/promises';
import assert from 'node:assert/strict';
import { startRunnerFixture } from './fixtures/runner-ui.mjs';
import { testViteCache } from './fixtures/vite-cache.mjs';
import { designDocV2, seedDesignDoc } from './fixtures/artifact-sample.mjs';
import { collectContextPageErrors, collectPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';

import { reviewShot } from './fixtures/review-shot.mjs';
const fixture = await startRunnerFixture();
const session = fixture.sessions[0];
const doc = seedDesignDoc(fixture, { sessionId: session.id });
const shellDoc = fixture.artifacts.agentPut({ collectionId: 'alpha', sessionId: session.id, title: 'Shell instructions',
  content: ['```sh', 'printf workspace', '```', '', 'For browser sign-in, run this in your home folder:', '',
    '`example-tool login --profile dev`', '', 'Use `/mcp` in the agent.', '', '```sh', 'printf first', 'printf second', '```', '', '```json', '{}', '```'].join('\n') });
const todo = fixture.artifacts.agentPut({ collectionId: 'alpha', sessionId: session.id, title: 'Definition of done', kind: 'todo-list',
  content: JSON.stringify({ schema: 'todo-list.v1', items: [
    { id: 'build', text: 'Build the desktop and mobile clients', status: 'done' },
    { id: 'test', text: 'Pass all integration checks', status: 'done' },
    { id: 'verify', text: 'You: Verify phone', status: 'todo' },
  ] }) });
const road = fixture.artifacts.agentPut({ collectionId: 'alpha', sessionId: session.id, title: 'Release map', kind: 'plan', format: 'json',
  content: JSON.stringify({ schema: 'roadmap.v1', milestones: [
    { id: 'alpha', title: 'Prototype', phase: 'Build', owner: 'Ada', status: 'accepted', deliverable: 'Prototype', dependsOn: [], definitionOfDone: ['Build passes'], evidence: ['Build 42'], openDecisions: [] },
    { id: 'beta', title: 'Release', phase: 'Launch', owner: 'Lin', status: 'blocked', deliverable: 'Package available', dependsOn: ['alpha'], definitionOfDone: ['Installer tested'], evidence: [], openDecisions: ['Which signing key?'] },
  ] }) });
// A published delivery verdict (lazybox delivery publish): schema delivery-outcome.v1.
const verdict = fixture.artifacts.agentPut({ collectionId: 'alpha', sessionId: session.id, title: 'Delivery outcome · spec spec-catalog v3', kind: 'report', format: 'json',
  content: JSON.stringify({ schema: 'delivery-outcome.v1', contract: { artifact: 'spec-catalog', version: 3, schema: 'spec.v2', digest: 'sha256:spec', criteria: [] }, attempt: 'conversation:c/1', subject: { conversation: 'c' }, current: 'candidate:2a7f9c11', decision: 'accepted',
    candidates: [{ candidate: 'candidate:2a7f9c11', current: true, verdict: 'blocked', criteria: [
      { id: 'storage', expected: 'Duplicate inserts keep one item', required: true, state: 'passed', evidence: [{ id: 'run:e/1', source: 'command', reference: 'run:e/1', command: '1', exitCode: 0, assertion: 'passed', state: 'passed', output: 'available' }] },
      { id: 'generate', expected: 'The catalog service is generated', required: true, state: 'blocked', evidence: [{ id: 'run:e/2', source: 'command', reference: 'run:e/2', command: '2', exitCode: 1, prerequisite: 'failed', state: 'blocked', output: 'unavailable' }] },
    ] }] }) });
// A requirement set (lazybox artifact template requirements): schema requirements.v1, groups and requirements nested by parent.
const requirementSet = fixture.artifacts.agentPut({ collectionId: 'alpha', sessionId: session.id, title: 'Gateway requirements', kind: 'spec', format: 'json',
  content: JSON.stringify({ schema: 'requirements.v1', problem: 'Govern model calls',
    groups: [{ id: 'D', title: 'Cost control' }, { id: 'D-1', parent: 'D', title: 'Budgets' }],
    requirements: [
      { id: 'D1', group: 'D', level: 'must', statement: 'Meter every call', rationale: 'Budgets need it', verifiedBy: ['metered'] },
      { id: 'D2', group: 'D-1', level: 'must', statement: 'Refuse a call over budget', verifiedBy: ['metered'] },
      { id: 'D2-1', group: 'D-1', parent: 'D2', level: 'should', statement: 'Stop a response in progress', verifiedBy: [] },
    ],
    acceptanceCriteria: [{ id: 'metered', expected: 'Every call has a cost record', required: true }] }) });
const structuredDocs = [];
for (const kind of ['plan', 'spec', 'report', 'notes', 'other']) {
  const content = await readFile(new URL('../services/runner/code/internal/runner/artifacts/templates/' + kind + '.json', import.meta.url), 'utf8');
  const record = fixture.artifacts.agentPut({ collectionId: 'alpha', sessionId: session.id, title: 'Structured ' + kind, kind, format: 'json', content });
  structuredDocs.push({ record, field: Object.keys(JSON.parse(content))[1] });
}
const htmlSource = '<!doctype html><html><head><style>h2 { color: rgb(12, 34, 56) }</style></head><body>' +
  '<h2>Deploy preview</h2><details><summary>Metrics</summary>Latency</details>' +
  '<script>document.body.textContent = "script ran"</script>' +
  '<a href="https://example.invalid/">External link</a><img src="https://example.invalid/pixel">' +
  '<iframe src="https://example.invalid/frame"></iframe></body></html>';
const html = fixture.artifacts.agentPut({ collectionId: 'alpha', sessionId: session.id, title: 'Deploy preview', format: 'html', content: htmlSource });
fixture.artifacts.agentPut({ collectionId: 'alpha', sessionId: session.id, artifactId: html.id, content: htmlSource.replace('Latency', 'Throughput') });
const server = await createServer({ ...testViteCache(import.meta.url), configFile: false, logLevel: 'error', root: fileURLToPath(new URL('../apps/web', import.meta.url)), plugins: [react(), drawingAssets()], server: { host: '127.0.0.1', port: 0, proxy: { '/lazybox.bench.v1.RunnerService/': { target: fixture.url } } } });
let browser;
try {
  await server.listen(); await mkdir('.cache', { recursive: true });
  browser = await chromium.launch({ headless: true });
  const base = `http://127.0.0.1:${server.httpServer.address().port}`;
  const standalone = `${base}/?view=artifact&collection=alpha&artifact=${doc.id}#token=${fixture.token}`;
  const errors = [];
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, colorScheme: 'dark' });
  await collectContextPageErrors(context, errors);
  // The system print dialog is stubbed: the print sheet stays for the print media checks.
  await context.addInitScript(() => { window.__printed = 0; window.print = () => { window.__printed++; }; });
  const page = await context.newPage(); page.setDefaultTimeout(15000);
  // Long Markdown report with a summary, a quotation and a deep outline.
  const strategy = fixture.artifacts.agentPut({collectionId:'alpha',sessionId:session.id,kind:'report',format:'markdown',
    title:'Release strategy for moving from a pilot to a verified rollout',
    content:['**Engineering strategy · December 2026**', '## TL;DR',
      'Start with one customer and verify the fix against their exact release. Use the same test to decide which other releases can safely take the change.',
      '> Every rollout needs a way back to a known working version.',
      '## Reproduce the failure before changing code',
      'A customer reports an incorrect total after importing a spreadsheet. The test should capture the failing input, the software version and the expected result so the next engineer can repeat it.',
      '| Release | Test result | Decision |','| --- | --- | --- |','| Stable | Passed | Deploy |','| Preview | Failed | Investigate |','| =1+1 | -23 | Check, again |',
      '### Check the imported data','Compare the rows with the original spreadsheet.',
      '## Decide which releases can take the fix','Review the test history before deploying.',
      '## Keep a record of the rollout','Record the **version and result**.',
      '> [!METRICS]\n> - **92%** coverage\n> - **3 min** rollback\n> - **42** checks',
      '> [!COMPARISON]\n> - **Before** Inspect the logs.\n> - **After** Replay a failing import.',
      '> [!FINDING] The totals differ.', '> [!RECOMMENDATION] Replay the import.',
      '> [!VERIFIED] The replay passed.', '> [!RISK] Older clients may fail.',
      '> [!BLOCKER] Production access is pending.', '> [!PRINCIPLE] Make every result reproducible.',
      '> [!EVIDENCE] See the [test report](https://example.org/test).'].join('\n\n').replaceAll('|\n\n|','|\n|')});
  await page.setViewportSize({width:1800,height:960});
  await page.goto(standalone.replace(doc.id,strategy.id));
  await expect(page.locator('.doc-heading[data-summary]')).toBeVisible();
  await page.evaluate(()=>document.fonts.ready);
  const layout = await page.locator('.doc-layout').evaluate(el=>{
    const box=s=>el.querySelector(s).getBoundingClientRect();
    const prose=box('.doc-body>p'), rail=box('.doc-toc-rail'), title=box('.doc-title');
    const outer=el.getBoundingClientRect();
    return {gap:rail.left-prose.right, imbalance:Math.abs(prose.left-outer.left-(outer.right-rail.right)),
      titleHeight:title.height, prose:prose.width, table:box('.doc-table').width};
  });
  assert.ok(layout.gap>0 && layout.gap<180 && layout.imbalance<4,JSON.stringify(layout));
  assert.ok(layout.table>layout.prose && layout.titleHeight<140, JSON.stringify(layout));
  const widthChoice=page.getByRole('combobox',{name:'Reading width'});
  await widthChoice.selectOption('Compact');
  assert.ok((await page.locator('.doc-body>p').first().boundingBox()).width < layout.prose);
  await widthChoice.selectOption('Wide');
  assert.ok((await page.locator('.doc-body>p').first().boundingBox()).width > layout.prose);
  await widthChoice.selectOption('Comfortable');
  await page.getByRole('button',{name:'Expand table'}).click();
  const expandedTable=page.getByRole('dialog',{name:'Table, full screen'});
  await expect(expandedTable.getByRole('cell',{name:'Investigate'})).toBeVisible();
  const csv=page.waitForEvent('download');
  await expandedTable.getByRole('button',{name:'Export CSV'}).click();
  const csvFile=await csv;
  assert.equal(csvFile.suggestedFilename(),'table.csv');
  const rows=await readFile(await csvFile.path(),'utf8');
  assert.match(rows,/"Stable","Passed","Deploy"/);
  assert.ok(rows.includes(`"'=1+1","-23","Check, again"`));
  await page.keyboard.press('Escape');
  await expect(expandedTable).not.toBeVisible();
  await page.evaluate(()=>document.querySelector('.artifact-scroll').scrollTop=0);
  const body = page.locator('.doc-layout .doc-body');
  for (const name of ['Finding','Recommendation','Verified','Risk','Blocker','Metrics','Comparison']) {
    await expect(body.getByRole('note',{name,exact:true}).locator('svg')).toHaveCount(1);
  }
  await expect(body.locator('h2[data-section-number]')).toHaveCount(3);
  await expect(body.locator('.doc-principle')).toContainText('Make every result reproducible.');
  const compare = body.locator('.is-comparison li');
  const sideBySide = () => compare.evaluateAll(nodes=>nodes[0].getBoundingClientRect().top===nodes[1].getBoundingClientRect().top);
  await expect.poll(sideBySide).toBe(true);
  const progress = page.getByRole('progressbar',{name:'Reading progress'});
  await expect(progress).toHaveJSProperty('value',0);
  await reviewShot(page.locator('.artifact-scroll'),{path:'.cache/artifact-strategy.png'});
  await body.locator('.is-metrics').evaluate(node=>node.scrollIntoView());
  await expect.poll(()=>progress.evaluate(node=>node.value)).toBeGreaterThan(0);
  await reviewShot(page.locator('.artifact-scroll'),{path:'.cache/artifact-panels.png'});
  await page.getByLabel('Export',{exact:true}).click();
  const panelExport = page.waitForEvent('download');
  await page.getByRole('button',{name:'Download .html',exact:true}).click();
  const htmlText = await readFile(await (await panelExport).path(),'utf8');
  assert.match(htmlText, /<details class="doc-evidence" open/);
  assert.ok(htmlText.includes('test report'));
  await body.getByText('Evidence',{exact:true}).click();
  await expect(body.getByRole('link',{name:'test report'})).toBeVisible();
  await page.setViewportSize({width:390,height:844});
  await expect.poll(sideBySide).toBe(false);
  await expect.poll(()=>body.evaluate(el=>el.scrollWidth<=el.clientWidth+1)).toBe(true);
  await page.setViewportSize({width:1440,height:900});
  fixture.artifacts.agentPut({collectionId:'alpha',sessionId:session.id,artifactId:strategy.id,
    content:'## 1. Start here\n\nFirst section.\n\n## 2. Review the outcome\n\nSecond section.'});
  await page.reload();
  await expect(body.locator('h2')).toHaveCount(2);
  await expect(body.locator('h2[data-section-number]')).toHaveCount(0);
  const notesSource = JSON.stringify({schema:'notes.v1', topic:'What does the pilot deliver?',
    executiveSummary:'Run a ten-day pilot to see where teams lose time and which checks they can reuse.',
    entries:[
      '01 BUILD IT / A platform shaped by its builders\n\n1. Choose an internal customer.\n2. Agree on the [release criteria](https://example.org/release).\n3. Give the platform team ownership of recovery.',
      '02 RUN IT / More reliable agents\n1. Test the handoff.\n2. Keep the **regression test**.',
      '03 USE IT / More time for engineering\n\n1. Share test results.\n2. Automate status reports.',
      'Follow up on Friday.'
    ]});
  const pilot = fixture.artifacts.agentPut({collectionId:'alpha',sessionId:session.id,title:'Pilot outcomes',kind:'notes',format:'json',content:notesSource});
  await page.goto(standalone.replace(doc.id,pilot.id));
  const entries = page.locator('.field-entries');
  await expect(entries).toContainText('Follow up on Friday.');
  const panels = entries.locator('.note-panel');
  await expect(panels).toHaveCount(3);
  await expect(panels.first().locator('ol > li')).toHaveCount(3);
  await expect(panels.first().getByRole('link',{name:'release criteria'})).toBeVisible();
  await expect(panels.nth(1).locator('ol strong')).toHaveText('regression test');
  await expect(entries.locator(':scope > ol')).toHaveCount(0);
  const columns = () => panels.first().evaluate(el => {
    const label=el.querySelector('p').getBoundingClientRect(), body=el.querySelector('ol').getBoundingClientRect();
    return body.left >= label.right ? 'beside' : body.top >= label.bottom ? 'below' : 'overlap';
  });
  await expect.poll(columns).toBe('beside');
  await reviewShot(page.locator('.doc-body').first(),{path:'.cache/notes-panels.png'});
  await page.setViewportSize({width:390,height:844});
  await expect.poll(columns).toBe('below');
  await expect.poll(()=>entries.evaluate(el=>el.scrollWidth<=el.clientWidth+1)).toBe(true);
  await page.setViewportSize({width:1440,height:900});
  await expect(panels.first().locator('.note-label')).toHaveText('01 BUILD IT');
  for (const title of ['### Verify delivery', '**Verify delivery**']) {
    fixture.artifacts.agentPut({collectionId:'alpha',sessionId:session.id,artifactId:pilot.id,
      content:JSON.stringify({schema:'notes.v1',topic:'Single entry',entries:[title+'\n- Check results.\n- Share the report.']})});
    await page.reload();
    await expect(panels.locator(title.startsWith('#') ? 'h3' : 'p strong')).toContainText('Verify delivery');
    await expect(panels.locator('ul>li')).toHaveCount(2);
  }
  const replaySource = JSON.stringify({schema:'report.v1',
    executiveSummary:'Live requests stayed responsive during the replay. **Production capacity remains unverified.**',
    scope:'Local synthetic traffic on the main branch. No customer data or external services.',
    findings:['Live traffic stayed responsive. The replay shared four slots with new arrivals, with a measured p95 of 154.87 ms across 31 arrivals.',
      'Duplicate requests returned the original task. Changing intent under an existing key was rejected. See [the test run](https://example.org/run).'],
    evidence:['90 replay windows · 363 unique admissions · 18 retries','362 completions and one permanent refusal.'],
    verificationGaps:['Production traffic and cloud storage remain untested.']});
  const replay = fixture.artifacts.agentPut({collectionId:'alpha',sessionId:session.id,title:'Historical replay alongside live work',kind:'report',format:'json',content:replaySource});
  await page.goto(standalone.replace(doc.id,replay.id));
  const index = page.getByRole('navigation',{name:'Report overview'});
  await expect(index.getByRole('button')).toHaveCount(3);
  await expect(page.locator('.field-findings .report-lead').first()).toHaveText('Live traffic stayed responsive.');
  await expect(page.locator('.field-findings a[href="https://example.org/run"]')).toBeVisible();
  const summary = page.locator('.doc-body > .field-executiveSummary:first-child');
  await expect(summary.locator('strong')).toHaveText('Production capacity remains unverified.');
  await reviewShot(page,{path:'.cache/report-overview.png'});
  await page.getByRole('button',{name:'Scan findings'}).click();
  await expect(page.locator('.report-detail').first()).toBeHidden();
  await expect(page.locator('.field-verificationGaps')).toBeVisible();
  await page.getByRole('button',{name:'Show full findings'}).click();
  await expect(page.locator('.report-detail').first()).toBeVisible();
  const evidence = page.locator('.field-evidence');
  await evidence.locator('summary').click();
  await expect(evidence.locator('ul')).toBeHidden();
  await index.getByRole('button',{name:/Evidence/}).click();
  await expect(evidence.locator('ul')).toBeVisible();
  await index.getByRole('button',{name:/Verification gap/}).click();
  await expect(page.locator('.field-verificationGaps h2')).toBeFocused();
  await page.setViewportSize({width:390,height:844});
  await expect(index).toBeVisible();
  await expect.poll(()=>index.evaluate(el=>el.clientWidth>0 && el.scrollWidth<=el.clientWidth+1)).toBe(true);
  await page.setViewportSize({width:1440,height:900});
  await page.getByLabel('Export',{exact:true}).click();
  const handoffFile = page.waitForEvent('download');
  await page.getByRole('button',{name:'Download handoff · v1'}).click();
  const snapshot = JSON.parse(await readFile(await (await handoffFile).path(),'utf8'));
  assert.equal(snapshot.content,replaySource);
  assert.equal(snapshot.origin.artifactId,replay.id);
  assert.equal(snapshot.parent,null);
  await page.getByLabel('Artifact actions', {exact:true}).click();
  await page.getByRole('button',{name:'Draft TL;DR in chat…'}).click();
  const summaryChat = page.getByRole('complementary',{name:'Agent companion'});
  await summaryChat.getByRole('combobox',{name:'Conversation',exact:true}).selectOption(session.id);
  const summaryDraft = summaryChat.getByRole('textbox',{name:'Message',exact:true});
  await expect(summaryDraft).toHaveValue(/executive summary.*Leave the artifact unchanged/);
  await expect(summaryDraft).toHaveValue(new RegExp(replay.id + ' --version 1'));
  await summaryDraft.fill('');
  await summaryChat.getByRole('button',{name:'Close agent companion'}).click();
  await page.goto(standalone);
  await page.getByLabel('Version', { exact: true }).selectOption('1');
  await page.getByLabel('Artifact actions', { exact: true }).click();
  await page.getByText('Create implementation roadmap…', { exact: true }).click();
  const roadmap = page.getByRole('dialog', { name: 'Create implementation roadmap' });
  await roadmap.getByLabel('Include a review').selectOption(structuredDocs.find(item => item.record.kind === 'report').record.id);
  while (await roadmap.getByRole('button', { name: 'Remove milestone' }).count() > 1) await roadmap.getByRole('button', { name: 'Remove milestone' }).last().click();
  await roadmap.getByLabel('Milestone title').fill('Deliver the first slice');
  await roadmap.getByLabel('Deliverable').fill('Ship the fix');
  await roadmap.getByLabel('Definition of done (one per line)').fill('Verify the original regression.');
  await roadmap.getByRole('button', { name: 'Save roadmap' }).click();
  await expect(page.getByRole('heading', { name: 'Deliver the first slice' })).toBeVisible();
  await page.getByLabel('Export', { exact: true }).click();
  const missionDownload = page.waitForEvent('download');
  await page.getByRole('button', { name: 'Download mission plan' }).click();
  const savedMission = JSON.parse(await readFile(await (await missionDownload).path(), 'utf8'));
  assert.equal(savedMission.tasks[0].key, 'M1');
  assert.match(savedMission.tasks[0].brief, /Verify the original regression/);
  await page.route('**/GetFactoryDraft', route => route.fulfill({ json: {} }));
  await page.getByRole('button', { name: 'Start Factory project' }).click();
  const factoryLaunch = page.getByRole('dialog', { name: 'Start Factory project' });
  await expect(factoryLaunch.locator('.factory-stage')).toBeVisible();
  await factoryLaunch.getByRole('button', { name: 'Preview project (1)' }).click();
  await expect(factoryLaunch.getByText('Pinned roadmap brief')).toBeVisible();
  await expect(factoryLaunch.locator('pre')).toContainText('v1 · workspace alpha');
  await expect(factoryLaunch.locator('pre')).toContainText('Verify the original regression.');
  const creation = /RunnerService\/SaveFactoryDraft$/;
  let requested;
  await page.route(creation, async route => {
    requested = route.request().postDataJSON().request;
    await route.fulfill({ status: 400, contentType: 'application/json', body: JSON.stringify({ code: 'failed_precondition', message: 'Fixture received roadmap' }) });
  });
  await factoryLaunch.getByText('Advanced settings', { exact: true }).click();
  await factoryLaunch.getByRole('combobox', { name: 'Delivery', exact: true }).selectOption('report');
  await factoryLaunch.getByLabel('Coordinator', { exact: true }).selectOption('claude-default');
  assert.equal(requested, undefined);
  await factoryLaunch.getByRole('button', { name: 'Start planning' }).click();
  await expect(factoryLaunch.getByText('Fixture received roadmap')).toBeVisible();
  assert.match(requested.goal, /Source roadmap .+ v1 · workspace alpha/);
  assert.match(requested.goal, /Verify the original regression/);
  await page.unroute(creation);
  await factoryLaunch.getByRole('button', { name: 'Close', exact: true }).click();
  await page.getByLabel('Artifact actions', { exact: true }).click();
  await page.getByRole('button', { name: 'Edit roadmap milestones…' }).click();
  const editMilestones = page.getByRole('dialog', { name: 'Edit roadmap milestones' });
  await editMilestones.getByLabel('Phase', { exact: true }).fill('Verification');
  await editMilestones.getByRole('button', { name: 'Save roadmap' }).click();
  await expect(page.getByLabel('Version', { exact: true })).toHaveValue('2');
  const phase = page.getByRole('region', { name: 'Verification', exact: true });
  await expect(phase.getByRole('heading', { name: 'Verification' })).toBeVisible();
  await expect(phase).toContainText('0 of 1 accepted');
  const checkpoint = phase.getByRole('article', { name: 'Deliver the first slice' });
  await expect(checkpoint.getByRole('region', { name: 'Definition of done' })).toContainText('Verify the original regression.');
  await expect(checkpoint).toContainText('Open');
  await expect(page.getByRole('button', { name: /Source review.*Structured report/ })).toBeVisible();
  await page.getByLabel('Artifact actions', { exact: true }).click();
  await page.getByText('Draft mission proposal in chat…').click();
  await page.getByRole('combobox', { name: 'Conversation', exact: true }).selectOption(session.id);
  await expect(page.getByRole('textbox', { name: 'Message', exact: true })).toHaveValue(/Prepare a mission proposal[\s\S]*Source design:[\s\S]*--version 1/);
  await page.getByRole('button', { name: /Source design.*v1/ }).click();
  await expect(page.getByLabel('Version', { exact: true })).toHaveValue('1');
  await expect(page.getByRole('button', { name: /Roadmap · Implementation roadmap/ })).toBeVisible();
  const relatedDraft = page.getByRole('complementary', { name: 'Agent companion' }).getByRole('textbox', { name: 'Message', exact: true });
  await relatedDraft.fill('');
  await page.getByRole('button', { name: 'Add to companion', exact: true }).click();
  await expect(relatedDraft).toHaveValue(new RegExp(doc.id + ' --version 1'));
  assert.equal((await relatedDraft.inputValue()).trim().split('\n').length, 1, 'the companion drafts only the pinned reference');
  await relatedDraft.fill('');
  await page.goto(standalone.replace(doc.id, road.id));
  const launch = page.getByRole('article', { name: 'Release', exact: true });
  await expect(launch).toContainText('Blocked');
  await expect(launch).toContainText('Lin');
  await expect(launch.getByRole('region', { name: 'Open decisions' })).toContainText('Which signing key?');
  await launch.getByRole('link', { name: 'Prototype' }).click();
  await expect(page.getByRole('heading', { name: 'Prototype', exact: true })).toBeFocused();
  await expect(page.getByRole('region', { name: 'Verification evidence' })).toContainText('Build 42');
  await page.goto(standalone.replace(doc.id, verdict.id));
  await expect(page.getByRole('heading', { name: /Blocked on the workspace files when published \(2a7f9c11\)/ })).toBeVisible();
  await expect(page.getByText('The technical verdict below is unchanged.')).toBeVisible();
  await expect(page.getByRole('row').filter({ hasText: 'generate' })).toContainText('blocked run:e/2 (exit 1), output no longer kept');
  await expect(page.getByRole('row').filter({ hasText: 'storage' })).toContainText('passed');
  for (const { record, field } of structuredDocs) {
    await page.goto(standalone.replace(doc.id, record.id));
    await expect(page.getByRole('heading', { name: field[0].toUpperCase() + field.slice(1), exact: true })).toBeVisible();
  }
  await page.goto(standalone.replace(doc.id, requirementSet.id));
  await expect(page.getByText('2 must · 1 should · 0 may · 1 not yet verified by a criterion')).toBeVisible();
  await expect(page.getByRole('heading', { name: 'D. Cost control', exact: true, level: 3 })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'D-1. Budgets', exact: true, level: 4 })).toBeVisible();
  await expect(page.getByRole('row').filter({ hasText: 'Meter every call' })).toContainText('Budgets need it');
  await expect(page.getByRole('row').filter({ hasText: 'Stop a response in progress' })).toContainText('↳ D2-1');
  await expect(page.getByRole('row').filter({ hasText: 'Every call has a cost record' })).toContainText('D1, D2');
  const planPage = structuredDocs.find(item => item.record.kind === 'plan').record;
  await page.goto(standalone.replace(doc.id, planPage.id));
  await expect(page.getByRole('region', { name: 'Steps' }).locator('ol > li')).toHaveText(['Verify the build']);
  await expect(page.getByRole('region', { name: 'Completion checks' })).toContainText('Smoke test passes');
  const structuredSpec = structuredDocs.find(item => item.record.kind === 'spec').record;
  await page.goto(standalone.replace(doc.id, structuredSpec.id));
  await expect(page.getByRole('region', { name: 'Requirements', exact: true })).toContainText('Describe required behavior');
  await expect(page.getByRole('region', { name: 'Acceptance criteria' })).toContainText('Describe an observable outcome');
  await page.getByLabel('Artifact actions', { exact: true }).click();
  await page.getByText('Create implementation roadmap…', { exact: true }).click();
  assert.ok((await roadmap.getByLabel('Milestone title').evaluateAll(nodes => nodes.map(node => node.value))).includes('Requirements'));
  await roadmap.getByRole('button', { name: 'Cancel' }).click();
  const specSource = page.getByRole('textbox', { name: 'Artifact source', exact: true });
  await page.getByRole('tab', { name: 'Source' }).click();
  await page.getByRole('button', { name: 'Edit source' }).click();
  const editedSpec = JSON.parse(await specSource.inputValue());
  editedSpec.problem = 'Confirm the release on a second display';
  await specSource.fill('{');
  await page.getByRole('button', { name: 'Save version' }).click();
  await expect(specSource).toHaveAttribute('aria-invalid', 'true');
  await specSource.fill(JSON.stringify(editedSpec, null, 2));
  await page.getByRole('tab', { name: 'Document' }).click();
  await page.getByRole('tab', { name: 'Source' }).click();
  await expect(specSource).toHaveValue(JSON.stringify(editedSpec, null, 2));
  await page.getByRole('button', { name: 'Save version' }).click();
  await expect(page.getByLabel('Version', { exact: true })).toHaveValue('2');
  await expect(page.locator('.artifact-source-pane pre')).toContainText(editedSpec.problem);
  await page.getByRole('button', { name: 'Edit source' }).click();
  await specSource.fill(JSON.stringify({ ...editedSpec, problem: 'My unsaved revision' }));
  fixture.artifacts.agentPut({ collectionId: 'alpha', artifactId: structuredSpec.id, content: JSON.stringify({ ...editedSpec, problem: 'A concurrent revision' }) });
  // The update may already have disabled Save. A native click then does
  // nothing, just as it would for a person. Both orders must keep the draft.
  const saveDraft = page.getByRole('button', { name: 'Save version' });
  await saveDraft.evaluate(button => button.click());
  await expect(page.getByRole('button', { name: 'View v3' })).toBeVisible();
  await expect(saveDraft).toBeDisabled();
  await expect(specSource).toHaveValue(/My unsaved revision/);
  await page.reload();
  await page.getByRole('tab', { name: 'Source' }).click();
  await expect(specSource).toHaveValue(/My unsaved revision/);
  await expect(page.getByRole('button', { name: 'Save version' })).toBeDisabled();
  await page.getByRole('button', { name: 'Discard draft' }).click();
  await expect(page.locator('.artifact-source-pane pre')).toContainText('A concurrent revision');
  await page.getByLabel('Version', { exact: true }).selectOption('1');
  await expect(page.getByRole('button', { name: 'Edit source' })).toHaveCount(0);
  await page.goto(standalone.replace(doc.id, todo.id));
  const checkbox = page.getByRole('checkbox', { name: 'You: Verify phone' });
  await expect(page.getByText('2 of 3 complete', { exact: true })).toBeVisible();
  await expect(page.getByText('1 task left', {exact:true})).toBeVisible();
  const remaining = page.getByRole('button', {name:'Remaining only', exact:true});
  await expect(page.locator('.artifact-checklist .task-text').first()).toHaveCSS('font-size', '15px');
  await reviewShot(page,{path:'.cache/checklist-reader.png'});
  await remaining.click();
  await expect(page.getByRole('checkbox')).toHaveCount(1);
  await expect(checkbox).toBeVisible();
  await page.setViewportSize({ width:390, height:844 });
  await expect.poll(() => page.locator('.artifact-task-progress').evaluate(el => el.scrollWidth <= el.clientWidth + 1)).toBe(true);
  await page.setViewportSize({ width:1440, height:900 });
  await remaining.click();
  await expect(page.getByRole('checkbox')).toHaveCount(3);
  await page.getByRole('button', { name: 'Draft remaining tasks in chat' }).click();
  const taskChat = page.getByRole('complementary', { name: 'Agent companion' });
  await taskChat.getByRole('combobox', { name: 'Conversation' }).selectOption(session.id);
  const taskDraft = taskChat.getByRole('textbox', { name: 'Message', exact: true });
  await expect(taskDraft).toHaveValue(new RegExp(todo.id + ' --version 1[\\s\\S]*items marked todo'));
  await taskDraft.fill('');
  await taskChat.getByRole('button', { name: 'Close agent companion' }).click();
  await page.reload();
  await checkbox.click();
  await expect(page.getByLabel('Version', { exact: true })).toHaveValue('2');
  await expect(checkbox).toBeChecked();
  await expect(page.getByText('3 of 3 complete', { exact: true })).toBeVisible();
  await expect(page.getByText('All tasks checked', {exact:true})).toBeVisible();
  await expect(remaining).toHaveCount(0);
  await expect(page.getByRole('button', { name: /remaining tasks/i })).toHaveCount(0);
  await page.getByLabel('Version', { exact: true }).selectOption('1');
  await expect(checkbox).toBeDisabled();
  await expect(page.getByRole('button', { name: /remaining tasks/i })).toHaveCount(0);
  await expect(checkbox).not.toBeChecked();
  await page.goto(standalone.replace(doc.id, html.id));
  const preview = page.frameLocator('iframe[title="HTML artifact"]');
  await expect(preview.getByRole('heading', { name: 'Deploy preview' })).toHaveCSS('color', 'rgb(12, 34, 56)');
  await preview.getByText('Metrics').click();
  await expect(preview.getByText('Throughput')).toBeVisible();
  await expect(preview.locator('script, iframe, [href], [src]')).toHaveCount(0);
  // Isolated: no script may run (the sandbox omits allow-scripts, and its policy forbids them); same-origin only so the reader measures it.
  await expect(page.locator('iframe[title="HTML artifact"]')).toHaveAttribute('sandbox', 'allow-same-origin');
  await expect(preview.locator('meta[http-equiv="Content-Security-Policy"]')).toHaveAttribute('content', /default-src 'none'/);
  await page.getByRole('tab', { name: 'Source' }).click();
  await expect(page.locator('.artifact-source-pane pre')).toContainText('<script>');
  await page.getByRole('tab', { name: 'Changes' }).click();
  await expect(page.getByRole('region', { name: 'Changes from v1 to v2' })).toContainText('Throughput');
  await page.getByRole('tab', { name: 'Document' }).click();
  await page.getByLabel('Version', { exact: true }).selectOption('1');
  await expect(preview.getByText('Latency')).toHaveCount(1);
  await page.getByRole('tab', { name: 'Source' }).click();
  await page.locator('.artifact-source-pane pre').evaluate(node => {
    const range = document.createRange();
    range.selectNodeContents(node);
    getSelection().removeAllRanges();
    getSelection().addRange(range);
  });
  const sendsBefore = fixture.mutations.filter(call => call.method === 'Apply').length;
  await page.getByRole('button', { name: 'Discuss selection with agent companion' }).click();
  const chat = page.getByRole('complementary', { name: 'Agent companion' });
  await expect(chat.getByRole('combobox', { name: 'Conversation' })).toHaveValue('');
  await chat.getByRole('combobox', { name: 'Conversation' }).selectOption(session.id);
  const draft = chat.getByRole('textbox', { name: 'Message', exact: true });
  await expect(draft).toHaveValue(/--version 1[\s\S]*Selected excerpt:\n> .*Latency/);
  await expect(page.getByRole('separator', { name: 'Resize the chat' })).toBeVisible();
  await page.setViewportSize({ width: 650, height: 900 });
  await expect(chat).toBeVisible();
  await expect(page.getByRole('separator', { name: 'Resize the chat' })).toBeHidden();
  await page.setViewportSize({ width: 1440, height: 900 });
  await chat.getByRole('button', { name: 'Close agent companion' }).click();
  await expect(chat).toHaveCount(0);
  await expect(page.getByLabel('Version', { exact: true })).toHaveValue('1');
  assert.equal(fixture.mutations.filter(call => call.method === 'Apply').length, sendsBefore, 'opening artifact chat must not send a prompt');
  await page.getByRole('tab', { name: 'Document' }).click();
  await page.getByLabel('Export', { exact: true }).click();
  const downloadPromise = page.waitForEvent('download');
  await page.getByRole('button', { name: 'Download .html' }).click();
  const download = await downloadPromise;
  assert.equal(download.suggestedFilename(), 'deploy-preview.html');
  assert.equal(await readFile(await download.path(), 'utf8'), htmlSource);
  await page.getByRole('button', { name: 'Republish v1' }).click();
  await expect(page.getByLabel('Version', { exact: true })).toHaveValue('3');
  await page.getByRole('tab', { name: 'Source' }).click();
  await expect(page.locator('.artifact-source-pane pre')).toHaveText(htmlSource);

  // An HTML artifact reads like a Markdown one: the same column, no box or scroll of its own, the
  // reader's face and colours, its repeated title dropped, its headings the outline, a reading time.
  const sectionText = (name) => `<h2>${name}</h2>` + Array.from({ length: 6 }, (_, i) => `<p>${name} paragraph ${i + 1}: ${'the release keeps every workspace running while it upgrades. '.repeat(4)}</p>`).join('');
  const notes = fixture.artifacts.agentPut({ collectionId: 'alpha', sessionId: session.id, title: 'Release notes', format: 'html',
    content: `<h1>Release notes</h1><p>What changed in this release.</p>${sectionText('Highlights')}${sectionText('Fixes')}${sectionText('Upgrade')}` });
  await page.goto(standalone.replace(doc.id, notes.id));
  const notesFrame = page.locator('iframe[title="HTML artifact"]');
  const notesDoc = page.frameLocator('iframe[title="HTML artifact"]');
  await expect(notesDoc.getByText('What changed in this release.')).toBeVisible();
  await expect(notesDoc.locator('h1')).toHaveCount(0);
  await expect(page.getByRole('heading', { level: 1, name: 'Release notes' })).toHaveCount(1);
  await expect(page.locator('.doc-meta')).toContainText('min read');
  await expect.poll(() => notesFrame.evaluate(frame => {
    const root = frame.contentDocument.documentElement;
    return frame.clientHeight > 900 && root.scrollHeight <= frame.clientHeight + 1;
  }), { message: 'the frame is as tall as its page, with no scroll of its own' }).toBe(true);
  const look = await notesFrame.evaluate(frame => {
    const body = frame.contentDocument.body, reader = getComputedStyle(frame.parentElement);
    const inside = frame.contentWindow.getComputedStyle(body), root = frame.contentWindow.getComputedStyle(frame.contentDocument.documentElement);
    return { font: inside.fontFamily, color: inside.color, reader: reader.color, background: root.backgroundColor, frame: getComputedStyle(frame).borderTopWidth };
  });
  assert.match(look.font, /Inter/, 'the reader\'s face');
  assert.equal(look.color, look.reader, 'the reader\'s text colour');
  assert.equal(look.background, 'rgba(0, 0, 0, 0)', 'no box of its own');
  assert.equal(look.frame, '0px');
  const htmlToc = page.getByRole('navigation', { name: 'On this page' });
  await expect(htmlToc.getByRole('link')).toHaveText(['Highlights', 'Fixes', 'Upgrade']);
  await htmlToc.getByRole('link', { name: 'Upgrade' }).click();
  await expect(htmlToc.getByRole('link', { name: 'Upgrade' })).toHaveAttribute('aria-current', 'location');
  await expect.poll(() => page.locator('.artifact-scroll').evaluate(node => node.scrollTop)).toBeGreaterThan(400);
  await reviewShot(page, { path: '.cache/artifact-reader-html.png' });
  // A page that sets html, body { height: 100% } is measured by its content, never by the frame it fills.
  const full = fixture.artifacts.agentPut({ collectionId: 'alpha', sessionId: session.id, title: 'Full height', format: 'html',
    content: `<style>html,body{height:100%}</style>${sectionText('Alpha')}${sectionText('Beta')}<details><summary>Appendix</summary>${'<p>Appendix line.</p>'.repeat(30)}</details><p>The last line.</p>` });
  await page.goto(standalone.replace(doc.id, full.id));
  const fullFrame = page.locator('iframe[title="HTML artifact"]');
  await expect(page.frameLocator('iframe[title="HTML artifact"]').getByText('The last line.')).toBeAttached();
  await expect.poll(() => fullFrame.evaluate(frame => {
    const last = [...frame.contentDocument.querySelectorAll('p')].at(-1).getBoundingClientRect();
    return frame.clientHeight > 900 && last.bottom <= frame.clientHeight;
  }), { message: 'the whole page shows, its last line inside the frame' }).toBe(true);
  assert.equal(await fullFrame.getAttribute('data-scrolls'), null, 'a page that fills its frame is not a runaway');
  // Its content grows past its 100% body when a details opens, and the frame follows; closed again, it gives the room back.
  const closedHeight = await fullFrame.evaluate(frame => frame.clientHeight);
  await page.frameLocator('iframe[title="HTML artifact"]').getByText('Appendix', { exact: true }).click();
  await expect.poll(() => fullFrame.evaluate(frame => frame.clientHeight)).toBeGreaterThan(closedHeight + 300);
  await page.frameLocator('iframe[title="HTML artifact"]').getByText('Appendix', { exact: true }).click();
  await expect.poll(() => fullFrame.evaluate(frame => frame.clientHeight)).toBeLessThan(closedHeight + 5);
  // A page as tall as its frame (slides at 100vh) cannot grow it forever: it scrolls in place instead.
  const slides = fixture.artifacts.agentPut({ collectionId: 'alpha', sessionId: session.id, title: 'Slides', format: 'html',
    content: '<style>section{min-height:100vh;padding-bottom:40px}</style><section><h2>One</h2></section><section><h2>Two</h2></section>' });
  await page.goto(standalone.replace(doc.id, slides.id));
  const slideFrame = page.locator('iframe[title="HTML artifact"]');
  await expect(slideFrame).toHaveAttribute('data-scrolls', 'true');
  const settled = await slideFrame.evaluate(frame => frame.clientHeight);
  assert.ok(settled > 300 && settled < 2000, `a bounded frame (${settled}px)`);
  // A page whose height answers the frame's the other way round (short in a tall frame, tall in a short one) would
  // resize the frame on every frame for ever: after a few turns it keeps a bounded height too.
  const flapping = fixture.artifacts.agentPut({ collectionId: 'alpha', sessionId: session.id, title: 'Flapping', format: 'html',
    content: '<style>div{height:900px}@media (min-height:500px){div{height:100px}}</style><div>Flaps</div>' });
  await page.goto(standalone.replace(doc.id, flapping.id));
  const flapFrame = page.locator('iframe[title="HTML artifact"]');
  await expect(flapFrame).toBeVisible();
  // Whichever way it ends (bounded and scrolling in place, or at rest), the frame stops resizing: ten readings alike.
  const readings = async () => { const seen = new Set(); for (let i = 0; i < 10; i++) { seen.add(await flapFrame.evaluate(frame => frame.clientHeight)); await page.waitForTimeout(60); } return seen.size; };
  await expect.poll(readings, { message: 'the frame stopped resizing', timeout: 15000 }).toBe(1);
  // A page millions of pixels tall is not sized to: it scrolls in place.
  const endless = fixture.artifacts.agentPut({ collectionId: 'alpha', sessionId: session.id, title: 'Endless', format: 'html',
    content: '<div style="height:30000000px">Endless</div>' });
  await page.goto(standalone.replace(doc.id, endless.id));
  const endlessFrame = page.locator('iframe[title="HTML artifact"]');
  await expect(endlessFrame).toHaveAttribute('data-scrolls', 'true');
  assert.ok(await endlessFrame.evaluate(frame => frame.clientHeight) < 2000, 'a bounded frame for an endless page');

  // An artifact without an originating conversation uses the workspace’s new-chat form.
  const standaloneNote = fixture.artifacts.agentPut({ collectionId: 'alpha', title: 'Workspace note', content: 'Notes for a new discussion.' });
  await page.goto(standalone.replace(doc.id, standaloneNote.id));
  await page.getByRole('button', { name: 'Agent companion', exact: true }).click();
  await expect(chat.getByRole('combobox', { name: 'Conversation' })).toHaveValue('');
  assert.equal(fixture.mutations.filter(call => call.method === 'OpenSession').length, 0, 'the chat pane does not start an agent');
  await chat.getByRole('button', { name: /^Start Claude/ }).click();
  await expect(draft).toHaveValue('');
  const started = fixture.mutations.find(call => call.method === 'OpenAssistant' && call.body.purpose === 'artifact');
  assert.match(started?.body.context, /Workspace note/);
  assert.equal(started.body.artifactId, standaloneNote.id);
  assert.equal(started.body.artifactVersion, 1);
  assert.equal(started?.body.collectionId, 'alpha');
  assert.equal(fixture.mutations.filter(call => call.method === 'Apply').length, sendsBefore, 'starting the selected conversation must not send a user message');

  const noteDraft = await draft.inputValue();
  await draft.fill(noteDraft + '\n\nCould you check this?');
  await chat.getByRole('button', { name: 'Close agent companion' }).click();
  await expect(chat).toHaveCount(0);
  await page.getByRole('button', { name: 'Agent companion', exact: true }).click();
  await expect(draft).toHaveValue(noteDraft + '\n\nCould you check this?');
  await draft.press('Enter');
  await expect.poll(() => fixture.mutations.filter(call => call.method === 'Apply' && call.body.message).length).toBe(sendsBefore + 1);
  const discussion = fixture.mutations.find(call => call.method === 'Apply' && call.body.message);
  assert.doesNotMatch(JSON.stringify(discussion.body.message), /Workspace note/);
  assert.match(JSON.stringify(discussion.body.message), /Could you check this/);
  assert.equal(fixture.sessions.find(item => item.id === discussion.body.sessionId)?.collectionId, 'alpha');

  // The box is empty while the message is sent too: Snippets is back once it has been.
  await expect(draft).toHaveValue('');
  await expect(chat.getByRole('button', { name: 'Snippets', exact: true })).toBeEnabled();
  // Reopening a saved companion keeps the prompt empty; an explicit selection is still offered.
  await page.reload();
  await page.getByRole('button', { name: 'Agent companion', exact: true }).click();
  await expect(chat.getByRole('combobox', { name: 'Conversation' })).toHaveValue(discussion.body.sessionId);
  await expect(draft).toHaveValue('');
  await page.reload();
  await page.getByText('Notes for a new discussion.', { exact: true }).first().evaluate(node => {
    const range = document.createRange();
    range.selectNodeContents(node);
    getSelection().removeAllRanges();
    getSelection().addRange(range);
  });
  await page.getByRole('button', { name: 'Discuss selection with agent companion' }).click();
  await expect(draft).toHaveValue(/Selected excerpt:[\s\S]*Notes for a new discussion/);

  // A discussion pins its source revision and keeps the chat beside the diff.
  const reviewDoc = fixture.artifacts.agentPut({ collectionId: 'alpha', sessionId: session.id, title: 'Revision review', content: '## Scope\n\nKeep the original wording.' });
  await page.goto(standalone.replace(doc.id, reviewDoc.id));
  const reviewPage = page.getByRole('article', { name: 'Revision review' });
  await reviewPage.getByRole('button', { name: 'Agent companion', exact: true }).click();
  await chat.getByRole('combobox', { name: 'Conversation' }).selectOption(session.id);
  await expect(draft).toHaveValue(/Revision review/);
  await draft.fill('Could we make this clearer?');
  const publishReview = wording => fixture.artifacts.agentPut({ collectionId: 'alpha', sessionId: session.id, artifactId: reviewDoc.id, content: '## Scope\n\n' + wording });
  publishReview('Use clearer wording.');
  await expect(reviewPage.getByRole('button', { name: 'Review update' })).toBeVisible({ timeout: 10000 });
  await expect(reviewPage.locator('.artifact-document')).toContainText('Keep the original wording.');
  await reviewPage.getByRole('button', { name: 'Review update' }).click();
  const comparison = reviewPage.getByRole('region', { name: 'Rendered changes' });
  await expect(reviewPage.getByRole('heading', { name: 'Changes', exact: true })).toBeFocused();
  await expect(comparison).toContainText('Use clearer wording.');
  await expect(comparison).toContainText('Keep the original wording.');
  await expect(reviewPage.getByRole('combobox', { name: 'Compare with' })).toHaveValue('1');
  await expect(draft).toHaveValue('Could we make this clearer?');
  publishReview('Use the final wording.');
  await expect(reviewPage.getByRole('button', { name: 'Review update' })).toBeVisible({ timeout: 10000 });
  await expect(comparison).toContainText('Use clearer wording.');
  await expect(comparison).not.toContainText('Use the final wording.');
  await reviewPage.getByRole('button', { name: 'Review update' }).click();
  await expect(comparison).toContainText('Use the final wording.');
  await reviewPage.getByRole('button', { name: 'Read latest' }).click();
  await expect(reviewPage.locator('.artifact-document')).toContainText('Use the final wording.');
  await expect(draft).toHaveValue('Could we make this clearer?');

  await page.goto(standalone.replace(doc.id, shellDoc.id));
  const shellReviews = page.getByRole('button', { name: 'Review in terminal' });
  await expect(shellReviews).toHaveCount(3);
  assert.equal(fixture.terminals.size, 0, 'reading an artifact does not start a shell');
  await shellReviews.first().click();
  const shellDock = page.getByRole('region', { name: 'Artifact terminal' });
  await expect(shellDock).toBeVisible();
  await expect.poll(() => [...fixture.terminals.values()][0]?.input).toEqual(['printf workspace']);
  const workspaceShell = [...fixture.terminals.values()][0];
  assert.equal(workspaceShell.collectionId, 'alpha');
  await shellDock.locator('.xterm-helper-textarea').press('Enter');
  await expect.poll(() => workspaceShell.input).toEqual(['printf workspace', '\r']);
  assert.match(workspaceShell.output.toString(), /ran: printf workspace/);
  await page.getByRole('button', { name: 'Hide artifact terminal' }).click();
  await expect(shellDock).toHaveCount(0);
  await shellReviews.nth(1).click();
  await expect.poll(() => [...fixture.terminals.values()].find(t => t.place === 'user-home')?.input)
    .toEqual(['example-tool login --profile dev']);
  await shellReviews.last().click();
  await expect(page.getByRole('alert').filter({ hasText: 'cannot hold a multi-line paste' })).toBeVisible();
  assert.deepEqual([...fixture.terminals.values()].at(-1)?.input, [], 'a shell without bracketed paste receives no script');


  await page.goto(standalone);
  const article = page.getByRole('article', { name: 'Datasource migration' });
  const reader = article.locator('.artifact-scroll');

  // The kind in the toolbar; the title once, who wrote it, when, which version, how long.
  await expect(article.getByRole('heading', { name: 'Datasource migration', level: 1 })).toBeVisible();
  await expect(article.locator('.doc-body h1')).toHaveCount(0);
  await expect(article.getByLabel('Kind', { exact: true })).toHaveValue('spec');
  await expect(article.locator('.doc-meta')).toContainText('Published by an agent');
  await expect(article.locator('.doc-meta')).toContainText(/\d+ min read/);
  await expect(article.getByLabel('Version', { exact: true })).toHaveValue('2');
  // The reading column keeps a readable measure, in the bundled reading face.
  const measure = await article.locator('.doc-body > p').first().evaluate(p => ({ width: p.getBoundingClientRect().width, size: parseFloat(getComputedStyle(p).fontSize), font: getComputedStyle(p).fontFamily }));
  assert.ok(measure.width / measure.size >= 33 && measure.width / measure.size <= 46, `measure of ${measure.width / measure.size}em`);
  assert.ok(measure.size >= 15, `body text at ${measure.size}px`);
  assert.match(measure.font, /Inter Variable/);
  await expect.poll(() => page.evaluate(() => document.fonts.check('16px "Inter Variable"', 'Read') && document.fonts.check('40px "Newsreader Variable"'))).toBe(true);

  const edges = await article.evaluate(node => {
    const left = selector => node.querySelector(selector).getBoundingClientRect().left;
    return ['.doc-column', '.doc-title', '.doc-body > p', '.doc-body > h2', '.doc-body > .code-block']
      .map(left);
  });
  assert.ok(Math.max(...edges) - Math.min(...edges) <= 1, `document blocks share one left edge: ${edges}`);

  // Callouts: the label leaves the text and becomes the callout's head.
  await expect(article.locator('.doc-callout')).toHaveCount(3);
  for (const kind of ['Decision', 'Warning', 'Note']) await expect(article.getByRole('note', { name: kind, exact: true })).toBeVisible();
  await expect(article.getByRole('note', { name: 'Decision' })).toContainText('Move reads to the new datasource first');
  await expect(article.locator('.doc-callout')).not.toContainText(['**']);
  assert.equal(await article.locator('.doc-body blockquote').count(), 0, 'no callout is left as a plain quote');

  // Tables: their own frame, a sticky header, status pills.
  const rollout = article.getByRole('region', { name: 'Table' }).first();
  await expect(rollout.locator('thead th').first()).toHaveCSS('position', 'sticky');
  await expect(rollout.locator('.doc-pill.tone-ok').first()).toHaveText('Done');
  await expect(rollout.locator('.doc-pill.tone-info')).toHaveText('In progress');
  // Task lists, code with its language and copy, footnotes.
  await expect(article.locator('.task-list-item input[type=checkbox]')).toHaveCount(5);
  await expect(article.locator('.task-list-item input[type=checkbox]:checked')).toHaveCount(3);
  // A task with inline code reads as one sentence beside its checkbox: every
  // line starts at the same edge, and no code span or text run gets a column.
  const taskLines = await article.locator('.task-list-item').filter({ hasText: 'Reconciliation job' }).evaluate(item => {
    const starts = new Map();
    const walker = document.createTreeWalker(item, NodeFilter.SHOW_TEXT);
    for (let node = walker.nextNode(); node; node = walker.nextNode()) {
      // A code span is measured by its box: its text sits inside its padding.
      const code = node.parentElement.closest('code');
      const range = document.createRange();
      range.selectNodeContents(node);
      for (const rect of (code || range).getClientRects()) {
        // The middle of a box names its line: code and plain text share a
        // line but not a top edge.
        const line = [...starts.keys()].find(middle => Math.abs(middle - (rect.top + rect.bottom) / 2) < rect.height / 2);
        if (line === undefined) starts.set((rect.top + rect.bottom) / 2, rect.left);
        else starts.set(line, Math.min(starts.get(line), rect.left));
      }
    }
    return { starts: [...starts.values()].map(Math.round), box: item.querySelector('input').getBoundingClientRect().right };
  });
  assert.ok(taskLines.starts.length > 1, `the task wraps onto a second line: ${taskLines.starts}`);
  assert.ok(Math.max(...taskLines.starts) - Math.min(...taskLines.starts) <= 1, `every line of a task starts at one edge: ${taskLines.starts}`);
  assert.ok(taskLines.starts[0] > taskLines.box, 'the text of a task starts after its checkbox');
  const goBlock = article.locator('.code-block').filter({ hasText: 'TenantStore reads and writes' });
  await expect(goBlock.locator('header')).toContainText('Go');
  await expect(goBlock.getByRole('button', { name: 'Copy code' })).toHaveCount(1);
  await expect(article.locator('.doc-footnotes')).toContainText('Measured over the four weeks');
  // Check the initial outline before Playwright scrolls the Fit button into view.
  const toc = article.getByRole('navigation', { name: 'On this page' });
  await expect(toc.getByRole('link')).toHaveCount(9);
  await expect(toc.locator('[aria-current=location]')).toHaveText('Context');

  // The Mermaid diagram opens at a readable scale and Fit shows the full drawing.
  const diagram = article.getByRole('img', { name: 'Mermaid diagram' });
  await expect.poll(() => diagram.evaluate(img => img.complete && img.naturalWidth > 0).catch(() => false)).toBe(true);
  await expect(article.locator('.diagram-explore')).toBeVisible();
  await article.getByRole('button',{name:'Fit diagram'}).click();
  const fit = await article.locator('.mermaid-block').evaluate(figure => ({ figure: figure.getBoundingClientRect().width, image: figure.querySelector('img').getBoundingClientRect().width }));
  assert.ok(fit.image <= fit.figure + 1, `diagram ${fit.image}px in a ${fit.figure}px column`);

  // The outline follows the reading position and jumps.
  await reader.evaluate(node => { const h = node.querySelector('#interface'); node.scrollTop += h.getBoundingClientRect().top - node.getBoundingClientRect().top - 40; });
  await expect(toc.locator('[aria-current=location]')).toHaveText('Interface');
  await toc.getByRole('link', { name: 'Risks' }).click();
  await expect(toc.locator('[aria-current=location]')).toHaveText('Risks');
  await expect.poll(() => article.locator('#risks').evaluate(h => Math.abs(h.getBoundingClientRect().top - h.closest('.artifact-scroll').getBoundingClientRect().top))).toBeLessThan(80);
  await expect(page.locator(':focus')).toHaveAttribute('id', 'risks');
  // The scrolled toolbar names the document.
  await expect(article.locator('.artifact-crumb')).toContainText('Datasource migration');
  // A footnote reference jumps to its note.
  await reader.evaluate(node => { node.scrollTop = 0; });
  await article.locator('sup a').first().click();
  await expect.poll(() => article.locator('.doc-footnotes').evaluate(f => f.getBoundingClientRect().top < innerHeight)).toBe(true);
  await reader.evaluate(node => { node.scrollTop = 0; });

  // History is closed by default; H opens it, the window remembers, H closes it.
  const versions = article.getByRole('listbox', { name: 'Versions' });
  await expect(versions).toHaveCount(0);
  await expect(article.locator('.doc-column')).toBeVisible();
  const columnBefore = await article.locator('.artifact-main').evaluate(n => n.getBoundingClientRect().width);
  await page.locator('body').focus(); await page.keyboard.press('h');
  await expect(versions.getByRole('option')).toHaveCount(2);
  assert.ok(await article.locator('.artifact-main').evaluate(n => n.getBoundingClientRect().width) < columnBefore, 'the reader gives the history its room');
  await page.reload();
  await expect(page.getByRole('article', { name: 'Datasource migration' }).getByRole('listbox', { name: 'Versions' })).toBeVisible();
  await article.getByRole('button', { name: /^History · 2 versions/ }).click();
  await expect(versions).toHaveCount(0);
  await article.getByRole('button', { name: /^History · 2 versions/ }).click();
  await expect(versions).toBeVisible();
  await versions.focus().catch(() => {});
  await article.locator('.doc-title').click(); await page.keyboard.press('h');
  await expect(versions).toHaveCount(0);
  await page.reload();
  await expect(page.getByRole('article', { name: 'Datasource migration' }).getByRole('heading', { level: 1 })).toBeVisible();
  await expect(versions).toHaveCount(0);

  // An older version from the picker, with a way back.
  await article.getByLabel('Version', { exact: true }).selectOption('1');
  await expect(article.locator('.artifact-old-version')).toContainText('You are viewing v1 of 2.');
  await page.evaluate(() => Object.defineProperty(navigator, 'clipboard', {configurable:true, value:{writeText: async text => { window.copiedPin = text; }}}));
  const copyRevision = async version => {
    await article.getByRole('button', {name: `Copy v${version} reference`}).click();
    await expect.poll(() => page.evaluate(() => window.copiedPin)).toContain(`lazybox artifact get ${doc.id} --version ${version}`);
  };
  await copyRevision(1);
  const revisionFooter = article.locator('.doc-revision-footer');
  await expect(revisionFooter).toHaveCount(0);
  const toggleFooter = page.getByRole('button', { name: 'Version and date at bottom' });
  await article.getByLabel('Export', { exact: true }).click();
  await expect(toggleFooter).toHaveAttribute('aria-pressed', 'false');
  await toggleFooter.click();
  await expect(toggleFooter).toHaveAttribute('aria-pressed', 'true');
  const date = await article.locator('.doc-meta time').evaluate(t => new Date(t.dateTime).toLocaleDateString(undefined, { dateStyle: 'long' }));
  const oldStamp = `Version 1 of 2 · Revised ${date}`;
  await expect(revisionFooter).toHaveText(oldStamp);
  await page.getByRole('button', { name: 'Copy as Markdown' }).click();
  await expect.poll(() => page.evaluate(() => window.copiedPin.trimEnd())).toContain('---\n\n' + oldStamp);
  await article.getByLabel('Export', { exact: true }).click();
  await toggleFooter.click();
  await expect(revisionFooter).toHaveCount(0);
  await toggleFooter.click();
  await page.keyboard.press('Escape');
  await expect(article.locator('.task-list-item input:checked')).toHaveCount(2);
  await article.getByLabel('Export', { exact: true }).click();
  const [documentDownload] = await Promise.all([
    page.waitForEvent('download'),
    page.getByRole('button', { name: 'Download .html', exact: true }).click(),
  ]);
  assert.equal(documentDownload.suggestedFilename(), 'datasource-migration.html');
  const exportedFile = new URL('../.cache/artifact-reader-export.html', import.meta.url);
  await documentDownload.saveAs(fileURLToPath(exportedFile));
  const exported = await context.newPage();
  await exported.goto(exportedFile.href);
  await expect(exported.getByRole('heading', { name: 'Datasource migration', exact: true })).toBeVisible();
  await expect(exported.locator('.print-meta')).not.toContainText('Version 1 of 2');
  await expect(exported.locator('.artifact-document > footer:last-child')).toHaveText(oldStamp);
  await expect(exported.getByRole('table')).not.toHaveCount(0);
  await expect(exported.locator('pre')).not.toHaveCount(0);
  const outline = exported.getByRole('navigation', { name: 'On this page' });
  const firstSection = outline.getByRole('link').first();
  const sectionHash = await firstSection.getAttribute('href');
  await firstSection.click();
  await expect.poll(() => new URL(exported.url()).hash).toBe(sectionHash);
  const colors = await exported.locator('.doc-callout').evaluateAll(nodes =>
    nodes.map(node => getComputedStyle(node).backgroundColor));
  assert.ok(new Set(colors).size > 1, 'Callout types have distinct fills');
  await expect(exported.locator('pre').first()).toHaveCSS('background-color', 'rgb(21, 34, 57)');
  await exported.setViewportSize({ width: 390, height: 800 });
  assert.ok(await exported.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
  await expect(exported.locator('.task-list-item input:checked:disabled')).toHaveCount(2);
  await expect(exported.locator('script, iframe, button, [role=toolbar]')).toHaveCount(0);
  await expect(exported.locator('.mermaid-block img')).toHaveAttribute('src', /^data:image\/svg\+xml/);
  await expect.poll(() => exported.locator('.mermaid-block img').evaluate(img => img.complete && img.naturalWidth > 0)).toBe(true);
  await exported.close();
  await article.getByRole('button', { name: 'Back to latest' }).click();
  await copyRevision(2);
  await expect(article.locator('.task-list-item input:checked')).toHaveCount(3);

  // Changes, rendered side by side: replaced blocks paired, changed rows marked.
  await article.getByRole('tab', { name: 'Changes' }).click();
  const rendered = article.getByRole('region', { name: 'Rendered changes' });
  await expect(rendered.locator('.doc-diff-row.is-changed')).toHaveCount(4);
  await expect(rendered.locator('.doc-diff-head')).toContainText('v1');
  await expect(rendered.locator('.doc-diff-head')).toContainText('v2');
  await expect(rendered.locator('.doc-diff-block.is-removed tr.is-marked')).toHaveCount(2);
  await expect(rendered.locator('.doc-diff-block.is-added tr.is-marked').first()).toContainText('2. Dual reads');
  await expect(rendered.locator('.doc-diff-block.is-added tr.is-marked')).toHaveCount(3);
  await expect(rendered.locator('.doc-diff-fold').first()).toContainText('unchanged block');
  // A changed task keeps its checkbox inside its mark and clear of its text.
  const changedTask = rendered.locator('.doc-diff-block.is-added .task-list-item.is-marked');
  await expect(changedTask).toHaveText('Dual reads at 5%');
  const changedTaskEdges = await changedTask.evaluate(item => {
    const range = document.createRange();
    range.selectNodeContents(item.lastChild);
    const box = item.querySelector('input').getBoundingClientRect();
    return { mark: item.getBoundingClientRect().left, boxLeft: box.left, boxRight: box.right, text: range.getBoundingClientRect().left };
  });
  assert.ok(changedTaskEdges.mark < changedTaskEdges.boxLeft && changedTaskEdges.boxRight < changedTaskEdges.text, `a changed task shows its mark, its checkbox, then its text: ${JSON.stringify(changedTaskEdges)}`);
  await reviewShot(page, { path: '.cache/artifact-reader-changes-check.png' });
  await article.getByRole('radio', { name: 'Text' }).click();
  await expect(article.getByRole('region', { name: 'Changes from v1 to v2' }).locator('.artifact-diff-line.is-add')).toHaveCount(5);
  await article.getByRole('radio', { name: 'Rendered' }).click();
  // From the history: compare a version with the one before it.
  await article.getByRole('tab', { name: 'Document' }).click();
  await page.keyboard.press('h');
  await versions.getByRole('button', { name: 'Compare with v1' }).click();
  await expect(rendered).toBeVisible();
  await page.keyboard.press('h');

  // Print from Changes: switches back to the selected document for print.
  await page.evaluate(() => {
    window.__printFailure = true;
    window.print = async () => {
      window.__printed++;
      if (window.__printFailure) throw new Error('Native print unavailable');
    };
  });
  const previousTitle = await page.title();
  await article.getByLabel('Export', { exact: true }).click();
  await page.getByRole('button', { name: 'Print or save as PDF…' }).click();
  await expect(article.getByRole('alert')).toContainText('Could not open the print dialog: Native print unavailable');
  await expect(article.getByRole('tab', { name: 'Document' })).toHaveAttribute('aria-selected', 'true');
  await expect(page.locator('.artifact-print-sheet')).toHaveCount(0);
  assert.equal(await page.title(), previousTitle);
  await page.evaluate(() => { window.__printFailure = false; });

  // Retry: the document alone, as a document.
  await article.getByLabel('Export', { exact: true }).click();
  await page.getByRole('button', { name: 'Print or save as PDF…' }).click();
  await expect.poll(() => page.evaluate(() => window.__printed)).toBe(2);
  // A native dialog can close without delivering a browser afterprint event.
  await article.getByLabel('Export', { exact: true }).click();
  await page.getByRole('button', { name: 'Print or save as PDF…' }).click();
  await expect.poll(() => page.evaluate(() => window.__printed)).toBe(3);
  await expect(page.locator('.artifact-print-sheet')).toHaveCount(1);
  await page.emulateMedia({ media: 'print' });
  const print = await page.evaluate(() => {
    const sheet = document.querySelector('.artifact-print-sheet');
    const shown = [...document.body.children].filter(n => getComputedStyle(n).display !== 'none');
    const rule = [...document.styleSheets].flatMap(s => { try { return [...s.cssRules]; } catch { return []; } }).flatMap(r => r instanceof CSSMediaRule ? [...r.cssRules] : [r]).find(r => r instanceof CSSPageRule);
    const body = sheet.querySelector('.doc-body');
    return {
      shown: shown.map(n => n.className), eyebrow: sheet.querySelector('.print-eyebrow')?.textContent, title: sheet.querySelector('h1')?.textContent, meta: sheet.querySelector('.print-meta')?.textContent,
      buttons: sheet.querySelectorAll('button, [role=toolbar], .doc-anchor').length, diagram: !!sheet.querySelector('.mermaid-block img'), margin: rule?.style.margin || '',
      bodySize: parseFloat(getComputedStyle(body).fontSize), background: getComputedStyle(document.body).backgroundColor, toc: !!sheet.querySelector('.doc-toc'),
    };
  });
  assert.deepEqual(print.shown, ['artifact-print-sheet'], 'only the print sheet is printed: no app chrome');
  assert.equal(print.eyebrow, 'Spec'); assert.equal(print.title, 'Datasource migration');
  await expect(page.locator('.artifact-print-sheet .doc-revision-footer')).toContainText('Version 2 · Revised');
  assert.doesNotMatch(print.meta, /Version 2/); assert.match(print.meta, /Published by an agent/);
  assert.equal(print.buttons, 0, 'no buttons, toolbars or anchors on paper');
  assert.ok(print.diagram, 'the diagram is printed, not a placeholder'); assert.ok(!print.toc, 'the outline is not printed');
  assert.equal(print.margin, '22mm 20mm 24mm', 'page margins of a real document');
  assert.ok(print.bodySize >= 13 && print.bodySize <= 15, `body text at ${print.bodySize}px (10.5pt)`);
  assert.equal(print.background, 'rgb(255, 255, 255)');
  await reviewShot(page, { path: '.cache/artifact-reader-print.png', fullPage: true });
  const pdf = await page.pdf({ format: 'A4', printBackground: true, preferCSSPageSize: true });
  await writeFile('.cache/artifact-reader-print.pdf', pdf);
  const pages = (pdf.toString('latin1').match(/\/Type\s*\/Page[^s]/g) || []).length;
  assert.ok(pages >= 2 && pages <= 8, `${pages} printed pages`);
  await page.emulateMedia({ media: null });
  await page.evaluate(() => window.dispatchEvent(new Event('afterprint')));
  await expect(page.locator('.artifact-print-sheet')).toHaveCount(0);
  assert.equal(await page.title(), previousTitle);
  await article.getByRole('button', { name: 'Annotate', exact: true }).click();
  const drawing = page.getByRole('dialog', { name: 'Drawing editor' });
  await drawing.getByRole('button', { name: 'Attach drawing' }).click();
  await chat.getByRole('combobox', { name: 'Conversation' }).selectOption(session.id);
  await expect(draft).toHaveValue(/--version 2[\s\S]*Annotated Mermaid diagram:/);
  await expect(chat.getByRole('button', { name: 'Annotate diagram.excalidraw.png' })).toBeVisible();

  const fresh = await browser.newContext();
  const freshPage = await fresh.newPage();
  await collectPageErrors(freshPage, errors);
  await freshPage.goto(standalone);
  await freshPage.getByRole('button', { name: 'Annotate', exact: true }).click();
  await freshPage.getByRole('button', { name: 'Attach drawing' }).click();
  const newChat = freshPage.getByRole('complementary', { name: 'Agent companion' });
  const firstDraft = newChat.getByRole('textbox', { name: 'Message', exact: true });
  await expect(newChat.getByRole('combobox', { name: 'Conversation' })).toHaveValue('');
  await expect(newChat.getByRole('status').filter({ hasText: 'diagram.excalidraw.png' })).toBeVisible();
  await newChat.getByRole('button', { name: /^Start Claude/ }).click();
  await expect(firstDraft).toHaveValue(/--version 2[\s\S]*Annotated Mermaid diagram:/);
  await expect(newChat.getByRole('button', { name: 'Annotate diagram.excalidraw.png' })).toBeVisible();
  const drawingLaunch = fixture.mutations.findLast(call => call.method === 'OpenAssistant');
  assert.doesNotMatch(drawingLaunch.body.context || '', /Annotated Mermaid diagram/);
  const companionId = await newChat.getByRole('combobox', { name: 'Conversation' }).inputValue();
  const messages = () => fixture.mutations.filter(call => call.method === 'Apply' && call.body.sessionId === companionId && call.body.message);
  assert.equal(messages().length, 0);
  await firstDraft.press('Enter');
  await expect.poll(() => messages().length).toBe(1);
  const firstMessage = messages()[0].body.message;
  assert.equal(firstMessage.text.split('Annotated Mermaid diagram:').length, 2);
  assert.deepEqual(firstMessage.attachments.map(file => file.name), ['diagram.excalidraw.png']);
  assert.equal(Buffer.from(firstMessage.attachments[0].data, 'base64').subarray(1, 4).toString(), 'PNG');
  await fresh.close();
  await context.close();

  // The Artifacts panel: kind icons, author and time, and the "updated since you looked" dot.
  fixture.artifacts.agentPut({ collectionId: 'alpha', sessionId: session.id, title: 'Review findings', kind: 'report', content: '# Review findings\n\nNo blockers.\n' });
  const panelContext = await browser.newContext({ viewport: { width: 1440, height: 900 }, colorScheme: 'light' });
  const panelPage = await panelContext.newPage(); panelPage.setDefaultTimeout(15000); await collectPageErrors(panelPage, errors);
  await panelPage.goto(`${base}/?view=workspace&collection=alpha&session=${session.id}#token=${fixture.token}`);
  await panelPage.locator('summary[aria-label="Panels"]').click();
  await panelPage.getByRole('button', { name: 'Show Artifacts', exact: true }).click();
  const list = panelPage.getByRole('listbox', { name: 'Artifacts' });
  await list.getByRole('option', { name: /Shell instructions/ }).click();
  await panelPage.getByRole('button', { name: 'Review in terminal' }).first().click();
  await expect(panelPage.getByRole('region', { name: 'Artifact terminal' })).toBeVisible();
  await expect.poll(() => [...fixture.terminals.values()].at(-1)?.input).toEqual(['printf workspace']);
  await panelPage.getByRole('button', { name: 'Hide artifact terminal' }).click();
  await panelPage.getByRole('button', { name: 'Back to artifacts' }).click();
  const row = list.getByRole('option', { name: /^Datasource migration/ });
  await expect(row).toContainText('Spec · v2 · by an agent');
  await expect(row.locator('.artifact-kind-icon')).toBeVisible();
  await expect(row.getByRole('img', { name: 'Updated since you last looked' })).toBeVisible();
  await expect(list.getByRole('option', { name: /Review findings/ }).getByRole('img', { name: 'Updated since you last looked' })).toBeVisible();
  await reviewShot(panelPage, { path: '.cache/artifact-reader-panel-list-1440-light.png' });
  await row.click();
  await expect(panelPage.getByRole('article', { name: 'Datasource migration' }).getByRole('heading', { level: 1 })).toBeVisible();
  const panelDiagram = panelPage.getByRole('img', { name: 'Mermaid diagram' });
  await expect.poll(() => panelDiagram.evaluate(img => img.complete && img.naturalWidth > 0).catch(() => false)).toBe(true);
  const originalDiagram = await panelDiagram.elementHandle();
  await panelPage.waitForResponse(response => response.url().endsWith('/ListCollections') && response.ok());
  await panelPage.waitForResponse(response => response.url().endsWith('/ListCollections') && response.ok());
  assert.ok(await originalDiagram.evaluate(img => img.isConnected && img.complete && img.naturalWidth > 0),
    'workspace catalog refresh must keep the existing diagram mounted');
  await originalDiagram.dispose();
  const back = panelPage.getByRole('button', { name: 'Back to artifacts' });
  if (await back.isVisible()) await back.click();
  await expect(row.getByRole('img', { name: 'Updated since you last looked' })).toHaveCount(0);
  // A new version from the agent brings the dot back.
  fixture.artifacts.agentPut({ collectionId: 'alpha', sessionId: session.id, artifactId: doc.id, content: designDocV2 + '\n## Appendix\n\nLoad test results.\n' });
  await expect(row.getByRole('img', { name: 'Updated since you last looked' })).toBeVisible({ timeout: 10000 });
  await expect(row).toContainText('v3');
  await panelContext.close();

  // Phone: no outline rail; On this page jumps instead. History opens over the page.
  const phone = await browser.newContext({ viewport: { width: 390, height: 844 }, colorScheme: 'dark', deviceScaleFactor: 2, hasTouch: true });
  const mobile = await phone.newPage(); mobile.setDefaultTimeout(15000); await collectPageErrors(mobile, errors);
  await mobile.goto(standalone);
  const small = mobile.getByRole('article', { name: 'Datasource migration' });
  await expect(small.getByRole('heading', { level: 1 })).toBeVisible();
  await expect(small.getByRole('navigation', { name: 'On this page' })).toBeHidden();
  await small.locator('.doc-contents-menu > summary').click();
  await expect(mobile.getByRole('group', { name: 'On this page menu' })).toBeVisible();
  await mobile.getByRole('button', { name: 'Risks' }).click();
  await expect.poll(() => small.locator('#risks').evaluate(h => h.getBoundingClientRect().top)).toBeLessThan(200);
  assert.equal(await mobile.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, 'no horizontal page scroll');
  await phone.close();

  // Screenshots for review: 1440 and 390, dark and light.
  for (const scheme of ['dark', 'light']) for (const [width, height] of [[1440, 900], [390, 844]]) {
    const shots = await browser.newContext({ viewport: { width, height }, colorScheme: scheme, deviceScaleFactor: width < 600 ? 2 : 1 });
    const shot = await shots.newPage(); shot.setDefaultTimeout(15000); await collectPageErrors(shot, errors);
    await shot.goto(standalone);
    const view = shot.getByRole('article', { name: 'Datasource migration' });
    await expect.poll(() => view.getByRole('img', { name: 'Mermaid diagram' }).evaluate(img => img.complete && img.naturalWidth > 0).catch(() => false)).toBe(true);
    await shot.evaluate(() => document.fonts.ready); await shot.waitForTimeout(600);
    const name = what => `.cache/artifact-reader-${what}-${width}-${scheme}.png`;
    await reviewShot(shot, { path: name('top') });
    await view.locator('#architecture').evaluate(h => h.scrollIntoView({ block: 'start' })); await shot.waitForTimeout(300);
    await reviewShot(shot, { path: name('diagram') });
    await view.locator('#rollout-plan').evaluate(h => h.scrollIntoView({ block: 'start' })); await shot.waitForTimeout(300);
    await reviewShot(shot, { path: name('tables') });
    await view.locator('#milestones').evaluate(h => h.scrollIntoView({ block: 'start' })); await shot.waitForTimeout(300);
    await reviewShot(shot, { path: name('end') });
    await view.getByRole('button', { name: /^History/ }).click(); await shot.waitForTimeout(300);
    await reviewShot(shot, { path: name('history') });
    await view.getByRole('button', { name: 'Close history' }).click();
    await view.getByRole('tab', { name: 'Changes' }).click(); await shot.waitForTimeout(800);
    await reviewShot(shot, { path: name('changes') });
    await shots.close();
  }
  await drainPageErrors(errors);assert.deepEqual(errors, []);
  console.log('PASS: the artifact reader shows a long design doc as a document (title block, outline with scroll-spy, callouts, tables, task lists, code, Mermaid, footnotes), keeps History closed until asked and remembers it per window, compares versions rendered side by side, prints the document alone with page margins, and marks artifacts updated since you looked. Screenshots in .cache/artifact-reader-*.png. Fixture only.');
} finally { await browser?.close(); await server.close(); await fixture.close(); }
