// Fixture only: whose command a slash name runs (COMMANDS.md). A command the
// person's team wrote keeps its place in the `/` menu when Lazybox has a
// command of the same name; Lazybox's runs by default and the other is typed
// with its owner (`/agent:diff`); Settings → Shortcuts lists the contested
// names and gives one to another claimant, which survives a reload and can be
// reset; every name is listed behind a search; and a shortcut the operating
// system or the browser takes is said under its field, never refused.
import {testViteCache} from './fixtures/vite-cache.mjs';
import {createServer} from './fixtures/vite-cache.mjs';import react from '@vitejs/plugin-react';import {chromium,expect} from './fixtures/playwright.mjs';import {fileURLToPath} from 'node:url';import {mkdir} from 'node:fs/promises';import assert from 'node:assert/strict';import {startRunnerFixture} from './fixtures/runner-ui.mjs';
import { collectPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';
import { reviewShot } from './fixtures/review-shot.mjs';
const f=await startRunnerFixture();
const data=value=>Buffer.from(JSON.stringify(value)).toString('base64');
// Claude says which commands are its own (builtin); `diff` and `cr` are the team's skills.
const catalog={commands:[
  {name:'compact',description:'Clear history but keep a summary',argumentHint:'<instructions>',builtin:true},
  {name:'model',description:'native',argumentHint:'',builtin:true},
  {name:'status',description:'Show the session status',argumentHint:'',builtin:true},
  {name:'diff',description:'Summarize the diff for a reviewer',argumentHint:''},
  {name:'cr',description:'Prepare and publish a pull request',argumentHint:''},
],models:[],terminal:[]};
Object.assign(f.sessions[0],{title:'Fix the flaky login test',provider:'claude',model:'claude-opus-5-5',modelReported:true,busy:false,status:'ready',conversationId:'alpha-conversation',capabilities:{...f.sessions[0].capabilities,liveModel:true,resume:true},agents:[{id:'root',status:'ready'}]});
// Skills the person has: two chosen in Settings → Skills (one named like Claude's own /status), and one of their own.
const team='/Users/fixture/dev/team-skills';
f.skillFolders[team]=[{name:'status',description:'Summarize worktrees, PRs and specs'},{name:'rename',description:'Rename a module across the repo'},{name:'unchosen',description:'Not chosen'}];
f.runnerSettings.skillSources={sources:[{path:team,skills:['status','rename']}]};
f.skillPersonal.push({name:'copy',description:'Copy-edit a paragraph',own:true});
const alpha=f.openEvents('alpha-session');alpha.push({type:'command_catalog',providerDataJson:data(catalog)});
const server=await createServer({...testViteCache(import.meta.url),configFile:false,logLevel:'error',root:fileURLToPath(new URL('../apps/web',import.meta.url)),plugins:[react()],server:{host:'127.0.0.1',port:0,proxy:{'/lazybox.bench.v1.RunnerService/':{target:f.url}}}});let browser;
const sent=()=>f.mutations.filter(m=>m.method==='Apply'&&m.body.message).map(m=>m.body.message.text);
try{
 await server.listen();await mkdir('.cache',{recursive:true});browser=await chromium.launch({headless:true});const page=await browser.newPage({viewport:{width:1440,height:1000}});page.setDefaultTimeout(15000);
 const errors=await collectPageErrors(page);
 const base=`http://127.0.0.1:${server.httpServer.address().port}`;
 const conversation=`${base}/?view=workspace&collection=alpha&session=alpha-session#token=${f.token}`;
 // A real load each time: the same address with only its #token would not reload the app.
 const open=async()=>{await page.goto('about:blank');await page.goto(conversation);await page.waitForLoadState('load');};
 await open();
 const chat=page.locator('.embedded-chat:visible').first();
 const message=chat.getByRole('textbox',{name:'Message',exact:true});
 const menu=chat.getByRole('listbox',{name:'Commands'});
 await expect(message).toBeEnabled();

 // ── Both commands are listed; the name runs Lazybox's, and the team's says how it is typed.
 await message.click();await page.keyboard.type('/diff');
 await expect(menu).toBeVisible();
 const theirs=menu.locator('[role=option][data-group=provider]').filter({hasText:'Summarize the diff for a reviewer'});
 const ours=menu.locator('[role=option][data-group=lazybox]').filter({hasText:'Open this workspace’s changes'});
 await expect(theirs).toBeVisible();await expect(ours).toBeVisible();
 await expect(ours).toHaveAttribute('aria-selected','true');
 await expect(theirs.locator('.slash-badge')).toHaveText('/agent:diff');
 await expect(ours.locator('.slash-badge')).toHaveCount(0);
 // Claude's own /model stays replaced by Lazybox's.
 await message.fill('/model');
 await expect(menu.getByRole('option',{name:/^\/model( |$)/})).toHaveCount(1);
 await reviewShot(page,{path:'.cache/command-names-menu.png'});

 // ── Chosen from the menu, or typed with its owner, the team's command reaches the agent under its own name.
 await message.fill('/diff');
 await theirs.click();
 await expect.poll(()=>sent().at(-1)).toBe('/diff');
 alpha.push({type:'turn_ended',status:'completed'});
 await message.fill('/agent:diff against main');await message.press('Enter');
 await expect.poll(()=>sent().at(-1)).toBe('/diff against main');
 alpha.push({type:'turn_ended',status:'completed'});
 await expect(message).toHaveValue('');
 // A name nothing else claims is not marked.
 await message.fill('/cr');
 await expect(menu.locator('[role=option][data-group=provider]').filter({hasText:'Prepare and publish a pull request'}).locator('.slash-badge')).toHaveCount(0);
 await message.fill('');

 // ── Settings → Shortcuts lists the contested name, Lazybox's by default.
 await page.getByRole('button',{name:'Settings',exact:true}).click();
 await page.getByRole('tab',{name:'Shortcuts',exact:true}).click();
 const section=page.getByRole('region',{name:'Slash commands',exact:true});
 await section.scrollIntoViewIfNeeded();
 const contested=section.getByRole('list',{name:'Names more than one command answers to'});
 const runs=contested.getByRole('radiogroup',{name:'/diff runs'});
 await expect(runs.getByRole('radio')).toHaveCount(2);
 const lazybox=runs.getByRole('radio',{name:/^Lazybox/}),claude=runs.getByRole('radio',{name:/^Claude/});
 await expect(lazybox).toBeChecked();await expect(lazybox).toContainText('Default');await expect(lazybox).toContainText('Open this workspace’s changes');
 await expect(claude).not.toBeChecked();await expect(claude).toContainText('Summarize the diff for a reviewer');
 await expect(contested.getByRole('button',{name:'Reset /diff to the default'})).toHaveCount(0);
 // A skill chosen in Settings → Skills and one of the person's own contest a Lazybox name before any conversation lists them.
 await expect(contested.getByRole('radiogroup',{name:'/rename runs'}).getByRole('radio',{name:/^Claude/})).toContainText('Rename a module across the repo');
 await expect(contested.getByRole('radiogroup',{name:'/copy runs'}).getByRole('radio',{name:/^Claude/})).toContainText('Copy-edit a paragraph');
 await expect(contested.getByRole('radiogroup',{name:'/unchosen runs'})).toHaveCount(0);
 // The status skill cannot take /status: Claude runs its own. That is said, not offered as a choice.
 await expect(contested.getByRole('radiogroup',{name:'/status runs'})).toHaveCount(0);
 const kept=section.getByRole('list',{name:'Names your agent keeps for its own commands'});
 await expect(kept.getByRole('listitem')).toHaveCount(1);
 await expect(kept.getByRole('listitem')).toHaveText('/statusClaude runs its own /status, so your status skill cannot take the name; typed here, /status is Lazybox’s command. Claude still uses the skill when the work calls for it: ask for it in words, such as “use the status skill”.');
 // /cr has one claimant here (the fixture has no such snippet): it is not a clash.
 await expect(contested.getByRole('radiogroup',{name:'/cr runs'})).toHaveCount(0);

 // ── The name is given to the team's command: said, saved, and how Lazybox's is typed now.
 await claude.click();
 await expect(claude).toBeChecked();await expect(lazybox).not.toBeChecked();
 await expect(section.getByRole('status')).toHaveText('/diff now runs Claude’s command. Still there: /lazybox:diff.');
 await expect(contested.getByRole('button',{name:'Reset /diff to the default'})).toBeVisible();
 // The choice is in keys.yaml, as the person reads it there: commands: {diff: agent}.
 const inFile=()=>(f.config.value('keys')?.commands||[]).map(c=>`${c.name}=${c.owner}`);
 await expect.poll(inFile).toEqual(['diff=agent']);
 await reviewShot(page,{path:'.cache/command-names-settings.png'});

 // ── Every name, behind a search.
 await section.getByRole('button',{name:/^Show all \d+ names$/}).click();
 const table=section.getByRole('list',{name:'All slash command names'});
 await expect(table.getByRole('listitem').filter({hasText:'/model'}).first()).toBeVisible();
 await section.getByRole('searchbox',{name:'Search slash commands'}).fill('publish');
 await expect(table.getByRole('listitem')).toHaveCount(1);
 await expect(table.getByRole('listitem')).toContainText('/cr');await expect(table.getByRole('listitem')).toContainText('Claude');
 await section.getByRole('searchbox',{name:'Search slash commands'}).fill('diff');
 await expect(table.getByRole('listitem').filter({hasText:'/diff'})).toContainText('2 claim it');
 await section.getByRole('searchbox',{name:'Search slash commands'}).fill('zzzz');
 await expect(table).toContainText('No name matches.');

 // ── After a reload the choice holds: /diff goes to the agent, and Lazybox's is one qualifier away.
 const before=sent().length;
 await open();
 await message.click();await page.keyboard.type('/diff');
 await expect(theirs).toHaveAttribute('aria-selected','true');
 await expect(ours.locator('.slash-badge')).toHaveText('/lazybox:diff');
 await expect(theirs.locator('.slash-badge')).toHaveCount(0);
 await message.press('Enter');
 await expect.poll(()=>sent().at(-1)).toBe('/diff');
 await expect.poll(()=>sent().length).toBe(before+1);
 alpha.push({type:'turn_ended',status:'completed'});
 await message.fill('/lazybox:diff');await message.press('Enter');
 // Lazybox's /diff does its own thing: it opens the workspace's changes.
 await expect(page.getByRole('region',{name:'Workspace changes'})).toBeVisible();
 assert.equal(sent().length,before+1,'Lazybox\'s command sends nothing to the agent');

 // ── Reset: Lazybox's again.
 await page.getByRole('button',{name:'Settings',exact:true}).click();
 await page.getByRole('tab',{name:'Shortcuts',exact:true}).click();
 await expect(claude).toBeChecked();
 await contested.getByRole('button',{name:'Reset /diff to the default'}).click();
 await expect(lazybox).toBeChecked();
 await expect(section.getByRole('status')).toHaveText('/diff now runs Lazybox’s command, the default. Still there: /agent:diff.');
 await expect(contested.getByRole('button',{name:'Reset /diff to the default'})).toHaveCount(0);
 await expect.poll(inFile).toEqual([]);

 // ── keys.yaml saved in an editor gives the name away too, with no reload; removing the line gives it back.
 f.config.setFile('keys',{value:{...f.config.value('keys'),commands:[{name:'diff',owner:'agent',line:3}]}});
 await expect(claude).toBeChecked({timeout:8000});
 f.config.setFile('keys',{value:{...f.config.value('keys'),commands:[]}});
 await expect(lazybox).toBeChecked({timeout:8000});

 // ── A name is given a key under the leader: offered a free one, a taken one refused with the reason, saved to the file.
 await contested.getByRole('button',{name:'Assign a key to /diff'}).click();
 const keyField=contested.getByRole('textbox',{name:'Key for /diff, after ] ]'});
 await expect(keyField).toBeFocused();
 const offered=await keyField.inputValue();
 assert.match(offered,/^[a-z0-9]$/,'a free key is offered');
 // `s` is Open snippets.
 await keyField.fill('s');await contested.getByRole('button',{name:'Save key'}).click();
 await expect(section.getByRole('alert')).toContainText('Menu key "s" is already used.');
 await keyField.fill(offered);await contested.getByRole('button',{name:'Save key'}).click();
 await expect(section.getByRole('status')).toHaveText(`] ] ${offered} now runs /diff.`);
 await expect(contested.locator('.command-key kbd')).toHaveText(`] ] ${offered}`);
 await expect.poll(()=>(f.config.value('keys')?.menu||[]).map(e=>`${e.key}:${e.command}:${e.mode}`)).toEqual([`${offered}:diff:send`]);
 // The ]] menu editor below lists it as a command entry.
 await expect(page.getByLabel('Command for entry 1')).toHaveValue('/diff');
 await expect(page.getByLabel('Key for entry 1')).toHaveValue(offered);

 // ── The key runs what the name runs: Lazybox's /diff now, which opens the workspace's changes.
 await page.getByRole('navigation',{name:'Pages'}).getByRole('button',{name:'Work',exact:true}).click();
 const sentBefore=sent().length;
 // With a draft, the key puts the command in front of it, as its arguments, and sends nothing.
 await message.fill('against main');await message.focus();
 await message.press(']');await message.press(']');await page.keyboard.press(offered);
 await expect(message).toHaveValue('/diff against main');
 assert.equal(sent().length,sentBefore,'a draft is never sent by the key');
 await message.fill('');await message.focus();
 await message.press(']');await message.press(']');
 const keyMenu=page.getByRole('status',{name:'Keyboard menu'});
 await expect(keyMenu.locator('li').filter({hasText:'/diff'})).toContainText(offered);
 await page.keyboard.press(offered);
 await expect(page.getByRole('region',{name:'Workspace changes'})).toBeVisible();
 assert.equal(sent().length,sentBefore,'Lazybox\'s command sends nothing');
 // Given to the agent, the same key sends the team's command.
 await page.getByRole('button',{name:'Settings',exact:true}).click();
 await page.getByRole('tab',{name:'Shortcuts',exact:true}).click();
 await claude.click();await expect(claude).toBeChecked();
 await page.getByRole('navigation',{name:'Pages'}).getByRole('button',{name:'Work',exact:true}).click();
 await message.fill('');await message.focus();
 await message.press(']');await message.press(']');await page.keyboard.press(offered);
 await expect.poll(()=>sent().at(-1)).toBe('/diff');
 await expect.poll(()=>sent().length).toBe(sentBefore+1);
 alpha.push({type:'turn_ended',status:'completed'});
 // The key is removed where it was given.
 await page.getByRole('button',{name:'Settings',exact:true}).click();
 await page.getByRole('tab',{name:'Shortcuts',exact:true}).click();
 await contested.getByRole('button',{name:'Remove the key of /diff'}).click();
 await expect(section.getByRole('status')).toHaveText('/diff no longer has a key.');
 await expect(contested.getByRole('button',{name:'Assign a key to /diff'})).toBeVisible();
 await expect.poll(()=>(f.config.value('keys')?.menu||[]).length).toBe(0);
 await contested.getByRole('button',{name:'Reset /diff to the default'}).click();

 // ── A key the system takes is said under its field, and saved all the same.
 const mac=await page.evaluate(()=>/Mac|iPhone|iPad/.test(navigator.platform||navigator.userAgent));
 const field=page.getByRole('textbox',{name:'Slash commands',exact:true});
 await field.fill(mac?'Meta+q':'Alt+F4');
 const note=page.getByRole('note',{name:'Slash commands: taken by the system'});
 await expect(note).toHaveText(mac?'Meta+q: macOS quits the app, so Lazybox may never see it.':'Alt+F4: the system closes the window, so Lazybox may never see it.');
 // In a browser tab the browser's own shortcuts come first too; a sequence is always free.
 await field.fill(mac?'Meta+Shift+t or ] ] /':'Ctrl+Shift+t or ] ] /');
 await expect(note).toHaveText(`${mac?'Meta':'Ctrl'}+Shift+t: in a browser tab, the browser reopens a closed tab, so Lazybox may never see it.`);
 await field.fill('] ] /');
 await expect(note).toHaveCount(0);
 await field.fill(mac?'Meta+q':'Alt+F4');
 await page.getByRole('button',{name:'Save shortcuts'}).click();
 await expect(page.locator('.settings-savebar [role=status]')).toContainText('Shortcuts saved.');
 await expect(note).toBeVisible();
 await drainPageErrors(errors);assert.deepEqual(errors,[]);
 console.log('PASS: a team command with a Lazybox name stays in the / menu and says how it is typed; Lazybox\'s runs by default; chosen from the menu or typed with its owner the team\'s reaches the agent under its own name; Settings → Shortcuts lists the contested names, gives one to the agent\'s command (said, kept across a reload) and resets it; every name is listed behind a search; the choice is written to keys.yaml and a save of the file is applied with no reload; a skill chosen in Settings and one of the person\'s own contest a Lazybox name at once, and a skill named like Claude\'s own /status is said to be kept, not offered; a name is given a key under the leader (with a draft the command goes in front of it and nothing is sent) (a free one offered, a taken one refused), which runs whatever the name runs, and is removed; a shortcut the system or the browser takes is said under its field and still saved.');
}finally{await browser?.close();await server.close();await f.close();}
