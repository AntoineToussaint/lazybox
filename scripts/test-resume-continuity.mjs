import {testViteCache} from './fixtures/vite-cache.mjs';
import {createServer} from './fixtures/vite-cache.mjs';import react from '@vitejs/plugin-react';import {webkit,expect} from './fixtures/playwright.mjs';import {fileURLToPath} from 'node:url';import assert from 'node:assert/strict';import {startRunnerFixture} from './fixtures/runner-ui.mjs';
import { collectPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';
const f=await startRunnerFixture();Object.assign(f.sessions[0],{closed:true,historical:true,status:'stopped',title:'Saved work',providerReference:'native',conversationId:'alpha-session'});
const old=f.openEvents('alpha-session');old.push({type:'operation_accepted',text:'Original question'});old.push({type:'message_delta',text:'KEEP THIS ANSWER'});const next=f.openEvents('alpha-session-continued');for(const e of old.events)next.push(e.event);next.push({type:'session_opened'});next.push({type:'operation_accepted',text:'New question'});next.push({type:'message_delta',text:'NEW ANSWER'});
const server=await createServer({...testViteCache(import.meta.url),configFile:false,root:process.env.TEST_SOURCE?process.env.TEST_SOURCE+'/apps/web':fileURLToPath(new URL('../apps/web',import.meta.url)),plugins:[react()],server:{host:'127.0.0.1',port:0,proxy:{'/lazybox.bench.v1.RunnerService/':{target:f.url}}}});let browser;
try{await server.listen();browser=await webkit.launch();
{
const failed = {...f.sessions[0], id:'startup', conversationId:'startup', status:'failed', fault:'provider startup failed'};
f.sessions.push(failed);
const history = f.openEvents(failed.id);
for (const e of old.events) history.push(e.event);
const recovery = await browser.newPage();
const recoveryErrors = await collectPageErrors(recovery);
await recovery.route('**/ResumeSession', route => route.fulfill({status:400,json:{code:'failed_precondition',message:'Sign in again to use this account'}}), {times:1});
const recoveryUrl = `http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&collection=alpha&session=startup#token=${f.token}`;
await recovery.goto(recoveryUrl);
await expect(recovery.locator('.messages:visible')).toContainText('KEEP THIS ANSWER');
const retry = recovery.getByRole('button',{name:'Retry connection'});
await expect(retry).toBeVisible();
await recovery.getByText('Show details',{exact:true}).click();
await expect(recovery.locator('.startup-recovery details')).toContainText('Nothing is sent');
await retry.click();
await expect(recovery.getByText('Sign in again to use this account',{exact:true})).toBeVisible();
await recovery.getByRole('button',{name:'Recover as draft'}).click();
await expect(recovery.getByRole('textbox',{name:'Message',exact:true})).toHaveValue(/Original question[\s\S]*KEEP THIS ANSWER/);
assert.equal(f.mutations.find(c=>c.method==='OpenSession').body.options.permission,'ask');
assert.equal(f.mutations.some(c=>c.method==='Apply'),false);

await recovery.close();
await drainPageErrors(recoveryErrors);
assert.deepEqual(recoveryErrors,[]);
const continued = f.openEvents('startup-continued');
for (const e of history.events) continued.push(e.event);
continued.push({type:'session_opened'});
failed.resumeBlocked = 'Resolve the ownership check first';
const saved = await browser.newPage();
const savedErrors = await collectPageErrors(saved);
const nativeRetry = saved.getByRole('button',{name:'Retry connection'});
await saved.goto(recoveryUrl);
await expect(saved.getByText(failed.resumeBlocked)).toBeVisible();
await expect(saved.getByRole('button',{name:'Recover as draft'})).toHaveCount(0);
await expect(nativeRetry).toHaveCount(0);
failed.resumeBlocked = '';
failed.providerReference = '';
await saved.reload();
await expect(saved.getByRole('button',{name:'Recover as draft'})).toBeVisible();
await expect(nativeRetry).toHaveCount(0);
failed.providerReference = 'native';
await saved.reload();
await nativeRetry.click();
await expect(saved.locator('.startup-recovery')).toHaveCount(0);
await expect(saved.locator('.messages:visible')).toContainText('KEEP THIS ANSWER');
assert.equal(f.mutations.filter(c=>c.method==='ResumeSession' && c.body.sessionId==='startup').length,1);
assert.equal(f.mutations.some(c=>c.method==='Apply'),false);
await drainPageErrors(savedErrors);
assert.deepEqual(savedErrors,[]);
await saved.close();
}
const page=await browser.newPage({viewport:{width:1200,height:850}});const errors=await collectPageErrors(page);await page.route('**/WatchEvents',async route=>{if(route.request().postData()?.includes('continued'))await new Promise(resolve=>setTimeout(resolve,800));await route.continue();});await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&collection=alpha&session=alpha-session#token=${f.token}`);await expect(page.locator('.messages:visible')).toContainText('KEEP THIS ANSWER');await page.locator('.messages:visible').evaluate(node=>{window.keptPane=node;window.keptAnswer=node.querySelectorAll('article')[1];window.removed=false;window.observer=new MutationObserver(()=>{if(!window.keptPane.isConnected||!window.keptAnswer.isConnected)window.removed=true;});window.observer.observe(document.body,{childList:true,subtree:true});});
f.availability.states['codex-default'] = { state: 'sign_in', detail: 'Sign in again' };
// A changed account cannot resume the native thread. Recovery needs explicit consent.
await page.route('**/ResumeSession', route => route.fulfill({ status: 400, json: {
  code: 'failed_precondition', message: 'saved account configuration changed; reconcile before resuming',
} }), { times: 1 });
await page.getByRole('button', { name: 'Resume conversation' }).click();
await expect(page.getByText(/original account settings have changed/i)).toBeVisible({timeout:3000});
await page.getByRole('button', { name: 'Continue with context…' }).click();
const recovery = page.getByRole('dialog', { name: 'Continue with context' });
await expect(recovery.getByRole('radio', { name: /Saved Codex/ })).toBeEnabled();
await expect(recovery.getByRole('radio', { name: /Sign in again/ })).toBeDisabled();
await expect(recovery.locator('input[type=radio]')).toHaveCount(f.profiles.length);
assert.ok(!f.mutations.some(m => m.method === 'ContinueElsewhere'));
await recovery.getByRole('button', { name: 'Cancel' }).click();
await page.getByRole('textbox',{name:'Message',exact:true}).fill('New question');assert.equal(await page.evaluate(()=>window.removed),false);await page.getByRole('button',{name:'Send message',exact:true}).click();await expect(page.locator('.messages:visible')).toContainText('NEW ANSWER');assert.equal(await page.evaluate(()=>window.removed),false,'Resuming must not detach the transcript or existing answer');await expect(page.locator('.messages:visible')).toContainText('KEEP THIS ANSWER');assert.equal(f.calls.filter(c=>c.method==='WatchEvents'&&c.body.sessionId.endsWith('continued'))[0].body.after,'2');// Exercise a fresh handoff from another interrupted conversation.
const saved = f.sessions.find(s => s.id === 'alpha-session-continued');
Object.assign(saved, { closed: true, historical: true, status: 'interrupted' });
await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&collection=alpha&session=${saved.id}#token=${f.token}`);
await expect(page.locator('.messages:visible')).toContainText('NEW ANSWER');
await page.getByRole('button', { name: 'Continue with context…' }).click();
await recovery.getByRole('radio', { name: /Saved Codex/ }).check();
await recovery.getByRole('button', { name: 'Continue in Codex' }).click();
await expect(recovery).toBeHidden();
const handoff = f.mutations.find(m => m.method === 'ContinueElsewhere').body;
assert.equal(handoff.profileId, 'codex-saved');
assert.equal(handoff.sourceSessionId, saved.id);
assert.match(handoff.brief, /KEEP THIS ANSWER/);
await drainPageErrors(errors);assert.deepEqual(errors,[],'no page errors');console.log('PASS resume retains transcript DOM and continues from predecessor cursor without replaying history.');
}finally{await browser?.close();await server.close();await f.close();}
