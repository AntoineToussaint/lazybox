import { test } from 'node:test';
import assert from 'node:assert/strict';
import type { DeliveryOutcome } from '@lazybox/protocol';
import { blocking, deliveryOutcomeMarkdown, evidenceLine, headline, resolved, specName, summary } from '../packages/surfaces/src/delivery-model.ts';

import { Code, ConnectError } from '@lazybox/client-core';
import { comparisonSnapshot, currentResult, sharedSpec, startPair } from '../packages/surfaces/src/comparison.ts';

const criterion = (id: string, state: string, required = true, evidence: object[] = []) => ({ id, expected: `${id} works`, required, state, evidence });
const outcome = (fields: object) => ({ contract: { artifactId: 'spec-catalog', version: 3, digest: 'd', schema: 'spec.v2', criteria: [] }, attempt: 'a', conversationId: 'c', missionId: '', taskId: '', current: 'candidate:2', decision: '', candidates: [], ...fields }) as unknown as DeliveryOutcome;

test('a summary leads with the verdict on the current files, then what blocks it, worst first', () => {
  const o = outcome({ candidates: [{ candidate: 'candidate:2', current: true, verdict: 'blocked', criteria: [criterion('storage', 'passed'), criterion('api', 'unrun'), criterion('generate', 'blocked'), criterion('docs', 'failed', false)] }] });
  assert.equal(summary(o), 'Blocked · generate blocked, api not run');
  assert.deepEqual(blocking(headline(o)!).map(c => c.id), ['generate', 'api']);
});

test('acceptance and stale files are said beside the verdict, never instead of it', () => {
  const o = outcome({ decision: 'accepted', candidates: [{ candidate: 'candidate:1', current: false, verdict: 'failed', criteria: [criterion('api', 'failed')] }] });
  assert.equal(summary(o), 'Failing · api failed · on earlier files · you accepted it');
  assert.equal(summary(outcome({})), 'Nothing checked yet');
});

test('evidence says what each observation proved, and a failure a later check resolved is marked', () => {
  const failed = { id: 'run:e/1', source: 'command', reference: 'run:e/1', commandId: '1', exitCode: 1, assertion: 'failed', prerequisite: '', state: 'failed', output: 'unavailable' };
  const passed = { ...failed, id: 'run:e/2', exitCode: 0, assertion: 'passed', state: 'passed', output: 'available' };
  const c = criterion('api', 'passed', true, [failed, passed]) as never;
  assert.equal(evidenceLine(failed as never), 'failed · check · exit 1 · output no longer kept');
  assert.equal(evidenceLine({ ...failed, prerequisite: 'passed', assertion: '', state: 'unverified', exitCode: 0, output: '' } as never), 'unverified · prerequisite met · exit 0');
  assert.equal(evidenceLine({ ...passed, source: 'review', exitCode: undefined } as never), 'passed · review');
  assert.equal(evidenceLine({ ...passed, title: 'go test ./api' } as never), 'go test ./api · passed · check · exit 0');
  assert.equal(specName({ title: 'Catalog', artifactId: 'spec-catalog', version: 3 }), '“Catalog” v3');
  assert.equal(specName({ artifactId: 'spec-catalog', version: 3 }), 'spec spec-catalog v3');
  assert.equal(resolved(c, 0), true);
  assert.equal(resolved(c, 1), false);
});

