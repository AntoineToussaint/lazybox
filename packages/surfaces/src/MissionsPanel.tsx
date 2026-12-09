import { PlannedMissions, usePlannedCatalog } from './PlannedMissions';
import { useEffect, useState } from 'react';
import type { ModuleProps } from './PanelRegistry';
import { useMissionSelection } from './navigate-requests';
import './missions.css';

/** The Missions panel: the directory of planned missions (PlannedMissions.tsx). */
export function MissionsPanel({ collections, pinned }: Pick<ModuleProps, 'collections' | 'viewState' | 'onShowSession' | 'onShowPanel' | 'openMission'> & { pinned?: string; onReturn?(): void }) {
  const catalog = usePlannedCatalog();
  const [planned, setPlanned] = useState(false);
  const [selected, setSelected] = useState('');
  // A mission chosen elsewhere (a board message's "Open discussion").
  useMissionSelection(id => { setPlanned(false); setSelected(id); });
  const id = pinned ?? selected;
  const selectedPlanned = id ? catalog.missions.find(m => m.id === id) : undefined;
  useEffect(() => { if (pinned && selectedPlanned?.title) document.title = selectedPlanned.title + ' · Missions'; }, [pinned, selectedPlanned?.title]);
  if (planned || selectedPlanned) return <PlannedMissions key={selectedPlanned?.id || 'directory'} catalog={catalog} initialMission={selectedPlanned?.id} collections={collections} onBack={() => { setPlanned(false); setSelected(''); }}/>;
  return <section className="missions-panel" aria-label="Missions">
    <header className="missions-header">
      <strong className="missions-heading">Missions</strong>
      {pinned === undefined && <div className="missions-tools"><button type="button" onClick={() => setPlanned(true)}>Planned missions</button></div>}
    </header>
    <div className="missions-body">
      {catalog.error && <p className="missions-error" role="alert">{catalog.error}</p>}
      {pinned !== undefined && catalog.loaded && <p role="status">This mission is unavailable on this Runner.</p>}
      {pinned === undefined && catalog.missions.length > 0 && <div className="mission-directory">
        {catalog.missions.map(m => <button type="button" className="mission-directory-row" key={m.id} onClick={() => setSelected(m.id)}><strong>{m.title}</strong><span>{m.goal}</span><small>{m.status}</small></button>)}
      </div>}
      {pinned === undefined && !catalog.missions.length && <p className="missions-empty">No planned missions yet. Choose <b>Planned missions</b> to start one.</p>}
    </div>
  </section>;
}
