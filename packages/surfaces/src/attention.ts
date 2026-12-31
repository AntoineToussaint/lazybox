import { conversationName } from './conversation-model';
import type { AgentEvent, ItemLink, Session } from '@lazybox/protocol';
import { repositoryRequestSummary } from './repository-request-model';
import { browserRequestSummary } from './browser-model';
import { startRequestOf, startRequestSummary } from './conversation-request-model';
import { profileProposalSummary } from './profile-proposal-model';
import { questionsOf } from './request-model';
import { providerData } from '@lazybox/client-core';
import { accountLabel, awaitingFirstMessage, sessionWork, workLabel } from './agent-status';
import { backAt, isLimitState } from './subscription-model';

/**
 * What a conversation asks of the person, in the order it matters:
 * - needs-input: an approval or a question is waiting; the agent is blocked.
 * - failed: a fault, a provider failure, a failed delivery, or a turn a Runner
 *   restart interrupted.
 * - review: a turn ended since the person last looked at the conversation.
 * - working: the agent is on a turn.
 * - idle: nothing new — done and seen, ready, or ended.
 */
export type AttentionState = 'needs-input' | 'failed' | 'review' | 'working' | 'waiting' | 'unknown' | 'idle';
export const attentionOrder: readonly AttentionState[] = ['needs-input', 'failed', 'review', 'working', 'waiting', 'unknown', 'idle'];
export const attentionTitle: Record<AttentionState, string> = { 'needs-input': 'Needs input', failed: 'Failed', review: 'Ready for review', working: 'Working', waiting: 'Waiting', unknown: 'Status unknown', idle: 'Done' };

export type Attention = {
  /** Last matching completion observed for this conversation, including across evidence waits. */
  completed?: string;
  /** Stable across executions of one conversation (a resume keeps it). */
  key: string;
  state: AttentionState;
  /** Newest activity, in Unix milliseconds: what "age" and ordering use. */
  at: number;
  /** When the main agent's last turn ended; 0 when no turn ended yet. */
  turnEndedAt: number;
  /** Not yet seen: needs input, failed since last look, or a turn ended since last look. */
  unread: boolean;
  /** One short phrase for the state ("Approval: npm test", "Delivery failed"). */
  reason: string;
  /** The agent's last line, or the pending question, or the failure. */
  line: string;
  /** Pending request IDs, to tell a new request from one already announced. */
  requests: string[];
  session: Session;
  /** The window's Runner this conversation is on, when the window shows several (RunnerDirectory.tsx). */
  runner?: string;
};

/**
 * What kind of agent a conversation is comes from the Runner (AgentType,
 * agent/agent_types.go). A Runner from before types says nothing: then an
 * Ask Lazybox side panel is neither listed nor in the inbox, a companion or
 * a reviewer is in the inbox but not listed, and anything else is both.
 */
const legacyAssistants = new Set(['help', 'planning', 'summary']);
const legacyUnlisted = new Set([...legacyAssistants, 'artifact', 'reviewer']);
/** The author above this review in the workspace sidebar. Mission agents have their own lineage. */
export function reviewParent(session: Session): string | undefined {
  const lineage = session.lineage;
  return lineage?.role === 'reviewer' && !lineage.missionId ? lineage.parentConversationId : undefined;
}
/** A conversation of its own in the sidebar, tabs and workspace lists. */
export function isListed(session: Session): boolean {
  if (session.lessonReview) return false;
  return session.agentType ? session.agentType.listed : !legacyUnlisted.has(session.purpose);
}
/** Its questions, approvals and failures reach the inbox and notifications: every agent that can act, listed or not. */
export function reachesInbox(session: Session): boolean {
  return session.agentType ? session.agentType.reachesInbox : !legacyAssistants.has(session.purpose);
}
export function conversationKey(session: Session): string {
  return session.conversationId || session.id;
}
function millis(value: bigint | number | undefined): number {
  const n = Number(value || 0);
  return Number.isFinite(n) && n > 0 ? n : 0;
}
export function activityAt(session: Session): number {
  return Math.max(millis(session.createdAtUnixMillis), ...session.agents.map(agent => millis(agent.updatedAtUnixMillis)));
}
/** Runners before turn_ended_at report only UpdatedAt; a finished turn falls back to it. */
export function turnEndedAt(session: Session): number {
  const root = session.agents.find(agent => agent.id === 'root') || session.agents.find(agent => !agent.parentId);
  if (!root) return 0;
  const ended = millis(root.turnEndedAtUnixMillis);
  if (ended) return ended;
  return root.lastTurnStatus || ['done', 'interrupted', 'failed'].includes(root.status) ? millis(root.updatedAtUnixMillis) : 0;
}

