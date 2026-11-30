import {readFileSync} from 'node:fs';import {test} from 'node:test';import assert from 'node:assert/strict';
import {actionDefinitions,actionMenuItems,actionsFor,bindings,canonicalKey,chordFromEvent,displayBinding,displayKey,isChord,nativeMenuItems,nativeMenuKeys,resolveMod,runAction,runMenuAction} from '../packages/surfaces/src/actions';
import {keyboardPreset} from '../packages/surfaces/src/keyboard';
import {fuzzyMatch,bestMatch} from '../packages/surfaces/src/fuzzy';
import {alertSoundFor, notificationRefusal, sendSystemNotice} from '../packages/surfaces/src/attention-alerts';
import {defaultNotificationPreferences} from '../packages/surfaces/src/attention';

test('every action is declared once, with a title, group and icon',()=>{
 const ids=actionDefinitions.map(a=>a.id);assert.equal(new Set(ids).size,ids.length);
 for(const a of actionDefinitions){assert.ok(a.title&&a.group&&a.icon,a.id);}
 // The ids keyboard settings were saved under before the registry are all still there.
 for(const id of ['navigation.exit','workspace.new','conversation.new','snippets.open','inbox.open','files.find','files.explorer','artifacts.open','navigation.next','navigation.previous','navigation.parent','navigation.open','chat.send'])assert.ok(ids.includes(id as never),id);});
test('keys parse, normalize and read like the platform writes them',()=>{
 assert.deepEqual(bindings('Meta+k  or ] ]  p'),['Meta+k','] ] p']);
 assert.equal(canonicalKey('Shift+Cmd+P'),'Meta+Shift+p');assert.equal(canonicalKey('Meta++'),'Meta++');
 assert.equal(resolveMod('Mod+Shift+p or ] ] p',true),'Meta+Shift+p or ] ] p');assert.equal(resolveMod('Mod+1',false),'Ctrl+1');
 assert.equal(isChord('Meta+k'),true);assert.equal(isChord('Ctrl+b s'),false);assert.equal(isChord('?'),false);assert.equal(isChord('Shift+a'),false);
 assert.equal(displayKey('Meta+Shift+p',true),'⇧⌘P');assert.equal(displayKey('Ctrl+Shift+p',false),'Ctrl+Shift+P');assert.equal(displayKey('ArrowDown',true),'↓');
 assert.deepEqual(displayBinding('] ] i',true),[']',']','i']);
 // By physical key: ⌥ and ⇧ do not change the letter or digit.
 assert.equal(chordFromEvent({key:'∆',code:'KeyJ',ctrlKey:false,metaKey:true,altKey:true,shiftKey:false}),'Meta+Alt+j');
 assert.equal(chordFromEvent({key:'!',code:'Digit1',ctrlKey:true,metaKey:false,altKey:false,shiftKey:true}),'Ctrl+Shift+1');
 assert.equal(chordFromEvent({key:']',code:'BracketRight',ctrlKey:false,metaKey:true,altKey:false,shiftKey:false}),'Meta+]');});
test('handlers: running an action reaches its handler; context menus and the native menu read the registry',async()=>{
 (globalThis as any).window ??= new EventTarget();(globalThis as any).CustomEvent ??= class extends Event{detail:unknown;constructor(type:string,init?:{detail?:unknown}){super(type);this.detail=init?.detail;}};
 const seen:string[]=[];window.addEventListener('lazybox-action',e=>seen.push((e as CustomEvent).detail));
 assert.equal(runAction('inbox.open'),false,'no handler mounted');assert.deepEqual(seen,['inbox.open'],'event listeners still hear it');
 const items=actionMenuItems(['conversation.new','inbox.open'],keyboardPreset('vim',true));
 assert.deepEqual(items.map(i=>[i.label,i.icon,i.disabled]),[['New conversation','chat',true],['Open the inbox','inbox',true]]);
 assert.equal(actionsFor({group:'General'}).every(a=>a.group==='General'),true);
 const menu=nativeMenuItems(keyboardPreset('vim',true));
 const palette=menu.find(i=>i.id==='action:palette.open')!;assert.equal(palette.accelerator,'Cmd+K');assert.equal(palette.section,'Go');
 assert.equal(menu.find(i=>i.id==='action:inbox.open')!.accelerator,undefined,'a sequence has no accelerator');
 // The menu bar lists each action, title and key once.
 for(const values of [menu.map(i=>i.id),menu.map(i=>i.title),menu.flatMap(i=>i.accelerator??[])])assert.deepEqual(values,[...new Set(values)]);
 // The menu item a key already ran is not run twice.
 runAction('attention.next',undefined,'keys');assert.equal(runMenuAction('attention.next'),false);});
