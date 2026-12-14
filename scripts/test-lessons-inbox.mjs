// The Learning inbox (EXTENSIONS.md, "Lessons"), against the fake Runner, in
// WebKit (TEST_CHROMIUM=1 for Chromium): Settings → Learning groups Lessons
// (subtitle Compound Engineering) and Know Me, linked to its page; once
// Lessons is on, its pending count badges the section, and the inbox lists
// every pending proposal across workspaces (a deleted one's included) with its
// evidence and source link, and the reviews that found nothing ("Reviewed: no
// new lessons"). Edit changes the exact edit, Reject moves a lesson to the
// decided ones, Accept without GitHub says so and offers Copy edit, Accept
// with GitHub applies it as a pull request whose link the lesson shows, two
// lessons of one repository go into one pull request, and a lesson about the
// person is added to Know Me.
import {createServer, testViteCache} from './fixtures/vite-cache.mjs';
import react from '@vitejs/plugin-react';
import {webkit, chromium, expect} from './fixtures/playwright.mjs';
import {fileURLToPath} from 'node:url';
import assert from 'node:assert/strict';
import {startRunnerFixture} from './fixtures/runner-ui.mjs';
import {collectPageErrors, drainPageErrors} from './fixtures/page-errors.mjs';
import {reviewShot} from './fixtures/review-shot.mjs';
import {mkdir} from 'node:fs/promises';

const f = await startRunnerFixture();
const now = Date.now();
const report = 'archive-' + 'a'.repeat(64);
const lesson = (id, fields) => ({key: `alpha/${report}/${id}`, collectionId: 'alpha', collectionName: 'Alpha feature', collectionDeleted: false, artifactId: report, reviewTitle: 'Lessons · Alpha feature', reviewedAtUnixMillis: String(now - 60_000),
  scope: 'repository', path: 'api/AGENTS.md', newFile: false, section: '', find: '', rationale: '', status: 'pending', edited: false, previouslyRejected: false, appliedTo: '', pullRequestUrl: '', pullRequestNumber: '0', repository: '', appliedCollectionId: '', branch: '',
  evidence: [{quote: `Evidence for ${id}.`, conversationId: 'alpha-session', turn: '7'}], ...fields});
