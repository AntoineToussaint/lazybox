import {test} from 'node:test';import assert from 'node:assert/strict';
import {create} from '@bufbuild/protobuf';import {SessionSchema, SnippetSchema, JournalEventSchema, ProviderAvailabilitySchema} from '@lazybox/protocol';
import {appendTranscript,emptyTranscript} from '../packages/surfaces/src/transcript-model';
import { conversationModels, profileModels, mergeModels, resolveModel, sameModel } from '../packages/surfaces/src/conversation-model';
import {conversationPermissionLabel,parseModelSwitch,boxAfterCommand,commandLine,decideSend,DEFAULT_MODEL,emptyCatalog,findCommand,lazyboxCommands,MODEL_CHOICES_SHOWN,mergeCatalog,modelChoices,permissionBlocked,shownModelChoices,modelRestartText,paletteCommand,parseSlash,providerCommands,everyLazyboxCommand,nameClaims,typedName,unqualifiedName,rankChoices,rankCommands,shortTokens,slashCommandList,slashMenu,snippetCommands,type SlashContext} from '../packages/surfaces/src/slash-commands';

const ctx=(over:Partial<SlashContext>={}):SlashContext=>({provider:'claude',live:true,busy:false,coding:true,workspace:true,permission:'ask',planWorkflow:false,livePermission:true,model:'claude-opus-5-5',liveModel:true,resumable:true,models:[{value:'claude-opus-5-5',displayName:'Opus 5.5',description:'Most capable'},{value:'claude-sonnet-5',displayName:'Sonnet 5',description:'Fast'}],agentMessage:true,shellBlock:true,compact:true,detail:'quiet',subscriptions:1,...over});
const catalog=mergeCatalog(emptyCatalog(),{commands:[{name:'compact',description:'Clear history but keep a summary',argumentHint:'<instructions>',builtin:true},{name:'review-pr',description:'Review a pull request',argumentHint:'<number>'},{name:'/init',description:'Initialize CLAUDE.md',argumentHint:''},{name:'model',description:'native model picker',argumentHint:'',builtin:true},{name:'exit',description:'Exit',argumentHint:''},{name:'bad name',description:'',argumentHint:''}],models:[{value:'opus',displayName:'Opus'}],terminal:['exit']});
const all=(c=ctx())=>{const lazybox=lazyboxCommands(c);return [...lazybox,...providerCommands(catalog,lazybox),...snippetCommands([{key:'review',description:'Review this change',category:'Review',body:'Review the current change carefully.'},{key:'test',description:'Run tests',category:'Testing',body:'Run the relevant tests.'}],['test'])];};

test('parsing: a command at the very start, never a path',()=>{
 assert.deepEqual(parseSlash('/model'),{name:'model',args:'',completed:false});
 assert.deepEqual(parseSlash('/model opus'),{name:'model',args:'opus',completed:true});
 assert.deepEqual(parseSlash('/rename Login flake\nsecond'),{name:'rename',args:'Login flake\nsecond',completed:true});
 assert.deepEqual(parseSlash('/'),{name:'',args:'',completed:false});
 assert.equal(parseSlash('/usr/local/bin is missing'),null,'a path is not a command');
 assert.equal(parseSlash(' /model'),null,'only at the start');
 assert.equal(parseSlash('please /model'),null);});

test('the catalog: names without their slash, bounded, terminal commands kept apart; a partial payload keeps the rest',()=>{
 assert.deepEqual(catalog.commands.map(c=>c.name),['compact','review-pr','init','model','exit']);
 assert.deepEqual(catalog.models,[{value:'opus',displayName:'Opus',description:''}]);
 const changed=mergeCatalog(catalog,{commands:[{name:'deploy',description:'Ship it',argumentHint:'<env>'}]});
 assert.deepEqual(changed.commands.map(c=>c.name),['deploy']);assert.equal(changed.models.length,1,'a commands_changed keeps the models');assert.deepEqual(changed.terminal,['exit']);});

test('provider commands: Lazybox stands in for a name it has; terminal-only ones are left out',()=>{
 const names=providerCommands(catalog,lazyboxCommands(ctx())).map(c=>c.name);
 assert.deepEqual(names,['review-pr','init']);});

test('an agent\'s own command takes the place of a Lazybox command that does nothing for it (an ACP agent\'s /compact)',()=>{
 const acp=ctx({provider:'acp:gemini',agentName:'Gemini CLI',compact:false});
 const lazybox=lazyboxCommands(acp),provider=providerCommands(catalog,lazybox);
 assert.deepEqual(provider.map(c=>c.name),['compact','review-pr','init'],'its /compact is listed; Lazybox\'s /model still stands in for its own');
 const list=slashCommandList(lazybox,provider,[]);
 assert.equal(list.filter(c=>c.name==='compact').length,1,'one /compact');
 assert.equal(findCommand(list,'compact')?.group,'provider');
 assert.deepEqual(decideSend('/compact keep the API notes',list),{kind:'provider',command:findCommand(list,'compact'),args:'keep the API notes'},'Enter sends it as the prompt');
 // An agent without one keeps Lazybox's, which says why it cannot run.
 const bare=slashCommandList(lazybox,providerCommands(emptyCatalog(),lazybox),[]);
 assert.match(findCommand(bare,'compact')!.disabled!,/Gemini CLI has no \/compact/);
 // Claude: Lazybox's /compact stands in for Claude's, as before; a command disabled only for now still does.
 for(const c of [ctx(),ctx({busy:true})]){const own=lazyboxCommands(c);assert.equal(findCommand(slashCommandList(own,providerCommands(catalog,own),[]),'compact')?.group,'lazybox');}
});

test('⌘K: Open the review tray opens the tray; a command with choices borrows the box; the palette leaves a draft alone',()=>{
 const lazybox=lazyboxCommands(ctx({reviewers:[{key:'codex',label:'Codex'}]}));
 const named=(name:string)=>lazybox.find(c=>c.name===name)!;
 assert.deepEqual(paletteCommand(named('review')),{args:'tray'},'it starts no review');
 assert.deepEqual(paletteCommand(named('model')),{borrow:'/model '});
 assert.deepEqual(paletteCommand(named('rename')),{borrow:'/rename '});
 assert.deepEqual(paletteCommand(named('compact')),{args:''});
 // A command typed in the box gives the box back: empty, or the draft set aside for its choices.
 assert.equal(boxAfterCommand('box',null),'');
 assert.equal(boxAfterCommand('box','half a draft'),'half a draft');
 // From the palette the box holds the draft: it stays (and its saved copy with it).
 assert.equal(boxAfterCommand('palette',null),undefined);
 assert.equal(boxAfterCommand('palette','half a draft'),'half a draft','a box the palette borrowed is given back');
});

