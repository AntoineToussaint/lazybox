import { humanError, panelError } from './human-error';
import { useEffect, useRef, useState } from 'react';
import { Code, ConnectError } from '@lazybox/client-core';
import type { GitHubConnection, GitHubSignIn } from '@lazybox/protocol';
import { useRunner } from './RunnerContext';
import './github.css';

/**
 * This Runner's GitHub connection, in pieces: the state and its actions
 * (`useGitHubConnection`), the way in (`GitHubConnect`) and the way out
 * (`GitHubAccountActions`). Settings → Integrations, the first-run setup and
 * the repository picker's Connections & folders dialog all use them, so a
 * person meets one GitHub connection, wherever they start.
 */
export type GitHubHost = { openSignIn?(url: string): Promise<void>; copySignInCode?(code: string): Promise<void> };
const waiting = (flow?: GitHubSignIn) => flow?.state === 'awaiting_login';
// GitHub pre-fills a classic token's scopes and note from these query parameters.
const TOKEN_URL = 'https://github.com/settings/tokens/new?scopes=repo&description=Lazybox';

export type GitHub = ReturnType<typeof useGitHubConnection>;
export function useGitHubConnection({ openSignIn, copySignInCode, onConnectionChange }: GitHubHost & { onConnectionChange?(): void }) {
  const { api } = useRunner();
  const [connection, setConnection] = useState<GitHubConnection>();
  const [flow, setFlow] = useState<GitHubSignIn>();
  const [error, setError] = useState('');
  const [unsupported, setUnsupported] = useState(false);
  const [busy, setBusy] = useState('');
  const busyRef = useRef(false);
  const requestKey = useRef('');
  const [copied, setCopied] = useState(false);
  const lifetime = useRef<AbortController | null>(null);
  useEffect(() => { const control = new AbortController(); lifetime.current = control; return () => control.abort(); }, []);
  const readConnection = async (signal?: AbortSignal) => {
    const state = await api.getGitHubConnection({}, { signal });
    if (signal?.aborted) return;
    setConnection(state); setFlow(state.pendingSignIn);
    return state;
  };
  useEffect(() => {
    const control = new AbortController();
    void readConnection(control.signal).catch(error => {
      if (control.signal.aborted) return;
      if (ConnectError.from(error).code === Code.Unimplemented) setUnsupported(true);
      else setError(humanError(error));
    });
    return () => control.abort();
  }, [api]);
  useEffect(() => {
    if (!flow?.id || !waiting(flow)) return;
    const control = new AbortController(); let pending = false;
    const poll = async () => {
      if (pending) return; pending = true;
      try {
        const next = await api.getGitHubSignIn({ id: flow.id }, { signal: control.signal });
        if (control.signal.aborted) return;
        if (next.state === 'connected') {
          // Keep the polling effect alive until the connected identity has loaded.
          // Changing flow state first would abort this request in effect cleanup.
          await readConnection(control.signal); onConnectionChange?.(); requestKey.current = '';
        } else setFlow(next);
        setError('');
      } catch (error) { const shown = panelError(error); if (!control.signal.aborted && shown) setError(shown); }
      finally { pending = false; }
    };
    const timer = setInterval(() => void poll(), 1500); void poll();
    return () => { control.abort(); clearInterval(timer); };
  }, [api, flow?.id, flow?.state]);
  const run = async (name: string, action: (signal: AbortSignal) => Promise<void>) => {
    if (busyRef.current) return; busyRef.current = true; setBusy(name); setError('');
    const signal = lifetime.current!.signal;
    try { await action(signal); } catch (error) { if (!signal.aborted) setError(humanError(error)); }
    finally { busyRef.current = false; if (!signal.aborted) setBusy(''); }
  };
  const visit = async (url: string) => {
    const parsed = new URL(url);
    if (parsed.protocol !== 'https:' || parsed.hostname !== 'github.com' || parsed.username || parsed.password || parsed.port) throw new Error('Expected an official GitHub URL');
    if (openSignIn) await openSignIn(url); else window.open(url, '_blank', 'noopener,noreferrer');
  };
  return {
    connection, flow, error, unsupported, busy, copied,
    connected: connection?.state === 'connected',
    personal: connection?.authMethod === 'personal_token',
    signingIn: waiting(flow),
    open: (url: string) => run('Opening GitHub', () => visit(url)),
    retry: () => run('Refreshing', async signal => { await readConnection(signal); }),
    signIn: () => run('Connecting', async signal => {
      requestKey.current ||= crypto.randomUUID();
      const next = await api.beginGitHubSignIn({ requestKey: requestKey.current }, { signal });
      if (signal.aborted) return; setFlow(next); setCopied(false);
      if (next.signInUrl) await visit(next.signInUrl);
    }),
    cancelSignIn: () => run('Cancelling', async signal => {
      const result = await api.cancelGitHubSignIn({ id: flow!.id }, { signal });
      if (!signal.aborted) { setFlow(result); requestKey.current = ''; }
    }),
    dismissSignIn: () => { requestKey.current = ''; setFlow(undefined); },
    copyCode: () => run('Copying code', async () => {
      if (copySignInCode) await copySignInCode(flow!.userCode); else await navigator.clipboard.writeText(flow!.userCode);
      setCopied(true);
    }),
    connectToken: (token: string) => run('Checking token', async signal => {
      const state = await api.connectGitHubPersonalToken({ token }, { signal });
      if (!signal.aborted) { setConnection(state); setFlow(undefined); onConnectionChange?.(); }
    }),
    disconnect: () => run('Disconnecting', async signal => {
      const state = await api.disconnectGitHub({}, { signal });
      if (!signal.aborted) { setConnection(state); setFlow(undefined); onConnectionChange?.(); }
    }),
  };
}