/** The last non-empty line of a message, without Markdown decoration, bounded for a row. */
export function lastLine(text: string, limit = 160): string {
  const lines = text.split('\n').map(line => line.replace(/^\s*(?:[#>*+-]+|\d+\.)\s+/, '').replace(/[*_`]+/g, '').replace(/\s+/g, ' ').trim()).filter(line => line && !/^`{3}|^[-=|: ]+$/.test(line));
  const line = lines.at(-1) || '';
  return line.length > limit ? line.slice(0, limit - 1).trimEnd() + '…' : line;
}

export function requestSummary(request: AgentEvent): string {
  if (request.type === 'terminal_handoff') return 'Review the interactive command in the conversation.';
  if (request.type === 'repository_request') return lastLine(repositoryRequestSummary(request));
  if (request.type === 'browser_request') return lastLine(browserRequestSummary(request));
  if (request.type === 'conversation_request') return lastLine(startRequestSummary(request));
  if (request.type === 'profile_proposal') return lastLine(profileProposalSummary(request));
  const data = providerData(request.providerDataJson);
  if (request.type === 'question') {
    const questions: any[] = data.questions || data.input?.questions || [];
    const question = questions.find(q => typeof q?.question === 'string')?.question;
    return lastLine(question || request.text || 'The agent asked a question');
  }
  const input = data.input || data.arguments || data;
  const command = typeof input?.command === 'string' ? input.command : Array.isArray(input?.command) ? input.command.join(' ') : Array.isArray(input?.argv) ? input.argv.join(' ') : '';
  if (command) return lastLine(`Run ${command}`);
  return lastLine(request.text ? `Allow ${request.text}` : 'Approval required');
}

const faults: Record<string, string> = {
  delivery_failed: 'A message could not be delivered to the agent',
  delivery_rejected: 'The agent refused a message',
  provider_failure: 'The provider reported a failure',
  provider_error: 'The provider reported an error',
  'provider delivery failed; reconcile before continuing': 'A message could not be delivered to the agent',
};
export function faultSummary(session: Session): string {
  const account = session.account?.state || '';
  if (['auth_required', 'exhausted', 'throttled', 'billing_error', 'context_full', 'budget_exceeded'].includes(account)) {
    const back = isLimitState(account) && !session.closed ? backAt(session.account?.resetAt) : '';
    return accountLabel(account) + (back ? ` · ${back}` : '');
  }
  if (session.fault) return faults[session.fault] || lastLine(session.fault.replaceAll('_', ' '));
  return 'The agent reported a failure';
}

/** A Runner restart that could not re-attach leaves the agents it stopped as interrupted. */
function interruptedByRestart(session: Session): boolean {
  return session.historical && session.agents.some(agent => agent.status === 'interrupted');
}

/** Pure: the attention a conversation needs, given when it was last seen (Unix ms). */
export function deriveAttention(session: Session, seenAt = 0): Attention {
  const at = activityAt(session), ended = turnEndedAt(session);
  const requests = session.closed ? [] : session.pending.map(request => request.requestId);
  const base = { key: conversationKey(session), at, turnEndedAt: ended, requests, session };
  const message = lastLine(session.lastMessage || '');
  if (!session.closed && (session.pending.length || session.status === 'waiting_input' || session.status === 'waiting_approval')) {
    const first = session.pending[0];
    const question = first ? first.type === 'question' : session.status === 'waiting_input';
    const kind = first?.type === 'repository_request' ? 'Repository request' : first?.type === 'browser_request' ? 'Browser' : first?.type === 'conversation_request' ? (startRequestOf(first).peer ? 'Peer follow-up' : 'New conversation') : first?.type === 'profile_proposal' ? 'Profile suggestion' : question ? 'Question' : 'Approval';
    return { ...base, state: 'needs-input', unread: true, reason: kind + (session.pending.length > 1 ? ` · ${session.pending.length} waiting` : ''), line: first ? requestSummary(first) : message };
  }
  const fault = session.fault && session.fault !== 'native_exit_unconfirmed';
  if (fault || session.status === 'failed' || interruptedByRestart(session)) {
    const restart = !fault && session.status !== 'failed';
    return { ...base, state: 'failed', unread: at > seenAt, reason: restart ? 'Interrupted' : isLimitState(session.fault) && !session.closed ? 'Limit reached' : 'Failed', line: restart ? 'The Runner stopped during this turn and could not re-attach' : faultSummary(session) };
  }
  const work = sessionWork(session);
  if (work === 'working') return { ...base, state: 'working', unread: false, reason: session.status === 'switching_profile' ? 'Switching subscription' : 'Working', line: message };
  if (work === 'waiting' || work === 'queued' || work === 'unknown') {
    return { ...base, state: work === 'unknown' ? 'unknown' : 'waiting', unread:false, reason:workLabel(session), line:session.followThrough?.nextAction || message };
  }
  const follow = session.followThrough;
  if (!session.closed && follow?.workspacePaused && follow.enabled) {
    return { ...base, state:'review', unread:false, reason:'Workspace supervision paused', line:follow.nextAction || message };
  }
  if (!session.closed && follow?.state && follow.state !== 'done') {
    return { ...base, state:'review', unread:ended > seenAt, reason:follow.reason, line:follow.nextAction || message };
  }
  const progress = session.checklistProgress;
  if (!session.closed && progress?.open && ended > 0 && !session.agents.some(a => !a.parentId && a.lastTurnStatus === 'interrupted')) {
    const reason = progress.open + ' open' + (progress.manual ? ' · ' + progress.manual + ' for you' : '');
    return { ...base, state: 'review', unread: ended > seenAt, reason, line: message };
  }
  if (ended > seenAt && ended > 0) {
    const interrupted = session.agents.find(agent => agent.id === 'root')?.lastTurnStatus === 'interrupted';
    return { ...base, state: 'review', unread: true, reason: interrupted ? 'Turn interrupted' : 'Turn ended', line: message };
  }
  return { ...base, state: 'idle', unread: false, reason: session.closed ? 'Ended' : session.status === 'unknown' ? 'Status unknown' : awaitingFirstMessage(session) ? 'Ready' : 'Done', line: message };
}

/**
 * What the person has seen: a mark per conversation, and `since`, before
 * which everything counts as seen — so the first run, or a conversation whose
 * mark was pruned, does not flood the inbox with old turns.
 */
export type Seen = { since: number; marks: Readonly<Record<string, number>>; batches?: Readonly<Record<string, string>> };
export function seenAt(seen: Seen, key: string): number {
  return Math.max(seen.since, seen.marks[key] || 0);
}
const seenLimit = 2000;
/** Pure: record that a conversation was seen up to `at`; never moves a mark back. */
export function markSeen(seen: Seen, key: string, at: number): Seen {
  if (!key || !(at > seenAt(seen, key))) return seen;
  const marks = { ...seen.marks, [key]: at };
  const keys = Object.keys(marks);
  if (keys.length <= seenLimit) return { since: seen.since, marks };
  // Forget the oldest marks; `since` rises to cover what they recorded.
  keys.sort((a, b) => marks[b] - marks[a]);
  let since = seen.since;
  for (const dropped of keys.slice(seenLimit)) { since = Math.max(since, marks[dropped]); delete marks[dropped]; }
  return { since, marks };
}
/** A bulk mark is reversible only until another window reads that turn.
 * Store ownership alongside the timestamp, which cannot distinguish two reads. */
export function applyReads(before: Seen, entries: { key: string; at: number }[], batch?: string) {
  let next = before;
  const batches = { ...before.batches };
  let cleared = false;
  for (const { key, at } of entries) {
    const updated = markSeen(next, key, at);
    if (updated !== next && batch) batches[key] = batch;
    else if (!batch && at >= seenAt(next, key) && Object.hasOwn(batches, key)) {
      delete batches[key];
      cleared = true;
    }
    next = updated;
  }
  for (const key of Object.keys(batches)) if (!Object.hasOwn(next.marks, key)) delete batches[key];
  const seen = next !== before || cleared ? { ...next, batches } : before;
  function undo(latest: Seen): Seen {
    if (!batch) return latest;
    const marks = { ...latest.marks }, owners = { ...latest.batches };
    for (const { key, at } of entries) {
      if (owners[key] !== batch || marks[key] !== at) continue;
      delete owners[key];
      if (before.marks[key] === undefined) delete marks[key];
      else marks[key] = before.marks[key];
    }
    return { ...latest, marks, batches: owners };
  }
  return { seen, undo };
}

export function parseSeen(text: string | null, now: number): Seen {
  try {
    const value = text && text.length < 1 << 20 ? JSON.parse(text) : null;
    if (value && Number.isFinite(value.since) && value.marks && typeof value.marks === 'object' && !Array.isArray(value.marks)) {
      const marks = Object.fromEntries(Object.entries(value.marks).filter((entry): entry is [string, number] => typeof entry[1] === 'number' && Number.isFinite(entry[1])));
      const seen: Seen = { since: value.since, marks };
      if (value.batches && typeof value.batches === 'object') {
        seen.batches = Object.fromEntries(Object.entries(value.batches).filter((entry): entry is [string, string] => Object.hasOwn(marks, entry[0]) && typeof entry[1] === 'string'));
      }
      return seen;
    }
  } catch { /* A corrupt record starts over from now, never from zero. */ }
  return { since: now, marks: {} };
}

export type Inbox = { rows: Attention[]; groups: { state: AttentionState; rows: Attention[] }[]; counts: Record<AttentionState, number>; unread: number };
/** Pure: one row per conversation, grouped by state, newest first within a group. */
export function buildInbox(sessions: readonly Session[], seen: Seen): Inbox {
  const byKey = new Map<string, Attention>();
  for (const session of sessions) {
    if (!reachesInbox(session)) continue;
    const row = deriveAttention(session, seenAt(seen, conversationKey(session)));
    const previous = byKey.get(row.key);
    if (!previous || row.at > previous.at) byKey.set(row.key, row);
  }
  const rows = [...byKey.values()].sort((a, b) => attentionOrder.indexOf(a.state) - attentionOrder.indexOf(b.state) || b.at - a.at || (a.key < b.key ? -1 : 1));
  const counts = Object.fromEntries(attentionOrder.map(state => [state, 0])) as Record<AttentionState, number>;
  for (const row of rows) counts[row.state]++;
  return { rows, groups: attentionOrder.map(state => ({ state, rows: rows.filter(row => row.state === state) })).filter(group => group.rows.length), counts, unread: rows.filter(row => row.unread).length };
}

/** The timestamp that marks everything a conversation has shown so far as seen. */
export function seenMark(row: Pick<Attention, 'at' | 'turnEndedAt'>): number {
  return Math.max(row.at, row.turnEndedAt);
}

/** Notifications (a system notification, or a toast in a focused window) per kind; sounds apart from them. */
export type NotificationPreferences = { needsInput: boolean; failed: boolean; review: boolean; reminders: boolean; badge: boolean; soundNeedsYou: boolean; soundDone: boolean };
export const defaultNotificationPreferences: NotificationPreferences = { needsInput: true, failed: true, review: false, reminders: true, badge: true, soundNeedsYou: true, soundDone: false };
export type AttentionSpeech = { id: string; text: string; at: number; requestId?: string };
export type AttentionNotice = { speaker?: { id: string; name: string }; speech?: AttentionSpeech; key: string; kind: 'needs-input' | 'failed' | 'review'; title: string; body: string; collectionId: string; sessionId: string; runner?: string };

/**
 * Pure: what deserves a notification between two observations of one
 * conversation. Only a change this window watched happen counts — the first
 * observation never notifies — and only one with new agent activity behind it,
 * so a Runner restart that re-labels state without the agent doing anything
 * never notifies. A conversation the person is looking at never notifies.
 */
export function noticeFor(previous: Attention | undefined, next: Attention, preferences: NotificationPreferences, viewing: boolean, workspace = ''): AttentionNotice | undefined {
  if (!previous || viewing) return undefined;
  const title = conversationName(next.session, 'Untitled conversation');
  const where = workspace ? `${workspace} · ` : '';
  const target = { key: next.key, collectionId: next.session.collectionId, sessionId: next.session.id };
  if (next.state === 'needs-input') {
    const fresh = next.requests.filter(id => !previous.requests.includes(id));
    if (!preferences.needsInput || (previous.state === 'needs-input' && !fresh.length) || (!fresh.length && next.at <= previous.at)) return undefined;
    const request = next.session.pending.find(item => fresh.includes(item.requestId)) || next.session.pending[0];
    const question = request?.type === 'question' ? questionsOf(providerData(request.providerDataJson))[0] : undefined;
    const label = request?.type === 'question' || (!request && next.session.status === 'waiting_input') ? 'Question' : 'Approval needed';
    const detail = question?.text || (request ? requestSummary(request) : 'The agent is waiting for you');
    const choices = question?.options.map(option => option.label) || [];
    const options = choices.length && choices.length <= 2 && choices.every(choice => choice.length <= 32) ? ` Choices: ${choices.join(' or ')}.` : '';
    const context = [workspace, title].filter(Boolean).join('. ');
    const speech = { id: JSON.stringify([next.runner, next.key, 'request', request?.requestId || next.at]), at: next.at, requestId: request?.requestId, text: `${context}. ${label === 'Question' ? '' : 'Approval needed. '}${detail}${options}` };
    return { ...target, speech, kind: 'needs-input', title: `${label} · ${title}`, body: where + (request ? requestSummary(request) : (next.line || 'The agent is waiting for you')) };
  }
  if (next.state === 'failed') {
    if (!preferences.failed || previous.state === 'failed') return undefined;
    // An interruption needs a turn the restart actually stopped; a fault needs new activity.
    if (next.reason === 'Interrupted' ? previous.state !== 'working' : next.at <= previous.at) return undefined;
    const speech = { id: JSON.stringify([next.runner, next.key, 'failed', next.at]), at: next.at, text: [workspace, title, next.reason, next.line].filter(Boolean).join('. ') };
    return { ...target, speech, kind: 'failed', title: `${next.reason} · ${title}`, body: where + next.line };
  }
  if (next.state === 'waiting' || next.state === 'unknown') return undefined;
  const follow = next.session.followThrough;
  const stopped = follow?.state === 'paused' && follow.reason === 'Stopped by you';
  if (follow?.state && !stopped) {
    // A turn ending during a wait is not checklist completion. The Runner
    // can finish a checklist later without advancing the turn timestamp.
    if (next.session.closed || next.state === 'working') return undefined;
    const prior = previous.session.followThrough;
    if (follow.state === 'paused' && preferences.needsInput) {
      if (prior?.state === 'paused' && prior.reason === follow.reason) return undefined;
      return { ...target, kind: 'needs-input', title: `Continuation paused · ${title}`, body: where + [follow.reason, follow.nextAction].filter(Boolean).join(' · ') };
    }
    const completion = completionKey(next);
    if (!preferences.review || !completion || completion === (previous.completed ?? completionKey(previous))) return undefined;
    return { ...target, kind: 'review', title: `Checklist complete · ${title}`, body: where + 'Ordinary steps are self-reported. Open to review the evidence.' };
  }
  if (next.state === 'review') {
    if (!preferences.review || next.session.closed || next.turnEndedAt <= previous.turnEndedAt) return undefined;
    return { ...target, kind: 'review', title: `Ready for review · ${title}`, body: where + (next.line || 'The agent finished its turn') };
  }
  return undefined;
}

/** "now", "4m", "3h", "2d" — the age column. */
export function ageLabel(at: number, now: number): string {
  if (!at) return '';
  const seconds = Math.max(0, Math.round((now - at) / 1000));
  if (seconds < 45) return 'now';
  const minutes = Math.round(seconds / 60);
  if (minutes < 60) return `${minutes}m`;
  const hours = Math.round(minutes / 60);
  if (hours < 24) return `${hours}h`;
  const days = Math.round(hours / 24);
  return days < 30 ? `${days}d` : `${Math.round(days / 30)}mo`;
}

function completionKey(row: Attention) {
  const { followThrough: follow, checklistProgress: progress } = row.session;
  if (!row.session.closed && row.state !== 'working' && row.state !== 'waiting' && row.state !== 'unknown' && row.state !== 'needs-input' && row.state !== 'failed' &&
      follow?.state === 'done' && progress?.artifactId && progress.version &&
      progress.artifactId === follow.artifactId && progress.version === follow.version) {
    return JSON.stringify([progress.artifactId, progress.version]);
  }
}

/** A temporary wait for evidence must not rearm the same completion. */
export function observeAttention(row: Attention, previous?: Attention): Attention {
  // Preserve the alert watermark while work continues beyond a turn.
  if (previous && ['working', 'waiting', 'unknown'].includes(row.state)) row = { ...row, turnEndedAt: previous.turnEndedAt };
  const completed = completionKey(row) ?? previous?.completed;
  return completed ? { ...row, completed } : row;
}

// The result belongs to a specific grant, independent of transcript activity.
// Persist consumption so reconnecting or reopening the app cannot replay it.
export function pullTriggerNotices(runner: string, links: readonly ItemLink[], seen: Set<string>, claim: (key: string) => boolean): AttentionNotice[] {
  const notices: AttentionNotice[] = [];
  for (const link of links) for (const trigger of link.triggers || []) {
    if (trigger.active || trigger.status === 'Sending' || trigger.status === 'Cancelled' || link.collectionDeleted) continue;
    const key = 'lazybox:pr-trigger:' + runner + ':' + trigger.id;
    if (seen.has(key)) continue;
    seen.add(key);
    try { if (!claim(key)) continue; }
    catch { /* Session-only deduplication when storage is unavailable. */ }
    notices.push({ key, title: link.item?.ref?.key || 'Pull request', body: trigger.status + ' · ' + trigger.headSha.slice(0, 8),
      kind: /failed|Stopped|unconfirmed/.test(trigger.status) ? 'failed' : 'review',
      collectionId: link.collectionId, sessionId: trigger.sessionId });
  }
  return notices;
}
