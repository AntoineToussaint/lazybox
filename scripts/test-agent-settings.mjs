// Browser UX against an isolated RPC fixture; no local credentials or inference.
import {testViteCache} from './fixtures/vite-cache.mjs';
import {createServer} from './fixtures/vite-cache.mjs';
import react from '@vitejs/plugin-react';
import {chromium,expect} from './fixtures/playwright.mjs';
import {fileURLToPath} from 'node:url';
import assert from 'node:assert/strict';
import {mkdir} from 'node:fs/promises';
import {startRunnerFixture} from './fixtures/runner-ui.mjs';
import { collectPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';
import { reviewShot } from './fixtures/review-shot.mjs';
const fixture=await startRunnerFixture();
fixture.library.splice(0,fixture.library.length,...['api','web'].map((name,i)=>({id:i?'frontend':'backend',name,gitIdentity:`github:team/${name}`,sourceUrl:`https://github.com/team/${name}`,path:`/fixture/${name}`})));
fixture.profiles.push({id:'saved-codex',provider:'codex',label:'Codex personal',managed:true,isolation:'environment'});
const server=await createServer({...testViteCache(import.meta.url),configFile:false,root:fileURLToPath(new URL('../apps/web',import.meta.url)),plugins:[react()],server:{host:'127.0.0.1',port:0,proxy:{'/lazybox.bench.v1.RunnerService/':{target:fixture.url}}}});
let browser;
try{
 await server.listen();browser=await chromium.launch({headless:true});const page=await browser.newPage({viewport:{width:1450,height:1000}});page.setDefaultTimeout(10000);
 fixture.runnerSettings.notices=['developer-mode-paused'];
 fixture.runnerSettings.developer={mode:'default',defaultEnabled:false,feedbackWorkspace:'archived',experiments:[
  {id:'factory',title:'Factory',enabled:true},
  {id:'memory',title:'Structured memory',enabled:true},
  {id:'artifact-style',title:'Artifact design preferences'},
  {id:'workspace-feedback',title:'Workspace feedback'}
 ]};
 const errors=await collectPageErrors(page);
 await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/?view=workspace#token=${fixture.token}`);
 await page.getByRole('button',{name:'New workspace',exact:true}).click();
 const dialog=page.getByRole('dialog',{name:'New workspace',exact:true}),name=dialog.getByLabel('Workspace name',{exact:true});
 const api=dialog.getByRole('checkbox',{name:'team/api',exact:true}),web=dialog.getByRole('checkbox',{name:'team/web',exact:true});
 await api.check();await expect(name).toHaveValue('api');await api.uncheck();await web.check();await expect(name).toHaveValue('web');
 await api.check();await expect(name).toHaveValue('web + api');await name.fill('My feature');await api.uncheck();await expect(name).toHaveValue('My feature');
 await expect(dialog.getByLabel('Name suggestion')).toHaveCount(0);
 // Double-clicking a repository chooses it and creates the workspace at once, keeping the typed name.
 await dialog.locator('label').filter({has:page.getByRole('checkbox',{name:'team/api',exact:true})}).dblclick();await expect(dialog).toHaveCount(0);
 await expect(page.locator('.workspace-row').filter({hasText:'My feature'})).toBeVisible();
 await page.getByRole('button',{name:'Open Developer Mode',exact:true}).click();
 await expect(page.getByRole('button',{name:'Open Developer Mode',exact:true})).toHaveCount(0);
 await expect(page.getByRole('tab',{name:'Developer Mode',exact:true})).toHaveAttribute('aria-selected','true');
 const mode=page.getByRole('combobox',{name:'Developer Mode',exact:true});
 await expect(page.getByRole('switch',{name:'Factory',exact:true})).toBeDisabled();
 await mode.selectOption('on');
 await expect(page.getByRole('switch',{name:'Factory',exact:true})).toBeChecked();
 await page.getByRole('switch',{name:'Artifact design preferences'}).check();
 await page.getByLabel('Design guidance').fill('Use editorial typography');
 await expect(page.getByText(/each channel needs its own opt-in/)).toBeVisible();
 const workspaceRoute='**/ListCollections';
 const failWorkspaces=route=>route.fulfill({status:503,json:{code:'unavailable',message:'Workspaces unavailable'}});
 await page.route(workspaceRoute,failWorkspaces);
 await page.getByRole('switch',{name:'Workspace feedback'}).check();
 const retry=page.getByRole('button',{name:'Retry workspace list'});
 await expect(retry).toBeVisible();
 await expect(page.getByRole('button',{name:'Save developer settings'})).toBeDisabled();
 await page.unroute(workspaceRoute,failWorkspaces);
 await retry.click();
 await expect(retry).not.toBeVisible();
 await expect(page.getByLabel('Design guidance')).toHaveValue('Use editorial typography');
 await expect(page.getByText(/The saved workspace is unavailable/)).toBeVisible();
 await page.getByLabel('Feedback workspace').selectOption('alpha');
 await expect(page.getByText(/The saved workspace is unavailable/)).not.toBeVisible();
 await page.getByRole('button',{name:'Save developer settings'}).click();
 await expect.poll(()=>fixture.runnerSettings.developer?.feedbackWorkspace).toBe('alpha');
 await expect(page.getByLabel('Design guidance')).toHaveValue('Use editorial typography');
 assert.equal(fixture.runnerSettings.permission,'');
 await page.getByText('Inspect agent instructions',{exact:true}).click();
 await expect(page.getByText('You are running inside Lazybox.',{exact:true})).toBeVisible();
 const events=fixture.openEvents('alpha-session');
 events.push({type:'turn_ended',status:'completed',text:'private trace payload'});
 for (const command of ['make developer','make production','make fake-setup']) await expect(page.getByText(command,{exact:true})).toBeVisible();
 events.push({type:'failure',text:'private failure payload'});
 // The failure should still be inspectable after noisy internal records.
 for (let i=0;i<110;i++) events.push({type:'internal',text:'private trace payload'});
 fixture.openEvents('beta-session').push({type:'failure',text:'another workspace'});
 const review=page.locator('.settings-group').filter({hasText:'Review workspace conversations'});
 const choose=review.getByLabel('Workspace to review');
 await choose.selectOption('alpha');
 await review.getByRole('button',{name:'Review conversations'}).click();
 await expect(review.getByRole('status')).toContainText('1 failure');
 await expect(review.getByRole('status')).toContainText('Reviewed 1 of 1 conversation.');
 await expect(review).not.toContainText('private failure payload');
 await expect(review).not.toContainText('another workspace');
 await reviewShot(review, {path:'.cache/workspace-feedback-review.png'});
 await review.getByRole('button',{name:'Inspect trace'}).click();
 await expect(page.getByLabel('Execution trace',{exact:true})).toHaveValue('alpha-session');
 await expect(page.locator('#developer-panel pre')).toContainText('failure');
 await expect(page.locator('#developer-panel pre')).toContainText('turn_ended');
 await expect(page.locator('#developer-panel pre')).not.toContainText('private trace payload');
 await choose.selectOption('beta');
 await expect(page.getByLabel('Execution trace',{exact:true})).toHaveValue('');
 await expect(page.locator('#developer-panel pre')).toHaveCount(0);
 await expect(review.getByRole('status')).toHaveCount(0);
 // Unreadable histories must not count as clean chats. Results stay in
 // priority order even when the Runner returns quiet conversations first.
 const extra = ['quiet','missing','stopped'].map(id=>({...fixture.sessions[1],id,collectionId:'beta',title:id}));
 fixture.sessions.unshift(...extra);
 fixture.openEvents('quiet');
 fixture.openEvents('missing').missing=true;
 fixture.openEvents('stopped').push({type:'turn_ended',status:'interrupted'});
 await review.getByRole('button',{name:'Review conversations'}).click();
 await expect(review.getByRole('status')).toContainText('Reviewed 3 of 4');
 await expect(review.locator('.dev-review-row strong')).toHaveText(['Conversation beta-session','stopped','missing','quiet']);
 await expect(review).toContainText('History unavailable');
 await reviewShot(review, {path:'.cache/workspace-feedback-mixed.png'});
 assert.deepEqual(await page.evaluate(()=>({
   notice: !!document.querySelector('.account-notice'),
   dirty: !document.querySelector('#developer-panel .settings-savebar button').disabled,
 })), {notice:false, dirty:false});
 const factory=page.getByRole('switch',{name:'Factory',exact:true});
 await factory.uncheck();
 await expect(page.getByRole('button',{name:'Save developer settings'})).toBeEnabled();
 await factory.check();
 await expect(page.getByRole('button',{name:'Save developer settings'})).toBeDisabled();
 fixture.tailReadDelayMs=500;
 await review.getByRole('button',{name:'Review again'}).click();
 await review.getByRole('button',{name:'Cancel review'}).click();
 fixture.tailReadDelayMs=0;
 fixture.sessions.splice(0,extra.length);
 await expect(review.getByRole('status')).toHaveCount(0);
 await mode.selectOption('off');
 await expect(review).toHaveCount(0);
 await mode.selectOption('on');
 await page.getByRole('tab',{name:'Agents & workspaces',exact:true}).click();
 await page.getByLabel('Suggested workspace names').selectOption('generated');await page.getByLabel('Default permissions').selectOption('yolo');
 await page.getByLabel('Lazybox context for every new agent').fill('Shared workspace rules');await page.getByLabel('Additional Claude context').fill('Claude-specific instructions');
 // About you: who agents work for, with seniority per area rather than one label.
 const about=page.getByRole('group',{name:'Expertise by area'});
 await page.getByLabel('Background',{exact:true}).fill('Founder, backend engineer for 15 years');
 await about.getByRole('button',{name:'Add an area'}).click();await about.getByLabel('Area 1',{exact:true}).fill('Go');await about.getByLabel('Level in Go',{exact:true}).selectOption('expert');
 await about.getByRole('button',{name:'Add an area'}).click();await about.getByLabel('Area 2',{exact:true}).fill('React');await about.getByLabel('Level in React',{exact:true}).selectOption('new');
 await about.getByRole('button',{name:'Add an area'}).click();await about.getByRole('button',{name:'Remove area 3',exact:true}).click();await expect(about.getByLabel('Area 3',{exact:true})).toHaveCount(0);
 await page.getByLabel('How to talk to you',{exact:true}).fill('Short answers. Capitals are emphasis, not anger.');
 await mkdir('.cache',{recursive:true});await reviewShot(page.locator('.about-you'), {path:'.cache/agent-settings-about-you.png'});
 // claude.ai connectors stay out of Lazybox sessions until the person turns them on.
 const connectors=page.getByRole('switch',{name:'Use my claude.ai connectors in Lazybox sessions'});
 await expect(connectors).not.toBeChecked();await mkdir('.cache',{recursive:true});await reviewShot(page.locator('.settings-row').filter({has:connectors}), {path:'.cache/agent-settings-connectors.png'});
 await page.getByRole('button',{name:'Save agent settings'}).click();await expect(page.getByRole('status').filter({hasText:'Agent settings saved.'})).toBeVisible();
 assert.equal(fixture.mutations.findLast(m=>m.method==='SaveRunnerSettings').body.claudeAiConnectors??false,false);
 const savedAbout=fixture.mutations.findLast(m=>m.method==='SaveRunnerSettings').body.aboutYou;
 assert.equal(savedAbout.background,'Founder, backend engineer for 15 years');assert.equal(savedAbout.communication,'Short answers. Capitals are emphasis, not anger.');
 assert.deepEqual(savedAbout.expertise,[{area:'Go',level:'expert'},{area:'React',level:'new'}]);
 // Saved: the form is clean again.
 await expect(page.getByRole('button',{name:'Save agent settings'})).toBeDisabled();
 await connectors.check();await page.getByRole('button',{name:'Save agent settings'}).click();await expect(page.getByRole('status').filter({hasText:'Agent settings saved.'})).toBeVisible();
 assert.equal(fixture.mutations.findLast(m=>m.method==='SaveRunnerSettings').body.claudeAiConnectors,true);
 await connectors.uncheck();await page.getByRole('button',{name:'Save agent settings'}).click();await expect(page.getByRole('status').filter({hasText:'Agent settings saved.'})).toBeVisible();
 await page.getByRole('navigation',{name:'Pages'}).getByRole('button', { name: 'Work', exact: true }).click();await page.getByRole('button',{name:'New workspace',exact:true}).click();await expect(name).toHaveValue('gentle-copper-otter');await api.check();await expect(name).toHaveValue('gentle-copper-otter');await dialog.getByRole('button',{name:'Cancel',exact:true}).click();
 await page.getByRole('button',{name:'Settings',exact:true}).click();await page.getByRole('tab',{name:'Pricing',exact:true}).click();await page.getByRole('button',{name:'Add model price',exact:true}).click();await page.getByLabel('Exact model ID').fill('claude-fable-5-1');
 for(const [label,value] of [['Input','10'],['Output','50'],['Cache read','0.25'],['Cache write · 5 minutes','12.5'],['Cache write · 1 hour','20']])await page.getByLabel(label,{exact:true}).fill(value);
 await page.getByRole('button',{name:'Save model price',exact:true}).click();await expect(page.getByRole('status').filter({hasText:'Model price saved.'})).toBeVisible();
 const price=fixture.mutations.findLast(m=>m.method==='SetModelPrice').body.price;assert.equal(price.input,'10000');assert.equal(price.cacheRead,'250');assert.equal(price.cacheWrite5m,'12500');
 await mkdir('.cache',{recursive:true});await reviewShot(page, {path:'.cache/agent-pricing-settings.png'});
 // A new conversation is the workspace's: its button is in the workspace bar, on the Work page.
 await page.getByRole('navigation',{name:'Pages'}).getByRole('button',{name:'Work',exact:true}).click();
 await page.getByRole('button',{name:'New conversation',exact:true}).click();const setup=page.getByRole('dialog',{name:'New conversation',exact:true});await expect(setup.getByRole('button',{name:'Start with last settings'})).toBeFocused();
 await reviewShot(page, {path:'.cache/agent-startup.png'});
 await setup.getByRole('combobox',{name:'Agent',exact:true}).click();await setup.getByRole('option',{name:/^Codex/}).click();await setup.getByLabel('Account profile').selectOption('saved-codex');
 await setup.getByRole('combobox',{name:'Permissions',exact:true}).selectOption('yolo');await setup.getByText('Model & context',{exact:true}).click();await setup.getByLabel('Additional session context').fill('Inspect this workspace');
 const launch=fixture.holdRequest('OpenSession');
 try {
   await setup.getByRole('button',{name:'Start Codex ↗',exact:true}).click();
   await expect(setup.getByRole('button',{name:'Start with last settings'})).toBeDisabled();
   await expect(setup.getByRole('status').filter({hasText:'Starting Codex'})).toBeVisible();
   await expect.poll(()=>launch.reads).toBe(1);
 } finally { launch.release(); }
 await expect(setup).not.toBeVisible();
 let opened=fixture.mutations.findLast(m=>m.method==='OpenSession').body;assert.equal(opened.options.permission,'yolo');assert.equal(opened.options.instructions,'Inspect this workspace');
 // An agent proposed two entries, each quoting the person: one is added and saved, one dismissed; nothing is written for them.
 // The profile was last reviewed long ago: the person is asked, and "Still accurate" renews it on save.
 fixture.runnerSettings.aboutSuggestions=[{id:'p1',field:'expertise',text:'Terraform',level:'new',evidence:'I am new to Terraform, walk me through it',reason:'So agents explain Terraform concepts.',source:'infra'},{id:'p2',field:'communication',text:'Answer in French.',evidence:'réponds en français',source:'infra'}];
 fixture.runnerSettings.aboutYou={...fixture.runnerSettings.aboutYou,stale:true,reviewedAt:String(Math.floor(Date.UTC(2026,2,3)/1000)),
  // Each line of free text carries its own date: the old one is named, the recent one is not.
  lines:[{field:'background',text:'Founder, backend engineer for 15 years',since:String(Math.floor(Date.UTC(2026,2,3)/1000))},{field:'communication',text:'Short answers. Capitals are emphasis, not anger.',since:String(Math.floor(Date.now()/1000))}]};
 await page.getByRole('button',{name:'Settings',exact:true}).click();await page.getByRole('tab',{name:'Agents & workspaces',exact:true}).click();
 const proposed=page.getByRole('group',{name:'Suggested by your agents'});
 await expect(proposed).toContainText('I am new to Terraform, walk me through it');await expect(proposed).toContainText('So agents explain Terraform concepts. · From infra');
 await expect(page.locator('.about-stale')).toContainText('You last reviewed this in Mar 2026');
 await expect(page.locator('.about-old-line')).toHaveText([' One line unchanged since Mar 2026: “Founder, backend engineer for 15 years”']);
 await mkdir('.cache',{recursive:true});await reviewShot(page.locator('.about-you'), {path:'.cache/agent-settings-about-you-proposals.png'});
 await proposed.getByRole('button',{name:'Dismiss How to talk to you: Answer in French.'}).click();
 await expect(proposed.getByText('Answer in French.')).toHaveCount(0);assert.deepEqual(fixture.mutations.findLast(m=>m.method==='DismissAboutSuggestions').body,{ids:['p2']});
 await proposed.getByRole('button',{name:'Add Expertise: Terraform · New to it'}).click();await expect(page.getByLabel('Level in Terraform',{exact:true})).toHaveValue('new');
 await page.getByRole('button',{name:'Still accurate'}).click();await expect(page.locator('.about-stale')).toContainText('Marked as still accurate');
 await page.getByRole('button',{name:'Save agent settings'}).click();await expect(page.getByRole('status').filter({hasText:'Agent settings saved.'})).toBeVisible();
 const reviewed=fixture.mutations.findLast(m=>m.method==='SaveRunnerSettings').body.aboutYou;
 assert.equal(reviewed.confirm,true);assert.deepEqual(reviewed.expertise.map(e=>[e.area,e.level]),[['Go','expert'],['React','new'],['Terraform','new']]);
 assert.ok(!(reviewed.communication||'').includes('French'),'a dismissed proposal was saved');
 await expect(page.locator('.about-stale')).toHaveCount(0);await expect(proposed).toHaveCount(0);
 await page.getByRole('navigation',{name:'Pages'}).getByRole('button', { name: 'Work', exact: true }).click();
 // Reset the explicitly saved Runner default; one-off session YOLO must not be remembered.
 await page.getByRole('button',{name:'Settings',exact:true}).click();await page.getByRole('tab',{name:'Agents & workspaces',exact:true}).click();await expect(page.getByLabel('Background',{exact:true})).toHaveValue('Founder, backend engineer for 15 years');await expect(page.getByLabel('Level in React',{exact:true})).toHaveValue('new');await page.getByLabel('Default permissions').selectOption('');await page.getByRole('button',{name:'Save agent settings'}).click();await expect(page.getByRole('status').filter({hasText:'Agent settings saved.'})).toBeVisible();
 const before=fixture.mutations.filter(m=>m.method==='OpenSession').length;
 await page.getByRole('navigation',{name:'Pages'}).getByRole('button',{name:'Work',exact:true}).click();
 await page.getByRole('button',{name:'New conversation',exact:true}).click();
 await setup.getByLabel('Account profile').selectOption('codex-default');
 const background=fixture.holdRequest('OpenSession');
 try {
   await setup.getByRole('button',{name:'Start with last settings',exact:true}).click();
   await expect.poll(()=>background.reads).toBe(1);
   await setup.getByRole('button',{name:'Start in background'}).click();
   await expect(setup).not.toBeVisible();
   await page.getByRole('button',{name:'Settings',exact:true}).click();
 } finally { background.release(); }
 await expect(page.getByText('Codex conversation started',{exact:true})).toBeVisible();
 await expect(page.getByRole('tab',{name:'Agents & workspaces',exact:true})).toBeVisible();
 await page.getByRole('button',{name:'Open conversation',exact:true}).click();
 await expect(page.getByRole('tab',{name:'Agents & workspaces',exact:true})).not.toBeVisible();
 await expect.poll(()=>fixture.mutations.filter(m=>m.method==='OpenSession').length).toBe(before+1);await expect(setup).not.toBeVisible();
 opened=fixture.mutations.findLast(m=>m.method==='OpenSession').body;assert.equal(opened.profileId,'saved-codex');assert.ok(!opened.options.permission);assert.ok(!opened.options.instructions);
 await page.reload();await expect(page.getByRole('button',{name:'New conversation',exact:true})).toBeVisible();assert.equal(fixture.mutations.filter(m=>m.method==='OpenSession').length,before+1,'Reload started a session');
 fixture.profiles.splice(fixture.profiles.findIndex(p=>p.id==='saved-codex'),1);
 await page.reload();await page.getByRole('button',{name:'New conversation',exact:true}).click();await page.getByRole('button',{name:'Start with last settings',exact:true}).click();
 await expect(setup.getByRole('alert')).toContainText('The last account is no longer available');
 assert.equal(fixture.mutations.filter(m=>m.method==='OpenSession').length,before+1,'Missing saved account silently switched to another account');
 await drainPageErrors(errors);assert.deepEqual(errors,[]);console.log('PASS: selection-aware names, the About you profile with per-area expertise, agent proposals added or dismissed, a stale profile confirmed, custom/generated names, durable settings UI, exact price units, explicit YOLO/context, remembered account and one-click start without replay. Fixture only.');
}finally{await browser?.close();await server.close();await fixture.close();}
