// Fixture only: Know Me's page (the clone-me extension, KnowMePage.tsx).
// "Answered by Know Me" in a conversation opens the answer log on its entry.
// The preferences are lists of items, each saying where it came from, with
// Edit and Delete; learning proposes items filed under a section the person
// can change, with Add and Dismiss; remembered answers each have Forget; the
// "Answer routine questions for me" switch saves; the log shows answers and
// declines, and "Don't answer this kind of question again" removes what an
// answer rested on. About you saves with the settings, the one profile.
// WebKit, the browser build, the fake Runner (extensions-fake.mjs); the
// Runner's side is the Go tests' (know_me_test.go). Screenshots:
// .cache/know-me-*.png.
import { createServer, testViteCache } from './fixtures/vite-cache.mjs';
import react from '@vitejs/plugin-react';
import { webkit, expect } from './fixtures/playwright.mjs';
import { fileURLToPath } from 'node:url';
import { mkdir } from 'node:fs/promises';
import assert from 'node:assert/strict';
import { startRunnerFixture } from './fixtures/runner-ui.mjs';
import { collectPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';
import { reviewShot } from './fixtures/review-shot.mjs';

const b64 = value => Buffer.from(JSON.stringify(value)).toString('base64');
const f = await startRunnerFixture();
await f.extensions.handle('InstallExampleExtension', { example: 'clone-me' });
await f.extensions.handle('ApproveExtension', { id: 'clone-me', grants: ['answer:preferences'], hosts: [] });
const k = f.extensions.knowMe;
const at = minutesAgo => String(Date.now() - minutesAgo * 60000);
const learnedFrom = { collectionId: 'alpha', sessionId: 'alpha-session', conversationId: 'alpha-session', conversationTitle: 'Fix the parser' };
k.profile.preferences = [
  { id: 'p-style', section: 'style', text: 'Use snake_case for variable names.', source: 'written', addedAtUnixMillis: at(90) },
  { id: 'p-test', section: 'testing', text: 'Use table-driven tests.', source: 'learned', ...learnedFrom, addedAtUnixMillis: at(80) },
];
k.profile.rememberedAnswers = [
  { id: 'alpha/naming', workspace: 'Alpha feature', question: 'Naming convention?', answer: 'camelCase' },
  { id: 'alpha/framework', workspace: 'Alpha feature', question: 'Test framework?', answer: 'vitest' },
];
// Newest first, as the Runner lists the log.
k.profile.activity = [
  { id: 'ask-1', atUnixMillis: at(1), collectionId: 'alpha', workspace: 'Alpha feature', sessionId: 'alpha-session', conversationTitle: 'Fix the parser', question: 'Which environment should we deploy to?', declined: true, reason: 'it is about deployment' },
  { id: 'clone-2', atUnixMillis: at(5), collectionId: 'alpha', workspace: 'Alpha feature', sessionId: 'alpha-session', conversationTitle: 'Fix the parser', question: 'Naming convention?', answer: 'camelCase', reason: 'Reused the answer you saved for this question in Alpha feature.', rememberedId: 'alpha/naming' },
  { id: 'clone-1', atUnixMillis: at(10), collectionId: 'alpha', workspace: 'Alpha feature', sessionId: 'alpha-session', conversationTitle: 'Fix the parser', question: 'Which variable naming convention?', answer: 'snake_case', reason: 'Your coding style preference “Use snake_case for variable names.” names snake_case.', preferenceId: 'p-style' },
];
// The conversation: a question Know Me answered (its operation is the log's clone-1).
const channel = f.openEvents('alpha-session');
channel.push({ type: 'operation_accepted', text: 'Rename the parser variables' });
channel.push({ type: 'question', requestId: 'q-naming', text: 'AskUserQuestion', providerDataJson: b64({ tool: 'AskUserQuestion', input: { questions: [{ question: 'Which variable naming convention?', header: 'Naming', multiSelect: false, options: [{ label: 'snake_case' }, { label: 'camelCase' }] }] } }) });
channel.push({ type: 'operation_accepted', operationId: 'clone-1', requestId: 'q-naming', providerDataJson: b64({ response: { kind: 'answer', answers: { 'Which variable naming convention?': ['snake_case'] }, from: 'Know Me' } }) });
channel.push({ type: 'request_resolved', requestId: 'q-naming' });

const saves = () => f.mutations.filter(m => m.method === 'SaveCloneProfile').map(m => m.body);
const lastSave = () => saves().at(-1);
const server = await createServer({ ...testViteCache(import.meta.url), configFile: false, logLevel: 'error', root: fileURLToPath(new URL('../apps/web', import.meta.url)), plugins: [react()], server: { host: '127.0.0.1', port: 0, proxy: { '/lazybox.bench.v1.RunnerService/': { target: f.url } } } });
let browser;
try {
  await server.listen(); await mkdir('.cache', { recursive: true });
  browser = await webkit.launch({ headless: true });
  const page = await browser.newPage({ viewport: { width: 1440, height: 1000 } });
  page.setDefaultTimeout(10000);
  const errors = await collectPageErrors(page);
  await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&collection=alpha&session=alpha-session#token=${f.token}`);

  // ---- In the conversation: who answered, and a way to see why.
  const answered = page.locator('.request-answered[data-kind=answered]');
  await expect(answered).toContainText('Answered by Know Me');
  await expect(answered).toContainText('Naming: snake_case');
  await answered.getByRole('button', { name: 'Why?' }).click();

  // ---- The Know Me page, on that entry of the log.
  const knowMe = page.getByRole('region', { name: 'Know Me', exact: true });
  const log = knowMe.getByRole('list', { name: 'Answer activity' });
  const first = log.locator('[data-entry="clone-1"]');
  await expect(first).toBeFocused();
  await expect(first).toHaveAttribute('data-focused', 'true');
  await expect(first).toContainText('Answered snake_case');
  await expect(first).toContainText('Because: Your coding style preference “Use snake_case for variable names.” names snake_case.');
  await expect(log.getByRole('listitem')).toHaveCount(3);
  const declined = log.locator('[data-entry="ask-1"]');
  await expect(declined).toContainText('Left to you');
  await expect(declined).toContainText('Why: it is about deployment');
  await expect(declined.getByRole('button', { name: 'Don’t answer this kind of question again' })).toHaveCount(0);
  await expect(knowMe.getByRole('note').filter({ hasText: 'cannot take it back' })).toBeVisible();
  await reviewShot(page, { path: '.cache/know-me-activity.png' });

  // ---- Items, each with where it came from.
  const style = knowMe.getByRole('group', { name: 'Style' });
  const verification = knowMe.getByRole('group', { name: 'Verification' });
  const askAbout = knowMe.getByRole('group', { name: 'Ask me about' });
  await expect(style.getByRole('listitem').filter({ hasText: 'Use snake_case for variable names.' })).toContainText('You wrote this');
  await expect(verification.getByRole('listitem').filter({ hasText: 'Use table-driven tests.' }).getByRole('button', { name: 'Learned from “Fix the parser”' })).toBeVisible();
  // Edit keeps where it came from.
  await verification.getByRole('button', { name: 'Edit “Use table-driven tests.”' }).click();
  await verification.getByRole('textbox', { name: 'Edit “Use table-driven tests.”' }).fill('Use table-driven tests for parsers.');
  await verification.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(verification.getByRole('listitem').filter({ hasText: 'Use table-driven tests for parsers.' }).getByRole('button', { name: 'Learned from “Fix the parser”' })).toBeVisible();
  assert.equal(lastSave().items, true);
  assert.deepEqual(lastSave().profile.preferences.find(p => p.id === 'p-test'), { id: 'p-test', section: 'testing', text: 'Use table-driven tests for parsers.', source: 'learned', collectionId: 'alpha', sessionId: 'alpha-session', conversationId: 'alpha-session', conversationTitle: 'Fix the parser', addedAtUnixMillis: k.profile.preferences.find(p => p.id === 'p-test').addedAtUnixMillis });
  assert.equal(lastSave().profile.aboutYou, undefined, 'a preferences save never carries About you');
  // Add one in your words, then Delete it.
  await askAbout.getByRole('textbox', { name: 'Add to Ask me about' }).fill('Ask before adding a dependency.');
  await askAbout.getByRole('button', { name: 'Add', exact: true }).click();
  await expect(askAbout.getByRole('listitem').filter({ hasText: 'Ask before adding a dependency.' })).toContainText('You wrote this');
  await askAbout.getByRole('button', { name: 'Delete “Ask before adding a dependency.”' }).click();
  await expect(askAbout.getByRole('listitem')).toHaveCount(0);
  assert.ok(!lastSave().profile.preferences.some(p => p.text === 'Ask before adding a dependency.'));

  // ---- Learning: proposals filed under the model's section, which the person can change.
  await knowMe.getByRole('button', { name: 'Learn from my conversations' }).click();
  const proposals = knowMe.getByRole('list', { name: 'Proposals' });
  await expect(proposals.getByRole('listitem')).toHaveCount(2);
  await expect(proposals.getByRole('combobox', { name: 'Section for “I prefer explicit errors.”' })).toHaveValue('style');
  await expect(proposals.getByRole('combobox', { name: 'Section for “Never push without asking me.”' })).toHaveValue('ask_when');
  await expect(proposals.getByRole('listitem').first()).toContainText('Learned from “Fix the parser”');
  await expect(knowMe.getByText('Apply suggestion to')).toHaveCount(0);
  await expect(knowMe.getByText('Save answer under')).toHaveCount(0);
  await reviewShot(knowMe, { path: '.cache/know-me-learn.png' });
  await proposals.getByRole('combobox', { name: 'Section for “I prefer explicit errors.”' }).selectOption('testing');
  await proposals.getByRole('button', { name: 'Add “I prefer explicit errors.”' }).click();
  await expect(verification.getByRole('listitem').filter({ hasText: 'I prefer explicit errors.' }).getByRole('button', { name: 'Learned from “Fix the parser”' })).toBeVisible();
  await proposals.getByRole('button', { name: 'Dismiss “Never push without asking me.”' }).click();
  await expect(proposals).toHaveCount(0);
  assert.deepEqual(lastSave().dismissSuggestions, ['Never push without asking me.']);
  assert.ok(!k.profile.preferences.some(p => p.text === 'Never push without asking me.'), 'a dismissed proposal was saved');
  // A question learning asks: the answer files under the model's section.
  const questions = knowMe.getByRole('list', { name: 'Questions' });
  await expect(questions.getByRole('combobox', { name: 'Section for the answer to “How should agents test error paths?”' })).toHaveValue('testing');
  await questions.getByRole('textbox', { name: 'Your answer to: How should agents test error paths?' }).fill('Cover the error branch.');
  await questions.getByRole('button', { name: 'Add the answer to “How should agents test error paths?”' }).click();
  await expect(verification.getByRole('listitem').filter({ hasText: 'How should agents test error paths? Cover the error branch.' })).toContainText('You wrote this');
  // About you, learned: added to the one profile, saved with the settings.
  const learnedAbout = knowMe.getByRole('group', { name: 'Learned about you' });
  await expect(learnedAbout).toContainText('I have shipped Go services for ten years');
  await learnedAbout.getByRole('button', { name: 'Add Expertise: Go · Expert' }).click();
  await knowMe.getByLabel('Background', { exact: true }).fill('Backend engineer');
  await knowMe.getByRole('button', { name: 'Save About you' }).click();
  await expect(knowMe.getByRole('status').filter({ hasText: 'About you saved.' })).toBeVisible();
  const about = f.mutations.findLast(m => m.method === 'SaveRunnerSettings').body.aboutYou;
  assert.equal(about.background, 'Backend engineer');
  assert.deepEqual(about.expertise, [{ area: 'Go', level: 'expert' }]);
  assert.ok(!saves().some(s => s.profile.aboutYou), 'About you saved through Know Me’s own copy');

  // ---- Remembered answers: Forget, one at a time.
  const remembered = knowMe.getByRole('list', { name: 'Remembered answers' });
  await remembered.getByRole('button', { name: 'Forget the answer to “Test framework?” in Alpha feature' }).click();
  await expect(remembered.getByRole('listitem')).toHaveCount(1);
  assert.deepEqual(lastSave().forgetAnswerIds, ['alpha/framework']);

  // ---- Don't answer this kind of question again: the remembered answer, then the preference, an answer rested on.
  await log.locator('[data-entry="clone-2"]').getByRole('button', { name: 'Don’t answer this kind of question again' }).click();
  await expect(remembered).toHaveCount(0);
  assert.deepEqual(lastSave().forgetAnswerIds, ['alpha/naming']);
  await expect(log.locator('[data-entry="clone-2"]')).toContainText('Know Me no longer uses what this answer rested on.');
  await first.getByRole('button', { name: 'Don’t answer this kind of question again' }).click();
  await expect(style.getByRole('listitem')).toHaveCount(0);
  assert.ok(!lastSave().profile.preferences.some(p => p.id === 'p-style'));
  await expect(first).toContainText('Know Me no longer uses what this answer rested on.');

  // ---- The switch: on once approved; off saves, and stays off.
  const routine = knowMe.getByRole('switch', { name: 'Answer routine questions for me' });
  await expect(routine).toBeChecked();
  await routine.uncheck();
  await expect(routine).not.toBeChecked();
  assert.equal(lastSave().profile.autoAnswer, false);
  assert.equal(k.profile.autoAnswer, false);
  await page.reload();
  await expect(page.getByRole('region', { name: 'Know Me', exact: true }).getByRole('switch', { name: 'Answer routine questions for me' })).not.toBeChecked();
  await reviewShot(page, { path: '.cache/know-me-page.png' });
  await drainPageErrors(errors);
  assert.deepEqual(errors, []);
  console.log('Know Me page: OK');
} finally {
  await browser?.close(); await server.close(); await f.close();
}
