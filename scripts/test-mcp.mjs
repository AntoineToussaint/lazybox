// MCP servers in the UI, against the fake Runner (fixtures/runner-ui.mjs and
// mcp-ui-fake.mjs): Settings → MCP servers lists the servers Lazybox gives
// every agent and the ones found in the person's own Claude Code and Codex
// configuration; a found server is added with one click or all at once; a
// server is added by hand (a program, a URL), edited without its values ever
// shown again, turned off and removed; /mcp in a running conversation shows
// its agent's servers as a card (by where they are configured, with their
// tools, what is wrong, and reconnect, off/on and sign-in); and /mcp where the
// agent cannot list its servers opens the page. No credentials, no inference.
import {testViteCache} from './fixtures/vite-cache.mjs';
import {createServer} from './fixtures/vite-cache.mjs';import react from '@vitejs/plugin-react';import {chromium,expect} from './fixtures/playwright.mjs';import {fileURLToPath} from 'node:url';import assert from 'node:assert/strict';import {mkdir} from 'node:fs/promises';
import {startRunnerFixture} from './fixtures/runner-ui.mjs';
import { collectPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';

import { reviewShot } from './fixtures/review-shot.mjs';
const fixture=await startRunnerFixture();
fixture.acp.install('gemini','0.68.0');
const collection=fixture.collections[0],root=collection.root;
const claudeFile='/Users/fixture/.claude.json',codexFile='/Users/fixture/.codex/config.toml';
fixture.mcp.discover({name:'devbox',source:'claude',file:claudeFile,transport:'stdio',command:'devbox-mcp',args:['--stdio'],env:{DEVBOX_TOKEN:'claude-secret-123'}});
fixture.mcp.discover({name:'tracker',source:'claude',file:claudeFile,project:'/Users/fixture/work/app',transport:'http',url:'https://tracker.example/mcp',headers:{Authorization:'Bearer header-secret-456'},note:'Its OAuth client settings are not carried over.'});
fixture.mcp.discover({name:'tracker',source:'claude',file:claudeFile,project:'/Users/fixture/work/site',transport:'http',url:'https://tracker.example/mcp'});
fixture.mcp.discover({name:'repl',source:'codex',file:codexFile,transport:'stdio',command:'node_repl',args:[]});
const session={id:'acp-session',collectionId:collection.id,workId:collection.id,profileId:'acp-gemini',provider:'acp:gemini',workingDirectory:root,title:'Gemini at work',
  capabilities:{files:true,images:true,approvals:true,resume:true},permission:'ask',status:'ready',agents:[{id:'root',name:'Main agent',status:'ready'}]};
fixture.sessions.push(session);fixture.openEvents(session.id);
const claude={id:'claude-session',collectionId:collection.id,workId:collection.id,profileId:'claude-default',provider:'claude',workingDirectory:root,title:'Claude at work',model:'claude-opus-5-5',
  capabilities:{files:true,images:true,approvals:true,resume:true,liveModel:true,livePermission:true},permission:'ask',status:'ready',agents:[{id:'root',name:'Main agent',status:'ready'}]};
fixture.sessions.push(claude);const claudeEvents=fixture.openEvents(claude.id);
fixture.mcp.setLive([
  {name:'lazybox',status:'connected',group:'builtin',tools:2,toolNames:['command','review_finding']},
  {name:'tracker',status:'needs-auth',group:'lazybox',tools:0,url:'https://tracker.example',actions:['reconnect','disable'],connectedTools:['create_issue','search']},
  {name:'files',status:'connected',group:'project',tools:2,toolNames:['read','write'],actions:['disable','reconnect']},
  {name:'claude.ai Gmail',status:'needs-auth',group:'claudeai',tools:0,actions:['reconnect','disable']},
  {name:'plugin:vercel:vercel',status:'failed',group:'plugin',tools:0,error:'spawn vercel-mcp ENOENT',actions:['reconnect','disable']},
  {name:'remote',status:'needs-auth',group:'provider',tools:0,url:'https://remote.example',actions:['sign_in']},
]);
const actions=()=>fixture.mutations.filter(m=>m.method==='Apply'&&m.body.mcpServer).map(m=>m.body.mcpServer);
const last=method=>fixture.mutations.findLast(m=>m.method===method)?.body;

let browser;
const server=await createServer({...testViteCache(import.meta.url),configFile:false,root:fileURLToPath(new URL('../apps/web',import.meta.url)),plugins:[react()],server:{host:'127.0.0.1',port:0,proxy:{'/lazybox.bench.v1.RunnerService/':{target:fixture.url}}}});
try{
 await server.listen();browser=await chromium.launch({headless:true});const page=await browser.newPage({viewport:{width:1450,height:1000}});page.setDefaultTimeout(10000);
 const errors=await collectPageErrors(page);
 page.on('dialog',dialog=>void dialog.accept());
 const base=`http://127.0.0.1:${server.httpServer.address().port}`;
 await mkdir('.cache',{recursive:true});

 // ── /mcp in a running conversation: its agent's servers as a card, by where they are configured.
 await page.goto(`${base}/?view=workspace&collection=${collection.id}&session=${claude.id}#token=${fixture.token}`);
 const prompt=page.getByRole('textbox',{name:'Message'});
 await prompt.fill('/mcp');await prompt.press('Enter');
 const card=page.getByRole('region',{name:'MCP servers of this conversation'});
 await expect(card).toHaveCount(1);
 await expect(card).toContainText('6 servers · 2 connected · 4 need you · 4 tools');
 await expect(card.locator('.mcp-card-group')).toHaveText([/^Your MCP servers1\s*tracker\s*needs sign-in/,/^This project \(\.mcp\.json\)1\s*files\s*2 tools/,/^Claude configuration1\s*remote\s*needs sign-in/,/^claude\.ai connectors1\s*claude\.ai Gmail\s*needs sign-in/,/^Plugins1\s*plugin:vercel:vercel\s*failed/,/^Built into Lazybox1\s*lazybox\s*2 tools/]);
 // What is wrong is said, with what to do about it.
 await expect(card.getByRole('group',{name:'Your MCP servers'})).toContainText('Sign in to it in Settings → MCP servers, or give it a token header there.');
 await expect(card.getByRole('group',{name:'claude.ai connectors'})).toContainText('Connect it on claude.ai');
 await expect(card.getByRole('group',{name:'Plugins'})).toContainText('spawn vercel-mcp ENOENT');
 // Lazybox's own tools take no action; a server's tools are one click away.
 await expect(card.getByRole('group',{name:'Built into Lazybox'}).getByRole('button')).toHaveCount(0);
 await card.getByLabel('files: 2 tools').click();
 await expect(card.getByRole('list',{name:'Tools of files'}).getByRole('listitem')).toHaveText(['read','write']);
 await reviewShot(page, {path:'.cache/mcp-card.png'});
 // Off and on again for this conversation: the agent lists again, and the newest list is the one card.
 await card.getByRole('button',{name:'Turn off files'}).click();
 await expect.poll(()=>actions().at(-1)).toEqual({name:'files',action:'disable'});
 await expect(card.getByLabel('files: off')).toBeVisible();
 await expect(card).toHaveCount(1);
 await expect(page.locator('.command-line').filter({hasText:'MCP servers:'})).toHaveCount(0);
 await card.getByRole('button',{name:'Turn on files'}).click();
 await expect(card.getByLabel('files: 2 tools')).toBeVisible();
 // A reconnect that works brings the server's tools.
 await card.getByRole('button',{name:'Reconnect tracker'}).click();
 await expect(card.getByLabel('tracker: 2 tools')).toBeVisible();
 await expect(card).toContainText('6 servers · 3 connected · 3 need you · 6 tools');
 // A sign-in the agent can run: the page to open, then the server connected.
 await card.getByRole('button',{name:'Sign in remote'}).click();
 const signIn=page.locator('.command-line').filter({hasText:'Sign in to remote'});
 await expect(signIn.getByRole('link',{name:'Open the sign-in page'})).toHaveAttribute('href','https://auth.example/authorize?server=remote');
 for(const event of fixture.mcp.signedIn('remote',['ask']))claudeEvents.push(event);
 await expect(page.locator('.command-line').filter({hasText:'Signed in to remote'})).toBeVisible();
 await expect(card.getByLabel('remote: 1 tool')).toBeVisible();
 await expect(card.getByRole('button',{name:'Sign in remote'})).toHaveCount(0);
 // An action the agent refuses is said on the card.
 fixture.mcp.setLive([{name:'stuck',status:'failed',group:'lazybox',tools:0,error:'exited with code 1',actions:['reconnect']}]);
 await card.getByRole('button',{name:'Refresh the MCP servers'}).click();
 await expect(card.getByLabel('stuck: failed')).toBeVisible();
 fixture.mcp.setLive([{name:'stuck',status:'failed',group:'lazybox',tools:0,actions:[]}]);
 await card.getByRole('button',{name:'Reconnect stuck'}).click();
 await expect(card.getByRole('alert')).toContainText('stuck does not take that');
 assert.equal(fixture.mutations.some(m=>m.method==='Apply'&&m.body.message),false,'/mcp or one of its actions was sent to the agent as a message');
 await card.getByRole('button',{name:'Manage…'}).click();
 await expect(page.getByRole('tab',{name:'MCP servers',exact:true})).toHaveAttribute('aria-selected','true');

 // Asked again, the one card moves to the end of the conversation.
 await page.getByRole('navigation',{name:'Pages'}).getByRole('button',{name:'Work',exact:true}).click();
 await prompt.fill('/mcp');await prompt.press('Enter');
 await expect(page.locator('.messages:visible').first().locator(':scope > *').last().getByRole('region',{name:'MCP servers of this conversation'})).toBeVisible();
 await expect(card).toHaveCount(1);

 // ── /mcp where the agent cannot list its servers (an ACP agent) opens the page.
 await page.getByRole('tab',{name:'Gemini at work'}).click();
 const message=page.getByRole('textbox',{name:'Message'});
 await message.fill('/mcp');await message.press('Enter');
 const section=page.getByRole('region',{name:'MCP servers',exact:true});
 await expect(section).toBeVisible();
 await expect(page.getByRole('tab',{name:'MCP servers',exact:true})).toHaveAttribute('aria-selected','true');
 assert.equal(fixture.mutations.some(m=>m.method==='Apply'&&m.body.sessionId===session.id),false,'/mcp was sent to an agent that cannot list its servers');

 // ── Nothing in Lazybox yet; what Claude Code and Codex are configured with is offered.
 await expect(section).toContainText('No MCP servers yet. Add one below, or bring over the ones found on this computer.');
 const managed=section.getByRole('list',{name:'MCP servers in Lazybox'}),found=section.getByRole('list',{name:'MCP servers found on this computer'});
 await expect(managed.getByRole('listitem')).toHaveCount(0);
 await expect(found.getByRole('listitem')).toHaveText([/devbox\s*Claude Code\s*Local program\s*devbox-mcp --stdio\s*Environment: DEVBOX_TOKEN/,/tracker\s*Claude Code · app\s*Remote · HTTP\s*https:\/\/tracker\.example\/mcp\s*Headers: Authorization\s*Its OAuth client settings are not carried over\./,/tracker\s*Claude Code · site.*Same name as above/,/repl\s*Codex\s*Local program\s*node_repl/]);
 await expect(section).toContainText('3 servers are not in Lazybox yet.');
 await expect(page.locator('body')).not.toContainText('claude-secret-123');
 await expect(page.locator('body')).not.toContainText('header-secret-456');
 await reviewShot(page, {path:'.cache/mcp-found.png'});

 // One click brings a server over, with the values the client never saw.
 await found.getByRole('button',{name:'Add devbox from Claude Code to Lazybox'}).click();
 await expect(section.getByRole('status')).toContainText('devbox added. New conversations get it.');
 await expect(managed.getByRole('listitem')).toHaveText([/devbox\s*Local program\s*Every agent\s*On\s*devbox-mcp --stdio\s*Environment: DEVBOX_TOKEN/]);
 await expect(found.getByRole('listitem').first()).toContainText('In Lazybox');
 assert.equal(fixture.mcp.servers.get('devbox').env.DEVBOX_TOKEN,'claude-secret-123');
 // The rest at once: one of each name.
 await section.getByRole('button',{name:'Add all 2'}).click();
 await expect(section.getByRole('status')).toContainText('2 servers added.');
 await expect(managed.getByRole('listitem')).toHaveText([/devbox/,/repl/,/tracker\s*Remote · HTTP\s*Every agent\s*On\s*https:\/\/tracker\.example\/mcp\s*Headers: Authorization\s*Claude and Codex speak HTTP\./]);
 await expect(found.getByRole('button',{name:/Add .* to Lazybox/})).toHaveCount(0);
 assert.equal(fixture.mutations.filter(m=>m.method==='ImportMcpServer').length,3);

 // ── A server added by hand: what is missing is said, a reserved name refused by the Runner.
 await section.getByRole('button',{name:'Add an MCP server…'}).click();
 const form=section.getByRole('form',{name:'Add an MCP server'});
 await expect(form.getByLabel('Name')).toBeFocused();
 await form.getByRole('button',{name:'Add server'}).click();
 await expect(form.getByRole('alert')).toHaveText('Give the server a name.');
 await form.getByLabel('Name').fill('git hub');
 await expect(form.getByRole('alert')).toContainText('letters, digits, dashes and underscores');
 await form.getByLabel('Name').fill('github');
 await expect(form).toContainText('mcp__github__tool');
 await expect(form.getByRole('alert')).toHaveText('Enter the command that starts the server.');
 await form.getByLabel('Command line').fill('npx -y "@modelcontextprotocol/server github"');
 await form.getByLabel('Environment').fill('GITHUB_TOKEN=secret-value-789\nnot a name=1');
 await expect(form.getByRole('alert')).toContainText('“not a name” is not an environment variable name');
 await form.getByLabel('Environment').fill('GITHUB_TOKEN=secret-value-789');
 await expect(form.getByRole('alert')).toHaveCount(0);
 await form.getByRole('button',{name:'Add server'}).click();
 await expect(section.getByRole('status')).toContainText('github saved. New conversations get it.');
 assert.deepEqual(last('SaveMcpServer'),{name:'github',transport:'stdio',command:'npx',args:['-y','@modelcontextprotocol/server github'],env:[{name:'GITHUB_TOKEN',value:'secret-value-789'}]});
 const github=managed.getByRole('listitem').filter({hasText:'github'});
 await expect(github).toContainText('npx -y "@modelcontextprotocol/server github"');
 await expect(github).toContainText('Environment: GITHUB_TOKEN');
 await expect(page.locator('body')).not.toContainText('secret-value-789');

 // A remote server, with a header; the older SSE transport says who can reach it.
 await section.getByRole('button',{name:'Add an MCP server…'}).click();
 await form.getByLabel('Name').fill('docs');
 await form.getByRole('button',{name:'Remote URL'}).click();
 await form.getByLabel('URL').fill('docs.example/mcp');
 await form.getByRole('button',{name:'Add server'}).click();
 await expect(form.getByRole('alert')).toContainText('starting with https://');
 await form.getByLabel('URL').fill('https://docs.example/sse');
 await form.getByLabel('Transport').selectOption('sse');
 await expect(form).toContainText('Only Claude speaks SSE');
 await form.getByLabel('Headers').fill('Authorization: Bearer docs-secret-000');
 // A remote server can sign in through the browser instead; this one takes a header, so it stays unticked.
 await expect(form.getByRole('checkbox',{name:'Signs in through the browser'})).not.toBeChecked();
 // One list, and each server for the agents it names: this one for Claude and Gemini, not Codex.
 await expect(form.getByRole('radio',{name:'Every agent'})).toBeChecked();
 await form.getByRole('radio',{name:'Only these'}).check();
 const chosen=form.getByRole('group',{name:'Agents given this server'});
 await expect(chosen.getByRole('checkbox')).toHaveCount(3);
 await expect(chosen.getByRole('checkbox',{name:'Claude'})).toBeChecked();
 await chosen.getByRole('checkbox',{name:'Gemini CLI'}).check();
 await form.getByRole('button',{name:'Add server'}).click();
 await expect(section.getByRole('status')).toContainText('docs saved');
 assert.deepEqual(last('SaveMcpServer'),{name:'docs',transport:'sse',url:'https://docs.example/sse',headers:[{name:'Authorization',value:'Bearer docs-secret-000'}],agents:['claude','acp:gemini']});
 await expect(managed.getByRole('listitem').filter({hasText:'docs.example'})).toContainText('Claude and Gemini CLI');
 await expect(managed.getByRole('listitem').filter({hasText:'devbox-mcp'})).toContainText('Every agent');
 await expect(managed.getByRole('listitem').filter({hasText:'docs.example'})).toContainText('Remote · SSE');
 // A new server never replaces one of its name: nothing is sent.
 await section.getByRole('button',{name:'Add an MCP server…'}).click();
 await form.getByLabel('Name').fill('Docs');await form.getByLabel('Command line').fill('x');
 const savesBefore=fixture.mutations.filter(m=>m.method==='SaveMcpServer').length;
 await form.getByRole('button',{name:'Add server'}).click();
 await expect(form.getByRole('alert')).toContainText('already has a server named docs');
 assert.equal(fixture.mutations.filter(m=>m.method==='SaveMcpServer').length,savesBefore,'a clashing name was sent to the Runner');
 await page.keyboard.press('Escape');await expect(form).toHaveCount(0);
 // Lazybox's own names are refused, in the Runner's words.
 await section.getByRole('button',{name:'Add an MCP server…'}).click();
 await form.getByLabel('Name').fill('lazybox_browser');
 await form.getByLabel('Command line').fill('x');
 await form.getByRole('button',{name:'Add server'}).click();
 await expect(form.getByRole('alert')).toContainText('Lazybox’s own tools');
 await page.keyboard.press('Escape');await expect(form).toHaveCount(0);

 // ── Editing: the name is kept, the values are never shown, an empty value keeps the saved one.
 await github.getByRole('button',{name:'Edit github'}).click();
 const edit=section.getByRole('form',{name:'Edit github'});
 await expect(edit.getByLabel('Name')).toBeDisabled();
 await expect(edit.getByLabel('Environment')).toHaveValue('GITHUB_TOKEN=');
 await expect(edit.getByLabel('Command line')).toHaveValue('npx -y "@modelcontextprotocol/server github"');
 // For Codex alone from now on.
 await edit.getByRole('radio',{name:'Only these'}).check();
 // Unticking the last agent gives it to every agent again (the boxes go with it, so this is a click).
 await edit.getByRole('checkbox',{name:'Claude'}).click();await expect(edit.getByRole('radio',{name:'Every agent'})).toBeChecked();
 await edit.getByRole('radio',{name:'Only these'}).check();
 await edit.getByRole('checkbox',{name:'Codex'}).check();await edit.getByRole('checkbox',{name:'Claude'}).uncheck();
 await edit.getByLabel('Command line').fill('github-mcp --stdio');
 await edit.getByRole('button',{name:'Save'}).click();
 await expect(section.getByRole('status')).toContainText('github saved');
 assert.deepEqual(last('SaveMcpServer').env.map(e=>[e.name,e.value||'']),[['GITHUB_TOKEN','']]);
 assert.equal(fixture.mcp.servers.get('github').env.GITHUB_TOKEN,'secret-value-789','an empty value keeps the saved one');
 await expect(github).toContainText('github-mcp --stdio');
 assert.deepEqual(last('SaveMcpServer').agents,['codex']);
 await expect(github).toContainText('Codex only');

 // ── Off for new conversations, on again, and removed.
 const toggle=github.getByRole('switch',{name:'Give github to new agents'});
 await expect(toggle).toBeChecked();
 await toggle.click();
 await expect(section.getByRole('status')).toContainText('github is off for new conversations.');
 await expect(github).toContainText('Off');
 assert.deepEqual(last('SetMcpServerEnabled'),{name:'github'});
 await expect(toggle).not.toBeChecked();
 await reviewShot(page, {path:'.cache/mcp-settings.png'});
 await toggle.click();
 await expect(github).toContainText('On');
 assert.deepEqual(last('SetMcpServerEnabled'),{name:'github',enabled:true});
 await github.getByRole('button',{name:'Remove github'}).click();
 await expect(section.getByRole('status')).toContainText('github removed.');
 await expect(managed.getByRole('listitem')).toHaveText([/devbox/,/docs/,/repl/,/tracker/]);
 assert.equal(fixture.mcp.servers.has('github'),false);

 // ── Services: added once and signed in to by the Runner, for every agent and subscription.
 fixture.mcp.offer({id:'notion',name:'notion',title:'Notion',url:'https://mcp.notion.com/mcp',description:'Pages and databases.',docs:'https://developers.notion.com/docs/mcp'});
 fixture.mcp.offer({id:'github',name:'github',title:'GitHub',url:'https://api.githubcopilot.com/mcp/',description:'Repositories, issues and pull requests.',docs:'https://github.com/github/github-mcp-server',auth:'token',tokenHeader:'Authorization',tokenPrefix:'Bearer '});
 fixture.mcp.offer({id:'linear',name:'linear',title:'Linear',url:'https://mcp.linear.app/mcp',description:'Issues, projects and cycles.'});
 fixture.mcp.account({profileId:'claude-work',label:'Work',connectors:['Notion','Gmail'],listedAt:String(Math.floor(Date.now()/1000)-300)},{connectors:['Notion','Gmail','Linear']});
 fixture.mcp.account({profileId:'claude-home',label:'Home',connectors:[],listedAt:'0'},{error:'Not signed in to claude.ai'});
 fixture.mcp.discover({name:'everywhere',source:'claude',file:claudeFile,transport:'stdio',command:'everywhere-mcp',inUse:true});
 await section.getByRole('button',{name:'Check again'}).click();
 const services=section.getByRole('list',{name:'Services'});
 await expect(services.getByRole('listitem')).toHaveText([/^Notion\s*Browser sign-in\s*Pages and databases\.\s*About its MCP server\s*Add$/,/^GitHub\s*Token\s*Repositories, issues and pull requests\./,/^Linear\s*Browser sign-in/]);
 await expect(services.getByRole('link',{name:'About the Notion MCP server'})).toHaveAttribute('href','https://developers.notion.com/docs/mcp');
 // The claude.ai connectors each subscription has, and the ones Lazybox can give every subscription.
 const connectors=section.getByRole('table',{name:'claude.ai connectors by subscription'});
 await expect(section).toContainText('one missing from a subscription is not available to conversations on it');
 await expect(connectors.getByRole('row')).toHaveText([/Subscription\s*Connectors\s*Listed/,/^Work\s*NotionAdd to Lazybox\s*Gmail\s*Listed 5 min ago$/,/^Home\s*None\s*Never listed$/]);
 // A service that signs in through the browser: added, then signed in from its row.
 await services.getByRole('button',{name:'Add Notion'}).click();
 await expect(section.getByRole('status')).toContainText('Notion added. Sign in to it under In Lazybox.');
 assert.deepEqual(last('AddMcpPreset'),{id:'notion'});
 await expect(services.getByRole('listitem').first()).toContainText('Added');
 await expect(connectors.getByRole('row',{name:/^Work/})).toContainText('NotionIn Lazybox');
 const notion=managed.getByRole('listitem').filter({hasText:'mcp.notion.com'});
 await expect(notion).toContainText('Needs sign-in');
 await page.context().route('https://auth.example/**',route=>route.fulfill({contentType:'text/html',body:'<title>Sign in</title>'}));
 const popup=page.waitForEvent('popup');
 await notion.getByRole('button',{name:'Sign in to notion'}).click();
 assert.equal((await popup).url(),'https://auth.example/authorize?server=notion','the sign-in page was not opened');
 assert.deepEqual(last('StartMcpSignIn'),{name:'notion'});
 await expect(notion).toContainText('Signing in…');
 await expect(notion.getByRole('link',{name:'Open the sign-in page again'})).toHaveAttribute('href','https://auth.example/authorize?server=notion');
 // The page reads the catalog again until the sign-in ends.
 fixture.mcp.signInDone('notion');
 await expect(notion).toContainText('Signed in');
 await expect(notion.getByRole('button',{name:'Sign in to notion'})).toHaveCount(0);
 await reviewShot(page, {path:'.cache/mcp-services.png'});
 await notion.getByRole('button',{name:'Sign out of notion'}).click();
 await expect(section.getByRole('status')).toContainText('Signed out of notion.');
 assert.deepEqual(last('SignOutMcpServer'),{name:'notion'});
 await expect(notion).toContainText('Needs sign-in');
 // A sign-in that fails says why.
 await notion.getByRole('button',{name:'Sign in to notion'}).click();
 await expect(notion).toContainText('Signing in…');
 fixture.mcp.signInDone('notion','the service refused the client');
 await expect(notion.getByRole('note')).toHaveText('The last sign-in failed: the service refused the client');
 // From a browser that is not on the Runner's computer the service's answer never reaches the Runner: the person pastes the address it ended on.
 await notion.getByRole('button',{name:'Sign in to notion'}).click();
 await expect(notion).toContainText('Signing in…');
 const pasteBox=notion.getByLabel('Address your browser ended on for notion');
 await pasteBox.fill('http://127.0.0.1:50123/callback?code=c&state=stale');
 await notion.getByRole('button',{name:'Finish sign-in'}).click();
 await expect(section.getByRole('alert')).toContainText('another sign-in');
 await pasteBox.fill('http://127.0.0.1:50123/callback?code=c&state=current');
 await notion.getByRole('button',{name:'Finish sign-in'}).click();
 await expect(section.getByRole('status')).toContainText('Signed in to notion.');
 assert.deepEqual(last('CompleteMcpSignIn'),{name:'notion',address:'http://127.0.0.1:50123/callback?code=c&state=current'});
 await expect(notion).toContainText('Signed in');
 await notion.getByRole('button',{name:'Sign out of notion'}).click();
 await expect(notion).toContainText('Needs sign-in');
 // A service that takes a token: the token goes in the header the service reads, and is never shown.
 const githubService=services.getByRole('listitem').filter({hasText:'GitHub'});
 await githubService.getByRole('button',{name:'Add GitHub'}).click();
 await expect(section.getByRole('alert')).toHaveText('Paste a GitHub token first.');
 await githubService.getByLabel('GitHub token').fill('ghp_secret-token-321');
 await githubService.getByRole('button',{name:'Add GitHub'}).click();
 await expect(section.getByRole('status')).toContainText('GitHub added. New conversations get it.');
 assert.deepEqual(last('SaveMcpServer'),{name:'github',transport:'http',url:'https://api.githubcopilot.com/mcp/',headers:[{name:'Authorization',value:'Bearer ghp_secret-token-321'}]});
 assert.equal(fixture.mcp.servers.get('github').headers.Authorization,'Bearer ghp_secret-token-321');
 await expect(githubService).toContainText('Added');
 await expect(githubService.getByLabel('GitHub token')).toHaveCount(0);
 await expect(managed.getByRole('listitem').filter({hasText:'api.githubcopilot.com'})).toContainText('Headers: Authorization');
 // Listing the connectors again; a match is added from the table.
 await section.getByRole('button',{name:'Refresh',exact:true}).click();
 await expect(connectors.getByRole('row')).toHaveText([/Subscription/,/^Work\s*NotionIn Lazybox\s*Gmail\s*LinearAdd to Lazybox\s*Listed just now$/,/^Home\s*Not signed in to claude\.ai\s*Never listed$/]);
 assert.deepEqual(last('RefreshMcpConnectors'),{});
 await connectors.getByRole('button',{name:'Add Linear to Lazybox'}).click();
 await expect(section.getByRole('status')).toContainText('Linear added.');
 assert.deepEqual(last('AddMcpPreset'),{id:'linear'});
 await expect(connectors.getByRole('row',{name:/^Work/})).toContainText('LinearIn Lazybox');

 // ── A server of the person's own configuration already reaches every agent, unless agents get only Lazybox's.
 const everywhere=found.getByRole('listitem').filter({hasText:'everywhere-mcp'});
 await expect(everywhere).toContainText('Reaches every agent');
 await expect(everywhere).toContainText('Every agent already gets it from your configuration');
 await expect(everywhere.getByRole('button')).toHaveCount(0);
 const onlyLazybox=section.getByRole('switch',{name:'Give agents only the servers kept in Lazybox, not those of my own Claude Code and Codex configuration'});
 await expect(onlyLazybox).not.toBeChecked();
 await onlyLazybox.click();
 await expect(section.getByRole('status')).toContainText('New conversations get only the servers in Lazybox.');
 assert.equal(last('SaveRunnerSettings').ignoreLocalMcpServers,true);
 await expect(onlyLazybox).toBeChecked();
 await expect(everywhere.getByRole('button',{name:'Add everywhere from Claude Code to Lazybox'})).toBeVisible();
 await onlyLazybox.click();
 await expect(section.getByRole('status')).toContainText('New conversations also get the servers of your own configuration.');
 assert.equal(last('SaveRunnerSettings').ignoreLocalMcpServers??false,false);
 await expect(everywhere).toContainText('Reaches every agent');

 // ── Found from the Settings search, and the connectors of claude.ai are one click away.
 await page.getByRole('searchbox').first().fill('connector');
 await page.getByRole('button',{name:/MCP servers and connectors/}).click();
 await expect(section).toBeVisible();
 await section.getByRole('button',{name:'Agents & workspaces'}).click();
 await expect(page.getByRole('tab',{name:'Agents & workspaces',exact:true})).toHaveAttribute('aria-selected','true');
 await drainPageErrors(errors);assert.deepEqual(errors,[]);
 console.log('PASS: /mcp shows a running conversation’s servers as a card (groups, tools, hints, off/on, reconnect, sign-in, a refused action); Settings → MCP servers lists Lazybox’s servers and the ones found in Claude Code and Codex (values never shown); a found server is added alone or all at once; a local and a remote server are added by hand with their mistakes said; an edit keeps the name and the saved values; a server is given to every agent or only to the agents it names; a server is turned off, on and removed; a service is added and signed in to (signed out, a failed sign-in said) or added with its token; the claude.ai connectors of each subscription are listed and refreshed, and a match added; a server already reaching every agent is said, and agents limited to Lazybox’s servers; /mcp opens the page where the agent cannot list its servers.');
}finally{await browser?.close();await server.close();await fixture.close();}
