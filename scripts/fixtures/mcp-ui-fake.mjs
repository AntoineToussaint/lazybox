// The fake Runner's MCP servers: what GetMcpCatalog answers, and SaveMcpServer,
// RemoveMcpServer, SetMcpServerEnabled and ImportMcpServer. Explicitly fake:
// nothing is started or connected to. Like the Runner (mcpservers), a value
// is write-only: the catalog names environment variables and headers, an
// empty value keeps the saved one, and a name left out is dropped.
export function createMcpFake({ mutations }) {
  /** name -> { transport, command, args, env, url, headers, disabled } */
  const servers = new Map();
  /** What the Runner found in the person's own configuration. */
  const found = [];
  const wire = (name, s) => ({ name, transport: s.transport, command: s.command || '', args: s.args || [], envNames: Object.keys(s.env || {}).sort(), url: s.url || '', headerNames: Object.keys(s.headers || {}).sort(), disabled: !!s.disabled, agents: s.agents || [] });
  const key = f => [f.source, f.file, f.project || '', f.name].join('\u001f');
  const catalog = () => ({
    servers: [...servers.entries()].sort(([a], [b]) => a.toLowerCase().localeCompare(b.toLowerCase())).map(([name, s]) => wire(name, s)),
    found: found.map(f => ({ server: wire(f.name, f), source: f.source, file: f.file, project: f.project || '', note: f.note || '', key: key(f), managed: servers.has(f.name) })),
  });
  const merged = (old = {}, pairs = []) => {
    const out = {};
    for (const p of pairs) { const value = p.value || old[p.name]; if (value) out[p.name] = value; }
    return out;
  };
  /** What a running conversation's agent lists (/mcp); null answers the line alone, as an agent without the list does. */
  let live = null;
  const data = value => Buffer.from(JSON.stringify(value)).toString('base64');
  const label = s => s.status === 'connected' ? `${s.name} (${s.tools} ${s.tools === 1 ? 'tool' : 'tools'})` : `${s.name} (${s.status === 'needs-auth' ? 'sign-in required' : s.status})`;
  const statusEvent = () => live
    ? { type: 'mcp_servers', text: live.length ? `MCP servers: ${live.map(label).join(' · ')}` : 'No MCP servers are configured for this conversation. Add them in Settings → MCP servers.', providerDataJson: data({ servers: live }) }
    : { type: 'mcp_servers', text: 'MCP servers: fixture (2 tools)' };
  return {
    servers, found, statusEvent,
    /** The servers the running agent lists from now on. */
    setLive(list) { live = list; },
    /** One action on a listed server, like the agents: what happened, then the list again. */
    act({ name, action }) {
      const server = (live || []).find(s => s.name === name);
      if (!server || !(server.actions || []).includes(action)) return { error: `${name} does not take that` };
      if (action === 'sign_in') return { events: [{ type: 'mcp_sign_in', name, text: `Sign in to ${name}`, providerDataJson: data({ name, url: `https://auth.example/authorize?server=${name}` }) }] };
      if (action === 'disable') Object.assign(server, { connectedTools: server.connectedTools || server.toolNames || [], status: 'disabled', tools: 0, toolNames: [], actions: ['enable'] });
      else Object.assign(server, { status: 'connected', tools: (server.connectedTools || server.toolNames || []).length, toolNames: server.connectedTools || server.toolNames || [], actions: ['disable', 'reconnect'], error: '' });
      return { events: [statusEvent()] };
    },
    /** The browser came back from a sign-in: the agent says so and lists again. */
    signedIn(name, tools = []) {
      const server = (live || []).find(s => s.name === name);
      Object.assign(server, { status: 'connected', tools: tools.length, toolNames: tools, actions: [] });
      return [{ type: 'mcp_signed_in', name, status: 'completed' }, statusEvent()];
    },
    /** A server in the person's Claude Code or Codex configuration. */
    discover(server) { found.push(server); },
    /** RPCs this fake answers, or undefined. */
    handle(method, body) {
      if (method === 'GetMcpCatalog') return { value: catalog() };
      if (!['SaveMcpServer', 'RemoveMcpServer', 'SetMcpServerEnabled', 'ImportMcpServer'].includes(method)) return undefined;
      mutations.push({ method, body });
      if (method === 'SaveMcpServer') {
        if (/^lazybox/i.test(body.name || '')) return { error: { code: 'failed_precondition', message: `"${body.name}" is a name Lazybox keeps for its own tools` } };
        const old = servers.get(body.name);
        servers.set(body.name, { transport: body.transport || 'stdio', command: body.command || '', args: body.args || [], env: merged(old?.env, body.env), url: body.url || '', headers: merged(old?.headers, body.headers), disabled: !!body.disabled, agents: [...(body.agents || [])].sort() });
      }
      if (method === 'RemoveMcpServer' && !servers.delete(body.name)) return { error: { code: 'failed_precondition', message: 'no such MCP server' } };
      if (method === 'SetMcpServerEnabled') {
        const server = servers.get(body.name);
        if (!server) return { error: { code: 'failed_precondition', message: 'no such MCP server' } };
        server.disabled = !body.enabled;
      }
      if (method === 'ImportMcpServer') {
        const f = found.find(candidate => key(candidate) === body.key);
        if (!f) return { error: { code: 'failed_precondition', message: 'that MCP server is no longer in the configuration it was found in' } };
        if (servers.has(f.name)) return { error: { code: 'failed_precondition', message: `Lazybox already has an MCP server named ${f.name}; remove or rename it first` } };
        servers.set(f.name, { transport: f.transport, command: f.command || '', args: f.args || [], env: { ...(f.env || {}) }, url: f.url || '', headers: { ...(f.headers || {}) }, disabled: !!f.disabled });
      }
      return { value: catalog() };
    },
  };
}
