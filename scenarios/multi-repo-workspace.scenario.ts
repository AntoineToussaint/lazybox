import { expect as playwrightExpect } from '@playwright/test';
import { scenario, caption, say, press, click, expect, highlight, conversation, step, button, checkbox, dialog, group, region, role, textbox, css, transcript, type Step, type World } from './lib/dsl.ts';

const NAME = 'Order tracking', BRANCH = 'feature/order-tracking';

const TYPES_DIFF = `diff --git a/src/order.ts b/src/order.ts
index 4c1a9e2..b7d03f5 100644
--- a/src/order.ts
+++ b/src/order.ts
@@ -8,3 +8,11 @@ export interface Order {
   total: Money;
   placedAt: string;
 }
+
+export type TrackingStatus = 'packed' | 'shipped' | 'out_for_delivery' | 'delivered';
+
+export interface TrackingEvent {
+  status: TrackingStatus;
+  at: string;
+  location?: string;
+}
`;
const API_DIFF = `diff --git a/src/routes/orders.ts b/src/routes/orders.ts
index 9e21c07..5ab8d41 100644
--- a/src/routes/orders.ts
+++ b/src/routes/orders.ts
@@ -1,5 +1,6 @@
 import { Router } from 'express';
-import type { Order } from '@acme/shared-types';
+import type { Order, TrackingEvent } from '@acme/shared-types';
+import { carrier } from '../carrier';
 import { orders } from '../store';

 export const router = Router();
@@ -11,3 +12,10 @@ router.get('/orders/:id', async (req, res) => {
   if (!order) return res.status(404).json({ error: 'order not found' });
   res.json(order satisfies Order);
 });
+
+router.get('/orders/:id/tracking', async (req, res) => {
+  const order = await orders.find(req.params.id);
+  if (!order) return res.status(404).json({ error: 'order not found' });
+  const events: TrackingEvent[] = await carrier.events(order.shipmentId);
+  res.json({ events });
+});
`;
const WEB_DIFF = `diff --git a/src/pages/OrderPage.tsx b/src/pages/OrderPage.tsx
index 2f6b0d3..c81e7aa 100644
--- a/src/pages/OrderPage.tsx
+++ b/src/pages/OrderPage.tsx
@@ -1,13 +1,24 @@
-import type { Order } from '@acme/shared-types';
+import type { Order, TrackingEvent } from '@acme/shared-types';
 import { useApi } from '../api';
 import { Price } from '../components/Price';

 export function OrderPage({ id }: { id: string }) {
   const order = useApi<Order>(\`/orders/\${id}\`);
+  const tracking = useApi<{ events: TrackingEvent[] }>(\`/orders/\${id}/tracking\`);
   if (!order) return <Spinner />;
   return (
     <main>
       <h1>Order #{order.number}</h1>
       <Price value={order.total} />
+      <h2>Tracking</h2>
+      <ol className="timeline">
+        {tracking?.events.map(event => (
+          <li key={event.at} data-status={event.status}>
+            <strong>{label(event.status)}</strong>
+            <time dateTime={event.at}>{formatTime(event.at)}</time>
+            {event.location && <span>{event.location}</span>}
+          </li>
+        ))}
+      </ol>
     </main>
   );
 }
`;

// What the web client's dev server serves once the change is in: the page the task was about.
const ORDER_PAGE = `<!doctype html><title>Order #10428 · Acme Store</title>
<style>body{font:15px/1.55 -apple-system,system-ui,sans-serif;margin:0;color:#1f2328;background:#f6f7f9}header{padding:14px 28px;background:#fff;border-bottom:1px solid #d8dee4;font-weight:650}header span{color:#6e7781;font-weight:400;margin-left:14px}
main{max-width:520px;margin:22px 28px;padding:22px 26px;background:#fff;border:1px solid #d8dee4;border-radius:12px}h1{font-size:22px;margin:0 0 2px}h2{font-size:15px;margin:22px 0 10px}.total{color:#57606a}
ol{list-style:none;margin:0;padding:0 0 0 6px;border-left:2px solid #d8dee4}li{position:relative;padding:0 0 16px 20px}li::before{content:"";position:absolute;left:-7px;top:5px;width:10px;height:10px;border-radius:50%;background:#2da44e;border:1px solid #fff}
li.next::before{background:#fff;border:2px solid #afb8c1}li.next{color:#8c959f}li strong{display:block}li small{color:#6e7781;font-size:13px}</style>
<header>Acme Store<span>Orders</span></header>
<main><h1>Order #10428</h1><div class="total">2 items · €84.90 · placed 14 November</div>
<h2>Tracking</h2><ol>
<li><strong>Packed</strong><small>15 Nov, 09:12 · Lyon warehouse</small></li>
<li><strong>Shipped</strong><small>15 Nov, 17:40 · Lyon</small></li>
<li><strong>Out for delivery</strong><small>17 Nov, 08:05 · Paris 11e</small></li>
<li class="next"><strong>Delivered</strong><small>Expected today</small></li>
</ol></main>`;