test('filtering and ranking: exact, then prefix, then letters in order; grouped Lazybox · agent · snippets',()=>{
 const {items,best}=rankCommands('',all());
 assert.equal(items[0].command.group,'lazybox');assert.equal(items.at(-1)!.command.group,'snippet');
 assert.equal(items[best].command.name,'model');
 assert.deepEqual(items.filter(i=>i.command.group==='snippet').map(i=>[i.command.name,i.command.badge]),[['test','Next'],['review',undefined]],'the chained snippet comes first');
 const rev=rankCommands('rev',all());
 assert.deepEqual(rev.items.map(i=>i.command.key),['lazybox:review','provider:review-pr','snippet:review']);
 assert.equal(rev.items[rev.best].command.key,'lazybox:review');
 const pr=rankCommands('review-pr',all());assert.equal(pr.items[pr.best].command.key,'provider:review-pr','an exact provider name beats a Lazybox prefix');
 const alias=rankCommands('yolo',all());assert.equal(alias.items[alias.best].command.name,'permissions','an alias finds its command');
 const words=rankCommands('tokens',all());assert.ok(words.items.some(i=>i.command.name==='cost'),'a description word finds /cost');
 assert.equal(rankCommands('xqz',all()).items.length,0);});

test('the menu: names while typing, choices after a space, a hint for free arguments, nothing for paths or other lines',()=>{
 const menu=slashMenu('/mo',all());assert.equal(menu?.kind,'commands');
 const models=slashMenu('/model ',all());assert.equal(models?.kind,'choices');
 assert.deepEqual(models!.kind==='choices'&&models.items.map(c=>[c.label,!!c.current]),[['Opus 5.5',true],['Sonnet 5',false]]);
 assert.equal(models!.kind==='choices'&&models.items[models.best].label,'Sonnet 5','the current model is marked, the other one offered');
 const sonnet=slashMenu('/model son',all());assert.deepEqual(sonnet!.kind==='choices'&&sonnet.items.map(c=>c.value),['claude-sonnet-5']);
 const hint=slashMenu('/rename ',all());assert.equal(hint?.kind,'hint');assert.equal(hint!.kind==='hint'&&hint.command.argumentHint,'<title>');
 const pr=slashMenu('/review-pr 12',all());assert.equal(pr?.kind,'hint');
 assert.equal(slashMenu('/usr/local/bin',all()),null);
 assert.equal(slashMenu('/zzzz',all()),null,'nothing matches: no empty menu in the way');
 assert.equal(slashMenu('/model\nmore',all()),null);
 assert.equal(slashMenu('/mo',all(),true),null,'closed with Esc');
 assert.equal(slashMenu('hello',all()),null);});

test('choices: Full access is refused in plan mode; detail marks the current one',()=>{
 const perms=lazyboxCommands(ctx({planWorkflow:true})).find(c=>c.name==='permissions')!;
 assert.equal(perms.choices!.find(c=>c.value==='yolo')!.disabled,'Full access is unavailable in plan mode');
 const {items,best}=rankChoices('',perms.choices!);assert.equal(items[best].value,'read-only','the current one is not the default pick');
 assert.equal(rankChoices('yo',perms.choices!).items[0].value,'yolo');
 assert.equal(rankChoices('bypass',perms.choices!).items[0].value,'yolo','keywords');
 const detail=lazyboxCommands(ctx()).find(c=>c.name==='detail')!;assert.equal(detail.choices!.find(c=>c.current)!.value,'quiet');});

test('argument hints, and what cannot run now says why',()=>{
 const byName=Object.fromEntries(lazyboxCommands(ctx({busy:true,shellBlock:false,workspace:false,compact:false,provider:'codex',liveModel:false,models:[]})).map(c=>[c.name,c]));
 assert.equal(byName.model.argumentHint,'<name> [effort]');assert.equal(byName.detail.argumentHint,'quiet|verbose');assert.equal(byName.rename.argumentHint,'<title>');
 assert.match(byName.model.description,/restarts the agent/,'a model change that is not live says so');
 assert.deepEqual(byName.model.choices!.map(c=>[c.value,c.current]),[['claude-opus-5-5',true]],'the current model is listed even when the provider lists none');
 assert.equal(byName.compact.disabled,'Wait for the turn to finish');
 assert.equal(byName.run.disabled,'No command block to run yet');
 assert.equal(byName.review.disabled,'Only in a workspace');
 assert.equal(byName.stop.disabled,undefined,'busy: stop is offered');
 assert.equal(lazyboxCommands(ctx()).find(c=>c.name==='stop')!.disabled,'Claude is not working');
 assert.equal(lazyboxCommands(ctx({busy:false,provider:'codex',compact:false})).find(c=>c.name==='compact')!.disabled,'Not available until the agent reports its commands');});

test('/browser gives the agent the browser when it has none, and says why it cannot otherwise',()=>{
 const browser=(over:Partial<SlashContext>)=>lazyboxCommands(ctx(over)).find(c=>c.name==='browser')!;
 assert.equal(browser({browser:'can_give'}).disabled,undefined);
 assert.equal(browser({browser:'can_give'}).description,'Give Claude the browser (restarts the agent; the conversation continues)');
 assert.equal(browser({browser:'has'}).disabled,'Claude has the browser');
 assert.equal(browser({browser:'off'}).disabled,'The agent browser is off in Settings → Browser');
 assert.equal(browser({browser:''}).disabled,'The agent browser is not available in this conversation');
 assert.equal(browser({browser:'can_give',live:false}).disabled,'The conversation is not running');});

