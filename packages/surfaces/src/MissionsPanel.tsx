import { factoryProgress } from './factory-model';
import { PlannedMissions, usePlannedCatalog } from './PlannedMissions';
import { useEffect, useState } from 'react';
import type { ModuleProps } from './PanelRegistry';
import { useMissionSelection } from './navigate-requests';
import './missions.css';

/** The Missions panel: the directory of planned missions (PlannedMissions.tsx). */
export function MissionsPanel({ collections, pinned, viewState }: Pick<ModuleProps, 'collections' | 'viewState' | 'onShowSession' | 'onShowPanel' | 'openMission'> & { pinned?: string; onReturn?(): void }) {
  const catalog = usePlannedCatalog();
  const [planned, setPlanned] = useState(false);
  const [selected, setSelected] = useState('');
  // A mission chosen elsewhere (a board message's "Open discussion").
  useMissionSelection(id => { setPlanned(false); setSelected(id); });
  const id = pinned ?? selected;
  const selectedPlanned = id ? catalog.missions.find(m => m.id === id) : undefined;
  useEffect(() => { if (pinned && selectedPlanned?.title) document.title = selectedPlanned.title + ' · Factory'; }, [pinned, selectedPlanned?.title]);
  if (planned || selectedPlanned) return <PlannedMissions viewState={viewState} key={selectedPlanned?.id || 'directory'} catalog={catalog} initialMission={selectedPlanned?.id} collections={collections} onBack={pinned ? undefined : () => { setPlanned(false); setSelected(''); }}/>;
  return <section className="missions-panel" aria-label="Factory">
    <header className="missions-header">
      <strong className="missions-heading">Factory <span className="factory-stage">Experimental</span></strong>
      {pinned === undefined && <div className="missions-tools"><button type="button" onClick={() => setPlanned(true)}>New project</button></div>}
    </header>
    <div className="missions-body">
      {catalog.error && <p className="missions-error" role="alert">{catalog.error}</p>}
      {pinned !== undefined && catalog.loaded && <p role="status">This project is unavailable on this Runner.</p>}
      {pinned === undefined && catalog.missions.length > 0 && <div className="mission-directory">
        {catalog.missions.map(m => {
          const { status, count, rows } = factoryProgress(m);
          return <button type="button" className="mission-directory-row" key={m.id} onClick={() => setSelected(m.id)}>
            <strong>{m.title}</strong>
            <span>{m.goal}</span>
            <span className="factory-progress" data-accepted={m.status === 'accepted'}>
              <b>{status}</b>
              {!!rows.length && <><progress aria-label="Accepted task outputs" value={count} max={rows.length}/>{count}/{rows.length} outputs accepted</>}
            </span>
          </button>;
        })}
      </div>}
      {!catalog.loaded && !catalog.error && <p role="status">Loading projects…</p>}
      {pinned === undefined && catalog.loaded && !catalog.error && !catalog.missions.length &&
        <p className="missions-empty">Choose <b>New project</b> to plan an outcome, coordinate agents and verify delivery.</p>}
    </div>
  </section>;
}
