import { scenario, caption, click, expect, highlight, step, conversation, button, group, region, role, css, transcript, type Step, type StepContext } from './lib/dsl.ts';

// What Claude changed: the diff Changes shows (ReadWorkspaceDiff), per file.
const LIST_DIFF = `diff --git a/src/orders/list.ts b/src/orders/list.ts
index 3f1c2aa..9b4e7d1 100644
--- a/src/orders/list.ts
+++ b/src/orders/list.ts
@@ -1,7 +1,16 @@
 import type { Request, Response } from 'express';
 import { db } from '../db';
+import { decodeCursor, encodeCursor } from './cursor';

 export async function listOrders(req: Request, res: Response) {
-  const orders = await db.orders.findMany({ orderBy: { id: 'asc' } });
-  res.json({ orders });
+  const limit = Number(req.query.limit ?? 50);
+  const after = req.query.cursor ? decodeCursor(String(req.query.cursor)) : undefined;
+  const rows = await db.orders.findMany({
+    where: after ? { id: { gt: after } } : undefined,
+    orderBy: { id: 'asc' },
+    take: limit + 1,
+  });
+  const orders = rows.slice(0, limit);
+  const next = rows.length > limit ? encodeCursor(orders[orders.length - 1].id) : null;
+  res.json({ orders, next });
 }
`;
const TEST_DIFF = `diff --git a/src/orders/list.test.ts b/src/orders/list.test.ts
new file mode 100644
--- /dev/null
+++ b/src/orders/list.test.ts
@@ -0,0 +1,9 @@
+import { expect, test } from 'vitest';
+import { get, seedOrders } from '../testing';
+
+test('a page holds limit orders and a cursor to the next', async () => {
+  await seedOrders(120);
+  const page = await get('/orders?limit=50');
+  expect(page.orders).toHaveLength(50);
+  expect(page.next).toBeTruthy();
+});
`;

// The same file once Claude has fixed the two findings: its text (the Runner re-anchors
// comments on it) and its diff.
const FIXED_BODY = `  const requested = Number(req.query.limit ?? 50);
  const limit = Number.isInteger(requested) ? Math.min(Math.max(requested, 1), 200) : 50;
  let after: string | undefined;
  try {
    after = req.query.cursor ? decodeCursor(String(req.query.cursor)) : undefined;
  } catch {
    return res.status(400).json({ error: 'invalid cursor' });
  }
  const rows = await db.orders.findMany({
    where: after ? { id: { gt: after } } : undefined,
    orderBy: { id: 'asc' },
    take: limit + 1,
  });
  const orders = rows.slice(0, limit);
  const next = rows.length > limit ? encodeCursor(orders[orders.length - 1].id) : null;
  res.json({ orders, next });`;
const FIXED_FILE = `import type { Request, Response } from 'express';
import { db } from '../db';
import { decodeCursor, encodeCursor } from './cursor';

export async function listOrders(req: Request, res: Response) {
${FIXED_BODY}
}
`;
const FIXED_DIFF = `diff --git a/src/orders/list.ts b/src/orders/list.ts
index 3f1c2aa..c52d0e8 100644
--- a/src/orders/list.ts
+++ b/src/orders/list.ts
@@ -1,7 +1,22 @@
 import type { Request, Response } from 'express';
 import { db } from '../db';
+import { decodeCursor, encodeCursor } from './cursor';
 
 export async function listOrders(req: Request, res: Response) {
-  const orders = await db.orders.findMany({ orderBy: { id: 'asc' } });
-  res.json({ orders });
${FIXED_BODY.split('\n').map(line => '+' + line).join('\n')}
 }
`;

/** The lines a diff adds (`+`) or removes (`-`), as an agent's Edit or Write carries them. */
const lines = (diff: string, sign: '+' | '-') => diff.split('\n').filter(line => line.startsWith(sign) && !line.startsWith(sign.repeat(3))).map(line => line.slice(1)).join('\n');

interface Finding { path: string; line: number; snippet: string; severity: 'blocker' | 'major' | 'minor' | 'nit'; title: string; body: string }

