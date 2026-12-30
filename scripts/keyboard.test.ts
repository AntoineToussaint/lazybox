import {test} from 'node:test';import assert from 'node:assert/strict';import {freeMenuKey,validateMenu,keyboardPreset,validateKeymap,migrateKeymap,chordBindings,leaderKeys,imeKey} from '../packages/surfaces/src/keyboard';import {bindings,actionDefinition,displayBinding} from '../packages/surfaces/src/actions';
test('Vim, tmux and arrow presets remain valid and hierarchical',()=>{for(const preset of ['vim','tmux','arrows'])for(const mac of [true,false])assert.equal(validateKeymap(keyboardPreset(preset,mac)),'',`${preset} mac=${mac}`);assert.equal(keyboardPreset('tmux')['snippets.open'],'Ctrl+b s');assert.equal(keyboardPreset()['navigation.exit'],'] ]');assert.equal(keyboardPreset('tmux',true)['palette.open'],'Meta+k or Meta+Shift+p or Ctrl+b p');});
test('shortcut configuration rejects conflicts and unrecognized keys; only required actions need a key',()=>{const map=keyboardPreset();assert.match(validateKeymap({...map,'workspace.new':map['chat.send']}),/conflicts/);assert.match(validateKeymap({...map,'workspace.new':'nonsense'}),/Invalid key/);assert.match(validateKeymap({...map,'navigation.exit':''}),/Set a shortcut/);assert.equal(validateKeymap({...map,'workspace.new':''}),'');
 // An alternative conflicts as much as a whole value, whatever the modifier order.
 // The Mac keymap, where Mod is Meta, whatever platform the test runs on.
 assert.match(validateKeymap({...keyboardPreset('vim',true),'inbox.open':'] ] i or Shift+Meta+P'}),/conflicts with Command palette|Command palette conflicts/);});
test('Mod+ resolves per platform and chords leave sequence prefixes to the dispatcher',()=>{const mac=keyboardPreset('vim',true),pc=keyboardPreset('vim',false);assert.equal(mac['workspace.select.3'],'Meta+3');assert.equal(pc['workspace.select.3'],'Ctrl+3');assert.equal(mac['files.find'],'] ] f or Meta+p');
 const chords=chordBindings(mac);assert.equal(chords.get('Meta+k'),'palette.open');assert.equal(chords.get('Meta+j'),'attention.next');assert.equal(chords.get('Meta+Shift+]'),'conversation.next');
 // tmux: Ctrl+b starts sequences, so it is not a chord action.
 assert.equal(chordBindings(keyboardPreset('tmux',true)).has('Ctrl+b'),false);
 assert.deepEqual(leaderKeys(mac),[']'],'only sequence leaders are reserved from Vim editing');});
test('a keymap saved before the registry keeps its keys and gains the new actions without collisions',()=>{
 // Version 1: thirteen actions, a custom key on inbox.open that a new default also uses.
 const saved={'navigation.exit':'] ]','workspace.new':'] ] w','conversation.new':'] ] c','snippets.open':'] ] s','inbox.open':'] ] n','files.find':'] ] f','files.explorer':'] ] e','artifacts.open':'] ] a','navigation.next':'j','navigation.previous':'k','navigation.parent':'h','navigation.open':'l','chat.send':'Enter'};
 const map=migrateKeymap(saved,[{key:'p',label:'Plan',snippet:'plan',mode:'send'}],true);
 assert.equal(map['inbox.open'],'] ] n','saved keys win');
 assert.equal(map['attention.next'],'Meta+j','a new default that collides with a saved key is dropped, the rest kept');
 assert.equal(map['palette.open'],'Meta+k or Meta+Shift+p','a new leader key taken by the person\'s own ]] menu entry is dropped');
 assert.equal(map['files.find'],'] ] f or Meta+p','Go to file gains Mod+P');
 assert.equal(validateKeymap(map),'');
 // A tmux keymap: new sequences take the saved leader.
 const tmux=migrateKeymap(Object.fromEntries(Object.entries(keyboardPreset('tmux',false)).filter(([id])=>id in saved)),[],false);
 assert.equal(tmux['shortcuts.open'],'? or Ctrl+/ or Ctrl+b ?');assert.equal(validateKeymap(tmux),'');
 // A current save is taken as is: an action deliberately left without keys stays so.
 assert.equal(migrateKeymap({...keyboardPreset('vim',true),'attention.next':'',__version:3},[],true)['attention.next'],'');
 // A version 2 save gains the activity detail keys, unless the person's ]] menu uses them; its own keys stay.
 const v2=Object.fromEntries(Object.entries(keyboardPreset('vim',true)).filter(([id])=>!id.startsWith('activity.')));
 assert.equal(migrateKeymap({...v2,'files.find':'] ] f',__version:2},[],true)['activity.cycle'],'] ] v');
 assert.equal(migrateKeymap({...v2,'files.find':'] ] f',__version:2},[],true)['files.find'],'] ] f','a key removed on purpose does not come back');
 assert.equal(migrateKeymap({...v2,__version:2},[{key:'v',label:'Verify',snippet:'verify',mode:'send'}],true)['activity.cycle'],'');
 // Nothing saved: the defaults.
 assert.deepEqual(migrateKeymap(null,[],true),keyboardPreset('vim',true));});