/**
 * What the Runner reads from the repositories' `.lazybox/workspace.yaml` when
 * it prepares the workspace: each one's setup, run, and the actions on the
 * workspace's own port block. The fake Runner serves the first workspace's
 * block from its stand-in dev server, so the preview really loads.
 */
function runtimeOf(w: World, collectionId: string) {
  const f = w.fixture, base: number = f.previewPort, ran = String(w.clock.now);
  const setup = (member: string, run: string, output: string, copiedFiles: string[] = []) => {
    const command = { id: `setup-${collectionId}-${member}`, sessionId: '', collectionId, origin: 'setup', title: run, mode: 'managed', done: true, exitCode: 0, offset: String(Buffer.byteLength(output)), output, argv: ['/bin/sh', '-lc', run] };
    f.runtimeCommands.push(command);
    return { member, run, source: 'repository', runState: { state: 'succeeded', commandId: command.id, startedAtUnixMillis: ran, exitCode: 0 }, copiedFiles, missingFiles: [] };
  };
  const source = (member: string, content: string) => ({ member, repositoryId: `acme-${member}`, path: '.lazybox/workspace.yaml', approval: 'approved', hash: `${member}-${collectionId}-1`, content, changed: [] });
  const action = (member: string, name: string, run: string, port: number, extra: Record<string, unknown> = {}) => ({ key: `${member}/${name}`, member, name, run, cwd: '', default: false, concurrent: true, url: '', port, source: 'repository', blocked: '', runState: { state: 'idle' }, runningElsewhere: [], ...extra });
  f.runtimes[collectionId] = {
    collectionId, ports: { base, count: 10 }, defaultAction: 'web/dev',
    sources: [
      source('api', 'setup: pnpm install\nfiles:\n  - .env\nactions:\n  serve:\n    run: pnpm serve --port $LAZYBOX_PORT_1\n    port: 1\n  test:\n    run: pnpm test\n'),
      source('shared-types', 'setup: |\n  pnpm install\n  pnpm build\n'),
      source('web', 'setup: pnpm install\nactions:\n  dev:\n    run: pnpm dev --port $LAZYBOX_PORT\n    default: true\n    url: http://127.0.0.1:$LAZYBOX_PORT\n'),
    ],
    setups: [
      setup('api', 'pnpm install', 'Packages: +412\nDone in 6.1s\n', ['.env']),
      setup('shared-types', 'pnpm install\npnpm build', 'Packages: +38\nDone in 1.4s\n> tsc -p .\n'),
      setup('web', 'pnpm install', 'Packages: +731\nDone in 8.3s\n'),
    ],
    actions: [
      action('web', 'dev', 'pnpm dev --port $LAZYBOX_PORT', base, { default: true, url: `http://127.0.0.1:${base}` }),
      action('api', 'serve', 'pnpm serve --port $LAZYBOX_PORT_1', base + 1),
      action('api', 'test', 'pnpm test', base),
    ],
  };
}

const created = (ctx: { fixture: World['fixture'] }) => {
  const collection = ctx.fixture.collections.find(c => c.name === NAME);
  if (!collection) throw new Error(`No workspace “${NAME}” in the fake Runner yet`);
  return collection;
};

/** The agent's edit is on disk: the repository's worktree has an uncommitted change (what Git would report). */
function changed(member: string, path: string, diff: string, lines: { added: number; removed: number }): Step {
  return step('world', `${member}/${path} is modified in its worktree`, async ctx => {
    const id = created(ctx).id, ship = ctx.fixture.shipState(id, member);
    ship.githubRepository = `acme/${member}`;
    ship.files = [...ship.files, { path, indexStatus: ' ', worktreeStatus: 'M', lines }];
    ctx.fixture.diffs.set(`${id}/${member}/${path}`, diff);
  });
}

