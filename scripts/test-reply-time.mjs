// Fixture only: a reply's time shows on hover without landing on anything. A
// reply right after a line of the agent's work (tool lines) shows its time in a
// line of its own; it is never drawn over the work line above it. A reply after
// the person's prompt keeps its time in the gap it already has. WebKit and Chromium.
import {testViteCache,createServer} from './fixtures/vite-cache.mjs';
import react from '@vitejs/plugin-react';
import {webkit,chromium,expect} from './fixtures/playwright.mjs';
import {fileURLToPath} from 'node:url';
import assert from 'node:assert/strict';
import {startRunnerFixture} from './fixtures/runner-ui.mjs';
import {collectPageErrors,drainPageErrors} from './fixtures/page-errors.mjs';

async function run(name,engine){
 const f=await startRunnerFixture();
 const b64=value=>Buffer.from(JSON.stringify(value)).toString('base64');
 const now=Date.now(),session=f.sessions[0];
 Object.assign(session,{title:'Fix the bridge',provider:'claude',status:'ready',busy:false,agents:[{id:'root',status:'ready'}]});
 const ch=f.openEvents(session.id);
 const push=(offset,event)=>ch.push(event.data===undefined?event:{...Object.fromEntries(Object.entries(event).filter(([k])=>k!=='data')),providerDataJson:b64(event.data)},new Date(now+offset).toISOString());
 push(-9000,{type:'operation_accepted',text:'Fix the bridge.'});
 push(-8900,{type:'turn_started'});
 push(-8800,{type:'message_delta',text:'FIRST_REPLY looking at the bridge now.'});
 push(-8000,{type:'tool_activity',data:{type:'tool_call',id:'toolu_e',name:'Edit',status:'completed',input:{file_path:'services/api/bridge.py',old_string:'a = 1\n',new_string:'a = 2\n'}}});
 push(-7000,{type:'message_delta',text:'\n\n'});
 push(-6990,{type:'message_delta',text:'AFTER_WORK the bridge is fixed.'});
 push(-6000,{type:'turn_ended',status:'completed'});
 const server=await createServer({...testViteCache(import.meta.url),configFile:false,root:fileURLToPath(new URL('../apps/web',import.meta.url)),logLevel:'warn',plugins:[react()],server:{host:'127.0.0.1',port:0,proxy:{'/lazybox.bench.v1.RunnerService/':{target:f.url}}}});
 let browser;
 try{
  await server.listen();browser=await engine.launch({headless:true});
  const page=await browser.newPage({viewport:{width:1200,height:850}});page.setDefaultTimeout(15000);
  const errors=[];await collectPageErrors(page,errors);
  await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&collection=alpha&session=${session.id}#token=${f.token}`);
  const chat=page.locator('.embedded-chat:visible').first();
  const after=chat.locator('.message').filter({hasText:'AFTER_WORK'}).first();
  await expect(after).toBeVisible();
  const above=chat.locator('.tool-lines').first();await expect(above).toBeVisible();
  // The layout at rest, before any hover: hovering must not move anything either.
  const rest=await after.boundingBox();
  await after.hover();
  const time=after.locator('.message-time');
  await expect.poll(()=>time.evaluate(node=>getComputedStyle(node).opacity)).toBe('1');
  const t=await time.boundingBox(),w=await above.boundingBox(),text=await after.locator('p').first().boundingBox();
  assert.ok(t.y>=w.y+w.height-1,`${name}: the reply's time (top ${t.y}) is drawn over the work line above it (bottom ${w.y+w.height})`);
  assert.ok(t.y+t.height<=text.y+1,`${name}: the reply's time sits above its text, not on it`);
  assert.deepEqual(await after.boundingBox(),rest,`${name}: hovering a reply moves nothing`);
  await drainPageErrors(errors);assert.deepEqual(errors,[]);
  console.log(`PASS reply time (${name}): shown on hover in a line of its own after the agent's work, over nothing`);
 }finally{await browser?.close();await server.close();await f.close();}
}
const engines=process.argv.includes('--webkit')?{webkit}:process.argv.includes('--chromium')?{chromium}:{webkit,chromium};
for(const [name,engine] of Object.entries(engines))await run(name,engine);
