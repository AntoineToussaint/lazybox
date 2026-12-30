import {useCallback,useLayoutEffect,useMemo,useRef,useState,type UIEvent} from 'react';
import {EARLIER_MESSAGES,INITIAL_MESSAGES,type ConversationReader} from './transcript-cache';
import {holdRangePlan,refineHeightFit,settleableDebt} from './chat-scroll-model';
/** How close to the bottom a reader scrolling down picks up following again. */
const FOLLOW_THRESHOLD=48;
/** Text beyond this adds nothing to a message's assumed height. */
const TEXT_CAP=20000;
/** Rows mounted when the reader lands in unmounted history (a scrollbar drag): how many, and how many of them above the landing point. */
const LANDING_MESSAGES=EARLIER_MESSAGES,LANDING_ABOVE=20;
/** Measured messages below which every new one refines the assumed heights; beyond it, a quarter more does. */
const FIT_SAMPLE=INITIAL_MESSAGES;

// Native scrollbar drags do not always deliver pointer events to the pane.
const EDGE_SETTLE_MS=150;
const HISTORY_PAGE=120;
/** Rows mounted per step while a wheel gesture runs: few enough to mount within a frame or two. The scroll range covers
 * unmounted history, so mounting rows moves nothing; the larger page follows once the gesture settles. */
const WHEEL_PAGE=30;
const HISTORY_WINDOW=360;

/** The reader's own scrolling: which way, until when a scroll is theirs, and
 * whether it aims at the bottom (measured when they asked, as a reply streaming
 * in can grow the content before the scroll lands). */
type Intent={direction:'up'|'down'|'any';until:number;bottom?:boolean;touch?:boolean};
const UP_KEYS=new Set(['PageUp','ArrowUp','Home']),DOWN_KEYS=new Set(['PageDown','ArrowDown','End',' ']);

/** A scroller between the event target and the pane that takes this scroll itself (a code block, a console). */
function innerScroller(target:EventTarget|null,pane:HTMLElement,up:boolean){
 for(let node=target instanceof Element?target:null;node&&node!==pane;node=node.parentElement){
  if(node.scrollHeight<=node.clientHeight+1)continue;
  const style=getComputedStyle(node);if(!/auto|scroll|overlay/.test(style.overflowY))continue;
  if(style.overscrollBehaviorY!=='auto'||(up?node.scrollTop>0:node.scrollTop+node.clientHeight<node.scrollHeight-1))return true;
 }
 return false;
}
const editable=(target:EventTarget|null)=>target instanceof HTMLElement&&(target.isContentEditable||/^(INPUT|TEXTAREA|SELECT)$/.test(target.tagName));

/** Follow the rendered content, including asynchronous diagrams and viewport changes.
 * Earlier history is mounted as the reader nears the top, keeping what they look at in place.
 *
 * Only a window of the conversation is mounted, but the pane scrolls over all
 * of it: a spacer on each side stands for the messages that are not mounted,
 * at their measured height, or before they were ever shown at the height the
 * measured ones suggest for a text of their length. The scrollbar therefore describes the conversation,
 * not the window, and exchanging rows for a spacer of their height moves
 * nothing.
 *
 *
 * The reader's scrolling always wins: a wheel, key, touch or pointer (the
 * scrollbar, a selection) that moves the pane up stops following at once, even
 * while a reply streams in, and only moving back to the bottom (or Jump to
 * latest, or sending) resumes it. Scrolls the reader did not make, such as the
 * browser clamping after a resize or our own pinning, never change it. */