test('send as text: commands run, the agent\'s go through, an unknown /word passes through, anything else is a message',()=>{
 assert.deepEqual(decideSend('hello',all()),{kind:'text'});
 assert.deepEqual(decideSend('/usr/local/bin is missing',all()),{kind:'text'},'a path is a message');
 assert.deepEqual(decideSend('/ 2',all()),{kind:'text'});
 const model=decideSend('/model sonnet',all());assert.equal(model.kind,'lazybox');assert.equal(model.kind==='lazybox'&&model.args,'sonnet');
 const pr=decideSend('/review-pr 12',all());assert.equal(pr.kind,'provider');assert.equal(pr.kind==='provider'&&pr.args,'12');
 assert.equal(decideSend('/INIT',all()).kind,'provider','names are case-insensitive');
 assert.equal(decideSend('/test',all()).kind,'snippet');
 assert.deepEqual(decideSend('/deploy now',all()),{kind:'text'});
 assert.deepEqual(decideSend('/compact',lazyboxCommands(ctx({provider:'codex',compact:false}))),{kind:'text'});
 assert.equal(decideSend('/compact  ',all()).kind,'lazybox','Lazybox\'s /compact stands in for the agent\'s');});

test('models resolve by id, name or prefix; an id the list lacks is kept as typed',()=>{
 const models=ctx().models;
 assert.equal(resolveModel('sonnet 5',models),'claude-sonnet-5');assert.equal(resolveModel('Opus',models),'claude-opus-5-5');
 assert.equal(resolveModel('claude-haiku-5',models),'claude-haiku-5');assert.equal(resolveModel('  ',models),'');});

// What Claude Code 2.x lists (its initialize response), and the Runner's built-in Claude list.
const claudeListed=[{value:'default',displayName:'Default (recommended)',description:'Opus 5.5 · Best for everyday, complex tasks'},{value:'opus',displayName:'Opus 5.5',description:'For complex work'},{value:'claude-fable-5-2',displayName:'Fable 5.2',description:'Toughest'},{value:'sonnet',displayName:'Sonnet 5.5',description:'Efficient'},{value:'haiku',displayName:'Haiku 5.5',description:'Fastest'},{value:'fable',displayName:'Fable 5.1',description:'Longest'},{value:'claude-opus-4-8',displayName:'Opus 4.8',description:''}];
const claudeBuiltIn=[{value:'claude-opus-5-5',displayName:'Opus 5.5',description:''},{value:'claude-sonnet-5-5',displayName:'Sonnet 5.5',description:''},{value:'claude-haiku-5-5',displayName:'Haiku 5.5',description:''},{value:'claude-fable-5-2',displayName:'Fable 5.2',description:''}];

test('/model pins the current model and sorts by name regardless of catalog order', () => {
 const models = [
  {value:'gpt-10',displayName:'GPT-10',description:''},
  {value:'gpt-2',displayName:'GPT-2',description:''},
  {value:'gpt-6',displayName:'GPT-6',description:''},
 ];
 for (const listed of [models, [...models].reverse()]) {
  const menu = slashMenu('/model ', lazyboxCommands(ctx({provider:'codex', model:'gpt-6', models:listed})));
  assert.equal(menu?.kind, 'choices');
  if (menu?.kind !== 'choices') throw new Error('Expected model choices');
  assert.deepEqual(menu.items.map(item => item.value), ['gpt-6', 'gpt-2', 'gpt-10']);
  assert.equal(menu.items[menu.best].value, 'gpt-2');
 }
});

test('/model lists the provider\'s models, the Runner\'s first, then what the agent listed, each once',()=>{
 const merged=mergeModels(claudeBuiltIn,claudeListed);
 assert.deepEqual(merged.map(m=>m.value),['claude-opus-5-5','claude-sonnet-5-5','claude-haiku-5-5','claude-fable-5-2','default','fable','claude-opus-4-8'],'an alias of a listed model (by name) is listed once');
 const choices=modelChoices(merged,'claude-opus-5-5');
 assert.deepEqual(choices.filter(c=>c.current).map(c=>c.value),['claude-opus-5-5'],'the current model is marked once');
 assert.equal(choices[0].label,'Opus 5.5');assert.match(choices[0].detail||'',/^claude-opus-5-5/,'the id follows the name');
 const {items,best}=rankChoices('',choices);assert.equal(items[best].value,'claude-sonnet-5-5','the current model is not offered first as a switch');});

test('an agent started by an older Lazybox lists nothing: the Runner\'s list, never only the current model',()=>{
 const choices=lazyboxCommands(ctx({models:claudeBuiltIn,liveModel:false})).find(c=>c.name==='model')!.choices!;
 assert.deepEqual(choices.map(c=>[c.label,!!c.current]),[['Opus 5.5',true],['Sonnet 5.5',false],['Haiku 5.5',false],['Fable 5.2',false]]);
 // Nothing listed anywhere: what runs now, by its name.
 assert.deepEqual(modelChoices([],'claude-opus-5-5').map(c=>[c.value,c.label,c.current]),[['claude-opus-5-5','Opus 5.5',true]]);
 // Codex: what its app-server listed; a current model the list lacks is first, marked.
 const codex=modelChoices(mergeModels([{value:'gpt-6.1-sol',displayName:'GPT-6.1-Sol',description:''},{value:'gpt-6-luna',displayName:'GPT-6-Luna',description:''}],[]),'gpt-custom');
 assert.deepEqual(codex.map(c=>[c.value,!!c.current]),[['gpt-custom',true],['gpt-6.1-sol',false],['gpt-6-luna',false]]);});

test('the current model is found by id, by name or as an alias, and an alias of it is never offered as a switch',()=>{
 // The agent reports the full id; it lists an alias of it under a short name.
 const listed=[{value:'opus',displayName:'Opus',description:''},{value:'sonnet',displayName:'Sonnet',description:''}];
 const choices=modelChoices(listed,'claude-opus-5-5');
 assert.deepEqual(choices.map(c=>[c.value,!!c.current]),[['opus',true],['sonnet',false]],'not listed twice: the alias is the current model');
 const {items,best}=rankChoices('',choices);assert.equal(items[best].value,'sonnet');
 assert.equal(sameModel({value:'claude-opus-5-5-20261002',displayName:'Opus 5.5',description:''},'claude-opus-5-5-20261001'),false);
 assert.equal(sameModel({value:'opus',displayName:'Opus 5.5',description:''},'claude-opus-5-5'),true);
 assert.equal(sameModel({value:'fable',displayName:'Fable 5.1',description:''},'claude-fable-5-2'),false,'an alias for another version is another model');
 assert.equal(sameModel({value:'default',displayName:'Default (recommended)',description:''},'claude-opus-5-5'),false);
 // After a switch by alias the agent reports the alias: the newest model of that name is current.
 assert.deepEqual(modelChoices(mergeModels(claudeBuiltIn,[{value:'claude-sonnet-5',displayName:'Sonnet 5',description:''}]),'sonnet').filter(c=>c.current).map(c=>c.value),['claude-sonnet-5-5']);
 // Typing the alias of the current model resolves to it.
 assert.equal(resolveModel('opus',mergeModels(claudeBuiltIn,claudeListed)),'claude-opus-5-5');});