export default scenario({
  title: 'Agents that check each other',
  story: { as: 'a developer whose agent just finished a change', want: 'a second agent to review it, and its findings to go back to the first', soThat: 'the work is checked and fixed before I decide what ships' },
  tags: ['review', 'multi-agent', 'changes'],
  viewport: 'desktop',
  theme: 'dark',
  build(w) {
    const orders = w.workspace('Orders pagination', { repos: ['acme/api'], branch: 'feature/orders-pagination' });
    const author = orders.conversation('Paginate the orders list', { createdMinutesAgo: 18 });
    author.history(h => h
      .prompt('Add pagination to GET /orders: `limit` and `cursor` query parameters, and tests.')
      .read('api/src/orders/list.ts', 'api/src/orders/cursor.ts')
      .edit('api/src/orders/list.ts', lines(LIST_DIFF, '-'), lines(LIST_DIFF, '+'))
      .tool('Write', { file_path: `${orders.root}/api/src/orders/list.test.ts`, content: lines(TEST_DIFF, '+') })
      .bash('npm test -- orders', ' ✓ src/orders/list.test.ts (4 tests) 38ms\n\n Tests  4 passed (4)\n', { description: 'Run the orders tests' })
      .reply('`GET /orders` now takes `limit` (default 50) and a `cursor`, and returns `next` for the following page. **Four tests pass.**')
      .end(), { endedMinutesAgo: 2 });

    // The workspace's changes, as the Runner reports them: two files, their diffs, the turn that made them.
    const f = w.fixture, authorId = author.ref.id!;
    Object.assign(f.shipState(orders.id, 'api'), { files: [{ path: 'src/orders/list.ts', indexStatus: ' ', worktreeStatus: 'M' }, { path: 'src/orders/list.test.ts', indexStatus: '?', worktreeStatus: '?' }] });
    f.diffs.set(`${orders.id}/api/src/orders/list.ts`, LIST_DIFF);
    f.diffs.set(`${orders.id}/api/src/orders/list.test.ts`, TEST_DIFF);
    f.setCheckpoints(authorId, { turns: [{ operationId: 'history-1', prompt: 'Add pagination to GET /orders', files: [{ member: 'api', path: 'src/orders/list.ts', status: 'M', additions: 11, deletions: 2 }, { member: 'api', path: 'src/orders/list.test.ts', status: 'A', additions: 9 }] }] });
    w.open(author);

    // The reviewer the Runner starts (StartReview): its conversation, and what it files.
    // No agent runs in the fake Runner, so the scenario plays `lazybox review add` and the
    // end of its turn, exactly as scripts/test-agent-review.mjs does.
    const codex = conversation('Review · Changes · Codex');
    const run = (ctx: StepContext) => { const found = ctx.fixture.reviewOf(orders.id).runs.at(-1); if (!found) throw new Error('No review started yet'); return found; };
    const reviewer = {
      finds: (findings: Finding[]): Step => step('agent', `the reviewer files ${findings.length} findings`, async ctx => {
        for (const finding of findings) {
          ctx.fixture.fileFinding(run(ctx).id, { path: finding.path, startLine: finding.line, snippet: [finding.snippet], severity: finding.severity, title: finding.title, body: finding.body });
          await ctx.nudge();
          await ctx.pause(0.7);
        }
      }),
      finishes: (): Step => step('agent', 'the reviewer ends its review', async ctx => {
        ctx.world.live(ctx, codex).endTurn();
        ctx.fixture.finishReview(run(ctx).id);
        await ctx.nudge();
        await ctx.pause(0.5);
      }),
    };
    // The next round, as the Runner runs it: the author changed files after the findings, so the
    // reviewer re-reviews and settles each one (`lazybox review resolve`).
    const rechecks = (notes: Record<string, string>): Step => step('agent', 'the reviewer re-reviews the fix and resolves its findings', async ctx => {
      const review = run(ctx);
      ctx.fixture.authorFixed(review.id, 2, 2);
      const live = ctx.world.live(ctx, codex);
      live.ensureTurn(); live.phase('tool', 'Read');
      await ctx.nudge();
      await ctx.pause(1.2);
      for (const finding of ctx.fixture.reviewOf(orders.id).comments.filter((c: { reviewId: string; title: string }) => c.reviewId === review.id && notes[c.title])) {
        ctx.fixture.resolveFinding(finding.id, notes[finding.title]);
        await ctx.nudge();
        await ctx.pause(0.8);
      }
      live.endTurn();
      ctx.fixture.finishReview(review.id);
      await ctx.nudge();
      await ctx.pause(0.5);
    });
    const fileChanges = (): Step => step('world', 'the fix is on disk', async ctx => {
      ctx.fixture.diffs.set(`${orders.id}/api/src/orders/list.ts`, FIXED_DIFF);
      ctx.fixture.workingFiles.set(`${orders.id}/api/src/orders/list.ts`, FIXED_FILE);
      await ctx.nudge();
    });

    const changes = region('Workspace changes');
    const diff = role('grid', 'File diff').in(changes);
    const tray = role('complementary', 'Review').in(changes);
    const chat = css('section.panel-chat:visible', 'the conversation panel');
    const reviewTab = css('[data-panel-tab]', 'the reviewer’s tab').withText('Review · Codex');
    const authorTab = css('[data-panel-tab]', 'the author’s tab').withText('Paginate the orders list');
    const card = group('Codex review').in(css('.messages:visible', 'the conversation'));
    return [
      caption('Claude has finished a change, and its tests pass', { hold: 2.4 }),
      expect.text(transcript(), 'Four tests pass'),
      caption('Before it ships, ask for a **second opinion**: one click'),
      highlight(button('Review with Codex').in(chat), { label: 'Review with Codex', hold: 1.2 }),
      click(button('Review with Codex').in(chat)),
      expect.call('StartReview', body => body.sourceSessionId === authorId && (body.scope || 'changes') === 'changes'),
      expect.runner('the reviewer is Codex, read-only', fx => fx.sessions.some(s => s.title === 'Review · Changes · Codex' && s.provider === 'codex' && s.permission === 'read-only')),
      expect.text(card, 'Codex is reviewing changes'),
      expect.visible(reviewTab),
      caption('Codex opens beside Claude, **read-only**', { hold: 1.4 }),
      click(reviewTab),
      expect.text(role('note', 'Review permissions'), 'Read only'),
      highlight(css('strong', 'the reviewer’s permission').in(role('note', 'Review permissions')), { label: 'It cannot change a file', hold: 1.4 }),
      codex.thinks(0.6),
      codex.reads('api/src/orders/list.ts', 'api/src/orders/cursor.ts', 'api/src/orders/list.test.ts'),
      reviewer.finds([
        { path: 'src/orders/list.ts', line: 6, snippet: '  const limit = Number(req.query.limit ?? 50);', severity: 'blocker', title: 'limit is never bounded', body: '`?limit=1000000` reads the whole table, and `?limit=abc` passes NaN to `take`. Clamp it to 1–200 and fall back to 50.' },
        { path: 'src/orders/list.ts', line: 7, snippet: '  const after = req.query.cursor ? decodeCursor(String(req.query.cursor)) : undefined;', severity: 'major', title: 'A malformed cursor is a 500, and no test covers it', body: '`decodeCursor` throws on a cursor that is not base64 and nothing catches it. Answer 400, and test that branch.' },
        { path: 'src/orders/list.ts', line: 14, snippet: '  const next = rows.length > limit ? encodeCursor(orders[orders.length - 1].id) : null;', severity: 'nit', title: 'orders.at(-1) reads better', body: 'Same result, without the index arithmetic.' },
      ]),
      codex.writes('Two problems on the request path, and a nit. I filed all three on their lines.'),
      reviewer.finishes(),
      expect.text(reviewTab, '3 findings'),
      caption('Its findings land **on the lines** they are about', { position: 'top', hold: 1.2 }),
      click(authorTab),
      expect.text(card, 'Codex reviewed changes'),
      click(button('Open review').in(card)),
      expect.text(button(/^To triage/).in(tray), '3'),
      expect.text(diff, 'const limit = Number(req.query.limit ?? 50);'),
      highlight(role('article', 'Blocker finding on line 6').in(changes), { label: 'A missing bounds check', hold: 1.9 }),
      highlight(role('article', 'Major finding on line 7').in(changes), { label: 'An untested branch', hold: 1.9 }),
      caption('You choose what goes back to Claude: skip the nit', { position: 'top', hold: 2.4 }),
      click(role('checkbox', 'Include the comment on api/src/orders/list.ts line 14').in(tray)),
      click(button('Fix 2 findings in this conversation').in(tray)),
      author.receives('message', /limit is never bounded/),
      expect.call('SetReviewDisposition', body => body.disposition === 'sent' && body.sessionId === authorId && body.ids?.length === 2),
      expect.text(css('.messages:visible', 'Claude’s conversation').last(), '2 review comments'),
      caption('Claude gets them **exactly as filed**, and fixes them while you watch', { hold: 2.6 }),
      author.thinks(1.2),
      author.writes('Both are right. I’ll clamp `limit` to 1–200 and answer 400 for a cursor that does not decode, with a test for each.'),
      author.edits('api/src/orders/list.ts', { from: 'const limit = Number(req.query.limit ?? 50);', to: 'const requested = Number(req.query.limit ?? 50);\nconst limit = Number.isInteger(requested) ? Math.min(Math.max(requested, 1), 200) : 50;' }),
      author.edits('api/src/orders/list.test.ts', { from: '});', to: "});\n\ntest('limit is clamped to 200', …);\ntest('a malformed cursor is a 400', …);" }),
      fileChanges(),
      author.runs('npm test -- orders', { output: ' ✓ src/orders/list.test.ts (6 tests) 44ms\n\n Tests  6 passed (6)\n', seconds: 1.6, description: 'Run the orders tests' }),
      author.writes('Fixed both: `limit` is clamped to 1–200, and a malformed cursor is a 400. **Six tests pass.**'),
      author.done(),
      caption('Codex checks the fix against its own findings', { hold: 1.8 }),
      rechecks({ 'limit is never bounded': 'Clamped to 1–200.', 'A malformed cursor is a 500, and no test covers it': 'Returns 400; the test covers it.' }),
      expect.text(card, 'Clean'),
      highlight(card, { label: 'Clean after 2 rounds', hold: 1.6 }),
      caption('Checked by a second agent. **You decide what ships.**', { hold: 2 }),
      click(role('tab', /^Files/).in(changes)),
      highlight(button(/^Commit/).in(changes), { label: 'Yours to ship', hold: 2 }),
    ];
  },
});
