import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent, type MouseEvent, type RefObject } from 'react';
import { createPortal } from 'react-dom';
import type { Collection, Session, Snippet } from '@lazybox/protocol';
import { isListed } from './attention';
import { ConfirmDialog } from './ConfirmDialog';
import { batchOperation, batchPlan, forConversations, selectionRange } from './conversation-batch';
import { conversationName } from './conversation-model';
import { focusWhenShown } from './focus';
import { humanError } from './human-error';
import { Icon } from './Icons';
import { imeKey } from './keyboard';
import { useRunner } from './RunnerContext';
import { showToast } from './toasts';
import { deleteConversations } from './useDeleteConversation';
import './conversation-batch.css';

type Recipient = { session: Session; workspace: string; operationId: string };
type Action = 'send' | 'delete' | 'archive' | 'archive-ended';

function canArchive(session: Session) {
  return isListed(session) && !session.archivedAtUnixMillis && !session.busy && !session.recoveryRequired &&
    !session.pending.length && session.status !== 'waiting_input' && session.status !== 'waiting_approval';
}

export function endedConversation(session: Session) {
  return session.closed && canArchive(session) && !session.continuedInSessionId && !session.successorExecutionId;
}

const selector = 'button[data-batch-id]';

export function useConversationBatch(panel: RefObject<HTMLElement | null>, sessions: readonly Session[], collections: readonly Collection[], active: string, deleted: (id: string) => void) {
  const [ids, setIds] = useState<string[]>([]);
  const [dialog, setDialog] = useState<{ action: Action; recipients: Recipient[] }>();
  const anchor = useRef('');
  const bar = useRef<HTMLDivElement>(null);
  const [fixedLayer, setFixedLayer] = useState(false);
  // Stay above the dock without making the conversation rows inert.
  useLayoutEffect(() => {
    const node = bar.current;
    if (!node || fixedLayer) return;
    try {
      if (!node.matches(':popover-open')) node.showPopover();
    } catch {
      // The dock constrains fixed descendants. Escape it without the Popover API.
      setFixedLayer(true);
    }
  }, [ids.length, fixedLayer]);
  const rows = () => [...panel.current?.querySelectorAll<HTMLButtonElement>(selector) ?? []]
    .filter(row => !row.disabled && row.getClientRects().length);
  const reset = () => { setIds([]); anchor.current = ''; };
  const visible = () => [...new Set(rows().map(row => row.dataset.batchId!))];
  const open = (action: Action, targets = visible().filter(id => ids.includes(id))) => {
    const recipients: Recipient[] = [];
    const byId = new Map(sessions.map(s => [s.id, s]));
    for (const id of targets) {
      const session = byId.get(id);
      if (!session || !isListed(session)) continue;
      recipients.push({ session, workspace: collections.find(c => c.id === session.collectionId)?.name || 'Without a workspace', operationId: crypto.randomUUID() });
    }
    if (recipients.length) setDialog({ action, recipients });
  };
  // Folds, filtering, deletion and archiving must never leave hidden recipients.
  useLayoutEffect(() => {
    if (!ids.length || dialog) return;
    const prune = () => {
      const shown = new Set(visible());
      const kept = ids.filter(id => shown.has(id));
      if (kept.length !== ids.length) setIds(kept);
      if (!shown.has(anchor.current)) anchor.current = '';
    };
    prune();
    const root = panel.current;
    root?.addEventListener('toggle', prune, true);
    return () => root?.removeEventListener('toggle', prune, true);
  });
  const select = (row: HTMLButtonElement, range: boolean, add = false) => {
    const id = row.dataset.batchId!;
    if (range) {
      const order = visible();
      const start = order.includes(anchor.current) ? anchor.current : order.includes(active) ? active : id;
      anchor.current = start;
      const next = selectionRange(order, start, id);
      setIds(add ? [...new Set([...ids, ...next])] : next);
    } else {
      anchor.current = id;
      setIds(ids.includes(id) ? ids.filter(item => item !== id) : [...ids, id]);
    }
    focusWhenShown(row, { preventScroll: true });
    row.scrollIntoView({ block: 'nearest' });
  };
  const capture = (event: MouseEvent<HTMLElement>) => {
    if (dialog || event.altKey || event.button !== 0 || !(event.target instanceof Element)) return;
    const row = event.target.closest<HTMLButtonElement>(selector);
    if (!row) {
      if (!event.target.closest('.workspace-link, .conversation-link')) return;
      // Shift on a heading must not switch workspaces and restore its saved tab.
      if (event.shiftKey) {
        event.preventDefault();
        event.stopPropagation();
      } else reset();
      return;
    }
    if (!event.shiftKey && !ids.length) {
      if (!event.metaKey && !event.ctrlKey) anchor.current = row.dataset.batchId!;
      return;
    }
    event.preventDefault();
    event.stopPropagation();
    select(row, event.shiftKey, event.metaKey || event.ctrlKey);
  };
  const key = (event: KeyboardEvent<HTMLElement>) => {
    if (dialog || event.defaultPrevented || imeKey(event.nativeEvent) || event.altKey || event.metaKey || event.ctrlKey) return;
    const row = event.target;
    if (!(row instanceof HTMLButtonElement) || !row.matches(selector + ', .batch-bar button')) return;
    if (event.key === 'Escape' && ids.length) {
      event.preventDefault(); event.stopPropagation(); reset(); return;
    }
    if (!row.matches(selector)) return;
    if (event.shiftKey && ['ArrowDown', 'ArrowUp', ' '].includes(event.key)) {
      event.preventDefault(); event.stopPropagation();
      if (event.key === ' ') { if (!event.repeat) select(row, false); return; }
      const order = rows();
      const next = order[order.indexOf(row) + (event.key === 'ArrowUp' ? -1 : 1)];
      if (!anchor.current || !ids.length) anchor.current = row.dataset.batchId!;
      if (next) select(next, true);
    } else if (ids.length && event.key === 'Backspace') {
      event.preventDefault(); event.stopPropagation();
      if (ids.includes(row.dataset.batchId!) && !event.repeat) open('delete');
    }
  };
  const controls = <div ref={bar} popover={fixedLayer ? undefined : 'manual'} data-avoid-web-view="" className="batch-bar" role="group" aria-label="Selected conversations">
    <strong aria-live="polite">{ids.length} selected</strong>
    <button className="icon-button" aria-label="Clear selection" title="Clear selection (Esc)" onClick={reset}><Icon name="close" size={14}/></button>
    <div className="batch-actions">
      <button className="primary" onClick={() => open('send')}>Send</button>
      <button onClick={() => open('archive')}>Archive</button>
      <button title="Delete selected conversations (Backspace)" onClick={() => open('delete')}>Delete</button>
    </div>
  </div>;
  return {
    ids, capture, key, reset,
    mouseDown(event: MouseEvent<HTMLElement>) {
      // Only Shift selection should supersede the browser's text range.
      if (event.shiftKey && event.button === 0 && event.target instanceof Element && event.target.closest(selector)) event.preventDefault();
    },
    archiveEnded: (ended: Session[]) => open('archive-ended', ended.map(row => row.id)),
    bar: !!ids.length && (fixedLayer ? createPortal(controls, document.body) : controls),
    dialog: dialog && <BatchDialog {...dialog} deleted={deleted} close={done => {
      setDialog(undefined);
      if (done) reset();
    }}/>,
  };
}

