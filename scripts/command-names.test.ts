import {test} from 'node:test';import assert from 'node:assert/strict';
import {choiceSaid,builtInsFrom,keptNames,keptSaid,readAgentBuiltIns,withSkills,filterNameRows,nameRows,readNameChoices,readSeenCommands,rememberCommands,saveNameChoice,seenFrom} from '../packages/surfaces/src/command-names';
import {everyLazyboxCommand,emptyCatalog,lazyboxCommands,mergeCatalog,snippetCommands,type SlashContext} from '../packages/surfaces/src/slash-commands';
import {systemUse,systemWarnings} from '../packages/surfaces/src/system-shortcuts';

const ctx:SlashContext={provider:'claude',live:false,busy:false,coding:true,workspace:true,permission:'',planWorkflow:false,livePermission:false,model:'',liveModel:false,resumable:false,models:[],agentMessage:false,shellBlock:false,compact:true,detail:'',subscriptions:1};
/** A window's preference store, as the hosts give it. */
const store=()=>{const items=new Map<string,string>();return {key:'runner:window',root:'runner',getItem:(k:string)=>items.get(k)??null,setItem:(k:string,v:string)=>{items.set(k,v);},removeItem:(k:string)=>{items.delete(k);},items} as never as import('@lazybox/platform').ViewStateStore&{items:Map<string,string>};};
(globalThis as {window?:unknown}).window??={dispatchEvent:()=>true,addEventListener:()=>{},removeEventListener:()=>{}};
(globalThis as {CustomEvent?:unknown}).CustomEvent??=class{constructor(public type:string,public init?:unknown){}};
const snippets=snippetCommands([{key:'diff',description:'Explain this diff',category:'Review',body:'Explain.'},{key:'ship',description:'Ship it',category:'Git',body:'Ship.'}]);
const agents={claude:[{name:'diff',description:'Summarize the diff for a reviewer'},{name:'cr',description:'Publish a pull request'},{name:'new',description:'Scaffold a module'}],'acp:gemini':[{name:'cr',description:'Gemini\'s own'}]};

test('the saved choices: one name at a time, back to the default by removing it, and a damaged preference reads as none',()=>{
 const s=store();
 assert.deepEqual(readNameChoices(s),{});
 assert.deepEqual(saveNameChoice(s,'Diff','provider'),{diff:'provider'});
 assert.deepEqual(saveNameChoice(s,'cr','snippet'),{diff:'provider',cr:'snippet'});
 assert.deepEqual(readNameChoices(s),{diff:'provider',cr:'snippet'});
 assert.deepEqual(saveNameChoice(s,'diff',undefined),{cr:'snippet'});
 const [key]=[...s.items.keys()];
 for(const bad of ['not json','[1]','null','{"cr":"nobody","Bad Name":"lazybox","UP":"lazybox","ok":"lazybox"}'])s.items.set(key,bad);
 assert.deepEqual(readNameChoices(s),{ok:'lazybox'},'unknown owners and malformed names are dropped');});

test('an agent\'s own commands are remembered per agent; built-in ones and an agent that does not tell them apart are not',()=>{
 const claude=mergeCatalog(emptyCatalog(),{commands:[{name:'compact',description:'',argumentHint:'',builtin:true},{name:'cr',description:'Publish a pull request',argumentHint:''}]});
 assert.deepEqual(seenFrom(claude),[{name:'cr',description:'Publish a pull request'}]);
 assert.deepEqual(seenFrom(mergeCatalog(emptyCatalog(),{commands:[{name:'compact',description:'',argumentHint:''}]})),[],'no built-in marked: nothing can be told apart');
 const s=store();
 rememberCommands(s,'claude',claude);rememberCommands(s,'acp:gemini',mergeCatalog(emptyCatalog(),{commands:[{name:'init',description:'',argumentHint:''}]}));
 assert.deepEqual(readSeenCommands(s),{claude:[{name:'cr',description:'Publish a pull request'}]});
 const writes=s.items.size;rememberCommands(s,'claude',claude);assert.equal(s.items.size,writes);
 // A catalog still loading (no commands yet) never forgets what was seen.
 rememberCommands(s,'claude',emptyCatalog());
 assert.equal(readSeenCommands(s).claude.length,1);});