export function useChatScroll(reader:ConversationReader,messages:readonly {id:string;text?:string}[],pendingCount:number|undefined,shown:boolean){
 const paneRef=useRef<HTMLDivElement>(null),contentRef=useRef<HTMLDivElement>(null);
 const beforeRef=useRef<HTMLDivElement>(null),afterRef=useRef<HTMLDivElement>(null);
 const waitingForAnchor=useRef(false);
 const following=useRef(reader.view.following);
 const [followingLatest,setFollowingLatest]=useState(reader.view.following);
 const [visibleMessages,setVisibleMessages]=useState(reader.view.visibleMessages);
 // A detached reader keeps a window ending at a particular message. New
 // activity and the completion of older history cannot shift that window.
 const [endId,setEndId]=useState(reader.view.endId);
 const end=useMemo(()=>{
  if(!endId)return messages.length;
  const index=messages.findIndex(message=>message.id===endId);
  return index<0?messages.length:index+1;
 },[endId,messages]);
 const range=useRef({messages,end,visibleMessages});range.current={messages,end,visibleMessages};
 const moreBelow=end<messages.length;
 const limit=HISTORY_WINDOW;
 const pinAfterTrim=useRef(false);
 const prependHeight=useRef<number|undefined>(undefined);
 const dimensions=useRef({height:0,width:0,content:0});
 const hidden=useRef(0);hidden.current=Math.max(0,end-visibleMessages);
 // The spacers change with the window and the conversation, never with a
 // measurement alone: a reply streaming in must not resize history it is not part of.
 const [geometry,setGeometry]=useState(0);
 /** A message's height: as measured, or as the measured ones suggest for its text. */
 const assumed=(message:{id:string;text?:string})=>reader.view.heights.get(message.id)
  ??reader.view.fit.base+reader.view.fit.perChar*Math.min(message.text?.length||0,TEXT_CAP);
 const [before,after]=useMemo(()=>{
  let before=0,after=0;
  for(let i=Math.max(0,end-visibleMessages)-1;i>=0;i--)before+=assumed(messages[i]);
  for(let i=end;i<messages.length;i++)after+=assumed(messages[i]);
  return [Math.round(before),Math.round(after)];
 },[reader,messages,end,visibleMessages,geometry]);
 // What the last commit left above the mounted rows, and which rows those were.
 const spaced=useRef({before:0,first:'',last:''});
 // The same rows under a shorter spacer (the fit was refined) move up with it, and the layout effect moves
 // the pane up as far. Until it has, the range would end that much sooner, and the browser would clamp a
 // reader nearer its end than that to the new end: the clamp and the correction would both move what they
 // read. So the space the spacer gives up stays below for this commit, and goes once the pane has moved.
 const landing=useRef<{id:string;inside:number;range:number}|undefined>(undefined);
 const sameRows=messages[Math.max(0,end-visibleMessages)]?.id===spaced.current.first&&messages[end-1]?.id===spaced.current.last;
 const slack=shown&&sameRows&&!landing.current&&!pinAfterTrim.current&&prependHeight.current===undefined&&!following.current&&!waitingForAnchor.current
  ?Math.max(0,spaced.current.before-before):0;
 const [,settle]=useState(0);
 /** The rendered spacers: the pane's scroll range minus them is the mounted rows. */
 const space=()=>({before:beforeRef.current?.offsetHeight||0,after:afterRef.current?.offsetHeight||0});
 /** Fit height to text length over the measured messages (weighted least squares), once enough more were measured. */
 const settleFit=(force=false)=>{
  const view=reader.view,size=view.heights.size;
  if(!force&&size<view.fit.sample*1.25)return;
  let n=0,sx=0,sy=0,sxx=0,sxy=0;
  for(const message of range.current.messages){
   const y=view.heights.get(message.id);if(y===undefined)continue;
   const x=Math.min(message.text?.length||0,TEXT_CAP);
   // Limit the leverage of long, heavily wrapped replies. A single stream
   // must not determine the estimated height of hundreds of short turns.
   const weight=1/Math.max(1,x/1024)**2;
   n+=weight;sx+=weight*x;sy+=weight*y;sxx+=weight*x*x;sxy+=weight*x*y;
  }
  if(!n)return;
  const spread=n*sxx-sx*sx;
  let perChar=spread>Number.EPSILON*n*sxx*16?Math.max(0,(n*sxy-sx*sy)/spread):0,base=(sy-perChar*sx)/n;
  // Heights do not go below nothing: without a base, text length alone carries them.
  if(base<0){base=0;perChar=sxx>0?sxy/sxx:0;}
  view.fit=refineHeightFit(view.fit,{base,perChar,sample:size},force);setGeometry(value=>value+1);
 };
 /** Record the height of every mounted message. One without a row of its own (folded activity) takes none. */
 const measureRows=(pane:HTMLDivElement)=>{
  const content=contentRef.current,view=reader.view;if(!content||!pane.clientWidth)return;
  // Text wraps differently at another width: nothing measured before applies.
  const rewrapped=view.heightsWidth!==pane.clientWidth;
  if(rewrapped){view.heights.clear();view.heightsWidth=pane.clientWidth;}
  const {messages,end,visibleMessages}=range.current;
  const tops:{id:string;top:number;bottom:number}[]=[],seen=new Set<string>();
  for(const row of content.querySelectorAll<HTMLElement>('[data-message-id]')){
   const id=row.dataset.messageId||'';if(seen.has(id))continue;
   const box=row.getBoundingClientRect();seen.add(id);tops.push({id,top:box.top,bottom:box.bottom});
  }
  for(let i=Math.max(0,end-visibleMessages);i<end;i++)if(!seen.has(messages[i].id))view.heights.set(messages[i].id,0);
  // From one row's top to the next: margins, day lines and unnamed rows between them are counted once.
  tops.forEach((row,i)=>view.heights.set(row.id,Math.max(0,(tops[i+1]?.top??row.bottom)-row.top)));
  // The first rows of a conversation that is still loading say little about the rest.
  settleFit(rewrapped||(view.fit.sample<FIT_SAMPLE&&view.heights.size>view.fit.sample));
 };
 const measure=(pane:HTMLDivElement)=>{dimensions.current={height:pane.clientHeight,width:pane.clientWidth,content:pane.scrollHeight};};
 const resized=(pane:HTMLDivElement)=>dimensions.current.height!==pane.clientHeight||dimensions.current.width!==pane.clientWidth;
 // Where the pane was last left, by the reader or by us: a scroll event's
 // movement is measured from it, so our own scrolling never reads as theirs.
 const lastTop=useRef(0);
 const place=(pane:HTMLDivElement,top:number)=>{pane.scrollTop=top;lastTop.current=pane.scrollTop;};
 const intent=useRef<Intent|undefined>(undefined),pressed=useRef<'pointer'|'touch'|undefined>(undefined);
 const queueEdge=useRef<()=>void>(()=>{});
 const wheelDirection=useRef<'up'|'down'|undefined>(undefined);
 // A wheel gesture that mounted rows on its way: its end brings the rest of the page that way.
 const wheelPaged=useRef<'up'|'down'|undefined>(undefined);
 const readerScrolling=()=>!!pressed.current||(!!intent.current&&performance.now()<intent.current.until);
 // Wheel, key and touch gestures can page ahead. A scrollbar drag cannot:
 // the browser maps the thumb to the content height it had at the start.
 // Some engines never send pointer events for a native scrollbar; an
 // unclassified scroll should therefore keep its range until the edge.
 const canPageAhead=(direction:'up'|'down')=>pressed.current==='touch'||(!pressed.current&&readerScrolling()&&
  (intent.current?.direction===direction||!!intent.current?.touch));
 // WebKit has no scroll anchoring (and Chromium's is off on the pane). While
 // the reader is not following, the element at the top of the viewport keeps
 // its place when content above it changes height, such as an image or a
 // diagram rendering in an earlier message, or a tool group folding.
 const anchor=useRef<{node:Element;offset:number}|undefined>(undefined);
 // What the spacer above the rows holds beyond the history it stands for. While the reader scrolls, a
 // correction goes there rather than into the offset: any scroll the page makes ends the one in flight
 // in WebKit (Linux animates each wheel step; on macOS, a trackpad fling), and the reader loses that
 // much. It goes back into the offset once their scrolling has settled (settleDebt).
 const debt=useRef(0);
 /** The pane says while it holds one it will still settle (data-scroll-settling): what it shows is final once that goes.
  * A remainder kept at the top of the range (settleDebt) shows nothing that will move, so it does not say so. */
 const owe=(value:number,settling=value!==0)=>{debt.current=value;paneRef.current?.toggleAttribute('data-scroll-settling',settling);};
 const gesturing=()=>!!wheelDirection.current||pressed.current==='touch'||(!pressed.current&&readerScrolling());
 const setBefore=(height:number)=>{if(beforeRef.current)beforeRef.current.style.height=`${height}px`;};
 /** Move what is on screen up by `shift`, as scrolling down by it would. */
 const correct=(pane:HTMLDivElement,shift:number)=>{
  if(Math.abs(shift)<1)return;
  const held=beforeRef.current?.offsetHeight;
  if(held!==undefined&&held-shift>=0&&gesturing()){owe(debt.current-shift);setBefore(held-shift);queueEdge.current();return;}
  place(pane,pane.scrollTop+shift);
 };
 /** The spacer back to the history it stands for, and the offset by as much: nothing on screen moves. */
 const settleDebt=(pane:HTMLDivElement)=>{
  const owed=debt.current,held=beforeRef.current?.offsetHeight;
  if(!owed||held===undefined){owe(0);return;}
  // The offset cannot go above the top of the range. A reader there (Home, or a fling to the top) would see
  // the browser clamp the move while the spacer still shrinks by all of it: the text jumps up by the rest.
  // So only what the offset can give goes now; the rest stays in the spacer, final as shown, until the
  // reader has scrolled far enough down for it to go unseen (onScroll asks again).
  const now=settleableDebt(owed,pane.scrollTop);
  owe(owed-now,false);if(!now)return;
  // The range never ends above the reader: up before it shrinks, down after it grows.
  if(now>0){place(pane,pane.scrollTop-now);setBefore(held-now);}
  else{setBefore(held-now);place(pane,pane.scrollTop-now);}
  measure(pane);
 };
 // A held thumb maps its track to the scroll range it had when pressed. Rows exchanged under it (a landing)
 // replace assumed heights with real ones, and the range would change by the difference: the thumb resizes
 // and the content under the pointer moves. While the pointer is held, the spacer below the rows takes up
 // that difference (rangeHold); it goes once the pointer has let go, only as far as it can without the
 // range ending above the reader (releaseRange), the rest when the reader leaves room.
 const rangeHold=useRef(0),afterNow=useRef(0);
 const setAfter=(height:number)=>{if(afterRef.current)afterRef.current.style.height=`${height}px`;};
 const holdRange=(pane:HTMLDivElement,range:number)=>{
  const spacer=afterRef.current?.offsetHeight;if(spacer===undefined)return;
  const above=beforeRef.current?.offsetHeight??0,plan=holdRangePlan(range,pane.scrollHeight,spacer,above);
  if(plan.below!==spacer){rangeHold.current+=plan.below-spacer;setAfter(plan.below);}
  // Rows taller than assumed, and no spacer left below them (the end of the range): the spacer above
  // gives the rest, and the offset moves up by as much, so nothing on screen moves. It is a correction
  // kept in the spacer (debt, negative: short of its history), settled once the pointer has let go.
  if(plan.above){owe(debt.current-plan.above);setBefore(above-plan.above);place(pane,pane.scrollTop-plan.above);}
  measure(pane);
 };
 const releaseRange=(pane:HTMLDivElement)=>{
  const held=rangeHold.current;if(!held)return;
  const give=settleableDebt(held,pane.scrollHeight-pane.clientHeight-pane.scrollTop);
  rangeHold.current=held-give;setAfter(afterNow.current+rangeHold.current);measure(pane);
 };
 const capture=(pane:HTMLDivElement)=>{
  if(waitingForAnchor.current)return;
  anchor.current=undefined;
  const rect=pane.getBoundingClientRect(),top=rect.top;
  const hit=pane.ownerDocument.elementFromPoint(rect.left+pane.clientWidth/2,top+1);
  const row=hit?.closest<HTMLElement>('[data-message-id]');
  if(hit&&row&&contentRef.current?.contains(row)){
   reader.view.anchorId=row.dataset.messageId||'';
   reader.view.anchorOffset=row.getBoundingClientRect().top-top;
   anchor.current={node:hit,offset:hit.getBoundingClientRect().top-top};
   return;
  }
  // Padding, gaps and paging controls can occupy the top edge. A paging
  // control stays put when history is prepended, while the messages move.
  for(const message of contentRef.current?.querySelectorAll<HTMLElement>('[data-message-id]')??[]){
   const box=message.getBoundingClientRect();
   if(box.height>0&&box.bottom>top&&box.top<rect.bottom){
    reader.view.anchorId=message.dataset.messageId||'';
    reader.view.anchorOffset=box.top-top;
    anchor.current={node:message,offset:box.top-top};
    return;
   }
  }
  reader.view.anchorId='';
 };
 const restore=(pane:HTMLDivElement)=>{
  const held=anchor.current;
  // Replaying a turn or rendering rich text can replace the element the
  // reader was looking at. Its message ID survives the DOM replacement.
  const live=held&&contentRef.current?.contains(held.node);
  const node=live?held.node:reader.view.anchorId&&contentRef.current?.querySelector<HTMLElement>(`[data-message-id="${CSS.escape(reader.view.anchorId)}"]`);
  if(!node)return false;
  const offset=live?held.offset:reader.view.anchorOffset;
  correct(pane,node.getBoundingClientRect().top-pane.getBoundingClientRect().top-offset);
  if(!live)capture(pane);
  return true;
 };
 const pin=(pane:HTMLDivElement)=>{place(pane,pane.scrollHeight);measure(pane);};
 // A held pointer or finger is the reader's: pressed to select, the text under
 // it must not move, or the selection ends a line or more from where they let
 // go. Following waits for the release, then catches up.
 const heldPin=useRef(false);
 const keepUp=(pane:HTMLDivElement)=>{if(pressed.current){heldPin.current=true;measure(pane);}else pin(pane);};
 // A move up and away from the bottom in a pane that kept its size is no
 // layout scroll (those only clamp to the bottom): it is the reader's, perhaps
 // through a scrollbar an engine reports no pointer for.
 // A range that shrank clamps the pane by itself, and rows that then enter
 // below it leave a gap the reader never made.
 const readerMovedUp=(pane:HTMLDivElement)=>!resized(pane)&&pane.scrollHeight>=dimensions.current.content&&pane.scrollTop<lastTop.current-1&&pane.scrollHeight-pane.scrollTop-pane.clientHeight>=FOLLOW_THRESHOLD;
 // New content follows, unless the reader moved up by a scroll whose event has
 // not arrived yet: pinning now would undo it.
 const follow=(pane:HTMLDivElement)=>{
  if(readerMovedUp(pane)){setFollowing(false);capture(pane);measure(pane);}
  else keepUp(pane);
 };
 const setFollowing=useCallback((value:boolean)=>{
  if(following.current!==value){
   if(value){setEndId('');reader.view.anchorId='';}
   else {const {messages,end}=range.current;setEndId(messages[end-1]?.id||'');}
  }
  following.current=value;reader.view.following=value;setFollowingLatest(value);
 },[reader]);
 const loadEarlier=useCallback((pane:HTMLDivElement|null,scrolling=false,page=HISTORY_PAGE)=>{
  if(!hidden.current||prependHeight.current!==undefined)return;
  const {messages,end,visibleMessages}=range.current;
  const count=visibleMessages+page;
  let start=Math.max(0,end-(visibleMessages<limit?Math.min(limit,count):count));
  let nextEnd=Math.min(end,start+limit);
  if(scrolling&&pane&&!following.current&&nextEnd<end){
   // Use the available window before dropping any newer messages. At its
   // limit, move the window only as far as the visible content allows.
   const bottom=pane.getBoundingClientRect().bottom;
   const rows=Array.from(pane.querySelectorAll<HTMLElement>('[data-message-id]'));
   const last=rows.reverse().find(row=>row.getBoundingClientRect().height>0&&row.getBoundingClientRect().top<bottom);
   const index=last?messages.findIndex(message=>message.id===last.dataset.messageId):-1;
   nextEnd=Math.min(end,Math.max(nextEnd,index+1));
   start=nextEnd-limit;
  }
  // An unchanged window has no layout commit to clear the pending height.
  if(nextEnd===end&&nextEnd-start===visibleMessages)return;
  prependHeight.current=pane?.scrollHeight;
  if(pane)capture(pane);
  settleFit();
  // A short tail may auto-fill the viewport while still following live output.
  if(nextEnd<messages.length)setFollowing(false);
  setEndId(following.current?'':messages[nextEnd-1]?.id||'');setVisibleMessages(nextEnd-start);
 },[reader,setFollowing]);
 // Within a screen of the top, the next step of history is mounted before the reader reaches it.
 const nearTop=(pane:HTMLDivElement)=>{
  if(!hidden.current)return false;
  const {before,after}=space();
  return following.current
   ? pane.scrollHeight-before-after<=pane.clientHeight+1&&range.current.visibleMessages<limit
   : canPageAhead('up')&&pane.scrollTop-before<Math.max(400,pane.clientHeight);
 };
 const loadLater=useCallback((scrolling:boolean,page=HISTORY_PAGE)=>{
  const pane=paneRef.current;
  const {messages,end,visibleMessages}=range.current;
  if(!pane||end>=messages.length||prependHeight.current!==undefined)return false;
  const start=Math.max(0,end-visibleMessages);
  let nextEnd=Math.min(messages.length,end+page);
  if(scrolling&&nextEnd-start>limit){
   const paneTop=pane.getBoundingClientRect().top;
   const first=Array.from(pane.querySelectorAll<HTMLElement>('[data-message-id]')).find(row=>row.getBoundingClientRect().height>0&&row.getBoundingClientRect().bottom>paneTop);
   const index=first?messages.findIndex(message=>message.id===first.dataset.messageId):-1;
   if(index>=start)nextEnd=Math.min(nextEnd,Math.max(end,index+limit));
  }
  if(nextEnd===end)return false;
  capture(pane);prependHeight.current=pane.scrollHeight;
  settleFit();
  setVisibleMessages(Math.min(limit,nextEnd-start));
  setEndId(messages[nextEnd-1].id);
  return true;
 },[reader]);
 // The scrollbar reaches any part of the conversation, mounted or not. A
 // reader who lands in a spacer gets the rows that belong there (landing).
 const outsideRows=(above:number,below:number,height:number)=>above < -height||below < -height;
 const land=(pane:HTMLDivElement)=>{
  const {messages,end,visibleMessages}=range.current,top=pane.scrollTop;
  if(!messages.length||prependHeight.current!==undefined||landing.current)return false;
  // Where the reader is in the history the spacers stand for, not counting what the spacer holds for a gesture.
  if(debt.current){setBefore((beforeRef.current?.offsetHeight??0)-debt.current);owe(0);}
  // The very end of the range is the latest reply.
  if(pane.scrollHeight-top-pane.clientHeight<=1){jumpRef.current();return true;}
  // The message under the top edge, and how far into it the reader is (a share
  // of its height: an assumed height can differ from the one it mounts with).
  let index=0,inside=0;
  for(let sum=0;;index++){
   const height=assumed(messages[index]);
   if(sum+height>top||index===messages.length-1){inside=height>0?Math.min(1,Math.max(0,(top-sum)/height)):0;break;}
   sum+=height;
  }
  const nextEnd=Math.min(messages.length,Math.max(0,index-LANDING_ABOVE)+LANDING_MESSAGES),start=Math.max(0,nextEnd-LANDING_MESSAGES);
  if(nextEnd===end&&nextEnd-start===visibleMessages)return false;
  landing.current={id:messages[index].id,inside,range:pane.scrollHeight};anchor.current=undefined;reader.view.anchorId='';
  setFollowing(false);setEndId(messages[nextEnd-1].id);setVisibleMessages(nextEnd-start);
  measure(pane);reader.view.scrollTop=top;
  return true;
 };
 useLayoutEffect(()=>{
  if(!shown)return;
  following.current=reader.view.following;setFollowingLatest(reader.view.following);setVisibleMessages(reader.view.visibleMessages);setEndId(reader.view.endId);
  const pane=paneRef.current,content=contentRef.current;if(!pane||!content)return;
  waitingForAnchor.current=!!reader.view.anchorId&&!reader.view.following&&reader.snapshot.loading;
  place(pane,reader.view.following?pane.scrollHeight:reader.view.scrollTop);measure(pane);
  if(!reader.view.following){
   const row=reader.view.anchorId&&content.querySelector<HTMLElement>(`[data-message-id="${CSS.escape(reader.view.anchorId)}"]`);
   if(row)place(pane,pane.scrollTop+row.getBoundingClientRect().top-pane.getBoundingClientRect().top-reader.view.anchorOffset);
   capture(pane);
  }
  const resize=new ResizeObserver(()=>{
   // A compositor scroll can land before its scroll event. Keep the new
   // reading position when a streamed delta resizes the content in between.
   if(following.current)follow(pane);
   else{
    if(readerScrolling() && Math.abs(pane.scrollTop-lastTop.current)>=1)capture(pane);
    else restore(pane);
    measure(pane);
   }
   measureRows(pane);
  });
  resize.observe(pane);resize.observe(content);
  // The scrollbar and the browser's wheel momentum both use the current
  // scroll range. Wait for the gesture to settle before exchanging rows.
  let edgeTimer:ReturnType<typeof setTimeout>|undefined,edgeFrame=0;
  const cancelEdge=()=>{clearTimeout(edgeTimer);cancelAnimationFrame(edgeFrame);};
  const settleEdge=()=>{
    const direction=wheelDirection.current,paged=wheelPaged.current;
    wheelDirection.current=undefined;wheelPaged.current=undefined;
    if(direction)intent.current=undefined;
    // Nothing has scrolled for a moment: a correction kept in the spacer can go into the offset.
    // Still scrolling (a key's or a finger's momentum): it is tried again, never left behind.
    if(!pressed.current&&!gesturing()){settleDebt(pane);releaseRange(pane);}
    else if(debt.current||rangeHold.current)queueEdge.current();
    if(pressed.current||following.current)return;
    // The edges are those of the mounted rows: the spacers stand for the history beyond them.
    const {before,after}=space(),above=pane.scrollTop-before,below=pane.scrollHeight-pane.scrollTop-pane.clientHeight-after;
    // The thumb may already be in a spacer before its scroll event arrives.
    // Land there directly. Paging would anchor the previous window instead.
    if(outsideRows(above,below,pane.clientHeight)&&land(pane))return;
    const edge=direction?Math.max(400,pane.clientHeight*(direction==='down'?2:1)):1;
    if(direction!=='down'&&(above<=edge||paged==='up')&&hidden.current)loadEarlier(pane,direction==='up');
    else if(direction!=='up'&&(below<=edge||paged==='down'))loadLater(true);
  };
  queueEdge.current=()=>{
   cancelEdge();
   edgeTimer=setTimeout(()=>{
    // A long frame can exhaust the timeout while wheel input is still
    // arriving every frame. Give pending input one full frame to renew
    // the gesture before committing a full history page.
    if(!wheelDirection.current){settleEdge();return;}
    edgeFrame=requestAnimationFrame(()=>{edgeFrame=requestAnimationFrame(settleEdge);});
   },EDGE_SETTLE_MS);
  };
  // The reader's intent arrives before the scroll it causes. Stopping on it
  // means a delta rendered in between cannot pin the pane back down.
  const intend=(direction:Intent['direction'],ms:number,distance=0)=>{
   waitingForAnchor.current=false;
   intent.current={direction,until:performance.now()+ms,bottom:direction==='down'&&pane.scrollTop+distance>=pane.scrollHeight-pane.clientHeight-FOLLOW_THRESHOLD};
   if(direction==='up'&&following.current&&pane.scrollTop>0){setFollowing(false);capture(pane);}
  };
  // A compact history window can end without any room left to scroll.
  // In that case the user's input is the only signal: no scroll event fires.
  const resumeAtEdge=()=>{
   const {before,after}=space();
   if(pane.scrollHeight-pane.clientHeight-pane.scrollTop-after>1)return false;
   if(range.current.end>=range.current.messages.length){
    if(!following.current)setFollowing(true);
    return false;
   }
   // A completely folded transcript has no visible row to anchor or scroll.
   if(pane.scrollHeight-before-after<=pane.clientHeight+1&&!Array.from(pane.querySelectorAll<HTMLElement>('[data-message-id]')).some(row=>row.offsetHeight>0)){
    jumpRef.current();return true;
   }
   return loadLater(true);
  };
  const wheel=(event:WheelEvent)=>{
   if(!event.deltaY||event.ctrlKey||innerScroller(event.target,pane,event.deltaY<0))return;
   const direction=event.deltaY<0?'up':'down';
   if(direction==='down'&&range.current.end>=range.current.messages.length)resumeAtEdge();
   intend(direction,300,event.deltaY*(event.deltaMode===1?16:event.deltaMode===2?pane.clientHeight:1));
   wheelDirection.current=direction;
   queueEdge.current();
  };
  // On the window, after the app's own handlers: a key one of them used is not a scroll.
  const key=(event:KeyboardEvent)=>{
   if(event.defaultPrevented||event.altKey||event.ctrlKey||event.metaKey||!pane.contains(event.target as Node)||editable(event.target))return;
   // End is an explicit request to follow the latest output. Do not wait
   // for native smooth scrolling: streaming can move its target meanwhile.
   if(event.key==='End'&&!innerScroller(event.target,pane,false)){
    event.preventDefault();jumpRef.current();return;
   }
   const up=UP_KEYS.has(event.key)||(event.key===' '&&event.shiftKey);
   if(!(up||DOWN_KEYS.has(event.key))||innerScroller(event.target,pane,up))return;
   if(event.key===' '&&(event.target as Element)?.closest?.('button, a[href], summary, [role="button"]'))return;
   wheelDirection.current=undefined;
   if(!up&&resumeAtEdge()){event.preventDefault();return;}
   intend(up?'up':'down',800,event.key==='ArrowDown'?40:pane.clientHeight*.85);
  };
  // A held pointer or finger (the scrollbar, a selection, a swipe) makes every
  // scroll the reader's, and so does the momentum after it. Touch is followed
  // by its own events: the browser cancels the pointer once a finger pans.
  const press=(event:PointerEvent)=>{if(event.pointerType!=='touch'&&event.button===0){waitingForAnchor.current=false;pressed.current='pointer';intent.current=undefined;wheelDirection.current=undefined;}};
  const touch=()=>{waitingForAnchor.current=false;pressed.current='touch';wheelDirection.current=undefined;};
  const release=(ms:number)=>{if(!pressed.current)return;intent.current={direction:'any',until:performance.now()+ms,touch:pressed.current==='touch'};pressed.current=undefined;if(heldPin.current){heldPin.current=false;if(following.current)pin(pane);}queueEdge.current();};
  const releasePointer=(event:PointerEvent)=>{if(event.pointerType!=='touch')release(150);},releaseTouch=()=>release(1500);
  // A scrollbar drag may end without a pointerup reaching the page.
  const hover=(event:PointerEvent)=>{if(event.pointerType!=='touch'&&!event.buttons)release(150);};
  pane.addEventListener('wheel',wheel,{passive:true});pane.addEventListener('pointerdown',press);pane.addEventListener('touchstart',touch,{passive:true});
  window.addEventListener('keydown',key);window.addEventListener('pointerup',releasePointer);window.addEventListener('pointercancel',releasePointer);window.addEventListener('pointermove',hover);
  window.addEventListener('touchend',releaseTouch);window.addEventListener('touchcancel',releaseTouch);
  return()=>{
   cancelEdge();queueEdge.current=()=>{};wheelDirection.current=undefined;intent.current=undefined;
   settleDebt(pane);resize.disconnect();anchor.current=undefined;
   if(!waitingForAnchor.current)reader.view.scrollTop=lastTop.current;
   reader.view.following=following.current;
   pane.removeEventListener('wheel',wheel);pane.removeEventListener('pointerdown',press);pane.removeEventListener('touchstart',touch);
   window.removeEventListener('keydown',key);window.removeEventListener('pointerup',releasePointer);window.removeEventListener('pointercancel',releasePointer);window.removeEventListener('pointermove',hover);
   window.removeEventListener('touchend',releaseTouch);window.removeEventListener('touchcancel',releaseTouch);
  };
 },[reader,setFollowing,loadEarlier,loadLater,shown]);
 useLayoutEffect(()=>{
  const pane=paneRef.current;if(!shown||!pane)return;
  const waited=waitingForAnchor.current;
  if(waitingForAnchor.current){
   const row=reader.view.anchorId&&contentRef.current?.querySelector<HTMLElement>(`[data-message-id="${CSS.escape(reader.view.anchorId)}"]`);
   if(!row&&reader.snapshot.loading)return;
   waitingForAnchor.current=false;
   if(row)place(pane,pane.scrollTop+row.getBoundingClientRect().top-pane.getBoundingClientRect().top-reader.view.anchorOffset);
   else place(pane,reader.view.scrollTop);
   measure(pane);capture(pane);
  }
  const first=messages[Math.max(0,end-visibleMessages)]?.id||'',last=messages[end-1]?.id||'';
  measureRows(pane);
  if(landing.current){
   // Estimated heights put the rows near the reader, not under them: bring
   // the message they aimed at under the top edge, as far into it as they were.
   const aimed=contentRef.current?.querySelector<HTMLElement>(`[data-message-id="${CSS.escape(landing.current.id)}"]`);
   const row=aimed??contentRef.current?.querySelector<HTMLElement>('[data-message-id]'),inside=aimed?landing.current.inside:0,range=landing.current.range;
   landing.current=undefined;prependHeight.current=undefined;
   // Under a held thumb the range stays what it was (rangeHold): first, so placing the row below cannot clamp.
   // Native scrollbars can land in a spacer without dispatching pointerdown.
   // Keep that range stable until scrolling settles, just as for a held thumb.
   if(!following.current&&(pressed.current||!readerScrolling())){
    holdRange(pane,range);
    if(!pressed.current)queueEdge.current();
   }
   if(row&&!following.current){
    const box=row.getBoundingClientRect(),next=row.nextElementSibling?.getBoundingClientRect().top;
    // A message's height runs to the next row's top, as it was measured.
    const shift=box.top+inside*Math.max(box.height,(next??box.bottom)-box.top)-pane.getBoundingClientRect().top;
    if(Math.abs(shift)>=1)place(pane,pane.scrollTop+shift);
   }
   measure(pane);if(!following.current)capture(pane);
  }
  else if(pinAfterTrim.current){pinAfterTrim.current=false;if(following.current)keepUp(pane);}
  else if(prependHeight.current!==undefined){if(following.current)keepUp(pane);else if(!restore(pane))correct(pane,pane.scrollHeight-prependHeight.current);prependHeight.current=undefined;measure(pane);capture(pane);}
  else if(following.current)follow(pane);
  // The same rows under a spacer of another height (the fit was refined, or
  // earlier history arrived): they moved by exactly that much. An anchor could
  // be a frame old while the reader scrolls.
  else if(!waited&&first===spaced.current.first&&last===spaced.current.last){if(before!==spaced.current.before){correct(pane,before-spaced.current.before);measure(pane);}}
  // Other rows without the reader paging: the conversation itself changed
  // (its earlier history arrived). What they read keeps its place.
  else if(!waited){restore(pane);measure(pane);}
  spaced.current={before,first,last};
  // The pane has moved with the spacer: the space it kept below can go (slack).
  if(slack)settle(value=>value+1);
  reader.view.visibleMessages=visibleMessages;reader.view.endId=endId;
  if(reveal.current&&revealNow())return;
  if(nearTop(pane)){
   // Many hidden rows can leave successive pages shorter than the viewport.
   // Let layout and input settle between pages.
   const frame=requestAnimationFrame(()=>{if(!nearTop(pane))return;if(wheelDirection.current)wheelPaged.current='up';loadEarlier(pane,canPageAhead('up'),wheelDirection.current?WHEEL_PAGE:HISTORY_PAGE);});
   return()=>cancelAnimationFrame(frame);
  }
 },[reader,messages,visibleMessages,endId,pendingCount,loadEarlier,shown,before,after]);
 const showLater=()=>loadLater(false);
 const onScroll=(event:UIEvent<HTMLDivElement>)=>{
  if(!shown)return;
  const pane=event.currentTarget,top=pane.scrollTop,moved=top-lastTop.current,movedUp=readerMovedUp(pane);
  if(waitingForAnchor.current){
   // Ignore our own placement and layout clamps. A real move in the
   // preview (including find-in-page or a native scrollbar) supersedes
   // the saved position even while the Runner is unavailable.
   if(Math.abs(moved)<1||resized(pane)||dimensions.current.content!==pane.scrollHeight)return;
   waitingForAnchor.current=false;
  }
  lastTop.current=top;
  const gap=pane.scrollHeight-top-pane.clientHeight,{before,after}=space(),below=gap-after;
  // No mounted row is left on screen: the reader went past them, into a spacer.
  if(outsideRows(top-before,below,pane.clientHeight)&&land(pane))return;
  // The end of the range is the latest reply, whatever is mounted: a thumb
  // dragged there, or a wheel that ran out of range, asks for it. Mounting the
  // next rows instead would leave the reader above them when they are taller than assumed.
  if(moreBelow&&moved>0&&gap<=1){jumpRef.current();return;}
  // The bottom of the mounted rows can still be far from the latest turn.
  if(moreBelow&&moved>0&&canPageAhead('down')&&below<Math.max(400,pane.clientHeight)&&loadLater(true,wheelDirection.current?WHEEL_PAGE:HISTORY_PAGE)){if(wheelDirection.current){wheelPaged.current='down';queueEdge.current();}return;}
  if(readerScrolling()){
   // Up by any amount stops following, even within the threshold; down to near the bottom resumes it.
   // A pane clamped to its new bottom (content folding below), or moved by its
   // own resize, is not the reader moving.
   if(moved<0&&gap>1&&!resized(pane))setFollowing(false);
   // A compositor/anchor correction during an upward gesture is not a
   // request to follow. Only downward intent gets the near-bottom tolerance.
   else if(!moreBelow&&moved>0&&intent.current?.direction!=='up'&&(gap<=1||(intent.current?.direction==='down'&&(gap<FOLLOW_THRESHOLD||intent.current.bottom))))setFollowing(true);
  }else if(following.current){
   if(movedUp)setFollowing(false);
   // Browser layout scrolls are not evidence that the user stopped following.
   else if(resized(pane)||dimensions.current.content!==pane.scrollHeight){pin(pane);return;}
   // A scroll nobody pressed for (find in page) that leaves the bottom.
   else if(gap>=FOLLOW_THRESHOLD)setFollowing(false);
  }else if(!moreBelow&&moved>0&&gap<=1)setFollowing(true);
  measure(pane);reader.view.scrollTop=top;
  if(following.current)anchor.current=undefined;else capture(pane);
  // A remainder kept at the top of the range goes once the reader has moved far enough down (settleDebt).
  if((rangeHold.current||debt.current>0)&&!pane.hasAttribute('data-scroll-settling')&&top>=1)queueEdge.current();
  // During a wheel gesture the rows ahead are mounted a few at a time; the gesture's end brings the page.
  if(wheelDirection.current){if(moved)queueEdge.current();if(nearTop(pane)){wheelPaged.current='up';loadEarlier(pane,canPageAhead('up'),WHEEL_PAGE);}}
  else if(nearTop(pane))loadEarlier(pane,canPageAhead('up'));
  else if(!following.current&&(top-before<=1||(moreBelow&&below<=1)))queueEdge.current();
 };
 const goToTail=(count=INITIAL_MESSAGES)=>{
  waitingForAnchor.current=false;intent.current=undefined;pressed.current=undefined;anchor.current=undefined;wheelDirection.current=undefined;
  if(rangeHold.current){rangeHold.current=0;setAfter(afterNow.current);}
  if(debt.current){setBefore((beforeRef.current?.offsetHeight??0)-debt.current);owe(0);}
  reveal.current=undefined;prependHeight.current=undefined;
  setFollowing(true);
  if(paneRef.current)pin(paneRef.current);
  if(endId||visibleMessages!==count){
   // Dropping earlier rows changes the scroll range. Pin after React commits
   // the short tail, before a resize observer can interpret the clamp as input.
   pinAfterTrim.current=true;
   setEndId('');setVisibleMessages(count);
  }
 };
 // A normal downward scroll keeps the mounted window size. Only an
 // explicit jump trims expanded history back to the initial tail.
 const jumpToLatest=()=>goToTail();
 const jumpRef=useRef(goToTail);jumpRef.current=goToTail;
 // Jumping to a message (a prompt) may need earlier history mounted first:
 // widen the window, then scroll it to the top once it is rendered.
 const reveal=useRef<{id:string;offset?:number}|undefined>(undefined);
 const revealNow=()=>{
  const target=reveal.current,pane=paneRef.current;if(!target||!pane)return false;
  const {id,offset}=target;
  const node=contentRef.current?.querySelector<HTMLElement>(`[data-message-id="${CSS.escape(id)}"]`);if(!node)return false;
  reveal.current=undefined;
  const decision=node.querySelector('[data-terminal-decision]');
  const header=node.getBoundingClientRect().top-12;
  // Keep the command in view. For a taller card, move just far enough to reach its controls.
  const actions=decision && pane.parentElement?.querySelector('.chat-scroll-actions');
  const paneTop=pane.getBoundingClientRect().top;
  const available=actions?Math.min(pane.clientHeight,actions.getBoundingClientRect().top-paneTop):pane.clientHeight;
  const top=offset!==undefined?node.getBoundingClientRect().top-offset:
   decision?Math.max(header,decision.getBoundingClientRect().bottom-available+12):header;
  place(pane,pane.scrollTop+top-pane.getBoundingClientRect().top);measure(pane);capture(pane);reader.view.scrollTop=pane.scrollTop;
  if(offset!==undefined)return true;
  node.classList.remove('message-flash');void node.offsetWidth;node.classList.add('message-flash');
  return true;
 };
 const revealAt=useCallback((id:string,offset?:number)=>{
  const index=messages.findIndex(m=>m.id===id);if(index<0)return;
  setFollowing(false);reveal.current={id,offset};prependHeight.current=undefined;
  if(index<end-visibleMessages||index>=end){
   const nextEnd=Math.min(messages.length,index+EARLIER_MESSAGES);
   setEndId(messages[nextEnd-1].id);setVisibleMessages(Math.min(nextEnd,EARLIER_MESSAGES*3));
  }else requestAnimationFrame(()=>{revealNow();});
 },[messages,end,visibleMessages,setFollowing]);
 const revealMessage=useCallback((id:string)=>revealAt(id),[revealAt]);
 // Restore against the current mounted window, even if streaming moved it.
 const revealRef=useRef(revealAt);revealRef.current=revealAt;
 const revealForEdit=useCallback((id:string)=>{
  const {anchorId,anchorOffset}=reader.view,atTail=following.current;
  revealAt(id);
  return ()=>{
   if(atTail)jumpRef.current();
   else if(anchorId)revealRef.current(anchorId,anchorOffset);
  };
 },[reader,revealAt]);
 const showEarlier=useCallback(()=>{setFollowing(false);loadEarlier(paneRef.current);},[setFollowing,loadEarlier]);
 afterNow.current=after+slack;
 return{paneRef,contentRef,beforeRef,afterRef,before:before+debt.current,after:after+slack+rangeHold.current,followingLatest,visibleMessages,end,onScroll,jumpToLatest,showEarlier,showLater,revealMessage,revealForEdit};
}
