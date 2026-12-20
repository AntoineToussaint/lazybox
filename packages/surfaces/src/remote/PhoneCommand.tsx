import { useEffect, useState } from 'react';
import type { CommandStatus } from '@lazybox/protocol';
import { useRunner } from '../RunnerContext';
import { Console } from '../session-parts';
import { Icon } from '../Icons';
import { runningLabel } from '../command-runs';
import { phoneCommands } from './commands';

// Keep only one request in flight. A timeout must clear old activity.
export function useConversationCommands(sessionId: string) {
  const { api } = useRunner();
  const [state, setState] = useState<{ sessionId: string; commands: CommandStatus[]; unavailable: boolean }>();
  useEffect(() => {
    const control = new AbortController();
    let timer: ReturnType<typeof setTimeout>;
    const load = async () => {
      try {
        const result = await api.listCommands({ sessionId }, { signal: control.signal, timeoutMs: 10000 });
        if (!control.signal.aborted) setState({sessionId, commands: result.commands.filter(c => c.sessionId === sessionId), unavailable:false});
      } catch {
        if (!control.signal.aborted) setState({sessionId, commands:[], unavailable:true});
      }
      if (!control.signal.aborted) timer = setTimeout(load, 4000);
    };
    void load();
    return () => { control.abort(); clearTimeout(timer); };
  }, [api, sessionId]);
  return state?.sessionId === sessionId ? {...state, loaded:true} : {commands:[], loaded:false, unavailable:false};
}

/** Under a conversation's header: the commands its agent runs, live ones first; a tap follows one's output. */
export function CommandStrip({ commands, onOpen }: { commands: CommandStatus[]; onOpen(command: string): void }) {
  const shown = phoneCommands(commands);
  if (!shown.length) return null;
  return <nav className="remote-commands" aria-label="Commands">
    {shown.map(command => <button key={command.id} type="button" data-running={!command.done && !command.queued || undefined} data-failed={command.done && ((command.exitCode ?? 0) !== 0 || !!command.signal) || undefined} onClick={() => onOpen(command.id)}>
      {!command.done && command.queued ? <span>Queued · {command.queued}</span> : !command.done ? <span className="remote-command-live" aria-label="running"/> : <Icon name={(command.exitCode ?? 0) === 0 && !command.signal ? 'check' : 'cross'} size={12}/>}
      <span>{command.title || command.argv.join(' ') || 'Command'}</span>
    </button>)}
  </nav>;
}

/**
 * One command's output on the phone: the computer's console (the same log
 * view, search, folds and text size), following new output as it arrives.
 * A phone can read output but not stop or rerun the command.
 */
export function PhoneCommand({ commandId, commands, onBack }: { commandId: string; commands: CommandStatus[]; onBack(): void }) {
  const { api } = useRunner();
  const [error, setError] = useState('');
  const status = commands.find(command => command.id === commandId);
  return <main className="remote-command" aria-label={status?.title || 'Command output'}>
    <header className="remote-bar">
      <button className="remote-icon-button" aria-label="Back to conversation" onClick={onBack}><Icon name="back" size={20}/></button>
      <div className="remote-bar-title"><h1>{status?.title || 'Command output'}</h1><span>{status ? (status.done ? 'Ended' : runningLabel(status)) : 'Output'}</span></div>
    </header>
    {error && <p className="remote-error remote-floating" role="alert">{error}<button aria-label="Dismiss" onClick={() => setError('')}>×</button></p>}
    <div className="remote-console"><Console api={api} command={commandId} readOnly onError={setError}/></div>
  </main>;
}
