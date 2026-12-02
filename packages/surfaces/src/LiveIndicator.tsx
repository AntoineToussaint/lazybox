import { useEffect, useMemo, useState } from 'react';
import type { JournalEvent, Session } from '@lazybox/protocol';
import { liveStatus, type LiveStatus, type LiveTone } from './live-status';
import { waitingCall } from './live-step';
import './live-status.css';
import { Icon } from './Icons';
import { useRunner } from './RunnerContext';
import { agentIcon, agentTitle } from './providers';
import { conversationProvider } from './conversation-model';

// One clock for every live row in the window, ticking only while one is shown.
// Rows read the same instant, so the same elapsed time never reads two ways
// (a card and its panel, a chip and its card).
const listeners = new Set<(now: number) => void>();
let timer: ReturnType<typeof setInterval> | undefined;
let tick = Date.now();
const current = () => timer ? tick : Date.now();
function subscribe(listener: (now: number) => void) {
  listeners.add(listener);
  if (!timer) { tick = Date.now(); timer = setInterval(() => { tick = Date.now(); for (const l of listeners) l(tick); }, 1000); }
  return () => { listeners.delete(listener); if (!listeners.size && timer) { clearInterval(timer); timer = undefined; } };
}
/** The current time, re-rendering every second while `ticking`. */
export function useNow(ticking: boolean): number {
  const [now, setNow] = useState(current);
  useEffect(() => { if (!ticking) return; const off = subscribe(setNow); setNow(tick); return off; }, [ticking]);
  return ticking ? now : Date.now();
}

/**
 * A conversation's live status, moving while the agent works. `activity`: the
 * conversation's retained tool calls, where the running call is found however
 * many newer events there are; else `events` is searched.
 */
export function useLiveStatus(session: Session | undefined, events?: readonly JournalEvent[], options?: { subagentsShown?: boolean; activity?: readonly JournalEvent[] }): LiveStatus {
  const [ticking, setTicking] = useState(false);
  const now = useNow(ticking);
  const calls = options?.activity?.length ? options.activity : events;
  const wait = useMemo(() => waitingCall(calls), [calls]);
  const status = liveStatus(session, now, events, { subagentsShown: options?.subagentsShown, wait });
  const timed = status.since !== undefined;
  useEffect(() => setTicking(timed), [timed]);
  return status;
}

/** Turns while the agent works, stands dashed while it waits on something else, pulses while it waits for the person; still otherwise and under reduced motion. */
export function LiveIndicator({ tone }: { tone: LiveTone }) {
  return <span className="live-indicator" data-tone={tone} aria-hidden="true"/>;
}

/**
 * A row's leading mark: the unread dot when the person has something to see,
 * otherwise the live indicator (a turning ring while the agent works).
 */
export function SessionMark({ session, unread, title }: { session: Session; unread?: '' | 'failed' | 'review'; title?: string }) {
  const status = useLiveStatus(session);
  if (unread) return <span className={`session-dot unread unread-${unread}`} title={title}/>;
  return <span className="session-mark" title={title || status.label}><LiveIndicator tone={status.tone}/></span>;
}

/** Indicator and phrase, for rows: "◌ Running · Bash · 12s". */
export function LiveStatusLabel({ session, className = '', hideIdle = false }: { session: Session; className?: string; hideIdle?: boolean }) {
  const status = useLiveStatus(session);
  if (hideIdle && (status.tone === 'idle' || status.tone === 'saved')) return null;
  return <span className={`live-status ${className}`} data-tone={status.tone}><LiveIndicator tone={status.tone}/><span className="live-status-text">{status.text}</span></span>;
}

/** The provider mark is separate from the conversation's activity indicator. */
export function ConversationProviderIcon({ session }: { session: Session }) {
  const { info } = useRunner();
  const provider = conversationProvider(session, info?.profiles || []);
  const label = agentTitle(provider, info?.profiles, 'Unknown agent');
  return <span className="conversation-type-icon" role="img" aria-label={label} title={label}>
    <Icon name={agentIcon(provider)} size={14}/>
  </span>;
}
