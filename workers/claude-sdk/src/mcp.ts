import type { McpServerConfig, McpServerStatus } from '@anthropic-ai/claude-agent-sdk';

/** One of the person's MCP servers, as the Runner names it in `open` (agent.MCPServer). */
export type PersonServer = { name: string; transport: string; command?: string; args?: string[]; env?: Record<string, string>; url?: string; headers?: Record<string, string>; headersHelper?: string };

/**
 * The person's MCP servers (Settings → MCP servers) as SDK configuration.
 * They are kept by the Runner, not by Claude Code: a Lazybox subscription
 * runs Claude in a configuration directory of its own, which has none of the
 * servers of the person's ~/.claude.json. A name the worker serves itself
 * (`reserved`) is never replaced; the Runner refuses such names too.
 */
export function personServers(list: unknown, reserved: Iterable<string> = []): Record<string, McpServerConfig> {
  const taken = new Set(reserved);
  const out: Record<string, McpServerConfig> = {};
  for (const server of Array.isArray(list) ? list as PersonServer[] : []) {
    if (!server || typeof server.name !== 'string' || !server.name || taken.has(server.name)) continue;
    if (server.transport === 'stdio' && server.command) out[server.name] = { type: 'stdio', command: server.command, args: server.args || [], ...(server.env ? { env: server.env } : {}) };
    else if ((server.transport === 'http' || server.transport === 'sse') && server.url) {
      // headersHelper: a server Lazybox signed in to (mcpservers/oauth.go).
      // Claude Code runs it whenever it connects and its output overrides
      // headers, so a session outlives its token. Claude Code's own schema
      // accepts it on http and sse servers; the SDK's type does not name it.
      out[server.name] = { type: server.transport, url: server.url, ...(server.headers ? { headers: server.headers } : {}),
        ...(typeof server.headersHelper === 'string' && server.headersHelper ? { headersHelper: server.headersHelper } : {}) } as McpServerConfig;
    }
  }
  return out;
}

/** The worker's own servers, and the person's beside them. */
export function withPersonServers(own: Record<string, McpServerConfig>, person: unknown): Record<string, McpServerConfig> {
  return { ...personServers(person, Object.keys(own)), ...own };
}

/** One MCP server of the running session, as an `mcp_servers` event lists it (agent.MCPStatus in the Runner). */
export type ServerStatus = { name: string; status: 'connected' | 'starting' | 'needs-auth' | 'failed' | 'disabled'; group: string; tools: number; toolNames?: string[]; error?: string; url?: string; actions?: string[] };
type Native = Pick<McpServerStatus, 'name' | 'status' | 'tools' | 'error' | 'scope' | 'source' | 'config'>;

/** Where a server is configured, as the card groups it. `own` are the worker's servers, `person` the ones Lazybox keeps. */
function group(server: Native, own: ReadonlySet<string>, person: ReadonlySet<string>): string {
  if (own.has(server.name)) return 'builtin';
  if (person.has(server.name)) return 'lazybox';
  const scope = server.scope || server.source || '';
  if (scope === 'claudeai' || server.name.startsWith('claude.ai ')) return 'claudeai';
  if (server.source === 'plugin' || scope === 'plugin' || server.name.startsWith('plugin:')) return 'plugin';
  if (scope === 'project') return 'project';
  if (scope === 'user' || scope === 'local') return 'user';
  if (scope === 'managed' || scope === 'enterprise') return 'managed';
  return 'provider';
}

/** A remote server's origin: never its path, query or credentials. */
function origin(config: Native['config']): string | undefined {
  const url = config && 'url' in config && typeof config.url === 'string' ? config.url : '';
  try { return url ? new URL(url).origin : undefined; } catch { return undefined; }
}

/**
 * The session's MCP servers for the card /mcp shows: each one's state, where
 * it is configured, its tools by name, and what can be done to it now. The
 * worker's own servers take no action: a conversation needs them.
 */
export function serverList(servers: Native[], own: Iterable<string> = [], person: Iterable<string> = []): { servers: ServerStatus[] } {
  const mine = new Set(own), theirs = new Set(person);
  return { servers: servers.map(server => {
    const status = server.status === 'pending' ? 'starting' : server.status;
    const builtin = mine.has(server.name);
    const actions = builtin ? [] : status === 'disabled' ? ['enable'] : status === 'connected' ? ['disable', 'reconnect'] : ['reconnect', 'disable'];
    const toolNames = (server.tools || []).map(tool => tool.name).sort();
    const url = origin(server.config);
    return { name: server.name, status, group: group(server, mine, theirs), tools: toolNames.length, ...(toolNames.length ? { toolNames } : {}),
      ...(server.error && status === 'failed' ? { error: server.error.slice(0, 500) } : {}), ...(url ? { url } : {}), ...(actions.length ? { actions } : {}) };
  }) };
}

/** "github (12 tools)", "notion (sign-in required)": one server on the line a client shows when it does not read the list. */
export function serverLabel(server: Pick<ServerStatus, 'name' | 'status' | 'tools'>): string {
  if (server.status === 'connected') return `${server.name} (${server.tools} ${server.tools === 1 ? 'tool' : 'tools'})`;
  return `${server.name} (${server.status === 'needs-auth' ? 'sign-in required' : server.status})`;
}

/** The one-line summary of a list. */
export function serversLine(servers: Pick<ServerStatus, 'name' | 'status' | 'tools'>[]): string {
  return servers.length ? `MCP servers: ${servers.map(serverLabel).join(' · ')}` : 'No MCP servers are configured for this conversation. Add them in Settings → MCP servers.';
}