test('the restart card says why, when, and that the conversation continues, in one sentence',()=>{
 assert.equal(modelRestartText('claude','Claude','Sonnet 5.5',false,false),'Switch to Sonnet 5.5? An older Lazybox started this conversation\'s agent, so switching restarts it and your conversation continues.');
 assert.match(modelRestartText('claude','Claude','Sonnet 5.5',true,false),/restarts it when this turn ends/);
 assert.match(modelRestartText('acp:x','Gemini CLI','Flash',false,false),/Gemini CLI cannot change models mid-conversation/);
 assert.equal(modelRestartText('claude','Claude','Sonnet 5.5',true,true),'Switching to Sonnet 5.5 when this turn ends: Claude restarts and your conversation continues.');
 assert.doesNotMatch(modelRestartText('claude','Claude','Sonnet 5.5',false,false),/before models could change/);});

test('the line a command leaves in the conversation',()=>{
 assert.equal(commandLine('model_changed','gpt-6.3-astra','live',{}),'Switched model to GPT-6.3-Astra');
 assert.equal(commandLine('model_changed','partner-custom','live',{}),'Switched model to partner-custom');
 assert.equal(commandLine('model_changed','claude-sonnet-5-5','next_turn',{}),'Switched model to Sonnet 5.5 · from the next turn');
 assert.equal(shortTokens(156000),'156k');assert.equal(shortTokens(61_400),'61k');assert.equal(shortTokens(1_200_000),'1.2M');assert.equal(shortTokens(800),'800');
 assert.equal(commandLine('model_changed','claude-opus-5-5','live',{}),'Switched model to Opus 5.5');
 assert.equal(commandLine('model_changed','claude-opus-5-5','restart',{}),'Switched model to Opus 5.5 · the agent restarted');
 assert.equal(commandLine('permission_changed','yolo','live',{}),'Permissions: Full access');
 assert.equal(commandLine('compacted','','',{trigger:'manual',preTokens:156000,postTokens:61000}),'Compacted context: 156k → 61k tokens');
 assert.equal(commandLine('compacted','','',{trigger:'auto',preTokens:180000}),'Context compacted automatically from 180k tokens');
 assert.equal(commandLine('message_delta','hi','',{}),'');});

test('the conversation: the agent\'s catalog is kept, commands run are one line, a model switch is the model shown',()=>{
 let state=emptyTranscript();
 const add=(type:string,text='',data?:unknown,status='')=>{state=appendTranscript(state,create(JournalEventSchema,{cursor:state.cursor+1n,event:{type,text,status,turnId:'t',providerDataJson:data?new TextEncoder().encode(JSON.stringify(data)):new Uint8Array()}}));};
 add('command_catalog','',{commands:[{name:'review-pr',description:'Review',argumentHint:'<n>'}],models:[{value:'opus',displayName:'Opus'}]});
 add('command_catalog','',{commands:[{name:'review-pr',description:'Review',argumentHint:'<n>'},{name:'deploy',description:'Ship',argumentHint:''}]});
 assert.deepEqual(state.catalog.commands.map(c=>c.name),['review-pr','deploy']);assert.equal(state.catalog.models[0].value,'opus','a later commands list keeps the models');
 assert.equal(state.messages.length,0,'the catalog is not a message');
 add('operation_accepted','/review-pr 12');add('operation_accepted','/usr/bin is gone');add('operation_accepted','/compact');
 assert.deepEqual(state.messages.map(m=>[m.text,!!m.command]),[['/review-pr 12',true],['/usr/bin is gone',false],['/compact',true]]);
 add('compacted','',{trigger:'manual',preTokens:156000,postTokens:61000});
 add('model_changed','claude-sonnet-5',undefined,'live');add('permission_changed','yolo',undefined,'live');
 assert.deepEqual(state.messages.slice(3).map(m=>[m.type,m.text]),[['command','Compacted context: 156k → 61k tokens'],['command','Switched model to Sonnet 5'],['command','Permissions: Full access']]);
 assert.equal(state.reportedModel,'claude-sonnet-5');});

test('the mode an agent is in is the current choice, never a blocked one: only Full access in plan mode is',()=>{
 // A Codex conversation in Full access: Full access is current (selected), not unavailable.
 const perms=lazyboxCommands(ctx({permission:'yolo'})).find(c=>c.name==='permissions')!.choices!;
 assert.deepEqual(perms.map(c=>[c.value,!!c.current,c.disabled||'']),[['ask',false,''],['read-only',false,''],['yolo',true,'']]);
 assert.equal(permissionBlocked('','yolo'),'','the current mode is not blocked');
 assert.equal(permissionBlocked('plan','yolo'),'Full access is unavailable in plan mode');
 assert.equal(permissionBlocked('plan','ask'),'');});

test('a conversation on the provider\'s default model has a current choice: Default',()=>{
 // Codex on its own default (no model asked for, none reported yet): Default is current, the models follow.
 const codex=modelChoices([{value:'gpt-6.1-sol',displayName:'GPT-6.1-Sol',description:''},{value:'gpt-6-luna',displayName:'GPT-6-Luna',description:''}],'');
 assert.deepEqual(codex.map(c=>[c.value,c.label,!!c.current]),[[DEFAULT_MODEL,'Default',true],['gpt-6.1-sol','GPT-6.1-Sol',false],['gpt-6-luna','GPT-6-Luna',false]]);
 const {items,best}=rankChoices('',codex);assert.equal(items[best].value,'gpt-6.1-sol','Default is not offered as a switch');
 // Claude Code lists its own Default entry: that one is current, not a second Default.
 const claude=modelChoices(mergeModels(claudeBuiltIn,claudeListed),'');
 assert.deepEqual(claude.filter(c=>c.current).map(c=>c.label),['Default (recommended)']);
 assert.equal(claude.filter(c=>c.value===DEFAULT_MODEL).length,1);
 // Through /model: the context's model is empty.
 assert.equal(lazyboxCommands(ctx({model:'',models:claudeBuiltIn})).find(c=>c.name==='model')!.choices!.find(c=>c.current)!.label,'Default');});

