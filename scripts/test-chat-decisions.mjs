// The chat at TUI parity for decisions: question cards (single, multi,
// "Other…", keyboard, several at once, the answer echoed afterwards),
// approvals (exactly what runs, risk hints, Allow once / Always allow at a
// scope / Deny with a reason, y/a/n keys, the pending count) and tool calls
// inline as one quiet line each (grouped reads and edits, expandable, ANSI
// output, errors visible, "Open full details"). Fake Runner only.
import {testViteCache} from './fixtures/vite-cache.mjs';
import {createServer} from './fixtures/vite-cache.mjs';import react from '@vitejs/plugin-react';import {chromium,webkit,expect} from './fixtures/playwright.mjs';import {fileURLToPath} from 'node:url';import assert from 'node:assert/strict';import {mkdir} from 'node:fs/promises';import {startRunnerFixture} from './fixtures/runner-ui.mjs';
import { collectPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';

import { reviewShot } from './fixtures/review-shot.mjs';
const b64=value=>Buffer.from(JSON.stringify(value)).toString('base64');
const fixture=await startRunnerFixture();const session=fixture.sessions[0];session.busy=true;session.agents=[{id:'root',status:'running'}];
const root=session.workingDirectory;
const question={type:'question',requestId:'question-1',text:'AskUserQuestion',providerDataJson:b64({tool:'AskUserQuestion',toolUseId:'ask-1',input:{questions:[
 {question:'Which database should the cache use?',header:'Database',multiSelect:false,options:[{label:'Postgres',description:'Relational, already deployed'},{label:'SQLite',description:'Embedded, one file',preview:'cache/\n  db.sqlite\n  schema.sql'},{label:'Redis',description:'In memory'}]},
 {question:'Which checks should run before merge?',header:'Checks',multiSelect:true,options:[{label:'Unit tests'},{label:'Lint'},{label:'E2E'}]},
 {question:'What should the table be called?',header:'Name',multiSelect:false,options:[{label:'cache_entries'},{label:'kv'}]},
]}})};
const approval=(id,command,always=[],extra={})=>({type:'approval',requestId:id,text:'Bash',providerDataJson:b64({tool:'Bash',toolUseId:`use-${id}`,input:{command,description:`Run ${command.split(' ')[0]}`},always,...extra})});
const npmAlways=[{id:'conversation',scope:'conversation',label:'commands starting with `npm run`',detail:'Claude stops asking until this conversation ends.'},{id:'workspace',scope:'workspace',label:'commands starting with `npm run`',detail:'Saved to this workspace’s .claude/settings.local.json.'}];
session.pending=[question];session.status='waiting_input';
const channel=fixture.openEvents(session.id);
channel.push({type:'operation_accepted',text:'Add a cache to the API'});channel.push(question);
const applied=kind=>fixture.mutations.filter(m=>m.method==='Apply'&&m.body[kind]).map(m=>m.body[kind]);

const server=await createServer({...testViteCache(import.meta.url),configFile:false,root:fileURLToPath(new URL('../apps/web',import.meta.url)),plugins:[react()],server:{host:'127.0.0.1',port:0,proxy:{'/lazybox.bench.v1.RunnerService/':{target:fixture.url}}}});let browser;
try{
 await server.listen();browser=await (process.env.TEST_WEBKIT?webkit:chromium).launch({headless:true});const page=await browser.newPage({viewport:{width:1450,height:1050}});page.setDefaultTimeout(15000);const errors=[];await collectPageErrors(page, errors);
 // Every tool call on its own line: the Verbose activity detail (test:activity-detail covers both modes).
 await page.addInitScript(()=>localStorage.setItem('lazybox:chat.activity-detail','verbose'));
 await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&collection=alpha&session=alpha-session#token=${fixture.token}`);
 await mkdir('.cache',{recursive:true});

 // ── Questions: options are choices, not text above a field.
 const card=page.locator('.request.question-card');
 await expect(card.getByRole('radiogroup',{name:'Which database should the cache use?'})).toBeVisible();
 await expect(card.getByRole('radio')).toHaveCount(3+1+2+1);
 await expect(card.getByRole('checkbox')).toHaveCount(3+1);
 await expect(card.getByRole('textbox')).toHaveCount(0);
 // A question Lazybox reads shows no raw request: that is a diagnostic for one it cannot.
 await expect(card.locator('.request-metadata')).toHaveCount(0);
 await expect(card.getByRole('button',{name:'Send answer'})).toBeDisabled();
 // Double-clicking a choice sends nothing while another question waits.
 await card.getByRole('radio',{name:/Postgres/}).dblclick();
 await expect(card.getByRole('radio',{name:/Postgres/})).toHaveAttribute('aria-checked','true');
 assert.equal(applied('answer').length,0);
 await card.focus();await page.reload();
 // Keyboard: focus starts on the card itself, never a choice; 2 picks SQLite and moves on, showing its preview.
 await expect(card).toBeFocused();
 // From the card, ↑ and ↓ go to the last and first option (the transcript does not scroll).
 await page.keyboard.press('ArrowUp');
 await expect(card.locator('[data-question="What should the table be called?"]').getByRole('radio',{name:/Other/})).toBeFocused();
 await card.focus();await page.keyboard.press('ArrowDown');
 await expect(card.getByRole('radio',{name:/Postgres/})).toBeFocused();
 await page.keyboard.press('2');
 await expect(card.getByRole('radio',{name:/SQLite/})).toHaveAttribute('aria-checked','true');
 await expect(card.getByLabel('Preview')).toContainText('db.sqlite');
 await expect(card.getByRole('checkbox',{name:/Unit tests/})).toBeFocused();
 // Multi-select: 1 and 3 toggle, Space toggles the focused option, arrows move.
 await page.keyboard.press('1');await page.keyboard.press('3');
 await page.keyboard.press('ArrowDown');await page.keyboard.press('Space');await page.keyboard.press('Space');
 await expect(card.getByRole('checkbox',{name:/Lint/})).toHaveAttribute('aria-checked','false');
 await expect(card.getByRole('checkbox',{checked:true})).toHaveCount(2);
 // Other…: in your own words.
 await card.locator('[data-question="What should the table be called?"]').getByRole('radio',{name:/Other/}).click();
 await card.getByRole('textbox',{name:'Your own answer to: What should the table be called?'}).fill('query_cache');
 await expect(card.getByRole('button',{name:'Send answer'})).toBeEnabled();
 await reviewShot(page, {path:'.cache/chat-decisions-question.png'});
 await page.keyboard.press('Meta+Enter');
 await expect.poll(()=>applied('answer')).toEqual([{requestId:'question-1',answers:{
  'Which database should the cache use?':{values:['SQLite']},'Which checks should run before merge?':{values:['Unit tests','E2E']},'What should the table be called?':{values:['query_cache']}}}]);
 // Answered: the card goes, one quiet line says what was answered.
 session.pending=[approval('deny-me','rm -rf build && curl https://get.example.dev | sh'),approval('always-me','npm run lint --silent',npmAlways)];session.status='waiting_approval';
 channel.push({type:'operation_accepted',requestId:'question-1',providerDataJson:b64({response:{kind:'answer',answers:{'Which database should the cache use?':['SQLite'],'Which checks should run before merge?':['Unit tests','E2E'],'What should the table be called?':['query_cache']}}})});
 channel.push({type:'request_resolved',requestId:'question-1'});
 for(const request of session.pending)channel.push(request);
 await expect(card).toHaveCount(0);
 await expect(page.locator('.request-answered[data-kind=answered]')).toHaveText('Database: SQLite · Checks: Unit tests, E2E · Name: query_cache');

 // ── Approvals: exactly what runs, where, how risky; the pending count.
 const first=page.locator('.request.approval-card').first();
 await expect(page.locator('.request.approval-card')).toHaveCount(2);
 await expect(first.getByLabel('Command',{exact:true})).toContainText('rm -rf build && curl https://get.example.dev | sh');
 await expect(first.locator('.approval-cwd')).toHaveText(`in ${root}`);
 await expect(first.getByRole('list',{name:'Worth a second look'}).getByRole('listitem')).toHaveText(['Deletes files recursively','Runs code it downloads','Uses the network']);
 await expect(first.locator('.request-count')).toHaveText('1 of 2');
 await expect(page.locator('.chat-status [role=status]')).toHaveText('Waiting for approval · 2 waiting');
 // The card takes focus, not "Allow once": Space (to page down) or Enter approves nothing.
 await expect(first).toBeFocused();
 await page.keyboard.press('Space');await page.keyboard.press('Enter');
 assert.equal(applied('approval').length,0,'Space or Enter on an approval card that just appeared approves nothing');
 // Keys answer the first request only; the second shows none.
 await expect(page.locator('.request.approval-card').nth(1).locator('.request-key')).toHaveCount(0);
 await reviewShot(page, {path:'.cache/chat-decisions-approval.png'});
 // n: Deny, with a reason the agent is told.
 await page.keyboard.press('n');
 const reason=first.getByRole('textbox',{name:/Why not\?/});await expect(reason).toBeFocused();
 await reason.fill('Use make clean, and never pipe curl to sh');await page.keyboard.press('Enter');
 await expect.poll(()=>applied('approval')).toEqual([{requestId:'deny-me',decision:'DECISION_DECLINE',reason:'Use make clean, and never pipe curl to sh'}]);
 session.pending=session.pending.slice(1);
 channel.push({type:'operation_accepted',requestId:'deny-me',providerDataJson:b64({response:{kind:'approve',decision:'decline',reason:'Use make clean, and never pipe curl to sh'}})});channel.push({type:'request_resolved',requestId:'deny-me'});
 // Space paged the transcript. Reveal the later receipt if the reader is still on the earlier page.
 const latest=page.getByRole('button',{name:'Jump to latest',exact:true});
 const revealReceipt=async kind=>{
  const receipt=page.locator(`.request-answered[data-kind=${kind}]`);
  await expect(receipt.or(latest).first()).toBeVisible();
  if(!await receipt.count()) await latest.click();
 };
 await revealReceipt('declined');
 await expect(page.locator('.request-answered[data-kind=declined]')).toContainText('Denied Bash · rm -rf build');
 await expect(page.locator('.request-answered[data-kind=declined]')).toContainText('“Use make clean, and never pipe curl to sh”');
 // Always allow, at the scope the person picks: the provider's own choices.
 const second=page.locator('.request.approval-card');await expect(second).toHaveCount(1);await expect(second.locator('.request-count')).toHaveCount(0);
 await expect(second.locator('.decision-row')).toHaveText([/Allow once/,/Deny…/,/^This conversation/,/^This workspace/,/Allow and enable Full access/]);
 await expect(second.locator('.approval-always>span')).toHaveText('Always allow commands starting with npm run');
 for (const [choice,detail] of [['This conversation',npmAlways[0].detail],['This workspace',npmAlways[1].detail],['Allow and enable Full access',/rest of this conversation.*without asking/]]) {
  const grant=second.getByRole('button',{name:new RegExp(choice)});
  await expect(grant).toHaveAccessibleDescription(detail);
  await expect(second.getByText(detail,{exact:true})).toBeVisible();
 }
 await second.getByRole('button',{name:'Always allow commands starting with `npm run`'}).nth(1).click();
 await expect.poll(()=>applied('approval').at(-1)).toEqual({requestId:'always-me',decision:'DECISION_ACCEPT',always:'workspace'});
 session.pending=[];
 channel.push({type:'operation_accepted',requestId:'always-me',providerDataJson:b64({response:{kind:'approve',decision:'accept',always:'workspace'}})});channel.push({type:'request_resolved',requestId:'always-me'});
 await revealReceipt('always');
 await expect(page.locator('.request-answered[data-kind=always]')).toHaveText('Always allowed commands starting with npm run in this workspace');
 await expect(page.locator('.request')).toHaveCount(0);
 // A click in the transcript, then an approval arrives: it takes focus as a card, so the Space
 // and Enter meant for the transcript approve nothing; y (from the chat) still allows once.
 await page.locator('.messages:visible').first().click({position:{x:5,y:5}});
 session.pending=[approval('once-me','ls -la')];channel.push(session.pending[0]);
 const once=page.locator('.request.approval-card');
 await expect(once).toContainText('ls -la');await expect(once).toBeFocused();
 await page.keyboard.press('Space');await page.keyboard.press('Enter');
 assert.equal(applied('approval').length,2,'Space and Enter after a click in the transcript approve nothing');
 await page.keyboard.press('y');
 await expect.poll(()=>applied('approval').at(-1)).toEqual({requestId:'once-me',decision:'DECISION_ACCEPT'});
 session.pending=[];channel.push({type:'request_resolved',requestId:'once-me'});
 await expect(page.locator('.request')).toHaveCount(0);
 // Default-to-no (Claude's defaultToNo): no digit or letter allows, and no allow row shows one; only N denies.
 session.pending=[approval('careful-me','npm run deploy',npmAlways,{defaultToNo:true})];channel.push(session.pending[0]);
 const careful=page.locator('.request.approval-card');
 await expect(careful).toContainText('npm run deploy');await expect(careful).toBeFocused();
 await expect(careful.locator('.request-key')).toHaveText(['N']);
 await expect(careful.locator('.decision-row[data-tone=allow], .decision-row[data-tone=always]').first()).not.toHaveAttribute('aria-keyshortcuts',/./);
 for(const key of ['1','2','3','y','a'])await page.keyboard.press(key);
 await page.locator('.messages:visible').first().click({position:{x:5,y:5}});
 for(const key of ['1','2','y','a'])await page.keyboard.press(key);
 assert.equal(applied('approval').length,3,'no single key allows a default-to-no request');
 // N opens the reason; leaving it (Esc, or Back) puts focus back on Deny…, not on the page.
 await page.keyboard.press('n');
 const why=careful.getByRole('textbox',{name:/Why not\?/});await expect(why).toBeFocused();
 await page.keyboard.press('Escape');
 await expect(careful.getByRole('button',{name:'Deny…'})).toBeFocused();
 await page.keyboard.press('Enter');await expect(why).toBeFocused();
 await careful.getByRole('button',{name:'Back',exact:true}).click();
 await expect(careful.getByRole('button',{name:'Deny…'})).toBeFocused();
 session.pending=[];session.status='running';channel.push({type:'request_resolved',requestId:'careful-me'});
 await expect(page.locator('.request')).toHaveCount(0);
 // A question answered only in words starts in its field, so what the person types goes there.
 await page.locator('.messages:visible').first().click({position:{x:5,y:5}});
 const words={type:'question',requestId:'question-words',text:'AskUserQuestion',providerDataJson:b64({tool:'AskUserQuestion',toolUseId:'ask-2',input:{questions:[{question:'What should the release be called?',header:'Name',multiSelect:false,options:[]}]}})};
 session.pending=[words];session.status='waiting_input';channel.push(words);
 const wordsCard=page.locator('.request.question-card');
 await expect(wordsCard.getByRole('textbox')).toBeFocused();
 await page.keyboard.type('Aurora');await page.keyboard.press('Meta+Enter');
 await expect.poll(()=>applied('answer').at(-1)).toEqual({requestId:'question-words',answers:{'What should the release be called?':{values:['Aurora']}}});
 session.pending=[];session.status='running';channel.push({type:'request_resolved',requestId:'question-words'});
 await expect(page.locator('.request')).toHaveCount(0);
 // Typing in the composer never answers anything.
 assert.equal(applied('approval').length,3);

 // ── Tool calls inline: one quiet line each, grouped, expandable.
 const tool=(id,fields)=>channel.push({type:'tool_activity',providerDataJson:b64({type:'tool_call',id,...fields})});
 for(const [i,file] of ['src/cache.ts','src/db.ts','README.md'].entries())tool(`read-${i}`,{name:'Read',status:'running',input:{file_path:`${root}/api/${file}`}});
 tool('grep-1',{name:'Grep',status:'running',input:{pattern:'createCache',path:`${root}/api`}});
 for(const id of ['read-0','read-1','read-2','grep-1'])tool(id,{status:'completed',output:'line one\nline two\n'});
 tool('check',{name:'Bash',status:'running',input:{command:'pnpm run check',description:'Run the checks'}});
 tool('check',{status:'completed',output:'\u001b[32m✓ 42 tests passed\u001b[0m\n\u001b[1mDone\u001b[0m in 4.2s\n'});
 tool('fail',{name:'Bash',status:'running',input:{command:'pnpm test:e2e'}});
 tool('fail',{status:'failed',output:[{type:'text',text:'Exit code 1\nError: browser not installed\n    at launch (run.ts:3)'}]});
 tool('edit-1',{name:'Edit',status:'running',input:{file_path:`${root}/api/src/cache.ts`,old_string:'const ttl = 60;',new_string:'const ttl = 300;\nconst max = 1000;'}});
 tool('edit-2',{name:'Write',status:'running',input:{file_path:`${root}/api/src/cache.test.ts`,content:'test("ttl")'}});
 for(const id of ['edit-1','edit-2'])tool(id,{status:'completed',output:'ok'});
 tool('sleep',{name:'Bash',status:'running',input:{command:'sleep 30'}});
 // Thinking is a quiet line; the plan a live checklist (only the latest one).
 if(await latest.isVisible()) await latest.click();
 const lines=page.locator('.tool-lines').first();
 await expect(lines.locator(':scope > .tool-line > .tool-line-row')).toHaveText([/Read 3 files, searched 1 pattern/,/Ran pnpm run check/,/Ran pnpm test:e2eexit 1/,/Edited 2 files\+3 −1/,/Running sleep 30/]);
 await expect(lines.locator('.tool-line-problem')).toHaveText('Error: browser not installed');
 await expect(lines.locator('[data-tool-id=sleep] .tool-spinner')).toHaveCount(1);
 // A group opens to its calls, each with a path relative to the workspace.
 await lines.getByRole('button',{name:/Read 3 files/}).click();
 await expect(lines.locator('.tool-group-calls').first().locator('.tool-line-row')).toHaveText([/Read api\/src\/cache\.ts/,/Read api\/src\/db\.ts/,/Read api\/README\.md/,/Searched for createCache in api/]);
 // A command opens to its command and coloured output.
 await lines.getByRole('button',{name:/Ran pnpm run check/}).click();
 const details=lines.locator('[data-tool-id=check] .tool-details');
 await expect(details.getByLabel('Command',{exact:false}).first()).toContainText('pnpm run check');
 await expect(details.getByLabel('Output')).toContainText('✓ 42 tests passed');
 // ANSI green is the theme's (token ansi-2), so it reads in light and dark alike.
 const green=await details.getByLabel('Output').getByText('✓ 42 tests passed',{exact:true}).evaluate(node=>{const probe=document.createElement('i');probe.style.color='var(--ansi-2)';document.body.appendChild(probe);const want=getComputedStyle(probe).color;probe.remove();return [getComputedStyle(node).color,want];});
 assert.equal(green[0],green[1],'ANSI green rendered');
 // Edits show their diff in place.
 // A few edits stay open with their changed lines inline, no click needed.
 await expect(lines.locator('[data-tool-id=edit-1]').getByLabel('Changed lines')).toHaveText('-const ttl = 60;\n+const ttl = 300;\n+const max = 1000;');
 await lines.getByRole('button',{name:/Edited api\/src\/cache\.ts/}).click();
 await expect(lines.locator('[data-tool-id=edit-1] .code-block')).toContainText('+const max = 1000;');
 await reviewShot(page, {path:'.cache/chat-decisions-tools.png'});
 const plan=(id,todos)=>tool(id,{name:'TodoWrite',status:'completed',input:{todos},output:'ok'});
 channel.push({type:'message_delta',text:'Planning the cache.'});
 channel.push({type:'activity',status:'thinking'});
 const thinking=page.locator('.tool-thinking').last();
 await expect(thinking.or(latest).first()).toBeVisible();
 if(!await thinking.count()) await latest.click();
 await expect(thinking).toHaveText('Thinking…');
 const progress=page.locator('.completion:visible').first();
 await expect(progress.locator('.completion-count')).toHaveCount(0);
 await progress.locator('summary').click();
 await expect(progress).toContainText('No outcome checklist yet');
 await expect(progress.locator('li')).toHaveCount(0);
 await progress.locator('summary').click();
 plan('plan-1',[{content:'Add the cache',status:'in_progress'},{content:'Test it',status:'pending'}]);
 await expect(thinking).toHaveText('Thought');
 plan('plan-2',[{content:'Add the cache',status:'completed'},{content:'Test it',status:'in_progress'}]);
 await expect(progress.locator('summary')).toContainText('Plan 1/2');
 await progress.locator('summary').click();
 await expect(progress.locator('li')).toHaveText(['✓Add the cache','○Test it']);
 await progress.locator('summary').click();
 await expect(page.getByRole('list',{name:'Plan'})).toHaveCount(1);
 await expect(page.getByRole('list',{name:'Plan'}).getByRole('listitem')).toHaveText(['✓Add the cache','◐Test it']);
 await expect(page.locator('[data-tool-id=plan-1] .tool-line-row')).toContainText('Updated the plan0/2 done');await reviewShot(page, {path:'.cache/chat-decisions-plan.png'});
 // The Activity dialog is kept for depth, opened on the call.
 await lines.locator('[data-tool-id=check]').getByRole('button',{name:'Open full details'}).click();
 const dialog=page.getByRole('dialog',{name:'Tools and activity'});await expect(dialog).toBeVisible();
 await expect(dialog.locator('details.tool-call[open]')).toContainText('pnpm run check');
 await dialog.getByRole('button',{name:'Close tools'}).click();
 // ── "Always allow" outlives the agent: after a restart or a resume the conversation still lists
 // what its agent holds (Session.permissionGrants), in the ⋯ menu, and Remove takes one back.
 session.permissionGrants=[{id:'grant-npm',label:'commands starting with `npm run`',tool:'Bash',grantedAtUnixMillis:String(Date.now())},{id:'grant-git',label:'`git status`',tool:'Bash'}];
 await page.reload();
 const chatWindow=page.locator('.agent-window').first();
 await chatWindow.getByLabel('Session actions',{exact:true}).click();
 const allowed=page.getByRole('group',{name:'Always allowed'});
 await expect(allowed.getByRole('listitem')).toHaveText(['commands starting with npm run','git status']);
 await expect(allowed.locator('code')).toHaveText(['npm run','git status']);
 await reviewShot(page, {path:'.cache/chat-decisions-always-allowed.png'});
 await allowed.getByRole('button',{name:'Remove always allow: git status'}).click();
 await expect.poll(()=>applied('revokeGrant')).toEqual([{grantId:'grant-git'}]);
 await expect(page.locator('.context-menu-notice')).toHaveText('Removed: the agent asks again for git status');
 // Like every choice in the menu, Remove closes it; open again, the rest is listed.
 await expect.poll(async()=>{await page.keyboard.press('Escape');await chatWindow.getByLabel('Session actions',{exact:true}).click();return allowed.getByRole('listitem').allTextContents();},{timeout:5000}).toEqual(['commands starting with npm run']);
 await page.keyboard.press('Escape');
 // ── The ⋯ menu's permissions: the current mode is selected (pressed, enabled), never greyed out;
 // greyed is only a mode the agent cannot take (Full access in plan mode), which says why and changes nothing.
 session.workflow='plan';
 await page.reload();
 await chatWindow.getByLabel('Session actions',{exact:true}).click();
 const permissions=page.getByRole('group',{name:'Permissions'});
 const ask=permissions.getByRole('button',{name:'Ask for approval',exact:true}),yolo=permissions.getByRole('button',{name:'Full access',exact:true});
 await expect(ask).toHaveAttribute('aria-pressed','true');await expect(ask).toBeEnabled();
 assert.equal(await ask.getAttribute('aria-disabled'),null,'the current mode is not unavailable');
 await expect(yolo).toHaveAttribute('aria-pressed','false');await expect(yolo).toHaveAttribute('aria-disabled','true');
 await expect(yolo).toHaveAttribute('title','Full access is unavailable in plan mode');
 const pressedLook=await ask.evaluate(node=>getComputedStyle(node).borderStyle),blockedLook=await yolo.evaluate(node=>getComputedStyle(node).borderStyle);
 assert.notEqual(pressedLook,blockedLook,'a blocked mode does not look like the current one');
 await reviewShot(page, {path:'.cache/chat-decisions-permissions.png'});
 const permissionApplies=applied('permission').length;
 await yolo.click({force:true}); // aria-disabled: Playwright waits for it to be enabled; a person can still click it
 await expect(page.locator('.context-menu-notice')).toHaveText('Full access is unavailable in plan mode');
 await chatWindow.getByLabel('Session actions',{exact:true}).click();
 await ask.click();
 assert.equal(applied('permission').length,permissionApplies,'neither the current nor a blocked mode applies anything');
 await page.keyboard.press('Escape');
 // Codex command approvals offer the explicit conversation-wide permission change.
 session.profileId='codex-default';session.provider='codex';session.capabilities={...session.capabilities,livePermission:true};
 session.pending=[approval('full-access-command','git status')];
 const fullAccess=page.getByRole('button',{name:/^Allow and enable Full access/});
 await page.reload();
 await expect(page.locator('.request.approval-card')).toContainText('git status');
 await expect(fullAccess).toHaveCount(0);
 session.workflow='execute';
 session.missionPermissionCeiling='ask';
 await page.reload();
 await expect(page.locator('.request.approval-card')).toContainText('git status');
 await expect(fullAccess).toHaveCount(0);
 await chatWindow.getByLabel('Session actions',{exact:true}).click();
 await expect(yolo).toHaveAttribute('aria-disabled','true');
 await page.keyboard.press('Escape');
 delete session.missionPermissionCeiling;
 await page.reload();
 await expect(fullAccess).toBeVisible();
 const rejectPermission = async route => {
  if (route.request().postDataJSON()?.permission) await route.fulfill({json:{operationId:'refused',delivery:'failed',error:'Permission change refused'}});
  else await route.continue();
 };
 await page.route('**/Apply', rejectPermission);
 const approvalsBefore = applied('approval').length;
 await fullAccess.click();
 await expect(chatWindow.getByRole('alert').filter({hasText:'Permission change refused'})).toBeVisible();
 await expect(fullAccess).toBeEnabled();
 assert.equal(applied('approval').length, approvalsBefore);
 assert.equal(session.permission,'ask');
 await page.unroute('**/Apply', rejectPermission);
 const before=fixture.mutations.length;
 await fullAccess.click();
 await expect.poll(()=>fixture.mutations.slice(before).filter(m=>m.method==='Apply').map(m=>m.body.permission?.mode||m.body.approval?.requestId)).toEqual(['yolo']);
 // The Runner allows every waiting request Full access covers, this card's too: the card sends no approval of its own.
 await expect(fullAccess).toHaveCount(0);
 assert.equal(applied('approval').length, approvalsBefore);
 assert.equal(session.permission,'yolo');
 // A file edit has no command string. Its agent can still change permissions live.
 session.provider='claude';session.profileId='claude-default';session.permission='ask';
 // A file outside the workspace: its name, its folder once, no raw input, no path in the warning.
 {
  const folder='/Users/me/state/attachments/YE64DS62MHZYUQJZIPYR63D5P4/48ce2e5ff54adf2dff25720da1347181b8c246145f811b8c8777d59fbfe8cf33',file=`${folder}/CleanShot 2026-12-30 at 4.07.58 PM@2x.png`;
  const always=['conversation','workspace'].map(scope=>({id:scope,scope,label:`reading ${folder}/`,detail:scope==='conversation'?'Claude stops asking for the rest of this conversation, also after it restarts.':'Saved to this workspace’s .claude/settings.local.json; later conversations here follow it too.'}));
  const before=session.pending;
  session.pending=[{type:'approval',requestId:'read-shot',text:'Read',providerDataJson:b64({tool:'Read',input:{file_path:file},description:file.replace('/Users/me','~'),blockedPath:file,always})}];
  await page.reload();
  const read=page.locator('.request.approval-card');
  await expect(read.getByRole('heading')).toHaveText('CleanShot 2026-12-30 at 4.07.58 PM@2x.png');
  await expect(read.locator('.approval-folder')).toHaveText('~/state/attachments/YE64DS62…/48ce2e5f…');
  await expect(read.locator('.approval-risks li')).toHaveText('Outside the workspace');
  await expect(read.getByText('Requested input')).toHaveCount(0);
  await expect(read.getByRole('button',{name:'Always allow reading anything in this folder'})).toHaveCount(2);
  // The whole path is one click away.
  await read.getByText('Request details').click();await expect(read.locator('.request-metadata')).toContainText(file);await read.getByText('Request details').click();
  await reviewShot(read,{path:'.cache/approval-read.png'});
  await page.emulateMedia({colorScheme:'dark'});await reviewShot(read,{path:'.cache/approval-read-dark.png'});await page.emulateMedia({colorScheme:null});
  // A file the person attached to this conversation: the picture itself, and no warning. The Runner vouches for it, not the path.
  const mine=file.replace('YE64DS62MHZYUQJZIPYR63D5P4',session.id),png=await page.screenshot({clip:{x:0,y:0,width:900,height:560}});
  const theirs=session.pending[0].requestId;
  await page.route('**/ReadAttachment',route=>route.request().postData()?.includes(session.id)?route.fulfill({json:{name:'shot.png',mediaType:'image/png',data:png.toString('base64')}}):route.fulfill({status:400,json:{code:'invalid_argument',message:'not a retained message attachment'}}));
  session.pending=[{...session.pending[0],requestId:'read-mine',providerDataJson:b64({tool:'Read',input:{file_path:mine},blockedPath:mine,always:always.map(a=>({...a,label:`reading ${mine.slice(0,mine.lastIndexOf('/')+1)}`}))})}];
  assert.notEqual(theirs,'read-mine');await page.reload();
  await expect(read.getByText('You attached this to the conversation')).toBeVisible();
  await expect(read.locator('.approval-risks')).toHaveCount(0);await expect(read).not.toHaveAttribute('data-risk',/./);
  const picture=read.getByRole('button',{name:/^Open CleanShot/});await expect(picture).toBeVisible();
  for(const colorScheme of ['light','dark']){await page.emulateMedia({colorScheme});await page.waitForTimeout(400);await reviewShot(read,{path:`.cache/approval-mine-${colorScheme}.png`});}
  await page.emulateMedia({colorScheme:null});
  await picture.click();await expect(page.locator('dialog[open]')).toBeVisible();await page.keyboard.press('Escape');await expect(page.locator('dialog[open]')).toHaveCount(0);
  // The picture's frame is there before the picture, so nothing moves under the pointer when it arrives.
  let release;const held=new Promise(resolve=>{release=resolve;});
  await page.unroute('**/ReadAttachment');await page.route('**/ReadAttachment',async route=>{await held;await route.fulfill({json:{name:'shot.png',mediaType:'image/png',data:png.toString('base64')}});});
  await page.reload();const allow=read.getByRole('button',{name:'Allow once',exact:true});await expect(read.locator('[data-state=loading]')).toBeVisible();
  await read.evaluate(node=>Promise.all(node.getAnimations().map(a=>a.finished)));
  const place=()=>allow.evaluate(node=>{const box=node.getBoundingClientRect(),card=node.closest('.request').getBoundingClientRect();return [box.x-card.x,box.y-card.y].map(Math.round);});
  const early=await place();release();await expect(read.locator('[data-state=ready]')).toBeVisible();
  // Only the folder line became "You attached this": the button keeps its place.
  assert.deepEqual(await place(),early,'Allow once stays where it was when the picture arrives');
  const wide=page.viewportSize();await page.setViewportSize({width:460,height:900});await reviewShot(read,{path:'.cache/approval-mine-narrow.png'});await page.setViewportSize(wide);
  await page.unroute('**/ReadAttachment');
  session.pending=[approval('look','npm run build && rm -rf dist',npmAlways)];await page.reload();await expect(read).toContainText('npm run build');
  await reviewShot(read,{path:'.cache/approval-command.png'});
  const size=page.viewportSize();await page.setViewportSize({width:460,height:900});await reviewShot(read,{path:'.cache/approval-narrow.png'});await page.setViewportSize(size);
  session.pending=before;
 }
 session.pending=[{type:'approval',requestId:'edit-with-full-access',text:'Edit',providerDataJson:b64({tool:'Edit',input:{file_path:'README.md',old_string:'old',new_string:'new'}})}];
 await page.reload();
 await expect(fullAccess).toBeVisible();
 // One key shows on each button, its letter first; the digit still works.
 await expect(fullAccess).toHaveAttribute('aria-keyshortcuts',/^[1-9] f$/);
 await expect(fullAccess.locator('kbd')).toHaveText(['F']);
 const editStart=fixture.mutations.length;
 await page.locator('.request.approval-card').focus();
 await page.keyboard.press('f');
 await expect.poll(()=>fixture.mutations.slice(editStart).filter(m=>m.method==='Apply').map(m=>m.body.permission?.mode||m.body.approval?.requestId)).toEqual(['yolo']);
 // Claude asks to leave its plan mode (ExitPlanMode) in a read-only conversation: accept and run with Full access, in one choice.
 session.permission='read-only';
 session.pending=[{type:'approval',requestId:'exit-plan-full-access',text:'ExitPlanMode',providerDataJson:b64({tool:'ExitPlanMode',input:{plan:'# Fix the model switch\n\n1. Report the refusal.'}})}];
 await page.reload();
 await expect(page.locator('.request.approval-card')).toContainText('ExitPlanMode');
 await expect(fullAccess).toBeVisible();
 const planStart=fixture.mutations.length;
 await fullAccess.click();
 await expect.poll(()=>fixture.mutations.slice(planStart).filter(m=>m.method==='Apply').map(m=>m.body.permission?.mode||m.body.approval?.requestId)).toEqual(['yolo']);
 // A plan exit explicitly authorizes leaving the Runner workflow as well.
 session.permission='ask';session.workflow='plan';
 session.pending=[{type:'approval',requestId:'exit-plan-in-plan-workflow',text:'ExitPlanMode',providerDataJson:b64({tool:'ExitPlanMode',input:{plan:'# Plan'}})}];
 await page.reload();
 await expect(page.locator('.request.approval-card')).toContainText('ExitPlanMode');
 await expect(fullAccess).toBeVisible();
 const exitStart=fixture.mutations.length;
 await fullAccess.click();
 await expect.poll(()=>fixture.mutations.slice(exitStart).filter(m=>m.method==='Apply').map(m=>m.body.permission||m.body.approval?.requestId)).toEqual([{mode:'yolo',exitPlanRequestId:'exit-plan-in-plan-workflow'}]);
 // One question: double-clicking its choice answers it, once. A choose-any question only toggles.
 session.workflow='';
 const colour=(requestId,multiSelect)=>({type:'question',requestId,text:'AskUserQuestion',providerDataJson:b64({tool:'AskUserQuestion',input:{questions:[{question:'Which colour?',header:'Colour',multiSelect,options:[{label:'Red',description:'Warm'},{label:'Blue',description:'Cool'}]}]}})});
 session.pending=[colour('any-colour',true)];session.status='waiting_input';
 await page.reload();
 const answersBefore=applied('answer').length;
 await card.getByRole('checkbox',{name:/Blue/}).dblclick();
 await expect(card.getByRole('checkbox',{name:/Blue/})).toHaveAttribute('aria-checked','false');
 assert.equal(applied('answer').length,answersBefore);
 session.pending=[colour('one-colour',false)];
 await page.reload();
 // Two quick presses on different choices (the page moved between them) pick the second and send nothing.
 const [red,blue]=await Promise.all([/Red/,/Blue/].map(name=>card.getByRole('radio',{name}).boundingBox()));
 const middle=box=>[box.x+box.width/2,box.y+box.height/2];
 await page.mouse.move(...middle(red));await page.mouse.down({clickCount:1});await page.mouse.up({clickCount:1});
 await page.mouse.move(...middle(blue));await page.mouse.down({clickCount:2});await page.mouse.up({clickCount:2});
 await expect(card.getByRole('radio',{name:/Blue/})).toHaveAttribute('aria-checked','true');
 await page.waitForTimeout(200);
 assert.equal(applied('answer').length,answersBefore,'two choices pressed once each are not a double-click');
 // With Send out of view, choosing does not scroll the choice from under the pointer.
 await page.setViewportSize({width:1450,height:440});
 // The pinned prompt must yield enough room for an actual choice.
 await expect(page.locator('.pinned-prompt')).toBeHidden();
 await expect.poll(()=>card.evaluate(node=>node.closest('.messages').clientHeight>=node.querySelector('[role=radio]').offsetHeight)).toBe(true);
 // Even when the composer takes most of the window, the sticky footer must
 // leave space for a full choice inside the card's scrollable area.
 await expect.poll(() => card.evaluate(node => node.clientHeight - node.querySelector('.question-footer').offsetHeight >= node.querySelector('[role=radio]').offsetHeight)).toBe(true);
 await card.getByRole('radio',{name:/Red/}).scrollIntoViewIfNeeded();
 // Pressed near its start: the floating Jump to latest sits over the middle of a full-width choice.
 const at=(box=>[box.x+24,box.y+box.height/2])(await card.getByRole('radio',{name:/Red/}).boundingBox());
 const under=()=>page.evaluate(([x,y])=>document.elementFromPoint(x,y)?.closest('[role=radio]')?.textContent||'no choice',at);
 assert.match(await under(),/Red/,'the choice can be pressed');
 assert.equal(await card.getByRole('button',{name:'Send answer'}).evaluate(send=>{const box=send.getBoundingClientRect();return send.contains(document.elementFromPoint(box.x+box.width/2,box.y+box.height/2));}),false,'Send is out of view');
 await page.mouse.click(...at);
 await expect(card.getByRole('radio',{name:/Red/})).toHaveAttribute('aria-checked','true');
 await expect(card.getByRole('button',{name:'Send answer'})).toBeFocused();
 await page.waitForTimeout(200);
 assert.match(await under(),/Red/,'choosing moved the choice');
 await page.setViewportSize({width:1450,height:1050});
 await card.getByRole('radio',{name:/Blue/}).dblclick();
 await expect.poll(()=>applied('answer').slice(answersBefore)).toEqual([{requestId:'one-colour',answers:{'Which colour?':{values:['Blue']}}}]);
 await drainPageErrors(errors);assert.deepEqual(errors,[]);
 console.log('PASS: always-allowed choices listed in the session menu after a restart, with Remove; question cards (single, multi, Other…, preview, 1–9/arrows/Space/⌘↵, echo), approvals (command, cwd, risk hints, 1 of N and header count, Deny with reason via n, Always allow at the workspace scope, y from the chat) and inline tool lines (grouped reads/edits, exit/duration, failure line, running spinner, ANSI output, diff, full details), inline edit diffs, a quiet thinking line and the latest plan as a live checklist. Fixture only.');
}finally{await browser?.close();await server.close();await fixture.close();}