test('Send now: ⌘↵ from the message box, in the palette, rebindable; a saved keymap hands ⌘↵ over from Send message',()=>{
 const mac=keyboardPreset('vim',true),pc=keyboardPreset('vim',false);
 assert.equal(mac['chat.send'],'Enter');assert.equal(mac['chat.send-now'],'Meta+Enter');assert.equal(pc['chat.send-now'],'Ctrl+Enter');
 assert.deepEqual(displayBinding(mac['chat.send-now'],true),['⌘↵']);assert.deepEqual(displayBinding(pc['chat.send-now'],false),['Ctrl+↵']);
 const definition=actionDefinition('chat.send-now')!;assert.equal(definition.scope,'agent');assert.notEqual(definition.palette,false,'listed in the palette');assert.ok(!definition.required,'it may have no key');
 // Free in every preset, on both platforms; the message box's dispatcher runs it, not the global chord listener.
 for(const preset of ['vim','tmux','arrows'])for(const on of [true,false]){const map=keyboardPreset(preset,on);assert.equal(validateKeymap(map),'');assert.equal(map['chat.send-now'],on?'Meta+Enter':'Ctrl+Enter');}
 assert.ok(![...chordBindings(mac).values()].includes('chat.send-now'));
 // Rebinding: a key Send message or a global action already has conflicts; none at all is allowed.
 assert.match(validateKeymap({...mac,'chat.send':'Enter or Meta+Enter'}),/conflicts/);
 assert.match(validateKeymap({...mac,'palette.open':'Meta+k or Meta+Enter'}),/conflicts/);
 assert.match(validateKeymap({...mac,'chat.send-now':'Meta+Enter or nonsense'}),/Invalid key/);
 assert.equal(validateKeymap({...mac,'chat.send-now':''}),'');
 assert.equal(validateKeymap({...mac,'chat.send-now':'Meta+Shift+Enter'}),'');
 // Saved before it (version 9): Send message held ⌘↵ and gives it to Send now; the person's other keys stay.
 const {['chat.send-now']:_,...before}=mac;
 const v9=migrateKeymap({...before,'chat.send':'Enter or Meta+Enter',__version:9},[],true);
 assert.equal(v9['chat.send'],'Enter');assert.equal(v9['chat.send-now'],'Meta+Enter');assert.equal(validateKeymap(v9),'');
 // ⌘↵ alone on Send message is kept (it must have a key); Send now goes without.
 const only=migrateKeymap({...before,'chat.send':'Meta+Enter',__version:9},[],true);
 assert.equal(only['chat.send'],'Meta+Enter');assert.equal(only['chat.send-now'],'');assert.equal(validateKeymap(only),'');
 // ⌘↵ given to another action: theirs stays, and the keymap stays valid.
 const taken=migrateKeymap({...before,'chat.send':'Enter','conversation.new':'Meta+Enter',__version:9},[],true);
 assert.equal(taken['conversation.new'],'Meta+Enter');assert.equal(taken['chat.send-now'],'');assert.equal(validateKeymap(taken),'');
 assert.equal(migrateKeymap({...mac,'chat.send-now':'',__version:10},[],true)['chat.send-now'],'','a current save without it stays without it');});

test('an input method keeps its keys: composing, and the Enter that commits its text (WebKit: keyCode 229, isComposing false)',()=>{
 assert.equal(imeKey({isComposing:true,keyCode:13}),true);
 assert.equal(imeKey({isComposing:false,keyCode:229}),true,'the commit Enter sends nothing');
 assert.equal(imeKey({isComposing:false,keyCode:13}),false,'a plain Enter sends');});
