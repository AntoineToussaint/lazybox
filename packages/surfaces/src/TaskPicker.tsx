import { useRunnerSettings } from './RunnerSettings';
import type { TaskActivity } from './transcript-model';
import './task-picker.css';

// These are previously used names, never provider handles. A name can outlive
// the live index, so picking it only prepares a visible, editable instruction.
export function TaskPicker({ activity, used, disabled, onPick }: {
  activity: TaskActivity; used?: number; disabled: boolean; onPick: (name: string) => void;
}) {
  const { settings } = useRunnerSettings();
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
  </div>;
}
