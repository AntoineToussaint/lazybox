import { useCallback, useEffect, useId, useRef, useState, type FormEvent } from 'react';
import type { McpCatalog, McpServer } from '@lazybox/protocol';
import { Icon } from './Icons';
import { useRunner } from './RunnerContext';
import { SettingsGroup, SettingsHeader, settingsError } from './settings-parts';
import { agentsLabel, blankDraft, draftOf, foundRows, reachNote, saveRequest, serverTarget, transportLabel, type McpDraft } from './mcp-model';
import { agentTitle, isAcp } from './providers';
import { useProviderAvailability } from './useProviderAvailability';
import './mcp.css';

const serverIcon = (transport: string) => transport === 'stdio' ? 'terminal' : 'globe';

/**
 * Settings → MCP servers: the one list of MCP servers Lazybox gives every
 * coding agent, whichever provider and subscription runs it (MCP.md), and
 * the servers found in the person's own Claude Code and Codex configuration,
 * each added with one click. Environment and header values are written once
 * and never shown again.
 */
export function McpSettings({ onOpenAgents }: { onOpenAgents?(): void }) {
  const { api } = useRunner();
  const [catalog, setCatalog] = useState<McpCatalog>();
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState('');
  const [draft, setDraft] = useState<McpDraft | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [note, setNote] = useState('');
  const load = useCallback(async () => {
    setLoading(true); setLoadError('');
    try { setCatalog(await api.getMcpCatalog({}, { timeoutMs: 15000 })); }
    catch (e) { setLoadError(settingsError(e, 'load')); }
    finally { setLoading(false); }
  }, [api]);
  useEffect(() => { void load(); }, [load]);
  /** Runs one change; the Runner answers with the catalog after it. */
  const change = async (run: () => Promise<McpCatalog>, done: string) => {
    setBusy(true); setError(''); setNote('');
    try { setCatalog(await run()); setNote(done); return true; }
    catch (e) { setError(settingsError(e)); return false; }
    finally { setBusy(false); }
  };
  // The agents a server can be given to: Claude, Codex, and the ACP agents this Runner can start.
  const availability = useProviderAvailability();
  const providers = (availability.report?.providers || []).filter(p => !isAcp(p.provider) || p.installed || p.acp?.custom);
  const agents = [...new Map([{ provider: 'claude', title: 'Claude' }, { provider: 'codex', title: 'Codex' }, ...providers.filter(p => p.provider !== 'claude' && p.provider !== 'codex').map(p => ({ provider: p.provider, title: p.title || agentTitle(p.provider) }))].map(a => [a.provider, a.title]))].map(([provider, title]) => ({ provider, title }));
  const titleOf = (provider: string) => agents.find(a => a.provider === provider)?.title || agentTitle(provider, [], provider);
  const servers = catalog?.servers || [];
  const rows = foundRows(catalog?.found || []);
  const fresh = rows.filter(row => row.state === 'new');
  // A project's .mcp.json comes with the repository, not from the person: each of its servers is added on its own.
  const bulk = fresh.filter(row => row.found.source !== 'project');
  const remove = (server: McpServer) => {
    if (!window.confirm(`Remove ${server.name}? Conversations already running keep it until they restart.`)) return;
    void change(() => api.removeMcpServer({ name: server.name }), `${server.name} removed.`);
  };
  const addAll = async () => {
    setBusy(true); setError(''); setNote('');
    let added = 0;
    const failed: string[] = [];
    // One that cannot be added does not stop the ones after it.
    for (const row of bulk) {
      try { setCatalog(await api.importMcpServer({ key: row.found.key })); added++; }
      catch (e) { failed.push(`${row.found.server?.name || 'A server'}: ${settingsError(e)}`); }
    }
    if (added) setNote(`${added} ${added === 1 ? 'server' : 'servers'} added. New conversations get them.`);
    if (failed.length) setError(failed.join(' '));
    setBusy(false);
  };
  return <section className="mcp-settings" aria-labelledby="mcp-settings-title">
    <SettingsHeader id="mcp-settings-title" title="MCP servers" description={<>The tools and data your agents reach through the <a href="https://modelcontextprotocol.io" target="_blank" rel="noreferrer">Model Context Protocol</a>. Lazybox keeps one list, apart from any agent’s own configuration, and gives each server to every coding agent or only to the agents you choose (Claude, Codex, an ACP agent), on any subscription.</>}
      actions={<button type="button" disabled={loading} onClick={() => void load()}><Icon name="refresh" size={13}/>{loading ? 'Checking…' : 'Check again'}</button>}/>
    {!catalog && loading && <p className="settings-empty" role="status">Reading MCP servers from the Runner…</p>}
    {loadError && !catalog && <p className="settings-error" role="alert">{loadError}</p>}
    {catalog && <SettingsGroup title="In Lazybox" description={servers.length ? 'Given to the agents each one names, in conversations started from now on. A running conversation keeps the servers it started with.' : undefined}>
      {!servers.length && !draft && <p className="mcp-none">No MCP servers yet. Add one below{fresh.length ? ', or bring over the ones found on this computer' : ''}.</p>}
      <ul className="mcp-list" aria-label="MCP servers in Lazybox">
        {servers.map(server => <li key={server.name} className={`mcp-server${server.disabled ? ' is-off' : ''}`}>
          <span className="mcp-server-icon"><Icon name={serverIcon(server.transport)} size={17}/></span>
          <div className="mcp-server-text">
            <div className="mcp-server-name"><strong>{server.name}</strong><span className="mcp-tag">{transportLabel(server.transport)}</span><span className="mcp-tag mcp-agents" title="The agents it is given to">{agentsLabel(server.agents, titleOf, agents.map(a => a.provider))}</span><span className={`mcp-state tone-${server.disabled ? 'muted' : 'ok'}`}>{server.disabled ? 'Off' : 'On'}</span></div>
            <code className="mcp-server-target">{serverTarget(server)}</code>
            {server.envNames.length > 0 && <small>Environment: {server.envNames.join(', ')}</small>}
            {server.headerNames.length > 0 && <small>Headers: {server.headerNames.join(', ')}</small>}
            {reachNote(server.transport) && <small>{reachNote(server.transport)}</small>}
          </div>
          <div className="mcp-server-actions">
            <span className="settings-switch"><input type="checkbox" role="switch" aria-label={`Give ${server.name} to new agents`} disabled={busy} checked={!server.disabled} onChange={e => void change(() => api.setMcpServerEnabled({ name: server.name, enabled: e.target.checked }), e.target.checked ? `${server.name} is on for new conversations.` : `${server.name} is off for new conversations.`)}/></span>
            <button type="button" disabled={busy} onClick={() => { setDraft(draftOf(server)); setNote(''); setError(''); }} aria-label={`Edit ${server.name}`}><Icon name="pencil" size={13}/>Edit</button>
            <button type="button" disabled={busy} onClick={() => remove(server)} aria-label={`Remove ${server.name}`}>Remove</button>
          </div>
        </li>)}
      </ul>
      {!draft && <button type="button" className="mcp-add" onClick={() => { setDraft({ ...blankDraft }); setNote(''); setError(''); }}><Icon name="plus" size={13}/>Add an MCP server…</button>}
      {draft && <ServerForm key={draft.editing ? draft.name : 'new'} draft={draft} busy={busy} taken={servers.map(s => s.name)} agents={[...agents, ...draft.agents.filter(provider => !agents.some(a => a.provider === provider)).map(provider => ({ provider, title: titleOf(provider) }))]} onCancel={() => setDraft(null)} onSave={async request => {
        if (await change(() => api.saveMcpServer(request), `${request.name} saved. New conversations get it.`)) setDraft(null);
      }}/>}
      {error && <p className="settings-inline-error" role="alert">{error}</p>}
      {note && <p className="settings-saved" role="status"><Icon name="check" size={14}/>{note}</p>}
    </SettingsGroup>}
    {catalog && rows.length > 0 && <SettingsGroup title="Found on this computer" description="Configured in Claude Code or Codex on the Runner’s computer. A Lazybox subscription runs its agent in a configuration of its own, so these do not reach your conversations until you add them here.">
      {bulk.length > 1 && <div className="mcp-found-head"><span>{fresh.length} servers are not in Lazybox yet.{bulk.length < fresh.length && ' A project’s .mcp.json servers are added one at a time.'}</span><button type="button" disabled={busy} onClick={() => void addAll()}><Icon name="download" size={13}/>Add all {bulk.length}</button></div>}
      <ul className="mcp-list" aria-label="MCP servers found on this computer">
        {rows.map(({ found, label, state }) => found.server && <li key={found.key} className={`mcp-server${state === 'new' ? '' : ' is-off'}`}>
          <span className="mcp-server-icon"><Icon name={serverIcon(found.server.transport)} size={17}/></span>
          <div className="mcp-server-text">
            <div className="mcp-server-name"><strong>{found.server.name}</strong><span className="mcp-tag" title={found.file}>{label}</span><span className="mcp-tag">{transportLabel(found.server.transport)}</span></div>
            <code className="mcp-server-target">{serverTarget(found.server)}</code>
            {found.server.envNames.length > 0 && <small>Environment: {found.server.envNames.join(', ')}</small>}
            {found.server.headerNames.length > 0 && <small>Headers: {found.server.headerNames.join(', ')}</small>}
            {found.note && <small className="mcp-server-note" role="note">{found.note}</small>}
          </div>
          <div className="mcp-server-actions">
            {state === 'new'
              ? <button type="button" disabled={busy} onClick={() => void change(() => api.importMcpServer({ key: found.key }), `${found.server!.name} added. New conversations get it.`)} aria-label={`Add ${found.server.name} from ${label} to Lazybox`}><Icon name="plus" size={13}/>Add to Lazybox</button>
              : <span className="mcp-state tone-muted">{state === 'managed' ? 'In Lazybox' : 'Same name as above'}</span>}
          </div>
        </li>)}
      </ul>
    </SettingsGroup>}
    {catalog && <p className="mcp-footnote">In a running Claude or Codex conversation, <code>/mcp</code> shows the servers it connected to, with their tools, and lets you reconnect one or turn it off. Codex can sign in to a remote server from there; under Claude, give a server that wants a browser sign-in a token as an <code>Authorization</code> header instead. The connectors of your claude.ai account (Gmail, Notion…) are Claude’s own and are turned on under {onOpenAgents ? <button type="button" className="link" onClick={onOpenAgents}>Agents &amp; workspaces</button> : 'Agents & workspaces'}.</p>}
  </section>;
}

