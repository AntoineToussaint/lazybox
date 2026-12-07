import { create } from '@bufbuild/protobuf';
import { JournalEventSchema, McpFoundServerSchema, McpPresetSchema, McpServerSchema } from '@lazybox/protocol';
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { MCP_CARD_OPERATION, agentsLabel, blankDraft, draftOf, foundRows, listedLabel, parseHeaderLines, parseMcpStatusList, presetForConnector, presetTokenRequest, reachNote, saveRequest, serverTarget, signInState, signingIn, sourceLabel, statusGroups, statusHint, statusSummary, statusText, transportLabel } from '../packages/surfaces/src/mcp-model.ts';
import { emptyTranscript, foldTranscript } from '../packages/surfaces/src/transcript-model.ts';
import { listsMcpServers } from '../packages/surfaces/src/slash-commands.ts';

const server = (init: Record<string, unknown>) => create(McpServerSchema, init);

test('a server reads as the command that starts it or the URL that reaches it', () => {
  assert.equal(serverTarget(server({ transport: 'stdio', command: 'npx', args: ['-y', '@scope/server files', ''] })), 'npx -y "@scope/server files" ""');
  assert.equal(serverTarget(server({ transport: 'http', url: 'https://mcp.example/mcp' })), 'https://mcp.example/mcp');
  assert.deepEqual(['stdio', 'http', 'sse'].map(transportLabel), ['Local program', 'Remote · HTTP', 'Remote · SSE']);
  assert.equal(reachNote('stdio'), '');
  assert.match(reachNote('http'), /^Claude and Codex speak HTTP\./);
  assert.match(reachNote('sse'), /^Only Claude speaks SSE/);
});

test('editing a server shows its names and never a value', () => {
  assert.deepEqual(draftOf(server({ name: 'files', transport: 'stdio', command: 'npx', args: ['files'], envNames: ['A', 'B'], disabled: true })),
    { ...blankDraft, name: 'files', command: 'npx files', env: 'A=\nB=', disabled: true, editing: true, saved: { line: 'npx files', command: 'npx', args: ['files'] } });
  assert.equal(draftOf(server({ name: 'r', transport: 'http', url: 'https://a.example/mcp' })).saved, undefined);
  assert.deepEqual(draftOf(server({ name: 'x', transport: 'stdio', command: 'x', agents: ['codex'] })).agents, ['codex']);
  assert.deepEqual(draftOf(server({ name: 'tracker', transport: 'sse', url: 'https://a.example', headerNames: ['Authorization'] })),
    { ...blankDraft, name: 'tracker', transport: 'sse', url: 'https://a.example', headers: 'Authorization: ', editing: true });
});

test('who a server is given to reads as a phrase', () => {
  const title = (provider: string) => ({ claude: 'Claude', codex: 'Codex' } as Record<string, string>)[provider] || provider;
  assert.equal(agentsLabel([], title), 'Every agent');
  assert.equal(agentsLabel(['codex'], title), 'Codex only');
  assert.equal(agentsLabel(['acp:goose', 'claude'], title, ['claude', 'codex', 'acp:goose']), 'Claude and acp:goose');
  assert.equal(agentsLabel(['claude', 'codex'], title), 'Claude and Codex');
  assert.equal(agentsLabel(['claude', 'codex', 'acp:goose'], title), 'Claude, Codex and acp:goose');
});

test('headers are Name: value lines', () => {
  assert.deepEqual(parseHeaderLines('Authorization: Bearer a:b\n\n# note\nX-Org:acme\nKept'), { entries: [{ name: 'Authorization', value: 'Bearer a:b' }, { name: 'X-Org', value: 'acme' }, { name: 'Kept', value: '' }], error: '' });
  assert.match(parseHeaderLines('ok: 1\nbad name: 2').error, /^Line 2: “bad name” is not a header name/);
});

