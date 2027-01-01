import test, { afterEach } from 'node:test';
import assert from 'node:assert/strict';
import type { ViewStateStore } from '@lazybox/platform';

type DraftFiles = typeof import('../packages/surfaces/src/draft-files.ts');
let loads = 0;
/** The module as a window that just loaded has it: nothing kept in memory. */
const newWindow = (): Promise<DraftFiles> => import(`../packages/surfaces/src/draft-files.ts?window=${++loads}`);

/** The desktop host's files (src-tauri/src/draft_files.rs), which outlive every page. */
function host() {
  const kept = new Map<string, ArrayBuffer>();
  const store: ViewStateStore = { key: 'runner:main', getItem: () => null, setItem: () => {}, files: {
    load: async key => kept.get(key) ?? new ArrayBuffer(0),
    save: async (key, bytes) => { if (bytes.length) kept.set(key, bytes.slice().buffer); else kept.delete(key); },
  } };
  return { kept, store };
}

/** The little of IndexedDB draft-files.ts uses, for one web origin. */
function pageDatabase(values: Map<string, unknown>) {
  const succeed = (result?: unknown) => { const request = { result, onsuccess: () => {} }; setTimeout(() => request.onsuccess()); return request; };
  const objectStore = {
    get: (key: string) => succeed(values.get(key)),
    put: (value: unknown, key: string) => { values.set(key, value); },
    delete: (key: string) => { values.delete(key); },
  };
  const db = { transaction: () => { const tx = { objectStore: () => objectStore, oncomplete: () => {} }; setTimeout(() => tx.oncomplete()); return tx; } };
  Object.assign(globalThis, { indexedDB: { open: () => succeed(db) } });
}
afterEach(() => { Reflect.deleteProperty(globalThis, 'indexedDB'); });

const drawing = () => new File([new Uint8Array([0, 137, 80, 255])], 'drawing.excalidraw.png', { type: 'image/png', lastModified: 7 });

test('a drawing comes back in a window whose web origin is new', async () => {
  const { store, kept } = host();
  // Each window here has an origin with no database of its own.
  const before = await newWindow();
  const files = [drawing(), new File([], 'empty.txt'), new File(['second'], 'drawing.excalidraw.png', { type: 'image/png' })];
  await before.saveDraftFiles(store, 'session', files);

  const after = await newWindow();
  const restored = await after.loadDraftFiles(store, 'session');
  assert.deepEqual([...restored.keys()], files.map(before.draftFileId), 'the draft finds them by the same identities');
  const [first, empty, second] = restored.values();
  assert.deepEqual([first.name, first.type, first.lastModified], ['drawing.excalidraw.png', 'image/png', 7]);
  assert.deepEqual([...new Uint8Array(await first.arrayBuffer())], [0, 137, 80, 255]);
  assert.equal(empty.size, 0);
  assert.equal(await second.text(), 'second');
  assert.equal((await after.loadDraftFiles(store, 'other')).size, 0);

  await after.saveDraftFiles(store, 'session', []);
  assert.equal(kept.size, 0, 'a sent draft leaves no file behind');
});

test('files an older version kept in the page move to the host', async () => {
  const { store } = host();
  const page = new Map<string, unknown>();
  pageDatabase(page);
  const { files: _, ...older } = store;
  const file = drawing();
  const id = await newWindow().then(async window => { await window.saveDraftFiles(older, 'session', [file]); return window.draftFileId(file); });
  assert.equal(page.size, 1);

  assert.ok((await (await newWindow()).loadDraftFiles(store, 'session')).has(id));
  assert.equal(page.size, 0, 'the page keeps no second copy');
  pageDatabase(new Map());
  assert.ok((await (await newWindow()).loadDraftFiles(store, 'session')).has(id), 'and a new origin still has it');
});

test('closing a window waits for a file still being saved, even one that fails', async () => {
  const { store } = host();
  let finish = () => {};
  store.files!.save = () => new Promise((_, reject) => { finish = () => reject(new Error('disk full')); });
  const window = await newWindow();
  const saving = window.saveDraftFiles(store, 'session', [drawing()]);
  let saved = false;
  const waiting = window.draftFilesSaved().then(() => { saved = true; });
  await new Promise(resolve => setTimeout(resolve, 5));
  assert.equal(saved, false);
  finish();
  await assert.rejects(saving, /disk full/);
  await waiting;
});

test('closing drains a replacement queued behind an in-flight save', async () => {
  const { store } = host();
  const window = await newWindow();
  const gates = [Promise.withResolvers<void>(), Promise.withResolvers<void>()];
  let writes = 0;
  store.files!.save = () => gates[writes++].promise;
  const first = window.saveDraftFiles(store, 'session', [drawing()]);
  let closed = false;
  const closing = window.draftFilesSaved().then(() => { closed = true; });
  const replacement = window.saveDraftFiles(store, 'session', []);
  gates[0].resolve();
  await first;
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(writes, 2);
  assert.equal(closed, false);
  gates[1].resolve();
  await Promise.all([replacement, closing]);
  assert.equal(closed, true);
});

test('a file added during metadata flush delays returning the window', async () => {
  const { store } = host();
  const window = await newWindow();
  const gate = Promise.withResolvers<void>();
  store.files!.save = () => gate.promise;
  let flushes = 0;
  let returned = false;
  const returning = window.draftFilesSaved(async () => {
    if (++flushes === 1) void window.saveDraftFiles(store, 'session', [drawing()]);
  }).then(() => { returned = true; });
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(returned, false);
  gate.resolve();
  await returning;
  assert.equal(flushes, 2);
});
