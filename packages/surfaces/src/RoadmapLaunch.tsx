import { humanError } from './human-error';
import { useEffect, useRef, useState } from 'react';
import type { Collection } from '@lazybox/protocol';
import { DraggableDialog, DialogHeader } from './DraggableDialog';
import { PlannedMissions, usePlannedCatalog } from './PlannedMissions';
import { projectScope, typedMissionPlan, type Roadmap } from './roadmap';
import './missions.css';

export type RoadmapSource = { plan: Roadmap; title: string; id: string; version: number; workspace: string };

export function RoadmapLaunch({ source, collection, close }: {
  source: RoadmapSource; collection?: Collection; close(): void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  useEffect(() => { dialog.current?.showModal(); }, []);
  const catalog = usePlannedCatalog();
  const { plan, title, id, version, workspace } = source;
  const remaining = plan.milestones.filter(m => m.status !== 'accepted');
  const [selected, select] = useState(remaining.map(m => m.id));
  const [brief, setBrief] = useState('');
  const [error, setError] = useState('');
  const [creating, setCreating] = useState(false);
  const scope = projectScope(plan, selected);
  const baseline = collection?.state === 'ready' && collection.members.length ? collection : undefined;

  function preview() {
    try {
      const milestones = plan.milestones.filter(m => m.status === 'accepted' || scope.includes(m));
      const { tasks } = typedMissionPlan({ ...plan, milestones }, title, id, version);
      setBrief('Source roadmap ' + id + ' v' + version + ' · workspace ' + workspace +
        '\nPlan the following milestones in dependency order. Preserve the owners, acceptance criteria and unresolved decisions. Submit the plan for approval.\n' +
        tasks.map(t => [t.key + ' · ' + t.title, t.after.length ? 'After ' + t.after.join(', ') : '', t.brief]
          .filter(Boolean).join('\n')).join('\n\n'));
    } catch (e) { setError(humanError(e)); }
  }

  return <DraggableDialog ref={dialog} className="artifact-dialog is-wide factory-launch" aria-label="Start Factory project"
    onCancel={e => { e.preventDefault(); if (!creating) close(); }}>
    <DialogHeader><h2>{title} · v{version} <span className="factory-stage">Experimental</span></h2><button type="button" disabled={creating} onClick={close}>Close</button></DialogHeader>
    {!brief ? <>
      <p>Choose milestones. Required inputs are included automatically. Accepted milestones stay complete.</p>
      {remaining.map(m => <label key={m.id} className="factory-choice">
        <input type="checkbox" checked={selected.includes(m.id)} onChange={e =>
          select(e.target.checked ? [...selected, m.id] : selected.filter(id => id !== m.id))}/>
        <span><strong>{m.title}</strong> · {m.owner || 'Unassigned'}
          {!selected.includes(m.id) && scope.includes(m) && <b> · Included as a prerequisite</b>}
          <small>{m.deliverable}</small>
          {m.definitionOfDone.map((text, i) => <small key={i}>• {text}</small>)}
        </span>
      </label>)}
      {error && <p role="alert">{error}</p>}
      <button type="button" className="primary" disabled={!scope.length} onClick={preview}>Preview project ({scope.length})</button>
    </> : <PlannedMissions catalog={catalog} collections={baseline ? [baseline] : []}
      launch={{ title, brief, sourceCollectionId: baseline?.id || '', onBusy: setCreating }}/>
    }
  </DraggableDialog>;
}