test('the rows Settings lists: contested names first, each with its claimants in the default order, and what it runs',()=>{
 const rows=nameRows(lazyboxCommands(ctx),agents,snippets,{});
 const by=Object.fromEntries(rows.map(r=>[r.name,r]));
 assert.deepEqual(rows.filter(r=>r.claimants.length>1).map(r=>r.name),['diff','new'],'only names with more than one claimant');
 assert.deepEqual(rows.slice(0,2).map(r=>r.name),['diff','new'],'contested first, by name');
 assert.ok(rows.findIndex(r=>r.name==='diff')<rows.findIndex(r=>r.name==='artifact'));
 assert.deepEqual(by.diff.claimants.map(c=>[c.group,c.owner]),[['lazybox','Lazybox'],['provider','Claude'],['snippet','Snippet']]);
 assert.equal(by.diff.runs,'lazybox');assert.equal(by.diff.standard,'lazybox');assert.equal(by.diff.chosen,false);
 // Two agents have a /cr: one claimant, named after both. No Lazybox command of that name: the agents' is the default.
 assert.deepEqual(by.cr.claimants.map(c=>c.owner),['Claude and Gemini CLI']);
 assert.equal(rows.filter(r=>r.name==='cr').length,1);
 // An alias is a name: /clean is Lazybox's /clear, and says so.
 assert.match(by.clean.claimants[0].description,/\(\/clear\)$/);assert.equal(by.new.claimants[1].owner,'Claude');
 assert.equal(by.ship.claimants.length,1);assert.equal(by.ship.runs,'snippet');
 const chosen=Object.fromEntries(nameRows(lazyboxCommands(ctx),agents,snippets,{diff:'snippet',ship:'lazybox',model:'provider'}).map(r=>[r.name,r]));
 assert.equal(chosen.diff.runs,'snippet');assert.equal(chosen.diff.chosen,true);
 assert.equal(chosen.ship.runs,'snippet','a choice nothing answers to changes nothing');assert.equal(chosen.model.runs,'lazybox');assert.equal(chosen.model.chosen,false);
 assert.equal(choiceSaid(by.diff,'provider'),'/diff now runs Claude’s command. Still there: /lazybox:diff and /snippet:diff.');
 assert.equal(choiceSaid(chosen.diff,'lazybox'),'/diff now runs Lazybox’s command, the default. Still there: /agent:diff and /snippet:diff.');
 assert.equal(choiceSaid(by.diff,'snippet'),'/diff now runs the snippet. Still there: /lazybox:diff and /agent:diff.');});

test('the search keeps rows by name, owner or description; a leading slash is ignored',()=>{
 const rows=nameRows(lazyboxCommands(ctx),agents,snippets,{});
 assert.deepEqual(filterNameRows(rows,'/dif').map(r=>r.name),['diff']);
 assert.deepEqual(filterNameRows(rows,'pull request').map(r=>r.name),['cr']);
 assert.deepEqual(filterNameRows(rows,'gemini').map(r=>r.name),['cr'],'an owner');
 assert.equal(filterNameRows(rows,'').length,rows.length);
 assert.deepEqual(filterNameRows(rows,'zzzz'),[]);});

test('a shortcut the system takes is said: the operating system\'s on its platform, the browser\'s only in a browser tab, a sequence never',()=>{
 const mac={mac:true,browser:false},macTab={mac:true,browser:true},pc={mac:false,browser:false},pcTab={mac:false,browser:true};
 assert.equal(systemUse('Cmd+Q',mac),'macOS quits the app','any spelling of the key');
 assert.equal(systemUse('Shift+Meta+3',mac),'macOS takes a screenshot');
 assert.equal(systemUse('Meta+q',pc),'');assert.equal(systemUse('Alt+F4',pc),'the system closes the window');assert.equal(systemUse('Alt+F4',mac),'');
 assert.equal(systemUse('Meta+t',mac),'','the desktop app sees it first');
 assert.equal(systemUse('Meta+t',macTab),'in a browser tab, the browser opens a tab');
 assert.equal(systemUse('Ctrl+Shift+n',pcTab),'in a browser tab, the browser opens a private window');
 assert.equal(systemUse('Ctrl+t',macTab),'','on a Mac the browser\'s are ⌘, not ⌃');
 assert.equal(systemUse('Ctrl+Tab',macTab),'in a browser tab, the browser moves to the next tab');
 assert.equal(systemUse('Meta+k',macTab),'');
 assert.equal(systemUse('] ] q',mac),'');assert.equal(systemUse('',mac),'');
 assert.deepEqual(systemWarnings('Meta+k or Meta+q or ] ] s',mac),['Meta+q: macOS quits the app, so Lazybox may never see it.']);
 assert.deepEqual(systemWarnings('',mac),[]);});

