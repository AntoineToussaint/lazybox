import {test} from 'node:test';import assert from 'node:assert/strict';
import {panelRun,runOutcome} from '../packages/surfaces/src/extension-run-model';
import {concealTerminal,listedInTerminalPanel,revealTerminal} from '../packages/surfaces/src/revealed-terminals';

const status={done:false,error:'',signal:'',exitCode:undefined};
test('a run ends with its program, and says how',()=>{
 assert.equal(runOutcome(status),undefined,'still running');
 assert.deepEqual(runOutcome({...status,done:true,exitCode:0}),{state:'done'});
 assert.deepEqual(runOutcome({...status,done:true,exitCode:3}),{state:'failed',problem:'Exit code 3'});
 assert.deepEqual(runOutcome({...status,done:true,signal:'SIGKILL'}),{state:'failed',problem:'Ended by SIGKILL'});
 assert.equal(runOutcome({...status,done:true})?.state,'failed','an unknown end is never a success');});
test('a panel shows its own run: the one running, or else the latest',()=>{
 const at=(run:string,done:boolean,createdAtUnixMillis:bigint)=>({run,done,createdAtUnixMillis});
 const running=at('disk-cleanup/all',false,1n),old=at('disk-cleanup/go',true,2n),latest=at('disk-cleanup/go',true,3n);
 assert.equal(panelRun([at('',false,9n),at('disk-cleanup-two/go',false,9n)],'disk-cleanup'),undefined);
 assert.equal(panelRun([old,latest],'disk-cleanup'),latest);
 assert.equal(panelRun([old,latest,running],'disk-cleanup'),running);});
test('the Terminal panel lists a run only while the person asks for it there',()=>{
 assert.equal(listedInTerminalPanel({id:'shell',run:''}),true);
 assert.equal(listedInTerminalPanel({id:'r',run:'disk-cleanup/go'}),false);
 revealTerminal('r');assert.equal(listedInTerminalPanel({id:'r',run:'disk-cleanup/go'}),true);
 concealTerminal('r');assert.equal(listedInTerminalPanel({id:'r',run:'disk-cleanup/go'}),false);});
