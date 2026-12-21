// Skill sources in the UI, against the fake Runner (fixtures/runner-ui.mjs):
// Settings → Skills adds a folder of Agent Skills someone else maintains,
// shows the skills it offers with nothing chosen, and saves each choice; a
// folder that is not one is refused with the reason; a skill of the person's
// own keeps its name; a folder that can no longer be read says so and keeps
// its choices; and a folder is removed. No credentials, no inference.
import {testViteCache} from './fixtures/vite-cache.mjs';
import {createServer} from './fixtures/vite-cache.mjs';import react from '@vitejs/plugin-react';import {chromium,expect} from './fixtures/playwright.mjs';import {fileURLToPath} from 'node:url';import assert from 'node:assert/strict';import {mkdir} from 'node:fs/promises';
import {startRunnerFixture} from './fixtures/runner-ui.mjs';
import { collectPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';
import { reviewShot } from './fixtures/review-shot.mjs';

const fixture=await startRunnerFixture();
const collection=fixture.collections[0];
const team='/Users/fixture/dev/team-skills';
fixture.skillFolders[team]=[
  {name:'cr',description:'Prepare and publish a pull request'},
  {name:'plan',description:'Build or refine a spec without implementation',own:true},
  {name:'status',description:''},
];
fixture.skillFolders['/Users/fixture/dev/empty']=[];
const last=()=>fixture.mutations.findLast(m=>m.method==='SaveRunnerSettings')?.body.skillSources;

let browser;
const server=await createServer({...testViteCache(import.meta.url),configFile:false,root:fileURLToPath(new URL('../apps/web',import.meta.url)),plugins:[react()],server:{host:'127.0.0.1',port:0,proxy:{'/lazybox.bench.v1.RunnerService/':{target:fixture.url}}}});
try{
 await server.listen();browser=await chromium.launch({headless:true});const page=await browser.newPage({viewport:{width:1450,height:1000}});page.setDefaultTimeout(10000);
 const errors=await collectPageErrors(page);
 const base=`http://127.0.0.1:${server.httpServer.address().port}`;
 await mkdir('.cache',{recursive:true});
 await page.goto(`${base}/?view=workspace&collection=${collection.id}#token=${fixture.token}`);

 // ── Found from the Settings search; nothing is taken until the person adds a folder.
 await page.getByRole('button',{name:'Settings',exact:true}).click();
 await page.getByRole('searchbox',{name:'Search settings'}).fill('team skills');
 await page.getByRole('button',{name:/Skills from a shared folder/}).click();
 await expect(page.getByRole('tab',{name:'Skills',exact:true})).toHaveAttribute('aria-selected','true');
 const section=page.getByRole('region',{name:'Skills',exact:true});
 await expect(section).toContainText('Your own skills (~/.claude/skills) reach them already.');
 await expect(section.getByRole('switch')).toHaveCount(0);
 const folder=section.getByRole('textbox',{name:'Folder of skills on the Runner’s computer'});
 const add=section.getByRole('button',{name:'Add folder'});

 // ── What is not a folder of skills is refused, with the reason, and nothing is saved.
 await add.click();
 await expect(section.getByRole('alert')).toHaveText('Give the folder’s full path, such as ~/dev/team-skills.');
 assert.equal(last(),undefined);
 for(const [path,reason] of [['~/dev/missing','no such directory'],['~/dev/empty','no skills found'],['dev/team-skills','give the full path of the directory']]){
  await folder.fill(path);await add.click();
  await expect(section.getByRole('alert')).toContainText(reason);
  await expect(folder).toHaveValue(path);
 }
 await expect(section.getByRole('switch')).toHaveCount(0);

 // ── A folder is added from the home directory: its skills are listed, none chosen.
 await folder.fill('~/dev/team-skills');await add.click();
 await expect(section.getByRole('status')).toContainText('Folder added. Choose the skills agents get from it.');
 await expect(folder).toHaveValue('');
 assert.deepEqual(last(),{sources:[{path:'~/dev/team-skills'}]});
 const source=section.locator('.skill-source').filter({hasText:team});
 await expect(source.getByRole('heading',{name:'team-skills'})).toBeVisible();
 await expect(source).toContainText('0 of 3 skills chosen. Updating the folder updates the skills.');
 await expect(source.getByRole('switch')).toHaveCount(3);
 for(const name of ['cr','plan','status'])await expect(source.getByRole('switch',{name,exact:true})).not.toBeChecked();
 await expect(source).toContainText('Prepare and publish a pull request');
 await expect(source).toContainText('No description.');
 // A skill of the person's own keeps its name.
 await expect(source).toContainText('You have your own skill of this name: agents get yours.');

 // ── Each choice is saved as it is made, and said.
 await source.getByRole('switch',{name:'cr',exact:true}).click();
 await expect(source.getByRole('status')).toContainText('Conversations started from now on get cr.');
 assert.deepEqual(last(),{sources:[{path:team,skills:['cr']}]});
 await expect(source).toContainText('1 of 3 skills chosen');
 await source.getByRole('button',{name:'Choose all'}).click();
 await expect(source).toContainText('3 of 3 skills chosen');
 assert.deepEqual(last(),{sources:[{path:team,skills:['cr','plan','status']}]});
 await source.getByRole('switch',{name:'status',exact:true}).click();
 await expect(source.getByRole('status')).toContainText('Conversations started from now on no longer get status.');
 assert.deepEqual(last(),{sources:[{path:team,skills:['cr','plan']}]});
 await reviewShot(page,{path:'.cache/skill-sources.png'});
 await source.getByRole('button',{name:'Choose none'}).click();
 await expect(source).toContainText('0 of 3 skills chosen');
 await expect(source.getByRole('button',{name:'Choose none'})).toHaveCount(0);
 await source.getByRole('switch',{name:'cr',exact:true}).click();
 await expect(source).toContainText('1 of 3 skills chosen');

 // ── A folder that can no longer be read says why, keeps its choice, and other settings still save.
 fixture.skillFolders[team]='no such directory';
 await page.getByRole('tab',{name:'MCP servers',exact:true}).click();
 await page.getByRole('tab',{name:'Skills',exact:true}).click();
 await expect(source.getByRole('alert')).toContainText('Cannot be read: no such directory. Its skills reach no agent until it can be.');
 await expect(source.getByRole('switch')).toHaveCount(0);
 fixture.skillFolders[team]=[{name:'cr',description:'Prepare and publish a pull request'}];
 await page.getByRole('tab',{name:'MCP servers',exact:true}).click();
 await page.getByRole('tab',{name:'Skills',exact:true}).click();
 await expect(source.getByRole('switch',{name:'cr',exact:true})).toBeChecked();
 await expect(source).toContainText('1 of 1 skill chosen');
 // One skill: nothing to choose in bulk.
 await expect(source.getByRole('button',{name:'Choose all'})).toHaveCount(0);

 // ── Removed: its skills leave agents, and the page is as it was.
 await source.getByRole('button',{name:'Remove team-skills'}).click();
 await expect(section.getByRole('status')).toContainText('team-skills removed. Its skills leave agents at their next start.');
 assert.deepEqual(last(),{});
 await expect(section.getByRole('switch')).toHaveCount(0);
 await drainPageErrors(errors);assert.deepEqual(errors,[]);
 console.log('PASS: Settings → Skills is found from the Settings search; what is not a folder of skills is refused with the reason; a folder is added from the home directory with nothing chosen; each skill is chosen and dropped alone, or all and none at once, and each choice is saved and said; a skill of the person’s own keeps its name; a folder that cannot be read says why and keeps its choice; a folder is removed.');
}finally{await browser?.close();await server.close();await fixture.close();}
