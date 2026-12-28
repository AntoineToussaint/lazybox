import type { RunnerClient } from '@lazybox/client-core';
import { forConversations } from './conversation-batch';
import { useRef, useState } from 'react';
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

// Hide confirmed rows together. For a single chat, check ownership before
// leaving the selected chat and never navigate away from a later selection.
export function deleteConversations(api: RunnerClient, refresh: () => void, sessions: Session[],
  deleted: (id: string) => void, recover?: (session: Session) => void) {
  const store = conversationDeletions(api);
  const targets = sessions.filter(session => !store.read().has(session.id));
  if (!targets.length) return;
  for (const session of targets) {
    store.update(session.id, null);
    if (!recover) deleted(session.id);
  }
  const schedule = async (session: Session) => {
    const sessionId = session.id;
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
      if (recover) deleted(sessionId);
      const entry = await api.scheduleDeletion({ target: { case: 'conversation', value: { sessionId, stopSessions: true } } }, { timeoutMs: 120000 });
      store.update(sessionId, entry);
      forgetConversation(api, sessionId);
      conversationOpeners()?.forget(sessionId, session.collectionId);
      return entry;
    } catch (error) {
      store.update(sessionId);
      return { name: conversationName(session), error: humanError(error) };
    }
  };
  void forConversations(targets, schedule).then(results => {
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
      button: { label: 'Undo', undoDeletion: true, run: async () => {
        const restored = await forConversations(entries, entry => undo(entry).then(() => true, () => false));
        if (restored.includes(false)) showToast({ tone: 'failed', title: 'Some conversations could not be restored', body: 'Check Recently deleted.' });
      } },
    });
  });
}

export function useDeleteConversation(activeId?: string) {
  const active = useRef(activeId);
  active.current = activeId;
  const { api, refresh } = useRunner();
  const [recovery, setRecovery] = useState<{session: Session; leave(): void}>();
  const remove = (session: Session, onDeleted: () => void) => {
    const leave = () => { if (active.current === session.id) onDeleted(); };
    const settle = (current: Session) => setRecovery({session: current, leave});
    if (session.recoveryRequired) settle(session);
    else deleteConversations(api, refresh, [session], leave, settle);
  };
  const ownership = recovery && <OwnershipDialog target={{sessionId: recovery.session.id}} title="Unconfirmed conversation processes"
    subject={conversationName(recovery.session)} what="Deleting this conversation waits" onClose={() => setRecovery(undefined)}
    onSettled={() => { setRecovery(undefined); deleteConversations(api, refresh, [recovery.session], recovery.leave); }}/>;
  return { remove, ownership };
}
