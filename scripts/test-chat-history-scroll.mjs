// Crossing a mounted history boundary is ordinary scrolling, not Jump to latest.
import {testViteCache,createServer} from './fixtures/vite-cache.mjs';
import react from '@vitejs/plugin-react';
import {webkit,chromium,expect} from './fixtures/playwright.mjs';
import {fileURLToPath} from 'node:url';
import assert from 'node:assert/strict';
import {startRunnerFixture} from './fixtures/runner-ui.mjs';
import {collectPageErrors,drainPageErrors} from './fixtures/page-errors.mjs';

const engines=process.argv.includes('--webkit')?{webkit}:process.argv.includes('--chromium')?{chromium}:{webkit,chromium};
for(const [name,engine] of Object.entries(engines)){
 const f=await startRunnerFixture();
 Object.assign(f.sessions[0],{status:'done',busy:false});
 const channel=f.openEvents('alpha-session');
 for(let i=0;i<240;i++){
  channel.push({type:'operation_accepted',text:`History prompt ${i}`});
  channel.push({type:'message_delta',text:`History reply ${i}\n\n${'A paragraph to read while scrolling. '.repeat(20)}`});
 }
 const server=await createServer({...testViteCache(import.meta.url),configFile:false,root:fileURLToPath(new URL('../apps/web',import.meta.url)),logLevel:'error',plugins:[react()],server:{host:'127.0.0.1',port:0,proxy:{'/lazybox.bench.v1.RunnerService/':{target:f.url}}}});
 let browser;
 try{
  await server.listen();browser=await engine.launch({headless:true});
  const page=await browser.newPage({viewport:{width:1300,height:850}});page.setDefaultTimeout(10000);
  const errors=[];await collectPageErrors(page,errors);
  await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&collection=alpha&session=alpha-session#token=${f.token}`);
  const pane=page.locator('.messages:visible');
  await expect(pane).toContainText('History reply 239');
  const latest=page.getByRole('button',{name:'Jump to latest'});
  const bottomGap=()=>pane.evaluate(node=>node.scrollHeight-node.clientHeight-node.scrollTop);
  await expect.poll(bottomGap).toBeLessThan(2);
  // Native scrolling can reach the pane without a corresponding window input
  // event. Even a small move must detach before the next reply grows the tail.
  await pane.evaluate(node=>{node.scrollTop-=12;});
  await expect(latest).toBeVisible();
  await expect.poll(bottomGap).toBeLessThan(15);
  await latest.click();
  await expect.poll(bottomGap).toBeLessThan(2);
  // Check the actual wheel path as well: the first tick stays near the tail.
  await pane.hover();
  await page.mouse.wheel(0,-12);
  await expect(latest).toBeVisible();
  await expect.poll(bottomGap).toBeGreaterThan(1);
  await expect.poll(bottomGap).toBeLessThan(25);
  await latest.click();

  await page.getByRole('button',{name:'Your prompts',exact:true}).click();
  await page.getByRole('searchbox',{name:'Find a prompt'}).fill('History prompt 80');
  await page.keyboard.press('Enter');
  await expect(pane.getByRole('button',{name:'Show later messages'})).toBeVisible();
  await expect(pane.locator('.message.operation_accepted').filter({hasText:'History prompt 80'})).toBeVisible();
  // A small wheel at the rendered edge must expose the adjacent history,
  // keeping the visible reply in place instead of replacing it with the tail.
  const held=await pane.evaluate(node=>{
   node.scrollTop=node.scrollHeight-node.clientHeight;
   // Establish reading intent before delivering the scroll event: this is a
   // wheel at the boundary, not an explicit native scrollbar drag to the end.
   node.dispatchEvent(new WheelEvent('wheel',{deltaY:1,bubbles:true}));
   const rows=[...node.querySelectorAll('[data-message-id]')];
   const row=rows.find(row=>row.getBoundingClientRect().bottom>node.getBoundingClientRect().top+30);
   return {id:row.dataset.messageId,offset:row.getBoundingClientRect().top-node.getBoundingClientRect().top};
  });
  await expect.poll(bottomGap).toBeGreaterThan(100);
  await expect(pane.locator('.message.message_delta').filter({hasText:'History reply 239'})).toHaveCount(0);
  await expect.poll(()=>pane.evaluate((node,held)=>{
   const row=node.querySelector(`[data-message-id="${held.id}"]`);
   return row?Math.abs(row.getBoundingClientRect().top-node.getBoundingClientRect().top-held.offset):Infinity;
  },held)).toBeLessThanOrEqual(2);
  await expect(page.getByRole('button',{name:'Jump to latest'})).toBeVisible();
  // Reversing direction across an older page keeps the message under the
  // viewport, even when rows are removed from the other end of the window.
  const older=await pane.evaluate(node=>{
   node.scrollTop=0;
   const row=[...node.querySelectorAll('[data-message-id]')].find(row=>row.getBoundingClientRect().height>0);
   const held={id:row.dataset.messageId,offset:row.getBoundingClientRect().top-node.getBoundingClientRect().top};
   node.dispatchEvent(new WheelEvent('wheel',{deltaY:-1,bubbles:true}));
   node.dispatchEvent(new Event('scroll'));
   return held;
  });
  await expect.poll(()=>pane.evaluate((node,held)=>{
   const row=node.querySelector(`[data-message-id="${held.id}"]`);
   return row?Math.abs(row.getBoundingClientRect().top-node.getBoundingClientRect().top-held.offset):Infinity;
  },older)).toBeLessThanOrEqual(2);
  await expect.poll(()=>pane.evaluate((node,id)=>node.querySelector('[data-message-id]')?.dataset.messageId!==id,older.id)).toBe(true);
  // Busy rendering can deliver the scroll event after wheel intent expires.
  // Reaching the end of this page must still not skip the rest of history.
  await pane.evaluate(node=>{node.dispatchEvent(new WheelEvent('wheel',{deltaY:1,bubbles:true}));});
  await page.waitForTimeout(350);
  const delayed=await pane.evaluate(node=>{
   node.scrollTop=node.scrollHeight-node.clientHeight;
   const row=[...node.querySelectorAll('[data-message-id]')].find(row=>row.getBoundingClientRect().bottom>node.getBoundingClientRect().top+30);
   const held={id:row.dataset.messageId,offset:row.getBoundingClientRect().top-node.getBoundingClientRect().top};
   node.dispatchEvent(new Event('scroll'));return held;
  });
  await expect.poll(()=>pane.evaluate(node=>node.scrollHeight-node.clientHeight-node.scrollTop)).toBeGreaterThan(100);
  await expect(pane.locator('.message.message_delta').filter({hasText:'History reply 239'})).toHaveCount(0);
  await expect.poll(()=>pane.evaluate((node,held)=>{
   const row=node.querySelector(`[data-message-id="${held.id}"]`);
   return row?Math.abs(row.getBoundingClientRect().top-node.getBoundingClientRect().top-held.offset):Infinity;
  },delayed)).toBeLessThanOrEqual(2);
  // Quiet/collapsed activity can leave the visible reply near the logical
  // end of a page, even while its scroll position is close to the top.
  const keptId=await pane.locator('.message.message_delta').last().getAttribute('data-message-id');
  const folded=await page.addStyleTag({content:`.messages-content .message:not([data-message-id="${keptId}"]){display:none}.messages-content [data-message-id="${keptId}"]{min-height:1600px}`});
  const foldedOffset=await pane.evaluate((node,id)=>{
   node.scrollTop=200;
   const row=node.querySelector(`[data-message-id="${id}"]`),offset=row.getBoundingClientRect().top-node.getBoundingClientRect().top;
   node.dispatchEvent(new WheelEvent('wheel',{deltaY:-1,bubbles:true}));
   node.dispatchEvent(new Event('scroll'));return offset;
  },keptId);
  await page.waitForTimeout(200);
  await expect.poll(()=>pane.evaluate((node,{id,offset})=>{
   const row=node.querySelector(`[data-message-id="${id}"]`);
   return row?Math.abs(row.getBoundingClientRect().top-node.getBoundingClientRect().top-offset):Infinity;
  },{id:keptId,offset:foldedOffset})).toBeLessThanOrEqual(2);
  await folded.evaluate(node=>node.remove());
  await page.getByRole('button',{name:'Jump to latest'}).click();
  await expect(pane).toContainText('History reply 239');
  await expect(page.getByRole('button',{name:'Jump to latest'})).toBeHidden();
  await drainPageErrors(errors);assert.deepEqual(errors,[]);
  console.log(`PASS ${name}: history paging preserves the reading position in both directions; only Jump to latest skips to the tail.`);
 }finally{await browser?.close();await server.close();await f.close();}
}
