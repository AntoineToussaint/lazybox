import type { McpFoundServer, McpServer } from '@lazybox/protocol';
import { parseCommandLine, parseEnvLines } from './providers';

/** What Settings → MCP servers edits: one server as the person types it. */
export type McpDraft = {
  name: string;
  /** "stdio" (a program), "http" or "sse" (a URL). */
  transport: string;
  command: string;
  url: string;
  /** NAME=value lines (a program's environment). */
  env: string;
  /** "Name: value" lines (a URL's HTTP headers). */
  headers: string;
  /** The providers whose agents get it ("claude", "codex", "acp:gemini"); empty is every agent. */
  agents: string[];
  disabled: boolean;
  editing: boolean;
  /** Editing a local server: its command and arguments as saved, and the line they read as. */
  saved?: { line: string; command: string; args: string[] };
};
export const blankDraft: McpDraft = { name: '', transport: 'stdio', command: '', url: '', env: '', headers: '', agents: [], disabled: false, editing: false };

/** "Every agent", "Claude and Codex", "Claude only": who a server is given to, in the order `order` lists providers. `title` names a provider. */
export function agentsLabel(agents: readonly string[], title: (provider: string) => string, order: readonly string[] = []): string {
  if (!agents.length) return 'Every agent';
  const rank = (provider: string) => { const at = order.indexOf(provider); return at < 0 ? order.length : at; };
  const names = [...agents].sort((a, b) => rank(a) - rank(b)).map(title);
  return names.length === 1 ? `${names[0]} only` : `${names.slice(0, -1).join(', ')} and ${names.at(-1)}`;
}

type Pair = { name: string; value: string };
type ServerLike = Pick<McpServer, 'transport' | 'command' | 'args' | 'url'>;

/** One word of a command line, quoted the way parseCommandLine reads it back: a backslash keeps the next character. */
const quoted = (part: string) => /[\s"'$`\\]/.test(part) || !part ? `"${part.replace(/[\\"]/g, '\\$&')}"` : part;

/** The command line that starts a local server, or a remote one's URL. */
export function serverTarget(server: ServerLike): string {
  return server.transport === 'stdio' ? [server.command, ...server.args].map(quoted).join(' ') : server.url;
}

/** "Local program", "Remote · HTTP": the kind of server in a word or two. */
export function transportLabel(transport: string): string {
  return transport === 'stdio' ? 'Local program' : transport === 'sse' ? 'Remote · SSE' : 'Remote · HTTP';
}

/**
 * Which agents a server cannot reach, as a sentence; empty when every agent
 * can. Claude speaks every transport, Codex stdio and HTTP, and an ACP agent
 * a remote server only when it says so.
 */
export function reachNote(transport: string): string {
  if (transport === 'sse') return 'Only Claude speaks SSE: Codex does not, and an ACP agent takes it only if it supports SSE.';
  if (transport === 'http') return 'Claude and Codex speak HTTP. An ACP agent takes it only if it supports remote servers.';
  return '';
}

/** The draft that edits a saved server: its values are never shown, so each name comes back with an empty value. */
export function draftOf(server: McpServer): McpDraft {
  return {
    name: server.name, transport: server.transport, command: server.transport === 'stdio' ? serverTarget(server) : '', url: server.url,
    env: server.envNames.map(name => `${name}=`).join('\n'), headers: server.headerNames.map(name => `${name}: `).join('\n'),
    agents: [...server.agents], disabled: server.disabled, editing: true,
    ...(server.transport === 'stdio' ? { saved: { line: serverTarget(server), command: server.command, args: [...server.args] } } : {}),
  };
}

/** "Authorization: Bearer …" lines as headers; blank lines and comments are skipped. */
export function parseHeaderLines(text: string): { entries: Pair[]; error: string } {
  const entries: Pair[] = [];
  for (const [index, raw] of text.split('\n').entries()) {
    const line = raw.trim();
    if (!line || line.startsWith('#')) continue;
    const colon = line.indexOf(':');
    const name = (colon < 0 ? line : line.slice(0, colon)).trim();
    if (!/^[A-Za-z0-9!#$%&'*+.^_`|~-]+$/.test(name)) return { entries, error: `Line ${index + 1}: “${name}” is not a header name. Write Name: value.` };
    entries.push({ name, value: colon < 0 ? '' : line.slice(colon + 1).trim() });
  }
  return { entries, error: '' };
}

