import { createContext, useContext, useState } from 'react';
import { Icon } from './Icons';
import { useRunner } from './RunnerContext';
import { actionEnabled, runAction, useActionRevision } from './actions';
import { settingsError } from './settings-parts';
import { ACTION_LABELS, MCP_CARD_OPERATION, statusGroups, statusHint, statusSummary, statusText, type McpStatus, type McpStatusList } from './mcp-model';
import './mcp.css';

/**
 * Whether this client may ask the agent about its servers and change them. A
 * paired device may not: a server turned off or reconnected is a setting,
 * and a device answers and sends (device_auth.go). It reads the card.
 */
export const McpCardControls = createContext(true);

const STATUS_ICON: Record<McpStatus['status'], string> = { connected: 'check', 'needs-auth': 'alert', failed: 'cross', starting: 'pending', disabled: 'skip' };

/**
 * What /mcp shows in a conversation: the MCP servers its agent has, by where
 * they are configured, each with its state, its tools and what can be done
 * about it now (reconnect, off and on, sign in). An action goes to the
 * running agent, which lists its servers again: the conversation's newest
 * list replaces this card.
 */
export function McpServersCard({ list, sessionId, agentName }: { list: McpStatusList; sessionId: string; agentName: string }) {
  const { api } = useRunner();
  const controls = useContext(McpCardControls);
  // Settings open from the main window; a conversation's own window and a phone have none.
  useActionRevision();
  const manage = actionEnabled('settings.open');
  const [busy, setBusy] = useState('');
  const [error, setError] = useState('');
  const groups = statusGroups(list.servers, agentName);
  /** Sends one operation to the agent; its answer arrives as the next list. */
  const send = async (key: string, operation: { case: 'listMcpServers'; value: {} } | { case: 'mcpServer'; value: { name: string; action: string } }, failed: string) => {
    if (!sessionId || busy) return;
    setBusy(key); setError('');
    try {
      const receipt = await api.apply({ sessionId, operationId: MCP_CARD_OPERATION + crypto.randomUUID(), operation }, { timeoutMs: 30000 });
      if (receipt.delivery === 'failed') setError(receipt.error || failed);
    } catch (e) { setError(settingsError(e, 'do that')); } finally { setBusy(''); }
  };
  const act = (server: McpStatus, action: string) => void send(`${server.name}:${action}`, { case: 'mcpServer', value: { name: server.name, action } }, `Could not ${ACTION_LABELS[action]?.toLowerCase() || action} ${server.name}.`);
  return <section className="mcp-card" aria-label="MCP servers of this conversation">
    <header className="mcp-card-head">
      <span className="mcp-card-icon"><Icon name="puzzle" size={15}/></span>
      <div className="mcp-card-title"><strong>MCP servers</strong><small>{statusSummary(list)}</small></div>
      <div className="mcp-card-tools">
        {controls && <button type="button" disabled={!!busy} onClick={() => void send('refresh', { case: 'listMcpServers', value: {} }, 'Could not list MCP servers.')} aria-label="Refresh the MCP servers"><Icon name="refresh" size={12}/>{busy === 'refresh' ? 'Checking…' : 'Refresh'}</button>}
        {manage && <button type="button" onClick={() => runAction('settings.open', 'mcp')}><Icon name="sliders" size={12}/>Manage…</button>}
      </div>
    </header>
    {!groups.length && <p className="mcp-card-empty">No MCP servers in this conversation. {manage ? <button type="button" className="link" onClick={() => runAction('settings.open', 'mcp')}>Add them in Settings → MCP servers</button> : 'Add them in Settings → MCP servers'}; new conversations get them.</p>}
    {groups.map(group => <div key={group.key} className="mcp-card-group" role="group" aria-label={group.title}>
      <h4>{group.title}<small>{group.servers.length}</small></h4>
      <ul>
        {group.servers.map(server => {
          const hint = statusHint(server), detail = server.toolNames.length > 0 || !!server.url;
          return <li key={server.name} className={`mcp-card-row is-${server.status}`}>
            <details>
              <summary aria-label={`${server.name}: ${statusText(server)}`}>
                <span className="mcp-card-status" aria-hidden="true"><Icon name={STATUS_ICON[server.status]} size={12}/></span>
                <span className="mcp-card-name">{server.name}</span>
                <span className="mcp-card-state">{statusText(server)}</span>
              </summary>
              {detail && <div className="mcp-card-detail">
                {server.url && <small className="mono">{server.url}</small>}
                {server.toolNames.length > 0 && <ul className="mcp-card-toolnames" aria-label={`Tools of ${server.name}`}>{server.toolNames.map(tool => <li key={tool}>{tool}</li>)}</ul>}
              </div>}
            </details>
            <div className="mcp-card-actions">
              {controls && server.actions.map(action => <button key={action} type="button" disabled={!!busy} className={action === 'sign_in' ? 'primary' : undefined} onClick={() => act(server, action)} aria-label={`${ACTION_LABELS[action] || action} ${server.name}`}>{busy === `${server.name}:${action}` ? '…' : ACTION_LABELS[action] || action}</button>)}
            </div>
            {hint && <small className="mcp-card-hint" role="note">{hint}</small>}
          </li>;
        })}
      </ul>
    </div>)}
    {list.more && <p className="mcp-card-empty">The agent has more servers than it listed.</p>}
    {error && <p className="mcp-card-error" role="alert">{error}</p>}
  </section>;
}
