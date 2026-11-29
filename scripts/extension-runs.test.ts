import {test} from 'node:test';import assert from 'node:assert/strict';
import {runOutcome} from '../packages/surfaces/src/extension-run-model';
import {listedTerminals,openHidden,unhide} from '../packages/surfaces/src/hidden-terminals';

const status={done:false,error:'',signal:'',exitCode:undefined,commandEnds:2n,lastCommandStatus:0};
test('a run ends with its program, and says how',()=>{
 assert.equal(runOutcome(status,2n),undefined,'still running');
 assert.deepEqual(runOutcome({...status,done:true,exitCode:0},2n),{state:'done'});
 assert.deepEqual(runOutcome({...status,done:true,exitCode:3},2n),{state:'failed',problem:'Exit code 3'});
 assert.deepEqual(runOutcome({...status,done:true,signal:'SIGKILL'},2n),{state:'failed',problem:'Ended by SIGKILL'});
 assert.equal(runOutcome({...status,done:true},2n)?.state,'failed','an unknown end is never a success');
 // The program replaces its shell: a prompt again means it never started.
 assert.deepEqual(runOutcome({...status,commandEnds:3n,lastCommandStatus:127},2n),{state:'failed',problem:'It could not start (exit code 127)'});});
test('a hidden terminal is never listed, even when the Runner lists it before its id is known',async()=>{
 let opened!:(value:{id:string})=>void;
 const opening=openHidden('w',()=>new Promise<{id:string}>(resolve=>{opened=resolve;}));
 const listing=listedTerminals('w',[{id:'mine'},{id:'run'}]);
 opened({id:'run'});await opening;
 assert.deepEqual(await listing,[{id:'mine'}]);
 unhide('run');assert.deepEqual(await listedTerminals('w',[{id:'mine'},{id:'run'}]),[{id:'mine'},{id:'run'}]);
 await assert.rejects(openHidden('w',()=>Promise.reject(new Error('no'))));
 assert.deepEqual(await listedTerminals('w',[{id:'mine'}]),[{id:'mine'}],'a failed open holds up nothing');});
