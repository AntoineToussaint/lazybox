import { PlannedMissions, usePlannedCatalog } from './PlannedMissions';
import { useEffect, useState } from 'react';
import { ConnectError } from '@lazybox/client-core';
import type { Mission, MissionTask } from '@lazybox/protocol';
import { useRunner } from './RunnerContext';
import { Icon } from './Icons';
import type { ModuleProps } from './PanelRegistry';
import { useMissionSelection } from './navigate-requests';
import './missions.css';

/**
 * The Missions panel: planned missions (PlannedMissions.tsx), and below them
 * the legacy missions this Runner kept, read-only. Legacy missions are
 * retired (MISSIONS.md#legacy-missions-retired): the Runner still lists them
 * from a frozen store and refuses every change, so this shows their title,
 * status and tasks and offers nothing to do.
 */
export function MissionsPanel({ collections, pinned }: Pick<ModuleProps, 'collections' | 'viewState' | 'onShowSession' | 'onShowPanel' | 'openMission'> & { pinned?: string; onReturn?(): void }) {
  const catalog = usePlannedCatalog();
  const legacy = useLegacyMissions();
  const [planned, setPlanned] = useState(false);
  const [selected, setSelected] = useState('');
  // A mission chosen elsewhere (a board message's "Open discussion").
  useMissionSelection(id => { setPlanned(false); setSelected(id); });
  const id = pinned ?? selected;
  const selectedPlanned = id ? catalog.missions.find(m => m.id === id) : undefined;
  const pinnedLegacy = pinned ? legacy.missions.find(m => m.id === pinned) : undefined;
  useEffect(() => { const title = selectedPlanned?.title || pinnedLegacy?.title; if (pinned && title) document.title = title + ' · Missions'; }, [pinned, selectedPlanned?.title, pinnedLegacy?.title]);
  if (planned || selectedPlanned) return <PlannedMissions key={selectedPlanned?.id || 'directory'} catalog={catalog} initialMission={selectedPlanned?.id} collections={collections} onBack={() => { setPlanned(false); setSelected(''); }}/>;
  return <section className="missions-panel" aria-label="Missions">
    <header className="missions-header">
      <strong className="missions-heading">{pinnedLegacy ? pinnedLegacy.title : 'Missions'}</strong>
      {pinned === undefined && <div className="missions-tools"><button type="button" onClick={() => setPlanned(true)}>Planned missions</button></div>}
    </header>
    <div className="missions-body">
      {catalog.error && <p className="missions-error" role="alert">{catalog.error}</p>}
      {pinned !== undefined && !pinnedLegacy && legacy.loaded && <p role="status">This mission is unavailable on this Runner.</p>}
      {pinned === undefined && catalog.missions.length > 0 && <div className="mission-directory">
        {catalog.missions.map(m => <button type="button" className="mission-directory-row" key={m.id} onClick={() => setSelected(m.id)}><strong>{m.title}</strong><span>{m.goal}</span><small>{m.status}</small></button>)}
      </div>}
      {pinned === undefined && !catalog.missions.length && <p className="missions-empty">No planned missions yet. Choose <b>Planned missions</b> to start one.</p>}
      <LegacyMissions legacy={legacy} only={pinned} open={selected}/>
    </div>
  </section>;
}

/** The legacy missions, read once: the Runner serves them from a store nothing writes any more. */
function useLegacyMissions() {
  const { api } = useRunner();
  const [state, setState] = useState<{ missions: Mission[]; loaded: boolean; error: string }>({ missions: [], loaded: false, error: '' });
  useEffect(() => {
    const control = new AbortController();
    api.listMissions({}, { signal: control.signal, timeoutMs: 10_000 }).then(
      ({ missions }) => { if (!control.signal.aborted) setState({ missions, loaded: true, error: '' }); },
      failure => { if (!control.signal.aborted) setState({ missions: [], loaded: true, error: ConnectError.from(failure).rawMessage }); });
    return () => control.abort();
  }, [api]);
  return state;
}

const missionStatus = (m: Mission) => m.error ? 'Unreadable' : m.canceled ? 'Canceled' : m.accepted ? 'Accepted' : 'Retired before it finished';
const taskStatus: Record<string, string> = { ready: 'Not started', working: 'In progress', needs_you: 'Waited for you', blocked: 'Blocked', changes_requested: 'Changes requested', failed: 'Failed', done: 'Done', canceled: 'Canceled' };
const doneCount = (m: Mission) => m.tasks.filter(t => t.status === 'done').length;

/**
 * Old missions as a list of facts: each one's title and status, its tasks
 * and theirs, folded under its title. `only`: the one a mission window shows;
 * `open`: the one another surface asked for, unfolded.
 */
function LegacyMissions({ legacy, only, open }: { legacy: ReturnType<typeof useLegacyMissions>; only?: string; open: string }) {
  const shown = only !== undefined ? legacy.missions.filter(m => m.id === only) : legacy.missions;
  if (legacy.error) return <p className="missions-notice" role="status">Legacy missions could not be read: {legacy.error}</p>;
  if (!shown.length) return null;
  return <section className="legacy-missions" aria-labelledby="legacy-missions-title">
    {only === undefined && <h3 id="legacy-missions-title">Legacy <small>read-only</small></h3>}
    {only === undefined && <p className="mission-muted">Missions from before planned missions. They are kept to read; nothing in them can change any more.</p>}
    <ul>{shown.map(m => <li key={m.id} data-mission={m.id}>
      <details open={only !== undefined || m.id === open}>
        <summary><strong>{m.title || 'Untitled mission'}</strong><span className="legacy-mission-status">{missionStatus(m)}</span><small>{doneCount(m)} of {m.tasks.length} {m.tasks.length === 1 ? 'task' : 'tasks'} done</small></summary>
        {m.error && <p className="mission-muted">{m.error}</p>}
        {m.brief && <p className="legacy-mission-brief">{m.brief}</p>}
        {m.tasks.length > 0 ? <ol className="legacy-mission-tasks" aria-label={`Tasks of ${m.title}`}>{m.tasks.map(t => <LegacyTask key={t.id} task={t}/>)}</ol>
          : <p className="mission-muted">No tasks.</p>}
      </details>
    </li>)}</ul>
  </section>;
}

function LegacyTask({ task }: { task: MissionTask }) {
  return <li className={`status-${task.status}`}>
    <Icon name={task.status === 'done' ? 'check' : task.status === 'canceled' ? 'close' : 'checklist'} size={12}/>
    <span>{task.title}</span>
    <span className={`mission-status status-${task.status}`}>{taskStatus[task.status] || task.status}</span>
    {task.attempt?.title && <small title="The conversation that worked on it">{task.attempt.title}</small>}
  </li>;
}
