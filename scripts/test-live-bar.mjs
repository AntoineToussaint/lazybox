// Fixture only: the live bar of a running turn. It says the step with the
// real command and where it runs, how long it has taken, streams the output of
// a Lazybox-managed command (last lines, more on request, the console), stops
// that command or interrupts the turn (saying which), and carries the
// sub-agents at work. Narrow layouts and reduced motion included.
import {testViteCache} from './fixtures/vite-cache.mjs';import {createServer} from './fixtures/vite-cache.mjs';import react from '@vitejs/plugin-react';import {webkit,expect} from './fixtures/playwright.mjs';import {fileURLToPath} from 'node:url';import {mkdir} from 'node:fs/promises';import assert from 'node:assert/strict';import {startRunnerFixture} from './fixtures/runner-ui.mjs';
import { collectPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';

import { reviewShot } from './fixtures/review-shot.mjs';
const f=await startRunnerFixture();
const b64=value=>Buffer.from(JSON.stringify(value)).toString('base64');
const now=Date.now(),at=offset=>new Date(now+offset).toISOString();
const session=f.sessions[0];
Object.assign(session,{title:'Ship the front door',provider:'claude',busy:true,status:'running',agents:[{id:'root',status:'running',phase:'tool',tool:'Bash',phaseSinceUnixMillis:String(now-321000),turnStartedAtUnixMillis:String(now-400000)},{id:'claude-tool:toolu_sa',parentId:'root',status:'running',name:'Review the API',kind:'local_agent'}]});
const output=Array.from({length:12},(_,i)=>`\x1b[32m✓\x1b[0m check step ${i+1}`).join('\n')+'\nCHECK_TAIL_LINE\n';
const checkCommand = f.streamCommand(session.id, 'pnpm run check', ['pnpm', 'run', 'check']);
checkCommand.canBackground = true;
const ch=f.openEvents(session.id);
const push=(offset,event)=>ch.push(event.data===undefined?event:{...Object.fromEntries(Object.entries(event).filter(([k])=>k!=='data')),providerDataJson:b64(event.data)},at(offset));
// What the agent does during the test happens when the test says it: timed from then, not from the fixture
// (a cold dev server can take more than 10 s to show the page).
const live=event=>push(Date.now()-now,event);
push(-400000,{type:'operation_accepted',text:'Run the checks in the front door and fix what fails.'});
push(-399000,{type:'turn_started'});
push(-390000,{type:'message_delta',text:'Running the checks first.'});
push(-321000,{type:'activity',status:'tool',name:'Bash'});
push(-321000,{type:'tool_activity',data:{type:'tool_call',id:'toolu_check',name:'Bash',status:'running',input:{command:"/bin/zsh -lc 'cd services/front-door && lazybox run --wait -- pnpm run check'",description:'Run the checks'}}});
push(-300000,{type:'tool_activity',data:{type:'tool_call',id:'toolu_sa',name:'Task',status:'running',input:{description:'Review the API',prompt:'Review it.',subagent_type:'Explore'}}});
push(-299000,{type:'agent_status',agentId:'claude-tool:toolu_sa',parentAgentId:'root',nativeId:'task-sa',status:'running',name:'Review the API',data:{toolUseId:'toolu_sa',subagentType:'Explore'}});

const server=await createServer({...testViteCache(import.meta.url),configFile:false,logLevel:'error',root:fileURLToPath(new URL('../apps/web',import.meta.url)),plugins:[react()],server:{host:'127.0.0.1',port:0,proxy:{'/lazybox.bench.v1.RunnerService/':{target:f.url}}}});let browser;
try{
 await server.listen();await mkdir('.cache',{recursive:true});browser=await webkit.launch();const page=await browser.newPage({viewport:{width:1440,height:900}});page.setDefaultTimeout(15000);
 const errors=[];await collectPageErrors(page, errors);
 // Follow a long conversation. Only the commands change, so the last
 // paragraph must stay on the same pixel even at the true scroll bottom.
 const steady={...session,id:'steady',conversationId:'steady',agents:[{...session.agents[0],phase:'working',tool:''}]};
 f.sessions.push(steady);
 const stream=f.openEvents(steady.id);
 stream.push({type:'operation_accepted',text:'Check the build'});
 stream.push({type:'turn_started'});
 stream.push({type:'message_delta',text:'Build details. '.repeat(500)+'\n\nLast visible line'});
 await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/?view=chat&collection=alpha&session=steady#token=${f.token}`);
 const marker=page.locator('.messages').getByText('Last visible line',{exact:true});
 await expect(page.locator('.live-bar-stop')).toBeVisible();
 await expect(marker).toBeInViewport();
 const atBottom=()=>page.locator('.messages:visible').evaluate(node=>Math.abs(node.scrollHeight-node.clientHeight-node.scrollTop));
 await expect.poll(atBottom).toBeLessThan(2);
 const lineY=()=>marker.evaluate(node=>node.getBoundingClientRect().top);
 const initialY=await lineY();
 const job=f.streamCommand(steady.id,'make check');
 const tail=page.locator('.live-bar-output');
 await expect(tail).toBeVisible();
 job.write('Building\nTesting\nDone\n');
 await expect(tail).toContainText('Done');
 const checkPosition=async reason=>{
   const y=await lineY();
   assert.ok(Math.abs(y-initialY)<=1,reason+' moved text from '+initialY+' to '+y);
 };
 await checkPosition('command output');
 job.background=true;
 await expect(page.locator('.active-runs')).toContainText('make check');
 await expect(tail).toHaveCount(0);
 await checkPosition('moving to background');
 job.finish();
 await expect(page.locator('.active-runs')).toHaveCount(0);
 await checkPosition('command exit');
 await page.setViewportSize({width:390,height:740});
 await expect(marker).toBeInViewport();
 {
 const watch='gh event listen --resource https://github.com/example/project/pull/482 --event com.github.pull_request.review.submitted.v1,com.github.pull_request.head.changed.v1,com.github.pull_request.state.changed.v1 --timeout 23h';
 const watcher=f.streamCommand(steady.id,watch,watch.split(' '));
 watcher.background=true;
 watcher.startedAtUnixMillis=String(now-18600000);
 const runs=page.locator('.active-runs');
 await expect(runs).toContainText('Watching PR #482',{timeout:5000});
 await expect(runs).toContainText('reviews, commits, or state changes');
 await expect(runs.getByRole('button',{name:/Stop watching/})).toBeVisible();
 await expect(runs.getByTitle(watch)).toBeVisible();
 const merge='cd project && gh pr merge 482 --squash --match-head-commit '+ 'a'.repeat(40)+' && gh pr view 482 --json state';
 stream.push({type:'tool_activity',providerDataJson:b64({type:'tool_call',id:'merge',name:'Bash',status:'running',input:{command:merge}})});
 const action=page.locator('.live-bar-command');
 await expect(action).toContainText('Merging PR #482');
 await expect(action).toContainText('then check status');
 await expect(action).toHaveAttribute('title',merge);
 await expect(page.getByRole('button',{name:'Interrupt turn'})).toBeVisible();
 for(const width of [390,1440]){
   await page.setViewportSize({width,height:800});
   await expect(runs.locator('.pr-run')).toBeInViewport({ratio:1});
   assert.ok(await page.locator('.execution-scroll').evaluate(el=>el.scrollWidth<=el.clientWidth+1));
   await reviewShot(page,{path:'.cache/live-pr-'+width+'.png'});
 }
 await page.setViewportSize({width:390,height:740});
 stream.push({type:'tool_activity',providerDataJson:b64({type:'tool_call',id:'merge',status:'completed'})});
 watcher.finish();
 await expect(runs).toHaveCount(0);
 }
 const second=f.streamCommand(steady.id,'npm test');
 await expect(tail).toBeVisible();
 await page.getByRole('button',{name:'More output'}).click();
 await expect(tail).toHaveAttribute('data-expanded','true');
 // Expanding is an intentional resize. Wait for the transcript's resize
 // observer to follow the tail before measuring the automatic transition.
 await expect.poll(atBottom).toBeLessThan(2);
 const expandedY=await lineY();
 second.finish();
 const compact=page.getByRole('button',{name:'Compact execution bar'});
 await expect(compact).toBeVisible();
 const exitY=await lineY();
 assert.ok(Math.abs(exitY-expandedY)<=1,'command exit moved text from '+expandedY+' to '+exitY);
 await compact.click();
 await page.setViewportSize({width:1440,height:900});
 f.sessions.splice(f.sessions.indexOf(steady),1);

 // Keep network, rendering and polling active without aging the command during setup.
 await page.clock.install({time: now});
 await page.clock.setFixedTime(now);
 await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&collection=alpha&session=${session.id}#token=${f.token}`);
 const chat=page.locator('.embedded-chat:visible').first(),bar=chat.getByRole('region',{name:'What the agent is doing'});

 const cycle=page.getByTitle('Cycle conversation activity detail').first();
 await expect(cycle).toBeVisible();
 for(let i=0;i<3 && (await cycle.innerText()).trim()!=='Quiet';i++) await cycle.click();
 await expect(cycle).toHaveText('Quiet');
 // The step, with the actual command, where it runs, and for how long.
 await expect(bar.locator('.live-activity')).toHaveText('Running a command · 5m 21s');
 await expect(bar.locator('.live-bar-code')).toHaveText('pnpm run check');
 await expect(bar.locator('.live-bar-code')).toHaveAttribute('title', "/bin/zsh -lc 'cd services/front-door && lazybox run --wait -- pnpm run check'");
 await expect(bar.locator('.live-bar-where')).toHaveText('in services/front-door');
 // A managed command streams: its last lines, without colour codes.
 const out=bar.locator('.live-bar-output');
 await expect(out).toContainText('No output yet.');
 const commandRow = bar.locator('.live-bar-row > .live-activity');
 const compactHeight = await out.evaluate(node => node.getBoundingClientRect().height);
 await commandRow.dblclick();
 await expect(out).toHaveAttribute('data-expanded','true');
 const expandedHeight = await out.evaluate(node => node.getBoundingClientRect().height);
 assert.ok(expandedHeight > compactHeight);
 await commandRow.dblclick();
 await expect(out).not.toHaveAttribute('data-expanded','true');
 // A quiet command offers a new action. Once visible, fresh output must not
 // take it away or move the row, transcript, or composer underneath the pointer.
 const backgroundAction = bar.getByRole('button', {name:'Move to background'});
 const geometry = () => chat.evaluate(node => ['.live-bar', '.live-bar-code', '.live-bar-actions', '.messages', '.composer'].map(selector => {
   const { x, y, width, height } = node.querySelector(selector).getBoundingClientRect();
   return [x,y,width,height];
 }));
 const quietLayout = await geometry();
 await expect(backgroundAction).toBeHidden();
 await page.clock.setSystemTime(now);
 await page.clock.fastForward(20_000);
 await expect(backgroundAction).toBeVisible();
 assert.deepEqual(await geometry(), quietLayout, 'offering the action preserves the layout');
 checkCommand.write(output);
 await expect(out).toContainText('CHECK_TAIL_LINE');
 await expect(backgroundAction).toBeVisible();
 assert.deepEqual(await geometry(), quietLayout, 'output preserves command actions and chat geometry');
 await expect(out).not.toContainText('[32m');
 assert.equal(await out.evaluate(node => node.getBoundingClientRect().height), compactHeight, 'compact output does not grow as lines arrive');
 assert.equal((await out.textContent()).split('\n').length,3,'three lines until more is asked for');
 await commandRow.dblclick();
 await expect(bar.getByRole('button',{name:'Less output'})).toHaveAttribute('aria-expanded','true');
 await commandRow.dblclick();
 await expect(bar.getByRole('button',{name:'More output'})).toHaveAttribute('aria-expanded','false');
 await bar.getByRole('button',{name:'More output'}).click();
 await expect(out).toContainText('check step 1');
 assert.equal(await out.evaluate(node => node.getBoundingClientRect().height), expandedHeight, 'expanded output does not grow as lines arrive');
 await expect(bar.getByRole('button',{name:'Less output'})).toHaveAttribute('aria-expanded','true');
 // Esc in the expanded output folds it back to its last lines.
 await out.focus();await page.keyboard.press('Escape');
 await expect(bar.getByRole('button',{name:'More output'})).toHaveAttribute('aria-expanded','false');
 // The output can be put away: its own ×, clear of the text, and it stays away for the next command and a reload.
 {const hide=bar.getByRole('button',{name:'Hide output'}),h=await hide.boundingBox(),o=await out.boundingBox();
  assert.ok(h.x>=o.x&&h.x+h.width<=o.x+o.width+1&&h.y>=o.y&&h.y+h.height<=o.y+o.height+1,'the hide control sits inside the output');
  await hide.click();}
 await expect(out).toHaveCount(0);
 await expect(bar.getByRole('button',{name:'More output'})).toHaveCount(0);
 await expect(bar.getByRole('button',{name:'Stop command'})).toBeVisible();
 // Subsequent journal events are stamped by the fixture on the host clock.
 await page.clock.setSystemTime(new Date());
 await page.reload();
 await expect(bar.locator('.live-bar-code')).toHaveText('pnpm run check');
 await expect(out).toHaveCount(0);
 await reviewShot(page, {path:'.cache/subagents-live-bar-hidden.png'});
 // And brought back, from the bar.
 await bar.getByRole('button',{name:'Show output'}).click();
 await expect(out).toContainText('CHECK_TAIL_LINE');
 await bar.getByRole('button',{name:'More output'}).click();
 await expect(out).toContainText('check step 1');
 // The sub-agents at work are in the same bar; the old separate lines are gone.
 await expect(bar.locator('.subagent-chip')).toContainText('Review the API');
 await expect(chat.locator('.live-bar')).toHaveCount(1);
 await expect(chat.locator('.agent-activity')).toHaveCount(0);
 await reviewShot(page, {path:'.cache/subagents-live-bar.png'});

 // Open in console: the workspace's command output shows it.
 await bar.getByRole('button',{name:/View command output:/}).click();
 await expect(page.locator('.command-panel')).toContainText('CHECK_TAIL_LINE');
 // The console says the command is running and can stop it itself.
 await expect(page.locator('.command-panel .console-state [role=status]')).toHaveText('Running');
 await expect(page.locator('.command-panel').getByRole('button',{name:'Stop',exact:true})).toBeVisible();await reviewShot(page, {path:'.cache/subagents-live-bar-console.png'});
 // The console has the whole output: the bar stops repeating it, so the shorter chat keeps its messages.
 await expect(bar.locator('.live-bar-output')).toHaveCount(0);
 await expect(bar.getByRole('button',{name:'Show output'})).toBeVisible();
 {const box=await bar.boundingBox(),pane=await chat.locator('.messages:visible').boundingBox();assert.ok(pane.y+pane.height<=box.y+1,'a short chat keeps the bar clear of the messages');}

 // Stop says what it stops: the command, not the turn.
 await bar.getByRole('button',{name:'Stop command'}).click();
 await expect.poll(()=>f.mutations.findLast(m=>m.method==='CancelCommand')?.body.commandId).toBe(checkCommand.id);
 assert.equal(f.mutations.filter(m=>m.method==='Apply'&&m.body.interrupt).length,0,'stopping the command does not interrupt the turn');
 // Once no managed command runs, the control interrupts the turn, and says so.
 await expect(bar.getByRole('button',{name:'Interrupt'})).toBeVisible({timeout:5000});
 await expect(bar.locator('.live-bar-output')).toHaveCount(0);
 await bar.getByRole('button',{name:'Interrupt'}).click();
 await expect.poll(()=>f.mutations.some(m=>m.method==='Apply'&&m.body.interrupt)).toBe(true);

 live({type:'tool_activity',data:{type:'tool_call',id:'toolu_check',status:'completed'}});
 live({type:'activity',status:'working'});
 await expect(bar.locator('.live-activity')).toContainText('Working');
 // Observe every paint while a short tool starts and finishes between clock ticks.
 await bar.evaluate(node => {
   window.quickToolFrames = [];
   const record = () => window.quickToolFrames.push(node.innerText);
   window.quickToolObserver = new MutationObserver(record);
   window.quickToolObserver.observe(node, {childList:true, subtree:true, characterData:true});
 });
 live({type:'activity',status:'tool',name:'Bash'});
 live({type:'tool_activity',data:{type:'tool_call',id:'quick',name:'Bash',status:'running',input:{command:'short-lived-sentinel'}}});
 await new Promise(resolve => setTimeout(resolve, 100));
 live({type:'tool_activity',data:{type:'tool_call',id:'quick',status:'completed'}});
 live({type:'activity',status:'working'});
 // A step that is not a command says what it does, in words.
 live({type:'tool_activity',data:{type:'tool_call',id:'toolu_check',status:'completed',output:'ok'}});
 live({type:'tool_activity',data:{type:'tool_call',id:'toolu_read',name:'Read',status:'running',input:{file_path:'services/front-door/src/app.ts'}}});
 await expect(bar.locator('.live-activity')).toHaveText(/^Reading services\/front-door\/src\/app\.ts · \ds$/);
 await expect(bar.locator('.live-bar-code')).toHaveCount(0);

 assert.equal(await page.evaluate(() => {
   window.quickToolObserver.disconnect();
   return window.quickToolFrames.some(frame => frame.includes('short-lived-sentinel') || frame.includes('Running a command'));
 }), false, 'short calls never flash in the live bar');

 // A `lazybox run` that will not end (it listens on a port) can move to the background: the agent's call returns, the server keeps running.
 live({type:'tool_activity',data:{type:'tool_call',id:'toolu_read',status:'completed',output:'ok'}});
 live({type:'tool_activity',data:{type:'tool_call',id:'toolu_dev',name:'Bash',status:'running',input:{command:'lazybox run -- npm run dev'}}});
 const devOutput='VITE v6 ready in 412 ms\n  ➜  Local: http://localhost:5173/\n';
 f.commands.push({id:'cmd-dev',sessionId:session.id,startedAtUnixMillis:String(now-180000),title:'npm run dev',argv:['npm','run','dev'],mode:'pipe',done:false,canBackground:true,ports:[5173],offset:String(devOutput.length),output:devOutput});
 const move=bar.getByRole('button',{name:'Move to background'});
 await expect(move).toBeVisible({timeout:5000});
 await expect(bar.getByRole('button',{name:'Less output'})).toHaveAttribute('aria-expanded','true');
 await expect(bar.getByRole('button',{name:'Stop command'})).toBeVisible();
 await reviewShot(page, {path:'.cache/live-bar-move.png'});
 await move.click();
 await expect.poll(()=>f.mutations.findLast(m=>m.method==='BackgroundCommand')?.body.commandId).toBe('cmd-dev');
 await expect(bar.getByRole('status').filter({hasText:'Moved to the background'})).toHaveText('Moved to the background · port 5173. Claude continues; stop it from the console or Processes.');
 // The server is not the turn's step any more: its output and Stop leave the bar.
 await expect(bar.locator('.live-bar-output')).toHaveCount(0,{timeout:5000});
 await expect(bar.getByRole('button',{name:'Interrupt'})).toBeVisible();
 await expect(move).toHaveCount(0);
 await reviewShot(page, {path:'.cache/live-bar-moved.png'});
 // A shell step that is not a lazybox run and looks like a server may never end: the bar says how to get out.
 live({type:'tool_activity',data:{type:'tool_call',id:'toolu_dev',status:'completed',output:'[lazybox] npm run dev → running in the background as command cmd-dev'}});
 push(-120000,{type:'tool_activity',data:{type:'tool_call',id:'toolu_test',name:'Bash',status:'running',input:{command:'node --test suite.js'}}});
 await expect(bar.locator('.live-bar-code')).toHaveText('node --test suite.js');
 await expect(bar.getByRole('note')).toHaveCount(0);
 live({type:'tool_activity',data:{type:'tool_call',id:'toolu_test',status:'completed'}});
 live({type:'tool_activity',data:{type:'tool_call',id:'toolu_tail',name:'Bash',status:'running',input:{command:'tail -f log/development.log'}}});
 await expect(bar.getByRole('note')).toHaveText('This looks like a server or watcher. To keep it running while Claude continues, start it with lazybox run.');
 await bar.getByRole('button',{name:/View command output:/}).click();
 const activity=page.getByRole('dialog',{name:'Tools and activity'});
 await expect(activity.getByText('Waiting for the result…',{exact:true})).toBeVisible();
 live({type:'tool_activity',data:{type:'tool_call',id:'toolu_tail',status:'completed',output:'Tail command output'}});
 await expect(activity.getByText('Tail command output',{exact:true})).toBeVisible();
 await activity.getByRole('button',{name:'Close tools'}).click();

 await expect(bar.getByRole('button',{name:'Interrupt'})).toBeVisible();

 live({type:'tool_activity',data:{type:'tool_call',id:'pr-watch',name:'Bash',status:'running',input:{command:'gh pr checks 286 --watch && gh pr merge 286 --squash'}}});
 await expect(bar.getByRole('note')).toContainText('Waiting for CI');
 await page.locator('.composer textarea').fill('Can we close this?');
 await bar.getByRole('button',{name:'Interrupt wait and send message'}).click();
 await expect.poll(()=>f.mutations.findLast(m=>m.method==='Apply' && m.body.sendNow)?.body.sendNow.text).toBe('Can we close this?');
 live({type:'tool_activity',data:{type:'tool_call',id:'pr-watch',status:'completed'}});

 // Reduced motion stills the indicator; a phone keeps the bar on screen without sideways scroll.
 await page.emulateMedia({reducedMotion:'reduce'});
 assert.equal(await bar.locator('.live-indicator').first().evaluate(n=>getComputedStyle(n).animationName),'none');
 await page.setViewportSize({width:390,height:844});
 // A phone shows one panel at a time: back to the chat from the console. The switcher comes with the
 // narrow layout's next render: waited for, not counted at once (on a slow machine it is not there yet).
 {const chatTab=page.locator('.mobile-panel-switcher').getByRole('button',{name:/Agent chat/});await chatTab.click();await expect(chatTab).toHaveAttribute('aria-pressed','true');}
 await expect(bar.getByRole('button',{name:'Interrupt'})).toBeVisible();
 assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth+1),'no horizontal page scroll');
 await reviewShot(page, {path:'.cache/subagents-live-bar-phone.png'});

 // The turn ends: the bar leaves; only background work would keep it.
 // An older Runner acknowledged a tool after completion and left this
 // contradictory snapshot. Neither the bar nor the simpler timer may spin.
 Object.assign(session,{busy:false,status:'running',agents:[{id:'root',status:'running',phase:'working',lastTurnStatus:'completed',turnStartedAtUnixMillis:String(now-16*3600000),turnEndedAtUnixMillis:String(now)}]});live({type:'agent_status',agentId:'claude-tool:toolu_sa',status:'done',data:{toolUseId:'toolu_sa'}});live({type:'turn_ended',status:'completed'});
 // The "Moved to the background" notice may outlive the turn by a few seconds; the bar itself leaves.
 await expect(chat.locator('.live-bar:not([data-only="notice"])')).toHaveCount(0);
 live({type:'request_resolved',requestId:'late-tool'});
 const runs = chat.getByRole('region',{name:'Conversation commands'});
 f.commands.push({id:'cmd-ci',sessionId:session.id,title:'lazybox items wait 721',argv:['lazybox','items','wait','721'],mode:'pipe',done:false,background:true,ports:[],startedAtUnixMillis:String(now-120000)});
 await expect(runs).toContainText('npm run dev');
 await expect(runs).toContainText('Waiting on CI');
 await expect(chat.locator('.chat-status')).toHaveText('1 command running · Waiting on CI for #721');
 await expect(runs.locator('summary')).toContainText('Waiting on CI for #721');
 await expect(runs.locator('code').last()).toBeHidden();
 await runs.locator('summary').click();
 await expect(runs.locator('time').last()).toBeVisible();
 await page.route('**/ListCommands', route=>route.fulfill({status:503,json:{code:'unavailable',message:'fixture unavailable'}}));
 await expect(chat.getByText('Command status unavailable',{exact:true})).toBeVisible();
 await expect(runs).toHaveCount(0);
 await page.unroute('**/ListCommands');
 await expect(runs).toContainText('Waiting on CI');
 await runs.locator('details:not([open]) summary').click();
 // Runner map iteration can return the same commands in reverse on the next poll.
 const runNames = runs.locator('.live-bar-row code');
 await expect(runNames).toHaveText(['npm run dev', 'lazybox items wait 721']);
 const ci = f.commands.at(-1);
 f.commands.reverse();
 ci.queued='Waiting for memory';
 await expect(runs).toContainText('Queued · Waiting for memory');
 await expect(chat.locator('.chat-status')).toHaveText('1 command running · 1 command queued');
 await expect(runNames).toHaveText(['npm run dev', 'lazybox items wait 721']);
 f.commands.reverse();
 await runs.getByRole('button',{name:'Stop lazybox items wait 721'}).click();
 await expect.poll(()=>f.mutations.findLast(m=>m.method==='CancelCommand')?.body.commandId).toBe('cmd-ci');
 for(const c of f.commands) if(c.sessionId===session.id) c.done=true;
 await expect(runs).toHaveCount(0);
 const watch='gh run watch 123 && lazybox items wait 721 --head abc';
 f.commands.push({...ci,id:'watch',done:false,queued:'',argv:['sh','-c',watch]},
   {...ci,id:'merge',done:false,queued:'',argv:['sh','-c','set -e\nsha=abc\n'+watch+' && gh api -X PUT repos/org/app/pulls/721/merge']});
 await expect(chat.locator('.chat-status')).toHaveText('Waiting on CI for #721');
 await expect(chat.locator('.live-activity[data-tone="external"]')).toHaveCount(0);
 const summary=runs.locator('summary');
 await expect(summary).toContainText('2 waits');
 await expect(summary).toContainText('Merge step included');
 await expect(runs.locator('button:visible')).toHaveCount(0);
 assert.ok(await runs.evaluate(el=>el.scrollWidth<=el.clientWidth+1),'wait summary fits on phone');
 await summary.click();
 await expect(runs.locator('.live-bar-stop:visible')).toHaveCount(2);
 await expect(runs.getByRole('button',{name:'Stop wait and cancel merge step'})).toBeVisible();
 assert.ok(await runs.evaluate(el=>el.scrollWidth<=el.clientWidth+1),'expanded waits fit on phone');
 await runs.getByRole('button',{name:'Stop sh -c gh run watch 123',exact:false}).click();
 await expect.poll(()=>f.mutations.findLast(m=>m.method==='CancelCommand')?.body.commandId).toBe('watch');
 for(const c of f.commands) if(c.sessionId===session.id) c.done=true;
 await expect(runs).toHaveCount(0);
 await expect(chat.locator('.chat-status')).toHaveText('Turn done');
 await expect(chat.locator('.live-activity[data-tone="busy"]')).toHaveCount(0);
 // A turn ending is not delivery. A merged PR, pending CI and a manual
 // release prerequisite coexist, then a new version closes the last step.
 const completion = chat.locator('.completion');
 await expect(completion).not.toHaveAttribute('data-tone','done');
 const next = f.sessions[1];
 Object.assign(next,{busy:false,status:'ready',agents:[{id:'root',status:'done',lastTurnStatus:'completed'}]});
 const follow = f.openEvents(next.id);
 follow.push({type:'operation_accepted',text:'Ship the CLI and publish python-connect.'},at(-20000));
 follow.push({type:'turn_ended',status:'completed'},at(-15000));
 const publish = (artifactId, complete) => f.artifacts.agentPut({collectionId:next.collectionId,sessionId:next.id,
   title:'Definition of done',kind:'todo-list',format:'json',artifactId,content:JSON.stringify({schema:'todo-list.v1',items:[
     {id:'fix',text:'Merge org/fastapi#153',status:'todo'},
     {id:'cli',text:'Merge org/cli#1473',status:'todo'},
     {id:'build',text:'You: Rebuild Codefly',status:complete?'done':'todo'},
     {id:'release',text:'Publish python-connect',status:complete?'done':'todo'},
   ]})});
 const task = publish(undefined,false);
 const pull = (key,category) => ({collectionId:next.collectionId,sessionId:next.id,role:'delivers',
   item:{kind:'pull_request',ref:{provider:'github',key},state:{category},pullRequest:{checks:'success',mergeable:true}}});
 const links = [pull('org/fastapi#153','merged'),pull('org/cli#1473','open')];
 Object.assign(links[1].item.pullRequest,{headSha:'a'.repeat(40),base:'main',head:'feature'});
 const changes=[];
 await page.route('**/SetPullTrigger', async route=>{
   const body=route.request().postDataJSON();
   changes.push(body);
   links[1].triggers=[{id:'grant-1',action:body.action,active:!body.cancel,status:body.cancel?'Cancelled':'Waiting',headSha:body.expectedHead,method:body.method}];
   await route.fulfill({json:links[1]});
 });
 await page.route('**/ListLinks', route=>route.fulfill({json:{links}}));
 await page.route('**/GetDeliveryOutcome', route=>route.fulfill({status:400,json:{code:'failed_precondition',message:'no delivery contract'}}));
 await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&collection=${next.collectionId}&session=${next.id}#token=${f.token}`);
 const progress=page.locator('.embedded-chat:visible .completion').first();
 await expect(progress.locator('summary')).toContainText('Needs you');
 await expect(progress.locator('summary')).toContainText('1/4');
 // Collapsed progress shares the existing header, leaving the transcript
 // room for the same choices, slash menu and checkpoint notices.
 assert.ok(await progress.evaluate(node=>{
   const header=node.closest('.chat-heading');
   if(!header) return false;
   const rect=node.getBoundingClientRect();
   const row=header.querySelector('.chat-heading-meta').getBoundingClientRect();
   return rect.right<=header.getBoundingClientRect().right && rect.bottom<=row.bottom+1;
 }), 'progress fits inside the two header lines');
 await expect(progress.locator('li')).toHaveCount(0);
 await expect(progress.locator('summary button')).toBeVisible();
 await progress.locator('summary strong').click();
 const add=progress.getByLabel('Add trigger for org/cli#1473');
 await add.selectOption('merge');
 await expect(progress).toContainText('Automatically merge aaaaaaaa into main');
 assert.equal(changes.length,0);
 await progress.getByLabel('Merge method').selectOption('merge');
 await progress.getByRole('button',{name:'Authorize automatic merge'}).click();
 await expect(progress.locator('summary')).toContainText('1 waiting');
 assert.equal(changes[0].expectedHead,'a'.repeat(40));
 assert.equal(changes[0].expectedBase,'main');
 assert.equal(changes[0].method,'merge');
 assert.equal(changes[0].sessionId,next.id);
 await progress.getByRole('button',{name:'Cancel Merge when green'}).click();
 await expect(progress).toContainText('Cancelled');
 assert.equal(changes[1].previousId,'grant-1');
 await expect(progress.locator('.completion-track span')).toHaveCount(4);
 await expect(progress.locator('li').nth(1)).toContainText('Ready to merge');
 const remainingOnly=progress.getByRole('button',{name:'Remaining only'});
 await remainingOnly.click();
 await expect(progress.locator('li')).toHaveCount(3);
 await expect(progress.locator('li').first()).toContainText('Ready to merge');
 await remainingOnly.click();
 await expect(progress.locator('li')).toHaveCount(4);
 assert.ok(await progress.evaluate(node=>node.scrollWidth<=node.clientWidth+1));
 await reviewShot(page,{path:'.cache/completion-needs-you.png'});
 links[1].item.state.category='merged';
 publish(task.id,true);
 await page.reload();
 await expect(progress.locator('summary strong')).toHaveText('Done');
 await expect(progress.locator('summary')).toContainText('4/4');
 const resume = progress.getByRole('button',{name:'Continue remaining work'});
 await progress.locator('summary').click();
 await expect(resume).toHaveCount(0);
 // A follow-up questions the verdict without changing the published checklist.
 follow.push({type:'operation_accepted',text:'Which version shipped?'},new Date().toISOString());
 follow.push({type:'turn_ended',status:'completed'},new Date().toISOString());
 await expect(progress.locator('.completion-next')).toHaveText('Checklist predates the latest request');
 await expect(progress.locator('summary strong')).toHaveText('Unconfirmed');
 await expect(progress.locator('.completion-count')).toHaveText('4/4');
 await expect(progress.locator('li')).toHaveCount(4);
 await expect(progress.locator('.completion-track span')).toHaveCount(4);
 await expect(resume).toHaveCount(0);
 publish(task.id,false);
 next.agents[0].turnEndedAtUnixMillis=String(Date.now()-15000);
 next.checklistProgress={artifactId:task.id,version:3,open:2,manual:1};
 await page.reload();
 await expect(progress.locator('summary strong')).toHaveText('Needs you');
 const draft=page.locator('.embedded-chat:visible .composer textarea').first();
 await draft.fill('Keep my draft');
 await expect(progress.locator('summary button')).toHaveCount(0);
 await draft.fill('');
 await expect(progress.locator('summary button')).toBeVisible();
 await reviewShot(page,{path:'.cache/completion-shortcut.png'});
 await page.setViewportSize({width:1440,height:900});
 await page.reload();
 await expect(progress.locator('summary button span')).toBeVisible();
 await expect(progress.locator('summary strong')).toHaveText('Needs you');
 await expect(page.locator('.panel-agents .agents-unfinished')).toContainText('1 unfinished');
 await reviewShot(page,{path:'.cache/completion-desktop.png'});
 await progress.locator('summary button').click({timeout:6000});
 await expect(progress).not.toHaveAttribute('open','');
 await expect.poll(()=>f.mutations.filter(m=>m.method==='Apply' && m.body.sessionId===next.id &&
   m.body.message?.text?.includes('Leave pending decisions and approvals untouched')).length).toBe(1);
 // Missing PR evidence leaves both rows open, even when marked done.
 f.artifacts.agentPut({collectionId:next.collectionId,sessionId:next.id,
   title:'Definition of done',kind:'todo-list',format:'json',artifactId:task.id,
   content:JSON.stringify({schema:'todo-list.v1',items:[
     ...Array.from({length:13},(_,i)=>({id:'step'+i,text:'Outcome '+i,status:'done'})),
     {id:'ci',text:'Checks pass on other/cli#1473',status:'done'},
     {id:'merge',text:'Merge other/cli#1473',status:'done'},
     ...['Write docs','Run tests','You: confirm'].map((text,i)=>({id:'open'+i,text,status:'todo'}))
   ]})});
 next.followThrough={};
 next.checklistProgress={artifactId:task.id,version:4,open:3,manual:1};
 let failSave=true;
 await page.route('**/SetFollowThrough', route=>{
   if(failSave){
     failSave=false;
     return route.fulfill({status:400,json:{code:'failed_precondition',message:'context deadline exceeded'}});
   }
   next.followThrough={enabled:route.request().postDataJSON().enabled || false,state:'waiting',reason:'PR status unavailable',attempts:2,supervised:true};
   return route.fulfill({json:{session:next}});
 });
 await page.reload();
 await expect(progress.locator('summary')).toContainText('13/18');
 await progress.locator('summary strong').click();
 await expect(progress.locator('li small').filter({hasText:'PR status unavailable'})).toHaveCount(2);
 await progress.getByRole('button',{name:'Remaining only'}).click();
 await expect(progress.locator('li')).toHaveCount(5);
 await reviewShot(page,{path:'.cache/completion-thirteen.png'});
 await progress.getByRole('button',{name:'Continue until done'}).click();
 await expect(progress).toContainText('The Runner did not answer in time. Try again.');
 await progress.getByRole('button',{name:'Continue until done'}).click();
 await expect(progress).toContainText('2/6 extra turns');
 await progress.getByRole('button',{name:'Stop automatic continuation'}).click();
 await expect(progress.getByRole('button',{name:'Continue until done'})).toBeVisible();
 delete next.followThrough;
 // No checklist: a person can ask for outcomes without sending a continuation.
 const unplanned={...next,id:'no-plan',conversationId:'no-plan',title:'Verify the rollout',checklistProgress:undefined};
 f.sessions.push(unplanned);
 const events=f.openEvents(unplanned.id);
 events.push({type:'operation_accepted',text:'Verify the rollout.'},at(-20000));
 events.push({type:'turn_ended',status:'completed'},at(-15000));
 await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/?view=chat&panel=unplanned-test&collection=${unplanned.collectionId}&session=${unplanned.id}#token=${f.token}`);
 const missingProgress=page.locator('.completion:visible').first();
 const missingDraft=page.locator('.composer textarea:visible').first();
 await expect(missingProgress.locator('summary strong')).toHaveText('Unconfirmed');
 await missingProgress.locator('summary').click();
 await expect(progress).toContainText('Your request · Verify the rollout.');
 const ask=missingProgress.getByRole('button',{name:'Ask agent for checklist'});
 await expect(ask).toBeVisible();
 await missingDraft.fill('Keep this draft');
 await expect(ask).toHaveCount(0);
 await missingDraft.fill('');
 await ask.click();
 await expect.poll(()=>f.mutations.filter(m=>m.method==='Apply' && m.body.sessionId===unplanned.id &&
   m.body.message?.text?.includes('Only update the checklist')).length).toBe(1);
 await drainPageErrors(errors);assert.deepEqual(errors,[]);
 console.log('PASS live bar: step with real command and directory, elapsed, managed output tail (3 lines, more, console), Stop command vs Interrupt, step in words, Move to background for a listening lazybox run (then out of the bar) and the may-never-end hint for a shell step, sub-agents in the bar, reduced motion, phone width, leaves when the turn ends. Fixture only.');
}finally{await browser?.close();await server.close();await f.close();}
