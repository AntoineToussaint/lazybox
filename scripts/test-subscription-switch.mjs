import { collectPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';
// Fixture only: a subscription limit, as the person meets it. An automatic
// switch is one quiet line; without one, one card offers to switch to the best
// other subscription, or to wait for the reset; a message sent meanwhile goes
// once; ⋯ → Switch subscription… works any time. Switching by itself is an
// extension's account policy (EXTENSIONS.md): by default the person chooses,
// and only with Subscription Management on do "Always switch automatically" and
// the dialog's switch appear.
import {testViteCache} from './fixtures/vite-cache.mjs';
import {createServer} from './fixtures/vite-cache.mjs';import react from '@vitejs/plugin-react';import {webkit,expect} from './fixtures/playwright.mjs';import {fileURLToPath} from 'node:url';import {mkdir} from 'node:fs/promises';import assert from 'node:assert/strict';import {startRunnerFixture} from './fixtures/runner-ui.mjs';
import { reviewShot } from './fixtures/review-shot.mjs';
const f=await startRunnerFixture();
const now=Date.now(),reset=Math.floor(now/1000)+3*3600;
const clock=seconds=>new Date(seconds*1000).toLocaleTimeString('en-US',{hour:'numeric',minute:'2-digit'});
const backLabel=new RegExp(`(tomorrow )?at ${clock(reset).replace(/\s/g,'\\s')}`);
const saved=(id,label,availability)=>({id,label,provider:'claude',isolation:'environment',managed:true,availability});
// Codex subscriptions too: a Claude conversation's lists never offer them (it cannot switch across providers).
f.profiles.push({...saved('codex-work','Codex at work',{state:'available'}),provider:'codex'});
f.profiles.push(saved('work-1','Work subscription 1',{state:'available',windows:[{name:'five_hour',usedPercent:37,durationMinutes:'300'}]}),saved('work-2','Work subscription 2',{state:'exhausted',resetAt:String(reset)}),saved('work-3','Work subscription 3',{state:'available'}));
const data=value=>Buffer.from(JSON.stringify(value)).toString('base64');
const limitEvent=resetAt=>({type:'failure',status:'exhausted',text:'rate_limit',account:{state:'exhausted',resetAt:String(resetAt)}});

// Alpha switched by itself when Work subscription 2 hit its limit.
Object.assign(f.sessions[0],{title:'Fix the flaky login test',provider:'claude',profileId:'work-1',status:'done',busy:false,rotationProfileIds:['work-2','work-3'],agents:[{id:'root',status:'done',lastTurnStatus:'completed'}]});
const alpha=f.openEvents('alpha-session');
for(const event of [{type:'operation_accepted',text:'The login test is flaky, can you find out why?'},{type:'message_delta',text:'Looking at the test first.'},limitEvent(reset),{type:'capacity_observation',status:'exhausted',account:{state:'exhausted',resetAt:String(reset)}},{type:'profile_switching',status:'exhausted'},{type:'profile_changed',text:'work-1',status:'checkpoint_handoff',providerDataJson:data({from:'work-2',fromState:'exhausted',resetAt:reset,requested:false})},{type:'message_delta',text:'Picking up where I stopped: the test races the session cookie.'},{type:'turn_ended',status:'completed'}])alpha.push(event);

// Beta started before automatic switching existed and stopped at the limit.
Object.assign(f.sessions[1],{title:'Ship the release notes',provider:'claude',profileId:'work-2',status:'failed',fault:'exhausted',busy:false,rotationProfileIds:[],account:{state:'exhausted',resetAt:String(reset)},agents:[{id:'root',status:'failed',lastTurnStatus:'failed'}]});
const beta=f.openEvents('beta-session');
for(const event of [{type:'operation_accepted',text:'Write the release notes for 0.1.21'},{type:'message_delta',text:'Collecting the merged pull requests.'},limitEvent(reset),{type:'turn_ended',status:'failed'}])beta.push(event);

// Delta stops at a limit after Subscription Management is turned on.
f.collections.push({id:'delta',name:'Delta notes',workId:'delta',root:'/fixture/collections/delta',state:'ready',ownerExecutionId:'delta-session',members:[{spec:{name:'api',repositoryId:'backend',baseRef:'main',branch:'lazybox/delta/api'},path:'/fixture/collections/delta/api',baseCommit:'c'.repeat(40),ready:true}]});
f.sessions.push({id:'delta-session',collectionId:'delta',workId:'delta',title:'Draft the notes',provider:'claude',profileId:'work-2',gatewayId:'direct',workingDirectory:'/fixture/collections/delta',capabilities:{files:true,images:true,resume:true,livePermission:true},permission:'ask',pending:[],status:'failed',fault:'exhausted',rotationProfileIds:[],account:{state:'exhausted',resetAt:String(reset)},agents:[{id:'root',status:'failed',lastTurnStatus:'failed'}]});
const delta=f.openEvents('delta-session');
for(const event of [{type:'operation_accepted',text:'Draft the notes'},{type:'turn_started'},{type:'message_delta',text:'I found the deployment checklist in docs/runbook.md.'},{type:'turn_ended',status:'completed'},{type:'operation_accepted',text:'Include the rollback procedure.'},limitEvent(reset),{type:'turn_ended',status:'failed'}])delta.push(event);

// Gamma waits for a reset a few seconds away.
const soon=Math.floor(Date.now()/1000)+6;
f.collections.push({id:'gamma',name:'Gamma docs',workId:'gamma',root:'/fixture/collections/gamma',state:'ready',ownerExecutionId:'gamma-session',members:[{spec:{name:'api',repositoryId:'backend',baseRef:'main',branch:'lazybox/gamma/api'},path:'/fixture/collections/gamma/api',baseCommit:'c'.repeat(40),ready:true}]});
f.sessions.push({id:'gamma-session',collectionId:'gamma',workId:'gamma',title:'Tidy the docs',provider:'claude',profileId:'work-2',gatewayId:'direct',workingDirectory:'/fixture/collections/gamma',capabilities:{files:true,images:true,resume:true,livePermission:true},permission:'ask',pending:[],status:'failed',fault:'exhausted',rotationProfileIds:[],account:{state:'exhausted',resetAt:String(soon)},agents:[{id:'root',status:'failed',lastTurnStatus:'failed'}]});
const gamma=f.openEvents('gamma-session');
for(const event of [{type:'operation_accepted',text:'Tidy the docs folder'},limitEvent(soon),{type:'turn_ended',status:'failed'}])gamma.push(event);

// Epsilon runs two sub-agents: a switch would stop them, so the person chooses first.
f.collections.push({id:'epsilon',name:'Epsilon parser',workId:'epsilon',root:'/fixture/collections/epsilon',state:'ready',ownerExecutionId:'epsilon-session',members:[{spec:{name:'api',repositoryId:'backend',baseRef:'main',branch:'lazybox/epsilon/api'},path:'/fixture/collections/epsilon/api',baseCommit:'c'.repeat(40),ready:true}]});
f.sessions.push({id:'epsilon-session',collectionId:'epsilon',workId:'epsilon',title:'Rewrite the parser',provider:'claude',profileId:'work-1',gatewayId:'direct',workingDirectory:'/fixture/collections/epsilon',capabilities:{files:true,images:true,resume:true,livePermission:true,subagents:true},permission:'ask',pending:[],status:'running',busy:false,rotationProfileIds:[],agents:[{id:'root',status:'done',lastTurnStatus:'completed'},{id:'attempt-0:claude-tool:t1',parentId:'root',name:'Port the lexer',kind:'local_agent',status:'running'},{id:'attempt-0:claude-tool:t2',parentId:'root',name:'Update the grammar docs',kind:'local_agent',status:'running'}]});
f.openEvents('epsilon-session').push({type:'operation_accepted',text:'Rewrite the parser'});

const server=await createServer({...testViteCache(import.meta.url),configFile:false,logLevel:'error',root:fileURLToPath(new URL('../apps/web',import.meta.url)),plugins:[react()],server:{host:'127.0.0.1',port:0,proxy:{'/lazybox.bench.v1.RunnerService/':{target:f.url}}}});let browser;
const raw=chat=>Promise.all([expect(chat).not.toContainText(/exhausted|rate_limit|provider failure|provider_error/i),expect(chat.locator('.account-notice')).toHaveCount(0)]);
try{
 await server.listen();await mkdir('.cache',{recursive:true});browser=await webkit.launch();
 const context=await browser.newContext({viewport:{width:1440,height:900},locale:'en-US'});
 const page=await context.newPage();page.setDefaultTimeout(15000);
 const errors=await collectPageErrors(page);
 const base=`http://127.0.0.1:${server.httpServer.address().port}`;

 // A fresh provider report overrides cached usage everywhere, including the shortcut.
 {
   const original = structuredClone(f.profiles);
   const states = {...f.availability.states};
   for (const p of f.profiles) {
     if (p.provider === 'claude') p.availability = {state:'exhausted', resetAt:String(reset)};
     if (p.provider === 'codex') f.availability.states[p.id] = {state:'sign_in',detail:'Sign in again'};
   }
   f.availability.states['codex-work'] = {state:'limited',resetAt:String(reset)};
   const check = await browser.newPage({viewport:{width:390,height:844}});
   await collectPageErrors(check,errors);
   await check.goto(base+'/?view=workspace&collection=beta&session=beta-session#token='+f.token);
   const card = check.locator('.embedded-chat:visible').first().locator('.limit-card');
   const quick = card.getByRole('button',{name:'Continue in a new Codex conversation'});
   await card.getByRole('button',{name:'Show all subscriptions'}).click();
   const status = check.getByRole('dialog',{name:'All subscriptions'});
   await expect(status.getByText('Sign in again').first()).toBeVisible();
   await expect(status.getByRole('button',{name:/New Codex conversation/})).toHaveCount(0);
   await status.getByRole('button',{name:'Close'}).last().click();
   await expect(quick).toHaveCount(0);
   f.availability.states['codex-saved'] = {state:'available'};
   await check.reload();
   await expect(card).toContainText('Saved Codex');
   await check.route('**/ContinueElsewhere',r=>r.fulfill({status:400,json:{code:'failed_precondition',message:'Fixture stop'}}));
   // A sign-out after render must never redirect the brief or send it anyway.
   f.availability.states['codex-saved'] = {state:'sign_in',detail:'Sign in again'};
   await quick.click();
   await expect(check.getByText(/Choose another account. Nothing was sent/)).toBeVisible();
   await expect(quick).toHaveCount(0);
   f.availability.states['codex-saved'] = {state:'available'};
   await check.reload();
   const request = check.waitForRequest(r=>r.url().endsWith('/ContinueElsewhere'));
   await quick.click();
   assert.equal((await request).postDataJSON().profileId,'codex-saved');
   await check.close();
   f.profiles.splice(0,f.profiles.length,...original);
   for (const id of Object.keys(f.availability.states)) delete f.availability.states[id];
   Object.assign(f.availability.states, states);
 }

 // 1. Automatic: one quiet line says where the conversation went and when the old one resets.
 await page.goto(`${base}/?view=workspace&collection=alpha&session=alpha-session#token=${f.token}`);
 let chat=page.locator('.embedded-chat:visible').first();
 const line=chat.locator('.subscription-switched');
 await expect(line).toHaveCount(1);
 await expect(line).toHaveText(new RegExp(`^Switched to Work subscription 1 · Work subscription 2 is back ${backLabel.source}$`));
 await expect(chat).toContainText('Picking up where I stopped');
 await expect(chat.locator('.limit-card')).toHaveCount(0);
 await expect(chat.locator('.messages:visible .error')).toHaveCount(0);
 await raw(chat);
 await reviewShot(page, {path:'.cache/subscription-auto-switch.png'});
 // The header's subscription chip opens Switch subscription… (the same as /subscription).
 await chat.getByRole('button',{name:'Subscription Work subscription 1: switch subscription'}).click();
 await expect(page.getByRole('dialog',{name:'Switch subscription'})).toBeVisible();
 await page.keyboard.press('Escape');
 await expect(page.getByRole('dialog',{name:'Switch subscription'})).toHaveCount(0);

 // 4. ⋯ → Switch subscription… at any time. Without an account policy it switches only when asked, and says where switching by itself lives.
 await chat.locator('summary[aria-label="Session actions"]').click();
 await page.getByRole('button',{name:'Switch subscription…'}).click();
 let dialog=page.getByRole('dialog',{name:'Switch subscription'});
 await expect(dialog).toBeVisible();
 await expect(dialog.getByRole('radio',{name:/Work subscription 1/})).toBeDisabled();
 await expect(dialog.getByRole('radio',{name:/Work subscription 1/})).toHaveAccessibleName(/current/);
 // One provider, so no group header: the current one first, then available, then not known to be limited, then limited; by name within each.
 await expect(dialog.locator('.subscription-choice-name')).toHaveText(['Work subscription 1 · current','Work subscription 3','Claude CLI sign-in','Work subscription 2']);
 await expect(dialog.locator('.provider-group-heading')).toHaveCount(0);
 await expect(dialog).not.toContainText('Codex at work');
 // Arrow keys move through the choices.
 await dialog.getByRole('radio',{name:/Work subscription 3/}).focus();await page.keyboard.press('ArrowDown');
 await expect(dialog.getByRole('radio',{name:/Claude CLI sign-in/})).toBeChecked();
 await expect(dialog.locator('.subscription-choice').filter({hasText:'Work subscription 2'})).toContainText(/Limit reached · back (tomorrow )?at/); // a reset after midnight reads "tomorrow at"
 await expect(dialog.locator('.subscription-choice').filter({hasText:'Work subscription 3'})).toContainText('Available');
 await expect(dialog.getByRole('checkbox',{name:'Switch automatically when a subscription reaches its limit'})).toHaveCount(0);
 await expect(dialog).toContainText('Lazybox switches only when you ask. Switching by itself at a limit is an extension: Settings → Extensions.');
 await dialog.getByRole('radio',{name:/Work subscription 3/}).check();
 await reviewShot(page, {path:'.cache/subscription-switch-dialog.png'});
 await page.emulateMedia({colorScheme:'dark'});await page.waitForTimeout(400);await reviewShot(page, {path:'.cache/subscription-switch-dialog-dark.png'});await page.emulateMedia({colorScheme:'light'});
 // A message held for a working model goes as soon as the switch is done, and the dialog says so.
 const alpha=f.sessions.find(s=>s.id==='alpha-session'),alphaWas={busy:alpha.busy,fault:alpha.fault,queued:alpha.queued,status:alpha.status};
 Object.assign(alpha,{busy:false,fault:'model_required',queued:1,status:'failed'});
 await expect(dialog).toContainText('Your held message is sent there at once.');
 // A refusal reads as a sentence, without the transport's error name and code.
 await page.route('**/SwitchSubscription',route=>route.fulfill({status:400,contentType:'application/json',body:JSON.stringify({code:'failed_precondition',message:'the conversation is already switching subscription'})}));
 await dialog.getByRole('button',{name:'Switch to Work subscription 3'}).click();
 await expect(dialog.getByRole('alert')).toHaveText('the conversation is already switching subscription');
 await page.unroute('**/SwitchSubscription');
 Object.assign(alpha,alphaWas);
 // Double-clicking a limited or the current one does nothing; one that can take work switches at once, once, and selects no text.
 const switchCount=()=>f.mutations.filter(m=>m.method==='SwitchSubscription').length,dialogSwitches=switchCount();
 for(const name of ['Work subscription 2','Work subscription 1'])await dialog.locator('.subscription-choice').filter({hasText:name}).dblclick({force:true});
 await expect(dialog).toBeVisible();assert.equal(switchCount(),dialogSwitches);
 await dialog.locator('.subscription-choice').filter({hasText:'Work subscription 3'}).locator('.subscription-choice-detail').dblclick();
 assert.equal(await page.evaluate(()=>String(getSelection())),'','a double-click selects no text');
 await expect(dialog).toHaveCount(0);
 assert.deepEqual(f.mutations.findLast(m=>m.method==='SwitchSubscription').body,{sessionId:'alpha-session',profileId:'work-3'});
 assert.equal(switchCount(),dialogSwitches+1);
 await expect(chat.locator('.subscription-switched')).toHaveCount(2);
 await expect(chat.locator('.subscription-switched').last()).toHaveText('Switched to Work subscription 3');

 // 2. No automatic switching: ONE card, in words, with the best other subscription first.
 await page.goto(`${base}/?view=workspace&collection=beta&session=beta-session#token=${f.token}`);
 chat=page.locator('.embedded-chat:visible').first();
 const card=chat.locator('.limit-card');
 await expect(card).toHaveCount(1);
 await expect(card.getByRole('heading')).toHaveText(new RegExp(`^Work subscription 2 reached its limit · back ${backLabel.source} \\(in .+\\)$`));
 await expect(chat.locator('.chat-heading .chat-status')).toContainText(new RegExp(`Limit reached · back ${backLabel.source}`));
 await expect(chat.locator('.chat-heading .chat-status')).not.toContainText('Needs attention');
 await expect(chat.locator('.messages:visible .error')).toHaveCount(0);
 await raw(chat);
 await expect(card.getByRole('radio')).toHaveCount(3);
 // Only the conversation's own provider, available first then by name; no header for one group.
 await expect(card.locator('.subscription-choice-name')).toHaveText(['Work subscription 1','Work subscription 3','Claude CLI sign-in']);
 await expect(card.locator('.provider-group-heading')).toHaveCount(0);
 await expect(card).not.toContainText('Codex');
 await expect(card.getByRole('radio',{name:/Work subscription 1/})).toBeChecked();
 await expect(card.locator('.subscription-choice').filter({hasText:'Work subscription 1'})).toContainText('Available · 37% used');
 await expect(card.getByRole('button',{name:'Wait for reset'})).toBeVisible();
 // No account policy: the person chooses; nothing offers to switch by itself.
 await expect(card.getByRole('checkbox',{name:'Always switch automatically'})).toHaveCount(0);
 // Stopped at one model's limit: the card names it and skips a subscription out of that model, though it is available.
 const beta=f.sessions.find(s=>s.id==='beta-session'),betaAccount=beta.account,roomy=f.profiles.find(p=>p.id==='work-1'),roomyWas=roomy.availability;
 beta.account={...betaAccount,reason:'seven_day_overage_included'};
 roomy.availability={...roomyWas,windows:[...roomyWas.windows,{name:'model:Fable',durationMinutes:'10080',usedPercent:100,resetAt:String(reset)}]};
 await expect(card.getByRole('heading')).toContainText('Work subscription 2 reached its Fable limit');
 await expect(card.getByRole('radio',{name:/Work subscription 1/})).toHaveCount(0);
 await expect(card.getByRole('button',{name:/^Switch to Work subscription 3/})).toBeVisible();
 await reviewShot(page, {path:'.cache/subscription-model-limit.png'});
 // Switch subscription says so and picks another by default, but still lets the person choose it.
 await chat.locator('summary[aria-label="Session actions"]').click();
 await page.getByRole('button',{name:'Switch subscription…'}).click();
 const byHand=page.getByRole('dialog',{name:'Switch subscription'});
 await expect(byHand.locator('.subscription-choice').filter({hasText:'Work subscription 1'})).toContainText('Fable limit reached');
 await expect(byHand.getByRole('radio',{name:/Work subscription 3/})).toBeChecked();
 await byHand.getByRole('radio',{name:/Work subscription 1/}).check();
 await expect(byHand.getByRole('button',{name:'Switch to Work subscription 1'})).toBeEnabled();
 await byHand.getByRole('button',{name:'Cancel'}).click();
 beta.account=betaAccount;roomy.availability=roomyWas;
 await expect(card.getByRole('radio',{name:/Work subscription 1/})).toHaveCount(1);
 await expect(card.getByRole('heading')).toContainText('reached its limit');
 await card.getByRole('radio',{name:/Work subscription 1/}).check();
 // The card's and All subscriptions' refusals read as sentences too.
 const refusal='the conversation is already switching subscription';
 await page.route('**/SwitchSubscription',route=>route.fulfill({status:400,contentType:'application/json',body:JSON.stringify({code:'failed_precondition',message:refusal})}));
 await card.getByRole('button',{name:'Switch to Work subscription 1'}).click();
 await expect(chat.getByText(refusal)).toBeVisible();await expect(chat).not.toContainText('ConnectError');
 await card.getByRole('button',{name:'Show all subscriptions'}).click();
 const allSubscriptions=page.getByRole('dialog',{name:'All subscriptions'});
 await allSubscriptions.getByRole('button',{name:/Work subscription 1/}).click();
 await expect(allSubscriptions.getByRole('alert')).toHaveText(refusal);
 await allSubscriptions.getByRole('button',{name:'Close subscription status'}).click();
 await page.unroute('**/SwitchSubscription');
 // A message sent while waiting is kept, and goes once.
 const composer=chat.getByRole('textbox',{name:'Message',exact:true});
 await expect(composer).toHaveAttribute('placeholder',/sent when the conversation continues/);
 await composer.fill('Also mention the shim fix');await composer.press('Enter');
 await expect(composer).toHaveValue('');
 await expect(card).toContainText('Your message is saved and will be sent once, when the conversation continues.');
 await reviewShot(page, {path:'.cache/subscription-limit-card.png'});
 // The limit card's list too: double-clicking is its Switch to … button.
 await expect(card.getByRole('button',{name:'Switch to Work subscription 1'})).toBeEnabled();
 await card.locator('.subscription-choice').filter({hasText:'Work subscription 1'}).dblclick();
 await expect.poll(()=>f.mutations.findLast(m=>m.method==='SwitchSubscription')?.body).toEqual({sessionId:'beta-session',profileId:'work-1'});
 await expect(chat.locator('.limit-card[aria-label="Subscription limit"]')).toHaveCount(0);
 await expect(chat.locator('.subscription-switched')).toHaveText(new RegExp(`^Switched to Work subscription 1 · Work subscription 2 is back ${backLabel.source}$`));
 await expect(chat.locator('.chat-heading .chat-status')).not.toContainText('Limit reached');
 // The person's own switch asks nothing more: no question about switching by itself.
 await expect(chat.getByRole('region',{name:'Automatic switching'})).toHaveCount(0);
 assert.equal(f.mutations.filter(m=>m.method==='SetSessionRotation').length,0,'nothing turned automatic switching on');
 // Never sent twice: the interrupted request continues on the Runner, the follow-up was one operation.
 const applies=f.mutations.filter(m=>m.method==='Apply'&&m.body.sessionId==='beta-session');
 assert.equal(applies.length,1,`one send, not ${applies.length}`);
 assert.equal(applies[0].body.message.text,'Also mention the shim fix');
 await page.waitForTimeout(2000);
 assert.equal(f.mutations.filter(m=>m.method==='Apply'&&m.body.sessionId==='beta-session').length,1,'no resend after the switch');
 await raw(chat);

 // 3. Wait for reset: a quiet line, then the same request continues on its own, once.
 f.sessions.find(s=>s.id==='gamma-session').account.resetAt=String(Math.floor(Date.now()/1000)+6);
 await page.goto(`${base}/?view=workspace&collection=gamma&session=gamma-session#token=${f.token}`);
 chat=page.locator('.embedded-chat:visible').first();
 await chat.locator('.limit-card').getByRole('button',{name:'Wait for reset'}).click();
 await expect(chat.locator('.limit-card.is-waiting')).toContainText(/Waiting for Work subscription 2: back .*at .* \(in .+\)\. The conversation continues on its own then\./);
 await expect(chat.locator('.limit-card.is-waiting').getByRole('button',{name:'Switch to Work subscription 1'})).toBeVisible();
 await reviewShot(page, {path:'.cache/subscription-waiting.png'});
 await expect.poll(()=>f.mutations.filter(m=>m.method==='SwitchSubscription'&&m.body.sessionId==='gamma-session').map(m=>m.body),{timeout:20000}).toEqual([{sessionId:'gamma-session',profileId:'work-2'}]);
 await expect(chat.locator('.subscription-switched')).toHaveText('Continued on Work subscription 2');
 await expect(chat.locator('.limit-card')).toHaveCount(0);
 await page.waitForTimeout(2500);
 assert.equal(f.mutations.filter(m=>m.method==='SwitchSubscription'&&m.body.sessionId==='gamma-session').length,1,'resumed once');
 // 5. With Subscription Management installed and allowed (EXTENSIONS.md), the card offers switching by itself, once asked everywhere.
 await f.extensions.handle('InstallExampleExtension',{example:'subscription-rotation'});
 const rotation=(await f.extensions.handle('ListExtensions',{})).value.extensions.find(e=>e.id==='subscription-rotation');
 assert.deepEqual(rotation.accountPolicy?.providers,['codex','claude']);
 await f.extensions.handle('ApproveExtension',{id:'subscription-rotation',grants:rotation.grants,hosts:rotation.hosts});
 await page.goto(`${base}/?view=workspace&collection=delta&session=delta-session#token=${f.token}`);
 chat=page.locator('.embedded-chat').first();
 const deltaCard=chat.locator('.limit-card');
 const always=deltaCard.getByRole('checkbox',{name:'Always switch automatically'});
 await expect(always).toBeChecked();
 await deltaCard.getByRole('button',{name:'Switch to Work subscription 1'}).click();
 await expect.poll(()=>f.mutations.findLast(m=>m.method==='SwitchSubscription')?.body).toEqual({sessionId:'delta-session',profileId:'work-1',enableRotation:true});
 const everywhere=chat.getByRole('region',{name:'Automatic switching'});
 await expect(everywhere).toContainText('Do the same for every Claude conversation?');
 await reviewShot(page, {path:'.cache/subscription-everywhere.png'});
 await everywhere.getByRole('button',{name:'Every conversation'}).click();
 await expect.poll(()=>f.mutations.findLast(m=>m.method==='SetSessionRotation')?.body).toEqual({sessionId:'delta-session',enabled:true,allSessions:true});
 await expect(everywhere).toHaveCount(0);
 // ⋯ → Switch subscription… now has the switch for this conversation.
 await chat.locator('summary[aria-label="Session actions"]').click();
 await page.getByRole('button',{name:'Switch subscription…'}).click();
 dialog=page.getByRole('dialog',{name:'Switch subscription'});
 const auto=dialog.getByRole('checkbox',{name:'Switch automatically when a subscription reaches its limit'});
 await expect(auto).toBeVisible();
 await reviewShot(page, {path:'.cache/subscription-switch-dialog-policy.png'});
 await dialog.getByRole('button',{name:'Cancel'}).click();

 // When every Claude account is limited, the card offers a fresh Codex
 // conversation in the same workspace and sends the handoff.
 for (const profile of f.profiles.filter(p=>p.provider==='claude')) profile.availability={state:'exhausted',resetAt:String(reset)};
 const limited=f.sessions.find(s=>s.id==='delta-session');
 Object.assign(limited,{status:'failed',fault:'exhausted',account:{state:'exhausted',resetAt:String(reset)}});
 await expect(deltaCard).toContainText('No other Claude subscription is available right now.');
 await expect(deltaCard.getByRole('radio')).toHaveCount(0);
 await expect(deltaCard.getByRole('button',{name:/Switch to/})).toHaveCount(0);
 await deltaCard.getByRole('button',{name:'Show all subscriptions'}).click();
 const statusDialog=page.getByRole('dialog',{name:'All subscriptions'});
 await expect(statusDialog.locator('.subscription-status-name')).toHaveCount(f.profiles.length);
 // A limited subscription is only a status; a ready one of another agent continues in a new conversation from here.
 await expect(statusDialog.getByRole('region',{name:'Claude'}).getByRole('button')).toHaveCount(0);
 await expect(statusDialog.getByRole('region',{name:'Codex'}).getByRole('button',{name:/New Codex conversation/}).first()).toBeEnabled();
 await expect(statusDialog.getByRole('region',{name:'Claude'})).toContainText('Limit reached');
 await expect(statusDialog.getByRole('region',{name:'Codex'})).toBeVisible();
 await expect(statusDialog).toContainText('· current');
 // Adding one starts here: the sign-in opens, and only when asked (not each time Settings opens after).
 // It opens on a button, never on its title bar.
 await expect(statusDialog.getByRole('button',{name:'Close',exact:true})).toBeFocused();
 await reviewShot(page, {path:'.cache/subscription-all.png'});
 // Settings can refresh usage before we return. Keep this scenario at the
 // limit instead of letting the default fixture restore every Claude account.
 await page.route('**/RefreshSubscription',route=>route.fulfill({json:f.profiles.find(p=>p.id===route.request().postDataJSON().profileId)}));
 await statusDialog.getByRole('button',{name:'Add subscription…'}).click();
 await expect(statusDialog).toHaveCount(0);
 const connect=page.getByRole('dialog',{name:'Connect a subscription'});
 await expect(connect).toBeVisible();
 await reviewShot(page, {path:'.cache/subscription-add.png'});
 await connect.getByRole('button',{name:'Close subscription dialog'}).click();
 const pagesNav=page.getByRole('navigation',{name:'Pages'});
 await pagesNav.getByRole('button',{name:'Work'}).click();
 await page.getByRole('button',{name:'Settings',exact:true}).click();
 await expect(page.getByRole('tab',{name:'Subscriptions',exact:true})).toHaveAttribute('aria-selected','true');
 await expect(connect).toBeHidden();
 await pagesNav.getByRole('button',{name:'Work'}).click();
 await deltaCard.getByRole('button',{name:'Show all subscriptions'}).click();
 await statusDialog.getByRole('button',{name:'Close subscription status'}).click();
 await expect(statusDialog).toHaveCount(0);
 await expect(deltaCard.getByRole('radio')).toHaveCount(0);
 const fallback=deltaCard.getByRole('button',{name:'Continue in a new Codex conversation'});
 await reviewShot(page, {path:'.cache/subscription-codex-fallback-light.png'});
 await page.emulateMedia({colorScheme:'dark'});
 await page.waitForTimeout(400);
 await reviewShot(page, {path:'.cache/subscription-codex-fallback-dark.png'});
 limited.queuedMessages=[{operationId:'queued-verify',text:'Verify the staging environment.'}];
 limited.queued=1;
 await expect(deltaCard).toContainText('Your message is saved');
 await chat.getByRole('textbox',{name:'Message',exact:true}).fill('Keep the notes concise.');
 const writes=f.mutations.filter(m=>m.method==='Apply'||m.method==='OpenSession').length;
 await fallback.focus();
 await page.keyboard.press('Enter');
 // The Runner opens, links and briefs the new conversation in one request (ContinueElsewhere).
 await expect.poll(()=>f.mutations.findLast(m=>m.method==='ContinueElsewhere')?.body).toMatchObject({sourceSessionId:'delta-session',profileId:'codex-work'});
 const handoff=f.mutations.findLast(m=>m.method==='ContinueElsewhere').body;
 assert.match(handoff.brief,/Include the rollback procedure\./);
 assert.match(handoff.brief,/Draft the notes/);
 assert.match(handoff.brief,/deployment checklist in docs\/runbook\.md/);
 assert.match(handoff.brief,/Verify the staging environment/);
 assert.match(handoff.brief,/Keep the notes concise/);
 assert.ok(handoff.requestKey,'a request key, so a retry is the same conversation');
 const continuedId=f.sessions.at(-1).id;
 assert.equal(f.sessions.at(-1).continuedFromSessionId,'delta-session');
 await expect(page.getByRole('combobox',{name:'Session',exact:true})).toHaveValue(continuedId);
 assert.equal(f.mutations.filter(m=>m.method==='ContinueElsewhere').length,1,'the handoff is one request');
 assert.equal(f.mutations.filter(m=>m.method==='Apply'||m.method==='OpenSession').length,writes,'the client neither opens nor sends itself');
 const revisit=await page.context().newPage();
 await collectPageErrors(revisit, errors);
 await revisit.goto(`${base}/?view=workspace&collection=delta&session=delta-session#token=${f.token}`);
 await revisit.getByRole('combobox',{name:'Session',exact:true}).selectOption('delta-session');
 const continued=revisit.getByRole('button',{name:'Open continued conversation'});
 await expect(continued).toBeVisible();
 // The source is not a dead end: a continuation that did not work out (its brief refused, its agent out of
 // capacity too) leaves everything the limit card offers, with the way to the new conversation.
 const stillHere=revisit.getByRole('region',{name:'Subscription limit'});
 await expect(stillHere).toContainText('This conversation was continued in a new one.');
 await expect(stillHere.getByRole('button',{name:'Open continued conversation'})).toBeVisible();
 await expect(stillHere.getByRole('button',{name:'Continue in another agent…'})).toBeEnabled();
 await expect(stillHere.getByRole('button',{name:'Show all subscriptions'})).toBeEnabled();
 await expect(stillHere.getByRole('button',{name:/^(Wait for reset|Try again on )/})).toBeEnabled();
 const openedBefore=f.mutations.filter(m=>m.method==='OpenSession').length;
 await continued.click();
 await expect(revisit.getByRole('combobox',{name:'Session',exact:true})).toHaveValue(continuedId);
 assert.equal(f.mutations.filter(m=>m.method==='OpenSession').length,openedBefore);
 await drainPageErrors(errors);
 await revisit.close();
 // A window left open reads the Runner's report again every half hour (its models can change: the model catalog).
 const left=await browser.newPage();
 await collectPageErrors(left,errors);
 await left.clock.install();
 let reports=0;left.on('request',request=>{if(request.url().endsWith('/GetProviderAvailability'))reports++;});
 await left.goto(`${base}/?view=workspace&collection=alpha&session=alpha-session#token=${f.token}`);
 await left.clock.runFor(2000);
 await expect(left.getByRole('textbox',{name:'Message',exact:true}).first()).toBeVisible();
 await expect.poll(()=>reports).toBeGreaterThan(0);
 await left.waitForTimeout(300);const reported=reports;
 // What it reads is used: a model the Runner lists only from then on reaches
 // the open conversation's /model, without a reload.
 const leftMessage=left.getByRole('textbox',{name:'Message',exact:true}).first(),leftModels=left.getByRole('listbox',{name:'/model choices'});
 await leftMessage.click();await left.keyboard.type('/model ');
 await expect(leftModels.getByRole('option').first()).toBeVisible();
 await expect(leftModels.getByRole('option',{name:/Opus 9/})).toHaveCount(0);
 await leftMessage.fill('');
 f.availability.models.claude.push({value:'claude-opus-9',displayName:'Opus 9',description:'Listed by a newer catalog'});
 await left.clock.fastForward('31:00');
 await expect.poll(()=>reports).toBeGreaterThan(reported);
 await leftMessage.click();await left.keyboard.type('/model ');
 await expect(leftModels.getByRole('option',{name:/Opus 9/})).toBeVisible();
 await leftMessage.fill('');
 f.availability.models.claude.pop();
 await drainPageErrors(errors);
 await left.close();
 // ⋯ → Continue in another agent…: the same handoff, from the menu, to any
 // other subscription of any agent; the limit card offers the picker too.
 const menuPage=await browser.newPage({viewport:{width:1440,height:900}});
 await collectPageErrors(menuPage,errors);
 await menuPage.goto(`${base}/?view=workspace&collection=delta&session=delta-session#token=${f.token}`);
 const menuChat=menuPage.locator('.embedded-chat:visible').first();
 await menuChat.locator('summary[aria-label="Session actions"]').click();
 await menuPage.getByRole('group',{name:'Session actions menu'}).getByRole('button',{name:'Continue in another agent…'}).click();
 const elsewhere=menuPage.getByRole('dialog',{name:'Continue in another agent'});
 await expect(elsewhere.getByRole('region',{name:'Codex'})).toBeVisible();
 await expect(elsewhere.getByRole('radio',{name:/Codex|Work/}).first()).toBeVisible();
 await expect(elsewhere.getByRole('radio',{checked:true})).toHaveCount(1);
 // Stopped at its limit (busy only with the queued message): no "still working" warning.
 await expect(elsewhere).not.toContainText('still working');
 await reviewShot(menuPage, {path:'.cache/continue-elsewhere-dialog.png'});
 const continuedBeforeMenu=f.mutations.filter(m=>m.method==='ContinueElsewhere').length;
 // Double-clicking the one to continue in is the button (the next one, below, uses the button).
 await expect(elsewhere.getByRole('button',{name:'Continue in Codex'})).toBeEnabled();
 await elsewhere.locator('.subscription-choice').filter({has:menuPage.getByRole('radio',{checked:true})}).dblclick();
 await expect(elsewhere).toHaveCount(0);
 await expect.poll(()=>f.mutations.filter(m=>m.method==='ContinueElsewhere').length).toBe(continuedBeforeMenu+1);
 const menuHandoff=f.mutations.findLast(m=>m.method==='ContinueElsewhere').body;
 assert.equal(menuHandoff.sourceSessionId,'delta-session');
 assert.equal(f.sessions.at(-1).collectionId,'delta');
 await expect(menuPage.getByRole('combobox',{name:'Session',exact:true})).toHaveValue(f.sessions.at(-1).id);
 assert.match(menuHandoff.brief,/The previous agent \(Claude\) reached its subscription limit/);
 assert.match(menuHandoff.brief,/Previous conversation: /);
 assert.match(menuHandoff.brief,/git status/);
 // A brief the Runner could not deliver goes to the new conversation's message box.
 f.runner.continuationWarning='the agent did not start';
 await menuPage.goto(`${base}/?view=workspace&collection=delta&session=delta-session#token=${f.token}`);
 await menuPage.getByRole('combobox',{name:'Session',exact:true}).selectOption('delta-session');
 await menuPage.locator('.embedded-chat:visible').first().locator('summary[aria-label="Session actions"]').click();
 await menuPage.getByRole('group',{name:'Session actions menu'}).getByRole('button',{name:'Continue in another agent…'}).click();
 await menuPage.getByRole('dialog',{name:'Continue in another agent'}).getByRole('button',{name:'Continue in Codex'}).click();
 await expect(menuPage.locator('.toast').filter({hasText:'did not get the brief'})).toBeVisible();
 await expect(menuPage.locator('.embedded-chat:visible').first().getByRole('textbox',{name:'Message',exact:true})).toHaveValue(/reached its subscription limit/);
 f.runner.continuationWarning='';
 await drainPageErrors(errors);
 await menuPage.close();
 // Back to the source, whose brief was not delivered: its limit card is there, and continues elsewhere again.
 const stuck=await browser.newPage({viewport:{width:1440,height:900}});
 await collectPageErrors(stuck,errors);
 await stuck.goto(`${base}/?view=workspace&collection=delta&session=delta-session#token=${f.token}`);
 await stuck.getByRole('combobox',{name:'Session',exact:true}).selectOption('delta-session');
 const again=stuck.getByRole('region',{name:'Subscription limit'});
 await expect(again.getByRole('button',{name:'Open continued conversation'})).toBeVisible();
 const continuedBeforeAgain=f.mutations.filter(m=>m.method==='ContinueElsewhere').length,conversationsBefore=f.sessions.length;
 await again.getByRole('button',{name:'Continue in another agent…'}).click();
 await stuck.getByRole('dialog',{name:'Continue in another agent'}).getByRole('button',{name:'Continue in Codex'}).click();
 await expect.poll(()=>f.mutations.filter(m=>m.method==='ContinueElsewhere').length).toBe(continuedBeforeAgain+1);
 assert.equal(f.sessions.length,conversationsBefore+1,'continuing again opens another conversation');
 await expect(stuck.getByRole('combobox',{name:'Session',exact:true})).toHaveValue(f.sessions.at(-1).id);
 await expect(stuck.locator('.toast').filter({hasText:'did not get the brief'})).toHaveCount(0);
 await drainPageErrors(errors);
 await stuck.close();
 // Back to the source as if it had not been continued: its limit card as it was.
 delete f.sessions.find(s=>s.id==='delta-session').continuedInSessionId;
 const refreshPage=await browser.newPage({viewport:{width:1440,height:900}});
 await collectPageErrors(refreshPage,errors);
 await refreshPage.goto(`${base}/?view=workspace&collection=delta&session=delta-session#token=${f.token}`);
 const refreshCard=refreshPage.locator('.embedded-chat:visible').getByRole('region',{name:'Subscription limit'});
 const checkedBefore=f.calls.filter(call=>call.method==='RefreshSubscription').length;
 const switchesBefore=f.mutations.filter(m=>m.method==='SwitchSubscription').length;
 await refreshCard.getByRole('button',{name:'Refresh',exact:true}).click();
 await expect(refreshCard).toContainText('is available again');
 await expect(refreshCard.getByRole('button',{name:/Continue on Work/})).toBeEnabled();
 const checked=f.calls.filter(call=>call.method==='RefreshSubscription').slice(checkedBefore);
 assert.equal(checked.length,3);
 assert.equal(f.mutations.filter(m=>m.method==='SwitchSubscription').length,switchesBefore,'refresh does not switch or resume the execution');
 await refreshPage.close();

 // ⋯ → Switch subscription…: a stale limit is cleared in one click, a current
 // one after a word, and the header's refresh icon asks the provider again.
 const past=Math.floor(Date.now()/1000)-600;
 const byId=id=>f.profiles.find(p=>p.id===id);
 byId('work-1').availability={state:'available',windows:[{name:'five_hour',usedPercent:20,durationMinutes:'300'}]};
 byId('work-2').availability={state:'exhausted',resetAt:String(past)};
 byId('work-3').availability={state:'exhausted',resetAt:String(reset)};
 const markPage=await browser.newPage({viewport:{width:1440,height:900},locale:'en-US'});
 await collectPageErrors(markPage,errors);
 await markPage.goto(`${base}/?view=workspace&collection=delta&session=delta-session#token=${f.token}`);
 await markPage.locator('.embedded-chat:visible').first().locator('summary[aria-label="Session actions"]').click();
 await markPage.getByRole('button',{name:'Switch subscription…'}).click();
 const switchDialog=markPage.getByRole('dialog',{name:'Switch subscription'});
 const row=name=>switchDialog.locator('.subscription-choice-row,.subscription-choice:not(.subscription-choice-row>*)').filter({hasText:name});
 await expect(row('Work subscription 2')).toContainText('Reset elapsed · usage unconfirmed');
 await expect(row('Work subscription 3')).toContainText(/Limit reached · back/);
 // Only limited rows offer it (the CLI sign-in too, still limited from above); it never joins the radio's name.
 await expect(switchDialog.getByRole('button',{name:/^Mark .* available/})).toHaveText(['Mark available','Mark available…','Mark available…']);
 await expect(switchDialog.getByRole('button',{name:'Mark Claude CLI sign-in available…'})).toBeVisible();
 await expect(switchDialog.getByRole('radio',{name:/Work subscription 2/})).not.toHaveAccessibleName(/Mark/);
 await reviewShot(markPage, {path:'.cache/subscription-switch-mark.png'});
 // Reset elapsed: one click, no question.
 await switchDialog.getByRole('button',{name:'Mark Work subscription 2 available'}).click();
 await expect.poll(()=>f.mutations.findLast(m=>m.method==='ClearSubscriptionLimit')?.body).toEqual({profileId:'work-2'});
 await expect(row('Work subscription 2')).not.toContainText('Reset elapsed');
 await expect(switchDialog.getByRole('button',{name:'Mark Work subscription 2 available'})).toHaveCount(0);
 // Reset still ahead: a confirm first; Escape keeps the limit and the dialog.
 const cleared=f.mutations.filter(m=>m.method==='ClearSubscriptionLimit').length;
 await expect(switchDialog.getByRole('radio',{name:/Work subscription 3/})).toBeDisabled();
 await switchDialog.getByRole('button',{name:'Mark Work subscription 3 available…'}).click();
 const confirm=switchDialog.getByRole('group',{name:'Confirm: Mark Work subscription 3 available'});
 await expect(confirm).toContainText(/limited, back (tomorrow )?at/);
 await expect(confirm.getByRole('button',{name:'Mark available'})).toBeFocused();
 await reviewShot(markPage, {path:'.cache/subscription-switch-mark-confirm.png'});
 await markPage.keyboard.press('Escape');
 await expect(confirm).toHaveCount(0);
 await expect(switchDialog).toBeVisible();
 assert.equal(f.mutations.filter(m=>m.method==='ClearSubscriptionLimit').length,cleared,'Escape clears nothing');
 await switchDialog.getByRole('button',{name:'Mark Work subscription 3 available…'}).click();
 await confirm.getByRole('button',{name:'Mark available'}).press('Enter');
 await expect.poll(()=>f.mutations.findLast(m=>m.method==='ClearSubscriptionLimit')?.body).toEqual({profileId:'work-3'});
 await expect(switchDialog.getByRole('radio',{name:/Work subscription 3/})).toBeEnabled();
 // Refresh usage: every private sign-in of the provider, never the CLI sign-in or another provider.
 const askedBefore=f.calls.filter(call=>call.method==='RefreshSubscription').length;
 await switchDialog.getByRole('button',{name:'Refresh usage'}).click();
 await expect(row('Work subscription 1')).toContainText('% used');
 await expect(switchDialog.getByRole('button',{name:'Refresh usage'})).toBeEnabled();
 assert.deepEqual(f.calls.filter(call=>call.method==='RefreshSubscription').slice(askedBefore).map(call=>call.body.profileId).sort(),['work-1','work-2','work-3']);
 await markPage.keyboard.press('Escape');
 await expect(switchDialog).toHaveCount(0);
 await markPage.close();
 // 7. Sub-agents running: switching to another subscription would stop them. The person waits for them, or stops them and switches now.
 const subPage=await context.newPage();subPage.setDefaultTimeout(15000);
 await collectPageErrors(subPage,errors);
 await subPage.goto(`${base}/?view=workspace&collection=epsilon&session=epsilon-session#token=${f.token}`);
 const epsilon=f.sessions.find(s=>s.id==='epsilon-session');
 const switchesOf=()=>f.mutations.filter(m=>m.method==='SwitchSubscription'&&m.body.sessionId==='epsilon-session');
 const openSwitch=async()=>{await subPage.locator('.embedded-chat:visible').first().locator('summary[aria-label="Session actions"]').click();await subPage.getByRole('button',{name:'Switch subscription…'}).click();const d=subPage.getByRole('dialog',{name:'Switch subscription'});await d.getByRole('radio',{name:/Work subscription 3/}).check();await d.getByRole('button',{name:/Switch to Work subscription 3/}).click();return d;};
 await openSwitch();
 let choice=subPage.getByRole('dialog',{name:'Sub-agents are running'});
 await expect(choice).toBeVisible();
 await expect(choice.locator('h2')).toHaveText('2 sub-agents are running');
 await expect(choice.locator('.subagents-choice-list li')).toHaveText(['Port the lexer','Update the grammar docs']);
 await expect(choice.getByRole('button',{name:'Cancel',exact:true})).toBeFocused();
 assert.equal(switchesOf().length,0,'nothing switches before the person chooses');
 await reviewShot(subPage,{path:'.cache/subscription-switch-subagents.png'});
 // Switch when they finish: nothing yet; a card says so, and the switch goes once they end.
 await choice.getByRole('button',{name:'Switch when they finish'}).click();
 await expect(choice).toHaveCount(0);
 const waitCard=subPage.getByRole('region',{name:'Switch waiting for sub-agents'});
 await expect(waitCard).toContainText('Switching to Work subscription 3 when the sub-agents finish. 2 sub-agents are running.');
 assert.equal(switchesOf().length,0,'waiting switches nothing');
 // Switch now… from the card asks again; Cancel keeps waiting off and switches nothing.
 await waitCard.getByRole('button',{name:'Switch now…'}).click();
 choice=subPage.getByRole('dialog',{name:'Sub-agents are running'});
 await choice.getByRole('button',{name:'Cancel',exact:true}).click();
 await expect(choice).toHaveCount(0);
 await expect(waitCard).toHaveCount(0);
 assert.equal(switchesOf().length,0,'cancel switches nothing');
 // Wait again, then the sub-agents end: the switch goes, once, without stopping anything.
 await openSwitch();
 await subPage.getByRole('dialog',{name:'Sub-agents are running'}).getByRole('button',{name:'Switch when they finish'}).click();
 await expect(waitCard).toBeVisible();
 for(const a of epsilon.agents)if(a.id!=='root')a.status='done';
 await expect.poll(()=>switchesOf().length).toBe(1);
 assert.deepEqual({profileId:switchesOf()[0].body.profileId,stop:!!switchesOf()[0].body.stopSubagents},{profileId:'work-3',stop:false});
 await expect(waitCard).toHaveCount(0);
 // Running again on work-3: Switch now and stop them sends the confirmation.
 Object.assign(epsilon,{status:'running',busy:false,profileId:'work-3',fault:''});
 epsilon.agents.push({id:'attempt-1:claude-tool:t3',parentId:'root',name:'Port the lexer again',kind:'local_agent',status:'running'});
 await subPage.reload();
 await subPage.locator('.embedded-chat:visible').first().locator('summary[aria-label="Session actions"]').click();
 await subPage.getByRole('button',{name:'Switch subscription…'}).click();
 const back=subPage.getByRole('dialog',{name:'Switch subscription'});
 await back.getByRole('radio',{name:/Work subscription 1/}).check();
 await back.getByRole('button',{name:/Switch to Work subscription 1/}).click();
 choice=subPage.getByRole('dialog',{name:'Sub-agents are running'});
 await expect(choice.locator('h2')).toHaveText('1 sub-agent is running');
 await choice.getByRole('button',{name:'Switch now and stop them'}).click();
 await expect(choice).toHaveCount(0);
 await expect.poll(()=>switchesOf().length).toBe(2);
 assert.deepEqual({profileId:switchesOf()[1].body.profileId,stop:switchesOf()[1].body.stopSubagents},{profileId:'work-1',stop:true});
 await subPage.close();
 await drainPageErrors(errors);assert.deepEqual(errors,[]);
 console.log('PASS sub-agents running: the switch asks first (switch when they finish, or switch now and stop them); waiting switches once they end; automatic switch line, one limit card in words (Switch to the best subscription, picker of the same provider in order, wait), the header chip opens Switch subscription, nothing switches by itself without an account policy, a message sent while limited goes once, wait-for-reset resumes once, ⋯ Switch subscription; with Subscription Management allowed: Always switch automatically and the everywhere question; Switch subscription refreshes usage and marks a limited subscription available. Fixture only.');
}finally{await browser?.close();await server.close();await f.close();}