test('⌘[ is Back: the conversation keys that came as ⌘[ and ⌘] move to ⇧⌘[ and ⇧⌘], chosen ones stay',()=>{
 const mac=keyboardPreset('vim',true);
 assert.deepEqual([mac['conversation.previous'],mac['conversation.next']],['Meta+Shift+[','Meta+Shift+]']);
 for(const on of [true,false]){const map=keyboardPreset('vim',on),mod=on?'Meta':'Ctrl';
  assert.ok(!Object.values(map).some(keys=>bindings(keys).includes(`${mod}+[`)),'nothing takes the key Back uses');
  const moved=migrateKeymap({...map,'conversation.previous':`${mod}+[`,'conversation.next':`${mod}+]`,__version:10},[],on);
  assert.deepEqual([moved['conversation.previous'],moved['conversation.next']],[`${mod}+Shift+[`,`${mod}+Shift+]`]);assert.equal(validateKeymap(moved),'');}
 const chosen=migrateKeymap({...mac,'conversation.previous':'Meta+[ or Meta+u','conversation.next':'',__version:10},[],true);
 assert.deepEqual([chosen['conversation.previous'],chosen['conversation.next']],['Meta+[ or Meta+u','']);
 const taken=migrateKeymap({...mac,'conversation.next':'Meta+]','layout.float':'Meta+Shift+]',__version:10},[],true);
 assert.deepEqual([taken['conversation.next'],taken['layout.float']],['Meta+]','Meta+Shift+]']);
 const current=migrateKeymap({...mac,'conversation.previous':'Meta+[',__version:11},[],true);
 assert.equal(current['conversation.previous'],'Meta+[','a key set since stays');});
test('a version 11 keymap that already uses ⌘B keeps every saved key: the artifact list takes ⌘B only where it is free',()=>{
 const saved=Object.fromEntries(Object.entries(keyboardPreset('vim',true)).filter(([id])=>id!=='artifacts.sidebar'));
 const taken=migrateKeymap({...saved,'console.toggle':'Meta+b','inbox.open':'] ] i or Ctrl+Alt+F9',__version:11},[],true);
 assert.equal(validateKeymap(taken),'','the migrated keymap is valid, so the saved one is not replaced by the preset');
 assert.equal(taken['console.toggle'],'Meta+b');assert.equal(taken['inbox.open'],'] ] i or Ctrl+Alt+F9');
 assert.equal(bindings(taken['artifacts.sidebar']).includes('Meta+b'),false);
 assert.equal(migrateKeymap({...saved,__version:11},[],true)['artifacts.sidebar'],'Meta+b');});

test('a ]] menu entry holds a snippet or a slash command, never both or neither; a new entry is offered a free key',()=>{
 const map=keyboardPreset('vim',true);
 const entry=(over:object)=>({key:'8',label:'',snippet:'',mode:'send' as const,...over});
 assert.equal(validateMenu([entry({command:'diff'}),entry({key:'9',snippet:'fix'}),entry({key:'7',command:'agent:review-pr'})],map),'');
 assert.match(validateMenu([entry({command:'not a command'})],map),/is not a slash command/);
 assert.match(validateMenu([entry({command:''})],map),/is not a slash command/);
 assert.match(validateMenu([entry({command:'diff',snippet:'fix'})],map),/keep one/);
 assert.match(validateMenu([entry({})],map),/Choose a snippet or a command/);
 assert.match(validateMenu([entry({command:'diff'}),entry({command:'cr'})],map),/already used/);
 // A letter of the name first, skipping what the built-in keys and the menu have.
 const first=freeMenuKey('diff',map,[]);assert.match(first,/^[a-z0-9]$/);
 assert.equal(validateMenu([entry({key:first,command:'diff'})],map),'','the offered key is free');
 const second=freeMenuKey('diff',map,[entry({key:first,command:'diff'})]);assert.notEqual(second,first);
 assert.equal(freeMenuKey('',map,[...'abcdefghijklmnopqrstuvwxyz0123456789'].map(key=>entry({key,command:'x'}))),'');});

test('Edit last message is local to the composer and respects an existing binding',()=>{
 for(const mac of [true,false]){
  const key=mac?'Meta+Shift+e':'Ctrl+Shift+e';
  const map=keyboardPreset('vim',mac);
  assert.equal(map['chat.edit-last'],key);
  assert.equal(actionDefinition('chat.edit-last')?.scope,'agent');
  const send='Enter or '+map['chat.send-now'];
  const migrated=migrateKeymap({__version:12,'chat.send-now':key,'chat.send':send},[],mac);
  assert.equal(migrated['chat.send'],send);
  assert.equal(migrated['chat.send-now'],key);
  assert.equal(migrated['chat.edit-last'],'');
 }
});
