// Fixture only: many sub-agents, some with long names, run in the background of
// a chat too narrow for their chips on one line. Chips wrap to a second row and,
// beyond two rows, the row scrolls (never cut at the edge, never taking the
// chat's room); in sight, chips never overlap or hide one another; the pill is
// the chip item, so each stop button sits inside its own chip; and a clock
// ticking past a minute moves no chip. At 1000, 760 and 390 (phone) px, in
// WebKit (the desktop engine) and Chromium.
import {testViteCache,createServer} from './fixtures/vite-cache.mjs';
import react from '@vitejs/plugin-react';
import {webkit,chromium,expect} from './fixtures/playwright.mjs';
import {fileURLToPath} from 'node:url';
import assert from 'node:assert/strict';
import {startRunnerFixture} from './fixtures/runner-ui.mjs';
import {collectPageErrors,drainPageErrors} from './fixtures/page-errors.mjs';

const NAMES=['Dependabot pull requests and dependency upgrades','Relocate installed workspaces to another folder','Findings view for structured skill results','Lint','Tests','Docs','Review the API','Map the routes','Check types','Bench'];

async function run(name,engine){
 const f=await startRunnerFixture();
 const b64=value=>Buffer.from(JSON.stringify(value)).toString('base64');
 const now=Date.now(),session=f.sessions[0];
 Object.assign(session,{title:'Background work',provider:'claude',busy:true,status:'running',capabilities:{...(session.capabilities||{}),stopAgent:true},agents:[{id:'root',status:'running',turnStartedAtUnixMillis:String(now-400000)},...NAMES.map((n,i)=>({id:`claude-tool:toolu_${i}`,parentId:'root',status:'running',name:n,kind:'local_agent',nativeId:`task-${i}`}))]});
 const ch=f.openEvents(session.id);
 const push=(offset,event)=>ch.push(event.data===undefined?event:{...Object.fromEntries(Object.entries(event).filter(([k])=>k!=='data')),providerDataJson:b64(event.data)},new Date(now+offset).toISOString());
 push(-400000,{type:'operation_accepted',text:'Do these three things in the background.'});
 push(-399000,{type:'turn_started'});
 NAMES.forEach((n,i)=>{
  push(-300000+i,{type:'tool_activity',data:{type:'tool_call',id:`toolu_${i}`,name:'Task',status:'running',input:{description:n,prompt:'Go.',subagent_type:'general-purpose'}}});
  push(-299000+i,{type:'agent_status',agentId:`claude-tool:toolu_${i}`,parentAgentId:'root',nativeId:`task-${i}`,status:'running',name:n,data:{toolUseId:`toolu_${i}`,subagentType:'general-purpose'}});
 });
 const server=await createServer({...testViteCache(import.meta.url),configFile:false,root:fileURLToPath(new URL('../apps/web',import.meta.url)),logLevel:'warn',plugins:[react()],server:{host:'127.0.0.1',port:0,proxy:{'/lazybox.bench.v1.RunnerService/':{target:f.url}}}});
 let browser;
 try{
  await server.listen();browser=await engine.launch({headless:true});
  const page=await browser.newPage({viewport:{width:1000,height:800}});page.setDefaultTimeout(15000);
  await page.clock.install({time:now});
  const errors=[];await collectPageErrors(page,errors);
  await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&collection=alpha&session=${session.id}#token=${f.token}`);
  const tray=page.locator('.embedded-chat:visible .subagent-tray').first();
  await expect(tray.locator('.subagent-chip-item')).toHaveCount(NAMES.length);
  const layout=()=>tray.evaluate(node=>{
   const row=node.querySelector('.subagent-chips'),chips=row.getBoundingClientRect(),style=getComputedStyle(row);
   const items=[...node.querySelectorAll('.subagent-chip-item')].map(item=>{
    const box=item.getBoundingClientRect(),name=item.querySelector('.subagent-chip-name'),stop=item.querySelector('.subagent-stop'),chip=item.querySelector('.subagent-chip');
    const shown=box.top>=chips.top-1&&box.bottom<=chips.bottom+1;
    const at=shown?document.elementFromPoint(box.left+box.width/2,box.top+box.height/2):null;
    return {box:[box.left,box.top,box.right,box.bottom],shown,inside:box.left>=chips.left-1&&box.right<=chips.right+1,onTop:!shown||item.contains(at),
     ellipsis:name&&name.scrollWidth>name.clientWidth?getComputedStyle(name).textOverflow:'fits',
     pill:parseFloat(getComputedStyle(item).borderTopWidth)>=1&&parseFloat(getComputedStyle(item).borderTopLeftRadius)>=8,
     chipBorder:parseFloat(getComputedStyle(chip).borderTopWidth),
     stop:stop&&(()=>{const s=stop.getBoundingClientRect();return s.left>=box.left-1&&s.right<=box.right+1&&s.top>=box.top-1&&s.bottom<=box.bottom+1;})()};
   });
   return {items,height:chips.height,row:items[0]?items[0].box[3]-items[0].box[1]:0,scrolls:row.scrollHeight>row.clientHeight+1,overflowY:style.overflowY};
  });
  for(const width of [1000,760,390]){
   await page.setViewportSize({width,height:800});
   const {items,height,row,scrolls,overflowY}=await layout();
   assert.ok(height<=2*row+6+8+2,`${name} ${width}px: at most two rows of chips (${height}px for ${row}px chips)`);
   assert.ok(scrolls&&overflowY==='auto',`${name} ${width}px: chips beyond two rows scroll in their row (${overflowY})`);
   items.forEach((b,i)=>{
    assert.ok(b.inside,`${name} ${width}px: chip ${i} lies inside the chip row, not cut off at its edge (${b.box})`);
    assert.ok(b.onTop,`${name} ${width}px: chip ${i} in sight is not covered`);
    assert.ok(b.ellipsis==='fits'||b.ellipsis==='ellipsis',`${name} ${width}px: a long name ends in an ellipsis, got ${b.ellipsis}`);
    assert.ok(b.pill&&b.chipBorder===0,`${name} ${width}px: the pill is chip ${i}'s item (border on the item, none on the button)`);
    if(b.stop!==null)assert.ok(b.stop,`${name} ${width}px: chip ${i}'s stop button sits inside its chip`);
   });
   const shown=items.filter(b=>b.shown);
   for(let i=0;i<shown.length;i++)for(let j=i+1;j<shown.length;j++){
    const [a,b]=[shown[i].box,shown[j].box];
    assert.ok(a[2]<=b[0]+1||b[2]<=a[0]+1||a[3]<=b[1]+1||b[3]<=a[1]+1,`${name} ${width}px: chips ${i} and ${j} overlap`);
   }
   // The last chip is there to scroll to.
   const last=tray.locator('.subagent-chip-item').last();await last.scrollIntoViewIfNeeded();await expect(last).toBeInViewport();
   await tray.locator('.subagent-chips').evaluate(node=>{node.scrollTop=0;});
   // Clocks tick past a minute: no chip changes row or place.
   const before=(await layout()).items.map(b=>b.box);
   await page.clock.fastForward(61_000);
   await expect(tray.locator('.subagent-chip time').first()).not.toHaveText(/^\d+s$/);
   assert.deepEqual((await layout()).items.map(b=>b.box),before,`${name} ${width}px: ticking clocks move no chip`);
  }
  assert.ok(await tray.locator('.subagent-stop').count()>0,`${name}: running sub-agents offer a stop button`);
  await drainPageErrors(errors);assert.deepEqual(errors,[]);
  console.log(`PASS subagent tray (${name}): two rows at most then the row scrolls, none cut or overlapping, the pill holds its stop button, clocks move nothing (1000/760/390 px)`);
 }finally{await browser?.close();await server.close();await f.close();}
}
const engines=process.argv.includes('--webkit')?{webkit}:process.argv.includes('--chromium')?{chromium}:{webkit,chromium};
for(const [name,engine] of Object.entries(engines))await run(name,engine);
