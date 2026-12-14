import { query, type AccountInfo, type McpServerStatus, type Options, type Query } from '@anthropic-ai/claude-agent-sdk';

import { models } from './catalog.js';
import { connectorsOff } from './options.js';

async function* noPrompts(controller: AbortController): AsyncGenerator<never> {
  await new Promise<void>(resolve => { if (controller.signal.aborted) resolve(); else controller.signal.addEventListener('abort', () => resolve(), { once: true }); });
}

type ModelQuery = (input: { prompt: AsyncIterable<never>; options: Options }) => Pick<Query, 'supportedModels' | 'close'>;

export async function listModels(options: { cwd: string; binary?: string }, start: ModelQuery = query) {
  const controller = new AbortController();
  const q = start({ prompt: noPrompts(controller), options: {
    cwd: options.cwd, pathToClaudeCodeExecutable: options.binary || undefined,
    abortController: controller, tools: [], mcpServers: {}, strictMcpConfig: true,
    settingSources: [], settings: { ...connectorsOff.setting, disableAllHooks: true },
    env: { ...process.env, ...connectorsOff.env }, persistSession: false,
  } });
  try { return models(await q.supportedModels()); }
  finally { controller.abort(); q.close(); }
}

// Lists the claude.ai connectors (Claude's cloud MCP servers) of the account
// this worker runs as, without a turn: Claude Code loads them at start-up and
// mcpServerStatus() names them. No prompt is ever sent, so it costs no usage.
// The credential never leaves Claude Code: only its listing does.

/** What signs this Claude Code in: a claude.ai login, something else (an API key, another provider, nothing), or unknown when accountInfo failed. */
export type Login = 'claude.ai' | 'other' | 'unknown';
export type Listing = { login: Login; connectors: string[] };

const prefix = 'claude.ai ';

/**
 * The connectors among the servers Claude Code reports. Trust is keyed on
 * where a server came from (`source`), not its name: a server the person
 * configured themselves under a "claude.ai …" name is not a connector. A CLI
 * that predates `source` is read from its scope, then its name.
 */
export function connectorNames(servers: readonly McpServerStatus[]): string[] {
  const names = new Set<string>();
  for (const server of servers) {
    const fromClaudeAi = server.source !== undefined ? server.source === 'claudeai'
      : server.scope === 'claudeai' || server.config?.type === 'claudeai-proxy' || server.name.startsWith(prefix);
    if (!fromClaudeAi) continue;
    const name = (server.name.startsWith(prefix) ? server.name.slice(prefix.length) : server.name).trim();
    if (name) names.add(name);
  }
  return [...names].sort((a, b) => a.localeCompare(b));
}

/** How this Claude Code is signed in, from accountInfo (any field may be absent). */
export function loginOf(account: Partial<AccountInfo>): Login {
  if (!account.tokenSource && !account.apiKeySource && !account.email && !account.subscriptionType && !account.apiProvider) return 'unknown';
  if (account.apiKeySource || (account.apiProvider ?? 'firstParty') !== 'firstParty') return 'other';
  if (account.subscriptionType || (account.tokenSource && account.tokenSource !== 'none')) return 'claude.ai';
  return 'other';
}

type Start = (input: { prompt: AsyncIterable<never>; options: Options }) => Pick<Query, 'mcpServerStatus' | 'accountInfo' | 'close'>;

/**
 * Claude Code fetches the account's connectors in the background after it
 * starts, so the first status may not name them yet. They arrive together
 * (one list from claude.ai), so the first status naming any is the whole
 * list; an account with none is read as none after `settleMs`.
 */
export async function listConnectors(options: { cwd: string; binary?: string }, deps: { start?: Start; settleMs?: number; intervalMs?: number } = {}): Promise<Listing> {
  const start: Start = deps.start ?? (input => query(input));
  const settleMs = deps.settleMs ?? 8000, intervalMs = deps.intervalMs ?? 500;
  const controller = new AbortController();
  // Connectors on: neither the setting nor the older variable turns them off
  // here (unlike an agent session, options.ts). No strictMcpConfig either:
  // Claude Code loads no claude.ai connector under it.
  const env = { ...process.env };
  delete env.ENABLE_CLAUDEAI_MCP_SERVERS;
  const q = start({ prompt: noPrompts(controller), options: {
    cwd: options.cwd, env, pathToClaudeCodeExecutable: options.binary || undefined,
    abortController: controller, tools: [], mcpServers: {},
    settingSources: [], settings: { disableAllHooks: true }, persistSession: false,
  } });
  try {
    const login = loginOf(await q.accountInfo().catch(() => ({})));
    if (login === 'other') return { login, connectors: [] };
    const until = Date.now() + settleMs;
    for (;;) {
      const connectors = connectorNames(await q.mcpServerStatus());
      if (connectors.length || Date.now() >= until) return { login, connectors };
      await new Promise(resolve => setTimeout(resolve, intervalMs));
    }
  } finally { controller.abort(); q.close(); }
}
