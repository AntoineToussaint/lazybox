import { humanError } from './human-error';
import { useEffect, useState } from 'react';
import type { RunnerClient } from '@lazybox/client-core';
import { dismissExtensionRun, runActive, stopExtensionRun, type ExtensionRun } from './extension-runs';
import { Icon } from './Icons';
import { concealTerminal, useRevealed } from './revealed-terminals';
import { EmbeddedTerminal } from './TerminalPanel';

const elapsed = (ms: number) => { const seconds = Math.max(0, Math.floor(ms / 1000)); return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`; };
const label: Record<ExtensionRun['state'], string> = { starting: 'Starting…', running: 'Running', stopping: 'Stopping…', done: 'Finished', failed: 'Failed', stopped: 'Stopped' };
const icons: Partial<Record<ExtensionRun['state'], string>> = { done: 'done', failed: 'alert', stopped: 'stop' };

/** A command running for an extension, in its own panel: what it is, how long, how it ended, and its output. */
export function ExtensionRunCard({ api, owner, run, onOpenTerminal }: { api: RunnerClient; owner: string; run: ExtensionRun; onOpenTerminal?(run: ExtensionRun): void }) {
  const active = runActive(run);
  const [chosen, setChosen] = useState<boolean>();
  const [now, setNow] = useState(Date.now());
  const [problem, setProblem] = useState('');
  useEffect(() => { if (!active) return; const timer = setInterval(() => setNow(Date.now()), 1000); return () => clearInterval(timer); }, [active]);
  // One place shows it at a time: two views of different sizes would garble it.
  const elsewhere = useRevealed(run.terminal?.id || '');
  // One the person answers shows its terminal; any other, only when it failed or they ask.
  const open = !!run.terminal && !elsewhere && (chosen ?? (run.interactive || run.state === 'failed'));
  const time = active ? now - run.startedAt : run.endedAt ? run.endedAt - run.startedAt : undefined;
  const close = async () => {
    setProblem('');
    try { await (active ? stopExtensionRun(owner) : dismissExtensionRun(owner)); }
    catch (error) { setProblem(`Could not stop it: ${humanError(error)}`); }
  };
  return <section className={`extension-run is-${run.state}`} aria-label={run.title}>
    <header>
      <Icon name={icons[run.state] || 'working'} size={14}/>
      <div className="extension-run-text">
        <strong>{run.title}</strong>
        <span><span role="status">{label[run.state]}{run.problem ? `: ${run.problem}` : ''}</span>{time !== undefined && ` · ${elapsed(time)}`}</span>
        {active && open && run.interactive && <span>Click in the terminal to choose what to remove.</span>}
        {elsewhere && <span>Shown in the Terminal panel.</span>}
      </div>
      {run.terminal && <button type="button" className="quiet" aria-expanded={open} onClick={() => {
        if (elsewhere) concealTerminal(run.terminal!.id);
        setChosen(!open);
      }}>{open ? 'Hide output' : elsewhere ? 'Show here' : 'Show output'}</button>}
      {run.terminal && active && !elsewhere && onOpenTerminal && <button type="button" className="quiet" onClick={() => onOpenTerminal(run)}>Open in Terminal</button>}
      {active
        ? <button type="button" className="quiet" disabled={run.state !== 'running'} onClick={() => void close()}>Stop</button>
        : <button type="button" className="quiet" onClick={() => void close()}>Dismiss</button>}
    </header>
    {problem && <p className="extension-run-problem" role="alert">{problem}</p>}
    {open && run.terminal && <div className="extension-run-output">
      <EmbeddedTerminal key={run.terminal.id} api={api} terminal={run.terminal} focus={chosen === true} onClose={() => void close()}/>
    </div>}
  </section>;
}
