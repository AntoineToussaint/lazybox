import { useEffect, useState } from 'react';
import type { RunnerClient } from '@lazybox/client-core';
import { dismissExtensionRun, runActive, stopExtensionRun, type ExtensionRun } from './extension-runs';
import { Icon } from './Icons';
import { EmbeddedTerminal } from './TerminalPanel';

const elapsed = (ms: number) => { const seconds = Math.max(0, Math.floor(ms / 1000)); return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`; };
const label: Record<ExtensionRun['state'], string> = { starting: 'Starting…', running: 'Running', done: 'Finished', failed: 'Failed', stopped: 'Stopped' };

/** A command running for an extension, in its own panel: what it is, how long, how it ended, and its output. */
export function ExtensionRunCard({ api, owner, run, onOpenTerminal }: { api: RunnerClient; owner: string; run: ExtensionRun; onOpenTerminal?(run: ExtensionRun): void }) {
  const active = runActive(run);
  const [chosen, setChosen] = useState<boolean>();
  const [now, setNow] = useState(Date.now());
  const [stopping, setStopping] = useState(false), [problem, setProblem] = useState('');
  useEffect(() => { if (!active) return; const timer = setInterval(() => setNow(Date.now()), 1000); return () => clearInterval(timer); }, [active]);
  // One the person answers shows its terminal; any other, only when it failed or they ask.
  const open = !!run.terminal && (chosen ?? (run.interactive || run.state === 'failed'));
  return <section className={`extension-run is-${run.state}`} aria-label={run.title}>
    <header>
      <Icon name={run.state === 'done' ? 'done' : run.state === 'failed' ? 'alert' : run.state === 'stopped' ? 'stop' : 'working'} size={14}/>
      <div className="extension-run-text">
        <strong>{run.title}</strong>
        <span><span role="status">{label[run.state]}{run.problem ? `: ${run.problem}` : ''}</span>{' · '}{elapsed((run.endedAt ?? now) - run.startedAt)}</span>
      </div>
      {run.terminal && <button type="button" className="quiet" aria-expanded={open} onClick={() => setChosen(!open)}>{open ? 'Hide output' : 'Show output'}</button>}
      {run.terminal && active && onOpenTerminal && <button type="button" className="quiet" onClick={() => onOpenTerminal(run)}>Open in Terminal</button>}
      {active
        ? <button type="button" className="quiet" disabled={stopping} onClick={async () => {
          setStopping(true); setProblem('');
          try { await stopExtensionRun(owner); } catch (error) { setProblem(`Could not stop it: ${String(error)}`); } finally { setStopping(false); }
        }}>{stopping ? 'Stopping…' : 'Stop'}</button>
        : <button type="button" className="quiet" onClick={() => void dismissExtensionRun(owner)}>Dismiss</button>}
    </header>
    {problem && <p className="extension-run-problem" role="alert">{problem}</p>}
    {open && run.terminal && <div className="extension-run-output">
      <EmbeddedTerminal key={run.terminal.id} api={api} terminal={run.terminal} workspaceId={run.workspaceId}
        onClose={() => void (active ? stopExtensionRun(owner).catch(error => setProblem(`Could not stop it: ${String(error)}`)) : dismissExtensionRun(owner))}/>
    </div>}
  </section>;
}
