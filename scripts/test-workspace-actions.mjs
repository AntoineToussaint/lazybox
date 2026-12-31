import {testViteCache} from './fixtures/vite-cache.mjs';
import {createServer} from './fixtures/vite-cache.mjs';
import react from '@vitejs/plugin-react';
import {chromium,webkit,expect} from './fixtures/playwright.mjs';
import {fileURLToPath} from 'node:url';
import assert from 'node:assert/strict';
import {startRunnerFixture} from './fixtures/runner-ui.mjs';
import { collectPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';
import { reviewShot } from './fixtures/review-shot.mjs';
const fixture=await startRunnerFixture();
const regression=process.env.REPRO_OLD_BLUR?{name:'reproduce-old-blur',enforce:'pre',transform(code,id){if(id.endsWith('/CollectionPanel.tsx'))return code.replace('<details className="workspace-actions"','<details className="workspace-actions" onBlur={event=>{if(!event.currentTarget.contains(event.relatedTarget as Node))event.currentTarget.open=false;}}');}}:null;
const server=await createServer({...testViteCache(import.meta.url),configFile:false,root:fileURLToPath(new URL('../apps/web',import.meta.url)),plugins:[regression,react()].filter(Boolean),server:{host:'127.0.0.1',port:0,proxy:{'/lazybox.bench.v1.RunnerService/':{target:fixture.url}}}});
let browser;
try{
 await server.listen();browser=await(process.env.TEST_WEBKIT?webkit:chromium).launch({headless:true});const page=await browser.newPage({viewport:{width:1250,height:900}});const errors=await collectPageErrors(page);page.setDefaultTimeout(8000);
 await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&collection=alpha&session=alpha-session#token=${fixture.token}`,{waitUntil:'domcontentloaded',timeout:30000});
 const rows=page.locator('.workspace-row');await expect(rows).toHaveCount(2);
 for(const row of await rows.all()){const name=await row.locator('.workspace-label strong').boundingBox(),bounds=await row.boundingBox(),action=await row.locator('summary').boundingBox();assert.ok(Math.abs((name.y+name.height/2)-(action.y+action.height/2))<2,'actions must align with workspace name');assert.ok(action.x+action.width<=bounds.x+bounds.width,'actions remain inside the row at its right edge');}
 await expect(page.locator('.workspace-conversations')).toHaveCount(0);await expect(rows.first().getByRole('button',{name:'New conversation in Alpha feature'})).toHaveCount(1);
 // Exercise a different workspace without changing the currently viewed chat.
 const actions=page.getByLabel('Actions for Beta release',{exact:true});await actions.click();
 // A short, scrolling sidebar must not clip actions below its boundary.
 await page.addStyleTag({content:'.collection-panel{max-height:155px!important;overflow:auto!important}'});
 const deleteAction=page.getByRole('button',{name:'Delete workspace…',exact:true});
 await expect(deleteAction).toBeVisible();
 await expect.poll(()=>deleteAction.evaluate(node=>{const r=node.getBoundingClientRect();return node.contains(document.elementFromPoint(r.x+r.width/2,r.y+r.height/2));}),{timeout:2000}).toBe(true);
 // A repository whose source copy is gone is offered a repair, next to deleting.
 let repairable=true,reclonable=false;const repairs=[];
 const previewRepairs=async route=>{const response=await route.fetch();const json=await response.json();json.artifactCount=2;if(repairable)json.repairs=[{repository:'api',source:'api',fromBase:false,reason:'api: its source copy is gone; api has its branch beta. Repairing makes the checkout a worktree of it again and keeps every file in it.'}];else if(reclonable)json.repairs=[{repository:'api',source:'api',reclone:true,reason:'api: no copy of api is left (its folder is gone). Repairing clones it again from https://github.com/acme/api and re-attaches every workspace that uses it, keeping every file in their checkouts.'}];await route.fulfill({response,json});};
 await page.route('**/PreviewWorkspaceDeletion',previewRepairs);
 await page.route('**/RepairWorkspaceMember',route=>{repairs.push(route.request().postDataJSON());repairable=false;return route.fulfill({json:{collection:{}}});});
 await page.getByRole('button',{name:'Delete workspace…',exact:true}).click();
 const dialog=page.getByRole('dialog',{name:'Delete workspace',exact:true});await expect(dialog).toBeVisible();await expect(dialog).toContainText('Beta release');await expect(dialog.getByRole('heading')).toHaveText('Delete workspace?');await expect(dialog.getByRole('button',{name:'Cancel',exact:true})).toBeFocused();await reviewShot(page, {path:'/tmp/lazybox-workspace-delete-dirty.png'});await page.getByRole('button',{name:'Cancel workspace deletion'}).click();await expect(dialog).toHaveCount(0);assert.equal(fixture.mutations.length,0);
 await actions.click();await page.getByRole('button',{name:'Delete workspace…',exact:true}).click();await expect(dialog).toBeVisible();await expect(dialog.getByRole('button',{name:'Delete workspace',exact:true})).toBeDisabled();
 await expect(dialog.getByText('Repair instead of deleting',{exact:true})).toBeVisible();
 await dialog.getByRole('button',{name:'Repair api',exact:true}).click();
 await expect.poll(()=>repairs.length).toBe(1);assert.equal(repairs[0].repository,'api');assert.equal(!!repairs[0].fromBase,false);
 // Checked again once repaired: nothing is left to repair.
 await expect(dialog.getByText('Repair instead of deleting',{exact:true})).toHaveCount(0);
 // previewRepairs stays: with nothing left to repair it passes the Runner's preview through.
 await page.unroute('**/RepairWorkspaceMember');
 // Repair re-clones: no copy of the repository is left, so it is cloned again and every workspace using it re-attached; an unpushed branch waits for consent to start again at the base.
 reclonable=true;const revivals=[];
 await page.route('**/ReviveWorkspaceRepository',route=>{const body=route.request().postDataJSON();revivals.push(body);if(body.fromBase)reclonable=false;return route.fulfill({json:{repository:'api',path:'/repos/api/source.git',source:'https://github.com/acme/api',cloned:!body.fromBase,members:[{collectionId:'alpha',workspace:'Alpha feature',repository:'api',branch:'alpha',changes:2},{collectionId:'beta',workspace:'Beta release',repository:'api',branch:'beta',fromBase:true,changes:3,...(body.fromBase?{}:{skipped:'api: its branch beta was never pushed.'})}]}});});
 await page.getByRole('button',{name:'Cancel workspace deletion'}).click();await expect(dialog).toHaveCount(0);
 await actions.click();await page.getByRole('button',{name:'Delete workspace…',exact:true}).click();await expect(dialog).toBeVisible();
 await dialog.getByRole('button',{name:'Clone api again',exact:true}).click();
 await expect.poll(()=>revivals.length).toBe(1);assert.equal(revivals[0].repository,'api');assert.equal(!!revivals[0].fromBase,false);
 await expect(dialog).toContainText('Alpha feature: alpha restored from GitHub, 2 uncommitted changes kept.');
 await expect(dialog).toContainText('Beta release: not re-attached. api: its branch beta was never pushed.');
 await dialog.getByRole('button',{name:'Start the unpushed branch again at the base',exact:true}).click();
 await expect.poll(()=>revivals.length).toBe(2);assert.equal(revivals[1].fromBase,true);
 await expect(dialog).toContainText("Beta release: beta was never pushed; recreated at the workspace's base with 3 uncommitted changes.");
 await expect(dialog.getByRole('button',{name:'Clone api again',exact:true})).toHaveCount(0);
 await page.unroute('**/ReviveWorkspaceRepository');
 await page.getByRole('button',{name:'Cancel workspace deletion'}).click();await expect(dialog).toHaveCount(0);
 // With only a running session and optional artifacts the shortcut must still be reachable.
 const sessionOnly=route=>route.fulfill({json:{
   supportsKeepArtifacts:true,artifactCount:2,activeSessionIds:['beta-session'],dirtyRepositories:[],filesOutsideRepositories:false,
 }});
 await page.route('**/PreviewWorkspaceDeletion',sessionOnly);
 await actions.click();await deleteAction.click();
 const single=dialog.getByRole('button',{name:'Check all',exact:true});
 const deleteButton=dialog.getByRole('button',{name:'Delete workspace',exact:true});
 await expect(dialog.getByRole('checkbox')).toHaveCount(2);
 await expect(dialog.getByLabel(/Discard these workspace/)).toHaveCount(0);
 await expect(single).toBeVisible({timeout:3000});
 await expect(deleteButton).toBeDisabled();
 await reviewShot(dialog,{path:'.cache/delete-one-session.png'});
 await single.click();
 await expect(dialog.getByLabel(/Stop 1 active session/)).toBeChecked();
 await expect(dialog.getByLabel(/Permanently delete workspace artifacts/)).not.toBeChecked();
 await expect(deleteButton).toBeFocused();
 await expect(single).toHaveCount(0);
 assert.equal(fixture.mutations.filter(m=>m.method==='ScheduleDeletion').length,0);
 await dialog.getByLabel(/Stop 1 active session/).uncheck();
 await expect(single).toBeVisible();
 await dialog.getByRole('button',{name:'Cancel',exact:true}).click();
 await page.unroute('**/PreviewWorkspaceDeletion',sessionOnly);
 await actions.click();await deleteAction.click();
 const removeArtifacts=dialog.getByRole('checkbox',{name:'Permanently delete workspace artifacts and all their versions'});
 await expect(dialog).toContainText('2 artifacts in this workspace.');
 await expect(removeArtifacts).not.toBeChecked();
 await removeArtifacts.check();
 await expect(dialog).toContainText('Artifacts will be removed');
 await expect(dialog).toContainText('running session');await expect(dialog.locator('.confirm-warning[data-tone=danger]')).toContainText('Workspace contents will be discarded');await expect(dialog.getByRole('textbox')).toHaveCount(0);
 const stopSessions=dialog.getByLabel(/Stop .* active session/),discardFiles=dialog.getByLabel('Discard these workspace files permanently');
 // Check all covers the two consents deleting needs (stop, discard): there while one is unticked, back when one is unticked again.
 const checkAll=dialog.getByRole('button',{name:'Check all',exact:true});
 await expect(checkAll).toBeVisible();
 await stopSessions.check();await discardFiles.check();await expect(checkAll).toHaveCount(0);
 await discardFiles.uncheck();await expect(checkAll).toBeVisible();await discardFiles.check();await expect(checkAll).toHaveCount(0);
 await page.route('**/ScheduleDeletion',route=>{
   assert.equal(!!route.request().postDataJSON().workspace.keepArtifacts,false);
   return route.fulfill({status:400,json:{code:'failed_precondition',message:'Member is not the expected worktree root'}});
 },{times:1});
 const confirmDelete=dialog.getByRole('button',{name:'Delete workspace',exact:true});
 await confirmDelete.click();
 await expect(dialog.getByRole('alert')).toContainText('Member is not the expected worktree root');
 await expect(confirmDelete).toBeEnabled();
 assert.equal(fixture.mutations.filter(m=>m.method==='ScheduleDeletion').length,0);
 // Each option can still be changed independently.
 await removeArtifacts.uncheck();await expect(dialog).toContainText('Keep artifacts and their version history');await expect(checkAll).toHaveCount(0);
 // Check all, by keyboard, ticks only required consents and hands the focus to Delete; Check all itself never deletes.
 await stopSessions.uncheck();await discardFiles.uncheck();await expect(confirmDelete).toBeDisabled();
 await checkAll.focus();await page.keyboard.down('Enter');
 await expect(stopSessions).toBeChecked();await expect(discardFiles).toBeChecked();await expect(removeArtifacts).not.toBeChecked();
 await expect(checkAll).toHaveCount(0);await expect(confirmDelete).toBeFocused();
 // Enter still held: its auto-repeat reaches Delete and must not confirm (confirming shows Deleting… in the same event).
 await page.keyboard.down('Enter');
 assert.equal(await dialog.count(),1,'a repeated Enter does not confirm (the dialog closed)');
 assert.equal(await dialog.locator('footer button.danger').textContent(),'Delete workspace','a repeated Enter does not confirm (it shows Deleting…)');
 await page.keyboard.up('Enter');
 await expect(dialog).toBeVisible();await expect(confirmDelete).toBeFocused();
 assert.equal(fixture.mutations.filter(m=>m.method==='ScheduleDeletion').length,0);
 await page.clock.install();
 await page.keyboard.press('Enter');await expect(dialog).toHaveCount(0);await expect(page.getByRole('navigation',{name:'Workspaces',exact:true})).not.toContainText('Beta release');await expect(page.locator('.workspace-row button[aria-current=page]')).toContainText('Alpha feature');
 assert.equal(fixture.mutations.filter(m=>m.method==='ScheduleDeletion').length,1);
 const scheduled=fixture.mutations.find(m=>m.method==='ScheduleDeletion').body.workspace;
 assert.equal(scheduled.keepArtifacts,true);assert.equal(scheduled.stopSessions,true);assert.equal(scheduled.discardChanges,true);
 const undoNotice=page.getByText('Workspace moved to Recently deleted',{exact:true});
 await expect(undoNotice).toBeVisible();
  await expect(page.getByText('Undo here or from Recently deleted within one minute.')).toBeVisible();
 // The editor owns Undo even while a deletion notification is visible.
 const draft=page.getByRole('textbox',{name:'Message',exact:true});
 await draft.focus();
 await page.keyboard.press('Meta+z');
 assert.equal(fixture.mutations.filter(m=>m.method==='UndoDeletion').length,0);
 await expect(undoNotice).toBeVisible();
 await page.clock.fastForward(4_000);
 await expect(undoNotice).toBeVisible();
 await page.clock.fastForward(1_001);
 await expect(undoNotice).toHaveCount(0);
 // Recently deleted survives a reload and Undo restores the actual workspace.
 await page.reload();
 const trash = page.locator('.recently-deleted');
 await expect(trash).toBeVisible();
 assert.ok(await trash.evaluate(node => node === node.parentElement.lastElementChild && node.parentElement === node.closest('.collection-panel').lastElementChild && !node.closest('nav')), 'Recently deleted is a separate section at the end of the sidebar');
 await trash.getByText('Recently deleted (1)').click();
 await expect(trash.getByRole('listitem')).toContainText('Beta release');
 await expect(trash.getByRole('listitem')).toContainText('Workspace · api · web');
 for (const label of await trash.locator('.deleted-item > *').all()) {
  await expect(label).toHaveCSS('white-space','nowrap');
  await expect(label).toHaveCSS('text-overflow','ellipsis');
  assert.equal(await label.evaluate(node => node.title || node.dataset.tooltipTitle),await label.innerText());
 }
 await trash.getByRole('button',{name:'Undo deletion of Beta release'}).click();
 await expect(page.getByRole('navigation',{name:'Workspaces',exact:true})).toContainText('Beta release');
 await expect(trash).toHaveCount(0);
 assert.equal(fixture.mutations.filter(m=>m.method==='UndoDeletion').length,1);
 // Mission workspaces are absent from the sidebar but available in their own window.
 const mission=await browser.newPage();
 await collectPageErrors(mission,errors);
 await mission.route('**/ListCollections',async route=>{
   const response=await route.fetch(), data=await response.json();
   data.collections.find(c=>c.id==='beta').missionId='mission-1';
   await route.fulfill({response,json:data});
 });
 await mission.goto(`http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&workspaceWindow=1&collection=beta&session=beta-session#token=${fixture.token}`);
 await expect(mission.locator('.workspace-link').filter({hasText:'Alpha feature'})).toBeVisible();
 await expect(mission.locator('.workspace-link').filter({hasText:'Beta release'})).toHaveCount(0);
 await expect(mission.locator('.embedded-chat[data-session-id="beta-session"]')).toBeVisible();
 await mission.close();
 const fixed=await browser.newPage();
 await collectPageErrors(fixed,errors);
 await fixed.goto(`http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&workspaceWindow=1&collection=beta&session=beta-session#token=${fixture.token}`);
 const fixedChat=fixed.locator('.embedded-chat[data-session-id="beta-session"]');
 await expect(fixedChat).toBeVisible();
 await expect(fixed.locator('.workspace-link').filter({hasText:'Beta release'})).toBeVisible();
 await page.bringToFront();
 // Delete the workspace in front. Its chat must leave with it.
 await page.locator('.workspace-link').filter({hasText:'Beta release'}).click();
 await expect(page.locator('.embedded-chat[data-session-id^="beta"]:visible')).toHaveCount(1);
 await actions.click();
 await deleteAction.click();
 await checkAll.click();
 await confirmDelete.click();
 await expect(undoNotice).toBeVisible();
 await expect(page.locator('.embedded-chat[data-session-id^="beta"]')).toHaveCount(0);
 await expect(page.locator('.toast')).toContainText('⌘Z');
 await undoNotice.hover();
 await expect(fixedChat).toHaveCount(0);
 await page.keyboard.press('Meta+z');
 await expect(fixedChat).toBeVisible();
 await fixed.close();
 await expect(page.getByRole('navigation',{name:'Workspaces',exact:true})).toContainText('Beta release');
 await page.locator('.workspace-link').filter({hasText:'Alpha feature'}).click();
 // No artifacts and only ignored files. Consent still protects local configuration.
 await page.route('**/PreviewWorkspaceDeletion',route=>route.fulfill({json:{supportsKeepArtifacts:true,artifactCount:0,onlyIgnoredFiles:true,activeSessionIds:[],dirtyRepositories:['api'],discardReasons:['api: Git-ignored files.'],filesOutsideRepositories:false,blocked:''}}));
 await page.getByLabel('Actions for Alpha feature',{exact:true}).click();await page.getByRole('button',{name:'Delete workspace…',exact:true}).click();await expect(dialog).toBeVisible();
 await expect(dialog.locator('.confirm-warning[data-tone="info"]')).toContainText('api');
 await expect(dialog).toContainText('Git-ignored files');await expect(dialog).not.toContainText(/artifact/i);
 await expect(dialog.getByRole('checkbox')).toHaveCount(1);await expect(checkAll).toHaveCount(0);
 await expect(confirmDelete).toBeDisabled();await discardFiles.check();await expect(confirmDelete).toBeEnabled();
 await reviewShot(dialog,{path:'/tmp/lazybox-workspace-ignored.png'});
 await dialog.getByRole('button',{name:'Cancel',exact:true}).click();await expect(dialog).toHaveCount(0);
 // Mixed workspaces and older Runners must not paint ignored-only entries red.
 for(const mixed of [false,true]){
  const preview=mixed
   ? {artifactCount:0,dirtyRepositories:['api','web'],discardReasons:['api: Git-ignored files.','web: uncommitted or untracked files and Git-ignored files.']}
   : {dirtyRepositories:['api'],discardReasons:['api: Git-ignored files.']};
  await page.route('**/PreviewWorkspaceDeletion',route=>route.fulfill({json:{supportsKeepArtifacts:true,...preview}}));
  await page.getByLabel('Actions for Alpha feature',{exact:true}).click();
  await page.getByRole('button',{name:'Delete workspace…',exact:true}).click();
  const info=dialog.locator('.confirm-warning[data-tone=info]'),danger=dialog.locator('.confirm-warning[data-tone=danger]');
  await expect(info).toContainText('api');
  if(mixed){
   await expect(danger).toContainText('web: uncommitted or untracked files and Git-ignored files.');
   await expect(danger).not.toContainText('api');
  }else{
   await expect(info).toContainText('Git history');
   await expect(danger).toHaveCount(0);
  }
  await expect(confirmDelete).toBeDisabled();await discardFiles.check();await expect(confirmDelete).toBeEnabled();
  await dialog.getByRole('button',{name:'Cancel',exact:true}).click();await expect(dialog).toHaveCount(0);
 }
 // Still blocked once the ownership panel settles: Check all ticks both consents, Delete stays off, and the focus goes to Cancel.
 await page.route('**/PreviewWorkspaceDeletion',route=>route.fulfill({json:{supportsKeepArtifacts:true,activeSessionIds:['alpha-session'],dirtyRepositories:['api'],filesOutsideRepositories:false,blocked:'Previous process ownership is unconfirmed; reconcile the workspace before deleting it.'}}));
 await page.getByLabel('Actions for Alpha feature',{exact:true}).click();await page.getByRole('button',{name:'Delete workspace…',exact:true}).click();await expect(dialog).toBeVisible();
 await expect(dialog.getByRole('alert')).toContainText('reconcile the workspace');
 await dialog.getByRole('button',{name:'Check all',exact:true}).click();
 await expect(dialog.getByLabel(/Stop .* active session/)).toBeChecked();await expect(dialog.getByLabel('Discard these workspace files permanently')).toBeChecked();
 await expect(dialog.getByRole('button',{name:'Delete workspace',exact:true})).toBeDisabled();await expect(dialog.getByRole('button',{name:'Cancel',exact:true})).toBeFocused();
 await page.keyboard.press('Enter');await expect(dialog).toHaveCount(0);
 // A clean, idle workspace needs only the confirmation button, with no typing.
 await page.route('**/PreviewWorkspaceDeletion',route=>route.fulfill({json:{supportsKeepArtifacts:true,artifactCount:0,activeSessionIds:[],dirtyRepositories:[],filesOutsideRepositories:false,blocked:''}}));
 await page.getByLabel('Actions for Alpha feature',{exact:true}).click();await page.getByRole('button',{name:'Delete workspace…',exact:true}).click();await expect(dialog).toBeVisible();await expect(dialog.getByRole('textbox')).toHaveCount(0);await expect(dialog.getByRole('button',{name:'Delete workspace',exact:true})).toBeEnabled();await expect(dialog.getByRole('checkbox')).toHaveCount(0);await expect(dialog.locator('.confirm-warning')).toHaveCount(0);await reviewShot(page, {path:'/tmp/lazybox-workspace-delete-clean.png'});await dialog.getByRole('button',{name:'Cancel',exact:true}).click();await expect(dialog).toHaveCount(0);assert.equal(fixture.mutations.filter(m=>m.method==='ScheduleDeletion').length,2);
// Right-click, keyboard dismissal, outside click, and narrow viewport placement.
const alpha=rows.first();
// A right-click opens the row's actions (the ⋯ menu's list) at the pointer, as a Lazybox menu.
await alpha.click({button:'right'});
const contextMenu=page.locator('.context-menu[data-depth="0"]'),contextDelete=contextMenu.getByRole('menuitem',{name:'Delete workspace…',exact:true});
await expect(contextMenu).toBeVisible();await expect(alpha.locator('.action-popover')).not.toBeVisible();
await page.keyboard.press('End');await expect(contextDelete).toBeFocused();
await page.keyboard.press('Escape');await expect(contextMenu).toHaveCount(0);
await alpha.locator('summary').click();await page.locator('.explorer-heading').first().click();
await expect(alpha.locator('.action-popover')).not.toBeVisible();
for(const viewport of [{width:900,height:420},{width:390,height:640}]){
 await page.setViewportSize(viewport);if(viewport.width<761)await page.getByRole('button',{name:'Open workspace navigator'}).click();const visibleAlpha=viewport.width<761?page.getByRole('dialog',{name:'Workspace navigator'}).locator('.workspace-row').first():alpha;await visibleAlpha.locator('summary').click();
 await expect(deleteAction).toBeVisible();
 const box=await visibleAlpha.locator('.action-popover').boundingBox();
 assert.ok(box.x>=0&&box.y>=0&&box.x+box.width<=viewport.width&&box.y+box.height<=viewport.height,'menu stays inside viewport');
 await expect.poll(()=>deleteAction.evaluate(node=>{const r=node.getBoundingClientRect();return node.contains(document.elementFromPoint(r.x+r.width/2,r.y+r.height/2));})).toBe(true);
 const contextRects=await page.locator('.workspace-context').evaluate(node=>[...node.children].map(child=>{const r=child.getBoundingClientRect();return {x:r.x,y:r.y,right:r.right,bottom:r.bottom,width:r.width,height:r.height};}));
 for(let i=0;i<contextRects.length;i++)for(let j=i+1;j<contextRects.length;j++){
  const a=contextRects[i],b=contextRects[j];if(!a.width||!a.height||!b.width||!b.height)continue;
  assert.ok(a.right<=b.x||b.right<=a.x||a.bottom<=b.y||b.bottom<=a.y,'workspace toolbar items do not overlap');
 }
 await reviewShot(page, {path:`/tmp/lazybox-workspace-menu-${viewport.width}.png`});
 await page.keyboard.press('Escape');if(viewport.width<761)await page.getByRole('button',{name:'Close workspace navigator'}).click();
}
 await page.setViewportSize({width:1250,height:900});
 await page.getByLabel('Actions for Alpha feature',{exact:true}).click();
 await page.getByRole('button',{name:'Manage repositories…'}).click();
 const repositories=page.getByRole('dialog',{name:'Repositories in Alpha feature'});
 const removeApi=repositories.getByRole('button',{name:'Remove api from Alpha feature'});
 await removeApi.click();
 await expect(repositories.getByRole('button',{name:'Cancel',exact:true})).toBeFocused();
 await repositories.getByRole('button',{name:'Cancel',exact:true}).click();
 assert.equal(fixture.mutations.filter(m=>m.method==='RemoveCollectionRepository').length,0);
 await page.route('**/RemoveCollectionRepository',route=>route.fulfill({status:400,json:{code:'failed_precondition',message:'worktree contains changed files'}}),{times:1});
 await removeApi.click();
 await repositories.getByRole('button',{name:'Remove repository',exact:true}).click();
 await expect(repositories.getByRole('alert')).toHaveText('worktree contains changed files');
 await expect(removeApi).toBeVisible();
 const activeSessionMessage='Open "API review" in this workspace and choose End session, then retry repository removal';
 await page.route('**/RemoveCollectionRepository',route=>route.fulfill({status:400,json:{code:'failed_precondition',message:activeSessionMessage}}),{times:1});
 await repositories.getByRole('button',{name:'Remove repository',exact:true}).click();
 await expect(repositories.getByRole('alert')).toHaveText(activeSessionMessage);
 await expect(removeApi).toBeVisible();
 await repositories.getByRole('button',{name:'Remove repository',exact:true}).click();
 await expect(removeApi).toHaveCount(0);
 await expect(repositories.getByRole('button',{name:'Remove web from Alpha feature'})).toBeVisible();
 assert.deepEqual(fixture.mutations.filter(m=>m.method==='RemoveCollectionRepository').map(m=>m.body),[{collectionId:'alpha',memberName:'api'}]);
 await repositories.getByRole('button',{name:'Close workspace repositories'}).click();
 await page.getByLabel('Actions for Alpha feature',{exact:true}).click();
 await page.getByRole('button',{name:'Archive workspace…',exact:true}).click();
 const archive=page.getByRole('dialog',{name:'Archive workspace?'});
 const active=fixture.sessions.filter(s=>s.collectionId==='alpha'&&!s.closed).map(s=>s.id);
 assert.ok(active.length);
 const finish=archive.getByRole('button',{name:/End .* and archive/});
 await expect(finish).toBeEnabled();
 await expect(archive.getByRole('button',{name:'Cancel',exact:true})).toBeFocused();
 // A new session after the preview must be shown before it can be stopped.
 fixture.sessions.push({...fixture.sessions.find(s=>s.id===active[0]),id:'late-session',title:'Started during confirmation'});
 await finish.click();
 await expect(archive.getByRole('alert')).toContainText('sessions changed');
 assert.ok(!fixture.sessions.some(s=>active.includes(s.id)&&s.closed));
 active.push('late-session');
 await expect(archive.getByRole('button',{name:`End ${active.length} sessions and archive`})).toBeEnabled();
 await finish.click();
 await expect.poll(()=>fixture.mutations.filter(m=>m.method==='ArchiveCollection').map(m=>m.body.collectionId)).toEqual(['alpha']);
assert.deepEqual(fixture.mutations.find(m=>m.method==='ArchiveCollection').body.endSessionIds,active);
 assert.ok(fixture.sessions.filter(s=>active.includes(s.id)).every(s=>s.closed));
 assert.ok(fixture.sessions.some(s=>s.collectionId==='beta'&&!s.closed));
await drainPageErrors(errors);assert.deepEqual(errors,[],'no page errors');console.log('PASS: reachable top-layer actions in clipped/narrow panels; right-click, keyboard and outside dismissal; no toolbar overlap; focused cancel, dirty/running guards, Check all ticking the required consents (not the artifacts choice) and focusing Delete (Cancel while blocked), a held Enter not confirming, scoped workspace deletion and repository removal. Fixture only.');
}finally{await browser?.close();await server.close();await fixture.close();}
