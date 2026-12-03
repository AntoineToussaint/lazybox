import { useMemo, useRef, useState, type KeyboardEvent as ReactKeyboardEvent } from 'react';
import { Icon } from './Icons';
import { humanError } from './human-error';
import { profileProposalLabel, profileProposalOf } from './profile-proposal-model';
import { CardHead, editable, focusDecision, Kbd, useChatKeys, useInitialFocus } from './request-parts';
import type { RequestCardProps } from './RequestCards';

const capital = (value: string) => value.charAt(0).toUpperCase() + value.slice(1);

const rows = [
  { id: 'add', label: 'Add to my profile', detail: 'Every agent is told it from its next message', key: 'y', tone: 'allow' },
  { id: 'dismiss', label: 'Dismiss', detail: 'It is not added; nothing is saved', key: 'n', tone: 'deny' },
] as const;

/**
 * An agent proposes an entry for the person's profile (ABOUT_YOU.md): it
 * quotes a message they sent, and only they add it. The agent is not waiting
 * on the answer.
 */
export function ProfileProposalCard({ request, api, onError, position, agentName = 'the agent' }: RequestCardProps) {
  const view = useMemo(() => profileProposalOf(request), [request.providerDataJson, request.requestId]);
  const [mode, setMode] = useState<'ask' | 'sending' | 'done'>('ask');
  const [done, setDone] = useState('');
  const card = useRef<HTMLElement>(null);
  const busy = useRef(false);
  const label = profileProposalLabel(view);
  const decide = async (id: typeof rows[number]['id']) => {
    if (busy.current || mode !== 'ask') return;
    busy.current = true; setMode('sending');
    try {
      if (id === 'add') await api.acceptAboutSuggestions({ ids: [view.id] });
      else await api.dismissAboutSuggestions({ ids: [view.id] });
      // Settings pages that are open show the profile as it now is.
      window.dispatchEvent(new Event('lazybox-settings-saved'));
      setDone(id === 'add' ? 'Added to your profile · edit it in Settings → Agents & workspaces' : 'Dismissed · not added');
      setMode('done');
    } catch (e) { onError(humanError(e)); setMode('ask'); }
    finally { busy.current = false; }
  };
  const onKey = (event: { key: string }) => {
    if (mode !== 'ask') return false;
    const digit = /^[1-9]$/.test(event.key) ? Number(event.key) - 1 : -1;
    const row = digit >= 0 ? rows[digit] : rows.find(r => r.key === event.key.toLowerCase());
    if (!row) return false;
    void decide(row.id); return true;
  };
  useChatKeys(card, onKey);
  useInitialFocus(card);
  const cardKeys = (event: ReactKeyboardEvent<HTMLElement>) => {
    if (event.repeat || editable(event.target) || event.metaKey || event.ctrlKey || event.altKey) return;
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') { focusDecision(event.currentTarget, event.key); event.preventDefault(); return; }
    if (onKey(event)) event.preventDefault();
  };
  const keys = !position || position.index === 0;
  return <article ref={card} tabIndex={-1} className="request profile-proposal-card" aria-label={`Profile suggestion: ${label}`} onKeyDown={cardKeys}>
    <CardHead eyebrow="About you · Suggestion" position={position}/>
    <h3>{capital(agentName)} suggests adding to your profile</h3>
    <p className="profile-proposal-entry"><strong>{label}</strong></p>
    {view.evidence && <p className="profile-proposal-quote"><span>You wrote</span><q>{view.evidence}</q></p>}
    {view.reason && <p className="repository-reason"><span>Why</span>{view.reason}</p>}
    {mode === 'done' ? <p className="repository-done" role="status"><Icon name="check" size={13}/>{done}</p>
    : <div className="decision-rows" role="group" aria-label="Your decision">
      {rows.map((row, i) => <button key={row.id} type="button" className="decision-row" data-row={row.id} data-tone={row.tone} aria-label={row.label} aria-keyshortcuts={[String(i + 1), row.key].join(' ')} disabled={mode !== 'ask'} title={row.detail} onClick={() => void decide(row.id)}>
        {keys && <Kbd>{i + 1}</Kbd>}
        <span className="decision-text"><span>{row.label}</span><small>{row.detail}</small></span>
        {keys && <Kbd>{row.key.toUpperCase()}</Kbd>}
      </button>)}
    </div>}
  </article>;
}
