// Selecting text in a chat that follows a reply still arriving: the text under
// the held pointer stays put, so the selection starts and ends on the line the
// person pressed and dragged along, never a line below it. Following waits for
// the release, then catches up with what arrived meanwhile.
// WebKit is the desktop engine; Chromium is covered too.
import {testViteCache,createServer} from './fixtures/vite-cache.mjs';
import react from '@vitejs/plugin-react';
import {webkit,chromium,expect} from './fixtures/playwright.mjs';
import {fileURLToPath} from 'node:url';
import assert from 'node:assert/strict';
import {startRunnerFixture} from './fixtures/runner-ui.mjs';
import {collectPageErrors,drainPageErrors} from './fixtures/page-errors.mjs';

const pause=ms=>new Promise(resolve=>setTimeout(resolve,ms));
const lines=i=>Array.from({length:8},(_,l)=>`Q${i}L${l} is line ${l} of answer ${i}, long enough to drag along.`).join('\n\n');

async function run(name,engine){
 const fixture=await startRunnerFixture();fixture.sessions[0].provider='claude';
 const channel=fixture.openEvents('alpha-session');
 for(let i=0;i<20;i++){channel.push({type:'operation_accepted',text:`Question ${i}`});channel.push({type:'message_delta',text:`Answer ${i}\n\n${lines(i)}`});}
 const server=await createServer({...testViteCache(import.meta.url),configFile:false,root:fileURLToPath(new URL('../apps/web',import.meta.url)),logLevel:'warn',plugins:[react()],server:{host:'127.0.0.1',port:0,proxy:{'/lazybox.bench.v1.RunnerService/':{target:fixture.url}}}});
 let browser,stream;
 try{
  await server.listen();browser=await engine.launch({headless:true});
  const page=await browser.newPage({viewport:{width:1300,height:850}});page.setDefaultTimeout(15000);
  const errors=[];await collectPageErrors(page,errors);
  await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&collection=alpha&session=alpha-session#token=${fixture.token}`);
  const pane=page.locator('.messages:visible');
  await expect(pane).toContainText('Q19L7');
  const gap=()=>pane.evaluate(node=>node.scrollHeight-node.clientHeight-node.scrollTop);
  await expect.poll(gap).toBeLessThan(3);
  // The reply keeps streaming, a paragraph at a time, while the reader selects.
  let n=0;stream=setInterval(()=>channel.push({type:'message_delta',text:`\n\nS${n++} arrives while the reader selects.`}),80);
  await expect(pane).toContainText('S3');
  /** The labelled line at a point, and the line a selection end is in. */
  const lineAt=(x,y)=>page.evaluate(([x,y])=>document.elementFromPoint(x,y)?.closest('p')?.textContent.match(/^\S+/)?.[0],[x,y]);
  const ends=()=>page.evaluate(()=>{const s=getSelection(),label=node=>node&&(node.nodeType===3?node.parentElement:node).closest('p')?.textContent.match(/^\S+/)?.[0];return{anchor:label(s.anchorNode),focus:label(s.focusNode),text:s.toString()};});
  for(let round=0;round<4;round++){
   // A labelled line well inside the pane, measured just before the press.
   const target=await page.evaluate(round=>{const pane=document.querySelector('.messages:not([hidden])')||document.querySelector('.messages'),box=pane.getBoundingClientRect();
    const rows=[...pane.querySelectorAll('.message p')].map(p=>({p,b:p.getBoundingClientRect()})).filter(({p,b})=>/^(Q\d+L\d+|S\d+) /.test(p.textContent)&&b.top>box.top+40&&b.bottom<box.bottom-120);
    const {p,b}=rows[Math.max(0,rows.length-1-round)];return{label:p.textContent.match(/^\S+/)[0],x:b.left+4,y:b.top+Math.min(8,b.height/2)};},round);
   await page.mouse.move(target.x,target.y);await page.mouse.down();
   // What is under the pointer once it is held: a paragraph may have arrived between measuring and pressing.
   await page.evaluate(()=>new Promise(requestAnimationFrame));
   const pressedOn=await lineAt(target.x,target.y),top=await pane.evaluate(node=>node.scrollTop);
   assert.ok(pressedOn,`${name}: the press lands on a labelled line`);
   // Drag along the line for longer than several paragraphs take to arrive.
   for(let step=1;step<=8;step++){await page.mouse.move(target.x+step*20,target.y);await pause(60);}
   const held=await ends();
   assert.equal(await pane.evaluate(node=>node.scrollTop),top,`${name}: the text under a held pointer must not move (round ${round})`);
   await page.mouse.up();
   assert.equal(held.anchor,pressedOn,`${name}: the selection starts on the pressed line (round ${round})`);
   assert.equal(held.focus,pressedOn,`${name}: the selection ends on the line dragged along, not ${held.focus} (round ${round})`);
   assert.ok(held.text.length>0,`${name}: something is selected`);
   // Released, the chat catches up with what arrived and keeps following.
   await expect.poll(gap,{message:`${name}: following resumes after the release`}).toBeLessThan(3);
   await page.mouse.click(5,5);
  }
  clearInterval(stream);stream=undefined;
  // Adding or removing a final highlight must preserve the native paragraph
  // under a reader's selection, including its text node.
  const first = await pane.locator('p').filter({hasText:/^S0 arrives/}).evaluateHandle(p=>p.firstChild);
  channel.push({type:'message_delta',text:'\n\n**API added** GET /orders lists orders.'});
  const highlight=pane.locator('p[data-agent-highlight="added"]');
  await expect(highlight).toBeVisible();
  assert.ok(await first.evaluate(node=>node.isConnected),'adding a highlight replaced earlier text');
  channel.push({type:'message_delta',text:'\n\nMore details.'});
  await expect(highlight).toHaveCount(0);
  assert.ok(await first.evaluate(node=>node.isConnected),'removing a highlight replaced earlier text');
  await first.dispose();
  await drainPageErrors(errors);assert.deepEqual(errors,[]);
  console.log(`chat selection while streaming (${name}): ok`);
 }finally{if(stream)clearInterval(stream);await browser?.close();await server.close();await fixture.close?.();}
}

const engines=process.argv.includes('--webkit')?{webkit}:process.argv.includes('--chromium')?{chromium}:{webkit,chromium};
for(const [name,engine] of Object.entries(engines))await run(name,engine);