export default scenario({
  title: 'Many repositories, one workspace',
  story: { as: 'a developer whose change spans an API and its web client', want: 'one workspace with every repository the change touches', soThat: 'one agent changes them together, each on its own branch, and I review and run the result in one place' },
  tags: ['workspaces', 'repositories', 'changes', 'preview'],
  viewport: 'desktop',
  theme: 'dark',
  build(w) {
    w.connectGitHub();
    for (const name of ['acme/api', 'acme/web', 'acme/shared-types', 'acme/billing', 'acme/mobile', 'acme/infra', 'acme/docs']) w.repository(name);
    const invoices = w.workspace('Invoice PDFs', { repos: ['acme/billing'], branch: 'feature/invoice-pdfs' });
    const earlier = invoices.conversation('Invoice PDFs', { createdMinutesAgo: 90 }).history(h => h
      .prompt('Render invoices as PDFs, with the company logo.')
      .read('billing/src/invoices.ts', 'billing/src/pdf.ts')
      .reply('Invoices render as PDFs now, logo included. **All 31 tests pass.**')
      .end(), { endedMinutesAgo: 40 });
    w.open(earlier);
    // The person's own clones, each on main: a workspace's worktrees are separate from them.
    for (const name of ['api', 'web', 'shared-types']) w.fixture.homes.set(`acme-${name}`, { path: `/Users/you/src/${name}`, branch: 'main' });
    // The id the fake Runner gives the next workspace it creates.
    runtimeOf(w, `created-${w.fixture.collections.length}`);

    const sheet = dialog('New workspace');
    const search = role('searchbox', 'Find repositories').in(sheet);
    const row = css('.workspace-row', 'the workspace’s row').withText(NAME);
    const repositories = dialog(`Repositories in ${NAME}`);
    const changes = region('Workspace changes');
    const files = role('navigation', 'Changed files').in(changes);
    const repository = (member: string) => css('section', `${member}’s changes`).in(files).withText(new RegExp(`^${member}${BRANCH}`));
    const diff = role('grid', 'File diff').in(changes);
    const run = group('Run');
    const live = button(/^dev running on port \d+, .* Open its preview$/).in(run);
    const preview = region('App preview');
    // The page's address still names the conversation it opened on, so the new one is found by its title.
    const task = conversation(NAME);
    return [
      caption('A change across an API and its web client is **one workspace**', { hold: 1.4 }),
      click(button('New workspace')),
      expect.visible(sheet),
      caption('Search your repositories, and select a few', { position: 'top', hold: 1.2 }),
      say('acme/', { into: search }),
      expect.visible(checkbox('acme/mobile').in(sheet)),
      click(checkbox('acme/api').in(sheet)),
      click(checkbox('acme/web').in(sheet)),
      click(checkbox('acme/shared-types').in(sheet)),
      expect.text(sheet, '3 repositories selected'),
      caption('Name the work: every repository gets **that branch**', { position: 'top', hold: 1.4 }),
      say(NAME, { into: textbox('Workspace name').in(sheet) }),
      expect.exactText(css('[data-testid="branch-preview"]'), BRANCH),
      highlight(css('.workspace-branch-preview', 'the branch').in(sheet), { label: 'One branch for the task', hold: 1 }),
      click(button('Create workspace').in(sheet)),
      expect.hidden(sheet),
      expect.call('PrepareWorkspace', body => body.name === NAME && body.branch === BRANCH && body.repositoryIdentities.join() === 'github:acme/api,github:acme/shared-types,github:acme/web'),
      // What the Runner fills in for the conversation it opened there: its name and where it works.
      step('world', 'the Runner names the workspace’s conversation', async ctx => {
        const session = ctx.fixture.sessions.find(s => s.collectionId === created(ctx).id);
        if (!session) throw new Error('The app opened no conversation in the new workspace');
        Object.assign(session, { title: NAME, workingDirectory: created(ctx).root });
        await ctx.nudge();
      }),
      caption('Each one is a **git worktree** on its own branch: your checkouts stay untouched', { hold: 1.4 }),
      expect.text(row, 'api, shared-types, web'),
      expect.text(row, BRANCH),
      click(button('3 repositories')),
      expect.count(css('.workspace-repository-list li').in(repositories), 3),
      expect.exactText(css('.workspace-repository-list li small').in(repositories), [BRANCH, BRANCH, BRANCH]),
      highlight(css('.workspace-repository-list', 'the workspace’s repositories').in(repositories), { label: 'Three worktrees, one branch', hold: 1.3 }),
      expect.text(region('Home checkouts').in(repositories), /~\/src\/api\s*main · clean/),
      highlight(region('Home checkouts').in(repositories), { label: 'Your own clones, left alone', hold: 1.1 }),
      click(button('Close workspace repositories')),
      expect.hidden(repositories),
      caption('Ask once: the agent works across **all of them**', { hold: 1.2 }),
      say('Show shipment tracking on the order page: API and web client.', { pace: 1.8 }),
      press('Enter'),
      task.receives('message', 'shipment tracking'),
      task.thinks(0.6),
      task.reads('api/src/routes/orders.ts', 'web/src/pages/OrderPage.tsx', 'shared-types/src/order.ts'),
      task.writes('Three repositories are involved: the `TrackingEvent` type goes in **shared-types**, the endpoint in **api**, the timeline in **web**.'),
      task.edits('shared-types/src/order.ts', { from: 'placedAt: string;\n}', to: 'placedAt: string;\n}\n\nexport interface TrackingEvent {' }),
      changed('shared-types', 'src/order.ts', TYPES_DIFF, { added: 8, removed: 0 }),
      task.edits('api/src/routes/orders.ts', { from: 'res.json(order satisfies Order);\n});', to: 'res.json(order satisfies Order);\n});\n\nrouter.get(\'/orders/:id/tracking\', async (req, res) => {' }),
      changed('api', 'src/routes/orders.ts', API_DIFF, { added: 9, removed: 1 }),
      task.edits('web/src/pages/OrderPage.tsx', { from: '<Price value={order.total} />', to: '<Price value={order.total} />\n      <h2>Tracking</h2>' }),
      changed('web', 'src/pages/OrderPage.tsx', WEB_DIFF, { added: 12, removed: 1 }),
      task.runs('pnpm -r test', { output: 'shared-types test: Tests  9 passed (9)\napi test: Tests  64 passed (64)\nweb test: Tests  118 passed (118)\n', seconds: 1.1, description: 'Run the tests of the three repositories' }),
      task.writes('The order page shows a tracking timeline, fed by `GET /orders/:id/tracking`. **All tests pass in the three repositories.**'),
      task.done(),
      expect.text(transcript(), 'All tests pass in the three repositories'),
      caption('Review it as one change, **grouped by repository**', { hold: 1.4 }),
      press('Mod+K'),
      say('Review changes', { pace: 2 }),
      press('Enter'),
      expect.visible(changes),
      expect.text(repository('api'), 'src/routes/orders.ts'),
      expect.text(repository('web'), 'src/pages/OrderPage.tsx'),
      expect.text(diff, 'router.get(\'/orders/:id/tracking\''),
      highlight(repository('api'), { label: 'The API', hold: 1 }),
      click(button(/OrderPage\.tsx/).in(repository('web'))),
      expect.text(diff, '<h2>Tracking</h2>'),
      highlight(repository('web'), { label: 'Its web client', hold: 1 }),
      caption('The workspace runs its dev server **on its own port**', { hold: 1.4 }),
      click(button('Work').in(role('navigation', 'Pages'))),
      expect.visible(transcript()),
      step('world', 'the web dev server serves the order page', async ctx => {
        await ctx.page.context().route(`http://127.0.0.1:${ctx.fixture.previewPort}/**`, route => route.fulfill({ contentType: 'text/html; charset=utf-8', body: ORDER_PAGE }));
      }),
      click(button('Run dev').in(run)),
      expect.call('StartWorkspaceAction', body => body.action === 'web/dev'),
      highlight(live, { label: 'Running, on the workspace’s port', hold: 1.1 }),
      click(live),
      expect.visible(preview),
      step('expect', 'the preview shows the order page', ctx => ctx.check('the preview shows the tracking timeline', () =>
        playwrightExpect(ctx.page.frameLocator('iframe[title="Preview of dev"]').getByRole('heading', { name: 'Tracking' })).toBeVisible({ timeout: ctx.timeout }))),
      caption('The app, previewed **beside the chat**', { hold: 2.6 }),
    ];
  },
});
