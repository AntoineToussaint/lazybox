import test from 'node:test';
import assert from 'node:assert/strict';
import { personServers, serverList, serversLine, withPersonServers } from './mcp.js';

test('the person\'s servers become SDK configuration, local and remote', () => {
  assert.deepEqual(personServers([
    { name: 'files', transport: 'stdio', command: 'npx', args: ['-y', 'server-files'], env: { ROOT: '/tmp' } },
    { name: 'tracker', transport: 'http', url: 'https://mcp.example/mcp', headers: { Authorization: 'Bearer t' } },
    { name: 'legacy', transport: 'sse', url: 'https://mcp.example/sse' },
  ]), {
    files: { type: 'stdio', command: 'npx', args: ['-y', 'server-files'], env: { ROOT: '/tmp' } },
    tracker: { type: 'http', url: 'https://mcp.example/mcp', headers: { Authorization: 'Bearer t' } },
    legacy: { type: 'sse', url: 'https://mcp.example/sse' },
  });
});

test('a server Lazybox signed in to carries the headers helper Claude Code runs on every connection', () => {
  assert.deepEqual(personServers([
    { name: 'notion', transport: 'http', url: 'https://mcp.notion.com/mcp', headers: { Authorization: 'Bearer now' }, headersHelper: '/opt/lazybox mcp headers notion' },
    { name: 'plain', transport: 'sse', url: 'https://mcp.example/sse', headersHelper: '' },
  ]), {
    notion: { type: 'http', url: 'https://mcp.notion.com/mcp', headers: { Authorization: 'Bearer now' }, headersHelper: '/opt/lazybox mcp headers notion' },
    plain: { type: 'sse', url: 'https://mcp.example/sse' },
  });
});

test('a definition the worker cannot run is left out, and a worker that is sent none has none', () => {
  assert.deepEqual(personServers([{ name: 'x', transport: 'stdio' }, { name: 'y', transport: 'pipe', url: 'https://a' }, { transport: 'stdio', command: 'a' }, null]), {});
  assert.deepEqual(personServers(undefined), {});
});

test('a person\'s server never replaces one the worker serves itself', () => {
  const own = { lazybox: { type: 'stdio' as const, command: 'own' } };
  const merged = withPersonServers(own, [{ name: 'lazybox', transport: 'stdio', command: 'other' }, { name: 'files', transport: 'stdio', command: 'npx' }]);
  assert.deepEqual(merged, { files: { type: 'stdio', command: 'npx', args: [] }, lazybox: { type: 'stdio', command: 'own' } });
});

test('/mcp lists each server with its state, where it is configured, its tools and what it takes', () => {
  const list = serverList([
    { name: 'lazybox', status: 'connected', tools: [{ name: 'command' }], scope: 'dynamic', source: 'sdk' },
    { name: 'tracker', status: 'needs-auth', scope: 'dynamic', config: { type: 'http', url: 'https://mcp.example/mcp?key=secret', headers: { Authorization: 'Bearer t' } } },
    { name: 'files', status: 'connected', tools: [{ name: 'write' }, { name: 'read' }], scope: 'project' },
    { name: 'claude.ai Gmail', status: 'pending', scope: 'claudeai' },
    { name: 'plugin:vercel:vercel', status: 'failed', error: 'spawn ENOENT', source: 'plugin' },
    { name: 'mine', status: 'disabled', scope: 'user' },
    { name: 'policy', status: 'connected', scope: 'managed' },
    { name: 'odd', status: 'connected' },
  ], ['lazybox'], ['tracker']);
  assert.deepEqual(list.servers, [
    { name: 'lazybox', status: 'connected', group: 'builtin', tools: 1, toolNames: ['command'] },
    { name: 'tracker', status: 'needs-auth', group: 'lazybox', tools: 0, url: 'https://mcp.example', actions: ['reconnect', 'disable'] },
    { name: 'files', status: 'connected', group: 'project', tools: 2, toolNames: ['read', 'write'], actions: ['disable', 'reconnect'] },
    { name: 'claude.ai Gmail', status: 'starting', group: 'claudeai', tools: 0, actions: ['reconnect', 'disable'] },
    { name: 'plugin:vercel:vercel', status: 'failed', group: 'plugin', tools: 0, error: 'spawn ENOENT', actions: ['reconnect', 'disable'] },
    { name: 'mine', status: 'disabled', group: 'user', tools: 0, actions: ['enable'] },
    { name: 'policy', status: 'connected', group: 'managed', tools: 0, actions: ['disable', 'reconnect'] },
    { name: 'odd', status: 'connected', group: 'provider', tools: 0, actions: ['disable', 'reconnect'] },
  ]);
  assert.ok(!JSON.stringify(list).includes('secret') && !JSON.stringify(list).includes('Bearer'), 'a URL\'s query or a header left the worker');
  assert.equal(serversLine(list.servers), 'MCP servers: lazybox (1 tool) · tracker (sign-in required) · files (2 tools) · claude.ai Gmail (starting) · plugin:vercel:vercel (failed) · mine (disabled) · policy (0 tools) · odd (0 tools)');
  assert.equal(serversLine([]), 'No MCP servers are configured for this conversation. Add them in Settings → MCP servers.');
});
