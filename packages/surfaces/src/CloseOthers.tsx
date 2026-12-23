import { useEffect, useState } from 'react';
import type { Session } from '@lazybox/protocol';
import { canCloseFrom, forConversations } from './conversation-batch';
import { isListed } from './attention';
import { ConfirmDialog } from './ConfirmDialog';
import { conversationName, mergeConversations } from './conversation-model';
import { humanError } from './human-error';
import { useMessageScope, type MessageScope } from './MessageArtifactActions';
import { useRunner } from './RunnerContext';
import { showToast } from './toasts';
import './conversation-batch.css';

// A reply can offer a preview. It never supplies a workspace, IDs or consent.
export function CloseOthersOffer() {
  const scope = useMessageScope();
  const [open, setOpen] = useState('');
  if (!scope?.canCloseOthers || !scope.sessionId || !scope.collectionId) return null;
  return <>
    <button onClick={() => setOpen(scope.sessionId)}>Close other conversations…</button>
    {open === scope.sessionId && <CloseOthersDialog scope={scope} close={() => setOpen('')}/>}
  </>;
}

function otherChat(s: Session, scope: MessageScope) {
  return s.collectionId === scope.collectionId && s.id !== scope.sessionId &&
    (s.conversationId || s.id) !== (scope.conversationId || scope.sessionId) &&
    isListed(s) && !s.lineage?.missionId && (!s.purpose || s.purpose === 'coding') && !s.archivedAtUnixMillis &&
    !s.recoveryRequired && !s.continuedInSessionId && !s.successorExecutionId;
}

function CloseOthersDialog({ scope, close }: {scope: MessageScope; close(): void}) {
  const { api, refresh } = useRunner();
  const [rows, setRows] = useState<Session[]>();
  const [error, setError] = useState('');
  const [consent, setConsent] = useState(false);
  const { collectionId, sessionId, conversationId } = scope;
  useEffect(() => {
    const controller = new AbortController();
    const load = async () => {
      const history: Session[] = [];
      // History offsets count stored records, including rows hidden by deletion.
      for (let offset = 0; ; offset += 50) {
        const page = await api.listHistory({collectionId, limit: 50, offset}, {signal: controller.signal, timeoutMs: 15000});
        history.push(...page.sessions);
        if (!page.hasMore) break;
      }
      if (!controller.signal.aborted) setRows(mergeConversations(history, []).filter(s => otherChat(s, {collectionId, sessionId, conversationId})));
    };
    void load().catch(e => { if (!controller.signal.aborted) setError(humanError(e)); });
    return () => controller.abort();
  }, [api, collectionId, sessionId, conversationId]);

  const selected = rows ?? [];
  const stop = selected.some(s => !s.closed);
  const confirm = async () => {
    const source = (await api.getSession({sessionId})).session;
    if (!source || !canCloseFrom(source) || source.id !== sessionId || source.collectionId !== collectionId ||
        (source.conversationId || source.id) !== (conversationId || sessionId)) throw new Error('Reopen the current conversation first.');
    close();
    const failures = await forConversations(selected, async row => {
      try {
        const target = { sessionId: row.id };
        const current = (await api.getSession(target, {timeoutMs: 15000})).session;
        if (!current || current.id !== row.id || !otherChat(current, scope) ||
            (current.conversationId || current.id) !== (row.conversationId || row.id) ||
            current.closed !== row.closed || (current.busy && !row.busy)) throw new Error('Conversation changed. Review it again.');
        if (!current.closed) {
          const ended = await api.stopSessionResources(target, {timeoutMs: 120000});
          if (ended.session?.id !== row.id || !ended.session.closed) throw new Error('Could not confirm it ended.');
        }
        await api.archiveConversation({...target, archived: true}, {timeoutMs: 15000});
        return '';
      } catch (e) { return conversationName(row) + ' — ' + humanError(e); }
    });
    refresh();
    const failed = failures.filter(Boolean);
    showToast(failed.length
      ? {tone:'failed', title:`Archived ${selected.length - failed.length} of ${selected.length}`, body:failed.join(' · ')}
      : {tone:'info', title:`Moved ${selected.length} to History. This conversation stayed open.`});
  };
  return <ConfirmDialog className="batch-dialog" title="Close other conversations?" onClose={close}
    confirm={stop ? `End and archive ${selected.length}` : `Archive ${selected.length}`} working="Checking…" onConfirm={confirm}
    canConfirm={!!selected.length} error={error} status={!error && !rows ? 'Loading conversations…' : undefined}
    check={stop ? {label:'Stop the selected agents, including running turns and background commands', checked:consent, onChange:setConsent, required:true} : undefined}
    details={busy => rows && (rows.length ? <ul className="batch-targets">{rows.map(row => <li key={row.id}>
      <div><strong>{conversationName(row)}</strong><small>{row.closed ? 'Saved' : row.busy ? 'Running' : 'Open'}</small></div>
      <button disabled={busy} onClick={() => { setConsent(false); setRows(rows.filter(s => s.id !== row.id)); }}>Keep open</button>
    </li>)}</ul> : <p>No other eligible conversations.</p>)}>
    This chat stays open. Selected conversations in this workspace move to History. Managed and recovery sessions are excluded.
  </ConfirmDialog>;
}
