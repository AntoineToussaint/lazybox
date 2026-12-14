// Jump to any of your prompts without scrolling: the rail, the searchable
// list and Alt+↑/↓, including prompts in history that is not mounted yet.
import {testViteCache} from './fixtures/vite-cache.mjs';
import {createServer} from './fixtures/vite-cache.mjs';
import {build,preview} from 'vite';
import {mkdtemp,rm} from 'node:fs/promises';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import react from '@vitejs/plugin-react';
import {webkit,expect} from './fixtures/playwright.mjs';
import {fileURLToPath} from 'node:url';
import assert from 'node:assert/strict';
import {startRunnerFixture} from './fixtures/runner-ui.mjs';
import {longConversation} from './fixtures/long-conversation.mjs';
import {monacoVimCompat} from './monaco-vim-compat.mjs';
import { collectPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';

const turns=60;
const fixture=await startRunnerFixture();
const session=fixture.sessions[0];Object.assign(session,{closed:true,status:'stopped',busy:false,providerReference:'saved-claude-conversation',agents:[{id:'root',status:'done'}],provider:'claude'});
const channel=fixture.openEvents(session.id);
const sentAt = '2026-01-15T14:30:00.000Z';
for(const event of longConversation({turns,toolOutputBytes:600})) {
 channel.push(event, event.type === 'operation_accepted' && event.turnId === 'turn-3' ? sentAt : undefined);
}
// A long answer can fill the mounted history window with no user prompt in it.
for (let part = 0; part < 70; part++) {
 channel.push({type:'message_delta',text:`Long answer part ${part}\n\n` + 'More explanation. '.repeat(80),turnId:`continued-${part}`});
 channel.push({type:'turn_ended',status:'completed',turnId:`continued-${part}`});
}
channel.complete();
const root=fileURLToPath(new URL('../apps/web',import.meta.url));
const server=await createServer({...testViteCache(import.meta.url),configFile:false,root,logLevel:'warn',plugins:[react(),monacoVimCompat()],server:{host:'127.0.0.1',port:0,proxy:{'/lazybox.bench.v1.RunnerService/':{target:fixture.url}}}});
await server.listen();
let browser,built,out;
try{
 browser=await webkit.launch({headless:true});
 const page=await browser.newPage({viewport:{width:1300,height:850}});page.setDefaultTimeout(30000);
 const errors=[];await collectPageErrors(page, errors);
 await page.addInitScript(() => {
  Object.defineProperty(navigator, 'clipboard', {value: {writeText: async text => { window.copiedPrompt = text; }}});
 });
 await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&collection=alpha&session=${session.id}#token=${fixture.token}`);
 const pane=page.locator('.messages:visible');
 await expect(pane).toContainText('Long answer part 69',{timeout:60000});
 // The prompt is shown at the top of the conversation view.
 const atTop=async question=>expect.poll(()=>page.evaluate(q=>{
  const view=document.querySelector('.messages');const node=[...document.querySelectorAll('.messages .message.operation_accepted')].find(n=>n.textContent.includes(q));
  if(!view||!node)return 'missing';const offset=node.getBoundingClientRect().top-view.getBoundingClientRect().top;return offset>=0&&offset<120?'top':`offset ${Math.round(offset)}`;
 },question)).toBe('top');

 const rail=page.getByRole('navigation',{name:'Your prompts'});
 await expect(rail.getByRole('button')).toHaveCount(turns);
 assert.equal(await pane.locator('.message.operation_accepted').count(),0,'the long answer has unmounted its prompt');
 const sticky=page.locator('.pinned-prompt');
 await expect(sticky).toContainText('Question 59:');
 await sticky.click();
 await atTop('Question 59:');
 await expect(sticky).toContainText('Question 58:');
 await sticky.click();
 await atTop('Question 58:');
 await expect(sticky).toContainText('Question 57:');
 // A prompt far back in history, not mounted when the conversation opened.
 assert.equal(await pane.locator('.message.operation_accepted').filter({hasText:'Question 3:'}).count(),0,'early prompts start unmounted');
 // The chip is one of the chat header's tools: it covers no part of the transcript, and says what it counts.
 {const chip=page.getByRole('button',{name:'Your prompts',exact:true});await expect(page.locator('.chat-heading').getByRole('button',{name:'Your prompts',exact:true})).toHaveText(/^\d+ prompts$/);
  const c=await chip.boundingBox(),m=await page.locator('.messages:visible').first().boundingBox();if(c.y+c.height>m.y+1&&c.y<m.y+m.height)throw new Error('the prompts chip overlaps the transcript');}
 await page.getByRole('button',{name:'Your prompts',exact:true}).click();
 const list=page.getByRole('dialog',{name:'Jump to a prompt'});
 await expect(list.getByRole('searchbox',{name:'Find a prompt'})).toBeFocused();
 // The search box stays inside the list; the list grows taller from its handle (it is anchored at its right edge).
 {const box=await list.boundingBox(),field=await list.getByRole('searchbox',{name:'Find a prompt'}).boundingBox();
  assert.ok(field.x>=box.x&&field.x+field.width<=box.x+box.width+0.5,`search box overflows the list: ${JSON.stringify({box,field})}`);
  assert.equal(await list.evaluate(n=>getComputedStyle(n).resize),'vertical');}
 // Nothing the conversation scrolls under is see-through: the floating chip is opaque, its background too.
 {const look=await page.evaluate(()=>{const wrap=document.createElement('div');wrap.className='prompt-jump';const chip=document.createElement('button');chip.className='prompt-jump-toggle';wrap.append(chip);document.body.append(wrap);const style=getComputedStyle(chip);const out={opacity:style.opacity,background:style.backgroundColor};wrap.remove();return out;});
  assert.equal(look.opacity,'1','the prompts chip must not be translucent');
  // Alpha as any colour syntax serialises it: rgba(…, a), color(… / a), oklab(… / a).
  const alpha=look.background==='transparent'?0:Number((/^rgba\(.*,\s*([\d.]+)\)$/.exec(look.background)||/\/\s*([\d.]+)\)$/.exec(look.background)||[,'1'])[1]);
  assert.equal(alpha,1,`the prompts chip needs an opaque background, got ${look.background}`);}
 // Windows resize from their corner; a yes/no confirmation keeps its size; the attachment text viewer resizes too.
 {const resize=await page.evaluate(()=>Object.fromEntries([['window','draggable-dialog'],['confirm','draggable-dialog confirm-dialog'],['text','text-viewer']].map(([name,cls])=>{const d=document.createElement('dialog');d.className=cls;d.setAttribute('open','');document.body.append(d);const r=getComputedStyle(d).resize;d.remove();return [name,r];})));
  assert.deepEqual(resize,{window:'both',confirm:'none',text:'both'});}
 // A press on a window's resize corner pins it where it is, so as it grows (the browser's own resizing,
 // which a synthetic drag does not drive on every engine) its left edge stays and its corner follows;
 // opened again, it has its own size.
 await page.keyboard.press('Escape');
 {const tools=page.getByRole('button',{name:'View tools and activity'}).first();await tools.click();
  const dialog=page.getByRole('dialog',{name:'Tools and activity'});await expect(dialog).toBeVisible();
  const before=await dialog.boundingBox();
  await page.mouse.move(before.x+before.width-5,before.y+before.height-5);await page.mouse.down();await page.mouse.up();
  const pinned=await dialog.evaluate(n=>({margin:n.style.margin,left:n.style.left,top:n.style.top}));
  assert.equal(pinned.margin,'0px','a press on the corner pins the window (no auto margin)');
  assert.ok(Math.abs(parseFloat(pinned.left)-before.x)<2,`pinned where it was: ${pinned.left} vs ${before.x}`);
  await dialog.evaluate((n,w)=>{n.style.width=`${w}px`;},before.width+120);
  const after=await dialog.boundingBox();
  assert.ok(Math.abs(after.x-before.x)<2,`growing moved the window's left edge: ${before.x} → ${after.x}`);
  assert.ok(Math.abs((after.x+after.width)-(before.x+before.width+120))<2,'its right edge grows with it');
  await page.keyboard.press('Escape');await expect(dialog).toHaveCount(0);
  await tools.click();await expect(dialog).toBeVisible();
  assert.ok(Math.abs((await dialog.boundingBox()).width-before.width)<2,'a window opened again keeps a size it was given');
  await page.keyboard.press('Escape');}
 await page.getByRole('button',{name:'Your prompts',exact:true}).click();
 const promptBounds=await list.boundingBox();
 await list.getByRole('searchbox').fill('zzqxyunmatched');
 await expect(list.getByText('No prompt matches.')).toBeVisible();
 assert.deepEqual(await list.boundingBox(),promptBounds,'the prompt picker keeps its bounds as results disappear');
 await list.getByRole('searchbox').fill('Question 3:');
 await page.keyboard.press('Enter');
 await expect(list).toHaveCount(0);
 await atTop('Question 3:');
 await pane.evaluate(node=>{node.scrollTop+=150;});
 // The prompt stays within reach while the transcript scrolls under its preview.
 const pinned=page.getByRole('button',{name:/^Jump to prompt: Question 3:/});
 await expect(pinned).toBeVisible();
 const timestamp = pinned.locator('time');
 await expect(timestamp).toBeVisible();
 await expect(timestamp).toHaveAttribute('datetime', sentAt);
 await expect(timestamp).toHaveText(await page.evaluate(at => new Intl.DateTimeFormat(undefined, {timeStyle:'short'}).format(new Date(at)), sentAt));
 const previewTop=(await pinned.boundingBox()).y;
 const prompt=pane.getByRole('article',{name:/^You: Question 3:/});
 await pane.evaluate(node=>{node.scrollTop+=150;});
 await expect.poll(async()=> (await prompt.boundingBox()).y < (await pane.boundingBox()).y).toBe(true);
 assert.equal((await pinned.boundingBox()).y,previewTop);
 // Keep the prompt and its timestamp available in short windows, too.
 await page.setViewportSize({width:1300,height:440});
 await expect(pinned).toBeVisible();
 await expect(timestamp).toBeInViewport();
 await page.setViewportSize({width:1300,height:850});
 await expect(pinned).toBeVisible();
 await pinned.click();
 await atTop('Question 3:');
 await expect(sticky).toContainText('Question 2:');
 await prompt.getByRole('button',{name:'Copy message',exact:true}).click();
 await expect.poll(()=>page.evaluate(()=>window.copiedPrompt)).toBe('Question 3: please continue with the next step of the refactor and explain it.');
 await expect(pane.locator('.message.operation_accepted .message-copy')).toHaveCount(await pane.locator('.message.operation_accepted').count());
 // Alt+↓ / Alt+↑ step through prompts from anywhere in the chat, an empty composer included.
 await pane.click({position:{x:40,y:200}});
 await page.keyboard.press('Alt+ArrowDown');await atTop('Question 4:');
 await page.keyboard.press('Alt+ArrowDown');await atTop('Question 5:');
 const composer=page.getByRole('textbox',{name:'Message',exact:true});
 await composer.focus();await page.keyboard.press('Alt+ArrowUp');await atTop('Question 4:');
 // With a draft, Alt+arrows belong to the text, not to navigation.
 await composer.fill('draft in progress');const before=await pane.evaluate(n=>n.scrollTop);await page.keyboard.press('Alt+ArrowUp');await page.waitForTimeout(300);assert.equal(await pane.evaluate(n=>n.scrollTop),before,'Alt+↑ over a draft must not navigate');await expect(composer).toHaveValue('draft in progress');
 // The rail jumps straight to a prompt.
 await rail.getByRole('button',{name:/^Prompt 20:/}).click();await atTop('Question 19:');
 await drainPageErrors(errors);assert.deepEqual(errors,[]);
 console.log(`PASS: opaque prompts chip, search box inside a taller-resizable list, resizable windows (not confirmations); prompt rail (${turns} markers), searchable prompt list with Enter, Alt+↑/↓ from the chat and an empty composer (not over a draft), jumping into unmounted history.`);

 // The built app, as the installed one runs it. In development React runs each
 // effect twice on mount, and the second run finds the pane this component is
 // a sibling of, so only a build shows a prompt that measured before its pane
 // was there. Coming back to a workspace mounts the chat with its conversation
 // already read: the pinned prompt must follow the view at once, not sit on
 // the first prompt until the next message.
 await page.close();
 Object.assign(session,{closed:false,status:'done'});
 out=await mkdtemp(join(tmpdir(),'lazybox-prompts-'));
 await build({configFile:false,root,logLevel:'warn',plugins:[react(),monacoVimCompat()],build:{outDir:out,emptyOutDir:true}});
 built=await preview({configFile:false,root,build:{outDir:out},preview:{host:'127.0.0.1',port:0,proxy:{'/lazybox.bench.v1.RunnerService/':{target:fixture.url}}}});
 const app=await browser.newPage({viewport:{width:1300,height:850}});app.setDefaultTimeout(30000);
 const builtErrors=[];await collectPageErrors(app, builtErrors);
 await app.goto(`http://127.0.0.1:${built.httpServer.address().port}/?view=workspace&collection=alpha&session=${session.id}#token=${fixture.token}`);
 const builtPane=app.locator('.messages:visible'),builtSticky=app.locator('.pinned-prompt');
 await expect(builtPane).toContainText('Long answer part 69',{timeout:60000});
 await expect(builtSticky).toContainText('Question 59:');
 const workspace=name=>app.locator('.workspace-link').filter({hasText:name});
 await workspace('Beta release').click();
 await expect(app.getByText('Long answer part 69').first()).toBeHidden();
 await workspace('Alpha feature').click();
 await expect(builtPane).toContainText('Long answer part 69',{timeout:60000});
 await expect(builtSticky).toContainText('Question 59:');
 // It still follows the view: a prompt scrolled above the top becomes the pinned one.
 await builtSticky.click();
 await expect(builtSticky).toContainText('Question 58:');
 await drainPageErrors(builtErrors);assert.deepEqual(builtErrors,[]);
 console.log('PASS: in the built app, the pinned prompt follows the view after leaving the workspace and coming back');
}finally{await browser?.close();await built?.httpServer.close();await server.close();await fixture.close();if(out)await rm(out,{recursive:true,force:true});}
