import { useState } from 'react';
import type { ItemLink, Session } from '@lazybox/protocol';
import { useRunner } from './RunnerContext';
import { nudgeTrackedItems } from './tracked-items-poll';
import { humanError } from './human-error';

const actions = [
  ['checks', 'Notify when checks finish'],
  ['merged', 'Notify when merged'],
  ['fix', 'Fix failed checks'],
  ['review', 'Handle review feedback'],
  ['merge', 'Merge when green'],
] as const;

export function conversationPulls(links: readonly ItemLink[], session: Session) {
  return links.filter(link => link.role === 'delivers' && link.collectionId === session.collectionId && !link.collectionDeleted &&
    link.item?.ref?.provider === 'github' && link.item.pullRequest &&
    (link.conversationId ? link.conversationId === session.conversationId : link.sessionId === session.id) &&
    (link.triggers?.length || (link.item.pullRequest.headSha && !['merged','closed'].includes(link.item.state?.category || ''))));
}

export function PullTriggers({ link, session }: { link: ItemLink; session: Session }) {
  const { api } = useRunner();
  const [action, setAction] = useState('');
  const [method, setMethod] = useState('squash');
  const [saving, setSaving] = useState(false);
  const [problem, setProblem] = useState('');
  const item = link.item!, pr = item.pullRequest!, ref = item.ref!;
  const ended = ['closed','merged'].includes(item.state?.category || '');
  const rows = link.triggers || [];
  const label = (key: string) => actions.find(([value]) => value === key)?.[1] || key;
  async function change(key: string, cancel: boolean) {
    setSaving(true);
    setProblem('');
    try {
      await api.setPullTrigger({ collectionId: link.collectionId, sessionId: session.id, ref, action: key,
        expectedHead: pr.headSha, expectedBase: pr.base, method: key === 'merge' ? method : '',
        previousId: rows.find(row => row.action === key)?.id || '', cancel });
      setAction('');
    } catch (error) { setProblem(humanError(error)); }
    finally { setSaving(false); nudgeTrackedItems(api); }
  }
  return <section className="pull-triggers" aria-label={'Triggers for ' + ref.key}>
    <div className="completion-title">
      <strong>{ref.key} · {pr.headSha.slice(0,8)}</strong>
      {!ended && !session.closed && <select aria-label={'Add trigger for ' + ref.key} value={action} disabled={saving}
        onChange={event => { setAction(event.target.value); setProblem(''); }}>
        <option value="">Add trigger…</option>
        {actions.map(([key, title]) => <option key={key} value={key} disabled={rows.some(row => (row.active || row.status === 'Sending') && row.action === key)}>{title}</option>)}
      </select>}
    </div>
    {action && !ended && <div className="trigger-confirm">
      {action === 'merge' ? <>
        <select aria-label="Merge method" value={method} onChange={event => setMethod(event.target.value)}>
          <option value="squash">Squash</option><option value="merge">Merge commit</option><option value="rebase">Rebase</option>
        </select>
        <span>Automatically merge {pr.headSha.slice(0,8)} into {pr.base} when checks pass and GitHub allows it. A new commit cancels this approval.</span>
      </> : <span>{action === 'fix' || action === 'review'
        ? 'Authorize one agent turn to investigate, edit, test and push fixes on this revision. No merge.'
        : 'Send a notification for this revision using your notification settings. No agent turn.'}</span>}
      <button type="button" disabled={saving || !pr.base || !pr.headSha} onClick={() => void change(action,false)}>
        {action === 'merge' ? 'Authorize automatic merge' : 'Watch once'}
      </button>
      <button type="button" disabled={saving} onClick={() => setAction('')}>Cancel</button>
    </div>}
    {rows.map(row => <div key={row.id} className="trigger-row" data-active={row.active}>
      <span>{label(row.action)}{row.method && ' · ' + row.method} · {row.headSha.slice(0,8)} · {row.status}</span>
      {row.active && <button type="button" disabled={saving} aria-label={'Cancel ' + label(row.action)} onClick={() => void change(row.action,true)}>Cancel</button>}
    </div>)}
    {problem && <div role="alert">{problem}</div>}
  </section>;
}