test('the ⋯ menu shows the first models and the current one, the rest behind More',()=>{
 const twelve=Array.from({length:12},(_,i)=>({value:`m${i}`,current:i===9}));
 const {shown,more}=shownModelChoices(twelve,false);
 assert.deepEqual(shown.map(c=>c.value),['m0','m1','m2','m3','m9'],'the current model is shown wherever it is listed');
 assert.equal(more,7);
 assert.equal(shownModelChoices(twelve,true).shown.length,12);
 assert.equal(shownModelChoices(twelve.slice(0,MODEL_CHOICES_SHOWN+1),false).more,0,'one hidden model is not worth a More button');});

test('model rows stay unique when the provider repeats or shuffles effort levels', () => {
 const models = [
  {value:'fable',displayName:'Fable 5',description:'',effortLevels:['max','low','high','medium','xhigh','low']},
  {value:'default',displayName:'Default (recommended)',description:'',effortLevels:['high','low']},
  {value:'sonnet',displayName:'Sonnet 5',description:''},
 ];
 const commands=lazyboxCommands(ctx({model:'fable',effort:'high',models}));
 const menu=slashMenu('/model ',commands);
 assert.ok(menu?.kind==='choices');
 assert.deepEqual(menu.items.map(item=>item.value),['fable','default','sonnet']);
 const efforts=commands.find(command=>command.name==='effort')!.choices!;
 assert.deepEqual(efforts.map(item=>item.value),['low','medium','high','xhigh','max']);
 assert.deepEqual(efforts.filter(item=>item.current).map(item=>item.value),['high']);
});

test('typing /rev highlights the most-used matching name across groups', () => {
  const commands = [...all(ctx({reviewers:[{key:'codex',label:'Codex'}]})), ...snippetCommands([
    {key:'rev', description:'Review the current diff', category:'Review', body:'Review it.'},
  ], [])];
  const best = (review: number, rev: number) => {
    const menu = slashMenu('/rev', commands, false, {
      'lazybox:review': {count: review}, 'snippet:rev': {count: rev}, 'lazybox:help': {count: 99},
    });
    assert.ok(menu?.kind === 'commands');
    return menu.items[menu.best].command.key;
  };
  assert.equal(best(0, 0), 'snippet:rev');
  assert.equal(best(4, 1), 'lazybox:review');
  assert.equal(best(4, 4), 'snippet:rev');
});

test('a full model ID is that model: never a longer one, nor another that has its name', () => {
 const models=[{value:'claude-fable-5-2',displayName:'claude-opus-5-5',description:''},{value:'claude-opus-5-5',displayName:'Opus 5.5',description:''},{value:'gpt-6.1-sol',displayName:'GPT-6.1-Sol',description:''}];
 assert.equal(resolveModel('claude-opus-5-5',models),'claude-opus-5-5');
 assert.equal(resolveModel('claude-opus-5',models),'claude-opus-5');
 assert.equal(resolveModel('gpt-6',models),'gpt-6');
 assert.equal(resolveModel('Opus 5.5',models),'claude-opus-5-5');assert.equal(resolveModel('opus',models),'claude-opus-5-5');
 // A full ID the list lacks is sent as typed, even when a listed model is named like it.
 assert.equal(resolveModel('claude-opus-9',[{value:'claude-opus-9-1',displayName:'claude-opus-9',description:''}]),'claude-opus-9');
});

test('the conversation and picker use the catalog name independently of effort and switch state', () => {
 const id = 'gpt-6.2-astra';
 const catalog = [{ value: id, displayName: 'GPT-6.2 Astra', description: '' }, { value: 'partner-model', displayName: 'Partner Model', description: '' }];
 const confirmed = conversationModels('Codex', catalog, { model: id, observed: id, effort: 'high' });
 assert.equal(confirmed.active.text, 'Codex · GPT-6.2-Astra · high');
 assert.deepEqual(confirmed.next, confirmed.active);
 assert.equal(confirmed.active.hint, `${id} · high`);
 assert.equal(modelChoices(catalog, id).find(choice => choice.current)?.label, 'GPT-6.2-Astra');
 const pending = conversationModels('Codex', catalog, { model: id, observed: id, selected: 'partner-model', busy: true, effort: 'high' });
 assert.equal(pending.active.text, 'Codex · GPT-6.2-Astra');
 assert.equal(pending.next.text, 'Codex · Partner Model · high · selected for next turn');
 const unavailable = conversationModels('Codex', [], { model: id, selected: id, effort: 'high', unavailable: true });
 assert.equal(unavailable.next.text, 'Codex · GPT-6.2-Astra · high · unavailable');
 assert.equal(unavailable.next.requested, true);
 assert.equal(conversationModels('Codex', [], { selected: 'custom-id' }).next.text, 'Codex · custom-id');
 const aliases = [{ value: 'fable', displayName: 'Fable', description: '' }];
 assert.equal(conversationModels('Claude', aliases, { selected: 'fable', observed: 'claude-fable-5-2' }).active.label, 'Fable 5.2');
 assert.equal(conversationModels('Claude', [{ ...aliases[0], displayName: 'Fable 5.2' }], { selected: 'fable' }).next.label, 'Fable 5.2');
 assert.deepEqual(parseModelSwitch('GPT-6.2 Astra high'), { name: 'GPT-6.2 Astra', effort: 'high' });
 assert.deepEqual(parseModelSwitch('GPT-6.2 Astra'), { name: 'GPT-6.2 Astra', effort: '' });
 assert.equal(resolveModel('GPT-6.2 Astra', [{ value: id, displayName: id, description: '' }]), id);
});

