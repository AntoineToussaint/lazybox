import { useEffect, useMemo, useReducer } from 'react';
import type { ItemLink } from '@lazybox/protocol';
import { deliveredPulls } from './pull-requests-model';
import { useAttentionRoot } from './useAttention';

export const labels = { note: 'Note', waiting: 'Waiting', blocked: 'Blocked', follow: 'Follow up', important: 'Important' } as const;
export type Mark = keyof typeof labels;
export type Entry = { text: string; mark: Mark; due?: number; pull?: string; updated: number };
export type WorkspaceNote = Entry & { history: Entry[] };
export type Filter = 'all' | 'noted' | 'due' | 'unblocked' | Mark;
const changed = 'lazybox-workspace-note';
const prefix = (root: string) => 'lazybox:workspace-note:v1:' + encodeURIComponent(root) + ':';
const key = (root: string, id: string) => prefix(root) + encodeURIComponent(id);

function valid(v: Entry): boolean {
  return !!v && typeof v.text === 'string' && typeof v.mark === 'string' && Object.hasOwn(labels, v.mark)
    && Number.isFinite(v.updated) && (v.due === undefined || Number.isFinite(v.due))
    && (v.pull === undefined || typeof v.pull === 'string');
}

// One private record per workspace. A write in one window cannot overwrite a
// different workspace, and deleting a note removes its revisions as well.
function read(root: string, id: string): WorkspaceNote | undefined {
  const raw = localStorage.getItem(key(root, id));
  if (!raw) return;
  const row = JSON.parse(raw);
  if (valid(row) && Array.isArray(row.history) && row.history.every(valid)) return row;
  throw new Error('Invalid workspace note');
}

export function saveNote(root: string, id: string, previous?: WorkspaceNote, entry?: Entry) {
  const current = read(root, id);
  if (current?.updated !== previous?.updated) throw new Error('This note changed in another window. Reopen it to see the latest version.');
  if (!entry) localStorage.removeItem(key(root, id));
  else {
    const history: Entry[] = [];
    if (current) {
      const { history: older, ...last } = current;
      history.push(last, ...older.slice(0, 4));
    }
    localStorage.setItem(key(root, id), JSON.stringify({ ...entry, history }));
  }
  window.dispatchEvent(new Event(changed));
}

export type NoteView = { note: WorkspaceNote; due: boolean; unblocked: boolean; label: string };
export function useWorkspaceNotes(collections: readonly { id: string }[], links: readonly ItemLink[]) {
  const root = useAttentionRoot();
  const [version, refresh] = useReducer(n => n + 1, 0);
  const pulls = useMemo(() => deliveredPulls(links).filter(p => p.number && p.repository), [links]);
  // Tracked PRs and workspace snapshots refresh frequently. Read device
  // storage only when the membership or the local notes actually change.
  const ids = JSON.stringify(collections.map(c => c.id));
  const entries = useMemo(() => {
    const result = new Map<string, WorkspaceNote>();
    for (const id of JSON.parse(ids) as string[]) {
      try {
        const note = read(root, id);
        if (note) result.set(id, note);
      } catch { /* Other notes remain available. A write reports storage problems. */ }
    }
    return result;
  }, [root, ids, version]);
  const notes = useMemo(() => {
    const result = new Map<string, NoteView>();
    const merged = new Set(pulls.filter(p => p.status === 'merged').map(p => p.key));
    const now = Date.now();
    for (const [id, note] of entries) {
      const due = !!note.due && note.due <= now;
      const unblocked = !!note.pull && merged.has(note.pull);
      result.set(id, { note, due, unblocked, label: unblocked ? 'Unblocked' : labels[note.mark] });
    }
    return result;
  }, [entries, pulls]);
  useEffect(() => {
    const sync = (e: StorageEvent) => { if (!e.key || e.key.startsWith(prefix(root))) refresh(); };
    window.addEventListener('storage', sync);
    window.addEventListener(changed, refresh);
    window.addEventListener('focus', refresh);
    return () => {
      window.removeEventListener('storage', sync);
      window.removeEventListener(changed, refresh);
      window.removeEventListener('focus', refresh);
    };
  }, [root]);
  useEffect(() => {
    let next = Infinity;
    for (const { note, due } of notes.values()) if (note.due && !due) next = Math.min(next, note.due);
    if (next === Infinity) return;
    const timer = window.setTimeout(refresh, Math.min(2_147_483_647, Math.max(0, next - Date.now())));
    return () => window.clearTimeout(timer);
  }, [notes]);
  return { root, notes, pulls };
}

export function useNoteInbox(collections: readonly { id: string; name: string }[], links: readonly ItemLink[]) {
  const { notes } = useWorkspaceNotes(collections, links);
  return collections.flatMap(({ id, name }) => {
    const view = notes.get(id);
    return view && (view.due || view.unblocked) ? [{ id, name, view }] : [];
  });
}
