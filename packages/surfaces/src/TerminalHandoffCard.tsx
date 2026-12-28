import { createContext, useContext, useEffect, useState } from 'react';
import type { TerminalStatus } from '@lazybox/protocol';
import { stripAnsi } from './ansi';
import { Code, ConnectError, type RunnerClient } from '@lazybox/client-core';
import { reviewArgument, workspaceFolder } from './handoff-model';
import { Icon } from './Icons';
import { runAction } from './actions';
import { useRunner } from './RunnerContext';
import { requestTerminal } from './TerminalPanel';
import type { TerminalHandoff } from './transcript-model';

// Reconcile even virtualized cards. A Runner restart can lose the final event.
// Only the owner's live view sees a prompt. Never append it to the transcript.
type Live = Map<string, TerminalStatus | null>;
export const LiveHandoffs = createContext<Live>(new Map());
export function useLiveHandoffs(api: RunnerClient, running: TerminalHandoff[]) {
  const key = JSON.stringify(running.map(item => [item.workspaceId, item.terminalId]));
  const [live, setLive] = useState<Live>(new Map());
  useEffect(() => {
    const ids = JSON.parse(key) as [string, string][];
    setLive(new Map());
    if (!ids.length) return;
    const control = new AbortController();
    const timers = new Set<ReturnType<typeof setTimeout>>();
    for (const workspace of new Set(ids.map(([workspace]) => workspace))) {
      const wanted = ids.filter(([id]) => id === workspace).map(([, terminal]) => terminal);
      let attempts = 0;
      async function reconcile() {
        let preview = false;
        try {
          const list = await api.listTerminals({ collectionId: workspace }, { signal: control.signal, timeoutMs: 8000 });
          if (control.signal.aborted) return;
          const values = wanted.map(id => [id, list.terminals.find(item => item.id === id) ?? null] as const);
          setLive(previous => new Map([...previous, ...values]));
          if (values.every(([, item]) => !item || item.done)) return;
          preview = values.some(([, item]) => item && !item.done && !item.handoffInputReceived && !item.handoffPrompt && item.keyboardControl !== 'agent');
        } catch { /* Retry after reconnecting. */ }
        if (control.signal.aborted) return;
        const timer = setTimeout(() => { timers.delete(timer); void reconcile(); }, preview && attempts++ < 5 ? 750 : 5000);
        timers.add(timer);
      }
      void reconcile();
    }
    return () => { control.abort(); timers.forEach(clearTimeout); };
  }, [api, key]);
  return live;
}