test('pinned snapshots sharing a display name keep their own IDs and effort levels', () => {
 const first = { value: 'claude-opus-5-5-20261001', displayName: 'Opus 5.5', description: '' };
 const second = { ...first, value: 'claude-opus-5-5-20261002', effortLevels: ['high'] };
 const merged = mergeModels([first], [second]);
 assert.deepEqual(merged, [first, second]);
 const alias = { ...first, value: "opus" };
 assert.deepEqual(mergeModels([alias], [first, second]), [alias, first, second]);
 assert.deepEqual(modelChoices(merged, second.value).filter(choice => choice.current).map(choice => choice.value), [second.value]);
});

test('inherited conversation permissions are labelled as CLI settings', () => {
 assert.equal(conversationPermissionLabel('inherit'), 'CLI settings');
 assert.equal(conversationPermissionLabel(), 'CLI settings');
 assert.equal(conversationPermissionLabel('read-only'), 'Read only');
});

test('the PR cost shortcut is offered only for an installed dashboard', () => {
  assert.equal(findCommand(lazyboxCommands(ctx()), 'pr-cost'), undefined);
  assert.equal(findCommand(lazyboxCommands(ctx({costDashboard: true})), 'pr-cost')?.name, 'pr-cost');
});

test('account models and future effort levels stay scoped to the selected profile', () => {
 const report = create(ProviderAvailabilitySchema, { providers: [{ provider:'codex', models:[{value:'generic'}],
   subscriptions:[{profileId:'work',models:[{value:'future',effortLevels:['persistent']}]}] }] });
 const work = profileModels(report,'codex','work');
 assert.deepEqual(work.map(m=>m.value), ['future']);
 assert.deepEqual(profileModels(report,'codex','personal').map(m=>m.value), ['generic']);
 assert.deepEqual(parseModelSwitch('future persistent', work), {name:'future',effort:'persistent'});
 assert.deepEqual(parseModelSwitch('other persistent', work), {name:'other persistent',effort:''});
 assert.deepEqual(parseModelSwitch('GPT Astra', work), {name:'GPT Astra',effort:''});
 const live = mergeCatalog(emptyCatalog(), {models:[{value:'future',effortLevels:['future-level','bad level']}]});
 assert.deepEqual(live.models[0].effortLevels,['future-level']);
});

test('Factory and existing mission shortcuts open the same project directory', () => {
  for (const name of ['factory', 'mission', 'missions']) {
    assert.equal(findCommand(all(), name)?.key, 'lazybox:mission');
  }
});

// ---- Contested names (COMMANDS.md) --------------------------------------
const team=mergeCatalog(emptyCatalog(),{commands:[
  {name:'compact',description:'Clear history but keep a summary',argumentHint:'',builtin:true},
  {name:'model',description:'native model picker',argumentHint:'',builtin:true},
  {name:'diff',description:'Summarize the diff for a reviewer',argumentHint:'<base>'},
  {name:'new',description:'Scaffold a new module',argumentHint:''},
  {name:'cr',description:'Prepare and publish a pull request',argumentHint:''},
],terminal:[]});
const contested=(choices:Record<string,'lazybox'|'provider'|'snippet'>={})=>{const lazybox=lazyboxCommands(ctx());
  return slashCommandList(lazybox,providerCommands(team,lazybox),snippetCommands([{key:'diff',description:'Explain this diff',category:'Review',body:'Explain the diff.'},{key:'cr',description:'Open a PR',category:'Git',body:'Open a pull request.'}]),choices);};
test('a command the person or their team wrote is never hidden by a Lazybox name; a built-in one still is',()=>{
 const list=contested();
 assert.deepEqual(list.filter(c=>c.group==='provider').map(c=>c.name),['diff','new','cr'],'the agent\'s own /model and /compact stay replaced by Lazybox\'s');
 // An agent that does not say which commands are built in keeps the old rule: Lazybox's stands in.
 const plain=mergeCatalog(emptyCatalog(),{commands:[{name:'diff',description:'its diff',argumentHint:''},{name:'init',description:'',argumentHint:''}]});
 assert.deepEqual(providerCommands(plain,lazyboxCommands(ctx())).map(c=>c.name),['init']);});
test('a contested name runs Lazybox\'s command by default, then the agent\'s, then a snippet; the others stay listed and say how they are typed',()=>{
 const list=contested();
 assert.equal(findCommand(list,'diff')?.key,'lazybox:diff');
 assert.equal(findCommand(list,'cr')?.key,'provider:cr','no Lazybox command of that name: the agent\'s before the snippet');
 assert.equal(findCommand(list,'new')?.key,'lazybox:new');
 const byKey=Object.fromEntries(list.map(c=>[c.key,c]));
 assert.deepEqual(byKey['provider:diff'].yields,['diff']);assert.equal(byKey['provider:diff'].badge,'/agent:diff');
 assert.deepEqual(byKey['snippet:diff'].yields,['diff']);assert.equal(byKey['snippet:diff'].badge,'/snippet:diff');
 assert.equal(byKey['snippet:cr'].badge,'/snippet:cr');
 assert.equal(byKey['lazybox:diff'].yields,undefined);assert.equal(byKey['lazybox:clear'].yields,undefined);
 assert.equal(typedName(byKey['provider:diff']),'agent:diff');assert.equal(typedName(byKey['lazybox:diff']),'diff');
 // Typed with its qualifier, the other command runs; the agent is sent its own name.
 assert.equal(findCommand(list,'agent:diff')?.key,'provider:diff');
 assert.equal(findCommand(list,'snippet:diff')?.key,'snippet:diff');
 assert.equal(findCommand(list,'lazybox:diff')?.key,'lazybox:diff');
 assert.equal(unqualifiedName(list,'agent:diff'),'diff');assert.equal(unqualifiedName(list,'diff'),'diff');assert.equal(unqualifiedName(list,'agent:nothing'),'agent:nothing');
 const sent=decideSend('/agent:diff main',list);assert.equal(sent.kind,'provider');assert.equal(sent.kind==='provider'&&sent.args,'main');
 assert.equal(decideSend('/diff',list).kind,'lazybox');
 // The menu lists every claimant, and Enter takes the one the name runs.
 const menu=slashMenu('/diff',list)!;assert.equal(menu.kind,'commands');
 if(menu.kind==='commands'){assert.deepEqual(menu.items.filter(i=>i.command.name==='diff').map(i=>i.command.key),['lazybox:diff','provider:diff','snippet:diff']);assert.equal(menu.items[menu.best].command.key,'lazybox:diff');}});
