// A Runner briefly out of reach (restarting, starved by a loaded machine)
// against an explicitly fake Runner: the window says Reconnecting in its
// header and nothing else. No red alert, no transport words ("Runner
// unreachable: error sending request for url …"), no lost message: one sent
// during the blip is delivered once the Runner answers, with the same
// operation id, exactly once.
import {testViteCache} from './fixtures/vite-cache.mjs';
import {createServer} from './fixtures/vite-cache.mjs';
import react from '@vitejs/plugin-react';
import {chromium, webkit, expect} from './fixtures/playwright.mjs';
import {fileURLToPath} from 'node:url';
import assert from 'node:assert/strict';
import {startRunnerFixture} from './fixtures/runner-ui.mjs';
import {collectPageErrors, drainPageErrors} from './fixtures/page-errors.mjs';

const fixture=await startRunnerFixture();
const server=await createServer({...testViteCache(import.meta.url),configFile:false,root:fileURLToPath(new URL('../apps/web',import.meta.url)),plugins:[react()],server:{host:'127.0.0.1',port:0,proxy:{'/lazybox.bench.v1.RunnerService/':{target:fixture.url}}}});
let browser;
const RAW=/Runner unreachable|ConnectError|error sending request|\[unavailable\]|Fixture Runner is restarting/;
try {
 await server.listen();browser=await (process.env.TEST_WEBKIT?webkit:chromium).launch();
 const page=await browser.newPage({viewport:{width:1440,height:900}});
 const errors=await collectPageErrors(page);
 // Every Apply the window sends, refused or not: a resend must carry the same operation id.
 const applies=[];
 page.on('request',request=>{if(request.url().endsWith('/Apply')){try{applies.push(request.postDataJSON());}catch{/* a binary body */}}});
 await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/?view=workspace&collection=alpha&session=alpha-session#token=${fixture.token}`);
 const composer=page.locator('.panel-chat').getByRole('textbox',{name:'Message',exact:true});
 await expect(composer).toBeVisible();
 const indicator=page.locator('.workspace-header .runner-indicator');
 await expect(indicator).toContainText('Connected');

 // The Runner goes away for a few seconds: the header says Reconnecting, nothing else does.
 fixture.runner.down=true;
 await expect(indicator).toContainText('Reconnecting',{timeout:15000});
 await expect(page.getByRole('alert').filter({hasText:RAW})).toHaveCount(0);
 await expect(page.locator('body')).not.toContainText(RAW);
 assert.equal(await page.locator('.panel-chat [role="alert"]').count(),0,'a short blip raised a red alert in the conversation');
 fixture.runner.down=false;
 await expect(indicator).toContainText('Connected',{timeout:15000});
 await expect(page.locator('.panel-chat [role="alert"]')).toHaveCount(0);

 // A send whose connection is reset (the Runner answered nothing) is sent
 // again once it answers, under the same operation id, and delivered once.
 let reset=false;
 await page.route('**/Apply',async route=>{
  if(!reset&&route.request().postDataJSON()?.message?.text==='sent during the blip'){reset=true;await route.abort('connectionreset');return;}
  await route.continue();
 });
 await composer.fill('sent during the blip');await composer.press('Enter');
 await expect.poll(()=>fixture.mutations.filter(m=>m.method==='Apply'&&m.body.message?.text==='sent during the blip').length,{message:'the message whose connection was reset was not delivered once',timeout:15000}).toBe(1);
 assert.ok(reset,'the first send was not reset');
 const ids=new Set(applies.filter(body=>body.message?.text==='sent during the blip').map(body=>body.operationId));
 assert.equal(applies.filter(body=>body.message?.text==='sent during the blip').length,2,'the reset send was not sent again');
 assert.equal(ids.size,1,`a resend changed the operation id: ${[...ids]}`);
 await expect(page.locator('.panel-chat [role="alert"]')).toHaveCount(0);
 await expect(page.locator('body')).not.toContainText(RAW);
 await drainPageErrors(errors);assert.equal(errors.length,0,errors.join('\n'));
 console.log('PASS: a short Runner blip is the header\'s Reconnecting only: no red alert, no transport words, a message sent meanwhile delivered once with its operation id. Fake Runner only.');
} finally { await browser?.close(); await server.close(); await fixture.close(); }
