// Onboarding against the fake Runner: the first-run setup on a fresh install
// (one screen each, GitHub first, every check shown while it is pending; shown
// once, its buttons work, reopened from Help), no welcome for an existing user, and What's new after an update (shown once per release,
// never stealing focus, reopened from Help).
import {createServer} from './fixtures/vite-cache.mjs';
import react from '@vitejs/plugin-react';
import {chromium,expect} from './fixtures/playwright.mjs';
import {fileURLToPath} from 'node:url';
import {createHash} from 'node:crypto';
import {mkdir} from 'node:fs/promises';
import assert from 'node:assert/strict';
import {startRunnerFixture} from './fixtures/runner-ui.mjs';
import {testViteCache} from './fixtures/vite-cache.mjs';
import {releaseNotes} from '../packages/surfaces/src/release-notes.ts';
import { collectPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';

import { reviewShot } from './fixtures/review-shot.mjs';
const fixture=await startRunnerFixture();
const server=await createServer({...testViteCache(import.meta.url),configFile:false,root:fileURLToPath(new URL('../apps/web',import.meta.url)),plugins:[react()],server:{host:'127.0.0.1',port:0,proxy:{'/lazybox.bench.v1.RunnerService/':{target:fixture.url}}}});
let browser;
try{
 await server.listen();browser=await chromium.launch({headless:true});
 const origin=`http://127.0.0.1:${server.httpServer.address().port}`;
 const url=`${origin}/?view=workspace#token=${fixture.token}`;
 // The browser host keeps a workspace window's preferences in localStorage, under the Runner's scope.
 const scope=createHash('sha256').update(origin+'\0'+fixture.token).digest('hex');
 const welcomeKey=`${scope}:onboarding.welcome`,whatsNewKey=`${scope}:onboarding.whats-new`;
 const stored=(page,key)=>page.evaluate(key=>localStorage.getItem(key),key);
 const open=async(context,permission,before)=>{
  const page=await context.newPage();
  await before?.(page);
  page.setDefaultTimeout(10000);
  const errors=[];
  await collectPageErrors(page, errors);
  if(permission) await page.addInitScript(value=>Object.defineProperty(Notification,'permission',{get:()=>value}),permission);
  await page.goto(url);
  return {page,errors};
 };
 const help=async(page,item)=>{await page.locator('summary[aria-label="Help"]').click();await page.getByRole('button',{name:item,exact:true}).click();};
 const forward=(welcome,name='Next')=>welcome.locator('footer').getByRole('button',{name,exact:true}).click();
 const at=(welcome,title)=>expect(welcome.getByRole('heading',{name:title,level:2})).toBeVisible();
 // Holds a Runner answer until the test lets it go.
 const hold=async(page,method)=>{let release;const gate=new Promise(resolve=>{release=resolve;});await page.route(`**/${method}`,async route=>{await gate;await route.continue();});return ()=>release();};
 await mkdir('.cache',{recursive:true});

 // Help can open setup before Info has ever arrived.
 {
  const context=await browser.newContext({viewport:{width:1400,height:900}});
  let release;
  const {page,errors}=await open(context,undefined,async page=>{release=await hold(page,'Info');});
  try {
   await help(page,'Welcome & getting started');
   const welcome=page.getByRole('dialog',{name:'Welcome to Lazybox'});
   const agents=welcome.getByRole('button',{name:/^Agents/});
   await agents.click();
   await expect(agents).toContainText('Waiting for the Runner');
   const cards=welcome.getByRole('list',{name:'Agents on this computer'});
   await expect(cards).toHaveAttribute('aria-busy','false');
   await expect(cards.locator('.setup-agent-line')).toHaveText(['Waiting for the Runner','Waiting for the Runner']);
   await expect(cards.locator('.setup-skeleton')).toHaveCount(0);
   await expect(welcome.getByRole('button',{name:'Check again'})).toBeDisabled();
  } finally {release();}
  await drainPageErrors(errors);assert.deepEqual(errors,[]);await context.close();
 }

 // Info may arrive before the first workspace list. A populated catalog
 // must never briefly offer the first-run example.
 {
  const context=await browser.newContext({viewport:{width:1400,height:900}});
  let release;
  const {page,errors}=await open(context,undefined,async page=>{release=await hold(page,'ListCollections');});
  try {
   await expect(page.getByText('Connected',{exact:true}).first()).toBeVisible();
   await expect(page.getByRole('heading',{name:'Start something'})).toBeVisible();
   await expect(page.getByRole('button',{name:'Try a read-only example'})).toHaveCount(0);
  } finally {release();}
  await expect(page.getByRole('navigation',{name:'Workspaces'})).toContainText('Alpha feature');
  await expect(page.getByRole('button',{name:'Try a read-only example'})).toHaveCount(0);
  await drainPageErrors(errors);assert.deepEqual(errors,[]);await context.close();
 }

 // (a) A fresh install: no workspace, no conversation.
 const savedCollections=fixture.collections.splice(0),savedSessions=fixture.sessions.splice(0);
 {
  const context=await browser.newContext({viewport:{width:1400,height:900}});
  let answerGitHub,answerAgents;
  const {page,errors}=await open(context,undefined,async page=>{answerGitHub=await hold(page,'GetGitHubConnection');answerAgents=await hold(page,'GetProviderAvailability');});
  const welcome=page.getByRole('dialog',{name:'Welcome to Lazybox'});
  const steps=welcome.getByRole('list',{name:'Setup steps'});
  await at(welcome,'Set up Lazybox');
  await expect(welcome.getByRole('button',{name:'Next',exact:true})).toBeFocused();
  await expect(welcome.getByText('Run example')).toHaveCount(0);
  await page.keyboard.press('Enter');
  // GitHub is the first setup step, even while the Runner is still checking.
  await at(welcome,/bring your code/);
  await expect(welcome.getByRole('list',{name:'Agents on this computer'})).toHaveCount(0);
  await expect(welcome.getByText('Checking your GitHub connection…')).toBeVisible();
  await expect(steps.getByRole('button',{name:/GitHub/})).toContainText('Checking…');
  await expect(steps.getByRole('button',{name:/Agents/})).toContainText('Checking…');
  answerGitHub();
  await expect(welcome.getByRole('heading',{name:'Connect with a personal token'})).toBeVisible();
  await expect(welcome.getByRole('button',{name:'Next'})).toBeVisible();
  await page.waitForTimeout(400);await reviewShot(page, {path:'.cache/onboarding-welcome.png'});
  await page.emulateMedia({colorScheme:'dark'});await page.waitForTimeout(500);await reviewShot(page, {path:'.cache/onboarding-welcome-dark.png'});await page.emulateMedia({colorScheme:null});
  // A click outside does not throw the setup away.
  await page.mouse.click(5,450);await expect(welcome).toBeVisible();
  // Without GitHub: folders, in the same dialog the repository picker opens. Escape closes only that one.
  await welcome.getByRole('button',{name:'Add folders from this computer'}).click();
  const folders=page.getByRole('dialog',{name:'Local folders'});
  await expect(folders.getByRole('textbox',{name:'Folder to search'})).toBeVisible();
  await expect(folders.getByRole('region',{name:'GitHub connection'})).toHaveCount(0);
  await page.keyboard.press('Escape');await expect(folders).toHaveCount(0);await expect(welcome).toBeVisible();
  // A rejected token says so and is cleared; a good one shows whose code it found.
  const token=welcome.getByLabel('Personal access token');
  await token.fill('ghp_rejected_fixture');await token.press('Enter');
  await expect(welcome.getByRole('alert')).toContainText('Token rejected');await expect(token).toHaveValue('');
  await token.fill('ghp_offline_fixture');await token.press('Enter');
  await at(welcome,'Your code is here');
  await expect(welcome.getByRole('status').filter({hasText:'Connected as fixture-user'})).toContainText(/\d+ repositories ready/);
  await expect(steps.getByRole('button',{name:/GitHub/})).toContainText('fixture-user');
  await expect(welcome.getByRole('button',{name:'Next'})).toBeFocused();
  await page.waitForTimeout(600);await reviewShot(page, {path:'.cache/onboarding-github-connected.png'});
  await page.keyboard.press('Enter');
  // Agents: a card for each from the first frame, pending until the check answers.
  await at(welcome,'Meet your agents');
  const agents=welcome.getByRole('list',{name:'Agents on this computer'});
  await expect(agents).toHaveAttribute('aria-busy','true');
  await expect(agents.getByRole('listitem')).toHaveText([/Looking for Claude Code…/,/Looking for Codex…/]);
  await page.waitForTimeout(400);await reviewShot(page, {path:'.cache/onboarding-agents-pending.png'});
  answerAgents();
  await expect(agents.getByRole('listitem')).toHaveText([/Claude Code 2\.1\.311 installed/,/Codex 0\.98\.0 installed/]);
  await expect(agents).toHaveAttribute('aria-busy','false');
  await expect(steps.getByRole('button',{name:/Agents/})).toContainText('2 ready');
  await expect(welcome.getByRole('button',{name:'Next'})).toBeFocused();
  await page.waitForTimeout(300);await reviewShot(page, {path:'.cache/onboarding-agents.png'});
  await forward(welcome);
  await at(welcome,'Make it yours');
  await page.waitForTimeout(400);await reviewShot(page, {path:'.cache/onboarding-style.png'});
  await expect(welcome.getByRole('radio',{name:'Standard'})).toBeChecked();
  await welcome.getByRole('radio',{name:'Focused'}).check();
  await expect(welcome.getByLabel('Focused preview')).toContainText('Tests passed');
  await expect(page.locator('main.workspace-shell')).toHaveAttribute('data-workspace-details','false');
  await expect(welcome.getByLabel('Delegation')).toBeHidden();
  await welcome.getByText('Agent preferences').click();
  await welcome.getByLabel('Delegation').selectOption('parallel');
  await welcome.getByLabel('Agent personality').selectOption('hands-on-v2');
  await expect(welcome.getByLabel('Personality preview')).toContainText('make a reversible fix');
  await forward(welcome);await at(welcome,'You’re ready');
  await expect(welcome.getByRole('button',{name:'New task'})).toHaveCount(0);
  await page.waitForTimeout(400);await reviewShot(page, {path:'.cache/onboarding-ready.png'});
  await forward(welcome,'Take the guided tour');
  const preview=page.getByRole('dialog',{name:'Guided tour'});
  await at(preview,'Give your agent a task');
  await forward(preview,'Run example');
  await at(preview,'Your agent is working');
  await page.keyboard.press('Escape');
  await expect(preview).toHaveCount(0);
  await expect(welcome.getByRole('button',{name:'Finish'})).toBeFocused();
  assert.equal(fixture.sessions.length,0);
  assert.equal(fixture.collections.length,0);
  await welcome.getByText('Keyboard shortcuts',{exact:true}).click();
  // The five keys, from the default (vim) keymap, and Go to file for this platform.
  const list=welcome.locator('dl[aria-label="The five keys that matter"]');
  await expect(list.locator('dt')).toHaveCount(5);
  await expect(list).toContainText('Leave the agent');await expect(list).toContainText('New task');await expect(list).toContainText('Go to file');await expect(list).toContainText('Inbox');await expect(list).toContainText('Next / previous');
  assert.match(await list.locator('div').nth(1).locator('kbd').textContent(),/^(⌘N|Ctrl\+N)$/);
  assert.deepEqual(await list.locator('div').nth(4).locator('kbd').allTextContents(),['j','k']);
  assert.match((await list.locator('div').nth(2).locator('kbd').textContent()),/^(⌘P|Ctrl\+P)$/);
  // The documentation ships with the app: a button, never a web link.
  await expect(welcome.getByRole('button',{name:/Read the documentation/})).toBeVisible();
  await expect(welcome.getByRole('link',{name:/Read the documentation/})).toHaveCount(0);
  // What's new is never shown on a first run: the newest release is recorded silently.
  await expect(page.getByRole('complementary',{name:"What's new"})).toHaveCount(0);
  assert.equal(await stored(page,whatsNewKey),releaseNotes[0].id);
  // Any step opens from the list, and Back goes back one.
  await forward(welcome,'Back');await at(welcome,'Make it yours');
  await steps.getByRole('button',{name:/Agents/}).click();await at(welcome,'Meet your agents');
  // Claude: the API key is the recommendation (CLAUDE_COMPLIANCE.md), with the
  // person's own sign-in said as unconfirmed; Codex signs in with its plan.
  await expect(welcome).toContainText('Claude: add an Anthropic API key. It is the way Anthropic documents for apps built on its Agent SDK');
  await expect(welcome).toContainText('Anthropic has not confirmed it for such apps');
  await welcome.getByText('Account options').click();
  await expect(welcome.getByRole('button',{name:'Sign in to Codex'})).toBeVisible();
  await expect(welcome).not.toContainText('Lazybox switches when one reaches its limit');
  await welcome.getByRole('button',{name:'Add an API key'}).click();
  await expect(welcome).toHaveCount(0);
  await expect(page.getByRole('tab',{name:'Agents & workspaces'})).toHaveAttribute('aria-selected','true');
  await expect(page.getByRole('textbox',{name:'Use an Anthropic API key'})).toBeVisible();
  assert.equal(await stored(page,welcomeKey),'seen');
  // Shown once: a reload does not show it again.
  await page.reload();
  await expect(page.getByText('Start a task: its repositories, an agent and your first message, in a workspace of its own.')).toBeVisible();
  await page.waitForTimeout(600);
  await expect(page.getByRole('dialog',{name:'Welcome to Lazybox'})).toHaveCount(0);
  // The demo lives in Help and never starts a real task or takes us into setup.
  await help(page,'Guided tour');
  const tour=page.getByRole('dialog',{name:'Guided tour'});
  await at(tour,'Give your agent a task');
  await expect(tour.getByRole('button',{name:'Run example'})).toBeFocused();
  await reviewShot(page,{path:'.cache/onboarding-tour.png',animations:'disabled'});
  await page.keyboard.press('Enter');
  await at(tour,'Your agent is working');
  await forward(tour,'Close example window');
  await at(tour,'The work continues');
  await forward(tour,'Reopen example');
  await at(tour,'Review the fix');
  await expect(tour).toContainText('2 tests passed');
  assert.equal(fixture.sessions.length,0);
  await forward(tour,'Done');
  await expect(tour).toHaveCount(0);
  await expect(welcome).toHaveCount(0);
  await help(page,'Welcome & getting started');
  await forward(welcome);
  await at(welcome,'Your code is here');
  await forward(welcome,'Back');await at(welcome,'Set up Lazybox');
  await page.keyboard.press('Escape');
  await expect(welcome).toHaveCount(0);
  await help(page,'Welcome & getting started');
  await steps.getByRole('button',{name:/Review/}).click();
  await expect(welcome.getByRole('button',{name:'Finish'})).toBeFocused();
  await forward(welcome,'Finish');
  await expect(welcome).toHaveCount(0);
  const task=page.getByRole('dialog',{name:'New task'});
  await expect(task).toHaveCount(0);
  assert.equal(fixture.sessions.length,0);
  await page.keyboard.press('Meta+n');
  await expect(task).toBeVisible();
  await expect(task.getByLabel('Delegation')).toHaveValue('parallel');
  await expect(task.getByLabel('Personality')).toHaveValue('hands-on-v2');
  await page.keyboard.press('Escape');await expect(page.getByRole('dialog',{name:'New task'})).toHaveCount(0);
  // Help → Keyboard shortcuts opens the shortcuts overlay (Customize there leads to Settings).
  await help(page,'Keyboard shortcuts');
  const overlay=page.getByRole('dialog',{name:'Keyboard shortcuts'});await expect(overlay).toBeVisible();await page.keyboard.press('Escape');await expect(overlay).toHaveCount(0);
  // Help → Documentation opens the bundled docs, offline: pages, links between
  // them, anchors, Back, and search; Escape closes.
  await help(page,'Documentation');
  const docs=page.getByRole('dialog',{name:'Documentation'});await expect(docs).toBeVisible();
  await expect(docs.locator('.docs-page h1')).toContainText('Lazybox documentation');
  await docs.locator('.docs-page a.doc-link',{hasText:'Getting started'}).first().click();
  await expect(docs.locator('.docs-page h1')).toContainText('Getting started');
  await docs.getByRole('button',{name:'Back'}).click();
  await expect(docs.locator('.docs-page h1')).toContainText('Lazybox documentation');
  await docs.getByRole('searchbox',{name:'Search the documentation'}).fill('keyboard shortcuts');
  await expect(docs.getByRole('navigation',{name:'Search results'}).getByRole('button').first()).toBeVisible();
  await docs.getByRole('searchbox',{name:'Search the documentation'}).press('Enter');
  await expect(docs.getByRole('navigation',{name:'Pages'})).toBeVisible();
  await reviewShot(page, {path:'.cache/onboarding-docs.png'});
  await page.keyboard.press('Escape');await expect(docs).toHaveCount(0);
  await drainPageErrors(errors);assert.deepEqual(errors,[]);
  await context.close();
 }
 // With no tools, retry after installation, then recover from a failed sign-in.
 fixture.availability.claude.installed=false;
 fixture.availability.codex.installed=false;
 {
  const context=await browser.newContext({viewport:{width:460,height:700}});
  const {page,errors}=await open(context);
  const welcome=page.getByRole('dialog',{name:'Welcome to Lazybox'});
  await page.emulateMedia({reducedMotion:'reduce'});
  await at(welcome,'Set up Lazybox');
  await expect(welcome.locator('.setup-intro li').first()).toHaveCSS('animation-name','none');
  assert.ok(await welcome.evaluate(node=>node.scrollWidth<=node.clientWidth && node.querySelector('.setup-screen').scrollWidth<=node.querySelector('.setup-screen').clientWidth));
  await forward(welcome);
  await forward(welcome);await at(welcome,'Meet your agents');
  await expect(welcome).toContainText('npm install -g @openai/codex');
  await expect(welcome.getByRole('button',{name:'Next'})).toBeVisible();
  assert.ok(await welcome.evaluate(node=>node.scrollWidth<=node.clientWidth));
  await page.waitForTimeout(400);await reviewShot(page, {path:'.cache/onboarding-agents-narrow.png'});
  await forward(welcome,'Next');
  await forward(welcome);
  await at(welcome,'Connect an agent to start');
  await expect(welcome).not.toContainText('read-only example');
  await expect(welcome.getByRole('button',{name:'Finish'})).toBeEnabled();
  await welcome.getByRole('button',{name:'Set up an agent'}).click();
  await at(welcome,'Meet your agents');
  fixture.availability.codex.installed=true;
  for(const [state,line,detail] of [['limited','limit reached','Wait for the reset'],['billing','billing problem','Fix the plan with the provider']]){
   for(const id of ['codex-default','codex-saved']) fixture.availability.states[id]={state};
   await welcome.getByRole('button',{name:'Check again'}).click();
   await expect(welcome.locator('.setup-agent-line').filter({hasText:line})).toBeVisible();
   await expect(welcome.getByText('Account options').locator('..')).not.toHaveAttribute('open','');
   await forward(welcome);await forward(welcome);
   await expect(welcome.getByRole('heading',{level:2})).toContainText(line);
   await expect(welcome).toContainText(detail);
   await expect(welcome.getByRole('button',{name:'Set up an agent'})).toHaveCount(0);
   await welcome.getByRole('button',{name:'Review agents'}).click();
  }
  for(const id of ['codex-default','codex-saved']) fixture.availability.states[id]={state:'sign_in'};
  await welcome.getByRole('button',{name:'Check again'}).click();
  await expect(welcome.getByRole('button',{name:'Connect Codex'})).toBeVisible();
  // Settings and back: the setup is where it was.
  await welcome.getByRole('button',{name:'Connect Codex'}).click();
  await expect(page.getByRole('tab',{name:'Subscriptions',exact:true})).toHaveAttribute('aria-selected','true');
  await page.getByRole('navigation',{name:'Pages'}).getByRole('button',{name:'Work'}).click();
  await at(welcome,'Meet your agents');
  delete fixture.availability.states['codex-default'];
  await welcome.getByRole('button',{name:'Check again'}).click();
  await expect(welcome.locator('button.primary')).toHaveText('Next');
  await drainPageErrors(errors);assert.deepEqual(errors,[]);
  await context.close();
 }
 // A fresh browser with one usable account. Exercise the real task submission
 // and stream the fixture's answer on the session that received the prompt.
 // Inherited sign-in is known to GetProviderAvailability before any usage observation.
 const observations=fixture.profiles.map(profile=>profile.availability);
 for(const profile of fixture.profiles) delete profile.availability;
 fixture.runner.journalMessages=true;
 for(const permission of ['default','denied']){
  const context=await browser.newContext({viewport:{width:460,height:700}});
  const start=performance.now();
  const {page,errors}=await open(context,permission);
  const welcome=page.getByRole('dialog',{name:'Welcome to Lazybox'});
  await forward(welcome);
  // Return, screen by screen, is enough once everything is connected.
  for(const title of ['Your code is here','Meet your agents','Make it yours']){
   await at(welcome,title);await expect(welcome.getByRole('button',{name:'Next'})).toBeFocused();await page.keyboard.press('Enter');
  }
  await expect(welcome.getByRole('button',{name:'Finish'})).toBeFocused();
  assert.ok(await welcome.evaluate(node=>node.scrollWidth<=node.clientWidth));
  await page.keyboard.press('Enter');
  await expect(welcome).toHaveCount(0);
  await expect(page.getByRole('dialog',{name:'New task'})).toHaveCount(0);
  assert.equal(fixture.sessions.length,0);
  const example=page.getByRole('button',{name:'Try a read-only example'});
  await expect(example).toBeVisible();
  await example.click();
  const prompt=page.getByLabel('First message',{exact:true});
  await expect(prompt).toBeFocused();
  await expect(prompt).toHaveValue(/Suggest three small coding tasks/);
  // The prompt can receive focus before the account check permits submission.
  await expect(page.getByRole('dialog',{name:'New task'}).getByRole('button',{name:'Start ↵',exact:true})).toBeEnabled();
  await expect(prompt).toBeFocused();
  await page.keyboard.press('Enter');
  await expect.poll(()=>fixture.sessions.length).toBe(1);
  const session=fixture.sessions[0];
  assert.equal(session.profileId,'codex-default');
  assert.equal(session.permission,'read-only');
  const stream=fixture.eventsOf(session.id);
  await expect.poll(()=>stream.events.some(row=>row.event.type==='operation_accepted' && row.event.text.includes('Suggest three'))).toBe(true);
  stream.push({type:'turn_started'});
  stream.push({type:'message_delta',text:'Try adding a unit test for an empty input.'});
  stream.push({type:'turn_ended',status:'completed'});
  await expect(page.getByText('Try adding a unit test for an empty input.',{exact:true}).first()).toBeVisible();
  console.log('First fixture reply, notifications',permission,Math.round(performance.now()-start),'ms');
  await page.reload();
  await expect(page.getByText('Try adding a unit test for an empty input.',{exact:true}).first()).toBeVisible();
  await expect(welcome).toHaveCount(0);
  await page.keyboard.press('Meta+n');
  const nextTask=page.getByRole('dialog',{name:'New task'});
  await expect(nextTask.getByLabel('Mode',{exact:true})).toHaveValue('default');
  await expect(nextTask.getByRole('button',{name:'Choose repositories instead'})).toHaveCount(0);
  await drainPageErrors(errors);assert.deepEqual(errors,[]);
  await context.close();
  fixture.collections.splice(0);fixture.sessions.splice(0);
 }
 fixture.runner.journalMessages=false;
 fixture.profiles.forEach((profile,i)=>{if(observations[i]) profile.availability=observations[i];});
 fixture.availability.claude.installed=true;
 delete fixture.availability.states['codex-saved'];
 fixture.collections.push(...savedCollections);fixture.sessions.push(...savedSessions);

 // (b) An existing user: workspaces already there. No welcome, recorded silently; nothing new to show.
 const context=await browser.newContext({viewport:{width:1400,height:900}});
 {
  const {page,errors}=await open(context);
  await expect(page.getByRole('navigation',{name:'Workspaces'})).toContainText('Alpha feature');
  await expect.poll(()=>stored(page,welcomeKey)).toBe('existing');
  await expect(page.getByRole('dialog',{name:'Welcome to Lazybox'})).toHaveCount(0);
  await expect(page.getByRole('complementary',{name:"What's new"})).toHaveCount(0);
  assert.equal(await stored(page,whatsNewKey),releaseNotes[0].id);

  // (c) After an update: the last release seen is older than the newest, or
  // one this build no longer lists (Dev and Working saw dated sections that a
  // release folded into its own): either way the newest shows.
  const older=releaseNotes.length>1?releaseNotes.at(-1).id:'2026-11-17.27';
  await page.evaluate(([key,value])=>localStorage.setItem(key,value),[whatsNewKey,older]);
  await page.reload();
  const card=page.getByRole('complementary',{name:"What's new"});
  await expect(card).toBeVisible();
  await expect(card).toContainText(releaseNotes[0].title);
  for(const item of releaseNotes[0].items)await expect(card).toContainText(item.title);
  // A big release shows its groups as headings.
  for(const group of new Set(releaseNotes[0].items.map(item=>item.group).filter(Boolean)))await expect(card.getByRole('heading',{name:group,exact:true})).toBeVisible();
  const between=releaseNotes.length-2;
  if(between>0)await expect(card.locator('summary')).toHaveText(`${between} more since you last looked`);
  // It does not take focus from work.
  assert.equal(await card.evaluate(node=>node.contains(document.activeElement)),false);
  await page.waitForTimeout(300);await reviewShot(page, {path:'.cache/onboarding-whats-new.png'});
  await card.getByRole('button',{name:'Got it'}).click();
  await expect(card).toHaveCount(0);
  assert.equal(await stored(page,whatsNewKey),releaseNotes[0].id);
  // Once per release.
  await page.reload();
  await expect(page.getByRole('navigation',{name:'Workspaces'})).toContainText('Alpha feature');
  await page.waitForTimeout(600);
  await expect(card).toHaveCount(0);
  // Help shows every release, focused; Escape dismisses it.
  await help(page,"What's new");
  await expect(card).toBeVisible();await expect(card).toBeFocused();
  if(releaseNotes.length>1)await expect(card.locator('summary')).toHaveText('Earlier releases');
  await page.keyboard.press('Escape');
  await expect(card).toHaveCount(0);
  await drainPageErrors(errors);assert.deepEqual(errors,[]);
 }
 await context.close();
 console.log('onboarding: welcome once on a fresh install, never for an existing user, What\'s new once per release, Help reopens both');
} finally {
 await browser?.close();await server.close();await fixture.close();
}
