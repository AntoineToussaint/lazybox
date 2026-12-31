import { createContext, useContext, useEffect, useRef, useState } from 'react';
import type { TerminalStatus } from '@lazybox/protocol';
import { stripAnsi } from './ansi';
import { Code, ConnectError, type RunnerClient } from '@lazybox/client-core';
import { reviewArgument, workspaceFolder } from './handoff-model';
import { Icon } from './Icons';
import { actionEnabled, runAction } from './actions';
import { useRunner } from './RunnerContext';
import { requestTerminal } from './TerminalPanel';
import type { TerminalHandoff } from './transcript-model';

// Reconcile even virtualized cards. A Runner restart can lose the final event.
// Only the owner's live view sees a prompt. Never append it to the transcript.
type Live = Map<string, TerminalStatus | null>;
export const LiveHandoffs = createContext<Live>(new Map());
export function waitingPrompt(terminal?: TerminalStatus | null) {
  if (!terminal || terminal.done || terminal.handoffInputReceived ||
      !['private', 'observer'].includes(terminal.keyboardControl)) return '';
  return stripAnsi(terminal.handoffPrompt).replace(/[\u202a-\u202e\u2066-\u2069]/g, '').trim();
}

function showTerminal(workspaceId: string, id: string) {
  requestTerminal(workspaceId, id);
  return runAction('terminal.open');
}

export function useLiveHandoffs(api: RunnerClient, tracked: TerminalHandoff[]) {
  const key = JSON.stringify(tracked.map(item => [item.workspaceId, item.terminalId, item.status]));
  const [live, setLive] = useState<Live>(new Map());
  // Remember positions only. Prompt text is private and can change while the card is offscreen.
  const [opened, setOpened] = useState(new Map<string, bigint>());
  const refresh = useRef(new Map<string, (id?: string, requirePrompt?: boolean) => Promise<boolean>>());
  useEffect(() => {
    const ids = JSON.parse(key) as [string, string, string][];
    setLive(new Map());
    if (!ids.length) return;
    const control = new AbortController();
    const checks = refresh.current;
    const timers = new Map<string, ReturnType<typeof setTimeout>>();
    for (const workspace of new Set(ids.map(([workspace]) => workspace))) {
      const wanted = ids.filter(([id]) => id === workspace);
      const running = new Set(wanted.filter(([, , status]) => status === 'running').map(([, id]) => id));
      let attempts = 0, generation = 0;
      async function reconcile(openId?: string, requirePrompt = true): Promise<boolean> {
        // A click supersedes any poll in flight, including its scheduled retry.
        clearTimeout(timers.get(workspace));
        const request = ++generation;
        let delay = running.size ? 5000 : 0;
        try {
          const list = await api.listTerminals({ collectionId: workspace }, { signal: control.signal, timeoutMs: 8000 });
          if (control.signal.aborted || request !== generation) return false;
          const values = wanted.map(([, id]) => [id, list.terminals.find(item => item.id === id) ?? null] as const);
          setLive(previous => new Map([...previous, ...values]));
          // Retained output needs one lookup and a click-time check, never a polling loop.
          if (values.every(([id, item]) => !running.has(id) || !item || item.done)) delay = 0;
          else if (attempts++ < 5 && values.some(([, item]) => item && !item.done && !item.handoffInputReceived && !waitingPrompt(item) && item.keyboardControl !== 'agent')) delay = 750;
          const target = openId && list.terminals.find(item => item.id === openId);
          if (!target || (requirePrompt && !waitingPrompt(target))) return false;
          if (!actionEnabled('terminal.open') || !showTerminal(workspace, target.id)) {
            throw new Error('Open this conversation in its workspace to show the terminal.');
          }
          setOpened(previous => new Map(previous).set(target.id, target.offset));
          return true;
        } catch (error) {
          if (control.signal.aborted || request !== generation) return false;
          // Disconnected terminals cannot confirm a private prompt.
          setLive(previous => {
            const next = new Map(previous);
            wanted.forEach(([, id]) => next.delete(id));
            return next;
          });
          if (openId) throw error;
        } finally {
          if (!control.signal.aborted && request === generation && delay) {
            timers.set(workspace, setTimeout(() => void reconcile(), delay));
          }
        }
        return false;
      }
      checks.set(workspace, reconcile);
      void reconcile();
    }
    return () => { control.abort(); timers.forEach(clearTimeout); checks.clear(); };
  }, [api, key]);
  return { live, opened, openTerminal: (handoff: TerminalHandoff, requirePrompt: boolean) => refresh.current.get(handoff.workspaceId)?.(handoff.terminalId, requirePrompt) };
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
  const current = handoff.terminalId ? live : started;
  const status = recorded === 'running' && (live === null || current?.done) ? 'finished' : recorded;
  async function decide(accept: boolean, allowAgentInput = false, allowAgentRead = false) {
    setBusy(true);
    setError('');
    try {
      const started = await api.decideTerminalHandoff({ handoffId: handoff.id, accept, allowAgentInput: accept && allowAgentInput, allowAgentRead: accept && allowAgentRead });
      if (accept) {
        setDecision('running');
        setTerminalId(started.id);
        setStarted(started);
        showTerminal(handoff.workspaceId, started.id);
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
  const waiting = status === 'running' && waitingPrompt(current);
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
      <pre className="terminal-handoff-argv" dir="auto">{waiting}</pre>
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
    {terminal && live !== null && (status === 'running' || status === 'finished') && <button data-terminal-decision={messageId} className={waiting ? 'primary' : undefined} onClick={() => showTerminal(handoff.workspaceId, terminal)}>Show terminal</button>}
    {error && <p role="alert">{error}</p>}
  </article>;
}
