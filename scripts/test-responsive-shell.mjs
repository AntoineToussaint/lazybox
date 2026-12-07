import {testViteCache} from './fixtures/vite-cache.mjs';
import {createServer} from './fixtures/vite-cache.mjs';
import react from '@vitejs/plugin-react';
import {webkit, chromium, expect} from './fixtures/playwright.mjs';
import {fileURLToPath} from 'node:url';
import assert from 'node:assert/strict';
import {startRunnerFixture} from './fixtures/runner-ui.mjs';
import { collectPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';
import { reviewShot } from './fixtures/review-shot.mjs';
const fixture=await startRunnerFixture();
const server=await createServer({...testViteCache(import.meta.url),configFile:false,root:fileURLToPath(new URL('../apps/web',import.meta.url)),plugins:[react()],server:{host:'127.0.0.1',port:0,proxy:{'/lazybox.bench.v1.RunnerService/':{target:fixture.url}}}});
let browser;
try {
 await server.listen();browser=await (process.env.TEST_CHROMIUM?chromium:webkit).launch();
 const page=await browser.newPage({viewport:{width:1440,height:900}});const errors=[];await collectPageErrors(page, errors);
 await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&collection=alpha&session=alpha-session#token=${fixture.token}`);
 const chat=page.locator('.panel-chat');const composer=chat.getByRole('textbox',{name:'Message',exact:true});
 await expect(composer).toBeVisible();await composer.fill('Keep this draft through navigation and resizing');
 await chat.evaluate(node=>node.dataset.qaIdentity='retained');
 const toolbar = page.locator('.workspace-header');
 // The window's header holds what is the same for every workspace; the workspace's own tools sit in the
 // context bar beside its name, so the name is shown once.
 const context = page.locator('.workspace-context');
 const toolGroup = context.getByRole('group',{name:'Alpha feature'});
 await expect(toolbar.getByRole('group',{name:'Alpha feature'})).toHaveCount(0);
 // Text the header shows, not what a list (the voice focus) or a closed menu holds.
 assert.equal(await toolbar.evaluate(header=>{const walk=document.createTreeWalker(header,NodeFilter.SHOW_TEXT);let found=0;while(walk.nextNode()){const node=walk.currentNode.parentElement;if(!node.closest('select')&&node.checkVisibility()&&walk.currentNode.textContent.includes('Alpha feature'))found++;}return found;}),0,'the header does not repeat the workspace name');
 await expect(toolGroup.getByRole('button',{name:'Browse files'})).toBeVisible();
 await expect(toolGroup.getByRole('button',{name:'New conversation'})).toBeVisible();
 await expect(toolGroup.getByRole('button',{name:/^Inbox/})).toHaveCount(0);
 await expect(toolbar.getByRole('button',{name:'Review changes',exact:true})).toHaveCount(0);
 const streams=fixture.calls.filter(c=>c.method==='WatchEvents').length;
 await page.evaluate(()=>new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve))));
 await reviewShot(page, {path:'/tmp/lazybox-polish-desktop.png',animations:'disabled'});
 // Run arrives once the workspace's actions are read: the header is only as wide as it gets with it.
 const run=context.getByRole('button',{name:/^Run /});
 // Every page tab is whole and on screen: inside its strip, left of the header's controls, inside the window.
 const tabsFit=()=>toolbar.evaluate(header=>{
  const nav=header.querySelector(':scope > nav'),actions=header.querySelector('.workspace-header-actions').getBoundingClientRect(),strip=nav.getBoundingClientRect();
  if(nav.scrollWidth>nav.clientWidth+1)return 'the page tabs scroll';
  for(const tab of nav.querySelectorAll('button')){const box=tab.getBoundingClientRect();if(box.right>strip.right+1||box.right>actions.left+1||box.right>innerWidth)return `${tab.textContent} is cut`;}
  return '';
 });
 await expect(run.first()).toBeVisible();
 // Around each width the header changes at, and with text a little wider, as other systems' fonts are.
 for(const spacing of ['0','.35px']) {
  const wider=await page.addStyleTag({content:`.workspace-header,.workspace-header *,.workspace-context,.workspace-context *{letter-spacing:${spacing}}`});
  for(const width of [1920,1600,1440,1401,1400,1280,1201,1200,1081,1080,941,940,900,820,768,761]) {
   await page.setViewportSize({width,height:844});
   await expect(run.first()).toBeVisible();
   await expect.poll(()=>page.evaluate(()=>document.documentElement.scrollWidth-innerWidth),{message:`no horizontal page overflow at ${width} px (letter spacing ${spacing})`}).toBeLessThanOrEqual(0);
   // The other controls become icons or move into menus first: every page tab is whole at every desktop width.
   if(spacing==='0'||width>940)assert.equal(await tabsFit(),'',`every page tab fits at ${width} px (letter spacing ${spacing})`);
   if(width===1440&&spacing==='0')await reviewShot(page, {path:'/tmp/lazybox-header-1440.png',clip:{x:0,y:0,width,height:120},animations:'disabled'});
  }
  await wider.evaluate(node=>node.remove());
 }
 for(const width of [1024,768,390]) {
  await page.setViewportSize({width,height:844});
  await expect(composer).toHaveValue('Keep this draft through navigation and resizing');
  assert.equal(await chat.getAttribute('data-qa-identity'),'retained','resize preserves mounted chat');
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth),false,'no horizontal page overflow');
  const composerBox=await composer.boundingBox();assert.ok(composerBox.y>=0&&composerBox.y+composerBox.height<=844,'composer remains on screen');
  if(width===390) {
   await expect(page.locator('.page-layout .panel-collections')).not.toBeVisible();
   const chatBox=await chat.boundingBox();assert.ok(chatBox.y<160&&chatBox.height>600,'phone gives the workspace to the active panel');
   await page.getByRole('button',{name:'Open workspace navigator'}).click();
   const drawer=page.getByRole('dialog',{name:'Workspace navigator'});await expect(drawer).toBeVisible();
   await expect(drawer.getByRole('button',{name:'Close workspace navigator'})).toBeFocused();
   await drawer.getByLabel('Actions for Alpha feature',{exact:true}).click();
   await expect(drawer.getByRole('button',{name:'Delete workspace…',exact:true})).toBeVisible();
   await reviewShot(page, {path:'/tmp/lazybox-polish-phone-navigation.png'});
   await page.keyboard.press('Escape');await expect(drawer).toBeVisible();await page.keyboard.press('Escape');await expect(drawer).toHaveCount(0);
   await page.getByRole('navigation',{name:'Workspace panels'}).getByRole('button',{name:'Command output',exact:true}).click();
   await expect(chat).not.toBeVisible();
   await page.getByRole('navigation',{name:'Workspace panels'}).getByRole('button',{name:'Agent chat',exact:true}).click();await expect(composer).toHaveValue('Keep this draft through navigation and resizing');
   await page.getByRole('button',{name:'New conversation',exact:true}).click();
   const setup=page.getByRole('dialog',{name:'New conversation',exact:true});await expect(setup).toBeVisible();
   await expect(setup.getByRole('button',{name:'Start with last settings'})).toBeVisible();await setup.getByRole('button',{name:'Close new conversation'}).click();
   await expect(composer).toHaveValue('Keep this draft through navigation and resizing');
   const send=await chat.locator('.send-button').boundingBox();assert.ok(send.x>300,'send stays at the trailing edge');await reviewShot(page, {path:'/tmp/lazybox-polish-phone.png'});
   await page.getByRole('button',{name:'Open workspace navigator'}).click();
   await drawer.getByRole('button',{name:'New conversation in Alpha feature'}).click();
   await expect(drawer).toHaveCount(0);await expect(setup).toBeVisible();
   await reviewShot(page, {path:'/tmp/lazybox-polish-phone-new-conversation.png'});
   await setup.getByRole('button',{name:'Close new conversation'}).click();
   await page.getByRole('button',{name:'Open workspace navigator'}).click();await page.setViewportSize({width:1024,height:844});await expect(drawer).toHaveCount(0);
  } else await reviewShot(page, {path:`/tmp/lazybox-polish-tablet-${width}.png`});
 }
 assert.equal(fixture.calls.filter(c=>c.method==='WatchEvents').length,streams,'navigation and panels must not reconnect the chat');
 assert.equal(fixture.mutations.length,0,'presentation does not create or stop agent execution');await drainPageErrors(errors);assert.deepEqual(errors,[]);
 console.log('PASS responsive shell: desktop/tablet/phone, visible composer, modal navigation, nested menus, panel switching, retained DOM/draft/event reader, no execution mutations.');
} finally {await browser?.close();await server.close();await fixture.close();}