export function GitHubMark({ size = 20 }: { size?: number }) {
  return <svg className="github-mark" width={size} height={size} viewBox="0 0 16 16" fill="currentColor" aria-hidden="true"><path d="M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82.64-.18 1.32-.27 2-.27.68 0 1.36.09 2 .27 1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.01 8.01 0 0 0 16 8c0-4.42-3.58-8-8-8z"/></svg>;
}

/** Everything before "connected": the first check, a token, the App's sign-in, and what went wrong. Nothing once connected, errors aside. */
export function GitHubConnect({ github }: { github: GitHub }) {
  const { connection, flow, error, busy, personal, signingIn, connected } = github;
  const [token, setToken] = useState('');
  if (github.unsupported) return <p className="settings-empty">This Runner needs an update to support GitHub connections. Your running sessions are unchanged.</p>;
  const offered = connection && !connected && !signingIn;
  return <div className="github-connect">
    {error && <p role="alert" className="settings-error">{error}<button type="button" onClick={() => void github.retry()}>Retry</button></p>}
    {!connection && !error && <p role="status" className="github-checking"><span className="github-spinner" aria-hidden="true"/>Checking your GitHub connection…</p>}
    {connection?.error && <p className="settings-error" role="alert">{connection.error}</p>}
    {offered && !personal && connection.clientId && <button type="button" className="github-app-button" disabled={!!busy} onClick={() => void github.signIn()}>Connect with GitHub App</button>}
    {offered && (personal || !connection.authMethod && connection.state !== 'needs_attention') && <div className="github-setup">
      <h3>Connect with a personal token</h3>
      <p>Lazybox finds every repository your account can see, your organizations’ included.</p>
      <form onSubmit={event => {
        // A portal still bubbles through React: the form holding the picker must not submit.
        event.preventDefault(); event.stopPropagation();
        const value = token.trim(); setToken(''); void github.connectToken(value);
      }}>
        <ol className="github-token-steps">
          <li><button type="button" disabled={!!busy} onClick={() => void github.open(TOKEN_URL)}>Create a token on GitHub ↗</button>
            <small>The <code>repo</code> scope and a name are filled in. Pick an expiration, then <strong>Generate token</strong>.</small></li>
          <li><label>Personal access token<input type="password" autoComplete="off" spellCheck={false} placeholder="ghp_…" value={token} disabled={!!busy} onChange={event => setToken(event.target.value)}/></label>
            <button className="primary" disabled={!!busy || !token.trim()} type="submit">Connect with token</button></li>
        </ol>
      </form>
      <details><summary>GitHub CLI or single sign-on?</summary>
        <p><strong>GitHub CLI:</strong> run <code>gh auth token</code> in a terminal and paste the output. It already has your organization and SSO access. Signing out of the CLI invalidates it.</p>
        <p><strong>Single sign-on:</strong> open <button type="button" className="github-link" disabled={!!busy} onClick={() => void github.open('https://github.com/settings/tokens')}>your tokens ↗</button>, choose <strong>Configure SSO</strong> next to the new one and <strong>Authorize</strong> each organization. Until then, its repositories stay hidden.</p>
      </details>
      <details><summary>Why a classic token?</summary>
        <p>The <code>repo</code> scope is the only GitHub token that reaches private repositories across several organizations. It also permits writes, which Lazybox uses for pull requests. A fine-grained token is limited to one owner and the repositories you select, and the organization may have to approve it.</p>
      </details>
      <p className="github-private">Saved privately on this Runner. Your Git, GitHub CLI and agent sign-ins stay unchanged.</p>
    </div>}
    {signingIn && <div className="github-sign-in"><h3>Finish signing in on GitHub</h3><p>Enter this code in your browser:</p>
      <div className="device-code-control"><input aria-label="GitHub sign-in code" readOnly value={flow!.userCode} onFocus={event => event.currentTarget.select()}/><button type="button" disabled={!!busy} onClick={() => void github.copyCode()}>{github.copied ? 'Copied' : 'Copy code'}</button></div>
      <div className="github-actions"><button type="button" onClick={() => void github.open(flow!.signInUrl)}>Open GitHub sign-in ↗</button><button type="button" disabled={!!busy} onClick={() => void github.cancelSignIn()}>Cancel sign-in</button></div>
      <p role="status" className="github-checking"><span className="github-spinner" aria-hidden="true"/>Waiting for authorization…</p></div>}
    {flow && !signingIn && flow.state !== 'connected' && <p role="status">{flow.error || `Sign-in ${flow.state}`}<button type="button" onClick={github.dismissSignIn}>Dismiss</button></p>}
    {busy && <p role="status" className="github-checking"><span className="github-spinner" aria-hidden="true"/>{busy}…</p>}
  </div>;
}