test('a draft becomes the request that saves it, or says what is missing', () => {
  assert.deepEqual(saveRequest({ ...blankDraft, name: ' files ', command: 'npx -y files', env: 'TOKEN=a=b' }).request,
    { name: 'files', transport: 'stdio', command: 'npx', args: ['-y', 'files'], env: [{ name: 'TOKEN', value: 'a=b' }], url: '', headers: [], disabled: false, agents: [] });
  assert.deepEqual(saveRequest({ ...blankDraft, name: 'tracker', transport: 'http', url: ' https://a.example/mcp ', headers: 'Authorization: t', command: 'ignored', env: 'IGNORED=1', agents: ['codex'] }).request,
    { name: 'tracker', transport: 'http', command: '', args: [], env: [], url: 'https://a.example/mcp', headers: [{ name: 'Authorization', value: 't' }], disabled: false, agents: ['codex'] });
  assert.equal(saveRequest({ ...blankDraft }).error, 'Give the server a name.');
  // A new server never replaces one of its name, in any case; an edit saves under its own.
  assert.match(saveRequest({ ...blankDraft, name: 'github', command: 'x' }, ['GitHub']).error, /already has a server named GitHub/);
  assert.equal(saveRequest({ ...blankDraft, name: 'GitHub', command: 'x', editing: true }, ['GitHub']).error, '');
  // An edit that leaves the command line alone saves the arguments as they were, whatever a one-line field can hold.
  const odd = server({ name: 'py', transport: 'stdio', command: 'python', args: ['-c', 'import a\nimport b', 'C:\\tools', 'say "hi"'] });
  assert.deepEqual(saveRequest(draftOf(odd)).request?.args, odd.args);
  // And one typed again reads back what the line shows: backslashes and quotes survive.
  const plain = server({ name: 'p', transport: 'stdio', command: 'run', args: ['C:\\tools\\new', 'say "hi"', 'two words'] });
  assert.deepEqual(saveRequest({ ...draftOf(plain), saved: undefined }).request?.args, plain.args);
  assert.match(saveRequest({ ...blankDraft, name: 'a.b', command: 'x' }).error, /letters, digits, dashes and underscores/);
  assert.match(saveRequest({ ...blankDraft, name: 'Lazybox_x', command: 'x' }).error, /Lazybox’s own tools/);
  assert.equal(saveRequest({ ...blankDraft, name: 'a' }).error, 'Enter the command that starts the server.');
  assert.match(saveRequest({ ...blankDraft, name: 'a', transport: 'http', url: 'ftp://a' }).error, /starting with https:\/\//);
  assert.match(saveRequest({ ...blankDraft, name: 'a', command: 'x', env: '1A=b' }).error, /not an environment variable name/);
});

test('found servers say where they are configured, and a name is offered once', () => {
  const found = (name: string, source: string, project = '', managed = false) => create(McpFoundServerSchema, { server: { name, transport: 'stdio', command: name }, source, project, managed, key: `${source}:${project}:${name}` });
  assert.equal(sourceLabel({ source: 'claude', project: '' }), 'Claude Code');
  assert.equal(sourceLabel({ source: 'claude', project: '/work/app/' }), 'Claude Code · app');
  assert.equal(sourceLabel({ source: 'codex', project: '' }), 'Codex');
  assert.equal(sourceLabel({ source: 'project', project: '/work/site' }), '.mcp.json · site');
  const rows = foundRows([found('a', 'claude'), found('a', 'claude', '/work/app'), found('b', 'codex', '', true), found('c', 'project', '/work/app')]);
  assert.deepEqual(rows.map(row => [row.found.server?.name, row.label, row.state]), [['a', 'Claude Code', 'new'], ['a', 'Claude Code · app', 'duplicate'], ['b', 'Codex', 'managed'], ['c', '.mcp.json · app', 'new']]);
  // One agents are given as it is has nothing to import, and does not take its name from a later row.
  const inUse = create(McpFoundServerSchema, { server: { name: 'd', transport: 'stdio', command: 'd' }, source: 'claude', inUse: true, key: 'claude::d' });
  assert.deepEqual(foundRows([inUse, found('d', 'codex')]).map(row => row.state), ['in-use', 'new']);
});

test('an OAuth server says where its sign-in is, and an edit keeps it signing in through the browser', () => {
  assert.equal(signInState(server({ name: 'x', transport: 'http' })), undefined);
  assert.deepEqual(['signed-in', 'needs-sign-in', 'signing-in', ''].map(signIn => signInState(server({ oauth: true, signIn }))),
    [{ text: 'Signed in', tone: 'ok' }, { text: 'Needs sign-in', tone: 'warn' }, { text: 'Signing in…', tone: 'muted' }, { text: 'Needs sign-in', tone: 'warn' }]);
  assert.equal(signingIn([server({ signIn: 'signed-in' }), server({})]), false);
  assert.equal(signingIn([server({ signIn: 'needs-sign-in' }), server({ signIn: 'signing-in' })]), true);
  const notion = server({ name: 'notion', transport: 'http', url: 'https://mcp.notion.com/mcp', oauth: true, preset: 'notion' });
  assert.equal(draftOf(notion).oauth, true);
  assert.equal(saveRequest(draftOf(notion)).request?.oauth, true);
  assert.equal('oauth' in saveRequest({ ...blankDraft, name: 'r', transport: 'http', url: 'https://r.example' }).request!, false);
  // A remote server added by hand with "Signs in through the browser" ticked.
  assert.equal(saveRequest({ ...blankDraft, name: 'wiki', transport: 'http', url: 'https://wiki.example/mcp', oauth: true }).request?.oauth, true);
});

test('a token service is added with its token in the header it reads, prefixed once', () => {
  const github = create(McpPresetSchema, { id: 'github', name: 'github', title: 'GitHub', url: 'https://api.githubcopilot.com/mcp/', transport: 'http', auth: 'token', tokenHeader: 'Authorization', tokenPrefix: 'Bearer ' });
  assert.deepEqual(presetTokenRequest(github, ' ghp_abc ').request,
    { name: 'github', transport: 'http', command: '', args: [], env: [], url: 'https://api.githubcopilot.com/mcp/', headers: [{ name: 'Authorization', value: 'Bearer ghp_abc' }], disabled: false, agents: [] });
  assert.deepEqual(presetTokenRequest(github, 'bearer ghp_abc').request?.headers, [{ name: 'Authorization', value: 'Bearer ghp_abc' }]);
  assert.deepEqual(presetTokenRequest(create(McpPresetSchema, { name: 'k', title: 'K', url: 'https://k.example', transport: 'sse', tokenHeader: 'X-Key' }), 'abc').request?.headers, [{ name: 'X-Key', value: 'abc' }]);
  assert.equal(presetTokenRequest(github, '  ').error, 'Paste a GitHub token first.');
  assert.match(presetTokenRequest(github, 'two words').error, /one word/);
});

test('a claude.ai connector is matched to the service Lazybox offers, and its listing reads as an age', () => {
  const presets = [create(McpPresetSchema, { id: 'atlassian', name: 'atlassian', title: 'Atlassian (Jira, Confluence)' }), create(McpPresetSchema, { id: 'monday', name: 'monday', title: 'monday.com' }), create(McpPresetSchema, { id: 'notion', name: 'notion', title: 'Notion' })];
  assert.equal(presetForConnector('NOTION', presets)?.id, 'notion');
  assert.equal(presetForConnector('Atlassian', presets)?.id, 'atlassian');
  assert.equal(presetForConnector('Monday', presets)?.id, 'monday');
  assert.equal(presetForConnector('Gmail', presets), undefined);
  assert.equal(presetForConnector('', presets), undefined);
  const now = Date.UTC(2026, 11, 7, 12);
  const at = (ms: number) => ({ listedAt: BigInt(Math.floor((now - ms) / 1000)) });
  assert.equal(listedLabel({ listedAt: 0n }, now), 'Never listed');
  assert.equal(listedLabel(at(20_000), now), 'Listed just now');
  assert.equal(listedLabel(at(5 * 60_000), now), 'Listed 5 min ago');
  assert.equal(listedLabel(at(3 * 3_600_000), now), 'Listed 3 h ago');
  assert.equal(listedLabel(at(26 * 3_600_000), now), 'Listed 1 day ago');
});

test('/mcp is offered in every conversation: a list where the agent has one, Settings elsewhere', () => {
  assert.equal(listsMcpServers({ provider: 'claude', live: true }), true);
  assert.equal(listsMcpServers({ provider: 'codex', live: true }), true);
  assert.equal(listsMcpServers({ provider: 'claude', live: false }), false);
  assert.equal(listsMcpServers({ provider: 'acp:gemini', live: true }), false);
});

const servers = [
  { name: 'lazybox', status: 'connected', group: 'builtin', tools: 2, toolNames: ['command', 'review_finding'] },
  { name: 'zeta', status: 'connected', group: 'lazybox', tools: 3 },
  { name: 'alpha', status: 'needs-auth', group: 'lazybox', tools: 0, actions: ['reconnect', 'disable'] },
  { name: 'gmail', status: 'needs-auth', group: 'claudeai', tools: 0 },
  { name: 'broken', status: 'failed', group: 'plugin', tools: 0, error: 'spawn ENOENT' },
  { name: 'remote', status: 'needs-auth', group: 'somewhere-new', tools: 0, actions: ['sign_in'], url: 'https://remote.example' },
  { name: 'odd', status: 'exploded', tools: 'many' },
  { status: 'connected' },
];

test('the list an agent sends is read as the card shows it, and a line alone is no list', () => {
  const list = parseMcpStatusList({ servers, more: true })!;
  assert.deepEqual(list.servers.map(s => [s.name, s.status, s.group, s.tools]), [['lazybox', 'connected', 'builtin', 2], ['zeta', 'connected', 'lazybox', 3], ['alpha', 'needs-auth', 'lazybox', 0], ['gmail', 'needs-auth', 'claudeai', 0], ['broken', 'failed', 'plugin', 0], ['remote', 'needs-auth', 'somewhere-new', 0], ['odd', 'failed', 'provider', 0]]);
  assert.equal(list.more, true);
  assert.equal(parseMcpStatusList({}), undefined);
  assert.equal(statusSummary(list), '7+ servers · 2 connected · 5 need you · 5 tools');
  assert.equal(statusSummary({ servers: [list.servers[1]], more: false }), '1 server · 1 connected · 3 tools');
  // The person's own servers first, what needs them first in each group, Lazybox's own tools last.
  assert.deepEqual(statusGroups(list.servers, 'Codex').map(group => [group.title, group.servers.map(s => s.name)]), [
    ['Your MCP servers', ['alpha', 'zeta']], ['Codex configuration', ['remote', 'odd']], ['claude.ai connectors', ['gmail']], ['Plugins', ['broken']], ['Built into Lazybox', ['lazybox']]]);
  assert.deepEqual(list.servers.map(statusText), ['2 tools', '3 tools', 'needs sign-in', 'needs sign-in', 'failed', 'needs sign-in', 'failed']);
  assert.equal(statusText({ status: 'connected', tools: 1 }), '1 tool');
  assert.match(statusHint(list.servers[2]), /^Sign in to it in Settings → MCP servers, or give it a token header there\./);
  assert.match(statusHint(list.servers[3]), /Connect it on claude\.ai/);
  assert.equal(statusHint(list.servers[4]), 'spawn ENOENT');
  assert.equal(statusHint(list.servers[5]), '', 'a server the agent can sign in to needs no advice');
  assert.equal(statusHint(list.servers[1]), '');
});

test('a conversation has one /mcp card: updated where it is by its own requests, moved to the end when asked again', () => {
  const data = (value: unknown) => new TextEncoder().encode(JSON.stringify(value));
  let cursor = 0n;
  const record = (event: Record<string, unknown>) => create(JournalEventSchema, { cursor: ++cursor, event });
  const list = (status: string) => data({ servers: [{ name: 'files', status, group: 'lazybox', tools: 1 }] });
  let t = foldTranscript(emptyTranscript(), [
    record({ type: 'mcp_servers', text: 'MCP servers: files (1 tool)', operationId: 'typed-1', providerDataJson: list('connected') }),
    record({ type: 'model_changed', text: 'claude-opus-5-5' }),
  ]);
  assert.deepEqual(t.messages.map(m => [m.type, !!m.mcp]), [['command', true], ['command', false]]);
  const card = t.messages[0].id;
  // The card's own request (an action, its Refresh): the same card, where it is.
  t = foldTranscript(t, [record({ type: 'mcp_servers', text: 'MCP servers: files (disabled)', operationId: `${MCP_CARD_OPERATION}1`, providerDataJson: list('disabled') })]);
  assert.deepEqual(t.messages.map(m => [m.id === card, m.mcp?.servers[0].status]), [[true, 'disabled'], [false, undefined]]);
  assert.equal(t.messages[0].text, 'MCP servers: files (disabled)');
  // A list nobody asked for (a sign-in that finished) updates it too.
  t = foldTranscript(t, [record({ type: 'mcp_servers', text: 'MCP servers: files (1 tool)', providerDataJson: list('connected') })]);
  assert.equal(t.messages[0].mcp?.servers[0].status, 'connected');
  // Asked again: one card, at the end.
  t = foldTranscript(t, [record({ type: 'mcp_servers', text: 'MCP servers: files (failed)', operationId: 'typed-2', providerDataJson: list('failed') })]);
  assert.deepEqual(t.messages.map(m => m.mcp?.servers[0].status), [undefined, 'failed']);
  // An agent that sends only its line leaves a line, and the card stays.
  t = foldTranscript(t, [record({ type: 'mcp_servers', text: 'MCP servers: fixture (2 tools)', operationId: 'typed-3' })]);
  assert.deepEqual(t.messages.map(m => [m.text, !!m.mcp]).slice(1), [['MCP servers: files (failed)', true], ['MCP servers: fixture (2 tools)', false]]);
  // A sign-in: the page to open (only an http(s) one), then how it ended.
  t = foldTranscript(t, [
    record({ type: 'mcp_sign_in', name: 'remote', text: 'Sign in to remote', providerDataJson: data({ name: 'remote', url: 'https://auth.example/a' }) }),
    record({ type: 'mcp_sign_in', name: 'evil', text: 'Sign in to evil', providerDataJson: data({ url: 'javascript:alert(1)' }) }),
    record({ type: 'mcp_signed_in', name: 'remote', status: 'completed' }),
    record({ type: 'mcp_signed_in', name: 'other', status: 'failed', text: 'timed out' }),
  ]);
  assert.deepEqual(t.messages.slice(-4).map(m => [m.text, m.link?.url]), [['Sign in to remote', 'https://auth.example/a'], ['Sign in to evil', undefined], ['Signed in to remote', undefined], ['Sign-in to other did not finish: timed out', undefined]]);
});
