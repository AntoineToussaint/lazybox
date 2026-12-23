import { useEffect, useState } from 'react';
import { Code, ConnectError } from '@lazybox/client-core';
import { useRunner } from './RunnerContext';

export function LinearSettings() {
  const { api } = useRunner();
  const [workspace, setWorkspace] = useState<string>();
  const [key, setKey] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  useEffect(() => {
    const control = new AbortController();
    api.getLinearConnection({}, { signal: control.signal }).then(
      result => { if (!control.signal.aborted) { setWorkspace(result.workspace); setError(result.problem); } },
      reason => {
        const failure = ConnectError.from(reason);
        if (!control.signal.aborted && failure.code !== Code.Unimplemented) setError(failure.rawMessage);
      });
    return () => control.abort();
  }, [api]);

  async function update() {
    const token = key.trim();
    setKey('');
    setBusy(true);
    setError('');
    try {
      const result = workspace ? await api.disconnectLinear({}) : await api.connectLinear({ token });
      setWorkspace(result.workspace);
    } catch (reason) {
      setError(ConnectError.from(reason).rawMessage);
    } finally {
      setBusy(false);
    }
  }

  if (workspace === undefined && !error) return null;
  return <section className="github-settings" aria-label="Linear connection">
    <div className="subscriptions-heading">
      <div><h2>Linear</h2><p>Start tasks from Linear issues. Agents can read the linked issue and its direct children through Lazybox.</p></div>
      {workspace && <span className="github-connected">Connected to {workspace}</span>}
    </div>
    {error && <p className="settings-error" role="alert">{error}</p>}
    {workspace ? <button type="button" disabled={busy} onClick={() => void update()}>Disconnect Linear</button>
      : workspace === '' && <div className="github-setup">
        <p>In Linear → Settings → Account → Security &amp; Access, create a personal API key with Read permission only. The Runner stores it privately.</p>
        <form onSubmit={event => { event.preventDefault(); void update(); }}>
          <input type="password" autoComplete="off" aria-label="Linear API key" placeholder="Personal API key" value={key} disabled={busy} onChange={event => setKey(event.target.value)}/>
          <button disabled={busy || !key.trim()}>{busy ? 'Checking key…' : 'Connect Linear'}</button>
        </form>
      </div>}
  </section>;
}