f.lessons.proposals.push(
  lesson('release', {title: 'Run make check-release before a push', find: 'Run make check before a push.', text: 'Run make check-release before a push.', rationale: 'The person asked twice.', evidence: [{quote: 'Use check-release, not check.', conversationId: 'alpha-session', turn: '7'}]}),
  lesson('proto', {title: 'Regenerate after proto edits', text: '- After editing the proto, run `make generate`.'}),
  lesson('fixtures', {title: 'Keep fixtures beside their tests', text: '- Keep fixtures beside their tests.'}),
  lesson('tables', {title: 'Prefers table-driven tests', scope: 'personal', path: '', section: 'style', text: 'I prefer table-driven tests.'}),
  {...lesson('gate', {title: 'Document the gate', path: 'service/AGENTS.md', text: '- The gate is `make check`.'}), key: `beta/${report}/gate`, collectionId: 'beta', collectionName: 'Beta release', collectionDeleted: true},
);
f.lessons.reviews.push({collectionId: 'alpha', collectionName: 'Alpha feature', collectionDeleted: false, artifactId: 'archive-' + 'b'.repeat(64), title: 'Lessons · Quiet work', outcome: 'no-lessons', summary: 'Reviewed: no new lessons.', atUnixMillis: String(now - 120_000)});
const decisions = method => f.mutations.filter(m => m.method === method).map(m => m.body);
const server = await createServer({...testViteCache(import.meta.url), configFile: false, logLevel: 'error', root: fileURLToPath(new URL('../apps/web', import.meta.url)), plugins: [react()], server: {host: '127.0.0.1', port: 0, proxy: {'/lazybox.bench.v1.RunnerService/': {target: f.url}}}});
let browser;
try {
  await server.listen();
  browser = await (process.env.TEST_CHROMIUM ? chromium : webkit).launch({headless: true});
  const page = await browser.newPage({viewport: {width: 1400, height: 1000}});
  const errors = await collectPageErrors(page);
  page.setDefaultTimeout(15000);
  await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&collection=alpha&session=alpha-session#token=${f.token}`);
  // The Settings page's own button, not ⌘,: a shortcut pressed while the app is still starting reaches no
  // handler yet and is lost, and the Learning tab never appears. A button is clicked once it is there.
  await page.getByRole('navigation', {name: 'Pages'}).getByRole('button', {name: 'Settings', exact: true}).click();
  const learning = page.getByRole('tab', {name: /^Learning/});
  const panel = page.locator('#learning-panel');

  // ---- Off: the Learning heading groups Lessons and Know Me; no badge, and the inbox asks to turn Lessons on.
  await learning.click();
  await expect(panel.getByRole('heading', {name: 'Learning', exact: true})).toBeVisible();
  await expect(panel.getByRole('heading', {name: /^Lessons\s*Compound Engineering$/})).toBeVisible();
  await expect(panel.getByRole('heading', {name: 'Know Me', exact: true})).toBeVisible();
  await expect(panel).toContainText('Turn on Lessons to review closed work for lessons.');
  await expect(learning).toHaveAccessibleName('Learning');
  // Know Me is linked to its own page, not changed here.
  await panel.getByRole('button', {name: 'Open Know Me page', exact: true}).click();
  await expect(page.getByRole('tab', {name: 'Extensions'})).toHaveAttribute('aria-selected', 'true');
  await expect(page.locator('#extensions-panel').getByRole('heading', {name: 'Know Me', exact: true})).toBeVisible();

  // ---- On: the badge counts the pending lessons; the inbox lists them across workspaces, with their evidence.
  await f.extensions.handle('InstallExampleExtension', {example: 'compound-engineering'});
  await f.extensions.handle('ApproveExtension', {id: 'compound-engineering', grants: ['review:archives']});
  await expect(learning).toHaveAccessibleName('Learning 5 pending lessons', {timeout: 20000});
  await learning.click();
  const inbox = panel.getByRole('region', {name: 'Lessons inbox'});
  const pending = inbox.getByRole('list', {name: 'Pending lessons'});
  const card = title => pending.getByRole('listitem', {name: title, exact: true});
  await expect(pending.getByRole('listitem').filter({has: page.locator('.lesson-heading')})).toHaveCount(5);
  await expect(inbox.getByRole('status')).toHaveText('5 pending');
  const release = card('Run make check-release before a push');
  await expect(release).toContainText('This repository');
  await expect(release).toContainText('api/AGENTS.md');
  await expect(release.locator('.lesson-removed')).toHaveText('Run make check before a push.');
  await expect(release.locator('.lesson-added')).toHaveText('Run make check-release before a push.');
  await expect(release.getByRole('list', {name: 'Evidence for Run make check-release before a push'})).toContainText('Use check-release, not check.');
  await expect(release).toContainText('turn 7');
  await expect(release.getByRole('button', {name: 'Open the conversation quoted in Run make check-release before a push'})).toBeVisible();
  await expect(card('Document the gate')).toContainText('Beta release (deleted workspace)');
  await expect(card('Document the gate')).toContainText('From a conversation of the deleted workspace');
  await expect(card('Prefers table-driven tests')).toContainText('About you');
  await expect(card('Prefers table-driven tests').getByRole('button', {name: 'Add to Know Me', exact: true})).toBeVisible();
  // A review that found nothing is said, never silence.
  await expect(inbox.getByRole('list', {name: 'Reviews without proposals'})).toContainText('Reviewed: no new lessons');
  await expect(inbox.getByRole('list', {name: 'Reviews without proposals'})).toContainText('Lessons · Quiet work');
  await mkdir('.cache', {recursive: true});
  await reviewShot(page, {path: '.cache/lessons-inbox.png'});

  // ---- The source link opens the quoted conversation.
  await release.getByRole('button', {name: 'Open the conversation quoted in Run make check-release before a push'}).click();
  await expect(page.locator('#learning-panel')).toHaveCount(0);
  await page.keyboard.press('Meta+,');
  await learning.click();

  // ---- Edit: the exact edit changes and says so.
  const proto = card('Regenerate after proto edits');
  await proto.getByRole('button', {name: 'Edit', exact: true}).click();
  const form = proto.getByRole('form', {name: 'Edit Regenerate after proto edits'});
  await form.getByLabel('Text').fill('- After editing the proto, run `make generate`, then `make check-generated`.');
  await form.getByRole('button', {name: 'Save edit'}).click();
  await expect(proto.locator('.lesson-added')).toHaveText('- After editing the proto, run `make generate`, then `make check-generated`.');
  await expect(proto).toContainText('Pending · edited');
  assert.deepEqual(decisions('DecideLesson').at(-1), {key: `alpha/${report}/proto`, decision: 'edit', text: '- After editing the proto, run `make generate`, then `make check-generated`.'});

  // ---- Reject: decided, out of the pending list; the badge follows.
  await card('Document the gate').getByRole('button', {name: 'Reject', exact: true}).click();
  await expect(card('Document the gate')).toHaveCount(0);
  const decided = inbox.locator('details.lessons-decided');
  await decided.locator('summary').click();
  await expect(decided.getByRole('listitem', {name: 'Document the gate'})).toContainText('Rejected');
  await expect(learning).toHaveAccessibleName('Learning 4 pending lessons');

  // ---- Accept without GitHub: said, with Copy edit instead.
  await release.getByRole('button', {name: 'Accept', exact: true}).click();
  await expect(release.getByRole('note')).toContainText('GitHub isn’t connected');
  await expect(release).toContainText('Accepted');
  await expect(release.getByRole('button', {name: 'Copy edit', exact: true})).toBeVisible();
  await page.context().grantPermissions(['clipboard-read', 'clipboard-write']).catch(() => undefined);
  await release.getByRole('button', {name: 'Copy edit', exact: true}).click();
  await expect(release.getByRole('button', {name: /^(Copied|Copy edit)$/})).toBeVisible();
  assert.deepEqual(decisions('DecideLesson').at(-1), {key: `alpha/${report}/release`, decision: 'accept'});

  // ---- With GitHub: Accept opens the pull request, and the lesson is applied with its link.
  f.lessons.githubConnected = true;
  await page.getByRole('tab', {name: 'Chat'}).click();
  await learning.click();
  await expect(release).toContainText('Accepted');
  await release.getByRole('button', {name: 'Accept', exact: true}).click();
  await expect(release).toHaveCount(0);
  await decided.locator('summary').click();
  const applied = decided.getByRole('listitem', {name: 'Run make check-release before a push'});
  await expect(applied.getByRole('link', {name: 'pull request #1'})).toHaveAttribute('href', 'https://github.com/team/api/pull/1');
  await expect(applied).toContainText('Applied');

  // ---- Two lessons of one repository go into one pull request.
  await proto.getByRole('checkbox', {name: 'Include Regenerate after proto edits in one pull request'}).check();
  await card('Keep fixtures beside their tests').getByRole('checkbox', {name: 'Include Keep fixtures beside their tests in one pull request'}).check();
  await inbox.getByRole('button', {name: 'Apply 2 as one PR'}).click();
  await expect(decided.getByRole('listitem', {name: 'Keep fixtures beside their tests'}).getByRole('link', {name: 'pull request #2'})).toBeVisible();
  await expect(decided.getByRole('listitem', {name: 'Regenerate after proto edits'}).getByRole('link', {name: 'pull request #2'})).toBeVisible();
  assert.deepEqual(decisions('ApplyLessons').at(-1), {keys: [`alpha/${report}/proto`, `alpha/${report}/fixtures`]});

  // ---- About you: Add to Know Me.
  await card('Prefers table-driven tests').getByRole('button', {name: 'Add to Know Me', exact: true}).click();
  await expect(decided.getByRole('listitem', {name: 'Prefers table-driven tests'})).toContainText('Added to your profile');
  assert.deepEqual(decisions('AddLessonToKnowMe'), [{key: `alpha/${report}/tables`}]);
  await expect(inbox.getByRole('status')).toHaveText('Nothing pending');
  await expect(learning).toHaveAccessibleName('Learning');

  // ---- The catalog shows the new name.
  await page.getByRole('tab', {name: 'Extensions'}).click();
  await expect(page.getByRole('button', {name: 'Open Lessons page', exact: true})).toBeVisible();

  assert.deepEqual(await drainPageErrors(errors), []);
  console.log('lessons inbox: Learning heading and badge, evidence and links, edit, reject, accept as a pull request, one PR for two, Add to Know Me, no-lessons listed');
} finally {
  await browser?.close();
  await server.close();
  await f.close();
}
