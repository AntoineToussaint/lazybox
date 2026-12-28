import { mockDiskStorage } from './fixtures/disk-storage.mjs';
// Capture bundled listings with the same WebKit app and fake Runner as the extension UI suite.
//
//   --review            save each surface under .cache/extension-review/ instead of its listing image
//   --inspect           the same, in a visible browser that pauses on each
//   --light             the light theme
//   --touches FILE      draw Agent Theater's Footsteps map from recorded touches,
//                       {agents: [{id, name}], touches: [{sequence, path, agentId, kind, at}]}
//                       (scripts/conversation-touches.mjs writes one from a real
//                       conversation), and save it as agent-theater-footsteps.png
//   --width N           the window's width for that drawing (default 1280). It
//                       must be wide enough for the app's desktop layout:
//                       the narrow one has no panel to maximize, and says so
import {theaterOperations} from './fixtures/agent-theater.mjs';
import {createServer, testViteCache} from './fixtures/vite-cache.mjs';
import {webkit, expect} from './fixtures/playwright.mjs';
import {startRunnerFixture} from './fixtures/runner-ui.mjs';
import react from '@vitejs/plugin-react';
import {mkdir, readdir, readFile} from 'node:fs/promises';
import {parseManifest} from './fixtures/extensions-fake.mjs';
import {fileURLToPath} from 'node:url';

const root = new URL('../services/runner/code/internal/power/extensions/examples/', import.meta.url);
const inspect = process.argv.includes('--inspect');
const review = inspect || process.argv.includes('--review');
const light = process.argv.includes('--light');
const colorScheme = light ? 'light' : 'dark';
const args = process.argv.slice(2);
/** The value after a named option, which is then not a bundled extension's name. */
const option = name => { const at = args.indexOf(name); return at < 0 ? undefined : args.splice(at, 2)[1]; };
const touchesFile = option('--touches'), width = Number(option('--width') || 1280);
const recorded = touchesFile ? JSON.parse(await readFile(touchesFile, 'utf8')) : undefined;
const names = args.filter(arg => !['--review', '--inspect', '--light'].includes(arg));
const examples = await readdir(root);
for (const id of names) if (!examples.includes(id)) throw new Error('Unknown bundled extension: '+id);
const output = new URL(light ? '../.cache/extension-review/light/' : '../.cache/extension-review/', import.meta.url);
if (review) await mkdir(output, {recursive:true});
async function reviewPage(id, page, target) {
  await page.mouse.move(0, 0);
  await target.screenshot({path:fileURLToPath(new URL(id+'.png',output))});
  console.log(id, fileURLToPath(new URL(id+'.png',output)));
  if (inspect) await page.pause();
}
const fixture = await startRunnerFixture();
fixture.artifacts.agentPut({collectionId:'alpha',sessionId:'alpha-session',kind:'notes',title:'Deployment checklist',content:'Verify the release candidate before promoting it.'});
Object.assign(fixture.sessions.find(item => item.id === 'beta-session'), {title:'Review the migration plan',status:'waiting_input',pending:[{type:'question',requestId:'migration',text:'Which schema should we deploy?'}]});
const conversation = fixture.sessions.find(s => s.id === 'alpha-session');
if (process.argv.includes('mission-planning')) conversation.workflow = 'plan';
const minutesAgo = n => Date.now() - n * 60_000;
conversation.agents = [
  { id: 'root', status: 'running' },
  { id: 'review', parentId: 'root', name: 'Check parser compatibility', status: 'done', agentType: 'Explore',
    brief: 'Review the input format for compatibility with the v2 tokenizer.',
    outcome: 'The format is compatible; only the BOM-led files need a follow-up.',
    tokens: 48_200, toolUses: 31, turnStartedAtUnixMillis: minutesAgo(9), turnEndedAtUnixMillis: minutesAgo(4) },
  { id: 'tests', parentId: 'review', name: 'Inspect regression coverage', status: 'done', agentType: 'general-purpose',
    brief: 'List the regression cases the parser change leaves uncovered.',
    outcome: 'Two cases are missing: empty input and a BOM-led file.',
    tokens: 17_600, toolUses: 12, turnStartedAtUnixMillis: minutesAgo(7), turnEndedAtUnixMillis: minutesAgo(5) },
  { id: 'docs', parentId: 'root', name: 'Review release notes', status: 'running', agentType: 'Explore',
    brief: 'Read the draft release notes and flag anything the parser change contradicts.',
    detail: 'Comparing CHANGELOG.md against the merged parser commits.',
    phase: 'tool', tool: 'Grep', tokens: 9_400, toolUses: 7, turnStartedAtUnixMillis: minutesAgo(2) },
];
// Where the staged agents walked: reads and edits across the workspace's folders.
const walked = [
  ['review', 'read', 'parser/tokenizer.go'], ['review', 'read', 'parser/grammar.go'], ['review', 'read', 'parser/testdata/bom.txt'],
  ['review', 'edit', 'parser/tokenizer.go'], ['tests', 'read', 'parser/tokenizer_test.go'], ['tests', 'read', 'parser/regress/empty_test.go'],
  ['tests', 'edit', 'parser/regress/bom_test.go'], ['docs', 'read', 'CHANGELOG.md'], ['docs', 'read', 'docs/guides/parser.md'],
  ['docs', 'read', 'docs/reference/formats.md'], ['root', 'read', 'README.md'], ['root', 'read', 'api/owner.go'], ['root', 'edit', 'api/owner.go'],
  ['root', 'read', 'api/routes/formats.go'], ['review', 'read', 'transport/codec/reader.go'], ['review', 'read', 'transport/codec/writer.go'],
  ['tests', 'read', 'scripts/test-parser.mjs'], ['docs', 'edit', 'docs/guides/parser.md'], ['root', 'read', 'services/ingest/main.go'],
  ['root', 'read', 'services/ingest/queue/batch.go'], ['review', 'edit', 'parser/grammar.go'], ['tests', 'read', 'parser/regress/unicode_test.go'],
];
conversation.touches = walked.map(([agentId, kind, path], index) => ({ sequence: index + 1, agentId, kind, path, atUnixMillis: Date.now() - (walked.length - index) * 12000 }));
if (!recorded) conversation.operations = theaterOperations('tests');
if (recorded) {
  // As the panel sees it at the end of the walk: the last touch is now.
  const shift = Date.now() - Math.max(...recorded.touches.map(touch => touch.at));
  conversation.touches = recorded.touches.map(({ sequence, path, agentId, kind, at }) => ({ sequence, path, agentId, kind, atUnixMillis: at + shift }));
  conversation.agents = [{ id: 'root', status: 'running' }, ...(recorded.agents || []).map(agent => ({ id: agent.id, parentId: 'root', name: agent.name || 'Agent', status: 'running' }))];
}
fixture.missions.seedPlanned({ title: 'Storage migration', tasks: [{ id: 'schema', title: 'Migrate the schema' }, { id: 'verify', title: 'Verify the restored data', dependsOn: ['schema'] }],
  attempts: [{ taskId: 'schema', status: 'running', sessionId: 'beta-session' }] });
