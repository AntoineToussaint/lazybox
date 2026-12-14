import { test } from 'node:test';
import assert from 'node:assert/strict';
import type { AccountInfo, McpServerStatus, Options } from '@anthropic-ai/claude-agent-sdk';
import { connectorNames, listConnectors, listModels, loginOf } from './connectors.js';

const server = (name: string, extra: Partial<McpServerStatus> = {}) => ({ name, status: 'connected', ...extra }) as McpServerStatus;

test('only servers claude.ai serves are connectors, named as claude.ai shows them', () => {
  const names = connectorNames([
    server('claude.ai Slack', { source: 'claudeai' }),
    server('claude.ai Gmail', { source: 'claudeai', status: 'needs-auth' }),
    server('Notion', { scope: 'claudeai' }),
    // Trust is on source: a server the person named like a connector is not one.
    server('claude.ai Fake', { source: 'user' }),
    server('files', { source: 'user', scope: 'user' }),
    // A CLI that predates source: scope, then the proxy config, then the name.
    server('claude.ai Linear'),
    server('Drive', { config: { type: 'claudeai-proxy', url: 'https://example.invalid', id: 'x' } }),
    server('claude.ai Slack', { source: 'claudeai' }),
  ]);
  assert.deepEqual(names, ['Drive', 'Gmail', 'Linear', 'Notion', 'Slack']);
});

test('the login says whether there is a claude.ai account to list', () => {
  assert.equal(loginOf({}), 'unknown');
  assert.equal(loginOf({ tokenSource: 'claude.ai', email: 'fixture@example.invalid' }), 'claude.ai');
  assert.equal(loginOf({ subscriptionType: 'max', apiProvider: 'firstParty' }), 'claude.ai');
  for (const account of [{ tokenSource: 'none', apiKeySource: 'ANTHROPIC_API_KEY' }, { tokenSource: 'none' }, { tokenSource: 'x', apiProvider: 'vertex' }] as Partial<AccountInfo>[]) assert.equal(loginOf(account), 'other', JSON.stringify(account));
});

function fakeStart(statuses: McpServerStatus[][], account: Partial<AccountInfo> = { tokenSource: 'claude.ai' }) {
  const seen = { options: undefined as Options | undefined, statusCalls: 0, closed: false, prompted: false };
  const start = ({ prompt, options }: { prompt: AsyncIterable<never>; options: Options }) => {
    seen.options = options;
    void (async () => { for await (const _ of prompt) seen.prompted = true; })();
    return {
      accountInfo: async () => account as AccountInfo,
      mcpServerStatus: async () => statuses[Math.min(seen.statusCalls++, statuses.length - 1)],
      close: () => { seen.closed = true; },
    };
  };
  return { start, seen };
}

test('connectors are listed without a prompt, with connectors on, and Claude Code is closed', async () => {
  process.env.ENABLE_CLAUDEAI_MCP_SERVERS = 'false';
  try {
    const { start, seen } = fakeStart([[server('files', { source: 'user' })], [server('claude.ai Slack', { source: 'claudeai', status: 'pending' }), server('claude.ai Gmail', { source: 'claudeai' })]]);
    const listing = await listConnectors({ cwd: '/fixture' }, { start, settleMs: 5000, intervalMs: 1 });
    assert.deepEqual(listing, { login: 'claude.ai', connectors: ['Gmail', 'Slack'] });
    assert.equal(seen.statusCalls, 2);
    assert.ok(seen.closed);
    assert.equal(seen.prompted, false);
    const options = seen.options!;
    assert.equal(options.strictMcpConfig, undefined);
    assert.equal(options.env?.ENABLE_CLAUDEAI_MCP_SERVERS, undefined);
    assert.equal((options.settings as { disableClaudeAiConnectors?: boolean }).disableClaudeAiConnectors, undefined);
    assert.equal(options.persistSession, false);
  } finally { delete process.env.ENABLE_CLAUDEAI_MCP_SERVERS; }
});

test('an account with no connectors reads as none once the wait is over', async () => {
  const { start, seen } = fakeStart([[]]);
  assert.deepEqual(await listConnectors({ cwd: '/fixture' }, { start, settleMs: 20, intervalMs: 1 }), { login: 'claude.ai', connectors: [] });
  assert.ok(seen.statusCalls >= 1 && seen.closed);
});

test('no claude.ai login: nothing is asked of the connector list', async () => {
  const { start, seen } = fakeStart([[server('claude.ai Slack', { source: 'claudeai' })]], { tokenSource: 'none', apiKeySource: 'ANTHROPIC_API_KEY' });
  assert.deepEqual(await listConnectors({ cwd: '/fixture' }, { start }), { login: 'other', connectors: [] });
  assert.equal(seen.statusCalls, 0);
  assert.ok(seen.closed);
});

test('model sync sends no prompt, runs no tools and closes the SDK', async () => {
  let closed = false;
  const result = await listModels({ cwd: '/scratch' }, ({ options, prompt }) => {
    assert.equal(typeof prompt, 'object');
    assert.equal(options.persistSession, false);
    assert.equal(options.strictMcpConfig, true);
    assert.deepEqual(options.tools, []);
    return {
      async supportedModels() { return [{ value: 'next', displayName: 'Next', description: '' }]; },
      close() { closed = true; },
    };
  });
  assert.equal(closed, true);
  assert.equal(result[0].value, 'next');
});