test('a name only a Codex conversation has is contested in Settings too: /skills against a snippet',()=>{
 const rows=nameRows(everyLazyboxCommand(),{},snippetCommands([{key:'skills',description:'List my skills',category:'Notes',body:'List.'}]),{});
 const skills=rows.find(r=>r.name==='skills')!;
 assert.deepEqual(skills.claimants.map(c=>c.group),['lazybox','snippet']);
 assert.equal(nameRows(everyLazyboxCommand(),{},snippetCommands([{key:'skills',description:'',category:'',body:''}]),{skills:'snippet'}).find(r=>r.name==='skills')!.runs,'snippet');
 // Built from one conversation's commands, the clash was not there.
 assert.equal(nameRows(lazyboxCommands(ctx),{},snippetCommands([{key:'skills',description:'',category:'',body:''}]),{}).find(r=>r.name==='skills')!.claimants.length,1);});

test('the person\'s skills and the ones chosen in Settings contest a name before any conversation lists them; a name the agent keeps for a built-in is said, not offered',()=>{
 const skills=[{name:'rename',description:'Rename a module'},{name:'status',description:'Summarize worktrees and PRs'},{name:'cr',description:'Publish a pull request'},{name:'Init',description:'Set up a repo'},{name:'not a name',description:''}];
 const builtIns={claude:['compact','init','model','status']};
 const agents=withSkills({claude:[{name:'cr',description:'as the agent listed it'}],'acp:gemini':[{name:'x',description:''}]},skills,builtIns);
 assert.deepEqual(agents.claude.map(c=>c.name),['cr','rename'],'listed already: kept as listed; kept by a built-in or malformed: left out');
 assert.equal(agents.claude[0].description,'as the agent listed it');
 assert.deepEqual(agents['acp:gemini'],[{name:'x',description:''}]);
 const rows=nameRows(everyLazyboxCommand(),agents,[],{});
 assert.deepEqual(rows.find(r=>r.name==='rename')!.claimants.map(c=>[c.group,c.owner]),[['lazybox','Lazybox'],['provider','Claude']]);
 assert.equal(rows.find(r=>r.name==='status')!.claimants.length,1,'the status skill is no claimant');
 // No conversation has listed Claude's commands yet: every skill is offered.
 assert.deepEqual(withSkills({},skills,{}).claude.map(c=>c.name),['rename','status','cr','Init']);
 const kept=keptNames(skills,builtIns,everyLazyboxCommand());
 assert.deepEqual(kept,[{name:'init',description:'Set up a repo',lazybox:false},{name:'status',description:'Summarize worktrees and PRs',lazybox:true}]);
 assert.equal(keptSaid(kept[1]),'Claude runs its own /status, so your status skill cannot take the name; typed here, /status is Lazybox’s command. Claude still uses the skill when the work calls for it: ask for it in words, such as “use the status skill”.');
 assert.equal(keptSaid(kept[0]),'Claude runs its own /init, so your init skill cannot take the name. Claude still uses the skill when the work calls for it: ask for it in words, such as “use the init skill”.');
 assert.deepEqual(keptNames(skills,{},everyLazyboxCommand()),[]);
 // The agent's built-in names are remembered with its commands, and a catalog without custom commands forgets the old ones.
 const s=store();
 const catalog=mergeCatalog(emptyCatalog(),{commands:[{name:'Status',description:'',argumentHint:'',builtin:true},{name:'compact',description:'',argumentHint:'',builtin:true},{name:'cr',description:'x',argumentHint:''}]});
 assert.deepEqual(builtInsFrom(catalog),['compact','status']);
 rememberCommands(s,'claude',catalog);
 assert.deepEqual(readAgentBuiltIns(s),{claude:['compact','status']});
 rememberCommands(s,'claude',mergeCatalog(emptyCatalog(),{commands:[{name:'compact',description:'',argumentHint:'',builtin:true}]}));
 assert.deepEqual(readSeenCommands(s).claude,[]);assert.deepEqual(readAgentBuiltIns(s),{claude:['compact']});});