test('the person\'s choice gives a contested name to another claimant; a choice nothing answers to changes nothing',()=>{
 const list=contested({diff:'provider',cr:'snippet',new:'provider',model:'provider',rename:'snippet'});
 assert.equal(findCommand(list,'diff')?.key,'provider:diff');
 assert.equal(decideSend('/diff main',list).kind,'provider');
 assert.equal(findCommand(list,'lazybox:diff')?.key,'lazybox:diff','Lazybox\'s is still one qualifier away');
 assert.equal(findCommand(list,'cr')?.key,'snippet:cr');assert.equal(decideSend('/cr',list).kind,'snippet');
 // Giving /new to the provider leaves /clear alone.
 assert.equal(findCommand(list,'new')?.key,'provider:new');assert.equal(findCommand(list,'clear')?.key,'lazybox:clear');
 const clear=list.find(c=>c.key==='lazybox:clear')!;assert.equal(clear.yields,undefined);assert.equal(clear.badge,undefined,'its own name still runs it');
 // No agent command or snippet claims these: Lazybox's keeps them.
 assert.equal(findCommand(list,'model')?.key,'lazybox:model');assert.equal(findCommand(list,'rename')?.key,'lazybox:rename');
 const menu=slashMenu('/diff',list)!;
 if(menu.kind==='commands')assert.equal(menu.items[menu.best].command.key,'provider:diff','Enter takes the chosen one, wherever its group is listed');
 assert.deepEqual([...nameClaims(list).get('diff')!].map(c=>c.group),['lazybox','provider','snippet']);});

import { answerFor, citation } from '../packages/surfaces/src/conductor-model';

test('coordination counts only the requested root turn and distinguishes failure and cancellation', () => {
  const record = (type:string, text='', operationId='', status='', agentId='') =>
    create(JournalEventSchema, {event:{type,text,operationId,status,agentId}});
  const unrelated = [record('message_delta','other'),record('turn_ended','','unrelated','completed')];
  assert.equal(answerFor(unrelated,'ask'),undefined);
  assert.deepEqual(answerFor([...unrelated, record('message_delta','first'),record('message_delta','hidden','','','child'),
    record('message_delta',' second'),record('turn_ended','','ask','completed'),...unrelated],'ask'),{state:'Replied',text:'first second'});
  assert.equal(answerFor([record('message_delta','partial'),record('turn_ended','','ask','failed')],'ask')?.state,'Stopped');
  assert.equal(answerFor([create(JournalEventSchema,{receipt:{operationId:'ask',delivery:'canceled_before_delivery'}})],'ask')?.state,'Canceled');
});

test('Conductor matches exact pinned artifacts and does not infer agreement', () => {
  const check = (text: string) => citation({workspace:'alpha',id:'plan-x',version:1}, {state:'Replied',text});
  assert.equal(check('Another-plan-x@1 or plan-x@1.2'), 'Missing revision citation');
  assert.equal(check('plan-x@10'), 'Different revision cited');
  assert.equal(check('plan-x@2 and plan-x@1'), 'Multiple revisions cited');
  assert.equal(check('Blocked on `plan-x@1`.'), 'Pinned revision cited');
});

test('Enter runs what the typed name means, whatever was used most before: after a choice, and after its reset',()=>{
 // Lazybox's /diff was used often; then the name is given to the agent's command.
 const usage={'lazybox:diff':{count:9},'provider:diff':{count:0}};
 const given=slashMenu('/diff',contested({diff:'provider'}),false,usage)!;
 assert.equal(given.kind==='commands'&&given.items[given.best].command.key,'provider:diff');
 assert.equal(decideSend('/diff',contested({diff:'provider'})).kind,'provider','the menu and Enter agree');
 // Given back: the agent's was used most meanwhile, and the name is Lazybox's again.
 const back=slashMenu('/diff',contested(),false,{'provider:diff':{count:9},'lazybox:diff':{count:1}})!;
 assert.equal(back.kind==='commands'&&back.items[back.best].command.key,'lazybox:diff');
 // An exact /new still takes precedence over a more frequent provider command.
 const alias=slashMenu('/new',contested(),false,{'provider:new':{count:9}})!;
 assert.equal(alias.kind==='commands'&&alias.items[alias.best].command.key,'lazybox:new');
 // A prefix is still a matter of habit.
 const prefix=slashMenu('/di',contested(),false,{'provider:diff':{count:9}})!;
 assert.equal(prefix.kind==='commands'&&prefix.items[prefix.best].command.key,'provider:diff');});
test('Settings names Lazybox\'s commands of every kind of conversation, each once',()=>{
 const every=everyLazyboxCommand(),names=every.map(c=>c.name);
 for(const name of ['skills','apps','plugins','browser','pr-cost','model','diff'])assert.ok(names.includes(name),name);
 assert.equal(new Set(every.map(c=>c.key)).size,every.length);
 assert.ok(every.every(c=>!c.disabled&&!c.unsupported));
 assert.ok(!lazyboxCommands(ctx()).some(c=>c.name==='skills'),'a Claude conversation has no /skills');});

test('clear and clean reset the current agent, only new starts another conversation',()=>{
 for(const provider of ['claude','codex']){
  const list=lazyboxCommands(ctx({provider,workspace:false}));
  for(const name of ['clear','clean']){
   const cmd=findCommand(list,name);
   assert.equal(cmd?.key,'lazybox:clear');
   assert.equal(cmd?.disabled,undefined);
   assert.match(findCommand(lazyboxCommands(ctx({provider,busy:true})),name)?.disabled||'',/turn/);
  }
  assert.equal(findCommand(list,'new')?.disabled,'Only in a workspace');
 }
});

