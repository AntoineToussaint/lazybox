import { dailyBrief } from './agents-model';
import { useEffect, useRef, useState } from 'react';
import { AttentionIcon } from './Inbox';
import { Icon } from './Icons';
import { ageLabel, attentionTitle } from './attention';
import { agentHighlight } from './agent-highlight';
import { conversationName } from './conversation-model';
import type { RunnerRow } from './runner-directory';
import './agent-catch-up.css';

type Props = {
  rows: RunnerRow[]; now: number; offline: number;
  location(row: RunnerRow): string;
  mark(row: RunnerRow): void;
  open(row: RunnerRow): void;
  close(): void;
};

const filters = ['All', 'Daily brief', 'Needs you', 'Failed', 'Highlights', 'Replies'] as const;
type Filter = typeof filters[number];
function category(row: RunnerRow): Filter {
  if (row.state === 'needs-input') return 'Needs you';
  if (row.state === 'failed') return 'Failed';
  return agentHighlight(row.session.lastMessage || '') ? 'Highlights' : 'Replies';
}

export function AgentCatchUp({ rows: queue, now, offline, location, mark, open, close }: Props) {
  const dialog = useRef<HTMLDialogElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const focusAfterRead = useRef(false);
  const [filter, setFilter] = useState<Filter>('All');
  const groups = new Map<Filter, RunnerRow[]>(filters.map(name => [name, []]));
  groups.set('All', queue);
  for (const row of queue) groups.get(category(row))!.push(row);
  groups.set('Daily brief', dailyBrief(queue, now));
  const rows = groups.get(filter)!;
  const [key, select] = useState<string | undefined>(rows[0]?.key);
  const index = Math.max(0, rows.findIndex(row => row.key === key));
  const current = rows[index];
  function choose(name: Filter) {
    setFilter(name);
    select(groups.get(name)?.[0]?.key);
  }
  const highlight = current?.state === 'review' && agentHighlight(current.session.lastMessage || '');
  const canMark = current && current.state !== 'needs-input';
  useEffect(() => { dialog.current?.showModal(); (list.current?.firstElementChild as HTMLElement)?.focus(); }, []);
  useEffect(() => {
    if (key !== current?.key) select(current?.key);
    const item = list.current?.children[index] as HTMLElement | undefined;
    if (focusAfterRead.current) {
      focusAfterRead.current = false;
      (item ?? dialog.current?.querySelector<HTMLButtonElement>('.catch-filters button'))?.focus();
    }
    item?.scrollIntoView({ block: 'nearest' });
  }, [current?.key, key, index]);
  function dismiss() {
    dialog.current?.close();
    close();
  }
  function read() {
    if (!canMark) return;
    focusAfterRead.current = true;
    select((rows[index + 1] ?? rows[index - 1])?.key);
    mark(current);
  }
  function visit() {
    dismiss();
    open(current);
  }
  return <dialog className="agent-catch" aria-label="Catch up" ref={dialog} onCancel={dismiss}
    onKeyDown={event => {
      event.stopPropagation();
      if ((event.target as Element).closest('.catch-filters') && event.key === 'm') return;
      if (!current || event.metaKey || event.ctrlKey || event.altKey || event.shiftKey) return;
      const step = ['ArrowDown', 'j'].includes(event.key) ? 1 : ['ArrowUp', 'k'].includes(event.key) ? -1 : 0;
      if (step) {
        event.preventDefault();
        if (rows[index + step]) {
          select(rows[index + step].key);
          (list.current?.children[index + step] as HTMLElement)?.focus();
        }
      } else if (event.key === 'm' && !event.repeat) {
        event.preventDefault();
        read();
      } else if (event.key === 'Enter' && (event.target === dialog.current || list.current?.contains(event.target as Node))) {
        event.preventDefault();
        visit();
      }
    }}>
    <header><strong>Catch up</strong><span role="status">{queue.length} remaining{offline > 0 && ' · ' + offline + (offline === 1 ? ' runner unavailable' : ' runners unavailable')}</span>
      <button className="icon-button" aria-label="Close catch up" onClick={dismiss}><Icon name="close"/></button>
    </header>
    <div className="catch-filters" role="group" aria-label="Catch up filters">
      {filters.map(name => <button type="button" key={name} title={name === 'Daily brief' ? 'Today’s unread updates and all outstanding requests and unread failures' : undefined} aria-pressed={filter === name}
        onClick={() => choose(name)}>{name} <strong>{groups.get(name)!.length}</strong></button>)}
    </div>
    {current ? <div className="catch-body">
      <div ref={list} className="catch-list">
        {rows.map(row => {
          const impact = row.state === 'review' && agentHighlight(row.session.lastMessage || '');
          return <button type="button" key={row.key} aria-current={current === row} data-state={row.state}
          onFocus={() => select(row.key)} onClick={() => select(row.key)} tabIndex={current === row ? 0 : -1}>
          <AttentionIcon state={row.state} size={15}/>
          <span>{conversationName(row.session)}<small>
            {impact ? <b className="agent-highlight-label" data-agent-highlight={impact.tone}>{impact.label}</b> : row.reason} · {location(row)}
          </small></span>
          <time>{ageLabel(row.at, now)}</time>
        </button>;
        })}
      </div>
      <section aria-live="polite">
        <article key={current.key}>
          <small data-state={current.state}><AttentionIcon state={current.state} size={15}/>{attentionTitle[current.state]} · {ageLabel(current.at, now)}</small>
          <h2>{conversationName(current.session)}</h2>
          <small>{location(current)}</small>
          {highlight && <div className="catch-impact" data-agent-highlight={highlight.tone}>
            <span className="agent-highlight-label" data-agent-highlight={highlight.tone}>{highlight.label}</span>
            {highlight.summary}
          </div>}
          <p>{highlight ? current.session.lastMessage.slice(0, highlight.start).trim() : current.line || current.reason}</p>
        </article>
        <footer>{canMark && <button onClick={read}>Mark read <kbd>M</kbd></button>}
          <button onClick={visit}>Open conversation ↗</button></footer>
      </section>
    </div> : queue.length ? <p>No items in this filter. <button onClick={() => choose('All')}>Show all {queue.length}</button></p> : <p>{offline ? 'No more items on connected runners.' : 'You’re caught up.'}</p>}
    <aside>J / K to move · Enter to open · Esc to close</aside>
  </dialog>;
}
