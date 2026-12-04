import { useEffect, useRef, useState } from 'react';
import type { Session } from '@lazybox/protocol';
import { useRunner } from './RunnerContext';
import { conversationReader } from './transcript-cache';
import { draftRequest, extractDraft, type DraftKind } from './pull-request-model';
import { humanError as errorText } from './human-error';

/** The conversation that did the work: the page's selection, else the
 * workspace's most recent open coding conversation. */
export function useWorkConversation(workspaceId: string, sessionId: string, allowWorkspaceFallback = true) {
  const { api } = useRunner();
  const [loaded, setLoaded] = useState<{ api: typeof api; workspaceId: string; sessionId: string; conversation?: Session }>();
  useEffect(() => {
    const control = new AbortController();
    const load = async () => {
      if (sessionId) {
        let session = (await api.getSession({ sessionId }, { signal: control.signal, timeoutMs: 10000 })).session;
        if (session?.successorExecutionId) session = (await api.getSession({ sessionId: session.successorExecutionId }, { signal: control.signal, timeoutMs: 10000 })).session || session;
        return session;
      }
      if (!allowWorkspaceFallback) return undefined;
      const history = await api.listHistory({ collectionId: workspaceId, limit: 20 }, { signal: control.signal, timeoutMs: 10000 });
      const coding = history.sessions.filter(session => !session.purpose || session.purpose === 'coding');
      return coding.find(session => !session.closed) || coding[0];
    };
    void load().then(value => { if (!control.signal.aborted) setLoaded({ api, workspaceId, sessionId, conversation: value }); }, () => { if (!control.signal.aborted) setLoaded(undefined); });
    return () => control.abort();
  }, [api, workspaceId, sessionId, allowWorkspaceFallback]);
  return loaded?.api === api && loaded.workspaceId === workspaceId && loaded.sessionId === sessionId ? loaded.conversation : undefined;
}



/** Asks the conversation's agent to write a draft and waits for its fenced reply. */
export function useAgentDraft(conversation?: Session) {
  const { api } = useRunner();
  const [waiting, setWaiting] = useState(false);
  const [error, setError] = useState('');
  const cancel = useRef<() => void>(undefined);
  useEffect(() => () => cancel.current?.(), []);
  const available = !!conversation && !conversation.closed && !conversation.fault;
  const unavailableReason = !conversation ? 'No conversation in this workspace yet' : conversation.closed ? 'The conversation has ended; continue it to ask its agent' : conversation.fault ? 'The conversation is in an error state' : '';
  const ask = (kind: DraftKind, member: string, subjects: string[]) => new Promise<string | undefined>((resolve, reject) => {
    if (!conversation || !available) { resolve(undefined); return; }
    const nonce = crypto.randomUUID(), text = draftRequest(kind, member, subjects, nonce);
    const reader = conversationReader(api, conversation.id);
    let settled = false, unsubscribe = () => {};
    const timer = setTimeout(() => finish(undefined, new Error('The agent did not reply with a draft within 3 minutes; keep this text or write your own.')), 180000);
    const finish = (value?: string, failure?: Error) => {
      if (settled) return; settled = true; clearTimeout(timer); unsubscribe(); cancel.current = undefined; setWaiting(false);
      if (failure) { setError(failure.message); reject(failure); } else resolve(value);
    };
    const check = () => {
      const messages = reader.getSnapshot().messages;
      const start = messages.findIndex(message => message.type === 'operation_accepted' && message.text.includes(`[draft ${nonce}]`));
      if (start < 0) return;
      for (const message of messages.slice(start + 1)) {
        if (message.type !== 'message_delta') continue;
        const draft = extractDraft(message.text, kind, nonce);
        if (draft !== undefined) { finish(draft); return; }
      }
    };
    unsubscribe = reader.subscribe(check);
    cancel.current = () => finish(undefined);
    setWaiting(true); setError('');
    api.apply({ sessionId: conversation.id, operationId: crypto.randomUUID(), operation: { case: 'message', value: { text, attachments: [] } } }, { timeoutMs: 30000 }).then(check, failure => finish(undefined, new Error(errorText(failure))));
  });
  return { ask, waiting, error, available, unavailableReason, stop: () => cancel.current?.() };
}
