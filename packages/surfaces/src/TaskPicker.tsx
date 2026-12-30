import { experimentEnabled } from './experiments';
import { useEffect, useRef, useState } from 'react';
import { DialogHeader, DraggableDialog } from './DraggableDialog';
import { useRunnerSettings } from './RunnerSettings';
import type { TaskActivity } from './transcript-model';
import './task-picker.css';

// These are previously used names, never provider handles. A name can outlive
// the live index, so picking it only prepares a visible, editable instruction.
export function TaskPicker({ activity, used, disabled, onPick }: {
  activity: TaskActivity; used?: number; disabled: boolean; onPick: (name: string) => void;
}) {
  const { settings } = useRunnerSettings();
  const [show, setShow] = useState(false);
  const [ratings, setRatings] = useState<Record<string, string>>({});
  if (!experimentEnabled(settings,'memory')) return null;
  if (settings?.structuredMemory !== 'sessions' && settings?.structuredMemory !== 'auto') return null;
  const { names, automatic, switches, inferred, elapsedMs } = activity;
  return <div className="task-picker">
    <select aria-label="Choose a task for the next message" disabled={disabled} value=""
      title="Insert a task name in your draft. After a reset, old names start fresh histories."
      onChange={event => onPick(event.target.value)}>
      <option value="" disabled>{automatic ? 'Auto' : 'Last task'} · {names[0]}</option>
      {names.map(name => <option key={name} value={name}>{name}</option>)}
    </select>
    <details>
      <summary>{switches} {switches === 1 ? 'switch' : 'switches'}{switches > 0 && elapsedMs !== undefined && ' · ' + elapsedMs + ' ms'}</summary>
      <div>{inferred} automatic {inferred === 1 ? 'choice' : 'choices'} · {used === undefined ? 'Context not reported' : used.toLocaleString() + ' context tokens'}</div>
      <div>Time covers the last switch through startup. Pick a name to edit your draft. Leaving this mode clears the task list on the Runner.</div>
    </details>
    <button type="button" className="link-button" onClick={() => setShow(true)}>Memory dashboard</button>
    {show && <MemoryDashboard activity={activity} ratings={ratings} close={() => setShow(false)}
      rate={(id, value) => setRatings(old => Object.fromEntries(activity.visits.map(v => [v.id, v.id === id ? value : old[v.id] || ''])))}/>}
  </div>;
}

function MemoryDashboard({ activity, ratings, close, rate }: {
  activity: TaskActivity; ratings: Record<string, string>; close(): void; rate(id: string, value: string): void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  useEffect(() => { dialog.current?.showModal(); }, []);
  const { visits } = activity;
  const timed = visits.flatMap(v => v.elapsedMs === undefined ? [] : [v.elapsedMs]);
  const total = timed.reduce((sum, ms) => sum + ms, 0);
  const reviewed = visits.filter(v => v.automatic && ratings[v.id]);
  const wrong = reviewed.filter(v => ratings[v.id] === 'wrong').length;
  const peak = Math.max(1, ...visits.map(v => v.context ?? 0));
  return <DraggableDialog ref={dialog} className="memory-dashboard" aria-label="Memory dashboard" onCancel={close}>
    <DialogHeader><h2>Memory dashboard</h2><button type="button" onClick={close}>Close</button></DialogHeader>
    <p>Last {visits.length} task {visits.length === 1 ? 'visit' : 'visits'} in this chat, newest first. A visit starts when a task is named, opened or resumed.</p>
    <dl>
      <div><dt>Distinct tasks</dt><dd>{new Set(visits.map(v => v.name)).size}</dd></div>
      <div><dt>Mean switch</dt><dd>{timed.length ? Math.round(total / timed.length).toLocaleString() + ' ms' : '—'}</dd></div>
      <div><dt>Timed switches</dt><dd>{timed.length}</dd></div>
      <div><dt>Wrong / reviewed</dt><dd>{wrong} / {reviewed.length}</dd></div>
    </dl>
    <p>Context shows the latest token count reported during each visit. Bars compare it with the largest count shown. A dash means no measurement.</p>
    <div className="memory-table">
      <table aria-label="Recent task visits">
        <thead><tr><th>Task</th><th>Switch</th><th>Context</th><th>Routing</th></tr></thead>
        <tbody>{visits.map(v => <tr key={v.id}>
          <th scope="row">{v.name}<small>{v.action}{v.automatic ? ' automatically' : ''}</small></th>
          <td>{v.elapsedMs === undefined ? '—' : v.elapsedMs.toLocaleString() + ' ms'}</td>
          <td>{v.context === undefined ? '—' : <>{v.context.toLocaleString()}<meter aria-label="Context tokens" value={v.context} max={peak}/></>}</td>
          <td>{v.automatic ? <select aria-label={'Rate routing for ' + v.name} value={ratings[v.id] || ''} onChange={e => rate(v.id, e.target.value)}>
            <option value="">Unrated</option><option value="right">Correct</option><option value="wrong">Wrong task</option>
          </select> : 'Explicit'}</td>
        </tr>)}</tbody>
      </table>
    </div>
    <p>Ratings cover automatic choices you review here. They stay in this chat view until you leave or reload. They never change routing.</p>
  </DraggableDialog>;
}
