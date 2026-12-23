import type { RunnerClient } from '@lazybox/client-core';
import type { PendingDeletion } from '@lazybox/protocol';
import { useSyncExternalStore } from 'react';

// A row may be present in both live Info and a stale history page. Hide it
// across views until the Runner rejects the request, undoes it or finishes it.
function createStore() {
  const listeners = new Set<() => void>();
  let snapshot = new Map<string, PendingDeletion | null>();
  const update = (id: string, entry?: PendingDeletion | null) => {
    snapshot = new Map(snapshot);
    if (entry === undefined) snapshot.delete(id);
    else snapshot.set(id, entry);
    listeners.forEach(notify => notify());
  };
  return {
    subscribe(notify: () => void) { listeners.add(notify); return () => { listeners.delete(notify); }; },
    read: () => snapshot,
    update,
    reconcile(before: typeof snapshot, entries: PendingDeletion[]) {
      for (const [id, entry] of before) {
        // A read started before scheduling must not roll back a newer deletion.
        if (entry && snapshot.get(id) === entry && !entries.some(e => e.id === entry.id && !e.failure)) update(id);
      }
    },
  };
}

const stores = new WeakMap<RunnerClient, ReturnType<typeof createStore>>();
export function conversationDeletions(api: RunnerClient) {
  let store = stores.get(api);
  if (!store) { store = createStore(); stores.set(api, store); }
  return store;
}

export function useDeletingConversations(api: RunnerClient) {
  const store = conversationDeletions(api);
  return useSyncExternalStore(store.subscribe, store.read);
}
