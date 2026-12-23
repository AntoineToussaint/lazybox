import type { RunnerClient } from '@lazybox/client-core';
import { useState } from 'react';
import type { PendingDeletion, Session } from '@lazybox/protocol';
import { conversationName } from './conversation-model';
import { conversationOpeners } from './conversation-requests';
import { humanError } from './human-error';
import { OwnershipDialog } from './OwnershipPanel';
import { announceDeletion } from './PendingDeletions';
import { useRunner } from './RunnerContext';
import { conversationDeletions } from './conversation-deletions';
import { showToast } from './toasts';
import { forgetConversation } from './transcript-cache';

// Called synchronously from confirmation. Only the initial gesture may
// navigate away. A late Runner reply must never change the new selection.
export function deleteConversations(api: RunnerClient, refresh: () => void, sessions: Session[],
  deleted: (id: string) => void, recover?: (session: Session) => void) {
  const store = conversationDeletions(api);
  const targets = sessions.filter(session => !store.read().has(session.id));
  if (!targets.length) return;
  const schedule = async (session: Session) => {
    const sessionId = session.id;
    store.update(sessionId, null);
    deleted(sessionId);
    try {
      const { session: current } = await api.getSession({ sessionId }, { timeoutMs: 15000 });
      if (!current || current.id !== sessionId || current.collectionId !== session.collectionId ||
          current.conversationId !== session.conversationId) throw new Error('Conversation no longer available.');
      if (current.recoveryRequired) {
        if (!recover) throw new Error('Settle unconfirmed processes in this conversation first.');
        store.update(sessionId);
        recover(current);
        return;
      }
      const entry = await api.scheduleDeletion({ target: { case: 'conversation', value: { sessionId, stopSessions: true } } }, { timeoutMs: 120000 });
      store.update(sessionId, entry);
      forgetConversation(api, sessionId);
      conversationOpeners()?.forget(sessionId);
      return entry;
    } catch (error) {
      store.update(sessionId);
      return { name: conversationName(session), error: humanError(error) };
    }
  };
  void Promise.all(targets.map(schedule)).then(results => {
    refresh();
    const entries: PendingDeletion[] = [];
    const failures: string[] = [];
    for (const result of results) {
      if (!result) continue;
      if ('error' in result) failures.push(result.name + ' — ' + result.error);
      else entries.push(result);
    }
    if (failures.length) showToast({ tone: 'failed', title: failures.length === 1 ? 'Could not delete conversation' : 'Some conversations could not be deleted', body: failures.join(' · ') });
    const undo = async (entry: PendingDeletion) => {
      const response = await api.undoDeletion({ id: entry.id });
      if (store.read().get(entry.sessionId) === entry) store.update(entry.sessionId);
      refresh();
      return response;
    };
    if (entries.length === 1) announceDeletion(entries[0], async () => { await undo(entries[0]); });
    else if (entries.length) showToast({ tone: 'info', title: `${entries.length} moved to Recently deleted`, timeout: 5000,
      button: { label: 'Undo', run: async () => {
        const restored = await Promise.allSettled(entries.map(undo));
        if (restored.some(result => result.status === 'rejected')) showToast({ tone: 'failed', title: 'Some conversations could not be restored', body: 'Check Recently deleted.' });
      } },
    });
  });
}

export function useDeleteConversation() {
  const { api, refresh } = useRunner();
  const [recovery, setRecovery] = useState<Session>();
  const remove = (session: Session, onDeleted: () => void) => {
    deleteConversations(api, refresh, [session], onDeleted, setRecovery);
  };
  const ownership = recovery && <OwnershipDialog target={{sessionId: recovery.id}} title="Unconfirmed conversation processes"
    subject={conversationName(recovery)} what="Deleting this conversation waits" onClose={() => setRecovery(undefined)}
    onSettled={() => { setRecovery(undefined); deleteConversations(api, refresh, [recovery], () => {}); }}/>;
  return { remove, ownership };
}
