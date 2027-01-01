// Keep binary draft data with the host when it stores files itself (the
// desktop app), else in the window origin's database. The compact text draft
// references exact file identities, including for same-named files.
import type { ViewStateStore } from '@lazybox/platform';
import { pastedTextOf, restorePastedText } from './attachment-boxes';

type Entry = { id: string; name: string; type: string; lastModified: number } & ({ bytes: ArrayBuffer } | { text: string });
const pending = new Map<string, Promise<void>>();
const ids = new WeakMap<File, string>();
let database: Promise<IDBDatabase> | undefined;
function openDatabase() {
  if (!database) database = new Promise<IDBDatabase>((resolve, reject) => {
    const request = indexedDB.open('lazybox-composer-files', 1);
    request.onupgradeneeded = () => request.result.createObjectStore('drafts');
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => reject(request.error);
  }).catch(error => { database = undefined; throw error; });
  return database;
}

export function draftFileId(file: File) {
  const id = ids.get(file) || crypto.randomUUID();
  ids.set(file, id);
  return id;
}

const key = (store: ViewStateStore, session: string) => store.key + ':draft:' + (session || 'new');

async function saveInPage(draftKey: string, entries: Entry[]) {
  const db = await openDatabase();
  const tx = db.transaction('drafts', 'readwrite');
  const drafts = tx.objectStore('drafts');
  if (entries.length) drafts.put(entries, draftKey);
  else drafts.delete(draftKey);
  await new Promise<void>((resolve, reject) => {
    tx.oncomplete = () => resolve();
    tx.onabort = () => reject(tx.error);
  });
}

async function loadFromPage(draftKey: string) {
  const db = await openDatabase();
  const request = db.transaction('drafts').objectStore('drafts').get(draftKey);
  return new Promise<Entry[]>((resolve, reject) => {
    request.onsuccess = () => resolve(request.result || []);
    request.onerror = () => reject(request.error);
  });
}

// What a host keeps: the length of a JSON header, the header, then each file's bytes in order.
type PackedEntry = Omit<Entry, 'bytes' | 'text'> & { text?: string; size?: number };
function pack(entries: Entry[]): Uint8Array<ArrayBuffer> {
  if (!entries.length) return new Uint8Array();
  const header = new TextEncoder().encode(JSON.stringify(entries.map((entry): PackedEntry => {
    if ('text' in entry) return entry;
    const { bytes, ...metadata } = entry;
    return { ...metadata, size: bytes.byteLength };
  })));
  const contents = entries.flatMap(entry => 'text' in entry ? [] : [new Uint8Array(entry.bytes)]);
  const packed = new Uint8Array(4 + header.length + contents.reduce((total, bytes) => total + bytes.length, 0));
  new DataView(packed.buffer).setUint32(0, header.length);
  packed.set(header, 4);
  let at = 4 + header.length;
  for (const bytes of contents) { packed.set(bytes, at); at += bytes.length; }
  return packed;
}
function unpack(packed: ArrayBuffer): Entry[] {
  if (!packed.byteLength) return [];
  let at = 4 + new DataView(packed).getUint32(0);
  const header: PackedEntry[] = JSON.parse(new TextDecoder().decode(new Uint8Array(packed, 4, at - 4)));
  return header.map(({ text, size = 0, ...metadata }) => {
    if (text !== undefined) return { ...metadata, text };
    if (at + size > packed.byteLength) throw new Error('The saved draft files are incomplete');
    const bytes = packed.slice(at, at + size);
    at += size;
    return { ...metadata, bytes };
  });
}

export function saveDraftFiles(store: ViewStateStore, session: string, files: File[]) {
  const draftKey = key(store, session);
  const previous = pending.get(draftKey);
  const save = async () => {
    // WebKit can refuse File objects in a private window. Persist their bytes.
    const entries = await Promise.all(files.map(async (file): Promise<Entry> => {
      const metadata = { id: draftFileId(file), name: file.name, type: file.type, lastModified: file.lastModified };
      const text = pastedTextOf(file);
      return text === undefined ? { ...metadata, bytes: await file.arrayBuffer() } : { ...metadata, text };
    }));
    await (store.files ? store.files.save(draftKey, pack(entries)) : saveInPage(draftKey, entries));
  };
  const done = previous ? previous.then(save, save) : save();
  pending.set(draftKey, done);
  return done.finally(() => { if (pending.get(draftKey) === done) pending.delete(draftKey); });
}

/** Wait for the saves under way, before this window goes. A failed one was already reported. */
export async function draftFilesSaved(flushMetadata?: () => Promise<void>): Promise<void> {
  // Edits can queue another write while either the file or its metadata is saving.
  do {
    while (pending.size) await Promise.allSettled(pending.values());
    await flushMetadata?.();
  } while (pending.size);
}

async function loadEntries(store: ViewStateStore, draftKey: string) {
  if (!store.files) return loadFromPage(draftKey);
  const kept = unpack(await store.files.load(draftKey));
  if (kept.length) return kept;
  // A draft of a version that kept its files in the page: the host takes them over.
  const older = await loadFromPage(draftKey).catch(() => []);
  if (older.length) await store.files.save(draftKey, pack(older)).then(() => saveInPage(draftKey, [])).catch(() => {});
  return older;
}

export async function loadDraftFiles(store: ViewStateStore, session: string) {
  const draftKey = key(store, session);
  await pending.get(draftKey)?.catch(() => {});
  const entries = await loadEntries(store, draftKey);
  return new Map(entries.map(entry => {
    const { id, name, type, lastModified } = entry;
    const file = 'text' in entry ? restorePastedText(name, entry.text, lastModified, type) : new File([entry.bytes], name, { type, lastModified });
    ids.set(file, id);
    return [id, file];
  }));
}