export type SaveRequest = { name: string; transport: string; command: string; args: string[]; env: Pair[]; url: string; headers: Pair[]; disabled: boolean; agents: string[] };

/** The request that saves a draft, or the sentence that says what is missing. */
export function saveRequest(draft: McpDraft, taken: readonly string[] = []): { request?: SaveRequest; error: string } {
  const name = draft.name.trim();
  if (!name) return { error: 'Give the server a name.' };
  // Saving is by name: a new server under a name already there would replace it, values and all.
  const clash = !draft.editing && taken.find(other => other.toLowerCase() === name.toLowerCase());
  if (clash) return { error: `Lazybox already has a server named ${clash}. Edit that one, or choose another name.` };
  if (!/^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$/.test(name)) return { error: 'A name is letters, digits, dashes and underscores: agents call its tools mcp__name__tool.' };
  if (/^lazybox/i.test(name)) return { error: 'Names starting with “lazybox” are Lazybox’s own tools.' };
  if (draft.transport === 'stdio') {
    // A command line left as it was is saved as it was: a one-line field cannot hold every argument (a line break, say).
    const { command, args } = draft.saved && draft.command === draft.saved.line ? draft.saved : parseCommandLine(draft.command);
    if (!command) return { error: 'Enter the command that starts the server.' };
    const env = parseEnvLines(draft.env);
    if (env.error) return { error: env.error };
    return { request: { name, transport: 'stdio', command, args, env: env.entries, url: '', headers: [], disabled: draft.disabled, agents: draft.agents }, error: '' };
  }
  const url = draft.url.trim();
  if (!/^https?:\/\/[^\s/]+/i.test(url)) return { error: 'Enter the server’s URL, starting with https:// or http://.' };
  const headers = parseHeaderLines(draft.headers);
  if (headers.error) return { error: headers.error };
  return { request: { name, transport: draft.transport === 'sse' ? 'sse' : 'http', command: '', args: [], env: [], url, headers: headers.entries, disabled: draft.disabled, agents: draft.agents }, error: '' };
}

const base = (path: string) => path.replace(/\/+$/, '').split('/').pop() || path;

/** "Claude Code", "Claude Code · app", "Codex", ".mcp.json · app": where a found server is configured. */
export function sourceLabel(found: Pick<McpFoundServer, 'source' | 'project'>): string {
  const project = found.project ? ` · ${base(found.project)}` : '';
  if (found.source === 'codex') return 'Codex';
  if (found.source === 'project') return `.mcp.json${project}`;
  return `Claude Code${project}`;
}

export type FoundRow = { found: McpFoundServer; label: string; state: 'new' | 'managed' | 'duplicate' };

/**
 * The found servers as rows. One Lazybox already manages by that name is
 * "managed"; a later one of a name an earlier row offers is a "duplicate"
 * (the same server configured for several projects), so only one is offered.
 */
export function foundRows(found: readonly McpFoundServer[]): FoundRow[] {
  const offered = new Set<string>();
  return found.map(f => {
    const name = f.server?.name || '';
    const key = name.toLowerCase();
    const state = f.managed ? 'managed' : offered.has(key) ? 'duplicate' : 'new';
    if (state === 'new') offered.add(key);
    return { found: f, label: sourceLabel(f), state };
  });
}

/** One MCP server of a running conversation, as its agent listed it (the data of an `mcp_servers` event; agent.MCPStatus in the Runner). */
export type McpStatus = { name: string; status: 'connected' | 'starting' | 'needs-auth' | 'failed' | 'disabled'; group: string; tools: number; toolNames: string[]; error: string; url: string; actions: string[] };
export type McpStatusList = { servers: McpStatus[]; more: boolean };

const STATUSES = new Set(['connected', 'starting', 'needs-auth', 'failed', 'disabled']);
const strings = (value: unknown): string[] => Array.isArray(value) ? value.filter((entry): entry is string => typeof entry === 'string') : [];

