// Fixture only: a conversation started before Lazybox gained something hears
// of it with the person's next message (runner/briefing.go), and the person
// sees that as one quiet event, never as their own words: an icon and "Lazybox
// told Claude about new features", before their message, opened (by mouse or
// keyboard) to exactly what the agent received. Screenshots:
// .cache/briefing-updates-*.png, in dark and light.
import {testViteCache} from './fixtures/vite-cache.mjs';
import {createServer} from './fixtures/vite-cache.mjs';import react from '@vitejs/plugin-react';import {webkit,chromium,expect} from './fixtures/playwright.mjs';import {fileURLToPath} from 'node:url';import {mkdir} from 'node:fs/promises';import assert from 'node:assert/strict';import {startRunnerFixture} from './fixtures/runner-ui.mjs';
import { collectPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';

import { reviewShot } from './fixtures/review-shot.mjs';
const f=await startRunnerFixture();
f.runnerSettings.structuredMemory="auto";
const DELTA='[Lazybox] Since this conversation started, Lazybox added or changed the following; everything else you were told still holds.\n- Start another conversation with any agent (Claude, Codex, …) when the person asks: `lazybox conversation new --provider P --title T --brief-artifact ID` (or `--brief "…"`), which the person approves in one click. Your own sub-agent tool only starts copies of yourself, and switching this conversation\'s subscription never changes its provider.';
Object.assign(f.sessions[0],{title:'Port the parser',provider:'claude',model:'claude-sonnet-4-6',modelReported:true,status:'ready',busy:false,agents:[{id:'root',status:'ready'}],instructionsPending:true,briefingUpdate:DELTA});
f.sessions.push({...f.sessions[0],id:'other-chat',title:'New conversation',instructionsPending:false,briefingUpdate:''});
f.openEvents('other-chat');
const ch=f.openEvents('alpha-session');
ch.push({type:'operation_accepted',text:'Port the parser to the new AST.',operationId:'p1'});
ch.push({type:'turn_started'});
ch.push({type:'message_delta',text:'The parser is ported.'});
ch.push({type:'turn_ended'});

const server=await createServer({...testViteCache(import.meta.url),configFile:false,logLevel:'error',root:fileURLToPath(new URL('../apps/web',import.meta.url)),plugins:[react()],server:{host:'127.0.0.1',port:0,proxy:{'/lazybox.bench.v1.RunnerService/':{target:f.url}}}});let browser;
try{
 await server.listen();await mkdir('.cache',{recursive:true});browser=await (process.env.TEST_CHROMIUM?chromium:webkit).launch();
 const page=await browser.newPage({viewport:{width:1280,height:900},colorScheme:'dark'});page.setDefaultTimeout(15000);
 const errors=[];await collectPageErrors(page, errors);
 await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&collection=alpha&session=alpha-session#token=${f.token}`);
 const chat=page.locator('.embedded-chat:visible').first(),messages=chat.locator('.messages:visible');
 await expect(messages).toContainText('The parser is ported.');
 await expect(chat.getByRole('status').filter({hasText:'Instructions updated'}),'pending until the next message').toBeVisible();
 await expect(messages.locator('.system-event')).toHaveCount(0);

 // ── The person's next message carries the update.
 const composer=chat.getByRole('textbox',{name:'Message',exact:true});
 await composer.fill('Continue this with Codex.');await composer.press('Enter');
 await expect.poll(()=>f.mutations.filter(m=>m.method==='Apply'&&m.body.message).length).toBe(1);
 const update=messages.locator('.system-event[data-kind=briefing_update]');
 await expect(update).toHaveCount(1);
 await expect(update.locator('.system-event-text')).toHaveText('Lazybox told Claude about new features');
 await expect(update).toHaveAttribute('data-tone','muted');
 // Never the person's words: theirs is the one bubble, and the update is not in any.
 const yours=messages.locator('article.message.operation_accepted');
 await expect(yours).toHaveCount(2);
 await expect(yours.filter({hasText:'Continue this with Codex.'})).toHaveCount(1);
 await expect(yours.filter({hasText:'[Lazybox]'})).toHaveCount(0);
 await expect(messages).not.toContainText('Since this conversation started');
 // One line, quiet, just before the message it went with.
 {const box=await update.locator('.system-event-line').boundingBox();assert.ok(box.height<=30,`the update is one line (${box.height}px)`);}
 const order=await messages.evaluate(root=>[...root.querySelectorAll('.system-event[data-kind=briefing_update], article.message.operation_accepted')].map(n=>n.matches('.system-event')?'update':n.textContent.includes('Continue this with Codex.')?'next':'first'));
 assert.deepEqual(order,['first','update','next'],'the update sits before the message it went with');
 await reviewShot(page, {path:'.cache/briefing-updates-line-dark.png'});

 // ── It opens to exactly what the agent received, and closes, by mouse or keyboard.
 const toggle=update.locator('.system-event-toggle');
 await expect(toggle).toHaveAttribute('aria-expanded','false');
 await toggle.click();
 await expect(toggle).toHaveAttribute('aria-expanded','true');
 const body=update.locator('.system-event-body');
 await expect(body).toContainText('What Lazybox told Claude');
 await expect(body.locator('.system-event-text-sent')).toHaveText(DELTA);
 await reviewShot(page, {path:'.cache/briefing-updates-open-dark.png'});
 await page.emulateMedia({colorScheme:'light'});
 await reviewShot(page, {path:'.cache/briefing-updates-open-light.png'});
 await toggle.focus();await page.keyboard.press('Enter');
 await expect(body).toHaveCount(0);
 await expect(toggle,'it opens and closes from the keyboard').toBeFocused();
 await page.keyboard.press('Enter');
 await expect(update.locator('.system-event-body')).toBeVisible();
 await page.keyboard.press('Enter');

 // ── Never in the prompts the person can recall.
 await composer.focus();await page.keyboard.press('ArrowUp');
 await expect(composer).toHaveValue('Continue this with Codex.');
 await composer.fill('');

 // ── Said once: the next message goes without it.
 await composer.fill('And keep the tests green.');await composer.press('Enter');
 await expect.poll(()=>f.mutations.filter(m=>m.method==='Apply'&&m.body.message).length).toBe(2);
 await expect(update).toHaveCount(1);
 // A local preview and a sent excerpt must never look alike.
 for(const mode of ['shadow','recall']){
   const text='Earlier parser task ('+mode+')';
   ch.push({type:'operation_accepted',operationId:mode,text:'Return to the parser.'});
   ch.push({type:'memory_route',operationId:mode,status:'memory_'+mode,text});
   const row=messages.locator('.system-event[data-kind=memory_'+mode+']');
   await expect(row).toContainText(mode==='shadow'?'Nothing was sent to Claude':'Lazybox sent Claude');
   await row.getByRole('button').click();
   await expect(row.locator('.system-event-caption')).toContainText(mode==='shadow'?'Local memory preview':'What Lazybox told Claude');
   await expect(row.locator('pre')).toHaveText(text);
   await expect(yours.filter({hasText:text})).toHaveCount(0);
 }
 for(const [status,verb] of [['task_named','Named this'],['task_started','Started a new'],['task_resumed','Resumed an earlier']]){
   ch.push({type:status==='task_named'?'task_named':'task_session',operationId:status,status,text:'parser migration'});
   const row=messages.locator('.system-event[data-kind='+status+']');
   await expect(row).toContainText(verb+' Claude session');
   await expect(row.locator('.system-event-detail')).toHaveText('parser migration');
 }
 const data=value=>Buffer.from(JSON.stringify(value)).toString('base64');
 ch.push({type:'task_session',status:'task_started',text:'sidebar colors',providerDataJson:data({inferred:true,elapsedMs:231})});
 const picker=chat.getByRole('combobox',{name:'Choose a task for the next message'});
 await expect(picker).toBeEnabled();
 await expect(chat.locator('.task-picker')).toContainText('231 ms');
 await expect(chat.locator('.task-picker')).toContainText('3 switches');
 await chat.locator('.task-picker summary').click();
 await expect(chat.locator('.task-picker')).toContainText('1 automatic choice');
 ch.push({type:'context',providerDataJson:data({used:456,capacity:1000})});
 await expect(chat.locator('.task-picker')).toContainText('456 context tokens');
 const openStats=chat.getByRole('button',{name:'Memory dashboard'});
 await openStats.click();
 const stats=page.getByRole('dialog',{name:'Memory dashboard'});
 await expect(stats).toBeVisible();
 await expect(stats.locator('dd')).toHaveText(['2','231 ms','1','0 / 0']);
 const visits=stats.getByRole('table').locator('tbody tr');
 await expect(visits).toHaveCount(4);
 await expect(visits.first()).toContainText('456');
 await expect(visits.nth(1)).toContainText('Resumed');
 const rating=stats.getByLabel('Rate routing for sidebar colors');
 await rating.selectOption('wrong');
 await expect(stats.locator('dd').last()).toHaveText('1 / 1');
 await stats.getByRole('button',{name:'Close'}).click();
 await openStats.click();
 await expect(rating).toHaveValue('wrong');
 await rating.selectOption('right');
 await expect(stats.locator('dd').last()).toHaveText('0 / 1');
 await page.keyboard.press('Escape');
 await expect(stats).toHaveCount(0);
 await composer.fill('Keep this draft.');
 await picker.selectOption('parser migration');
 await expect(composer).toHaveValue('Task: parser migration\nKeep this draft.');
 await picker.selectOption('sidebar colors');
 await expect(composer).toHaveValue('Task: sidebar colors\nKeep this draft.');
 assert.equal(f.mutations.filter(m=>m.method==='Apply'&&m.body.message).length,2);
 // Publish only the reviewed note. A fresh client with a different chat
 // can inspect a saved revision, but inserting it never sends a message.
 const memory=chat.getByRole('button',{name:/^Task memory/});
 await memory.click();
 const dialog=page.getByRole('dialog',{name:'Workspace task memory'});
 const note=dialog.getByRole('textbox');
 await expect(note).toHaveValue('');
 await note.fill('Selection uses the theme palette.');
 await dialog.getByRole('button',{name:'Publish to workspace'}).click();
 await expect(dialog).toHaveCount(0);
 await expect(memory).toContainText('1');
 const saved=f.mutations.findLast(m=>m.method==='PutArtifact').body;
 assert.equal(saved.content,'Selection uses the theme palette.');
 assert.equal(saved.title,'Task memory · sidebar colors');
 assert.equal(saved.collectionId,'alpha');
 const reader=await browser.newPage({viewport:{width:1024,height:800}});
 await collectPageErrors(reader,errors);
 await reader.goto(`http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&collection=alpha&session=other-chat#token=${f.token}`);
 const second=reader.locator('.embedded-chat:visible').first();
 await second.getByRole('button',{name:/^Task memory/}).click();
 const preview=reader.getByRole('dialog',{name:'Workspace task memory'});
 await expect(preview.getByRole('textbox')).toHaveValue(saved.content);
 await memory.click();
 await expect(note).toHaveValue(saved.content);
 await note.fill('Use the new palette.');
 await dialog.getByRole('button',{name:'Publish new version'}).click();
 await expect(dialog).toHaveCount(0);
 assert.equal(f.mutations.findLast(m=>m.method==='PutArtifact').body.expectedVersion,1);
 await preview.getByRole('button',{name:'Add saved version to draft'}).click();
 const draft=second.getByRole('textbox',{name:'Message',exact:true});
 await expect(draft).toHaveValue(/"version":1.*Selection uses the theme palette/);
 assert.equal(f.mutations.filter(m=>m.method==='Apply'&&m.body.message).length,2);
 await reader.close();
 f.runnerSettings.structuredMemory='off';
 await page.evaluate(()=>window.dispatchEvent(new Event('lazybox-settings-saved')));
 await expect(picker).toHaveCount(0);
 await drainPageErrors(errors);assert.deepEqual(errors,[]);
 console.log('briefing updates: one quiet event before the message it went with, opened to what the agent received');
}finally{await browser?.close();await server.close();await f.close();}
