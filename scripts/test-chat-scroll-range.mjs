// The scrollbar describes the conversation, not the rows that happen to be
// mounted. Wheeling through a long, uneven conversation leaves the scroll
// range (the thumb's size) and the thumb's place steady, and a thumb dragged
// into history that is not mounted shows the messages that belong there.
import {testViteCache,createServer} from './fixtures/vite-cache.mjs';
import react from '@vitejs/plugin-react';
import {webkit,chromium,expect} from './fixtures/playwright.mjs';
import {fileURLToPath} from 'node:url';
import assert from 'node:assert/strict';
import {startRunnerFixture} from './fixtures/runner-ui.mjs';
import {collectPageErrors,drainPageErrors} from './fixtures/page-errors.mjs';

const engines=process.argv.includes('--webkit')?{webkit}:process.argv.includes('--chromium')?{chromium}:{webkit,chromium};
const TURNS=300;
// Uneven rows, the same on every run: one-line answers, long prose, code, lists and tables.
let seed=7;const random=()=>(seed=(seed*1103515245+12345)&0x7fffffff)/0x7fffffff;
// One reply several screens tall, to scroll into the middle of.
const TALL=150;
function reply(i){
 const kind=random();
 if(i===TALL)return `Reply ${i} TALL_REPLY\n\n${Array.from({length:120},(_,k)=>`Tall paragraph ${k}.`).join('\n\n')}`;
 if(kind<.35)return `Reply ${i}. Done.`;
 if(kind<.7)return `Reply ${i}\n\n${Array.from({length:1+Math.floor(random()*6)},(_,k)=>`Paragraph ${k}. ${'Some words to read here. '.repeat(5+Math.floor(random()*30))}`).join('\n\n')}`;
 if(kind<.85)return `Reply ${i}\n\n\`\`\`ts\n${Array.from({length:5+Math.floor(random()*60)},(_,k)=>`const value${k} = compute(${k}); // line ${k}`).join('\n')}\n\`\`\`\n\nEnd.`;
 return `Reply ${i}\n\n${Array.from({length:3+Math.floor(random()*25)},(_,k)=>`- item ${k} with **bold** and \`code\``).join('\n')}\n\n| a | b |\n|---|---|\n${Array.from({length:Math.floor(random()*15)},(_,k)=>`| ${k} | value |`).join('\n')}`;
}
for(const [name,engine] of Object.entries(engines)){
 seed=7;
 const f=await startRunnerFixture();
 Object.assign(f.sessions[0],{status:'done',busy:false,provider:'claude'});
 const channel=f.openEvents('alpha-session');
 for(let i=0;i<TURNS;i++){channel.push({type:'operation_accepted',text:`Prompt ${i}`});channel.push({type:'message_delta',text:reply(i)});}
 const server=await createServer({...testViteCache(import.meta.url),configFile:false,root:fileURLToPath(new URL('../apps/web',import.meta.url)),logLevel:'error',plugins:[react()],server:{host:'127.0.0.1',port:0,proxy:{'/lazybox.bench.v1.RunnerService/':{target:f.url}}}});
 let browser;
 try{
  await server.listen();browser=await engine.launch({headless:true});
  const page=await browser.newPage({viewport:{width:1300,height:850}});page.setDefaultTimeout(15000);
  // A slow machine widens the gap between a wheel step and the rows it makes mount (THROTTLE=6 node … --chromium).
  const cdp=name==='chromium'?await page.context().newCDPSession(page):undefined;
  const throttle=rate=>cdp?.send('Emulation.setCPUThrottlingRate',{rate});
  if(process.env.THROTTLE&&cdp){await throttle(Number(process.env.THROTTLE));page.setDefaultTimeout(60000);}
  const errors=[];await collectPageErrors(page,errors);
  await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&collection=alpha&session=alpha-session#token=${f.token}`);
  const pane=page.locator('.messages:visible');
  const latest=page.getByRole('button',{name:'Jump to latest'});
  await expect(pane).toContainText(`Reply ${TURNS-1}`);
  // The whole history is in, and the rows of the tail were measured.
  await expect(pane.getByRole('button',{name:'Show earlier messages'})).toContainText(`${2*TURNS-40} more`);
  const frames=()=>pane.evaluate(async()=>{for(let i=0;i<3;i++)await new Promise(requestAnimationFrame);});
  await frames();
  const geometry=()=>pane.evaluate(node=>({top:node.scrollTop,height:node.scrollHeight,client:node.clientHeight,rows:node.querySelectorAll('[data-message-id]').length}));
  const opened=await geometry();
  assert.ok(opened.rows<=180,'only a window of the conversation is mounted');
  // 600 messages are far more than the 40 that are mounted: the range must say so.
  assert.ok(opened.height>opened.client*40,`${name}: the scroll range covers the whole conversation, not the mounted rows (${opened.height} for a ${opened.client} px pane)`);

  // One sample per frame: the range, the thumb's place, and how far the rows
  // that were on screen in the frame before moved. A row that left the DOM
  // cannot be followed: another that was on screen with it must still be there.
  await pane.evaluate(node=>{
   const samples=[];window.__samples=samples;
   const visible=()=>{
    const box=node.getBoundingClientRect(),rows=new Map();
    for(const row of node.querySelectorAll('[data-message-id]')){
     const at=row.getBoundingClientRect();
     if(at.height>0&&at.bottom>box.top&&at.top<box.bottom)rows.set(row.dataset.messageId,at.top);
    }
    return rows;
   };
   let held=visible();
   const tick=()=>{
    let moved=null;
    for(const [id,top] of held){
     const row=node.querySelector(`[data-message-id="${CSS.escape(id)}"]`);
     if(row){moved=row.getBoundingClientRect().top-top;break;}
    }
    const now=visible();
    samples.push({top:node.scrollTop,height:node.scrollHeight,client:node.clientHeight,moved,lost:held.size>0&&moved===null,blank:now.size===0});
    held=now;if(!window.__stop)requestAnimationFrame(tick);
   };
   requestAnimationFrame(tick);
  });
  const box=await pane.boundingBox();
  await page.mouse.move(box.x+box.width/2,box.y+box.height/2);
  // A slow machine, as CI's is: Chromium's CPU four times slower, and WebKit (which has no such switch)
  // busy for 20 ms of every frame. For the first steps only: both defects it shows came within 70 of them.
  const slow=async on=>{
   if(!process.env.THROTTLE)await throttle(on?4:1);
   if(name==='webkit')await page.evaluate(on=>{window.__idle=!on;if(!on)return;const busy=()=>{const end=performance.now()+20;while(performance.now()<end);if(!window.__idle)requestAnimationFrame(busy);};requestAnimationFrame(busy);},on);
  };
  const wheel=async(delta,steps,slowFor=0)=>{
   if(slowFor)await slow(true);
   for(let i=0;i<steps;i++){if(i===slowFor&&slowFor)await slow(false);await page.mouse.wheel(0,delta);await page.waitForTimeout(16);}
   // Until the pane holds no correction for later and has been still for 400 ms: an engine that
   // animates wheel steps (WebKit on Linux) is still scrolling after the last one, and the correction
   // a gesture kept in the spacer goes into the offset once it has stopped (data-scroll-settling).
   // Bounded: a pane that never settles fails here with what it was doing, not at the gate's deadline.
   const still=await pane.evaluate(node=>new Promise(resolve=>{let seen='',since=performance.now(),changes=0;const start=performance.now();const tick=()=>{const now=`${Math.round(node.scrollTop)}/${node.scrollHeight}/${node.hasAttribute('data-scroll-settling')}`;if(now!==seen){seen=now;since=performance.now();changes++;}if(!node.hasAttribute('data-scroll-settling')&&performance.now()-since>400)resolve('');else if(performance.now()-start>20000)resolve(`not still after 20 s: offset/height/holding ${seen}, ${changes} changes`);else requestAnimationFrame(tick);};requestAnimationFrame(tick);}));
   assert.equal(still,'',`${name}: the pane settles once the wheel stops`);
   return page.evaluate(()=>window.__samples.splice(0));
  };
  const check=(samples,how,{range,step,sent})=>{
   const heights=samples.map(sample=>sample.height),low=Math.min(...heights),high=Math.max(...heights);
   console.log(`${name}: ${how}: ${low} to ${high} px (ratio ${(high/low).toFixed(3)})`);
   assert.ok(high/low<range,`${name}: ${how}: the scroll range, and so the thumb's size, stays steady (${low} to ${high} px)`);
   // Every frame shows messages, and one of those of the frame before is still mounted:
   // a wheel step never exchanges everything on screen, nor leaves a spacer there.
   assert.equal(samples.filter(sample=>sample.blank).length,0,`${name}: ${how}: no frame shows unmounted history`);
   assert.equal(samples.filter(sample=>sample.lost).length,0,`${name}: ${how}: no frame replaces every message that was on screen`);
   // Where the thumb stands on its track, beyond what the scrolling itself moved it.
   let hop=0,travelled=0;
   for(let i=1;i<samples.length;i++){
    const a=samples[i-1],b=samples[i];
    hop=Math.max(hop,Math.abs(b.top/(b.height-b.client)-a.top/(a.height-a.client))-Math.abs(b.moved||0)/(b.height-b.client));
    travelled+=b.moved||0;
   }
   assert.ok(hop<step,`${name}: ${how}: the thumb does not hop along its track (${(hop*100).toFixed(1)}% in one frame)`);
   // What was on screen travelled as far as the wheel was turned, in all: rows exchanged on the way
   // moved nothing. The total is what the test sent, not the events the page saw: a busy page is
   // handed fewer events than the browser scrolls by, and a frame can carry several steps.
   // To within rounding, on a slow machine too: a spacer that shrank above the reader once let the
   // browser clamp them to the end of a range that was briefly shorter, so the clamp and the correction
   // both moved what they read; and WebKit dropped the scroll in flight whenever the page scrolled the
   // pane during the gesture (on Linux it animates every wheel step). Each cost hundreds of pixels.
   if(sent!==undefined)assert.ok(Math.abs(travelled+sent)<=20,`${name}: ${how}: what the reader looks at travels with the wheel (${Math.round(travelled)} px for ${-sent} px of wheel)`);
  };
  // Up through history nobody has seen: heights are estimates until the rows mount. On a slow machine
  // for the first 120 steps: a refined estimate then lands while the reader is near the end of the
  // range, and rows mount while wheel steps are still in flight.
  const up=await wheel(-100,300,120);
  await expect(latest).toBeVisible();
  check(up,'wheeling up through unseen history',{range:1.25,step:.05,sent:-100*300});
  // Back down through rows that were measured: nothing is left to estimate.
  // Down, a block with its own scrollbar takes the wheel first: the distance is not the wheel's alone.
  const down=await wheel(100,300);
  check(down,'wheeling back down',{range:1.01,step:.01});
  await page.evaluate(()=>{window.__stop=true;});

  // A scrollbar reaches any part of the conversation. Setting the offset is
  // what a thumb drag does; headless WebKit paints no scrollbar to press.
  const visibleTurn=()=>pane.evaluate(node=>{
   const box=node.getBoundingClientRect();
   // A long reply can fill the pane: it names its turn as its prompt does.
   for(const row of node.querySelectorAll('.message[data-message-id]')){
    const at=row.getBoundingClientRect();
    if(at.height>0&&at.bottom>box.top&&at.top<box.bottom)return Number(/(?:Prompt|Reply) (\d+)/.exec(row.textContent)?.[1]);
   }
   return -1;
  });
  const onScreen=()=>pane.evaluate(node=>{
   const box=node.getBoundingClientRect();
   return [...node.querySelectorAll('[data-message-id]')].some(row=>{const at=row.getBoundingClientRect();return at.height>0&&at.bottom>box.top+40&&at.top<box.bottom-40;});
  });
  await pane.evaluate(node=>{node.scrollTop=(node.scrollHeight-node.clientHeight)*.3;});
  await expect.poll(onScreen,{message:`${name}: a thumb dragged into unmounted history shows its messages`}).toBe(true);
  await expect.poll(async()=>{const turn=await visibleTurn();return turn<0?turn:Math.abs(turn/TURNS-.3)<.15;},{message:`${name}: 30% down the track is about 30% into the conversation`}).toBe(true);
  await expect(latest).toBeVisible();
  assert.ok((await geometry()).rows<=180,'landing mounts a window, not the conversation');
  // Into the middle of a reply several screens tall, away, and back by the same
  // offset: a thumb returns to where it was, not to the reply's first line.
  await page.getByRole('button',{name:'Your prompts',exact:true}).click();
  await page.getByRole('searchbox',{name:'Find a prompt'}).fill(`Prompt ${TALL}`);
  await page.keyboard.press('Enter');
  const tall=pane.locator('.message.message_delta').filter({hasText:'TALL_REPLY'});
  await expect(tall).toHaveCount(1);
  const inside=()=>tall.evaluate(row=>{const pane=row.closest('.messages');return{offset:pane.getBoundingClientRect().top-row.getBoundingClientRect().top,height:row.getBoundingClientRect().height,top:pane.scrollTop};});
  await tall.evaluate(row=>{const pane=row.closest('.messages');pane.scrollTop+=row.getBoundingClientRect().top-pane.getBoundingClientRect().top+1500;});
  await frames();
  const read=await inside();
  assert.ok(read.height>3*opened.client&&Math.abs(read.offset-1500)<2,`the reader is 1500 px into a ${Math.round(read.height)} px reply`);
  // Away to rows that were measured already: measuring others above the reply
  // would move it, and its offset with it.
  await pane.evaluate(node=>{node.scrollTop=node.scrollHeight;});
  await expect(tall,'the tall reply left the mounted window').toHaveCount(0);
  await expect(latest).toBeHidden();
  await pane.evaluate((node,top)=>{node.scrollTop=top;},read.top);
  await expect(tall).toHaveCount(1);
  await frames();
  const back=await inside();
  assert.ok(Math.abs(back.offset-read.offset)<=120,`${name}: returning into a measured reply keeps the place inside it (${Math.round(read.offset)} → ${Math.round(back.offset)} px in)`);
  assert.ok(Math.abs(back.top-read.top)<=120,`${name}: and leaves the thumb where it was put (${Math.round(read.top)} → ${Math.round(back.top)})`);
  // A busy browser can deliver the final scroll event after the pointer
  // release timer. The timer already sees the new offset, deep in a spacer.
  const landedRows=(await geometry()).rows;
  const releaseScroll=await pane.evaluateHandle(node=>{
   const defer=event=>{if(event.target===node)event.stopImmediatePropagation();};
   window.addEventListener('scroll',defer,true);
   node.dispatchEvent(new PointerEvent('pointerdown',{pointerType:'mouse',button:0}));
   node.scrollTop=0;
   window.dispatchEvent(new PointerEvent('pointerup',{pointerType:'mouse'}));
   return ()=>{
    window.removeEventListener('scroll',defer,true);
    node.dispatchEvent(new Event('scroll'));
   };
  });
  try{
   await expect.poll(visibleTurn,{message:`${name}: the timer lands at the first turn before the scroll event`}).toBe(0);
   const pendingRows=(await geometry()).rows;
   assert.ok(pendingRows<=landedRows,`${name}: jump into a spacer must not prepend a history page (${pendingRows} rows)`);
  }finally{
   await releaseScroll.evaluate(release=>release());
   await releaseScroll.dispose();
  }
  await expect.poll(visibleTurn,{message:`${name}: the top of the track is the first turn`}).toBe(0);
  await pane.evaluate(node=>{node.scrollTop=node.scrollHeight;});
  await expect(pane).toContainText(`Reply ${TURNS-1}`);
  await expect(latest,`${name}: the bottom of the track is the latest reply, followed again`).toBeHidden();
  await expect.poll(()=>pane.evaluate(node=>node.scrollHeight-node.clientHeight-node.scrollTop)).toBeLessThan(3);
  // Later replies can mount taller than they were assumed: few characters, many
  // lines. With less than a pane of them assumed below, the bottom of the track
  // is still the latest reply, not the next rows with the reader left above them.
  await page.mouse.move(box.x+box.width/2,box.y+box.height/2);
  await page.mouse.wheel(0,-300);
  await expect(latest).toBeVisible();
  channel.push({type:'operation_accepted',operationId:'edit-short',text:'Short'});
  channel.push({type:'message_delta',text:`LATE_REPLY\n\n${Array.from({length:90},(_,k)=>`${k}`).join('\n\n')}\n\nLATE_END`});
  await expect(pane.getByRole('button',{name:'Show later messages'})).toBeVisible();
  const assumed=await pane.evaluate(node=>({after:node.querySelectorAll('.history-space')[1].offsetHeight,client:node.clientHeight}));
  assert.ok(assumed.after>0&&assumed.after<assumed.client,`the unmounted reply is assumed shorter than the pane (${assumed.after} of ${assumed.client} px)`);
  await pane.evaluate(node=>{node.scrollTop=node.scrollHeight;});
  await expect(pane).toContainText('LATE_END');
  await expect.poll(()=>pane.evaluate(node=>node.scrollHeight-node.clientHeight-node.scrollTop),{message:`${name}: the bottom of the track is the latest reply even when it mounts taller than assumed`}).toBeLessThan(3);
  await expect(latest).toBeHidden();
  assert.ok(await pane.locator('.message.message_delta').filter({hasText:'LATE_END'}).evaluate(row=>row.getBoundingClientRect().height)>3*assumed.client,'the late reply did mount several panes tall');
  // Virtualizing an edited row must not discard unsent corrections.
  const composer=page.locator('textarea[data-agent-composer]:visible');
  const editKey=await page.evaluate(()=>/Mac|iPhone|iPad/.test(navigator.platform)?'Meta+Shift+e':'Control+Shift+e');
  const editor=pane.getByRole('textbox',{name:'Edit message'});
  await composer.press(editKey);
  await expect(editor).toHaveValue('Short');
  await editor.fill('Short correction');
  await pane.evaluate(node=>{node.scrollTop=0;});
  await expect(pane).toContainText('Prompt 0');
  await expect(editor).toHaveCount(0);
  await composer.press(editKey);
  await expect(editor).toHaveValue('Short correction');
  await editor.press('Escape');
  await composer.press(editKey);
  await expect(editor).toHaveValue('Short');
  await drainPageErrors(errors);assert.deepEqual(errors,[]);
  console.log(`PASS ${name}: the scroll range covers the whole conversation and stays steady while wheeling through it; the thumb does not hop; a thumb dragged to 30%, the top and the bottom shows the messages there, and back into a tall reply keeps the place inside it; the bottom follows a reply that mounts taller than assumed.`);
 }finally{await browser?.close();await server.close();await f.close();}
}
