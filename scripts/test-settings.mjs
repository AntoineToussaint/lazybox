// Explicitly fake account authority: no provider login, credentials or inference.
import {testViteCache} from './fixtures/vite-cache.mjs';
import { createServer } from './fixtures/vite-cache.mjs';
import react from '@vitejs/plugin-react';
import { chromium, expect } from './fixtures/playwright.mjs';
import { fileURLToPath } from 'node:url';
import { mkdir } from 'node:fs/promises';
import assert from 'node:assert/strict';
import { startRunnerFixture } from './fixtures/runner-ui.mjs';
import { collectContextPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';
import { reviewShot } from './fixtures/review-shot.mjs';
const fixture = await startRunnerFixture();
// This suite enrolls Claude through Lazybox and toggles automatic switching per
// account: both are opt-in (CLAUDE_COMPLIANCE.md). Claude sign-in in Lazybox
// is turned on, and Subscription Management installed and allowed, as the person
// would in Settings; scripts/test-claude-compliance.mjs covers them off.
fixture.runnerSettings.claudeSubscriptionSignIn = true;
fixture.availability.codex.latestVersion = '0.99.0';
fixture.availability.claude.latestVersion = '2.1.312';
await fixture.extensions.handle('InstallExampleExtension', { example: 'subscription-rotation' });
{ const rotation = (await fixture.extensions.handle('ListExtensions', {})).value.extensions.find(e => e.id === 'subscription-rotation');
  await fixture.extensions.handle('ApproveExtension', { id: rotation.id, grants: rotation.grants, hosts: rotation.hosts }); }
fixture.mutations.length = 0;
const localAccounts = JSON.stringify(fixture.profiles.filter(profile => !profile.managed));
const server = await createServer({...testViteCache(import.meta.url), configFile: false, root: fileURLToPath(new URL('../apps/web', import.meta.url)), plugins: [react()], server: { host: '127.0.0.1', port: 0, proxy: { '/lazybox.bench.v1.RunnerService/': { target: fixture.url } } } });
let browser; let activePage;
try {
 await server.listen(); browser=await chromium.launch({headless:true});
 const context=await browser.newContext({viewport:{width:1440,height:1050}});
 const errors=await collectContextPageErrors(context);
 await context.addInitScript(()=>{window.__copiedCodes=[];Object.defineProperty(navigator,'clipboard',{value:{writeText:async text=>{window.__copiedCodes.push(text);}}});window.__signInLinks=[];window.open=(url)=>{window.__signInLinks.push(String(url));return null;};});
 const page=await context.newPage(); activePage=page;
 const url=`http://127.0.0.1:${server.httpServer.address().port}/?view=workspace#token=${fixture.token}`;
 await page.goto(url);
 await page.getByRole('combobox',{name:'Workspace',exact:true}).selectOption('alpha');
 await page.getByRole('combobox',{name:'Session',exact:true}).selectOption('alpha-session');
 await page.getByRole('textbox',{name:'Message',exact:true}).fill('draft preserved while editing settings');
 let finishOpeningRefresh;
 await page.route('**/RefreshSubscription', async route => {
  await new Promise(resolve => { finishOpeningRefresh = resolve; });
  await route.continue();
 });
 await page.getByRole('button',{name:'Settings',exact:true}).click();
 await expect(page.getByRole('tab',{name:'Subscriptions',exact:true})).toHaveAttribute('aria-selected','true');
 await expect(page.getByRole('heading',{name:'Settings',exact:true})).toBeVisible();
 const settingsSearch=page.getByRole('searchbox',{name:'Search settings'});
 await settingsSearch.fill('less verbose');
 await expect(page.getByRole('button',{name:'Activity detail Chat',exact:true})).toBeVisible();
 await settingsSearch.press('Enter');
 await expect(page.getByRole('tab',{name:'Chat',exact:true})).toHaveAttribute('aria-selected','true');
 await expect(page.getByRole('heading',{name:'Activity detail',exact:true})).toBeFocused();
 await settingsSearch.fill('no setting matches these words');
 await expect(page.getByText('No matching settings.',{exact:true})).toBeVisible();
 await expect(page.getByRole('button',{name:'Ask Lazybox',exact:true})).toBeVisible();
 await settingsSearch.press('Escape');
 await expect(page.getByText('Codex update available',{exact:true})).toBeVisible();
 await page.getByRole('button',{name:'Review update',exact:true}).first().click();
 const updateSettings=page.locator('.settings-group').filter({has:page.getByRole('heading',{name:'Agent updates',exact:true})});
 await expect(updateSettings).toContainText('Installed 0.98.0 · New release 0.99.0');
 await expect(updateSettings.getByRole('link',{name:'Update instructions'})).toBeVisible();
 await expect(updateSettings.getByRole('button',{name:'Check Lazybox updates'})).toBeVisible();
 await page.getByRole('tab',{name:'Subscriptions',exact:true}).click();

 let codex=page.getByRole('article',{name:'Saved Codex subscription',exact:true});
 await expect(codex.locator('.subscription-email')).toHaveText('codex-fixture@example.invalid');
 await expect(codex).toContainText('45% used');await expect(codex).toContainText('60% used');
 await expect(codex.getByRole('progressbar',{name:'5-hour limit used'})).toHaveAttribute('value','45');
 assert.equal(fixture.mutations.length,0,'opening settings mutated execution');
 await expect(codex.getByRole('button',{name:'Refreshing…',exact:true})).toBeDisabled();
 await expect.poll(()=>!!finishOpeningRefresh).toBe(true);
 finishOpeningRefresh();
 await expect(codex).toContainText('50% used');
 await page.unroute('**/RefreshSubscription');
 await codex.getByRole('button',{name:'Refresh usage',exact:true}).click();await expect(codex).toContainText('55% used');
 // With an account policy on, every saved subscription is in automatic switching by default; one switch takes an account out, and back.
 const switching=codex.getByRole('switch',{name:'Automatic switching',exact:true});
 await expect(switching).toBeChecked();await switching.uncheck();await expect(switching).not.toBeChecked();
 await expect.poll(()=>fixture.mutations.filter(m=>m.method==='SaveRunnerSettings').at(-1)?.body.rotationExcludedProfileIds).toEqual(['codex-saved']);
 // The Runner's answer, and the reload after it, keep the switch where it was put: checked again only once the save is done.
 await expect(switching).toBeEnabled();await expect(switching).not.toBeChecked();
 await switching.check();await expect(switching).toBeChecked();
 await expect.poll(()=>fixture.mutations.filter(m=>m.method==='SaveRunnerSettings').at(-1)?.body.rotationExcludedProfileIds??[]).toEqual([]);
 await expect(switching).toBeEnabled();await expect(switching).toBeChecked();
 const saves=fixture.mutations.filter(m=>m.method==='SaveRunnerSettings');assert.equal(saves.length,2);assert.ok(saves.every(m=>m.body.naming==='repositories'&&m.body.context),'a switch must not reset other Runner settings');
 assert.equal(fixture.mutations.length,2,'switching an account must not touch execution');
 await codex.getByRole('button',{name:'Rename subscription',exact:true}).click();
 const rename=page.getByRole('dialog',{name:'Rename subscription'});
 const accountName=rename.getByRole('textbox',{name:'Account name'});
 await expect(accountName).toBeFocused();
 await expect(accountName).toHaveValue('Saved Codex');
 await expect(rename.getByRole('button',{name:'Save name'})).toBeDisabled();
 await accountName.fill('  Team Codex  ');
 await accountName.press('Enter');
 await expect(rename).toBeHidden();
 codex=page.getByRole('article',{name:'Team Codex subscription',exact:true});
 await expect(codex).toContainText('55% used');
 assert.deepEqual(fixture.mutations.find(m=>m.method==='RenameSubscription')?.body,{profileId:'codex-saved',label:'Team Codex'});
 await mkdir('.cache',{recursive:true});await reviewShot(page, {path:'.cache/settings-subscriptions.png',fullPage:true});
 await page.getByRole('button',{name:'Add subscription',exact:true}).click();
 // Codex signs in with the browser on this computer: no code, Codex receives the callback itself.
 let dialog=page.getByRole('dialog');await dialog.getByLabel('Account name',{exact:true}).fill('Work');
 await dialog.getByRole('button',{name:'Continue in your browser',exact:true}).click();
 await expect(dialog.getByText('Finish signing in in your browser',{exact:true})).toBeVisible();
 await expect(dialog).toContainText('Lazybox continues when you’re done.');await reviewShot(dialog, {path:'.cache/settings-codex-browser-sign-in.png'});
 await expect(dialog.getByRole('textbox',{name:'Sign-in code',exact:true})).toHaveCount(0);
 assert.equal(fixture.mutations.filter(m=>m.method==='AddSubscription').at(-1).body.signInMethod,'browser');
 const browserPage='https://auth.openai.com/oauth/authorize?state=fixture';
 await expect.poll(()=>page.evaluate(()=>window.__signInLinks)).toEqual([browserPage]);
 await dialog.getByRole('button',{name:'Open again',exact:true}).click();
 assert.deepEqual(await page.evaluate(()=>window.__signInLinks),[browserPage,browserPage]);
 let storage=await page.evaluate(()=>JSON.stringify(localStorage));assert.ok(!storage.includes('auth.openai.com'),'one-time auth data persisted');
 await page.reload();await page.getByRole('button',{name:'Settings',exact:true}).click();
 await page.getByRole('button',{name:'Continue sign-in',exact:true}).first().click();dialog=page.getByRole('dialog');
 await expect(dialog.getByText('Finish signing in in your browser',{exact:true})).toBeVisible();
 // Opening the dialog focuses its main action, never the title bar (no focus ring on the header).
 await expect(dialog.getByRole('button',{name:'Open again',exact:true})).toBeFocused();
 const id=[...fixture.enrollments.keys()][0];fixture.completeEnrollment(id);
 // Done in the browser: the dialog closes by itself and the subscription is listed.
 await expect(dialog).toBeHidden();
 await expect(page.getByRole('article',{name:'Work subscription',exact:true})).toContainText('73% used');
 // "Use a code instead" switches a waiting browser sign-in to a device code for the same account.
 const enrollmentOf=label=>[...fixture.enrollments.values()].filter(flow=>flow.label===label).at(-1);
 await page.getByRole('button',{name:'Add subscription',exact:true}).click();dialog=page.getByRole('dialog');
 await dialog.getByLabel('Account name',{exact:true}).fill('Phone');
 await dialog.getByRole('button',{name:'Continue in your browser',exact:true}).click();
 await expect(dialog.getByText('Finish signing in in your browser',{exact:true})).toBeVisible();
 const phoneBrowser=enrollmentOf('Phone');
 await dialog.getByRole('button',{name:'Use a code instead (for another device)',exact:true}).click();
 await expect(dialog.getByRole('textbox',{name:'Sign-in code',exact:true})).toHaveValue('AUTH-FIXTURE-CODE');
 assert.equal(phoneBrowser.state,'cancelled','the browser sign-in was left waiting');
 assert.equal(enrollmentOf('Phone').signInMethod,'device');
 await dialog.getByRole('button',{name:'Copy code',exact:true}).click();
 await expect(dialog.getByRole('button',{name:'Copied',exact:true})).toBeVisible();
 assert.deepEqual(await page.evaluate(()=>window.__copiedCodes),['AUTH-FIXTURE-CODE']);
 await expect.poll(()=>page.evaluate(()=>window.__signInLinks.at(-1))).toBe('https://auth.openai.com/codex/device');
 await dialog.getByRole('button',{name:'Open sign-in page',exact:false}).click();
 assert.equal((await page.evaluate(()=>window.__signInLinks)).filter(link=>link==='https://auth.openai.com/codex/device').length,2);
 storage=await page.evaluate(()=>JSON.stringify(localStorage));assert.ok(!storage.includes('AUTH-FIXTURE-CODE')&&!storage.includes('auth.openai.com'),'one-time auth data persisted');
 // The account refuses device codes: one line says why, and the browser is the way out.
 fixture.failEnrollment(enrollmentOf('Phone').id,'Device-code sign-in is off for this ChatGPT account. In a Business or Enterprise workspace, an admin turns it on.','device_sign_in_disabled');
 await expect(dialog).toContainText('Device-code sign-in is off for this ChatGPT account. In a Business or Enterprise workspace, an admin turns it on.');await reviewShot(dialog, {path:'.cache/settings-codex-device-refused.png'});
 await dialog.getByRole('button',{name:'Sign in with the browser instead',exact:true}).click();
 await expect(dialog.getByText('Finish signing in in your browser',{exact:true})).toBeVisible();
 assert.equal(enrollmentOf('Phone').signInMethod,'browser');
 // Cancel stops the sign-in and closes the dialog; nothing is added.
 await dialog.getByRole('button',{name:'Cancel',exact:true}).click();
 await expect(dialog).toBeHidden();
 assert.equal(enrollmentOf('Phone').state,'cancelled');
 await expect(page.getByRole('article',{name:'Phone subscription',exact:true})).toHaveCount(0);
 // Starting with a code from the form, then another Codex sign-in holding the callback port.
 await page.getByRole('button',{name:'Add subscription',exact:true}).click();dialog=page.getByRole('dialog');
 await dialog.getByLabel('Account name',{exact:true}).fill('Busy');await reviewShot(dialog, {path:'.cache/settings-codex-form.png'});
 await dialog.getByRole('button',{name:'Use a code instead (for another device)',exact:true}).click();
 await expect(dialog.getByRole('button',{name:'Sign in with the browser instead',exact:true})).toBeVisible();
 await dialog.getByRole('button',{name:'Sign in with the browser instead',exact:true}).click();
 await dialog.getByRole('button',{name:'Continue in your browser',exact:true}).click();
 await expect(dialog.getByText('Finish signing in in your browser',{exact:true})).toBeVisible();
 fixture.failEnrollment(enrollmentOf('Busy').id,'Another Codex sign-in is in progress on this Mac. Finish or close it, then try again.','sign_in_in_progress');
 await expect(dialog).toContainText('Another Codex sign-in is in progress on this Mac. Finish or close it, then try again.');
 await dialog.getByRole('button',{name:'Use a code instead',exact:true}).click();
 await expect(dialog.getByRole('textbox',{name:'Sign-in code',exact:true})).toHaveValue('AUTH-FIXTURE-CODE');
 await dialog.getByRole('button',{name:'Cancel',exact:true}).click();
 await expect(dialog).toBeHidden();
 await page.getByRole('button',{name:'Add subscription',exact:true}).click();dialog=page.getByRole('dialog');
 await dialog.getByLabel('Provider',{exact:true}).selectOption('claude');
 await dialog.getByLabel('Account name',{exact:true}).fill('Personal');
 await expect(dialog.getByLabel('Subscription token',{exact:true})).toHaveCount(0);
 await expect(dialog).not.toContainText('setup-token');
 await dialog.getByRole('button',{name:'Continue with Claude',exact:true}).click();
 await expect(dialog.getByText('Finish signing in in your browser',{exact:true})).toBeVisible();
 // Claude has no device code to switch to.
 await expect(dialog.getByRole('button',{name:'Use a code instead (for another device)',exact:true})).toHaveCount(0);
 assert.equal(fixture.mutations.filter(m=>m.method==='AddSubscription').at(-1).body.signInMethod||'','','Claude names no sign-in method');
 await dialog.getByRole('button',{name:'Open again',exact:true}).click();
 assert.equal((await page.evaluate(()=>window.__signInLinks)).at(-1),'https://claude.com/cai/oauth/authorize?state=fixture');
 // The email link opened in another browser: Claude's callback never comes. Its own prompt, in a terminal, takes the code its page shows.
 await dialog.getByRole('button',{name:'Finish in a terminal',exact:true}).click();
 await expect(dialog.getByText('Finish signing in in the terminal',{exact:true})).toBeVisible();
 // The same attempt, in the Runner's own terminal: found by its id, whatever workspace the window shows.
 await expect(dialog.locator('.sign-in-terminal')).toContainText('Paste code here if prompted');
 // The page is one click away from the terminal step, and the emailed 6-digit code is said to go there.
 await expect(dialog.getByRole('button',{name:'Open sign-in page',exact:false})).toBeEnabled();
 await expect(dialog.getByRole('button',{name:'Copy link',exact:true})).toBeEnabled();
 await expect(dialog).toContainText('type it on that page, never in the terminal');
 // The terminal fits the dialog: Claude's lines and link are never cut off at its edge.
 const term=await dialog.locator('.sign-in-terminal').boundingBox(),box=await dialog.boundingBox();
 assert.ok(term&&box&&term.x>=box.x&&term.x+term.width<=box.x+box.width+0.5,`terminal ${JSON.stringify(term)} inside dialog ${JSON.stringify(box)}`);
 const terminalStepLinks=(await page.evaluate(()=>window.__signInLinks)).length;
 await dialog.getByRole('button',{name:'Open sign-in page',exact:false}).click();
 assert.equal((await page.evaluate(()=>window.__signInLinks)).length,terminalStepLinks+1,'Open sign-in page opens the page from the terminal step');
 await expect(dialog.getByRole('button',{name:'Open again',exact:true})).toHaveCount(0);
 const flowTerminal=[...fixture.enrollments.values()].find(flow=>flow.label==='Personal').terminalId;
 assert.ok(flowTerminal,'a Claude sign-in names its terminal from its start');
 assert.equal(fixture.mutations.filter(m=>m.method==='OpenTerminal').length,0,'finishing in a terminal opens no workspace terminal');
 fixture.completeEnrollment([...fixture.enrollments.values()].find(flow=>flow.label==='Personal').id);
 await expect(dialog).toBeHidden();
 const claude=page.getByRole('article',{name:'Personal subscription',exact:true});
 await expect(claude).toContainText('Usage not reported yet');await expect(claude.getByRole('progressbar')).toHaveCount(0);
 await claude.getByRole('button',{name:'Refresh usage',exact:true}).click();await expect(claude).toContainText('42% used');
 // Subscriptions group by provider, Claude first, each under a small header; available ones lead, then by name.
 const groups=page.locator('#subscriptions-panel .provider-group');
 await expect(groups).toHaveCount(2);
 await expect(groups.locator('.provider-group-heading')).toHaveText(['Claude','Codex']);
 await expect(groups.nth(0).locator('.subscription-card h3')).toHaveText(['Personal']);
 await expect(groups.nth(1).locator('.subscription-card h3')).toHaveText(['Team Codex','Work']);
 const statusFilter=page.getByLabel('Subscription status',{exact:true});
 await statusFilter.selectOption('Limited');
 await expect(page.getByText('No subscriptions match this status.')).toBeVisible();
 await statusFilter.selectOption('All statuses');
 await page.getByLabel('Sort subscriptions by',{exact:true}).selectOption('Name');
 await expect(groups.nth(1).locator('.subscription-card h3')).toHaveText(['Team Codex','Work']);
 await expect(codex.locator('h3')).toHaveCSS('white-space','normal');
 await expect(codex.locator('.subscription-email')).toHaveCSS('overflow-wrap','anywhere');
 await expect(groups.nth(0)).toHaveAttribute('aria-label','Claude');
 await reviewShot(page, {path:'.cache/settings-subscriptions-grouped.png',fullPage:true});
 await page.emulateMedia({colorScheme:'dark'});await page.waitForTimeout(400);await reviewShot(page, {path:'.cache/settings-subscriptions-grouped-dark.png',fullPage:true});await page.emulateMedia({colorScheme:'light'});
 // Hold each refresh independently: refreshing one card must not disable its sibling.
 const held = new Map();
 const savedCodexUsage = () => fixture.profiles.find(profile=>profile.id==='codex-saved').availability.windows[0].usedPercent;
 const beforeManualUsage = savedCodexUsage();
 const beforeRefreshes = fixture.calls.filter(call=>call.method==='RefreshSubscription').length;
 await page.route('**/RefreshSubscription', async route => {
  const profileId=route.request().postDataJSON().profileId;
  await new Promise(resolve=>held.set(profileId,resolve));
  if(profileId===fixture.profiles.find(p=>p.label==='Personal').id) await route.fulfill({status:503,contentType:'application/json',body:JSON.stringify({code:'unavailable',message:'Fixture unavailable'})});
  else await route.continue();
 });
 await codex.getByRole('button',{name:'Refresh usage',exact:true}).click();
 await expect(codex.getByRole('button',{name:'Refreshing…',exact:true})).toBeDisabled();
 await expect(claude.getByRole('button',{name:'Refresh usage',exact:true})).toBeEnabled();
 await expect(claude).toContainText('42% used');
 await claude.getByRole('button',{name:'Refresh usage',exact:true}).click();
 await expect(claude.getByRole('button',{name:'Refreshing…',exact:true})).toBeDisabled();
 await expect.poll(()=>held.size).toBe(2);
 held.get('codex-saved')();
 await expect(codex.getByRole('progressbar',{name:'5-hour limit used'})).toHaveAttribute('value',String(beforeManualUsage+5));
 await expect(codex.getByRole('button',{name:'Refresh usage',exact:true})).toBeEnabled();
 await expect(claude.getByRole('button',{name:'Refreshing…',exact:true})).toBeDisabled();
 held.get(fixture.profiles.find(p=>p.label==='Personal').id)();
 await expect(claude.getByRole('alert')).toContainText('Usage could not be refreshed');
 await expect(claude).toContainText('42% used');
 await expect(claude.getByRole('button',{name:'Refresh usage',exact:true})).toBeEnabled();
 await expect(codex.getByRole('alert')).toHaveCount(0);
 assert.equal(fixture.calls.filter(call=>call.method==='RefreshSubscription').length,beforeRefreshes+1,'unexpected refresh target or duplicate request');
 await page.unroute('**/RefreshSubscription');
 const refreshCount = () => fixture.calls.filter(call=>call.method==='RefreshSubscription').length;
 const beforeReopen = refreshCount();
 await page.getByRole('tab',{name:'Appearance',exact:true}).click();
 assert.equal(refreshCount(),beforeReopen);
 await page.getByRole('tab',{name:'Subscriptions',exact:true}).click();
 await expect.poll(refreshCount).toBe(beforeReopen+3);
 await expect(codex.getByRole('progressbar',{name:'5-hour limit used'})).toHaveAttribute('value',String(beforeManualUsage+10));
 storage=await page.evaluate(()=>JSON.stringify(localStorage));assert.ok(!storage.includes('fixture-private-oauth-token'),'token persisted in client storage');
 // Lose a successful Claude Add acknowledgement, then recover by request key.
 let loseAck=true;
 await page.route('**/AddSubscription',async route=>{const response=await route.fetch();if(loseAck){loseAck=false;fixture.completeEnrollment([...fixture.enrollments.values()].find(flow=>flow.label==='Travel').id);await route.abort('failed');}else await route.fulfill({response});});
 await page.getByRole('button',{name:'Add subscription',exact:true}).click();dialog=page.getByRole('dialog');
 await dialog.getByLabel('Provider',{exact:true}).selectOption('claude');await dialog.getByLabel('Account name',{exact:true}).fill('Travel');
 await dialog.getByRole('button',{name:'Continue with Claude',exact:true}).click();
 // The lost acknowledgement is resent with the same request key once the Runner answers (client-core):
 // no error, no reload, one subscription.
 await expect(dialog).toBeHidden();
 await expect(page.getByRole('article',{name:'Travel subscription',exact:true})).toBeVisible();
 const adds=fixture.calls.filter(c=>c.method==='AddSubscription'&&c.body.label==='Travel');
 assert.ok(adds.length>=2&&new Set(adds.map(c=>c.body.requestKey)).size===1,`resent with its request key: ${JSON.stringify(adds.map(c=>c.body.requestKey))}`);
 await expect(page.getByRole('article',{name:'Travel subscription',exact:true})).toHaveCount(1);
 // A fresh page for the steps that follow (they start from the default sign-in method).
 await page.reload();await page.getByRole('button',{name:'Settings',exact:true}).click();
 await expect(page.getByRole('article',{name:'Travel subscription',exact:true})).toHaveCount(1);
 // The recovered request was already done: nothing is left waiting, the next Add starts afresh.
 await page.getByRole('button',{name:'Add subscription',exact:true}).click();dialog=page.getByRole('dialog');
 await expect(dialog.getByLabel('Account name',{exact:true})).toHaveValue('');await dialog.getByRole('button',{name:'Close subscription dialog',exact:true}).click();
 await page.unroute('**/AddSubscription');
 // Explicit cancellation must not register another account.
 await page.getByRole('button',{name:'Add subscription',exact:true}).click();dialog=page.getByRole('dialog');
 await dialog.getByLabel('Provider',{exact:true}).selectOption('codex');await dialog.getByLabel('Account name',{exact:true}).fill('Cancelled');await dialog.getByRole('button',{name:'Continue in your browser',exact:true}).click();
 await expect(dialog.getByText('Finish signing in in your browser',{exact:true})).toBeVisible();await dialog.getByRole('button',{name:'Cancel',exact:true}).click();
 // Cancelling is what the person asked for: the dialog closes, with no dead-end "Sign-in cancelled" screen.
 await expect(dialog).toBeHidden();
 await expect(page.getByRole('article',{name:'Cancelled subscription',exact:true})).toHaveCount(0);
 // A sign-in that ran out of time: plain words, the dialog's normal type scale, the focus on Try again.
 await page.getByRole('button',{name:'Add subscription',exact:true}).click();dialog=page.getByRole('dialog');
 await dialog.getByLabel('Account name',{exact:true}).fill('Slow');await dialog.getByRole('button',{name:'Continue in your browser',exact:true}).click();
 await expect(dialog.getByText('Finish signing in in your browser',{exact:true})).toBeVisible();
 fixture.enrollments.delete(enrollmentOf('Slow').id);
 await expect(dialog.getByText('Sign-in timed out',{exact:true})).toBeVisible();
 await expect(dialog).toContainText('The sign-in took too long and was stopped. Try again when you’re ready.');
 await expect(dialog).not.toContainText('tracked');
 await expect(dialog.getByRole('heading')).toHaveCount(1);
 const titleSize=await dialog.locator('h2').evaluate(node=>parseFloat(getComputedStyle(node).fontSize));assert.ok(titleSize<=16,`dialog title is ${titleSize}px`);
 const statusSize=await dialog.locator('.enrollment-status').evaluate(node=>parseFloat(getComputedStyle(node).fontSize));assert.ok(statusSize<=14,`state line is ${statusSize}px`);
 await expect(dialog.getByRole('button',{name:'Try again',exact:true})).toBeFocused();
 await reviewShot(dialog, {path:'.cache/settings-subscription-expired.png'});
 await dialog.getByRole('button',{name:'Close',exact:true}).click();await expect(dialog).toBeHidden();
 await reviewShot(page, {path:'.cache/settings-subscriptions-added.png',fullPage:true});
 // Settings → Process shows the effective orchestration process, read-only: phases left to right, then role cards.
 const before=fixture.mutations.length;
 await page.getByRole('tab',{name:'Process',exact:true}).click();
 const processView=page.locator('.orchestration-process');
 await expect(processView.getByRole('heading',{name:'Process',exact:true})).toBeVisible();
 await expect(processView.locator('.process-verdict')).toHaveText('Valid · reviewed-team · autonomy 4 · $60 · 10h per mission');
 await expect(processView.locator('.process-phases li')).toHaveText([/plan.*contract \(human\)/,/build.*all_verified \(rule\)/,/integrate.*merged \(check\)/,/accept.*accepted \(human\)/]);
 await expect(processView.getByRole('article',{name:'coordinator role',exact:true})).toContainText('session.spawn:worker');
 await expect(processView.getByRole('article',{name:'verifier role',exact:true})).toContainText("not worker's");
 await expect(processView.getByRole('article',{name:'transition role',exact:true})).toContainText('on timer every 30m');
 await processView.getByRole('combobox',{name:'For workspace'}).selectOption({index:1});
 await expect(processView.locator('.process-layers')).toContainText('api/.lazybox/process.yaml');
 await expect(processView.locator('.process-issues')).toContainText('roles.worker.instructions.file');
 assert.equal(fixture.mutations.length,before,'reading the process changed something');
 assert.ok(await page.locator('.settings-page').evaluate(node=>node.scrollWidth<=node.clientWidth),'the process view overflows horizontally');
 await reviewShot(page, {path:'.cache/settings-process.png',fullPage:true});
 await page.getByRole('button',{name:'Work',exact:true}).click();
 await expect(page.getByRole('textbox',{name:'Message',exact:true})).toHaveValue('draft preserved while editing settings');
 assert.equal(fixture.calls.filter(c=>['OpenSession','OpenAssistant','Apply','CloseSession','StartCommand'].includes(c.method)).length,0,'settings started/stopped an agent or command');
 // A lost acknowledgement is resent with its request key: distinct requests, and no subscription twice.
 assert.equal(new Set(fixture.calls.filter(c=>c.method==='AddSubscription').map(c=>c.body.requestKey)).size,10,'reload/lost acknowledgement duplicated account enrollment');
 assert.equal(new Set(fixture.profiles.map(p=>p.id)).size,fixture.profiles.length,'a subscription was enrolled twice');
 assert.equal(JSON.stringify(fixture.profiles.filter(profile=>!profile.managed)),localAccounts,'Settings modified a local CLI reference');
 await drainPageErrors(errors);assert.equal(errors.length,0,errors.join('\n'));
 // A subscription the provider signed out signs in again from its card, in one click: same account, name and ID, nothing added.
 const signedOut=fixture.profiles.find(profile=>profile.id==='codex-saved'),managedBefore=fixture.profiles.filter(profile=>profile.managed).length;
 const loseSignIn=()=>{signedOut.availability={...signedOut.availability,state:'auth_required',reason:'not_signed_in',observedAtUnixMillis:String(Date.now()+60_000)};};
 await page.route('**/RefreshSubscription',route=>route.fulfill({status:503,contentType:'application/json',body:JSON.stringify({code:'unavailable',message:'Fixture unavailable'})}));
 loseSignIn();
 await page.reload();await page.getByRole('button',{name:'Settings',exact:true}).click();
 codex=page.getByRole('article',{name:'Team Codex subscription',exact:true});
 await expect(codex).toContainText('Signed out by the provider.');await expect(codex).not.toContainText('Add the subscription again');
 await expect(page.getByRole('button',{name:/^Sign in again/})).toHaveCount(1);
 await reviewShot(page, {path:'.cache/settings-sign-in-again.png',fullPage:true});
 const linksBefore=await page.evaluate(()=>window.__signInLinks.length);
 await codex.getByRole('button',{name:'Sign in again: Team Codex',exact:true}).click();dialog=page.getByRole('dialog');
 await expect(dialog.getByRole('heading',{name:'Sign in to Team Codex again',exact:true})).toBeVisible();
 await expect(dialog.getByText('Finish signing in in your browser',{exact:true})).toBeVisible();
 // It names the account first: the browser, which may be signed in to another one, opens only when asked.
 await expect(dialog).toContainText('Sign in as codex-fixture@example.invalid.');
 await expect(dialog).toContainText('switch accounts there first.');
 // Codex has no email link to open elsewhere: the Claude-only way out is not offered.
 await expect(dialog).not.toContainText('Finish in a terminal');
 await expect(dialog.getByRole('button',{name:'Copy link',exact:true})).toBeVisible();
 await page.waitForTimeout(500);assert.equal(await page.evaluate(()=>window.__signInLinks.length),linksBefore,'the sign-in page opened by itself');
 await reviewShot(dialog, {path:'.cache/settings-sign-in-as.png'});
 await dialog.getByRole('button',{name:'Open sign-in page',exact:true}).click();
 await expect.poll(()=>page.evaluate(()=>window.__signInLinks.length)).toBe(linksBefore+1);
 const lastSignIn=()=>[...fixture.enrollments.values()].at(-1);
 assert.equal(lastSignIn().profileId,'codex-saved');
 // Closed and reloaded, the card continues the same sign-in.
 await page.reload();await page.getByRole('button',{name:'Settings',exact:true}).click();
 await codex.getByRole('button',{name:'Continue sign-in: Team Codex',exact:true}).click();
 await expect(dialog.getByRole('heading',{name:'Sign in to Team Codex again',exact:true})).toBeVisible();
 // Another way to sign in, and another try, stay on the same subscription.
 await dialog.getByRole('button',{name:'Use a code instead (for another device)',exact:true}).click();
 await expect(dialog.getByRole('textbox',{name:'Sign-in code',exact:true})).toHaveValue('AUTH-FIXTURE-CODE');
 assert.equal(lastSignIn().profileId,'codex-saved');
 fixture.failEnrollment(lastSignIn().id,'You signed in as other@example.invalid, but this subscription is codex-fixture@example.invalid.','wrong_account');
 await expect(dialog.getByText('That is another account',{exact:true})).toBeVisible();
 await expect(dialog).toContainText('You signed in as other@example.invalid');
 await reviewShot(dialog, {path:'.cache/settings-sign-in-again-wrong-account.png'});
 const failedSignIn=lastSignIn().id;
 await dialog.getByRole('button',{name:'Try again',exact:true}).click();
 await expect.poll(()=>lastSignIn().id!==failedSignIn&&lastSignIn().profileId).toBe('codex-saved');
 await expect(dialog.getByText(/^Finish signing in/)).toBeVisible();
 fixture.completeEnrollment(lastSignIn().id);
 await expect(dialog).toBeHidden();
 await expect(page.getByText('Signed in to Team Codex again',{exact:true})).toBeVisible();
 await expect(codex.getByRole('button',{name:/^Sign in again/})).toHaveCount(0);await expect(codex).not.toContainText('Signed out');
 assert.equal(fixture.profiles.filter(profile=>profile.managed).length,managedBefore,'signing in again added a subscription');
 // A refusal says why and starts nothing: it was signed in again elsewhere meanwhile.
 loseSignIn();await page.reload();await page.getByRole('button',{name:'Settings',exact:true}).click();
 await expect(codex.getByRole('button',{name:'Sign in again: Team Codex',exact:true})).toBeEnabled();
 signedOut.availability.state='available';const startedBefore=fixture.enrollments.size;
 await codex.getByRole('button',{name:'Sign in again: Team Codex',exact:true}).click();
 await expect(dialog.getByRole('alert')).toContainText('still signed in');
 await expect(dialog.getByLabel('Account name',{exact:true})).toHaveCount(0);
 await dialog.getByRole('button',{name:'Close',exact:true}).click();await expect(dialog).toBeHidden();
 assert.equal(fixture.enrollments.size,startedBefore);
 // Claude: only while Claude sign-in in Lazybox is on.
 const personal=fixture.profiles.find(profile=>profile.label==='Personal'),personalWas=personal.availability,claudeSignInWas=fixture.runnerSettings.claudeSubscriptionSignIn;
 personal.availability={...personalWas,state:'auth_required',observedAtUnixMillis:String(Date.now()+60_000)};
 for(const on of [true,false]){
  fixture.runnerSettings.claudeSubscriptionSignIn=on;
  await page.reload();await page.getByRole('button',{name:'Settings',exact:true}).click();
  await expect(claude).toContainText('Signed out by the provider.');
  await expect(claude).toContainText(on?'Automatic switching':'Not used: Claude sign-in in Lazybox is off');
  await expect(claude.getByRole('button',{name:'Sign in again: Personal',exact:true})).toHaveCount(on?1:0);
 }
 personal.availability=personalWas;fixture.runnerSettings.claudeSubscriptionSignIn=claudeSignInWas;
 await page.unroute('**/RefreshSubscription');
 // Ten accounts remain compact and readable; long identities must not widen the page.
 const saved=fixture.profiles.find(profile=>profile.id==='codex-saved');
 for(let index=fixture.profiles.filter(profile=>profile.managed).length;index<10;index++) fixture.profiles.push({...structuredClone(saved),id:`density-${index}`,label:index===9?'A long subscription name for the engineering team':`Account ${index+1}`,availability:{...structuredClone(saved.availability),email:index===9?'long.account.identity@engineering.example.invalid':`account${index+1}@example.invalid`}});
 await page.reload();await page.getByRole('button',{name:'Settings',exact:true}).click();
 await expect(page.locator('.subscription-card')).toHaveCount(10);
 // The Codex group holds the added ones; it lays out like the whole list did.
 const cards=page.locator('.provider-group[data-provider="codex"] .subscription-card');await expect(cards).not.toHaveCount(0);
 const first=await cards.nth(0).boundingBox(),third=await cards.nth(2).boundingBox();
 assert.equal(first.y,third.y,'wide Settings view should fit three accounts per row');
 // Every card is one size, whatever it has to say: a limit and its banner, three windows, one that has reset, or no report.
 const inSeconds=s=>String(Math.floor(Date.now()/1000)+s),window=(name,usedPercent,reset,durationMinutes='10080')=>({name,usedPercent,durationMinutes,resetAt:inSeconds(reset)});
 const sizes=[...fixture.profiles.filter(profile=>profile.managed)];
 const reports=[{state:'available',windows:[window('five_hour',100,7200,'300'),window('model:Fable',21,90000),window('seven_day',11,90000)]},{state:'available',windows:[window('five_hour',93,-600,'300'),window('seven_day',61,90000)]},{state:'unknown',windows:[]}];
 reports.forEach((report,index)=>{sizes[index].availability={...sizes[index].availability,reason:'',resetAt:'0',...report,observedAtUnixMillis:String(Date.now()+60_000)};});
 await page.route('**/RefreshSubscription',route=>route.fulfill({json:fixture.profiles.find(profile=>profile.id===route.request().postDataJSON().profileId)}));
 await page.reload();await page.getByRole('button',{name:'Settings',exact:true}).click();
 await expect(page.locator('#subscriptions-panel .usage-window').filter({hasText:'Weekly · Fable'})).toContainText('21% used');
 await expect(page.locator('#subscriptions-panel .usage-window.is-reset')).toHaveAttribute('title',/^5-hour limit: reset .+\. Refresh for current usage\.$/);
 for(const width of [1440,900]){
  await page.setViewportSize({width,height:1050});
  const heights=await page.locator('#subscriptions-panel .subscription-card').evaluateAll(all=>all.map(card=>Math.round(card.getBoundingClientRect().height)));
  console.log(`subscription cards at ${width}px: ${heights.join(' ')}`);
  assert.equal(new Set(heights).size,1,`subscription cards differ in height at ${width}px: ${heights.join(', ')}`);
 }
 await page.setViewportSize({width:1440,height:1050});
 // Also across providers: one tall Claude card sets every card's height, and gives it back.
 const cardHeights=()=>page.locator('#subscriptions-panel .subscription-card').evaluateAll(all=>all.map(card=>Math.round(card.getBoundingClientRect().height)));
 const tall=fixture.profiles.find(profile=>profile.managed&&profile.provider==='claude'),tallWas=tall.availability;
 const showReport=async report=>{tall.availability={...tallWas,...report,observedAtUnixMillis:String(Date.now()+120_000)};await page.reload();await page.getByRole('button',{name:'Settings',exact:true}).click();await expect(page.locator('.subscription-card')).toHaveCount(10);};
 await showReport({state:'available',windows:[window('five_hour',100,7200,'300'),window('model:Fable',21,90000),window('seven_day',11,90000),window('seven_day_opus',5,90000),window('seven_day_sonnet',6,90000),window('seven_day_oauth_apps',7,90000)]});
 await expect(page.locator('#subscriptions-panel .usage-window').filter({hasText:'Weekly · OAuth apps'})).toBeVisible();
 await expect.poll(async()=>new Set(await cardHeights()).size).toBe(1);
 const grown=(await cardHeights())[0];assert.ok(grown>320,`the tall card is not tall: ${grown}`);
 assert.ok(await page.locator('.provider-group').count()>=2,'two providers are needed to compare');
 await showReport(tallWas);
 // Without a reload: larger text grows every card alike, and normal text gives the height back, with no resize loop.
 await expect.poll(async()=>[...new Set(await cardHeights())]).toEqual([300]);
 await page.evaluate(()=>{window.__resizeLoops=0;window.addEventListener('error',event=>{if(/ResizeObserver loop/.test(event.message))window.__resizeLoops++;});});
 const panel=page.locator('#subscriptions-panel');
 const textScale=await page.evaluate(()=>getComputedStyle(document.querySelector('#subscriptions-panel')).getPropertyValue('--text-scale').trim()||'1');
 await panel.evaluate((node,scale)=>node.style.setProperty('--text-scale',String(Number(scale)*1.5)),textScale);
 await expect.poll(async()=>{const all=await cardHeights();return new Set(all).size===1&&all[0]>=440;}).toBe(true);
 await panel.evaluate(node=>node.style.removeProperty('--text-scale'));
 await expect.poll(async()=>[...new Set(await cardHeights())]).toEqual([300]);
 // One card growing on its own takes every card with it, across providers.
 await page.locator('.provider-group[data-provider="claude"] .subscription-usage').first().evaluate(node=>{const extra=document.createElement('div');extra.id='extra-height';extra.style.height='260px';node.append(extra);});
 await expect.poll(async()=>{const all=await cardHeights();return new Set(all).size===1&&all[0]>400;}).toBe(true);
 await page.evaluate(()=>document.querySelector('#extra-height').remove());
 await expect.poll(async()=>[...new Set(await cardHeights())]).toEqual([300]);
 await page.setViewportSize({width:900,height:1050});await page.setViewportSize({width:1440,height:1050});
 await expect.poll(async()=>new Set(await cardHeights()).size).toBe(1);
 assert.equal(await page.evaluate(()=>window.__resizeLoops),0,'measuring the cards caused a resize loop');
 await expect.poll(async()=>[...new Set(await cardHeights())]).toEqual([300]);
 await reviewShot(page, {path:'.cache/settings-ten-subscriptions.png',fullPage:true});
 await page.setViewportSize({width:480,height:850});
 const narrowFirst=await cards.nth(0).boundingBox(),narrowSecond=await cards.nth(1).boundingBox();
 assert.ok(narrowSecond.y>narrowFirst.y,'narrow Settings view should use one column');
 assert.ok(await page.locator('.settings-page').evaluate(node=>node.scrollWidth<=node.clientWidth),'subscription identities cause horizontal overflow');
 await expect(page.getByRole('article',{name:'A long subscription name for the engineering team subscription',exact:true}).locator('.subscription-email')).toHaveText('long.account.identity@engineering.example.invalid');
 console.log('PASS: Settings enrollment (Codex browser sign-in, a code instead, device codes refused, a busy callback, cancel), signing in again from a signed-out card, per-account refresh, per-account automatic-switching opt-out, subscriptions grouped by provider, retained drafts, and compact ten-account layout with responsive wrapping. Fake authority only; no live login/inference.');
} catch (error) {if(activePage){await reviewShot(activePage, {path:'.cache/settings-test-failure.png',fullPage:true});console.error(error);if(await activePage.locator('.subscription-dialog').count())console.error((await activePage.locator('.subscription-dialog').innerText()).slice(0,1500));}throw error;} finally {await browser?.close();await server.close();await fixture.close();}