test('context reset respects other agents, occupied aliases and activity gates',()=>{
 const agent=mergeCatalog(emptyCatalog(),{commands:[{name:'clear',description:'Clear agent history'},{name:'clean',description:'Clean project'}]});
 const acp=lazyboxCommands(ctx({provider:'acp:gemini'}));
 const list=slashCommandList(acp,providerCommands(agent,acp),[]);
 for(const name of ['/clear','/clean']) assert.equal(decideSend(name,list).kind,'provider');
 const own=lazyboxCommands(ctx({cleanTaken:true,clearBlocked:'Wait for running commands'}));
 assert.equal(findCommand(own,'clear')?.disabled,'Wait for running commands');
 assert.equal(findCommand(own,'clean'),undefined);
 assert.equal(decideSend('/clean',slashCommandList(own,providerCommands(agent,own),[])).kind,'provider');
 assert.ok(findCommand(lazyboxCommands(ctx({coding:false})),'clear')?.disabled);
 assert.ok(findCommand(lazyboxCommands(ctx({live:false})),'clear')?.disabled);
});
test('slash suggestions tolerate missing, extra, mistyped and swapped letters without changing what is sent',()=>{
 const list=all();
 for(const query of ['revw','review'.replace('ie','ei'),'reviww','reeview','revieew','reviwe','rveiw']){
  const {items,best}=rankCommands(query,list,{'provider:review-pr':{count:500}});
  assert.equal(items[best]?.command.key,'lazybox:review',query);
  assert.deepEqual(decideSend('/'+query,list),{kind:'text'});
 }
 assert.deepEqual(rankCommands('revw',list).items.find(i=>i.command.key==='lazybox:review')?.positions,[0,1,2,5]);
 assert.equal(rankCommands('qzxv',list).items.length,0);
});

test('common commands and repeated choices beat closer short matches without stealing exact names',()=>{
 const list=all();
 const add=(name:string)=>({...list[0],key:'provider:'+name,group:'provider' as const,name,aliases:[]});
 const commands=[...list,add('reindex'),add('mdebug'),add('modinfo'),add('reload'),add('restore')];
 const best=(q:string,usage={})=>{const {items,best}=rankCommands(q,commands,usage);return items[best]?.command.key;};
 assert.equal(best('rei'),'lazybox:review');
 assert.equal(best('mde'),'lazybox:model');
 assert.equal(best('modi'),'provider:modinfo');
 assert.equal(best('reindex'),'provider:reindex');
 assert.equal(best('re'),'lazybox:review');
 assert.equal(best('rel',{'provider:reload':{count:20}}),'provider:reload');
 assert.equal(best('res',{'provider:restore':{count:20}}),'provider:restore');
 assert.equal(best('rei',{'provider:reindex':{count:20}}),'provider:reindex');
 assert.deepEqual(decideSend('/rei',commands),{kind:'text'});
});

test('usage breaks close matches across groups but cannot override exact names, aliases or strong prefixes',()=>{
 const list=all();
 const best=(q:string,key:string,count=5000)=>{
  const result=rankCommands(q,list,{[key]:{count}});
  return result.items[result.best]?.command.key;
 };
 assert.equal(best('revw','snippet:review',3),'snippet:review');
 assert.equal(best('reviwe','snippet:review',3),'snippet:review');
 assert.equal(best('rev','provider:review-pr',1),'provider:review-pr');
 assert.equal(best('review','provider:review-pr'),'lazybox:review');
 const extended=[...list,{...list[0],name:'yolotest',key:'provider:yolotest'}];
 const alias=rankCommands('yolo',extended,{'provider:yolotest':{count:5000}});
 assert.equal(alias.items[alias.best].command.name,'permissions');
 const near=rankCommands('yloo',extended);
 assert.equal(near.items[near.best]?.command.name,'permissions');
});

import { batchOperation, batchPlan, selectionRange, forConversations, canCloseFrom, closeOthersLine } from '../packages/surfaces/src/conversation-batch';

test('sidebar ranges follow visible order and cannot include a hidden anchor', () => {
  const rows = ['one','two','three'];
  assert.deepEqual(selectionRange(rows,'three','one'), rows);
  assert.deepEqual(selectionRange(rows,'hidden','two'), ['two']);
  assert.deepEqual(selectionRange(rows,'one','hidden'), []);
});

test('batch commands respect provider operations and never execute a snippet as a local action', () => {
  const codex = create(SessionSchema, {provider:'codex'});
  const claude = create(SessionSchema, {provider:'claude'});
  const plan = (text: string) => batchPlan(text, [create(SnippetSchema,{key:'pause',body:'/stop'})], [codex,claude]);
  const compact = plan('/compact');
  assert.equal(compact.kind,'compact');
  assert.equal(batchOperation(compact,codex)?.case,'compactContext');
  assert.deepEqual(batchOperation(compact,claude),{case:'message',value:{text:'/compact',attachments:[]}});
  assert.equal(plan('/interrupt').kind,'stop');
  assert.equal(plan('/stop now').kind,'invalid');
  assert.equal(plan('/model').kind,'invalid');
  assert.equal(batchPlan('/compact',[],[create(SessionSchema,{provider:'other'})]).kind,'invalid');
  assert.deepEqual(plan('/snippet:pause'),{kind:'snippet',text:'/stop'});
  assert.deepEqual(plan('/agent:review-pr 42'),{kind:'provider',text:'/review-pr 42'});
  assert.deepEqual(plan('/tmp/path'),{kind:'message',text:'/tmp/path'});
});

test('close others only from a live coding chat and an explicit line outside examples', () => {
  const chat = create(SessionSchema, {id:'self',collectionId:'workspace',purpose:'coding'});
  assert.ok(canCloseFrom(chat));
  for (const changes of [{closed:true},{archivedAtUnixMillis:1n},{purpose:'reviewer'},{historical:true},{recoveryRequired:true}]) {
    assert.equal(canCloseFrom({...chat,...changes}), false);
  }
  const line = 'Review closing other conversations';
  assert.ok(closeOthersLine('Next\n' + line));
  assert.ok(!closeOthersLine('> ' + line));
  assert.ok(!closeOthersLine('~~~text\n' + line + '\n~~~'));
  assert.ok(!closeOthersLine('````\n```\n' + line));
});

test('large groups process every chat in order without starting all requests together', async () => {
  const ids = Array.from({length: 60}, (_, i) => i);
  let active = 0, peak = 0;
  const result = await forConversations(ids, async id => {
    peak = Math.max(peak, ++active);
    await Promise.resolve();
    active--;
    return id;
  });
  assert.deepEqual(result, ids);
  assert.ok(peak > 1 && peak <= 6);
});
