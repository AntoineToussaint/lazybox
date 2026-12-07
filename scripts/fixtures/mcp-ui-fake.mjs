// The fake Runner's MCP servers: what GetMcpCatalog answers, and SaveMcpServer,
// RemoveMcpServer, SetMcpServerEnabled, ImportMcpServer, AddMcpPreset,
// StartMcpSignIn, CompleteMcpSignIn, SignOutMcpServer and RefreshMcpConnectors. Explicitly fake:
// nothing is started or connected to, no service is signed in to (a test
// finishes a sign-in with signInDone), and no claude.ai account is asked.
// Like the Runner (mcpservers), a value is write-only: the catalog names
// environment variables and headers, an empty value keeps the saved one, and
// a name left out is dropped.
export function createMcpFake({ mutations, ignoreLocal = () => false }) {
  /** name -> { transport, command, args, env, url, headers, disabled, agents, oauth, preset, signIn, signInError } */
  const servers = new Map();
  /** What the Runner found in the person's own configuration. */
  const found = [];
  /** The services offered (McpPreset), and the claude.ai connectors of each Claude subscription. */
  const presets = [];
  const accounts = [];
  /** What the next RefreshMcpConnectors lists, by profile id. */
  const nextConnectors = new Map();
  const wire = (name, s) => ({ name, transport: s.transport, command: s.command || '', args: s.args || [], envNames: Object.keys(s.env || {}).sort(), url: s.url || '', headerNames: Object.keys(s.headers || {}).sort(), disabled: !!s.disabled, agents: s.agents || [],
    oauth: !!s.oauth, signIn: s.oauth ? s.signIn || 'needs-sign-in' : '', preset: s.preset || '', signInError: s.signInError || '' });
  const key = f => [f.source, f.file, f.project || '', f.name].join('\u001f');
  // In use, as the Runner says it: configured for every project, agents not limited to Lazybox's servers, none of its name in Lazybox.
  // Unlike the Runner, only a server discovered with inUse: true is, so a test opts in.
  const inUse = f => !!f.inUse && !f.project && !ignoreLocal() && !servers.has(f.name);
  const catalog = () => ({
    servers: [...servers.entries()].sort(([a], [b]) => a.toLowerCase().localeCompare(b.toLowerCase())).map(([name, s]) => wire(name, s)),
    found: found.map(f => ({ server: wire(f.name, f), source: f.source, file: f.file, project: f.project || '', note: f.note || '', key: key(f), managed: servers.has(f.name), inUse: inUse(f) })),
    presets: presets.map(p => ({ transport: 'http', auth: 'oauth', ...p, added: servers.has(p.name) })),
    connectorAccounts: accounts.map(a => ({ ...a })),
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
    /** A service offered under Services (McpPreset's fields). */
    offer(preset) { presets.push(preset); },
    /** A Claude subscription's claude.ai connectors as last listed (McpConnectorAccount's fields), and what the next refresh lists. */
    account(entry, next) { accounts.push(entry); if (next) nextConnectors.set(entry.profileId, next); },
    /** The browser came back from the sign-in StartMcpSignIn began: signed in, or the reason it failed. */
    signInDone(name, failure = '') { const s = servers.get(name); Object.assign(s, failure ? { signIn: 'needs-sign-in', signInError: failure } : { signIn: 'signed-in', signInError: '' }); },
    /** RPCs this fake answers, or undefined. */
    handle(method, body) {
      if (method === 'GetMcpCatalog') return { value: catalog() };
      if (!['SaveMcpServer', 'RemoveMcpServer', 'SetMcpServerEnabled', 'ImportMcpServer', 'AddMcpPreset', 'StartMcpSignIn', 'CompleteMcpSignIn', 'SignOutMcpServer', 'RefreshMcpConnectors'].includes(method)) return undefined;
      mutations.push({ method, body });
      if (method === 'AddMcpPreset') {
        const p = presets.find(candidate => candidate.id === body.id);
        if (!p) return { error: { code: 'not_found', message: 'no such MCP service' } };
        if (servers.has(p.name)) return { error: { code: 'failed_precondition', message: `Lazybox already has an MCP server named ${p.name}` } };
        servers.set(p.name, { transport: p.transport || 'http', url: p.url, oauth: (p.auth || 'oauth') === 'oauth', preset: p.id, signIn: 'needs-sign-in' });
        return { value: catalog() };
      }
      if (method === 'StartMcpSignIn') {
        const s = servers.get(body.name);
        if (!s?.oauth) return { error: { code: 'failed_precondition', message: `${body.name} does not sign in through the browser` } };
        Object.assign(s, { signIn: 'signing-in', signInError: '' });
        return { value: { url: `https://auth.example/authorize?server=${body.name}` } };
      }
      if (method === 'CompleteMcpSignIn') {
        // The address a browser on another computer ended on: its state must be this sign-in's.
        const s = servers.get(body.name);
        if (s?.signIn !== 'signing-in') return { error: { code: 'failed_precondition', message: `no sign-in to ${body.name} is waiting: start it again` } };
        if (!/[?&]state=current(&|$)/.test(body.address || '')) return { error: { code: 'failed_precondition', message: 'that address is from another sign-in' } };
        Object.assign(s, { signIn: 'signed-in', signInError: '' });
        return { value: catalog() };
      }
      if (method === 'SignOutMcpServer') {
        const s = servers.get(body.name);
        if (!s) return { error: { code: 'failed_precondition', message: 'no such MCP server' } };
        s.signIn = 'needs-sign-in';
        return { value: catalog() };
      }
      if (method === 'RefreshMcpConnectors') {
        // A subscription that could not be listed keeps when it last was.
        for (const a of accounts) if (nextConnectors.has(a.profileId)) { const next = nextConnectors.get(a.profileId); Object.assign(a, { error: '' }, next, next.error ? {} : { listedAt: String(Math.floor(Date.now() / 1000)) }); }
        return { value: catalog() };
      }
      if (method === 'SaveMcpServer') {
        if (/^lazybox/i.test(body.name || '')) return { error: { code: 'failed_precondition', message: `"${body.name}" is a name Lazybox keeps for its own tools` } };
        const old = servers.get(body.name);
        servers.set(body.name, { transport: body.transport || 'stdio', command: body.command || '', args: body.args || [], env: merged(old?.env, body.env), url: body.url || '', headers: merged(old?.headers, body.headers), disabled: !!body.disabled, agents: [...(body.agents || [])].sort(),
          oauth: !!body.oauth, preset: old?.preset || '', signIn: body.oauth ? old?.signIn : '', signInError: body.oauth ? old?.signInError : '' });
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