/** Adding a server, or changing one: its name, what starts or reaches it, and its secrets. */
function ServerForm({ draft, busy, taken, agents, onCancel, onSave }: { draft: McpDraft; busy: boolean; taken: readonly string[]; agents: { provider: string; title: string }[]; onCancel(): void; onSave(request: NonNullable<ReturnType<typeof saveRequest>['request']>): void }) {
  const [value, setValue] = useState(draft);
  const [tried, setTried] = useState(false);
  const id = useId();
  const first = useRef<HTMLInputElement>(null);
  useEffect(() => { first.current?.focus(); }, []);
  const parsed = saveRequest(value, taken);
  const local = value.transport === 'stdio';
  const submit = (event: FormEvent) => { event.preventDefault(); setTried(true); if (parsed.request && !busy) onSave(parsed.request); };
  const kept = draft.editing ? ' Leave a value empty to keep the saved one; remove a line to drop it.' : ' Values stay on the Runner and are never shown again.';
  return <form className="mcp-form" onSubmit={submit} onKeyDown={event => { if (event.key === 'Escape') { event.stopPropagation(); onCancel(); } }} aria-label={draft.editing ? `Edit ${draft.name}` : 'Add an MCP server'}>
    <h4>{draft.editing ? `Edit ${draft.name}` : 'Add an MCP server'}</h4>
    <div className="mcp-field"><label htmlFor={`${id}-name`}>Name</label><input ref={first} id={`${id}-name`} className="mono" value={value.name} maxLength={64} disabled={busy || draft.editing} spellCheck={false} autoComplete="off" placeholder="github" aria-describedby={`${id}-name-hint`} onChange={e => setValue({ ...value, name: e.target.value })}/>
      <small id={`${id}-name-hint`}>{draft.editing ? 'A server keeps its name: agents call its tools by it.' : <>Agents call its tools <code>mcp__{value.name.trim() || 'name'}__tool</code>.</>}</small></div>
    <div className="mcp-field"><span id={`${id}-kind`}>Kind</span>
      <div className="mcp-kind" role="group" aria-labelledby={`${id}-kind`}>
        <button type="button" aria-pressed={local} disabled={busy} onClick={() => setValue({ ...value, transport: 'stdio' })}>Local program</button>
        <button type="button" aria-pressed={!local} disabled={busy} onClick={() => setValue({ ...value, transport: local ? 'http' : value.transport })}>Remote URL</button>
      </div></div>
    {local ? <>
      <div className="mcp-field"><label htmlFor={`${id}-command`}>Command line</label><input id={`${id}-command`} className="mono" value={value.command} disabled={busy} spellCheck={false} autoComplete="off" placeholder="npx -y @modelcontextprotocol/server-github" aria-describedby={`${id}-command-hint`} onChange={e => setValue({ ...value, command: e.target.value })}/>
        <small id={`${id}-command-hint`}>What starts the server on the Runner’s computer; it speaks MCP over its standard streams.</small></div>
      <div className="mcp-field"><label htmlFor={`${id}-env`}>Environment</label><textarea id={`${id}-env`} className="mono" rows={3} value={value.env} disabled={busy} spellCheck={false} placeholder="GITHUB_TOKEN=…" aria-describedby={`${id}-env-hint`} onChange={e => setValue({ ...value, env: e.target.value })}/>
        <small id={`${id}-env-hint`}>Optional. One NAME=value per line.{kept}</small></div>
    </> : <>
      <div className="mcp-field"><label htmlFor={`${id}-url`}>URL</label><input id={`${id}-url`} className="mono" value={value.url} disabled={busy} spellCheck={false} autoComplete="off" placeholder="https://mcp.example.com/mcp" onChange={e => setValue({ ...value, url: e.target.value })}/></div>
      <div className="mcp-field"><label htmlFor={`${id}-transport`}>Transport</label>
        <select id={`${id}-transport`} value={value.transport} disabled={busy} aria-describedby={`${id}-transport-hint`} onChange={e => setValue({ ...value, transport: e.target.value })}>
          <option value="http">Streamable HTTP (recommended)</option>
          <option value="sse">SSE (older servers)</option>
        </select>
        <small id={`${id}-transport-hint`}>{reachNote(value.transport)}</small></div>
      <div className="mcp-field"><label htmlFor={`${id}-headers`}>Headers</label><textarea id={`${id}-headers`} className="mono" rows={3} value={value.headers} disabled={busy} spellCheck={false} placeholder="Authorization: Bearer …" aria-describedby={`${id}-headers-hint`} onChange={e => setValue({ ...value, headers: e.target.value })}/>
        <small id={`${id}-headers-hint`}>Optional. One Name: value per line.{kept}</small></div>
    </>}
    <fieldset className="mcp-field mcp-for" disabled={busy}>
      <legend>Agents</legend>
      <label><input type="radio" name={`${id}-for`} checked={!value.agents.length} onChange={() => setValue({ ...value, agents: [] })}/>Every agent</label>
      <label><input type="radio" name={`${id}-for`} checked={value.agents.length > 0} onChange={() => setValue({ ...value, agents: value.agents.length ? value.agents : [agents[0]?.provider || 'claude'] })}/>Only these</label>
      {value.agents.length > 0 && <div className="mcp-for-agents" role="group" aria-label="Agents given this server">
        {agents.map(a => <label key={a.provider}><input type="checkbox" checked={value.agents.includes(a.provider)} onChange={e => setValue({ ...value, agents: e.target.checked ? [...value.agents, a.provider] : value.agents.filter(p => p !== a.provider) })}/>{a.title}</label>)}
      </div>}
      <small>{value.agents.length ? 'Unticking every agent gives it to all of them again.' : 'Claude, Codex and each ACP agent you run, now and later.'}</small>
    </fieldset>
    {tried && parsed.error && <p className="settings-inline-error" role="alert">{parsed.error}</p>}
    <div className="mcp-form-actions">
      <button type="button" onClick={onCancel} disabled={busy}>Cancel</button>
      <button className="primary" disabled={busy}>{busy ? 'Saving…' : draft.editing ? 'Save' : 'Add server'}</button>
    </div>
  </form>;
}