test('a published verdict snapshot reads as a document per candidate', () => {
  const md = deliveryOutcomeMarkdown({ schema: 'delivery-outcome.v1', contract: { artifact: 'spec-catalog', version: 3 }, subject: { conversation: 'c', mission: 'm', task: 't' }, decision: 'accepted',
    candidates: [{ candidate: 'candidate:abcdef1234', current: true, verdict: 'blocked', criteria: [{ id: 'api', expected: 'reads | writes', required: true, state: 'unrun' }, { id: 'generate', expected: 'exists', required: false, state: 'blocked', evidence: [{ reference: 'run:e/1', source: 'command', state: 'blocked', exitCode: 1, output: 'unavailable' }] }] }] });
  const titled = deliveryOutcomeMarkdown({ schema: 'delivery-outcome.v1', contract: { artifact: 'spec-catalog', title: 'Catalog', version: 3 }, subject: { conversation: 'c' },
    candidates: [{ candidate: 'candidate:1', current: true, verdict: 'passed', criteria: [{ id: 'api', expected: 'reads', required: true, state: 'passed', evidence: [{ reference: 'run:e/2', title: 'go test ./api', source: 'command', state: 'passed', exitCode: 0 }] }] }] });
  assert.match(titled, /^Checked against “Catalog” v3/);
  assert.match(titled, /passed “go test \.\/api” \(exit 0\)/);
  assert.match(md, /^Checked against spec spec-catalog v3 · Mission task t/);
  assert.match(md, /\*\*Decision:\*\* accepted\. The technical verdict below is unchanged\./);
  assert.match(md, /## Blocked on the workspace files when published \(abcdef12\)/);
  assert.match(md, /\| \*\*api\*\*: reads \\\| writes \| not run \| — \|/);
  assert.match(md, /\| \*\*generate\*\* \(optional\): exists \| blocked \| blocked run:e\/1 \(exit 1\), output no longer kept \|/);
});

test('comparison requires matching spec contents and the current candidate', () => {
  const spec = { digest: 'abc', criteria: [criterion('api', 'passed')] };
  const a = outcome({ contract: spec, candidates: [{ current: true, candidate: 'old' }] });
  assert.equal(sharedSpec(a, outcome({ contract: { ...spec, digest: 'xyz' } })), undefined);
  assert.equal(sharedSpec(a, outcome({ contract: { ...spec, artifactId: 'another' } })), spec);
  assert.equal(currentResult(a), undefined);
});

test('a partial binding never starts either implementation, and a retry preserves the first binding', async () => {
  const pair = ['a','b'].map(id => ({ id, collectionId: id, status: 'done', pending: [] }));
  let saved = 0, sent = 0, bound = false;
  const api = {
    getSession: ({ sessionId }: {sessionId: string}) => ({ session: pair.find(s => s.id === sessionId) }),
    getDeliveryOutcome: ({ sessionId }: {sessionId: string}) => {
      if (bound && sessionId === 'a') return outcome({});
      throw new ConnectError('no delivery contract', Code.FailedPrecondition);
    },
    putArtifact: () => ({ id: String(++saved), contentVersion: 1 }),
    bindDelivery: ({ sessionId }: {sessionId: string}) => {
      if (sessionId === 'b') throw new Error('save failed');
      bound = true;
      return { digest: 'd' };
    },
    apply: () => sent++,
  };
  const run = () => startPair(api as never, pair as never, 'Implement', ['Compiles']);
  await assert.rejects(run, /A confirmed.*B unconfirmed.*save failed/);
  await assert.rejects(run, /already has a spec/);
  assert.equal(saved, 2);
  assert.equal(sent, 0);
});

test('a failed receipt identifies the affected side without resending the other brief', async () => {
  const pair = ['a', 'b'].map(id => ({ id, collectionId: id, status: 'done', pending: [] }));
  const bound = new Set<string>(), sent: string[] = [];
  const api = {
    getSession: ({ sessionId }: {sessionId: string}) => ({ session: pair.find(s => s.id === sessionId) }),
    getDeliveryOutcome: ({ sessionId }: {sessionId: string}) => {
      if (bound.has(sessionId)) return outcome({});
      throw new ConnectError('no delivery contract', Code.FailedPrecondition);
    },
    putArtifact: () => ({ id: 'doc', contentVersion: 1 }),
    bindDelivery: ({ sessionId }: {sessionId: string}) => {
      bound.add(sessionId);
      return { digest: 'd' };
    },
    apply: ({ sessionId }: {sessionId: string}) => {
      sent.push(sessionId);
      return { delivery: sessionId === 'b' ? 'failed' : 'sent' };
    },
  };
  await assert.rejects(startPair(api as never, pair as never, 'Implement', ['Compiles']), /A confirmed.*B unconfirmed.*Message delivery failed/);
  assert.deepEqual(sent, ['a','b']);
});

test('comparison snapshot scopes usage and preserves unknown and partial results independently', async () => {
  const session = { collectionId: 'project', conversationId: 'c1', agents: [{id:'root',turnStartedAtUnixMillis:1000n,turnEndedAtUnixMillis:31000n}] };
  const api = {
    getTelemetry: async (query: unknown) => {
      assert.deepEqual(query, { conversation: 'c1' });
      return { groups: [{nanos: 0n, incomplete: 0n, unpriced: 0n}] };
    },
    listReviewComments: async () => { throw new Error('unavailable'); },
    listWorkspaceChanges: async () => ({repositories:[{member:'app', files:[{path:'a.ts'}], committed:[], truncated:true}]}),
  };
  const snapshot = await comparisonSnapshot(api as never, session as never, new AbortController().signal);
  assert.deepEqual(snapshot, {files:['app/a.ts'],incomplete:true,comments:undefined,cost:'$0',duration:'30s',scope:'Conversation'});
});

import { completion, readChecklist } from '../packages/surfaces/src/completion.ts';
import { create } from '@bufbuild/protobuf';
import { SessionSchema, type ItemLink } from '@lazybox/protocol';

const chat = create(SessionSchema, {id:'s', collectionId:'w', conversationId:'chat'});
const finished = {session:chat, tasks:[{text:'Publish release',status:'done' as const}], commands:0, running:false,
  stale:false, unavailable:false, delivery:null, trackingError:false, links:[]};
test('a follow-up changes the verdict without adding a checklist row', () => {
  const tasks = Array.from({length:7}, (_,i) => ({text:'Outcome '+i,status:'done' as const}));
  const stale = completion({...finished, tasks, stale:true});
  assert.deepEqual(stale.steps.map(step => step.text), tasks.map(task => task.text));
  assert.equal(stale.count, 7);
  assert.equal(stale.label, 'Unconfirmed');
  assert.equal(stale.canContinue, false);
  assert.equal(completion({...finished, tasks}).label, 'Done');
});

test('a finished turn, missing evidence or older work cannot complete a new request', () => {
  assert.equal(completion(finished).label, 'Done');
  for (const change of [{running:true},{background:1},{stale:true},{commands:1},{commands:undefined},{tasks:undefined},
    {unavailable:true},{delivery:undefined},{delivery:outcome({candidates:[{current:false,verdict:'passed',criteria:[]}]})},
    {delivery:outcome({decision:'rejected',candidates:[{current:true,verdict:'passed',criteria:[]}]})}]) {
    assert.notEqual(completion({...finished,...change}).label, 'Done');
  }
  assert.throws(() => readChecklist('{"schema":"todo-list.v1","items":[]}'));
  assert.equal(completion({...finished, tasks:[{text:'You: Rebuild CLI',status:'todo'}]}).hint,'Rebuild CLI');
});

test('merge requires the exact tracked repository and PR, even with green CI and a checked box', () => {
  const link = (key:string,category:string) => ({collectionId:'w',sessionId:'s',item:{ref:{key,provider:'github'},state:{category},pullRequest:{checks:'success',mergeable:true}}}) as unknown as ItemLink;
  const work = {...finished,tasks:[{text:'Merge org/cli#1473',status:'done' as const}]};
  const merged = link('org/cli#1473','merged');
  for (const links of [[],[link('org/other#1473','merged')],[link('org/cli#1473','closed')],[link('org/cli#1473','open')],[{...merged,collectionId:'other'}]]) {
    assert.notEqual(completion({...work,links}).label,'Done');
  }
  assert.equal(completion({...work,links:[merged]}).label,'Done');
  const supervised = (version:number, verifiedRows:string[], paused=false) => completion({...work,links:[merged],
    session:create(SessionSchema,{collectionId:'w',checklistProgress:{artifactId:'a',version:2},
      followThrough:{enabled:!paused,state:paused?'paused':'waiting',artifactId:'a',version,verifiedRows}})});
  assert.equal(supervised(1,[work.tasks[0].text]).label,'Unconfirmed');
  assert.equal(supervised(2,[]).label,'Unconfirmed');
  assert.equal(supervised(2,[],true).label,'Unconfirmed');
  assert.match(supervised(2,[],true).hint,/not rechecked while paused/);
  assert.equal(supervised(2,[work.tasks[0].text]).label,'Done');
  assert.notEqual(completion({...work,links:[merged],trackingError:true}).label,'Done');
});

test('checked CI goals distinguish missing, pending and failed checks even after merge', () => {
  const tasks = [{text:'Checks pass on org/cli#1473', status:'done' as const}];
  const ci = (checks:string) => completion({...finished,tasks,links:[{collectionId:'w',item:{
    ref:{key:'org/cli#1473',provider:'github'},state:{category:'merged'},pullRequest:{checks}
  }} as unknown as ItemLink]});
  assert.equal(ci('none').label, 'Unconfirmed');
  assert.equal(ci('pending').label, 'Waiting');
  assert.equal(ci('failure').label, 'Blocked');
  assert.match(ci('failure').hint, /Checks failed/);
  assert.equal(ci('success').label, 'Done');
  assert.equal(completion({...finished,tasks}).label, 'Unconfirmed');
});

test('a manual decision leaves independent work resumable without granting approval', () => {
  const tasks = [{text:'You: Decide whether to rename public packages', status:'todo' as const},
    {text:'Finish the requested local changes', status:'todo' as const}];
  const work = {...finished, tasks};
  assert.equal(completion(work).canContinue, true);
  assert.equal(completion({...work,tasks:tasks.slice(0,1)}).canContinue, false);
  for (const change of [{running:true},{background:1},{commands:1},{commands:undefined},{unavailable:true},
    {stale:true},{session:create(SessionSchema,{status:'waiting_approval'})},{session:create(SessionSchema,{status:'failed'})}]) {
    assert.equal(completion({...work,...change}).canContinue, false);
  }
});

test('without a checklist the bar never invents outcomes or treats a merge as completion', () => {
  const missing = {...finished, tasks:undefined};
  const idle = completion(missing);
  assert.deepEqual(idle.steps, []);
  assert.equal(idle.label, 'Unconfirmed');
  assert.equal(idle.canContinue, false);
  assert.equal(completion({...missing,running:true}).hint, 'No checklist yet');
  const merged = {collectionId:'w',sessionId:'s',role:'delivers',item:{ref:{key:'org/cli#8',provider:'github'},state:{category:'merged'},pullRequest:{checks:'success'}}} as unknown as ItemLink;
  const pr = completion({...missing,links:[merged]});
  assert.equal(pr.steps.length,1);
  assert.equal(pr.label,'Unconfirmed');
  assert.match(pr.hint,/merged/i);
  assert.equal(completion({...missing,links:[{...merged,role:'mentions'}]}).steps.length,0);
});

import { currentPlan, type ToolEntry } from '../packages/surfaces/src/tool-lines.ts';
test('plan fallback is request-scoped, tracks both providers and never certifies delivery', () => {
  const request = {type:'operation_accepted'};
  const plan = (input:ToolEntry['input'],name='update_plan') => ({type:'tools',tools:[{id:'plan',name,status:'completed' as const,input}]});
  const codex = plan({plan:[{step:'Add API',status:'completed'}, {step:'Check consumers',status:'in_progress'}]});
  const claude = plan({todos:[{content:'Check consumers',status:'completed'}]}, 'TodoWrite');
  const steps = currentPlan([request,codex,{...request,origin:{kind:'command_finished'}}]);
  assert.deepEqual(steps,[{text:'Add API',done:true},{text:'Check consumers',done:false}]);
  assert.deepEqual(currentPlan([request,codex,request]),[]);
  assert.deepEqual(currentPlan([request,codex,plan({plan:[]})]),[]);
  const done = currentPlan([request,codex,claude]);
  assert.deepEqual(done,[{text:'Check consumers',done:true}]);
  assert.equal(completion({...finished,tasks:undefined,plan:done}).label,'Unconfirmed');
  assert.equal(completion({...finished,tasks:undefined,plan:steps,running:true}).hint,'Check consumers');
  assert.deepEqual(completion({...finished,plan:steps}).steps.map(s=>s.text),['Publish release']);
});

test('a manual prerequisite holds only dependent rows, including self-reported results', () => {
  const result = completion({...finished, tasks:[
    {id:'publish',text:'Publish',status:'done',dependsOn:['permission']},
    {id:'permission',owner:'you',text:'Confirm destination',status:'todo'},
    {id:'verify',text:'Run tests',status:'todo'},
  ]});
  assert.equal(result.steps[0].pending,true);
  assert.equal(result.count,0);
  assert.equal(result.label,'Needs you');
  assert.equal(result.canContinue,true);
});

test('a completed checklist cannot turn queued, waiting or unknown work into delivery', () => {
  const result = completion({...finished,commands:2,queuedCommands:1});
  assert.equal(result.hint,'1 command running · 1 command queued');
  assert.equal(completion({...finished,commands:1,queuedCommands:1}).label,'Queued');
  for (const [state,label] of [['working','Working'],['waiting','Waiting'],['unknown','Unconfirmed']]) {
    assert.equal(completion({...finished,session:create(SessionSchema,{work:{state}})}).label,label);
  }
});
