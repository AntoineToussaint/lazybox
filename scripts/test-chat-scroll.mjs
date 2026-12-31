import {testViteCache} from './fixtures/vite-cache.mjs';
import {createServer} from './fixtures/vite-cache.mjs';
import react from '@vitejs/plugin-react';
import {webkit,chromium,expect} from './fixtures/playwright.mjs';
import {fileURLToPath} from 'node:url';
import assert from 'node:assert/strict';
import {startRunnerFixture} from './fixtures/runner-ui.mjs';
import { collectPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';

import { reviewShot } from './fixtures/review-shot.mjs';
// WebKit is the desktop engine; Chromium has a different scroll pipeline
// (threaded wheel scrolling, native scroll anchoring), so both are covered.
const engines=process.argv.includes('--webkit')?{webkit}:process.argv.includes('--chromium')?{chromium}:{webkit,chromium};
const pause=ms=>new Promise(resolve=>setTimeout(resolve,ms));

async function run(name,engine){
 const fixture=await startRunnerFixture();fixture.sessions[0].model='requested-alias';fixture.sessions[0].modelReported=false;fixture.sessions[0].provider='claude';
 const channel=fixture.openEvents('alpha-session');
 channel.push({type:'session_ready',providerDataJson:Buffer.from(JSON.stringify({model:'claude-reported-model'})).toString('base64')});
 for(let i=0;i<30;i++){channel.push({type:'operation_accepted',text:`Question ${i}`});channel.push({type:'message_delta',text:`Answer ${i}\n\n${'Long answer. '.repeat(40)}`});}
 const server=await createServer({...testViteCache(import.meta.url),configFile:false,root:fileURLToPath(new URL('../apps/web',import.meta.url)),plugins:[react()],server:{host:'127.0.0.1',port:0,proxy:{'/lazybox.bench.v1.RunnerService/':{target:fixture.url}}}});
 let browser,streaming;
 try{
  await server.listen();browser=await engine.launch(name==='chromium'?{headless:true,ignoreDefaultArgs:['--hide-scrollbars']}:{headless:true});const page=await browser.newPage({viewport:{width:1440,height:900}});page.setDefaultTimeout(15000);
  const errors=[];await collectPageErrors(page, errors);
  await page.route('**/GetSession',async route=>{await new Promise(resolve=>setTimeout(resolve,500));await route.continue();});
  await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&collection=alpha&session=alpha-session#token=${fixture.token}`);
  const pane=page.locator('.messages:visible');const gap=()=>pane.evaluate(node=>node.scrollHeight-node.clientHeight-node.scrollTop);
  // Where the reader is in the mounted rows. The spacer above them is resized
  // as more heights are measured, with the pane's offset: nothing moves on screen.
  const top=()=>pane.evaluate(node=>node.scrollTop-(node.querySelector('.history-space')?.offsetHeight||0));
  // Unmounted history keeps its height in a spacer on each side of the mounted
  // rows: positions "in the mounted rows" are measured from the spacers.
  await page.evaluate(()=>{window.__space=node=>{const [before,after]=node.querySelectorAll('.history-space');return{before:before?.offsetHeight||0,after:after?.offsetHeight||0};};});
  const below=()=>pane.evaluate(node=>node.scrollHeight-node.clientHeight-node.scrollTop-window.__space(node).after);
  const latest=page.getByRole('button',{name:'Jump to latest'});
  await expect(pane).toContainText('Answer 29');await expect(page.locator('.conversation-title')).toBeVisible();
  await expect.poll(gap,{message:'Late session header must not leave the last lines below the viewport'}).toBeLessThan(3);
  await page.setViewportSize({width:1100,height:650});
  await expect.poll(gap,{message:'Resizing a followed chat must keep its real bottom visible'}).toBeLessThan(3);
  channel.push({type:'operation_accepted',text:'Show a tall diagram'});
  channel.push({type:'message_delta',text:'```mermaid\nflowchart TD\nA-->B\nB-->C\nC-->D\nD-->E\nE-->F\nF-->G\nG-->H\nH-->I\n```\n\nREAL_END'});
  const diagram=page.getByRole('img',{name:'Mermaid diagram'});await expect.poll(()=>diagram.evaluate(img=>img.complete&&img.naturalHeight>0)).toBe(true);
  await expect.poll(gap,{message:'Delayed Mermaid layout must reach the actual chat end'}).toBeLessThan(3);
  await expect(page.locator('.chat-heading')).toContainText('claude-reported-model');await expect(page.locator('.chat-heading')).not.toContainText('claude-default');
  // The streamed model name can arrive before the deliberately delayed
  // session and its controls. Measure the pane with those controls in place.
  await expect(page.locator('.chat-heading .chat-status[data-state="running"]')).toBeVisible();
  await expect.poll(gap).toBeLessThan(3);
  const followedHeight=await pane.evaluate(node=>node.clientHeight);
  // Deliberately read earlier messages, then stream and resize without snapping back.
  await pane.evaluate(node=>{node.scrollTop=window.__space(node).before+200;node.dispatchEvent(new Event('scroll'));});await expect(latest).toBeVisible();
  // It floats over the conversation: an opaque chip, so its label never lands on the text beneath it.
  for(const state of ['rest','hover']){
   if(state==='hover')await latest.hover();
   const background=await latest.evaluate(node=>getComputedStyle(node).backgroundColor);
   const alpha=background.startsWith('rgba')?Number(background.match(/[\d.]+(?=\))/)[0]):background.startsWith('rgb')?1:0;
   assert.equal(alpha,1,`Jump to latest must be opaque at ${state}, got ${background}`);
  }
  assert.equal(await pane.evaluate(node=>node.clientHeight),followedHeight,'Showing Jump to latest must preserve the scroll range');
  const reading=await top();channel.push({type:'message_delta',text:'\n\nMore text while reading earlier.'});await expect(pane).toContainText('More text while reading earlier.');await page.setViewportSize({width:1100,height:750});
  assert.ok(Math.abs((await top())-reading)<3,'stream and layout must preserve intentional reading position');
  await page.locator('.workspace-row').filter({hasText:'Beta release'}).locator('button').first().click();await page.locator('.workspace-row').filter({hasText:'Alpha feature'}).locator('button').first().click();await expect.poll(top).toBe(reading);
  await latest.click();await expect.poll(gap).toBeLessThan(3);
  await pane.evaluate(node=>{node.scrollTop=window.__space(node).before+200;node.dispatchEvent(new Event('scroll'));});
  await page.getByRole('textbox',{name:'Message',exact:true}).fill('Continue from here');await page.getByRole('button',{name:'Send message',exact:true}).click();
  await expect.poll(gap,{message:'Sending should return to the latest turn'}).toBeLessThan(3);
  channel.push({type:'operation_accepted',text:'Continue from here'});channel.push({type:'message_delta',text:'LATEST_SENT_TURN'});await expect(pane).toContainText('LATEST_SENT_TURN');await expect.poll(gap).toBeLessThan(3);

  await pane.getByRole('button',{name:'Show earlier messages'}).evaluate(button=>button.click());
  // While detached, incoming turns sit beyond the rendered window. Reaching
  // its bottom should reveal the next page and preserve the reading position.
  await pane.evaluate(node=>{node.scrollTop=node.scrollHeight-node.clientHeight-300;node.dispatchEvent(new Event('scroll'));});
  await expect(latest).toBeVisible();
  for(let n=0;n<8;n++){
   channel.push({type:'operation_accepted',text:'New question '+n});
   channel.push({type:'message_delta',text:'Answer while reading '+n+' '+ 'detail '.repeat(100)});
  }
  await expect(pane.getByRole('button',{name:'Show later messages'})).toBeVisible();
  // The turns that arrived are part of the scroll range before they are mounted.
  assert.ok(await pane.evaluate(node=>window.__space(node).after)>100,'Unmounted later turns keep their place in the scroll range');
  await pane.hover();
  await page.mouse.wheel(0,500);
  await expect(pane).toContainText('Answer while reading 0');
  await expect.poll(gap,{message:'Mounting the next rows must leave their unread replies below the viewport'}).toBeGreaterThan(100);
  await expect(latest).toBeVisible();
  // The end of the scroll range is the latest reply, however far the wheel goes.
  await page.mouse.wheel(0,200000);
  await expect(pane).toContainText('Answer while reading 7');
  await expect.poll(gap,{message:'Wheeling to the end of the range reaches the latest reply'}).toBeLessThan(3);
  await expect(latest).toBeHidden();

  // Dragging the native scrollbar maps a fixed track to a fixed scroll range.
  // Prefetching another page before the thumb reaches the end changes that
  // mapping underneath the pointer. Headless WebKit has an overlay scrollbar;
  // Chromium exercises the native scrollbar, with the same movement in both.
  await page.addStyleTag({content:'.messages::-webkit-scrollbar{width:16px}.messages::-webkit-scrollbar-track{background:#eee}.messages::-webkit-scrollbar-thumb{background:#777;min-height:40px;border:0}.messages::-webkit-scrollbar-button{display:none;width:0;height:0}'});
  await pane.evaluate(()=>new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve))));
  await pane.evaluate(node=>{node.scrollTop=node.scrollHeight-node.clientHeight*3;node.dispatchEvent(new Event('scroll'));});
  await expect(latest).toBeVisible();
  for(let n=0;n<8;n++){
   channel.push({type:'operation_accepted',text:'Question during thumb drag '+n});
   channel.push({type:'message_delta',text:'Reply during thumb drag '+n+' '+'more '.repeat(100)});
  }
  await expect(pane.getByRole('button',{name:'Show later messages'})).toBeVisible();
  // Show later appears on the first turn. Measure only after the last
  // prompt has arrived so incoming turns cannot resize the track mid-drag.
  await expect(page.locator('.prompt-rail button').last()).toHaveAttribute('title',/Question during thumb drag 7/);
  const track=await pane.evaluate(node=>{
   const rect=node.getBoundingClientRect(),height=node.clientHeight,max=node.scrollHeight-height;
   const size=Math.max(40,height*height/node.scrollHeight);
   const y=gap=>rect.top+(max-gap)/max*(height-size)+size/2;
   return {x:rect.right-Math.max(3,(node.offsetWidth-node.clientWidth)/2),from:y(max-node.scrollTop),near:y(height/2),end:rect.bottom-1,height:node.scrollHeight,native:node.offsetWidth>node.clientWidth};
  });
  if(name==='chromium')assert.ok(track.native,'exercise the native scrollbar');
  await page.mouse.move(track.x,track.from);await page.mouse.down();
  await page.mouse.move(track.x,track.near,{steps:6});
  if(!track.native)await pane.evaluate(node=>{node.scrollTop=node.scrollHeight-1.5*node.clientHeight;});
  await pane.evaluate(()=>new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve))));
  {const during=await pane.evaluate(node=>node.scrollHeight);assert.ok(Math.abs(during-track.height)<track.height*.05,`${name}: do not resize the thumb partway through a scrollbar drag (range ${track.height} → ${during} px)`);}
  await page.mouse.move(track.x,track.end,{steps:4});
  if(!track.native)await pane.evaluate(node=>{node.scrollTop=node.scrollHeight;});
  await page.mouse.up();
  await expect(pane).toContainText('Reply during thumb drag 0');
  await pane.focus();await page.keyboard.press("End");
  await expect.poll(gap).toBeLessThan(3);

  // A compositor correction during an upward key scroll is not a new
  // downward input, even when both positions are within the follow threshold.
  await pane.evaluate(node=>{
   node.scrollTop=node.scrollHeight;node.dispatchEvent(new Event('scroll'));
   node.dispatchEvent(new KeyboardEvent('keydown',{key:'Home',bubbles:true,cancelable:true}));
   node.scrollTop-=10;node.dispatchEvent(new Event('scroll'));
   node.scrollTop+=2;node.dispatchEvent(new Event('scroll'));
  });
  await expect(latest,'A correction during upward scrolling must not resume following').toBeVisible();
  await latest.click();await expect.poll(gap).toBeLessThan(3);

  // A reply streams in a delta every 30 ms. Whatever way the reader scrolls
  // up, following stops at once and nothing pulls them back down.
  channel.push({type:'operation_accepted',text:'Stream a long reply'});
  // Pace the producer from the rendered stream. A slow CI browser otherwise
  // accumulates deltas while Playwright itself waits to sample the scrollTop.
  // Each gesture still has to hold while new content is visibly arriving.
  let line=0,stopped=false;
  const stream=async()=>{
   while(!stopped){
    line++;
    const marker=`Streamed line ${line}.`;
    channel.push({type:'message_delta',text:`${marker} ${'More streamed words. '.repeat(line%5?3:12)}\n\n`});
    await page.waitForFunction(text=>document.querySelector('.messages-content')?.textContent.includes(text)||Array.from(document.querySelectorAll('.messages button.show-earlier')).some(button=>button.textContent==='Show later messages'),marker);
    await pause(30);
   }
  };
  streaming=()=>{stopped=true;};
  const streamDone=stream();
  // Test failures close the browser while the producer may be waiting for a paint.
  streamDone.catch(()=>{});
  await expect(pane).toContainText('Streamed line 20');await expect.poll(gap,{message:'A followed stream stays at the bottom'}).toBeLessThan(3);
  const settle=how=>pane.evaluate(async(node,label)=>{
   // Sample in the browser. Under load three Playwright round trips can
   // exceed the entire deadline even when scrollTop never moves.
   const at=()=>node.scrollTop-(node.querySelector('.history-space')?.offsetHeight||0);
   let last=at(),stableSince=performance.now(),frames=0;
   const start=stableSince;
   for(;;){
    await new Promise(requestAnimationFrame);
    const now=performance.now(),top=at();
    if(Math.abs(top-last)>=1){stableSince=now;frames=0;}
    else frames++;
    if(frames>=3&&now-stableSince>=240)return top;
    if(now-start>3000&&now-stableSince<240)throw new Error(`${label}: scrollTop still moving (${last} → ${top})`);
    last=top;
   }
  },`${name}: ${how}`);
  // Observe actual DOM progress, including a larger delta every fifth line.
  // Elapsed wall time alone says nothing about how far a busy browser got.
  const afterStreamProgress=async(check,count=5)=>{
   let observed=line;
   for(let i=0;i<count;i++){
    await page.waitForFunction(previous=>{
     const text=document.querySelector('.messages-content')?.textContent ?? '';
     return text.includes(`Streamed line ${previous+1}.`);
    },observed);
    await check();
    observed=line;
   }
  };
  const holds=async(how,nudge=false)=>{
   // Wheel delivery is asynchronous. A quiet pane before the gesture lands
   // is not evidence that the gesture has finished.
   await expect(latest,`${how}: the Latest pill offers the way back`).toBeVisible();
   await expect.poll(gap,{message:`${name}: ${how} moves away from the bottom`}).toBeGreaterThan(nudge?1:200);
   const held=await settle(how),grown=await pane.evaluate(node=>node.scrollHeight);
   if(!nudge)assert.ok(held<grown-(await pane.evaluate(node=>node.clientHeight))-200,`${how}: the reader is clearly away from the bottom`);
   await expect(latest,`${how}: the Latest pill offers the way back`).toBeVisible();
   if(await pane.getByRole('button',{name:'Show later messages'}).count()){
    // Paging can unmount the streaming row. Observe the fixture's progress
    // while checking that the historical viewport stays in place.
    const target=line+10;
    await expect.poll(()=>line).toBeGreaterThan(target);
    assert.ok(Math.abs(await top()-held)<=4,`${how}: history moved while new deltas arrived`);
    return;
   }
   // A frame-by-frame record of the pane while it must hold: a failure says what moved, not only that
   // something did (the spacer above, the offset, the spacer below, the first row on screen and its offset,
   // and a correction held for later), so a rare CI-only failure can be diagnosed from its log.
   await pane.evaluate(node=>{const t0=performance.now(),log=[];node.__holdLog=log;const tick=()=>{if(node.__holdLog!==log)return;const sp=node.querySelectorAll('.history-space'),pt=node.getBoundingClientRect().top,row=[...node.querySelectorAll('[data-message-id]')].find(r=>r.getBoundingClientRect().bottom>pt),k=[Math.round(node.scrollTop),sp[0]?.offsetHeight||0,sp[1]?.offsetHeight||0,row?.dataset.messageId,row?Math.round(row.getBoundingClientRect().top-pt):null,node.hasAttribute('data-scroll-settling')?1:0].join(' ');if(log.at(-1)?.slice(log.at(-1).indexOf(' ')+1)!==k)log.push(`${Math.round(performance.now()-t0)}ms ${k}`);requestAnimationFrame(tick);};requestAnimationFrame(tick);});
   const holdLog=()=>pane.evaluate(node=>{const log=node.__holdLog||[];node.__holdLog=undefined;return log.slice(-40).join('\n');});
   try{
    await afterStreamProgress(async()=>{
     const now=await top();
     if(Math.abs(now-held)>4)assert.fail(`${name}: ${how} must hold the reading position while the stream continues (${held} → ${now})\n[ms scrollTop spacerAbove spacerBelow firstRow rowOffset settling]\n${await holdLog()}`);
    });
   }finally{await holdLog().catch(()=>{});}
   assert.ok(await pane.evaluate(node=>node.scrollHeight)>grown+50,`${how}: the stream kept writing while the reader held still`);
  };
  const follows=async how=>{
   await expect.poll(gap,{message:`${name}: ${how} resumes following`}).toBeLessThan(3);await expect(latest).toBeHidden();
   await afterStreamProgress(()=>expect.poll(gap,{message:`${name}: ${how}: following holds while the stream continues`}).toBeLessThan(3));
  };
  const box=await pane.boundingBox();
  // Mouse wheel / trackpad.
  // Clicking the pill moves the mouse off the pane: each wheel starts over the reading area.
  const wheel=async dy=>{await page.mouse.move(box.x+box.width/2,box.y+box.height/3);await page.mouse.wheel(0,dy);};
  await wheel(-400);
  await holds('Wheel up mid-stream');
  await latest.click();await follows('The Latest pill');
  // A small nudge up, still within the follow threshold, is a scroll up too.
  await wheel(-30);await holds('A 30 px wheel nudge up',true);
  // Scrolling back to the bottom resumes following.
  await wheel((await gap())+20000);await follows('Wheeling back to the bottom');
  // Keyboard.
  await pane.focus();await page.keyboard.press('PageUp');await holds('PageUp mid-stream');
  const endGap=await pane.evaluate(node=>{node.dispatchEvent(new KeyboardEvent('keydown',{key:'End',bubbles:true,cancelable:true}));return node.scrollHeight-node.clientHeight-node.scrollTop;});
  assert.ok(endGap<3,'End resumes following immediately, before native scrolling or another streamed delta');
  await page.keyboard.press('End');await follows('End');
  // Alpha is the first sidebar row. Navigation at that edge keeps following.
  const firstWorkspace=page.locator('.collection-panel .workspace-link:visible').first();
  await expect(firstWorkspace).toHaveAttribute('aria-current','page');
  await pane.click({position:{x:8,y:32}});
  await expect(pane).toBeFocused();
  await pane.evaluate(node=>{
   window.addEventListener('keydown',event=>{
    window.__edgeKey={key:event.key,claimed:event.defaultPrevented,transcript:event.target===node,
     selected:!window.getSelection()?.isCollapsed,overlay:document.querySelector('dialog[open], [popover]:popover-open, .workspace-actions[open]')?.className};
   },{once:true});
  });
  await page.keyboard.press('ArrowUp');
  const edgeKey=await page.evaluate(()=>window.__edgeKey);
  assert.ok(edgeKey?.transcript&&edgeKey.claimed&&edgeKey.key==='ArrowUp',JSON.stringify(edgeKey));
  await follows('ArrowUp at the first workspace');
  await pane.focus();
  await page.keyboard.press('Home');await holds('Home mid-stream');
  await latest.click();await follows('The Latest pill after Home');
  await expect.poll(gap).toBeLessThan(3);
  // The custom scrollbar changes the pane's content width. Wait until the
  // prompt rail has consumed that resize before sampling the drag geometry.
  await expect.poll(()=>pane.evaluate(node=>{
   const edge=node.getBoundingClientRect().left+node.clientLeft+node.clientWidth;
   const markers=[...node.parentElement.querySelectorAll('.prompt-rail button')];
   return markers.length>0&&markers.every(marker=>marker.getBoundingClientRect().right<=edge);
  }),{message:`${name}: prompt markers must leave the scrollbar gutter clear`}).toBe(true);
  // Dragging the scrollbar thumb.
  const bar=await pane.evaluate(node=>{const r=node.getBoundingClientRect(),thumb=Math.max(40,node.clientHeight*node.clientHeight/node.scrollHeight);return{x:r.right-Math.max(3,(node.offsetWidth-node.clientWidth)/2),y:Math.min(r.top+node.clientHeight-thumb/2,r.top+node.scrollTop/node.scrollHeight*node.clientHeight+thumb/2),native:node.offsetWidth>node.clientWidth};});
  if(name==='chromium')assert.ok(bar.native,'Chromium must exercise a real scrollbar drag');

  await page.mouse.move(bar.x,bar.y);await page.mouse.down();
  for(let step=1;step<=8;step++){await page.mouse.move(bar.x,bar.y-step*12);await pause(30);}
  // Headless macOS WebKit has no painted scrollbar, even with custom CSS.
  // Keep its held-pointer simulation; Linux exercises the actual native drag.
  if(!bar.native)await pane.evaluate(node=>{node.scrollTop-=600;return new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve)));});
  await page.mouse.up();await holds('A scrollbar drag mid-stream');
  // A layout shift above the viewport, such as an image or diagram rendering
  // in an earlier message, leaves what the reader looks at where it is.
  // The drag above can land on the very first mounted row. For this
  // separate assertion, leave a real row above the viewport to resize.
  const moved=await pane.evaluate(node=>{
   const rows=node.querySelectorAll('[data-message-id]');
   const top=node.getBoundingClientRect().top;
   const bottom=rows[0].getBoundingClientRect().bottom;
   if(bottom<top-20)return false;
   node.scrollTop+=bottom-top+60;
   return true;
  });
  if(moved)await settle('Preparing a row above the viewport');
  const shift=async(padding,how)=>{
   const before=await pane.evaluate((node,padding)=>{
    const paneTop=node.getBoundingClientRect().top,rows=[...node.querySelectorAll('[data-message-id]')];
    const seen=rows.find(row=>row.getBoundingClientRect().bottom>paneTop+40),above=rows.filter(row=>row.getBoundingClientRect().bottom<paneTop-20).at(-1);
    const offset=seen.getBoundingClientRect().top-paneTop;above.style.paddingBottom=padding;window.__seen=seen;return offset;
   },padding);
   await pause(300);
   for(const end=Date.now()+1000;Date.now()<end;){await pause(100);const after=await pane.evaluate(node=>window.__seen.getBoundingClientRect().top-node.getBoundingClientRect().top);assert.ok(Math.abs(after-before)<=4,`${name}: ${how} moved the reading position (${before} → ${after})`);}
  };
  await shift('360px','Content growing above the viewport');
  await shift('0px','Content shrinking above the viewport');
  // Rich text can replace a node while keeping the surrounding message.
  // Replace the exact hit element, then grow an earlier row in the same frame.
  // The gap between two messages can be at the top edge: move up a little, to a message.
  await pane.evaluate(node=>{
   const box=node.getBoundingClientRect(),hit=()=>document.elementFromPoint(box.left+node.clientWidth/2,box.top+1);
   for(let i=0;i<40&&!hit()?.closest('[data-message-id]');i++)node.scrollTop-=4;
  });
  await pause(300);
  await pane.evaluate(node=>{
   const box=node.getBoundingClientRect(),hit=document.elementFromPoint(box.left+node.clientWidth/2,box.top+1);
   if(!hit?.closest('[data-message-id]'))throw new Error('expected a transcript anchor');
   const copy=hit.cloneNode(true);hit.replaceWith(copy);window.__replaced={hit,copy};
  });
  await shift('240px','An earlier row growing after the anchored element is replaced');
  // React still writes to the node it made, not to the copy. Put its node back:
  // when the hit is the streaming reply, the copy never shows another line.
  await pane.evaluate(()=>{const{hit,copy}=window.__replaced;copy.replaceWith(hit);});
  await expect(latest).toBeVisible();
  // Sending mid-stream, while reading, returns to the bottom and follows.
  await page.getByRole('textbox',{name:'Message',exact:true}).fill('One more thing');await page.getByRole('button',{name:'Send message',exact:true}).click();
  await follows('Sending a message');
  streaming();await streamDone;streaming=undefined;
  // Quiet activity can leave even a full transcript window shorter than the pane.
  for(let i=-100;i<100;i++){channel.push({type:'operation_accepted',text:'Short prompt '+i});channel.push({type:'message_delta',text:'Short reply '+i});}
  await expect(pane).toContainText('Short reply 99');
  // A slow downward wheel reaches the prefetch zone before the bottom.
  // A single forward page exposes all of the newly arrived replies.
  await pane.evaluate(node=>{node.scrollTop=node.scrollHeight-3*node.clientHeight;node.dispatchEvent(new Event('scroll'));});
  await expect(latest).toBeVisible();
  for(let i=100;i<120;i++){channel.push({type:'operation_accepted',text:'Short prompt '+i});channel.push({type:'message_delta',text:'Short reply '+i});}
  await expect(pane.getByRole('button',{name:'Show later messages'})).toBeVisible();
  const height=await pane.evaluate(node=>node.clientHeight);
  for(let step=0;step<5 && !(await pane.textContent()).includes('Short reply 100');step++){
   await wheel(Math.round(height/3));
   await pane.evaluate(()=>new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve))));
  }
  await expect(pane).toContainText('Short reply 100');
  await expect(pane).toContainText('Short reply 119');
  await expect(pane.getByRole('button',{name:'Show later messages'})).toHaveCount(0);
  await expect(latest).toBeVisible();
  await latest.click();

  // Move to just outside the upward prefetch zone, then wheel across it.
  await pane.evaluate(node=>{node.scrollTop=window.__space(node).before+node.clientHeight+60;node.dispatchEvent(new Event('scroll'));});
  const beforeUp=await pane.evaluate(node=>({height:node.scrollHeight,first:node.querySelector('[data-message-id]').dataset.messageId}));
  // Momentum delivers more deltas before the gesture settles. Paging must
  // keep the range and mounted rows stable through those frames.
  const duringWheel=await pane.evaluate(async node=>{
   // Simulate a busy browser delivering the idle timeout before the next
   // animation frame. Momentum is still arriving on every frame.
   for(let tick=0;tick<8;tick++){
    const schedule=window.setTimeout;
    let idle;
    if(tick===5)window.setTimeout=(fn,ms,...args)=>{
     if(ms===150)idle=fn;
     return schedule(fn,ms,...args);
    };
    try{
     node.dispatchEvent(new WheelEvent('wheel',{deltaY:-20,bubbles:true}));
     node.scrollTop-=20;
     node.dispatchEvent(new Event('scroll'));
    }finally{window.setTimeout=schedule;}
    if(tick===5){
     if(!idle)throw new Error('Wheel did not arm the edge timer');
     idle();
    }
    await new Promise(requestAnimationFrame);
    const count=node.querySelectorAll('[data-message-id]').length;
    if(count>=150)throw new Error('Mounted a settled history page during wheel momentum: '+count);
   }
   const top=node.getBoundingClientRect().top;
   const row=[...node.querySelectorAll('[data-message-id]')].find(row=>row.getBoundingClientRect().bottom>top);
   return {range:{height:node.scrollHeight,first:node.querySelector('[data-message-id]').dataset.messageId},
    anchor:{id:row.dataset.messageId,offset:row.getBoundingClientRect().top-top}};
  });
  // Rows are mounted ahead of the reader while the wheel turns: the range covers the history that
  // is not mounted, so it holds, and nothing on screen moves but by the wheel.
  assert.ok(Math.abs(duringWheel.range.height-beforeUp.height)<beforeUp.height*.05,`Keep the scroll range steady during a wheel gesture (${beforeUp.height} → ${duringWheel.range.height})`);
  await expect.poll(()=>pane.locator('[data-message-id]').first().getAttribute('data-message-id')).not.toBe(beforeUp.first);
  await expect(pane).toContainText('Short reply 119');
  await expect(pane.getByRole('button',{name:'Show later messages'})).toHaveCount(0);
  // A few rows mount while the wheel turns; the page follows once it settles.
  await expect.poll(()=>pane.locator('[data-message-id]').count(),{message:'One older page should bring in about 120 rows alongside the recent tail'}).toBeGreaterThanOrEqual(150);
  const wheelOffset=await pane.evaluate((node,id)=>node.querySelector(`[data-message-id="${CSS.escape(id)}"]`).getBoundingClientRect().top-node.getBoundingClientRect().top,duringWheel.anchor.id);
  assert.ok(Math.abs(wheelOffset-duringWheel.anchor.offset)<=2,'Keep the visible message in place when wheel paging commits');
  const afterUp=await pane.evaluate(node=>node.scrollHeight);
  // A page of rows nobody had seen replaces their assumed heights with the real ones: the range moves a little, once.
  assert.ok(Math.abs(afterUp-beforeUp.height)<beforeUp.height*.15,`Paging upward through unseen rows should about preserve the scrollbar range (${beforeUp.height} → ${afterUp})`);
  await latest.click();
  // At the 360-message limit a compact window can show its final row
  // even within the upward prefetch zone. There is nothing safe to drop.
  const earlier=pane.getByRole('button',{name:'Show earlier messages'});
  const frames=()=>pane.evaluate(async()=>{for(let i=0;i<12;i++)await new Promise(requestAnimationFrame);});
  // The button stands above the mounted rows: whoever presses it is reading there.
  for(let step=0;step<6&&await pane.locator('[data-message-id]').count()<360;step++){
   await pane.evaluate(node=>{node.scrollTop=window.__space(node).before+40;node.dispatchEvent(new Event('scroll'));});
   await earlier.evaluate(button=>button.click());
   await frames();
  }
  await expect(pane.locator('[data-message-id]')).toHaveCount(360);
  // Then every row at once on screen: they are measured again as they now stand.
  const tiny=await page.addStyleTag({content:'.messages-content{display:block!important}.messages-content::after{content:"";display:block;height:400px}.messages-content [data-message-id]{display:block!important;height:.25px!important;min-height:0!important;margin:0!important;padding:0!important;border:0!important;overflow:hidden!important}'});
  await frames();
  const firstId=()=>pane.locator('[data-message-id]').first().getAttribute('data-message-id');
  const beforeNoop=await firstId();
  await pane.evaluate(node=>{
   const mounted=window.__space(node).before;
   node.scrollTop=mounted+20;
   node.dispatchEvent(new Event('scroll'));
   const rows=node.querySelectorAll('[data-message-id]');
   if(rows.length!==360||rows[359].getBoundingClientRect().top>=node.getBoundingClientRect().bottom||node.scrollTop<mounted+2)throw Error('Invalid compact-window fixture: '+[rows.length,node.scrollTop,rows[rows.length-1].getBoundingClientRect().top,node.clientHeight]);
   node.dispatchEvent(new WheelEvent('wheel',{deltaY:-1,bubbles:true}));
   node.scrollTop-=1;
   node.dispatchEvent(new Event('scroll'));
  });
  assert.equal(await firstId(),beforeNoop,'The wheel prefetch must leave the compact window in place');
  await earlier.evaluate(button=>button.click());
  await expect.poll(firstId,{message:'A no-op wheel prefetch must leave Show earlier usable'}).not.toBe(beforeNoop);
  await tiny.evaluate(node=>node.remove());
  await latest.click();
  const compact=await page.addStyleTag({content:'.messages-content .message:not(:last-of-type){display:none}'});
  channel.push({type:'operation_accepted',text:'Latest prompt after compact activity'});
  channel.push({type:'message_delta',text:'FINAL_VISIBLE_LINE'});
  await expect(pane).toContainText('FINAL_VISIBLE_LINE');
  await pane.evaluate(async()=>{for(let i=0;i<10;i++)await new Promise(requestAnimationFrame);});
  await expect(pane).toContainText('FINAL_VISIBLE_LINE');
  await expect(latest).toBeHidden();
  await compact.evaluate(node=>node.remove());
  await expect.poll(gap).toBeLessThan(3);
  await pane.evaluate(node=>{node.scrollTop=node.scrollHeight-node.clientHeight-250;node.dispatchEvent(new Event('scroll'));});
  await expect(latest).toBeVisible();
  channel.push({type:'operation_accepted',text:'Follow a compact window'});
  channel.push({type:'message_delta',text:'KEYBOARD_TAIL'});
  await expect(pane.getByRole('button',{name:'Show later messages'})).toBeVisible();
  const folded=await page.addStyleTag({content:'.messages-content .message{display:none}'});
  // The end of the mounted rows, with later turns still beyond them.
  await pane.evaluate(node=>{node.scrollTop=node.scrollHeight-node.clientHeight-window.__space(node).after;node.dispatchEvent(new Event('scroll'));});
  await expect.poll(below).toBeLessThan(2);
  await pane.focus();await page.keyboard.press('PageDown');
  await expect(pane).toContainText('KEYBOARD_TAIL');
  await page.keyboard.press('PageDown');
  await expect(latest).toBeHidden();
  await folded.evaluate(node=>node.remove());
  await expect(pane).toContainText('KEYBOARD_TAIL');
  await expect.poll(gap).toBeLessThan(3);
  // At the top of a history window, its paging button can be the first visible
  // element. The first actual message should stay on screen as older rows mount.
  const heldRow=await pane.evaluate(node=>{
   node.dispatchEvent(new PointerEvent('pointerdown',{button:0,pointerType:'mouse',bubbles:true}));
   node.scrollTop=window.__space(node).before;
   const row=[...node.querySelectorAll('[data-message-id]')].find(item=>item.getBoundingClientRect().height>0);
   const held={id:row.dataset.messageId,offset:row.getBoundingClientRect().top-node.getBoundingClientRect().top};
   node.dispatchEvent(new Event('scroll'));
   return held;
  });
  const duringDrag=await pane.evaluate(async node=>{
   await new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve)));
   return [...node.querySelectorAll('[data-message-id]')].find(row=>row.getBoundingClientRect().height>0)?.dataset.messageId;
  });
  assert.equal(duringDrag,heldRow.id,'Keep the native scrollbar range steady while the pointer is held');
  await pane.evaluate(node=>node.dispatchEvent(new PointerEvent('pointerup',{button:0,pointerType:'mouse',bubbles:true})));
  await expect.poll(()=>pane.evaluate((node,held)=>{
   const row=node.querySelector('[data-message-id="'+CSS.escape(held.id)+'"]');
   const first=[...node.querySelectorAll('[data-message-id]')].find(item=>item.getBoundingClientRect().height>0);
   return row&&first!==row ? Math.abs(row.getBoundingClientRect().top-node.getBoundingClientRect().top-held.offset) : Infinity;
  },heldRow),{message:'Paging older history keeps the first visible message on screen'}).toBeLessThanOrEqual(1);
  await latest.click();
  // Cold reopen in the real panel: exceed the inactive reader budget
  // with journal diagnostics, then read a row outside the six-turn tail.
  for(let i=0;i<26;i++)channel.push({type:'diagnostic',text:'x'.repeat(1<<20)});
  for(let i=0;i<24;i++){
   channel.push({type:'operation_accepted',text:'Cold prompt '+i});
   channel.push({type:'message_delta',text:'Cold answer '+i+' '+('visible lines '.repeat(200))});
  }
  await expect(pane).toContainText('Cold answer 23');
  const row=n=>pane.locator('[data-message-id]').filter({hasText:'Cold answer '+n+' '});
  const offset=locator=>locator.evaluate(el=>el.getBoundingClientRect().top-el.closest('.messages').getBoundingClientRect().top);
  const align=async locator=>{
   await locator.evaluate(el=>{
    const scroller=el.closest('.messages');
    scroller.scrollTop+=el.getBoundingClientRect().top-scroller.getBoundingClientRect().top+8;
    scroller.dispatchEvent(new Event('scroll'));
   });
   await expect.poll(async()=>Math.abs((await offset(locator))+8)).toBeLessThanOrEqual(1);
   return offset(locator);
  };
  for(const override of [false,true]){
   let expectedOffset=await align(row(12));
   await expect(latest).toBeVisible();
   await page.locator('.workspace-row').filter({hasText:'Beta release'}).locator('button').first().click();
   await expect(row(12)).toHaveCount(0);
   let release,requested=false;
   const gate=new Promise(resolve=>{release=resolve;});
   const hold=async route=>{
    if(BigInt(route.request().postDataJSON().fromCursor||0)>0n){requested=true;await gate;}
    await route.continue();
   };
   await page.route('**/ReadSessionTail',hold);
   try{
    await page.locator('.workspace-row').filter({hasText:'Alpha feature'}).locator('button').first().click();
    await expect.poll(()=>requested).toBe(true);
    await expect(pane).toContainText('Cold answer 23');
    await expect(row(12)).toHaveCount(0);
    if(override)expectedOffset=await align(row(20));
    release();
    await expect(row(12)).toHaveCount(1,{timeout:30000});
    await expect.poll(async()=>Math.abs((await offset(row(override?20:12)))-expectedOffset)).toBeLessThanOrEqual(1);
    await expect(latest).toBeVisible();
   }finally{release();await page.unroute('**/ReadSessionTail',hold);}
  }
  await reviewShot(page, {path:`/tmp/lazybox-chat-scroll-${name}.png`});
  // In a maximized chat there is no visible sidebar, so arrows still scroll.
  await page.getByRole('button',{name:'Maximize Agent chat',exact:true}).click();
  await expect(page.locator('.panel-collections')).toBeHidden();
  await pane.focus();await page.keyboard.press('End');
  await expect.poll(gap).toBeLessThan(3);await expect(latest).toBeHidden();
  await pane.focus();await expect(pane).toBeFocused();
  await page.keyboard.press('ArrowUp');await page.keyboard.press('ArrowUp');await page.keyboard.press('ArrowUp');await page.keyboard.press('ArrowUp');
  await expect(latest,'ArrowUp stops following').toBeVisible();await settle('ArrowUp');
  // Check delivery directly, independent of native scroll animation. Away from the
  // edge, the browser must receive ArrowDown for native scrolling.
  await page.keyboard.press('PageUp');await expect.poll(gap).toBeGreaterThan(40);
  const nativeDown=await pane.evaluate(node=>node.dispatchEvent(new KeyboardEvent('keydown',{key:'ArrowDown',bubbles:true,cancelable:true})));
  assert.ok(nativeDown,'A hidden sidebar must yield ArrowDown to the transcript');
  await expect(pane).toContainText('Cold answer 23');
  await drainPageErrors(errors);assert.deepEqual(errors,[]);
  console.log(`PASS ${name}: true bottom after late header, resize and Mermaid; reading held mid-stream against wheel, PageUp, Home, ArrowUp and a scrollbar drag; Latest pill, End, wheel to bottom and send resume following; layout shifts above the viewport keep the reading position.`);
 }finally{streaming?.();await browser?.close();await server.close();await fixture.close();}
}
for(const [name,engine] of Object.entries(engines))await run(name,engine);