const server = await createServer({...testViteCache(import.meta.url), configFile:false, root:fileURLToPath(new URL('../apps/web',import.meta.url)),plugins:[react()],server:{host:'127.0.0.1',port:0,proxy:{'/lazybox.bench.v1.RunnerService/':{target:fixture.url}}}});
const browser = await webkit.launch({headless:!inspect});
try {
  await server.listen();
  const page = await browser.newPage({viewport:{width:1280,height:800},colorScheme});
  const workspaceURL = 'http://127.0.0.1:'+server.httpServer.address().port+'/?view=workspace&collection=alpha&session=alpha-session#token='+fixture.token;
  await page.goto(workspaceURL);
  await page.locator('summary[aria-label="Panels"]').click();
  await page.getByRole('button',{name:'New Extensions panel',exact:true}).click();
  for (const id of examples) {
    if (names.length && !names.includes(id)) continue;
    const manifest = parseManifest(await readFile(new URL(id+'/extension.yaml',root),'utf8'));
    const picker = page.getByRole('combobox',{name:'Extension panel'});
    if (await picker.count()) await picker.selectOption({label:'All extensions…'});
    else {
      const back = page.getByRole('button',{name:'Back to extensions'});
      if (await back.count()) await back.click();
    }
    const row = page.locator('.extension-home li').filter({has:page.getByText(manifest.name,{exact:true})});
    await row.getByRole('button',{name:'Install',exact:true}).click();
    const sheet = page.getByRole('dialog',{name:'Allow '+manifest.name+'?'});
    let target = sheet;
    if (id === 'disk-cleanup') {
      await mockDiskStorage(page);
      await sheet.getByRole('button',{name:'Allow and turn on'}).click();
      await page.getByRole('button',{name:'Open Disk Cleanup',exact:true}).click();
      const dashboard = page.locator('.disk-studio');
      await expect(dashboard.getByText('24.0 GiB free')).toBeVisible();
      if (review) await reviewPage(id, page, dashboard);
      else await dashboard.screenshot({path:fileURLToPath(new URL(id+'/preview.jpg',root)),type:'jpeg',quality:35});
      await dashboard.getByRole('button',{name:'Manage'}).click();
      continue;
    }
    if (id === 'compound-engineering') {
      const doc = fixture.artifacts.agentPut({collectionId:'alpha',sessionId:'alpha-session',kind:'report',
        title:'Lessons · API handoff',
        content:'## Proposed change to AGENTS.md\nThe API team repeated the same verification step in two conversations.\n\n**Add to api/AGENTS.md**\n\nRun the API contract tests after changing a response field. The procedure is in docs/testing.md.\n\n**Evidence** · API handoff, event 14.'});
      const reader = await browser.newPage({viewport:{width:560,height:450},colorScheme});
      await reader.goto('http://127.0.0.1:'+server.httpServer.address().port+'/?view=artifact&collection=alpha&artifact='+doc.id+'#token='+fixture.token);
      await expect(reader.getByRole('heading',{name:'Proposed change to AGENTS.md'})).toBeVisible();
      if (review) await reviewPage(id, reader, reader);
      else await reader.screenshot({path:fileURLToPath(new URL(id+'/preview.jpg',root)),type:'jpeg',quality:35});
      await reader.close();
      await sheet.getByRole('button',{name:'Not now'}).click();
      continue;
    }
    if (id === 'clone-me') {
      await sheet.getByRole('button',{name:'Allow and turn on'}).click();
      await expect(sheet).toHaveCount(0);
      const knowMe = page.locator('section.know-me');
      await knowMe.getByRole('button',{name:'Add “I prefer explicit errors.”'}).click();
      await expect(knowMe.getByRole('list',{name:'Style items'})).toContainText('I prefer explicit errors.');
      target = knowMe.locator('.settings-group').filter({has:page.getByRole('heading',{name:'How you work',exact:true})});
      await target.scrollIntoViewIfNeeded();
    } else if (manifest.panels?.length) {
      await sheet.getByRole('button',{name:'Allow and turn on'}).click();
      await page.getByRole('region',{name:manifest.name+' details'}).getByRole('button',{name:'Open '+manifest.panels[0].title,exact:true}).click();
      target = page.locator('iframe.extension-frame');
      const inner = page.frameLocator('iframe.extension-frame').frameLocator('iframe');
      await expect(inner.locator('body')).toBeVisible();
      await expect(inner.locator('body')).not.toContainText('Loading…');
      if (id === 'mission-planning') {
        await inner.getByLabel('Mission outcome').fill('Resume a draft after reconnecting.');
        await inner.getByLabel('Acceptance checks').fill('Recover the latest edit.\nShow which changes are waiting to sync.');
        await inner.getByLabel('Dependencies and constraints').fill('Agree on the saved draft format before changing the reader.');
      }
      if (id === 'agent-theater') {
        // Fit the entire scene inside the catalog's 32 KiB JPEG budget.
        await page.setViewportSize({ width: review ? width : 960, height: 1100 });
        const maximize = page.getByRole('button', { name: 'Maximize Agent Theater', exact: true });
        // In a narrow window the app shows one panel at a time and the dock's buttons are gone.
        await maximize.click({ timeout: 5000 }).catch(async error => {
          throw await maximize.count() ? error : new Error(`At ${width} px wide the app has no Maximize button for Agent Theater (its narrow layout docks nothing): give a wider --width.`);
        });
        if (!recorded) await expect(inner.locator('#cast').getByText('Check parser compatibility', { exact: true })).toBeVisible();
        if (!review) target = inner.locator('#network');
        if (recorded && review) {
          await inner.locator('#show-files').click();
          const map = inner.locator('#world');
          await expect(inner.locator('#atlas-map')).toHaveAccessibleName(/touched in/);
          await map.scrollIntoViewIfNeeded();
          await map.screenshot({ path: fileURLToPath(new URL('agent-theater-footsteps.png', output)) });
          console.log('agent-theater footsteps', fileURLToPath(new URL('agent-theater-footsteps.png', output)), await inner.locator('#atlas-map').getAttribute('aria-label'));
        }
      }
      if (id === 'agent-board') await expect(inner.getByText('Depends on: Migrate the schema')).toBeVisible();
    }
    if (id === 'subscription-rotation') {
      await sheet.getByRole('button',{name:'Allow and turn on'}).click();
      await expect(sheet).toHaveCount(0);
      const policy = page.locator('.settings-group').filter({has:page.getByRole('heading',{name:'Automatic switching',exact:true})});
      await expect(policy.getByText('Saved Codex · Available',{exact:true})).toBeVisible();
      if (review) await reviewPage(id, page, policy);
      else await policy.screenshot({path:fileURLToPath(new URL(id+'/preview.jpg',root)),type:'jpeg',quality:55});
      continue;
    }
    if (review) {
      if (manifest.panels?.length) target = page.locator('.extension-panel').filter({has:page.locator('iframe.extension-frame')});
      await reviewPage(id, page, target);
    } else {
      const box = await target.boundingBox();
      const height = ({ 'mission-planning': 620, 'agent-theater': 515 })[id] ?? 360;
      const clip = {x:box.x,y:box.y,width:id === 'agent-theater' ? box.width : Math.min(box.width,560),height:Math.min(box.height,height)};
      await page.screenshot({path:fileURLToPath(new URL(id+'/preview.jpg',root)),type:'jpeg',quality:35,clip});
    }
    if (id !== 'clone-me' && !manifest.panels?.length) await sheet.getByRole('button',{name:'Not now'}).click();
  }
} catch (error) { console.error(error); throw error; } finally { await browser.close(); await server.close(); await fixture.close(); }
