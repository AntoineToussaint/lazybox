// Workspace terminal panel against the fake Runner: open from the header,
// type into the shell, open one in a member repository, close it, and
// re-attach after a reload without starting another shell. WebKit by default
// (the desktop app's engine); TEST_CHROMIUM=1 runs Chromium.
import {testViteCache} from './fixtures/vite-cache.mjs';
import {createServer} from './fixtures/vite-cache.mjs';
import react from '@vitejs/plugin-react';
import {webkit, chromium, expect} from './fixtures/playwright.mjs';
import {fileURLToPath} from 'node:url';
import assert from 'node:assert/strict';
import {startRunnerFixture} from './fixtures/runner-ui.mjs';
import { collectPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';
import { logFocus } from './fixtures/focus-log.mjs';

import { reviewShot } from './fixtures/review-shot.mjs';
const fixture=await startRunnerFixture();
const chatEvents=fixture.openEvents('alpha-session');
const server=await createServer({...testViteCache(import.meta.url),configFile:false,root:fileURLToPath(new URL('../apps/web',import.meta.url)),plugins:[react()],server:{host:'127.0.0.1',port:0,proxy:{'/lazybox.bench.v1.RunnerService/':{target:fixture.url}}}});
const calls=method=>fixture.calls.filter(call=>call.method===method);
let browser;
try {
 await server.listen();browser=await (process.env.TEST_CHROMIUM?chromium:webkit).launch();
 const context=await browser.newContext({viewport:{width:1440,height:900}});
 const page=await context.newPage();
 const errors=await collectPageErrors(page);
 await logFocus(page);
 const reload=async()=>{await page.reload();await expect(page.locator('.panel-terminal').getByTestId('terminal')).toContainText('ran: ls -la');};
 await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&collection=alpha&session=alpha-session#token=${fixture.token}`);
 await expect(page.locator('.panel-chat').getByRole('textbox',{name:'Message',exact:true})).toBeVisible();
 assert.equal(calls('OpenTerminal').length,0,'showing a workspace never starts a shell');

 await page.getByRole('button',{name:'Open terminal',exact:true}).click();
 const panel=page.locator('.panel-terminal');
 const screen=panel.getByTestId('terminal');
 await expect(screen).toContainText('fixture shell in Alpha feature');
 await expect.poll(()=>calls('OpenTerminal').length).toBe(1);
 assert.equal(calls('OpenTerminal')[0].body.collectionId,'alpha');
 // The view fits the panel and tells the Runner its real size.
 await expect.poll(()=>calls('ResizeTerminal').length).toBeGreaterThan(0);
 const [first]=fixture.terminals.values();
 assert.ok(first.cols>20&&first.rows>3&&!(first.cols===80&&first.rows===24),`fitted size ${first.cols}x${first.rows}`);
 // The Runner restarting while the panel resizes: the size is owed, not an
 // error. Nothing red appears, and the Runner gets the new size once it answers.
 {
  const refused=[];const watch=response=>{if(response.url().endsWith('/ResizeTerminal')&&response.status()===503)refused.push(response.url());};
  page.on('response',watch);
  const before=`${first.cols}x${first.rows}`;
  fixture.runner.down=true;
  await page.setViewportSize({width:1180,height:760});
  await expect.poll(()=>refused.length,{message:'a resize was tried while the Runner was down'}).toBeGreaterThan(0);
  await expect(panel).not.toContainText('Terminal resize failed');
  fixture.runner.down=false;
  await expect.poll(()=>`${first.cols}x${first.rows}`,{message:'the size reached the Runner once it answered'}).not.toBe(before);
  await expect(panel).not.toContainText('Terminal resize failed');
  page.off('response',watch);
  await page.setViewportSize({width:1440,height:900});
  await expect.poll(()=>`${first.cols}x${first.rows}`).toBe(before);
 }
 // It opens beside the conversation, full height, rather than as a row under the page.
 const box=locator=>locator.boundingBox();
 let chatBox=await box(page.locator('.panel-chat')),termBox=await box(panel);
 assert.ok(termBox.x>=chatBox.x+chatBox.width-8,`terminal docks right of the chat (${termBox.x} vs ${chatBox.x+chatBox.width})`);
 assert.ok(Math.abs(termBox.y-chatBox.y)<8&&termBox.height>600,'the docked terminal spans the page height');
 assert.ok(termBox.width>350,'a side terminal keeps enough columns');
 await expect(screen.locator('textarea')).toBeFocused();
 // Asking again focuses the open terminal: no second panel, no second shell.
 await page.locator('.panel-chat').getByRole('textbox',{name:'Message',exact:true}).focus();
 await page.getByRole('button',{name:'Open terminal',exact:true}).click();
 await expect(screen.locator('textarea')).toBeFocused();
 await expect(page.locator('.panel-terminal')).toHaveCount(1);
 assert.equal(calls('OpenTerminal').length,1,'showing the open terminal does not start another shell');

 await screen.click();await page.keyboard.type('ls -la');await page.keyboard.press('Enter');
 await expect(screen).toContainText('ran: ls -la');
 assert.equal(first.input.join(''),'ls -la\r','keystrokes reach the shell in order');
 // Keys typed while the Runner is away are kept, not dropped, and typed once it answers;
 // a chunk whose answer was lost on the way back is sent again and typed once.
 {
  first.input.length=0;
  fixture.runner.down=true;
  await screen.click();await page.keyboard.type('pwd');
  await expect(panel).not.toContainText('Terminal input failed');
  await expect(panel).not.toContainText('Runner unreachable');
  fixture.runner.down=false;
  await expect.poll(()=>first.input.join(''),{message:'keys typed during the outage arrive after it'}).toBe('pwd');
  fixture.loseWriteReplies=1;
  await page.keyboard.type('!');
  await expect.poll(()=>first.input.join('')).toBe('pwd!');
  await page.keyboard.press('Enter');
  await expect.poll(()=>first.input.join(''),{message:'a chunk sent again was typed twice, or lost'}).toBe('pwd!\r');
  await expect(panel).not.toContainText('Terminal input failed');
  first.input.length=0;
 }

 // Select a single word in xterm beside an existing conversation draft.
 const composer=page.locator('.panel-chat').getByRole('textbox',{name:'Message',exact:true});
 await composer.fill('Please explain');
 const banner=screen.locator('.xterm-rows > div').filter({hasText:'fixture shell in Alpha feature'}).first();
 const bannerBox=await banner.boundingBox();
 await page.mouse.dblclick(bannerBox.x+12,bannerBox.y+bannerBox.height/2);
 const share=panel.getByRole('button',{name:'Add selection to draft',exact:true});
 await expect(share).toBeVisible();
 const applied=calls('Apply').length;
 await share.click();
 await expect(composer).toHaveValue(/^Please explain\s+`{3}[^\n]*\nfixture\n`{3}$/);
 await expect(share).toHaveCount(0);
 assert.equal(calls('Apply').length,applied,'sharing prepares a draft');
 await composer.fill('');

 // ── Links: a sign-in URL that wraps across rows is one link, underlined with a pointer on hover; a click on any
 // part of it opens the whole address; a drag selects text and opens nothing; the right-click menu offers it.
 const signIn='https://accounts.example.com/o/oauth2/auth?response_type=code&client_id=32555940559.apps.example.com&redirect_uri=https%3A%2F%2Fsdk.example.com%2Fauthcode.html&scope=openid+https%3A%2F%2Fwww.example.com%2Fauth%2Fuserinfo.email+https%3A%2F%2Fwww.example.com%2Fauth%2Fcloud-platform+https%3A%2F%2Fwww.example.com%2Fauth%2Fappengine.admin+https%3A%2F%2Fwww.example.com%2Fauth%2Fsqlservice.login+https%3A%2F%2Fwww.example.com%2Fauth%2Fcompute+https%3A%2F%2Fwww.example.com%2Fauth%2Faccounts.reauth&state=Qx7fZk2bH0wLm4&prompt=consent&token_usage=remote&access_type=offline&code_challenge=AbCdEf0123456789_-AbCdEf0123456789_-AbCdEf0&code_challenge_method=S256';
 assert.ok(signIn.length>3*first.cols,`the address spans at least three rows of ${first.cols}`);
 await page.evaluate(()=>{window.__opened=[];window.open=url=>{window.__opened.push(String(url));return null;};});
 const linksOpened=()=>page.evaluate(()=>window.__opened);
 fixture.terminalOutput(first,`Go to the following link in your browser, and complete the sign-in prompts:\r\n\r\n    ${signIn}\r\n\r\nOnce finished, enter the verification code provided in your browser: `);
 await expect(screen).toContainText('enter the verification code');
 const rows=screen.locator('.xterm-rows > div');
 const at=(await rows.allTextContents()).findIndex(text=>text.includes('https://accounts'));
 assert.ok(at>=0,'the address is on screen');
 // The middle of the second row: the address's continuation, not its start.
 const row=await rows.nth(at+1).boundingBox();
 const middle={x:row.x+row.width/2,y:row.y+row.height/2};
 await page.mouse.move(middle.x,middle.y-30);await page.mouse.move(middle.x,middle.y,{steps:3});
 await expect(screen.locator('.xterm-screen')).toHaveClass(/xterm-cursor-pointer/);
 await expect(rows.nth(at).locator('span[style*="underline"]').first()).toContainText('https://accounts');
 await expect(rows.nth(at+2).locator('span[style*="underline"]').first()).toBeVisible();
 await page.mouse.down();await page.mouse.up();
 await expect.poll(linksOpened).toEqual([signIn]);
 // A drag across the address selects it and opens nothing.
 await page.mouse.move(row.x+20,middle.y);await page.mouse.down();await page.mouse.move(row.x+row.width/2,middle.y,{steps:6});await page.mouse.up();
 await page.waitForTimeout(200);
 assert.deepEqual(await linksOpened(),[signIn],'a drag does not open the link');
 // Right-click: open in the browser or the Web panel, or copy the link; the right-click itself opens nothing.
 await page.mouse.move(middle.x,middle.y);
 await expect(screen.locator('.xterm-screen')).toHaveClass(/xterm-cursor-pointer/);
 await page.mouse.click(middle.x,middle.y,{button:'right'});
 const linkMenu=page.locator('.context-menu[data-depth="0"]');
 const linkItems=await linkMenu.locator('.context-menu-label').allTextContents();
 assert.deepEqual(linkItems.slice(0,4),['Open in your browser','Open in Lazybox','Open in a new Lazybox panel','Copy link'],`link menu: ${linkItems}`);
 assert.ok(linkItems.includes('Copy')&&linkItems.includes('Add selection to draft'),'the terminal items follow');
 await linkMenu.getByRole('menuitem',{name:'Open in your browser'}).click();
 await expect.poll(linksOpened).toEqual([signIn,signIn]);
 await reviewShot(page, {path:'/tmp/lazybox-terminal-link.png'});
 await screen.click();

 await panel.getByLabel('Terminal directory').selectOption('api');
 await panel.getByRole('button',{name:'New terminal',exact:true}).click();
 await expect(panel.getByRole('tab',{name:'api',exact:true})).toHaveAttribute('aria-selected','true');
 await expect(screen).toContainText('fixture shell in Alpha feature / api');
 assert.equal(calls('OpenTerminal').at(-1).body.directory,'api');
 const strip = panel.getByRole('tablist',{name:'Terminals'});
 const overflow = await strip.evaluate(node => {
  node.style.maxWidth = '160px';
  const scrollable = node.scrollWidth > node.clientWidth;
  const clearance = node.getBoundingClientRect().bottom - node.querySelector('.terminal-tab').getBoundingClientRect().bottom;
  node.style.removeProperty('max-width');
  return {scrollable,clearance};
 });
 assert.ok(overflow.scrollable && overflow.clearance >= 8, 'the horizontal scrollbar has room below the terminal tabs');
 await reviewShot(page, {path:'/tmp/lazybox-terminal.png'});
 await panel.getByRole('button',{name:'Close terminal api',exact:true}).click();
 await expect(panel.getByRole('tab',{name:'api',exact:true})).toHaveCount(0);
 await expect(panel.getByRole('tab',{name:'Workspace root',exact:true})).toHaveAttribute('aria-selected','true');
 await expect(screen).toContainText('ran: ls -la');

 // A reload re-attaches to the running shell with its scrollback.
 const opened=calls('OpenTerminal').length;
 await reload();
 assert.equal(calls('OpenTerminal').length,opened,'re-attaching does not start another shell');

 // Rearranging never remounts a neighbour: the chat keeps its element and its event stream.
 await page.locator('.panel-chat').evaluate(node=>{node.dataset.qaIdentity='kept';});
 const streams=calls('WatchEvents').length;
 // × closes the panel; the shell keeps running and the header brings it back, re-attached.
 await page.getByRole('button',{name:'Close Terminal panel',exact:true}).click();
 await expect(page.locator('.panel-terminal')).toHaveCount(0);
 await expect(page.locator('.panel-chat').getByRole('textbox',{name:'Message',exact:true})).toBeFocused();
 await page.getByRole('button',{name:'Open terminal',exact:true}).click();
 await expect(page.locator('.panel-terminal').getByTestId('terminal')).toContainText('ran: ls -la');
 assert.equal(calls('OpenTerminal').length,opened,'reopening the panel re-attaches to the running shell');

 // The group menu (right-click a tab) docks the command output on the right, and a reload keeps the arrangement.
 await page.getByRole('tab',{name:'Command output',exact:true}).click({button:'right'});
 await page.getByRole('menuitem',{name:'Dock right',exact:true}).click();
 const output=page.locator('.panel-console');
 const arrangement=async()=>{const [c,t,o]=await Promise.all([box(page.locator('.panel-chat')),box(page.locator('.panel-terminal')),box(output)]);return {c,t,o};};
 await expect.poll(async()=>{const a=await arrangement();return a.o.x>=a.t.x+a.t.width-8&&a.t.x>=a.c.x+a.c.width-8;},{message:'chat | terminal | output'}).toBe(true);
 let shown=await arrangement();
 assert.ok(shown.o.height>600,'output docked right spans the page height');
 assert.equal(await page.locator('.panel-chat').getAttribute('data-qa-identity'),'kept','closing and docking neighbours keeps the chat mounted');
 assert.equal(calls('WatchEvents').length,streams,'the chat did not reconnect');
 await reviewShot(page, {path:'/tmp/lazybox-docked-panels.png'});
 await reload();
 const restored=await arrangement();
 assert.ok(Math.abs(restored.o.x-shown.o.x)<4&&Math.abs(restored.t.x-shown.t.x)<4,'reload keeps the docked layout');

 await page.locator('.panel-chat').evaluate(node=>{node.dataset.qaIdentity='kept';});
 // Keyboard only: the group menu docks the terminal left, and the next terminal opens where it was last docked.
 await page.getByLabel('Terminal panel actions',{exact:true}).focus();
 await page.keyboard.press('Enter');
 await expect(page.getByRole('button',{name:/^Split right/})).toBeFocused();
 // Each item lays its icon beside its label, apart (the shell's generic menu rule does not win).
 const itemLayout=await page.getByRole('button',{name:/^Split right/}).evaluate(node=>{const icon=node.querySelector('svg').getBoundingClientRect(),label=node.querySelector('span').getBoundingClientRect();return {display:getComputedStyle(node).display,gap:label.left-icon.right,offset:Math.abs((icon.top+icon.bottom)/2-(label.top+label.bottom)/2)};});
 assert.equal(itemLayout.display,'flex','a group menu item is a row');
 assert.ok(itemLayout.gap>=6&&itemLayout.offset<=2,`icon and label side by side, apart and centred (${JSON.stringify(itemLayout)})`);
 await page.getByRole('button',{name:'Dock left',exact:true}).focus();
 await page.keyboard.press('Enter');
 await expect.poll(async()=>{const a=await arrangement();return a.t.x+a.t.width<=a.c.x+8;},{message:'terminal docked left of the chat'}).toBe(true);
 await page.getByRole('button',{name:'Close Terminal panel',exact:true}).click();
 await page.getByRole('button',{name:'Open terminal',exact:true}).click();
 await expect(page.locator('.panel-terminal').getByTestId('terminal')).toContainText('ran: ls -la');
 shown=await arrangement();
 assert.ok(shown.t.x+shown.t.width<=shown.c.x+8,'a reopened terminal returns to the side it was last docked at');
 // The workspace list keeps the page edge whatever is docked.
 const list=await box(page.locator('.page-layout .panel-collections'));
 assert.ok(list.x<shown.t.x,'workspace list stays leftmost');

 // Dragging a tab onto the lower part of the conversation docks the terminal below it.
 const tab=await page.getByRole('tab',{name:'Terminal',exact:true}).boundingBox(),chatArea=await box(page.locator('.panel-chat'));
 await page.mouse.move(tab.x+tab.width/2,tab.y+tab.height/2);await page.mouse.down();
 await page.mouse.move(tab.x+tab.width/2+12,tab.y+tab.height/2+12,{steps:4});
 await page.mouse.move(chatArea.x+chatArea.width/2,chatArea.y+chatArea.height-30,{steps:10});
 await expect(page.locator('.dv-drop-target-anchor, .dv-drop-target-selection').first()).toBeVisible();
 await reviewShot(page, {path:'/tmp/lazybox-drag-bottom.png'});
 await page.mouse.up();
 await expect.poll(async()=>{const a=await arrangement();return a.t.y>=a.c.y+a.c.height-8;},{message:'dragging to the bottom of the chat docks the terminal below it'}).toBe(true);
 await reviewShot(page, {path:'/tmp/lazybox-dragged-terminal.png'});
 assert.equal(await page.locator('.panel-chat').getAttribute('data-qa-identity'),'kept');
 await expect(page.locator('.panel-terminal').getByTestId('terminal')).toContainText('ran: ls -la');

 // A closed panel comes back from the Panels menu, where it was last docked.
 await page.getByRole('button',{name:'Close Command output panel',exact:true}).click();
 await expect(output).toHaveCount(0);
 await page.locator('summary[aria-label="Panels"]').click();
 await page.getByRole('button',{name:'Show Command output',exact:true}).click();
 await expect(output).toBeVisible();
 shown=await arrangement();
 assert.ok(shown.o.x>=shown.c.x+shown.c.width-8,'output returns at the side it was last docked');

 // On a phone, one panel at a time: no docking menu, a reachable ×, no page overflow.
 await page.setViewportSize({width:390,height:844});
 await page.getByRole('navigation',{name:'Workspace panels'}).getByRole('button',{name:'Terminal',exact:true}).click();
 await expect(page.locator('.panel-terminal').getByTestId('terminal')).toBeVisible();
 await expect(page.getByLabel('Terminal panel actions',{exact:true})).toHaveCount(0);
 await expect(page.getByRole('button',{name:'Close Terminal panel',exact:true})).toBeVisible();
 assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth),false,'no horizontal overflow on a phone');
 await reviewShot(page, {path:'/tmp/lazybox-terminal-phone.png'});
 await page.getByRole('button',{name:'Close Terminal panel',exact:true}).click();
 await expect(page.locator('.panel-terminal')).toHaveCount(0);
 await expect(page.locator('.panel-chat')).toBeVisible();
 assert.equal(calls('OpenTerminal').length,opened);
 // A shell that exits cleanly closes its tab, and the panel with the last one.
 await page.setViewportSize({width:1300,height:850});
 await page.getByRole('button',{name:'Open terminal',exact:true}).click();
 const last=page.locator('.panel-terminal').getByTestId('terminal');await expect(last).toBeVisible();
 await last.click();await page.keyboard.type('exit');await page.keyboard.press('Enter');
 await expect(page.locator('.panel-terminal')).toHaveCount(0);
 await expect(page.locator('.panel-chat')).toBeVisible();
 // Closing the only tab by hand also dismisses its panel and returns focus to chat.
 await page.getByRole('button',{name:'Open terminal',exact:true}).click();
 await panel.getByRole('button',{name:'Close terminal Workspace root',exact:true}).click();
 await expect(panel).toHaveCount(0);
 await expect(page.locator('.panel-chat').getByRole('textbox',{name:'Message',exact:true})).toBeFocused();
 const openedBeforeHandoff=calls('OpenTerminal').length;
 // A handoff in chat opens a PTY only after the owner reviews and accepts.
 const handoff={type:'terminal_handoff',status:'pending',name:'alpha',text:'/fixture/collections/alpha',providerDataJson:Buffer.from(JSON.stringify(['acme','login','team blue',''])).toString('base64')};
 // Reviewed before it runs: every character visible (an ESC is \e), the folder named from the workspace.
 const reviewed={...handoff,text:'/fixture/collections/alpha/api/scripts',providerDataJson:Buffer.from(JSON.stringify(['acme','login','team blue','','safe\u001b[2Kgone'])).toString('base64')};
 for(let i=0;i<25;i++){
  chatEvents.push({type:'operation_accepted',text:'Earlier question '+i});
  chatEvents.push({type:'message_delta',text:'Earlier answer '+i});
 }
 fixture.sessions[0].pending=[{type:'terminal_handoff',requestId:'declined',text:'Run an interactive command'}];
 chatEvents.push({...reviewed,requestId:'declined'});
 const declined=page.getByRole('article',{name:'Interactive command'}).filter({hasText:'safe'});
 await expect(declined.locator('pre')).toHaveText("acme login 'team blue' '' $'safe\\e[2Kgone'");
 const messages=page.locator('.messages:visible');
 await messages.evaluate(node=>{node.scrollTop=0;node.dispatchEvent(new Event('scroll'));});
 const reviewTerminal=page.getByRole('button',{name:'Review terminal request'});
 await expect(reviewTerminal).toBeVisible({timeout:15000});
 await reviewTerminal.click();
 await expect(declined.getByRole('button',{name:'Decline',exact:true})).toBeInViewport();
 await page.getByRole('button',{name:'Jump to latest'}).click();
 // Following the newest reply can leave a pending approval outside the mounted tail.
 for(let i=0;i<45;i++)chatEvents.push({type:'operation_accepted',text:'Later prompt '+i});
 await expect(declined).toHaveCount(0);
 await expect(page.getByRole('button',{name:'Jump to latest'})).toHaveCount(0);
 // A newer handoff stays actionable while the earlier one is outside the mounted tail.
 fixture.sessions[0].pending.unshift({type:'terminal_handoff',requestId:'concurrent',text:'Another terminal'});
 chatEvents.push({...handoff,requestId:'concurrent'});
 const earlierReview=page.getByRole('button',{name:'Review terminal request 2',exact:true});
 await expect(earlierReview).toBeVisible({timeout:15000});
 await earlierReview.click();
 await expect(declined.locator('pre')).toBeInViewport();
 for(const button of await declined.locator('[data-terminal-decision] button').all()){
  await expect.poll(()=>button.evaluate(node=>{
   const box=node.getBoundingClientRect();
   return node.contains(document.elementFromPoint(box.x+box.width/2,box.y+box.height/2));
  })).toBe(true);
 }
 await expect(declined.getByRole('button',{name:'Decline',exact:true})).toBeInViewport();
 const directory=declined.getByText('Working directory · api/scripts');
 await expect(declined.getByText(reviewed.text,{exact:true})).toBeHidden();
 await directory.click();
 await expect(declined.getByText(reviewed.text,{exact:true})).toBeVisible();
 await declined.getByRole('button',{name:'Decline',exact:true}).click();
 await expect(declined).toContainText('Interactive command declined');
 chatEvents.push({...handoff,requestId:'concurrent',status:'declined'});
 fixture.sessions[0].pending=[];
 await page.getByRole('button',{name:'Jump to latest'}).click();
 await expect(panel).toHaveCount(0);
 const longArgv=['fixture-tool',...Array.from({length:80},(_,i)=>'argument-with-a-long-value-'+i)];
 chatEvents.push({...reviewed,requestId:'expired',providerDataJson:Buffer.from(JSON.stringify(longArgv)).toString('base64')});
 chatEvents.push({...reviewed,requestId:'expired',status:'expired'});
 const expired=page.getByRole('article',{name:'Interactive command'}).filter({hasText:'Interactive command request expired'});
 await expect(expired).toContainText('The command did not run');
 await expect(expired.locator('pre')).toBeHidden();
 await expect(expired.getByRole('button',{name:'Show terminal'})).toHaveCount(0);
 await reviewShot(expired, {path:'.cache/terminal-request-expired.png'});
 await expired.getByText('View command',{exact:true}).click();
 await expect(expired.locator('pre')).toBeVisible();
 await expect(expired.locator('pre')).toHaveText(longArgv.join(' '));
 await expect(expired.getByRole('button',{name:'Run and take over'})).toHaveCount(0);
 // Playwright scrolls a button into view before pressing it. Moved up even a little by that, the chat stops
 // following, as it does for a reader, and a new card waits below: go to it as a person does.
 const arrived=async shown=>{await expect(async()=>{
  const jump=page.getByRole('button',{name:'Jump to latest'});
  if(await jump.count())await jump.first().click({timeout:1000});
  await expect(shown).toBeVisible({timeout:500});
 }).toPass({timeout:10000});};
 chatEvents.push({...handoff,requestId:'accepted'});
 const accepted=page.getByRole('article',{name:'Interactive command'}).last();
 await arrived(accepted.getByRole('button',{name:'Run and take over'}));
 assert.equal(calls('DecideTerminalHandoff').length,1);
 await accepted.getByRole('button',{name:'Run and take over'}).click();
 await expect(screen).toContainText('Enter device code');
 await expect(accepted).toContainText('Terminal waiting for you');
 await expect(accepted.getByRole('status')).toContainText('Enter device code:');
 await expect(screen.locator('textarea')).toBeFocused();
 await page.keyboard.type('typedmarker');
 await expect.poll(()=>fixture.terminals.get('interactive-accepted')?.input.join('')).toBe('typedmarker');
 await expect(accepted).toContainText('Interactive command running',{timeout:10000});
 await expect(accepted).not.toContainText('typedmarker');
 chatEvents.push({...handoff,requestId:'accepted',status:'finished',text:'interactive-accepted'});
 await expect(accepted).toContainText('Interactive command finished');
 // A later reply can still point to a finished command. Open its retained output from the tail.
 fixture.terminals.get('interactive-accepted').done=true;
 for(let i=0;i<45;i++)chatEvents.push({type:'operation_accepted',text:'After exit '+i});
 const shortcuts=page.locator('.chat-scroll-actions');
 const finishedShortcut=shortcuts.getByRole('button',{name:'Show terminal · finished'});
 await expect(finishedShortcut).toBeVisible({timeout:10000});
 await page.getByRole('button',{name:'Close Terminal panel',exact:true}).click();
 await expect(panel).toHaveCount(0);
 await finishedShortcut.click();
 await expect(screen).toHaveAttribute('data-terminal-id','interactive-accepted');
 await expect(shortcuts.getByText('Jump to latest')).toHaveCount(0);
 await expect(finishedShortcut).toHaveCount(0);
 // Full Access has no prior decision card. Surface its live prompt even outside the mounted tail.
 const direct={...fixture.terminals.get('interactive-accepted'),id:'interactive-direct',done:false,title:'Direct command',input:[],clients:new Set(),handoffPrompt:"Type 'render':"};
 fixture.terminals.set(direct.id,direct);
 chatEvents.push({...handoff,requestId:'direct',status:'running',text:direct.id,providerDataJson:Buffer.from(JSON.stringify({cwd:handoff.text,argv:['example','render']})).toString('base64')});
 const prompt=page.getByRole('status').filter({hasText:"Type 'render':"});
 await arrived(prompt);
 // Wait for the panel's independent poll before testing the stale prompt click.
 await expect(panel.getByRole('tab',{name:'Direct command',exact:true})).toHaveAttribute('aria-selected','false');
 for(let i=0;i<45;i++)chatEvents.push({type:'operation_accepted',text:'While running '+i});
 const waiting=page.getByRole('button',{name:'Terminal waiting for you',exact:true});
 await expect(waiting).toBeVisible({timeout:10000});
 // The prompt clears between polls. Clicking must recheck before opening a terminal.
 direct.handoffPrompt='';
 await waiting.click();
 await expect(waiting).toHaveCount(0,{timeout:3000});
 await expect(screen).toHaveAttribute('data-terminal-id','interactive-accepted');
 await expect(shortcuts.getByRole('button',{name:'Show terminal',exact:true})).toBeVisible();
 direct.handoffPrompt="Type 'render':";
 await expect(waiting).toBeVisible({timeout:10000});
 await waiting.click();
 await expect(screen).toHaveAttribute('data-terminal-id',direct.id);
 await expect(waiting).toHaveCount(0);
 // Opening a terminal leaves the reader at the tail. The quiet shortcut can reopen it.
 await expect(shortcuts.getByText('Jump to latest')).toHaveCount(0);
 const runningShortcut=shortcuts.getByRole('button',{name:'Show terminal',exact:true});
 await expect(runningShortcut).toBeVisible();
 await runningShortcut.click();
 await expect(screen).toHaveAttribute('data-terminal-id',direct.id);
 await expect(waiting).toHaveCount(0);
 direct.output=Buffer.concat([direct.output,Buffer.from('Next prompt: ')]);
 direct.handoffPrompt='Next prompt:';
 await expect(waiting).toBeVisible({timeout:10000});
 // No final transcript event arrives. The live list must still retire the card.
 direct.done=true;
 await expect(waiting).toHaveCount(0,{timeout:10000});
 fixture.terminals.delete(direct.id);
 chatEvents.push({...handoff,requestId:'stale'});
 const stale=page.getByRole('article',{name:'Interactive command'}).last();
 await page.route('**/DecideTerminalHandoff', route=>route.fulfill({status:404,contentType:'application/json',body:JSON.stringify({code:'not_found',message:'Handoff missing'})}),{times:1});
 await arrived(stale.getByRole('button',{name:'Run and take over'}));
 await stale.getByRole('button',{name:'Run and take over'}).click();
 await expect(stale).toContainText('Check the terminal and conversation history');
 await expect(stale).not.toContainText('did not run');
 chatEvents.push({...handoff,requestId:'private-choice',terminalAgentInput:true});
 const privateChoice=page.getByRole('article',{name:'Interactive command'}).last();
 await arrived(privateChoice.getByRole('button',{name:'Run privately'}));
 await privateChoice.getByRole('button',{name:'Run privately'}).click();
 await expect(screen).toHaveAttribute('data-terminal-id','interactive-private-choice');
 await expect(panel.getByText(/Private terminal ·/)).toBeVisible();
 await expect(panel.getByRole('button',{name:'Return control to agent'})).toHaveCount(0);
 chatEvents.push({...handoff,requestId:'observer',terminalAgentRead:true});
 const observer=page.getByRole('article',{name:'Interactive command'}).last();
 await arrived(observer.getByRole('button',{name:'Run with read-only access'}));
 await expect(observer).toContainText('echoed input');
 await observer.getByRole('button',{name:'Run with read-only access'}).click();
 await expect(screen).toHaveAttribute('data-terminal-id','interactive-observer');
 await expect(observer.getByRole('status')).toContainText('Enter device code:');
 await expect(panel.getByText(/including echoed input/)).toBeVisible();
 await expect(panel.getByRole('button',{name:'Return control to agent'})).toHaveCount(0);
 chatEvents.push({...handoff,requestId:'observer',status:'finished',text:'interactive-observer'});
 chatEvents.push({...handoff,requestId:'agent-input',terminalAgentInput:true,providerDataJson:Buffer.from(JSON.stringify(['example','deploy'])).toString('base64')});
 const shared=page.getByRole('article',{name:'Interactive command'}).last();
 await arrived(shared.getByRole('button',{name:'Run with agent input'}));
 await expect(shared.locator('pre')).toHaveText('example deploy');
 await expect(shared).toContainText('additional commands without asking again');
 const decided=calls('DecideTerminalHandoff').length;
 await shared.getByRole('button',{name:'Run with agent input'}).click();
 // The decision is sent after the click returns: wait for that request, then read it.
 await expect.poll(()=>calls('DecideTerminalHandoff').length).toBe(decided+1);
 assert.equal(calls('DecideTerminalHandoff').at(-1).body.allowAgentInput,true);
 await expect(shared).toContainText('Interactive command running');
 // The shell exits on the Runner before its final status reaches the terminal view.
 await expect(screen).toHaveAttribute('data-terminal-id','interactive-agent-input');
 await expect(panel.getByText('Agent controls the keyboard')).toBeVisible();
 await screen.click();
 await page.keyboard.type('blocked');
 // Lists asked for before taking control, and answered after it, still say the
 // agent has the keyboard. Cards ask for lists too, and nothing tells the
 // requests apart, so hold them all. Only the panel shows a terminal's name, so
 // the name these lists give it says when the panel has applied its own.
 let releaseLists;
 const listsReleased=new Promise(resolve=>{releaseLists=resolve;});
 const holdList=async route=>{
  const response=await route.fetch(),body=await response.json();
  for(const terminal of body.terminals||[])if(terminal.id==='interactive-agent-input')Object.assign(terminal,{keyboardControl:'agent',title:'older-list',cwd:'/older-list',directory:'older-list'});
  await listsReleased;
  await route.fulfill({response,json:body}).catch(()=>{});
 };
 await page.route('**/ListTerminals',holdList);
 // The panel asks every 2 s, unless it waits for a list. After three ticks of a
 // timer as long in the same page, the list it waits for is one of those held.
 await page.evaluate(()=>new Promise(resolve=>{let ticks=0;const timer=setInterval(()=>{if(++ticks===3){clearInterval(timer);resolve();}},2000);}));
 // A letter typed as soon as the panel says the person has the keyboard must
 // arrive. The observer types it right after React's commit, before any effect
 // React runs later.
 await panel.evaluate(node=>{
  const observer=new MutationObserver(()=>{
   if(!node.textContent.includes('You control the keyboard'))return;
   observer.disconnect();
   const input=node.querySelector('.xterm-helper-textarea');
   window.firstLetter={focused:document.activeElement===input,readOnly:input.readOnly};
   input.dispatchEvent(new InputEvent('input',{data:'!',inputType:'insertText',bubbles:true}));
  });
  observer.observe(node,{childList:true,characterData:true,subtree:true});
  // It must accept typing by the time it takes the focus, too.
  node.querySelector('.xterm-helper-textarea').addEventListener('focus',event=>{window.readOnlyAtFocus=event.target.readOnly;},{once:true});
 });
 await panel.getByRole('button',{name:'Take control'}).click();
 await expect(panel.getByText('You control the keyboard')).toBeVisible();
 await page.keyboard.type('mine');
 await expect.poll(()=>fixture.terminals.get('interactive-agent-input').input.join(''),{message:'the first letter after taking control arrives'}).toBe('!mine');
 assert.deepEqual(await page.evaluate(()=>({...window.firstLetter,readOnlyAtFocus:window.readOnlyAtFocus})),{focused:true,readOnly:false,readOnlyAtFocus:false});
 // Another tab and back: the panel has drawn no newer list, but knows the answer.
 const ownTab=panel.locator('.terminal-tab.selected').getByRole('tab'),otherTab=panel.locator('.terminal-tab:not(.selected)').getByRole('tab').first();
 const ownName=await ownTab.textContent();
 await otherTab.click();
 await expect(screen).not.toHaveAttribute('data-terminal-id','interactive-agent-input');
 await panel.getByRole('tab',{name:ownName,exact:true}).last().click();
 await expect(screen).toHaveAttribute('data-terminal-id','interactive-agent-input');
 await expect(panel.getByText('You control the keyboard')).toBeVisible();
 await panel.evaluate(node=>{
  window.olderList='';
  const observer=new MutationObserver(()=>{
   if(!node.querySelector('.terminal-tabs').innerHTML.includes('older-list'))return;
   observer.disconnect();
   window.olderList=node.querySelector('.terminal-control').textContent;
  });
  observer.observe(node,{childList:true,characterData:true,attributes:true,subtree:true});
 });
 releaseLists();
 await expect.poll(()=>page.evaluate(()=>window.olderList),{message:'the panel applies its older list, and the person keeps the keyboard'}).toContain('You control the keyboard');
 await page.unroute('**/ListTerminals',holdList);
 await panel.getByRole('button',{name:'Return control to agent'}).click();
 await expect(panel.getByText('Agent controls the keyboard')).toBeVisible();
 const lateResize=page.waitForResponse(response=>response.url().endsWith('/ResizeTerminal') && response.request().postDataJSON().terminalId==='interactive-agent-input');
 await page.route('**/ResizeTerminal',async route=>{
   if(route.request().postDataJSON().terminalId==='interactive-agent-input')fixture.terminals.get('interactive-agent-input').done=true;
   await route.continue();
 });
 await page.setViewportSize({width:1440,height:1000});
 await lateResize;
 await expect(shared).toContainText('Interactive command finished',{timeout:12000});
 await expect(panel.getByRole('alert')).toHaveCount(0);
 assert.equal(calls('OpenTerminal').length,openedBeforeHandoff,'handoff reused the PTY started by the owner decision');
 await drainPageErrors(errors);assert.deepEqual(errors,[]);
 console.log('PASS terminal: an agent handoff requires approval, focuses the PTY and receives owner input; a wrapped sign-in URL is one link (pointer and underline on hover, a click opens the whole address, a drag does not, the right-click menu offers it), exit closes the tab and panel, header opens a shell docked right, focuses rather than duplicates, fitted size, ordered input, member directory, close, re-attach after reload, × close and reopen, dock via menu and keyboard, layout survives reload, remembered dock side, drag a tab below the chat with a drop preview, neighbours stay mounted, reopen from Panels, phone close.');
} finally {await browser?.close();await server.close();await fixture.close();}
