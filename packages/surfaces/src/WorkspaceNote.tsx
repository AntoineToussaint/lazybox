import { useEffect, useRef, useState } from 'react';
import { DialogHeader, DraggableDialog } from './DraggableDialog';
import { Icon } from './Icons';
import { labels, saveNote, type Entry, type Filter, type Mark, type NoteView, type WorkspaceNote } from './workspace-notes';
import type { TrackedPull } from './pull-requests-model';
import './workspace-note.css';

const marks = Object.keys(labels) as Mark[];
const shortDate = (time: number) => new Date(time).toLocaleString(undefined, { month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' });
const localTime = (time: number) => new Date(time - new Date(time).getTimezoneOffset() * 60_000).toISOString().slice(0, 16);

export function NoteLine({ view, open, name }: { view?: NoteView; open(): void; name: string }) {
  if (!view) return <button className="note-add icon-button" title="Add workspace note · Shift+F2" aria-label={'Add note to ' + name} onClick={open}><Icon name="notes" size={14}/></button>;
  const { note, label, due, unblocked } = view;
  const text = note.text || note.pull?.split(':').pop() || '';
  return <button className="note-line" data-mark={unblocked ? 'unblocked' : note.mark} onClick={open}
    aria-label={'Edit note for ' + name + ' · ' + label + ' ' + text + (due ? ' · Due' : '')}
    title={[label, text, note.due && shortDate(note.due)].filter(Boolean).join(' · ')}>
    <b>{unblocked && <Icon name="check" size={12}/>}{label}</b>
    <span>{text}</span>
    {note.due && <em data-due={due}><Icon name="bell" size={12}/>{due && 'Due'}</em>}
  </button>;
}

export function NoteFilter({ notes, value, set }: { notes: Map<string, NoteView>; value: Filter; set(v: Filter): void }) {
  const rows = Array.from(notes.values());
  if (!rows.length && value === 'all') return null;
  const due = rows.filter(v => v.due).length, ready = rows.filter(v => v.unblocked).length;
  return <div className="note-filter">
    <select aria-label="Filter workspace notes" value={value} onChange={e => set(e.target.value as Filter)}>
      <option value="all">All workspaces</option>
      <option value="noted">Has notes · {rows.length}</option>
      <option value="due">Due · {due}</option>
      <option value="unblocked">Unblocked · {ready}</option>
      {marks.map(m => <option key={m} value={m}>{labels[m]} · {rows.filter(v => v.note.mark === m && !v.unblocked).length}</option>)}
    </select>
    <span role="status">
      {!!due && <button onClick={() => set('due')}><Icon name="bell" size={12}/>{due} due</button>}
      {!!ready && <button data-ready onClick={() => set('unblocked')}><Icon name="check" size={12}/>{ready} ready</button>}
    </span>
    {value !== 'all' && <button aria-label="Clear note filter" onClick={() => set('all')}><Icon name="close" size={13}/></button>}
  </div>;
}

export function NoteEditor({ root, workspace, note, pulls, close }: {
  root: string; workspace: { name: string; id: string }; note?: WorkspaceNote; pulls: TrackedPull[]; close(): void;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const [text, setText] = useState(note?.text || '');
  const [mark, setMark] = useState<Mark>(note?.mark || 'note');
  const [time, setTime] = useState(note?.due ? localTime(note.due) : '');
  const [pull, setPull] = useState(note?.pull || '');
  const [error, setError] = useState('');
  const [removing, setRemoving] = useState(false);
  useEffect(() => {
    const dialog = ref.current!;
    dialog.showModal();
    dialog.querySelector('textarea')?.focus();
    return () => dialog.close();
  }, []);
  const write = (entry?: Entry) => {
    try { saveNote(root, workspace.id, note, entry); close(); }
    catch (e) { setError(e instanceof Error && e.message.startsWith('This note') ? e.message : 'Could not save this note. Check device storage.'); }
  };
  const linked = pulls.find(p => p.key === pull);
  const refs = text.toLowerCase().match(/(?:https:\/\/github\.com\/)?[\w.-]+\/[\w.-]+(?:#|\/pull\/)\d+\b/g);
  const suggested = refs && pulls.find(p => refs.includes((p.repository + '#' + p.number).toLowerCase()) || refs.includes(p.url.toLowerCase()));
  return (<DraggableDialog ref={ref} className="workspace-note-editor" aria-label="Workspace note" onCancel={close}>
    <DialogHeader><Icon name="notes" size={17}/><strong>{workspace.name}</strong><button className="icon-button" onClick={close} aria-label="Close note"><Icon name="close" size={16}/></button></DialogHeader>
    <form onSubmit={event => {
      event.preventDefault();
      if (!text.trim() && mark === "note" && !pull && !time) return;
      const due = time ? new Date(time).getTime() : undefined;
      if (due !== undefined && (!Number.isFinite(due) || (due <= Date.now() && (!note?.due || time !== localTime(note.due))))) {
        setError('Choose a future time for your reminder.'); return;
      }
      write({ text: text.trim(), mark, due, pull: pull || undefined, updated: Date.now() });
    }}>
      <textarea aria-label="Workspace note text" maxLength={500} rows={3} placeholder="What should you remember?" value={text}
        onChange={e => setText(e.target.value)} onKeyDown={e => {
          if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) { e.preventDefault(); e.currentTarget.form?.requestSubmit(); }
        }}/>
      <div className="note-marks" role="group" aria-label="Status">{marks.map(m =>
        <button key={m} type="button" data-mark={m} aria-pressed={mark === m} onClick={() => setMark(m)}>{labels[m]}</button>)}</div>
      <div className="note-setting"><label><Icon name="bell" size={14}/>Remind me<input aria-label="Reminder time" type="datetime-local" value={time} onChange={e => setTime(e.target.value)}/></label>
        {time ? <button type="button" onClick={() => setTime('')}>Clear</button> :
          <button type="button" onClick={() => setTime(localTime(Date.now() + 3600000))}>In 1 hour</button>}
      </div>
      {(pull || pulls.length > 0) && <label className="note-setting"><Icon name="pullRequest" size={14}/>Wait for merge
        <select value={pull} onChange={e => { setPull(e.target.value); if (e.target.value) setMark('waiting'); }}>
          <option value="">No dependency</option>
          {pull && !linked && <option value={pull}>{pull.split(':').pop()} · Unavailable</option>}
          {pulls.map(p => <option key={p.key} value={p.key}>{p.repository}#{p.number} · {p.title}</option>)}
        </select>
      </label>}
      {!pull && suggested && <button type="button" onClick={() => { setPull(suggested.key); setMark('waiting'); }}>Link {suggested.repository}#{suggested.number}</button>}
      {linked && <small>{linked.status === 'merged' ? 'Merged · This workspace is unblocked.' : 'The sidebar will show Unblocked when this pull request merges.'}</small>}
      {!!note?.history.length && <details><summary>Previous notes · {note.history.length}</summary>
        {note.history.map((old, i) => <p key={i}><b>{labels[old.mark]} · {shortDate(old.updated)}</b> {old.text}</p>)}</details>}
      <small>Private to this device · Reminders appear in your Inbox</small>
      {error && <div role="alert">{error}</div>}
      <footer>{note && <button className="note-remove" type="button" onClick={() => removing ? write() : setRemoving(true)}>{removing ? 'Delete note and history?' : 'Delete note'}</button>}
        <button type="button" onClick={close}>Cancel</button>
        <button className="primary" disabled={!text.trim() && mark === 'note' && !pull && !time}>Save note</button>
      </footer>
    </form>
  </DraggableDialog>);
}

export function NoteInbox({ rows, open }: { rows: { id: string; name: string; view: NoteView }[]; open(id: string): void }) {
  if (!rows.length) return null;
  return <section className="note-inbox" aria-label="Workspace reminders">
    {rows.map(({ id, name, view }) => <button key={id} onClick={() => open(id)} data-ready={view.unblocked}>
      <Icon name={view.unblocked ? 'check' : 'bell'} size={15}/>
      <span><strong>{name} · {view.unblocked ? 'Unblocked' : 'Reminder due'}</strong>
        <span>{view.note.text || view.note.pull?.split(':').pop() || view.label}</span></span>
    </button>)}
  </section>;
}