function BatchDialog({ action, recipients, deleted, close }: { action: Action; recipients: Recipient[]; deleted(id: string): void; close(done: boolean): void }) {
  const { api, refresh } = useRunner();
  const sending = action === 'send';
  const archiving = action === 'archive' || action === 'archive-ended';
  const deleting = action === 'delete';
  const [text, setText] = useState('');
  const [snippets, setSnippets] = useState<Snippet[]>();
  const [catalogError, setCatalogError] = useState(false);
  const [chosen, setChosen] = useState(recipients);
  const [results, setResults] = useState<Map<string, string>>();
  const box = useRef<HTMLTextAreaElement>(null);
  useEffect(() => {
    if (!sending) return;
    box.current?.focus();
    const control = new AbortController();
    void api.listSnippets({}, { signal: control.signal, timeoutMs: 8000 }).then(response => setSnippets(response.snippets), () => setCatalogError(true));
    return () => control.abort();
  }, [api, sending]);
  const plan = batchPlan(text, snippets ?? [], chosen.map(row => row.session));
  const hasDraft = !!text.trim() && !['/compact', '/stop'].includes(text) && plan.kind !== 'snippet';
  const stopping = plan.kind === 'stop';
  const pending = chosen.filter(row => results?.get(row.session.id) !== '');
  const count = pending.length;
  const issue = (plan.kind === 'provider' || text.trim().toLowerCase().startsWith('/snippet:')) && !snippets
    ? catalogError ? 'Could not check saved commands. Reopen to retry.' : 'Checking saved commands…' : plan.kind === 'invalid' ? plan.reason : '';
  const run = async () => {
    if (deleting) {
      deleteConversations(api, refresh, chosen.map(row => row.session), deleted);
      close(true);
      return;
    }
    if (archiving) {
      close(true);
      const results = await forConversations(chosen, async ({ session }) => {
        try {
          const { session: current } = await api.getSession({sessionId: session.id}, {timeoutMs: 15000});
          if (!current || current.id !== session.id || current.collectionId !== session.collectionId ||
              current.conversationId !== session.conversationId || !canArchive(current) ||
              (action === 'archive-ended' && !endedConversation(current))) throw new Error('No longer eligible for archiving.');
          await api.archiveConversation({ sessionId: session.id, archived: true }, {timeoutMs: 30000});
          return '';
        } catch (error) {
          return conversationName(session) + ' — ' + humanError(error);
        }
      });
      refresh();
      const failures = results.filter(Boolean);
      const archived = chosen.length - failures.length;
      showToast(failures.length
        ? { tone: 'failed', title: `Archived ${archived} of ${chosen.length}`, body: failures.join(' · ') }
        : { tone: 'info', title: `Archived ${archived} · Find in History` });
      return;
    }
    if (issue || plan.kind === 'invalid') return;
    const next = new Map(results);
    const send = async ({session, operationId}: Recipient) => {
      const id = session.id;
      try {
        const {session: current} = await api.getSession({sessionId: id}, {timeoutMs: 15000});
        if (!current || current.id !== id || current.collectionId !== session.collectionId || current.conversationId !== session.conversationId || current.archivedAtUnixMillis || !isListed(current)) throw new Error('Conversation no longer available.');
        if (current.recoveryRequired) throw new Error('Settle unconfirmed processes in this conversation first.');
        if (plan.kind === 'stop' && !current.busy) {
          next.set(id, '');
          return;
        }
        if (current.closed || current.historical || current.continuedInSessionId || current.successorExecutionId || current.provider !== session.provider) throw new Error('Open this conversation to resume or check the agent.');
        if (plan.kind === 'compact' && current.busy) throw new Error('Wait for this turn to finish.');
        const receipt = await api.apply({sessionId: id, operationId, operation: batchOperation(plan, current)}, {timeoutMs: 30000});
        if (receipt.delivery === 'canceled_before_delivery') throw new Error('Delivery canceled.');
        if (receipt.error || receipt.delivery === 'failed') throw new Error(receipt.error || 'Delivery failed.');
        next.set(id, '');
      } catch (error) { next.set(id, humanError(error) || 'Could not confirm delivery.'); }
      setResults(new Map(next));
    };
    await forConversations(pending, send);
    setResults(next);
    refresh();
    if ([...next.values()].every(value => !value)) {
      showToast({tone:'info', title: (stopping ? 'Stopped or already idle in ' : 'Sent to ') + chosen.length + (chosen.length === 1 ? ' conversation' : ' conversations')});
      close(true);
    }
  };
  const blocked = archiving && chosen.some(row => !canArchive(row.session));
  return <ConfirmDialog className="batch-dialog" title={archiving ? 'Archive conversations?' : deleting ? 'Delete conversations?' : 'Send to conversations'}
    tone={deleting || stopping ? 'danger' : 'primary'} confirm={archiving ? `Archive ${count}` : results ? `Retry ${count}` : deleting ? `Delete ${count}` : stopping ? `Stop ${count}` : `Send to ${count}`}
    working={archiving ? 'Archiving…' : deleting ? 'Deleting…' : stopping ? 'Stopping…' : 'Sending…'} onClose={() => close(!!results)} onConfirm={run}
    canConfirm={count > 0 && !blocked && (!sending || (!!text.trim() && !issue))} error={blocked ? 'Remove running or unavailable conversations before archiving.' : issue}
    details={busy => <>
      <ul className="batch-targets">{chosen.map(({session,workspace}) => {
        const result = results?.get(session.id);
        return <li key={session.id}>
          <div><strong>{conversationName(session)}</strong><small>{[workspace, session.provider].filter(Boolean).join(' · ')}{session.busy ? ' · Running' : session.closed ? ' · Saved' : ''}{archiving && !canArchive(session) && ' · Cannot archive'}</small>
            {result !== undefined && <small className={result ? 'error' : 'batch-ok'}>{result || (stopping ? 'Stop requested or already idle' : 'Sent')}</small>}
          </div>
          {!busy && !results && chosen.length > 1 && <button className="icon-button" aria-label={`Remove ${conversationName(session)}`} onClick={() => setChosen(chosen.filter(item => item.session.id !== session.id))}><Icon name="close" size={15}/></button>}
        </li>;
      })}</ul>
      {sending && <fieldset disabled={busy || !!results} className="batch-input">
        <textarea ref={box} rows={4} aria-label="Message or command" placeholder="Message or /command…" value={text} onChange={event => setText(event.target.value)}/>
        <div>{['/compact','/stop'].map(value => <button disabled={hasDraft} key={value} onClick={() => {setText(value); box.current?.focus();}}>{value}</button>)}
          {!!snippets?.length && <select disabled={hasDraft} aria-label="Insert snippet" value="" onChange={event => {setText(event.target.value); box.current?.focus();}}>
            <option value="" disabled>Snippets…</option>{snippets.map(item => <option key={item.key} value={'/snippet:' + item.key}>/{item.key}</option>)}
          </select>}
        </div>
        {plan.kind === 'snippet' && <pre>{plan.text}</pre>}
        <small>{plan.kind === 'stop' ? 'Interrupt the current turn in each selected chat.' : plan.kind === 'compact' ? 'Compact each conversation’s context.' : plan.kind === 'provider' ? 'Sent as written. Each agent interprets its own slash commands.' : 'Each conversation receives a separate message. Busy agents may queue it.'}</small>
      </fieldset>}
    </>}>
    {archiving ? 'Remove these conversations from Workspaces and Agents. History keeps them and you can unarchive them there.' : deleting ? 'You can undo this in Recently deleted. When the undo period ends, running processes in these conversations stop.' : 'Check the recipients before sending.'}
  </ConfirmDialog>;
}