export function TerminalHandoffCard({ handoff, messageId }: { handoff: TerminalHandoff; messageId: string }) {
  const { api } = useRunner();
  const [busy, setBusy] = useState(false);
  const [decision, setDecision] = useState('');
  const [terminalId, setTerminalId] = useState('');
  const [error, setError] = useState('');
  // The workspace's root names the folder from it: `lazybox/scripts`, never a bare `scripts`.
  const [root, setRoot] = useState('');
  useEffect(() => {
    setRoot('');
    if (!handoff.cwd || !handoff.workspaceId) return;
    const control = new AbortController();
    api.getCollection({ collectionId: handoff.workspaceId }, { signal: control.signal, timeoutMs: 8000 })
      .then(result => { if (!control.signal.aborted) setRoot(result.collection?.root || ''); }, () => {});
    return () => control.abort();
  }, [api, handoff.cwd, handoff.workspaceId]);
  const recorded = handoff.status === 'pending' ? decision || 'pending' : handoff.status;
  const terminal = handoff.terminalId || terminalId;
  const [started, setStarted] = useState<TerminalStatus>();
  const live = useContext(LiveHandoffs).get(terminal);
  const current = live ?? (started?.id === terminal ? started : undefined);
  const status = recorded === 'running' && (live === null || current?.done) ? 'finished' : recorded;
  function showTerminal(id: string) {
    requestTerminal(handoff.workspaceId, id);
    runAction('terminal.open');
  }
  async function decide(accept: boolean, allowAgentInput = false, allowAgentRead = false) {
    setBusy(true);
    setError('');
    try {
      const started = await api.decideTerminalHandoff({ handoffId: handoff.id, accept, allowAgentInput: accept && allowAgentInput, allowAgentRead: accept && allowAgentRead });
      if (accept) {
        setDecision('running');
        setTerminalId(started.id);
        setStarted(started);
        showTerminal(started.id);
      } else setDecision('declined');
    } catch (error) {
      const failure = ConnectError.from(error);
      if (failure.code === Code.NotFound) setDecision('unavailable');
      else setError(failure.rawMessage);
    } finally {
      setBusy(false);
    }
  }
  const pending = status === 'pending';
  const waiting = status === 'running' && !current?.handoffInputReceived && (current ? ['private', 'observer'].includes(current.keyboardControl) : !handoff.agentInput);
  const observer = current ? current.keyboardControl === 'observer' : handoff.agentRead;
  const command = <><pre className="terminal-handoff-argv"><code>{handoff.argv.map(reviewArgument).join(' ')}</code></pre>
    {handoff.cwd && <details className="terminal-handoff-directory">
      <summary>Working directory · {workspaceFolder(root, handoff.cwd)}</summary>
      <code>{handoff.cwd}</code>
    </details>}</>;
  return <article data-message-id={messageId} className="message terminal-handoff" data-pending={pending || waiting || undefined} aria-label="Interactive command">
    <header><Icon name="terminal" size={16}/><strong>{pending ? (handoff.agentInput ? 'Allow the agent to read and type in this terminal?' : handoff.agentRead ? 'Allow the agent to read this terminal?' : 'Review interactive command') :
      waiting ? 'Terminal waiting for you' : status === 'running' ? 'Interactive command running' :
      status === 'finished' ? 'Interactive command finished' :
      status === 'unavailable' ? 'Interactive command request unavailable' :
      status === 'declined' ? 'Interactive command declined' : 'Interactive command request expired'}</strong></header>
    {waiting && <div role="status">
      <p>Use Show terminal to type. {observer ? 'The agent can read output and echoed input. Do not enter secrets.' : 'Terminal output stays private.'}</p>
      {current?.handoffPrompt && <pre className="terminal-handoff-argv" dir="auto">{stripAnsi(current.handoffPrompt).replace(/[\u202a-\u202e\u2066-\u2069]/g, "")}</pre>}
    </div>}
    {status === 'unavailable' && <p>Check the terminal and conversation history for the outcome.</p>}
    {status === 'expired' && <p>The command did not run. Ask the agent to request approval again.</p>}
    {pending ? command : <details className="terminal-handoff-details"><summary>View command</summary>{command}</details>}
    {status === 'pending' && <>
      {handoff.agentRead && <p>The agent can read all output, including echoed input, but cannot type. Choose Run privately for secrets.</p>}
      {handoff.agentInput && <p>With agent input enabled, the agent starts with the keyboard. You can take control in the terminal. The agent can read output until this command exits. In a shell or interpreter it can run additional commands without asking again.</p>}
      <div data-terminal-decision={messageId}><button className="primary" disabled={busy} onClick={() => void decide(true, handoff.agentInput, handoff.agentRead)}>{handoff.agentInput ? 'Run with agent input' : handoff.agentRead ? 'Run with read-only access' : 'Run and take over'}</button>{' '}
      {(handoff.agentInput || handoff.agentRead) && <button disabled={busy} onClick={() => void decide(true)}>Run privately</button>}
      <button disabled={busy} onClick={() => void decide(false)}>Decline</button></div>
    </>}
    {terminal && (status === 'running' || status === 'finished') && <button data-terminal-decision={waiting ? messageId : undefined} className={waiting ? 'primary' : undefined} onClick={() => showTerminal(terminal)}>Show terminal</button>}
    {error && <p role="alert">{error}</p>}
  </article>;
}
