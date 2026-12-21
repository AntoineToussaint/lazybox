// Workspace rows carry git state and the conversation's task: the branch,
// uncommitted files, commits not pushed, commits behind the default branch,
// the pull request with its checks, and the title of the conversation at work
// with its live status (never "Claude · model", which truncated to "C." at the
// default sidebar width). Rows stay one fixed height, whatever they hold.
import {testViteCache} from './fixtures/vite-cache.mjs';
import {createServer} from './fixtures/vite-cache.mjs';
import react from '@vitejs/plugin-react';
import {webkit,chromium,expect} from './fixtures/playwright.mjs';
import {fileURLToPath} from 'node:url';
import {mkdir} from 'node:fs/promises';
import assert from 'node:assert/strict';
import {startRunnerFixture} from './fixtures/runner-ui.mjs';
import { collectPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';

import { reviewShot } from './fixtures/review-shot.mjs';
const fixture=await startRunnerFixture();
const [alphaSession]=fixture.sessions;
alphaSession.title='Harden the request handler against slow clients';alphaSession.model='claude-opus-5-5';alphaSession.provider='claude';
const api=fixture.shipState('alpha','api'),web=fixture.shipState('alpha','web');
web.branch=api.branch;
api.files=[{path:'src/handler.go',indexStatus:' ',worktreeStatus:'M'},{path:'src/new.go',indexStatus:'?',worktreeStatus:'?'}];
api.upstream='origin/'+api.branch;api.ahead=1;api.behindDefault=3;api.githubRepository='fixture-team/api';
api.pr={number:12,title:'Harden the handler',url:'https://github.com/fixture-team/api/pull/12',state:'open',checksState:'failure'};
// The agent has been running one command for almost three minutes.
alphaSession.busy=true;alphaSession.agents=[{id:'root',name:'Main agent',status:'running',phase:'tool',tool:'Bash',phaseSinceUnixMillis:String(Date.now()-179000)}];
// Beta's conversation has no title of its own (the Runner names it after its folder).
Object.assign(fixture.sessions[1],{title:'beta',workingDirectory:'/fixture/collections/beta',status:'ready',busy:false,agents:[]});
// A workspace with no repositories, as the person makes one for notes or reviews.
fixture.collections.push({id:'comments',name:'Comments',workId:'comments',root:'/fixture/collections/comments',state:'ready',members:[]});
const server=await createServer({...testViteCache(import.meta.url),configFile:false,root:fileURLToPath(new URL('../apps/web',import.meta.url)),logLevel:'warn',plugins:[react()],server:{host:'127.0.0.1',port:0,proxy:{'/lazybox.bench.v1.RunnerService/':{target:fixture.url}}}});
await server.listen();
let browser;
try{
 browser=await (process.env.TEST_CHROMIUM?chromium:webkit).launch({headless:true});
 const page=await browser.newPage({viewport:{width:1400,height:900}});page.setDefaultTimeout(15000);
 const errors=[];await collectPageErrors(page, errors);
 await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&collection=alpha#token=${fixture.token}`);
 const nav=page.getByRole('navigation',{name:'Workspaces'});
 const alpha=nav.locator('.workspace-row').filter({hasText:'Alpha feature'}),beta=nav.locator('.workspace-row').filter({hasText:'Beta release'});
 const supervision=[];
 await page.route('**/SetWorkspaceSupervision',route=>{
   const choice=route.request().postDataJSON();
   supervision.push(choice);
   const workspace=fixture.collections.find(w=>w.id===choice.collectionId);
   workspace.supervision=choice.mode;
   workspace.archiveWhenDone=!!choice.archiveWhenDone;
   return route.fulfill({json:{collection:workspace}});
 });
 await alpha.hover();
 await alpha.getByLabel('Actions for Alpha feature').first().click();
 await page.getByText('Supervise workspace…',{exact:true}).first().click();
 const supervise=page.getByRole('dialog',{name:'Supervise workspace'});
 await expect(supervise.getByLabel('Archive when finished')).not.toBeChecked();
 await supervise.getByRole('button',{name:'Supervise',exact:true}).click();
 await expect(alpha.locator('.supervision-tag')).toHaveText('Supervised');
 assert.equal(supervision[0].collectionId,'alpha');
 await alpha.hover();
 await alpha.getByLabel('Actions for Alpha feature').first().click();
 await page.getByText('Pause supervision',{exact:true}).first().click();
 await expect(alpha.locator('.supervision-tag')).toHaveText('Paused');
 const git=alpha.locator('.workspace-git');
 await expect(git).toHaveAttribute('data-git-line','');
 // One branch for both repositories, then what needs doing.
 await expect(git.locator('.workspace-git-branch')).toHaveText(api.branch);
 await expect(git.locator('.workspace-git-more')).toHaveCount(0);
 await expect(git.locator('[data-git-badge=dirty]')).toHaveText('2');
 await expect(git.locator('[data-git-badge=ahead]')).toHaveText('↑1');
 await expect(git.locator('[data-git-badge=behind-default]')).toHaveText('⇣3');
 await expect(git.locator('[data-git-pull=failure]')).toHaveText('#12');
 // Words for every number: the tooltip per repository, and the screen reader's line.
 const title=await git.getAttribute('title');
 assert.match(title,/^api · lazybox\/alpha\/api · 2 uncommitted · 1 not pushed · 3 behind main · Pull request #12 · checks failing$/m);
 assert.match(title,/^web · lazybox\/alpha\/api · not pushed$/m);
 await expect(git.locator('.sr-only')).toHaveText(`Branch ${api.branch}, 2 uncommitted files, 1 commit not pushed, 3 commits behind main, Pull request #12 · checks failing — Harden the handler`);
 await expect(nav.getByRole('button',{name:/Alpha feature.*2 uncommitted files/})).toBeVisible();

 // The agent line is the conversation's task and live status; provider and model are the tooltip.
 const agent=alpha.locator('.workspace-agent');
 await expect(agent.locator('.workspace-agent-label')).toHaveText('Harden the request handler against slow clients');
 await expect(agent).toHaveAttribute('title',/Claude · Opus 5\.5/);
 await expect(agent).not.toContainText('Claude ·');
 await expect(agent.getByRole('img',{name:'Claude',exact:true})).toBeVisible();
 await expect(agent.locator('.workspace-agent-words')).toBeVisible();
 // No "C.": at the default sidebar width the title shows a real phrase and the status is whole.
 const label=await agent.locator('.workspace-agent-label').evaluate(n=>({width:n.getBoundingClientRect().width}));
 assert.ok(label.width>=90,`the task title has room at the default width (${label.width}px)`);
 const status=await agent.locator('.workspace-agent-words').evaluate(n=>n.getBoundingClientRect().width);
 assert.ok(status>=40,`the live status keeps some of its words (${status}px)`);
 // The badges never shrink: the branch gives way first.
 const badges=await git.locator('.workspace-git-badges').evaluate(n=>({scroll:n.scrollWidth,client:n.clientWidth,right:n.getBoundingClientRect().right,row:n.closest('.workspace-link').getBoundingClientRect().right}));
 assert.ok(badges.scroll<=badges.client+1&&badges.right<=badges.row,'badges are whole and inside the row');

 // One indicator per agent line, then the title, then the status with its elapsed time, never cut.
 await expect(agent.locator('.workspace-agent-status')).toHaveText(/^Running a command · \dm \d\ds$/);
 const oneLine=async row=>row.locator('.workspace-agent').evaluate(n=>{
  const elapsed=n.querySelector('.workspace-agent-elapsed'),label=n.querySelector('.workspace-agent-label');
  return {indicators:n.querySelectorAll('.live-indicator,.session-dot,.session-mark').length-n.querySelectorAll('.session-mark .live-indicator').length,
   label:label?.textContent.trim()||'',labelWidth:label?.getBoundingClientRect().width||0,
   elapsedCut:elapsed?elapsed.scrollWidth>elapsed.clientWidth+0.5||elapsed.getBoundingClientRect().right>n.getBoundingClientRect().right+0.5:false,
   inside:n.getBoundingClientRect().right<=n.closest('.workspace-row').getBoundingClientRect().right};
 });
 const comments=nav.locator('.workspace-row').filter({hasText:'Comments'});
 for(const row of [alpha,beta,comments]){
  const line=await oneLine(row);
  assert.equal(line.indicators,1,'exactly one indicator on the agent line');
  assert.ok(line.label&&line.labelWidth>=20,`the agent line names something: "${line.label}"`);
  assert.ok(!line.elapsedCut&&line.inside,`the elapsed time is whole and inside the row: ${JSON.stringify(line)}`);
 }
 await expect(beta.locator('.workspace-agent-label')).toHaveText('New conversation');
 await expect(beta.locator('.workspace-agent-status')).toHaveText('Ready');
 // An empty workspace: "No repositories" and "Add…" in the repository line's slot.
 await expect(comments.locator('.workspace-repo-names')).toHaveText('No repositories');
 await expect(comments.getByRole('button',{name:'Add repositories to Comments'})).toBeVisible();
 await expect(comments.locator('.workspace-agent-label')).toHaveText('No conversation yet');

 // Equal heights: a row full of state, a clean one and an empty one, selected or not, are the same card.
 await expect(beta.locator('.workspace-git')).toHaveAttribute('data-git-line','');
 await expect(beta.locator('.workspace-git-badges')).toBeEmpty();
 const heights=async()=>nav.locator('.workspace-row').evaluateAll(rows=>rows.map(row=>Math.round(row.getBoundingClientRect().height)));
 // The selection is drawn inside the row: background and a left accent, nothing outside its box.
 const selection=async row=>row.evaluate(n=>{const s=getComputedStyle(n);return {shadow:s.boxShadow,outline:s.outlineStyle,overflowing:[...n.querySelectorAll('*')].some(c=>{const r=c.getBoundingClientRect(),b=n.getBoundingClientRect();return r.width&&r.height&&(r.left<b.left-0.5||r.right>b.right+0.5||r.top<b.top-0.5||r.bottom>b.bottom+0.5);})};});
 await mkdir('.cache',{recursive:true});
 let measured=await heights();
 assert.equal(new Set(measured).size,1,`rows have one height: ${measured}`);
 for(const [name,row] of [['Comments',comments],['Beta release',beta],['Alpha feature',alpha]]){
  await row.locator('.workspace-link').click();
  await expect(row.locator('.workspace-link')).toHaveAttribute('aria-current','page');
  measured=await heights();
  assert.equal(new Set(measured).size,1,`rows have one height with ${name} selected: ${measured}`);
  const drawn=await selection(row);
  assert.ok(!drawn.overflowing,`nothing of the selected ${name} row is drawn outside it`);
  assert.match(drawn.shadow,/inset/,'the accent is inside the row');
  if(name==='Comments')await reviewShot(nav, {path:'.cache/workspace-rows-empty-selected.png'});
 }
 // An even rhythm: the same gap between every pair of rows.
 const gaps=await nav.locator('.workspace-row').evaluateAll(rows=>rows.slice(1).map((row,i)=>Math.round(row.getBoundingClientRect().top-rows[i].getBoundingClientRect().bottom)));
 assert.equal(new Set(gaps).size,1,`rows are evenly spaced: ${gaps}`);
 await reviewShot(nav, {path:'.cache/workspace-rows.png'});

 // State moves: the agent pushed and CI passed. The window refreshes the rows
 // when it comes back into focus (and every 20 seconds while visible).
 api.files=[];api.ahead=0;api.pr={...api.pr,checksState:'success'};
 await page.evaluate(()=>window.dispatchEvent(new Event('focus')));
 await expect(git.locator('[data-git-pull=success]')).toHaveText('#12');
 await expect(git.locator('[data-git-badge=dirty]')).toHaveCount(0);
 await expect(git.locator('[data-git-badge=ahead]')).toHaveCount(0);
 // Different branches across repositories: the first, and how many others.
 web.branch='feature/web-only';web.pr={number:13,state:'open',draft:true};
 await page.evaluate(()=>window.dispatchEvent(new Event('focus')));
 await expect(git.locator('.workspace-git-more')).toHaveText('+1');
 await expect(git.locator('[data-git-pull=draft]')).toHaveText('#13');

 // A second conversation: both are listed under the card, one line each. Folded,
 // the row speaks for the one at work and counts the rest, at the same height as every row.
 fixture.sessions.push({...structuredClone({...alphaSession,agents:undefined}),id:'alpha-second',title:'Write the release notes',provider:'codex',profileId:'codex-default',status:'',busy:false,closed:true,createdAtUnixMillis:'1'});
 await page.reload();
 await expect(alpha.locator('xpath=..').locator('.workspace-conversations .conversation-row')).toHaveCount(2);
 await expect(beta.locator('.workspace-link > svg:first-child')).toBeVisible();
 await expect(beta.locator('.workspace-fold')).toHaveCount(0);
 await expect(alpha.locator('.workspace-link > svg:first-child')).toBeVisible();
 const expanded=alpha.locator('xpath=..').locator('.workspace-conversations');
 await expect(expanded.getByRole('img',{name:'Claude',exact:true})).toBeVisible();
 await expect(expanded.getByRole('img',{name:'Codex',exact:true})).toBeVisible();
 await expect(agent).toHaveCount(0);
 await alpha.getByRole('button',{name:/^Fold the 2 conversations/}).click();
 await expect(alpha.locator('.workspace-link > svg:first-child')).toBeVisible();
 await expect(agent.locator('.workspace-agent-label')).toHaveText('Harden the request handler against slow clients');
 await expect(agent.locator('.workspace-agent-more')).toHaveText('+1');
 await expect(agent.getByRole('img',{name:'Claude',exact:true})).toBeVisible();
 measured=await heights();
 assert.equal(new Set(measured).size,1,`rows keep one height with several conversations: ${measured}`);

 // A repository that cannot be read says so, without breaking the row.
 fixture.shipState('beta','web').summaryError='worktree missing';
 await page.evaluate(()=>window.dispatchEvent(new Event('focus')));
 await expect(beta.locator('.workspace-git.has-problem')).toHaveAttribute('title',/web · unavailable: worktree missing/);

 // The narrowest sidebar keeps every line on one row.
 const handle=page.locator('.sidebar-cell + .split-handle, .sidebar-handle').first();
 if(await handle.count()){const b=await handle.boundingBox();await page.mouse.move(b.x+b.width/2,b.y+40);await page.mouse.down();await page.mouse.move(b.x-400,b.y+40,{steps:5});await page.mouse.up();}
 measured=await heights();
 assert.equal(new Set(measured).size,1,`narrow sidebar rows have one height: ${measured}`);
await reviewShot(nav, {path:'.cache/workspace-rows-narrow.png'});
 const narrow=await git.locator('.workspace-git-badges').evaluate(n=>n.getBoundingClientRect().right<=n.closest('.workspace-link').getBoundingClientRect().right+0.5);
 assert.ok(narrow,'badges stay inside a narrow row'); for(const row of [alpha,beta,comments]){const line=await oneLine(row);assert.ok(!line.elapsedCut&&line.inside&&line.label,`narrow: the agent line is whole: ${JSON.stringify(line)}`);}
 await reviewShot(nav, {path:'.cache/workspace-rows-narrow.png'});

 // F2 renames in place; leaving the form (Esc, Cancel, or saving) puts focus back on the row, not on the page.
 const betaLink=beta.locator('.workspace-link'),field=nav.getByRole('textbox',{name:'Workspace name'});
 await betaLink.focus();await page.keyboard.press('F2');await expect(field).toBeFocused();
 await page.keyboard.press('Escape');await expect(field).toHaveCount(0);
 await expect(betaLink).toBeFocused();
 await page.keyboard.press('F2');await nav.getByRole('button',{name:'Cancel',exact:true}).click();await expect(betaLink).toBeFocused();
 await page.keyboard.press('F2');await field.fill('Beta release');await field.press('Enter');
 await expect.poll(()=>fixture.mutations.filter(m=>m.method==='RenameCollection').length).toBe(1);
 await expect(field).toHaveCount(0);await expect(betaLink).toBeFocused();

 // Exercise the detailed hover read even when the pointer moved quickly during rename.
 const summaries=()=>fixture.calls.filter(c=>c.method==='ListWorkspaceGitSummaries').map(c=>c.body);
 await alpha.locator('.workspace-link').hover({position:{x:40,y:12}});
 await expect.poll(()=>summaries().some(body=>body.changes && body.collectionIds?.[0]==='alpha')).toBe(true);
 await page.mouse.move(1,1);
 // The sidebar batches every workspace. A hover card asks for line counts in one workspace.
 const requests=summaries(), polls=requests.filter(body=>!body.changes);
 assert.ok(polls.length>=4 && polls.every(body=>!body.collectionIds?.length),
   `each sidebar refresh covers every workspace: ${JSON.stringify(polls)}`);
 for(const body of requests.filter(body=>body.changes)){
   assert.equal(body.collectionIds?.length,1,'each hover read targets one workspace');
 }

 // A personal reminder survives reload and never enters a Runner request.
 const dependency={collectionId:'alpha',role:'delivers',item:{ref:{provider:'github',key:'team/api#42'},kind:'pull_request',repository:'team/api',title:'Contract update',state:{category:'open'},pullRequest:{base:'main'}}};
 fixture.tracked.links.push(dependency);
 await page.reload();
 await betaLink.focus();await page.keyboard.press('Shift+F2');
 const editor=page.getByRole('dialog',{name:'Workspace note'}),text=editor.getByRole('textbox',{name:'Workspace note text'});
 await expect(text).toBeFocused();
 await text.fill('Wait for team/api#42 before updating the SDK');
 await editor.getByRole('button',{name:'Link team/api#42'}).click();
 await editor.getByRole('button',{name:'In 1 hour'}).click();
 await reviewShot(editor,{path:'.cache/note-editor.png'});
 await text.press('Enter');
 const line=beta.locator('.note-line');
 await expect(line).toContainText('Waiting');
 await expect(line).toContainText('updating the SDK');
 await page.reload();
 await expect(line).toContainText('Waiting');
 const filter=page.getByLabel('Filter workspace notes');
 await filter.selectOption('waiting');
 await expect(alpha).toHaveCount(0);
 await line.click();await text.fill('discard me');await page.keyboard.press('Escape');
 await expect(line).toContainText('updating the SDK');
 await filter.selectOption('all');
 await reviewShot(nav,{path:'.cache/note-sidebar.png'});
 await page.clock.setFixedTime(new Date(Date.now()+7200000));
 await page.evaluate(()=>window.dispatchEvent(new Event('focus')));
 await expect(line).toContainText('Due');
 await filter.selectOption('due');
 await expect(alpha).toHaveCount(0);
 await page.locator('.inbox-action').first().click();
 await expect(page.locator('.note-inbox:visible').first()).toContainText('Beta release · Reminder due');
 await page.keyboard.press('Escape');
 await line.click();
 await editor.getByRole('button',{name:'Clear',exact:true}).click();
 await editor.getByRole('button',{name:'Save note'}).click();
 await expect(line).toHaveCount(0);
 await filter.selectOption('all');
 await expect(line).not.toContainText('Due');
 await page.clock.setFixedTime(new Date());

 dependency.item.state.category='merged';
 await page.reload();
 await expect(line).toContainText('Unblocked');
 await filter.selectOption('unblocked');
 await expect(alpha).toHaveCount(0);
 await line.click();
 await expect(editor.locator('summary')).toContainText('Previous notes · 1');
 await editor.getByRole('button',{name:'Delete note'}).click();
 await editor.getByRole('button',{name:'Delete note and history?'}).click();
 await expect(line).toHaveCount(0);
 await page.getByRole('button',{name:'Clear note filter'}).click();
 await expect(alpha).toBeVisible();
 assert.ok(!JSON.stringify(fixture.calls).includes('updating the SDK'));
 fixture.tracked.links.pop();

 // Picking a workspace in a long list keeps the sidebar where the person left it.
 const fillers=Array.from({length:24},(_,i)=>({id:`scroll-${i}`,name:`Scroll workspace ${i}`,state:'ready',members:[]}));
 fixture.collections.push(...fillers);
 await page.reload();
 const deep=nav.getByRole('button',{name:/^Scroll workspace 18\b/});
 await deep.evaluate(node=>node.scrollIntoView({block:'center'}));
 const sidebar=page.locator('.collection-panel').filter({has:nav});
 const scrollTop=()=>sidebar.evaluate(node=>node.scrollTop);
 const before=await scrollTop();
 assert.ok(before>0);
 await deep.click();
 await expect(deep).toHaveAttribute('aria-current','page');
 await expect.poll(scrollTop).toBe(before);

 await drainPageErrors(errors);assert.deepEqual(errors,[]);
 console.log('workspace rows: git state, task titles, equal heights, live refresh — ok');
}finally{await browser?.close();await server.close();await fixture.close();}