/** The list an `mcp_servers` event carries; undefined for an event of an agent that sent only its line. */
export function parseMcpStatusList(data: Record<string, unknown>): McpStatusList | undefined {
  if (!Array.isArray(data.servers)) return undefined;
  const servers: McpStatus[] = [];
  for (const raw of data.servers as Record<string, unknown>[]) {
    if (!raw || typeof raw.name !== 'string' || !raw.name) continue;
    const status = typeof raw.status === 'string' && STATUSES.has(raw.status) ? raw.status as McpStatus['status'] : 'failed';
    const toolNames = strings(raw.toolNames);
    servers.push({ name: raw.name, status, group: typeof raw.group === 'string' && raw.group ? raw.group : 'provider', tools: Number.isFinite(Number(raw.tools)) ? Number(raw.tools) : toolNames.length, toolNames,
      error: typeof raw.error === 'string' ? raw.error : '', url: typeof raw.url === 'string' ? raw.url : '', actions: strings(raw.actions) });
  }
  return { servers, more: data.more === true };
}

/** The groups of the card, in the order it shows them: the person's own first, Lazybox's own tools last. */
const GROUPS: { key: string; title(agent: string): string }[] = [
  { key: 'lazybox', title: () => 'Your MCP servers' },
  { key: 'project', title: () => 'This project (.mcp.json)' },
  { key: 'user', title: agent => `Your ${agent} configuration` },
  { key: 'provider', title: agent => `${agent} configuration` },
  { key: 'claudeai', title: () => 'claude.ai connectors' },
  { key: 'plugin', title: () => 'Plugins' },
  { key: 'managed', title: () => 'Managed by your organization' },
  { key: 'builtin', title: () => 'Built into Lazybox' },
];
/** A server that wants the person comes first in its group; then by name. */
const RANK: Record<McpStatus['status'], number> = { 'needs-auth': 0, failed: 1, starting: 2, connected: 3, disabled: 4 };

export type McpStatusGroup = { key: string; title: string; servers: McpStatus[] };
/** The servers by where they are configured; `agent` is "Claude", "Codex"… */
export function statusGroups(servers: readonly McpStatus[], agent: string): McpStatusGroup[] {
  const known = new Set(GROUPS.map(group => group.key));
  return GROUPS.map(group => ({
    key: group.key, title: group.title(agent),
    servers: servers.filter(server => (known.has(server.group) ? server.group : 'provider') === group.key)
      .sort((a, b) => RANK[a.status] - RANK[b.status] || a.name.localeCompare(b.name, undefined, { sensitivity: 'base' })),
  })).filter(group => group.servers.length);
}

/** "12 tools", "needs sign-in", "off": a server's state in a word or two. */
export function statusText(server: Pick<McpStatus, 'status' | 'tools'>): string {
  switch (server.status) {
    case 'connected': return `${server.tools} ${server.tools === 1 ? 'tool' : 'tools'}`;
    case 'needs-auth': return 'needs sign-in';
    case 'starting': return 'starting…';
    case 'disabled': return 'off';
    default: return 'failed';
  }
}

/** "8 servers · 6 connected · 2 need you · 97 tools": the card's heading. */
export function statusSummary(list: McpStatusList): string {
  const count = (status: McpStatus['status']) => list.servers.filter(server => server.status === status).length;
  const connected = count('connected'), attention = count('needs-auth') + count('failed');
  const tools = list.servers.reduce((sum, server) => sum + (server.status === 'connected' ? server.tools : 0), 0);
  const total = list.servers.length;
  return [`${total}${list.more ? '+' : ''} ${total === 1 ? 'server' : 'servers'}`, `${connected} connected`, attention ? `${attention} ${attention === 1 ? 'needs' : 'need'} you` : '', `${tools} ${tools === 1 ? 'tool' : 'tools'}`].filter(Boolean).join(' · ');
}

/** What the person can do about a server that is not working, when the agent offers no sign-in. */
export function statusHint(server: McpStatus): string {
  if (server.status === 'needs-auth' && !server.actions.includes('sign_in')) {
    if (server.group === 'claudeai') return 'Connect it on claude.ai (Settings → Connectors), then reconnect.';
    if (server.group === 'lazybox') return 'It wants a sign-in this agent cannot run here. Give it a token header in Settings → MCP servers.';
    return 'It wants a sign-in this agent cannot run here. Sign in with the agent’s own CLI, or add the server with a token in Settings → MCP servers.';
  }
  return server.status === 'failed' ? server.error : '';
}

/** "Reconnect", "Turn off"…: the button of an action. */
export const ACTION_LABELS: Record<string, string> = { reconnect: 'Reconnect', enable: 'Turn on', disable: 'Turn off', sign_in: 'Sign in' };

/** Starts the id of an operation the card itself sends: its answer updates the card where it is (transcript-model.ts). */
export const MCP_CARD_OPERATION = 'mcp-card:';