test('the desktop menu\'s own keys are no action\'s default chord',()=>{
 const host=readFileSync(new URL('../apps/desktop/src-tauri/src/host.rs',import.meta.url),'utf8');
 const plan=host.slice(host.indexOf('fn menu_plan('),host.indexOf('fn native_item('));
 const keys=[...plan.matchAll(/"(CmdOrCtrl\+[^"]+)"/g)].map(m=>m[1].replace('CmdOrCtrl','Cmd'));
 assert.ok(keys.includes('Cmd+R')&&keys.includes('Cmd+Shift+W'),'the menu keys are found');
 const keymap=keyboardPreset('vim',true),used=nativeMenuKeys(keymap);
 assert.deepEqual(keys.filter(key=>used.includes(key)),[]);
 const item=(id:string)=>{const found=nativeMenuItems(keymap).find(i=>i.id===id)!;return [found.section,found.title,found.accelerator];};
 assert.deepEqual(item('action:layout.close'),['File','Close Panel','Cmd+W']);
 assert.deepEqual(item('action:layout.reopen-tab'),['File','Reopen Closed Tab','Cmd+Shift+T']);
 // The host starts with Close Panel as the registry declares it.
 const start=host.slice(host.indexOf('fn starting_actions('));
 assert.match(start,/"action:layout\.close"[^}]*"Close Panel"[^}]*"File"[^}]*"Cmd\+W"/);});
test('the menu is told every chord: second ones, and those of actions it does not list',()=>{
 const keys=nativeMenuKeys({...keyboardPreset('vim',true),'layout.close':'Meta+e or Meta+w','layout.minimize':'Meta+Shift+w','layout.float':'Meta+r x'});
 for(const key of ['Cmd+E','Cmd+W','Cmd+Shift+W','Cmd+R'])assert.ok(keys.includes(key),key);
 // The menu takes a ⌘ chord only: a Ctrl chord stays with the page, and with a focused terminal.
 const close=(keys:string)=>nativeMenuItems({...keyboardPreset('vim',true),'layout.close':keys}).find(i=>i.id==='action:layout.close')!.accelerator;
 assert.equal(close('Ctrl+w'),undefined);assert.equal(close('Ctrl+w or Meta+e'),'Cmd+E');});
test('the menu changes no panel behind an open dialog',()=>{
 const had=(globalThis as any).document;let open=true;
 (globalThis as any).document={querySelector:(selector:string)=>open&&selector==='dialog[open]'?{}:null};
 const seen:string[]=[],listen=(e:Event)=>seen.push((e as CustomEvent).detail);window.addEventListener('lazybox-action',listen);
 try{
  runMenuAction('layout.close');runMenuAction('layout.reopen-tab');assert.deepEqual(seen,[]);
  runMenuAction('help.updates');runMenuAction('window.put-back');assert.deepEqual(seen,['help.updates','window.put-back'],'other actions still run, such as a popped-out window\'s');
  open=false;runMenuAction('layout.close');assert.deepEqual(seen,['help.updates','window.put-back','layout.close']);
 }finally{window.removeEventListener('lazybox-action',listen);(globalThis as any).document=had;}});
test('fuzzy ranking: prefixes and word starts beat scattered letters',()=>{
 assert.equal(fuzzyMatch('xyz','New conversation'),null);
 const rank=(q:string,titles:string[])=>titles.map(t=>({t,m:fuzzyMatch(q,t)})).filter(r=>r.m).sort((a,b)=>b.m!.score-a.m!.score).map(r=>r.t);
 assert.deepEqual(rank('new',['Next conversation that needs you','New workspace','Review changes']).slice(0,1),['New workspace']);
 assert.deepEqual(rank('nc',['Open the inbox','Next conversation that needs you','New conversation','Insert a snippet']),['New conversation','Next conversation that needs you'],'word starts, then the shorter title');
 assert.equal(rank('gtf',['Go to file','Go to workspace 1','Keyboard shortcuts'])[0],'Go to file');
 assert.equal(rank('term',['Open a terminal','Layout configuration'])[0],'Open a terminal');
 assert.deepEqual(fuzzyMatch('conv','New conversation')!.positions,[4,5,6,7]);
 // A keyword match counts, but less than the title.
 assert.ok(bestMatch('cheatsheet','Keyboard shortcuts','keys help cheatsheet')!.score<bestMatch('keyboard','Keyboard shortcuts','keys')!.score);});
test('alert sounds: needs you on by default, done off',()=>{
 const notice=(kind:'needs-input'|'failed'|'review')=>({key:'k',kind,title:'',body:'',collectionId:'',sessionId:''});
 assert.equal(alertSoundFor([notice('needs-input')],defaultNotificationPreferences),'request');
 assert.equal(alertSoundFor([notice('failed')],defaultNotificationPreferences),'request');
 assert.equal(alertSoundFor([notice('review')],defaultNotificationPreferences),undefined);
 assert.equal(alertSoundFor([notice('review')],{...defaultNotificationPreferences,soundDone:true}),'done');
 assert.equal(alertSoundFor([notice('needs-input')],{...defaultNotificationPreferences,soundNeedsYou:false}),undefined);});

test('a successful system banner clears the previous refusal', async () => {
  const notice = { key: 'reminder:1', title: 'Reminder', body: 'Check CI', collectionId: '', sessionId: '' };
  sendSystemNotice({ notifyAttention: async () => { throw new Error('Permission denied'); } }, notice);
  await Promise.resolve();
  assert.equal(notificationRefusal(), 'Permission denied');
  sendSystemNotice({ notifyAttention: async () => {} }, notice);
  await Promise.resolve();
  assert.equal(notificationRefusal(), '');
});