/** What a saved connection offers: which repositories the App sees, and leaving. */
export function GitHubAccountActions({ github }: { github: GitHub }) {
  const { connection, connected, personal, busy } = github;
  const [disconnecting, setDisconnecting] = useState(false);
  if (!connection || !connected && connection.state !== 'needs_attention' && (personal || !connection.appSlug)) return null;
  const leave = async () => { await github.disconnect(); setDisconnecting(false); };
  return <>
    <div className="github-actions">
      {connected && !personal && !disconnecting && <button type="button" disabled={!!busy} onClick={() => setDisconnecting(true)}>Use personal token…</button>}
      {!personal && connection.appSlug && <button type="button" disabled={!!busy} onClick={() => void github.open(`https://github.com/apps/${connection.appSlug}/installations/new`)}>Manage repository access ↗</button>}
      {(connected || connection.state === 'needs_attention') && <button type="button" disabled={!!busy} onClick={() => setDisconnecting(true)}>Disconnect</button>}
    </div>
    {disconnecting && (connected || connection.state === 'needs_attention') && <div className="github-confirm">
      <p>Disconnect this Runner to connect with a personal token or another account. Imported repositories and conversations stay here. You can revoke the token or App authorization separately in your GitHub settings.</p>
      <button type="button" disabled={!!busy} onClick={() => void leave()}>Disconnect this Runner</button><button type="button" onClick={() => setDisconnecting(false)}>Keep connected</button>
    </div>}
  </>;
}
