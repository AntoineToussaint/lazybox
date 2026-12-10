// Fixture only: several sub-agents with long names run in the background of a
// chat too narrow for all their chips on one line. Every chip stays in sight
// (shrunk to an ellipsis, then on another row; never scrolled out of view or cut
// mid-word), chips never overlap, and each chip's stop button sits inside its
// own chip rather than loose between two. WebKit (the desktop engine) and Chromium.
import {testViteCache,createServer} from './fixtures/vite-cache.mjs';
import react from '@vitejs/plugin-react';
import {webkit,chromium,expect} from './fixtures/playwright.mjs';
import {fileURLToPath} from 'node:url';
import assert from 'node:assert/strict';
import {startRunnerFixture} from './fixtures/runner-ui.mjs';
import {collectPageErrors,drainPageErrors} from './fixtures/page-errors.mjs';

const NAMES=['Dependabot pull requests and dependency upgrades','Relocate installed workspaces to another folder','Findings view for structured skill results'];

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
  const errors=[];await collectPageErrors(page,errors);
  await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&collection=alpha&session=${session.id}#token=${f.token}`);
  const tray=page.locator('.embedded-chat:visible .subagent-tray').first();
  await expect(tray.locator('.subagent-chip-item')).toHaveCount(NAMES.length);
  for(const width of [1000,760]){
   await page.setViewportSize({width,height:800});
   const boxes=await tray.evaluate(node=>{
    const chips=node.querySelector('.subagent-chips').getBoundingClientRect();
    return [...node.querySelectorAll('.subagent-chip-item')].map(item=>{
     const box=item.getBoundingClientRect(),name=item.querySelector('.subagent-chip-name'),stop=item.querySelector('.subagent-stop');
     const at=document.elementFromPoint(box.left+box.width/2,box.top+box.height/2);
     return {box:[box.left,box.top,box.right,box.bottom],inside:box.left>=chips.left-1&&box.right<=chips.right+1,onTop:item.contains(at),
      ellipsis:name&&name.scrollWidth>name.clientWidth?getComputedStyle(name).textOverflow:'fits',
      stop:stop&&(()=>{const s=stop.getBoundingClientRect();return s.left>=box.left-1&&s.right<=box.right+1&&s.top>=box.top-1&&s.bottom<=box.bottom+1;})()};
    });
   });
   boxes.forEach((b,i)=>{
    assert.ok(b.inside,`${name} ${width}px: chip ${i} lies inside the chip row, not scrolled or cut off (${b.box})`);
    assert.ok(b.onTop,`${name} ${width}px: chip ${i} is visible, nothing covers it`);
    assert.ok(b.ellipsis==='fits'||b.ellipsis==='ellipsis',`${name} ${width}px: a long name ends in an ellipsis, got ${b.ellipsis}`);
    if(b.stop!==null)assert.ok(b.stop,`${name} ${width}px: chip ${i}'s stop button sits inside its chip`);
   });
   for(let i=0;i<boxes.length;i++)for(let j=i+1;j<boxes.length;j++){
    const [a,b]=[boxes[i].box,boxes[j].box];
    assert.ok(a[2]<=b[0]+1||b[2]<=a[0]+1||a[3]<=b[1]+1||b[3]<=a[1]+1,`${name} ${width}px: chips ${i} and ${j} overlap`);
   }
  }
  assert.ok(await tray.locator('.subagent-stop').count()>0,`${name}: running sub-agents offer a stop button`);
  await drainPageErrors(errors);assert.deepEqual(errors,[]);
  console.log(`PASS subagent tray (${name}): every chip in sight, none overlapping, stop inside its chip`);
 }finally{await browser?.close();await server.close();await f.close();}
}
const engines=process.argv.includes('--webkit')?{webkit}:process.argv.includes('--chromium')?{chromium}:{webkit,chromium};
for(const [name,engine] of Object.entries(engines))await run(name,engine);
