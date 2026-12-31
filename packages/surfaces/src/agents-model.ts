import { isShell } from './agent-status';
import { agentHighlight } from './agent-highlight';
import type { AgentActivity, Session } from '@lazybox/protocol';
import { activityAt, attentionTitle, type Attention, type AttentionState, type Inbox } from './attention';
import { conversationName } from './conversation-model';
import { phaseLabel } from './live-status';

/**
 * The Agents list, the pure half (AgentsPanel.tsx renders it): which
 * conversations it shows, in which sections, in what order, what the filter
 * keeps, and the sub-agents nested under each. Pins and archive marks are the
 * Runner's (Session.pinned_at / archived_at), so every window and a paired
 * phone show the same ones.
 */

const millis = (value: bigint | number | undefined) => { const n = Number(value || 0); return Number.isFinite(n) && n > 0 ? n : 0; };
export const pinnedAt = (session: Session) => millis(session.pinnedAtUnixMillis);
export const archivedAt = (session: Session) => millis(session.archivedAtUnixMillis);
export const isPinned = (session: Session) => pinnedAt(session) > 0;
/** Archived and not waiting for the person: an agent blocked on an answer is never out of sight. */
export const isArchivedAway = (session: Session) => archivedAt(session) > 0 && !session.pending.length && session.status !== 'waiting_input' && session.status !== 'waiting_approval';

/** By Runner only when the window shows several (MULTI_RUNNER.md). */
export type Grouping = 'priority' | 'workspace' | 'runner' | 'recent';
export type AgentSection = { id: string; title: string; state?: AttentionState; rows: Attention[] };

/** What the filter matches: the title, the workspace, what the row says, the model. */
export function matchesFilter(row: Attention, workspace: string, filter: string): boolean {
  const words = filter.toLocaleLowerCase().split(/\s+/).filter(Boolean);
  if (!words.length) return true;
  const text = [conversationName(row.session), workspace, row.reason, row.line, attentionTitle[row.state], row.session.model, row.session.provider, ...row.session.agents.filter(agent => agent.parentId).map(agent => agent.name)].join(' ').toLocaleLowerCase();
  return words.every(word => text.includes(word));
}

/** Lessons has its own panel. Keep actionable problems visible here too. */
export function eligibleAgent(row: Attention): boolean {
  return !isArchivedAway(row.session) && (!row.session.lessonReview || row.state === 'needs-input' || row.state === 'failed');
}

/**
 * The list's sections. Pinned conversations come first, oldest pin first, so
 * a pin stays where it was put. By priority, the rest follow the Inbox's
 * order (needs input, failed, ready for review, working, done; newest first
 * within). By workspace, each workspace is a section in the order of its most
 * urgent conversation, its rows in the same urgency order.
 */
export function agentSections(inbox: Pick<Inbox, 'rows'>, grouping: Grouping, workspaceName: (row: Attention) => string, filter = '', runnerName: (row: Attention) => string = () => ''): AgentSection[] {
  const rows = inbox.rows.filter(row => eligibleAgent(row) && matchesFilter(row, workspaceName(row), filter));
  const pins = rows.filter(row => isPinned(row.session)).sort((a, b) => pinnedAt(a.session) - pinnedAt(b.session) || (a.key < b.key ? -1 : 1));
  const rest = rows.filter(row => !isPinned(row.session));
  const sections: AgentSection[] = pins.length ? [{ id: 'pinned', title: 'Pinned', rows: pins }] : [];
  if (grouping === 'recent') {
    const recent = rows.map(row => ({ ...row, at: Math.max(activityAt(row.session), row.at) })).sort((a, b) => b.at - a.at);
    return recent.length ? [{ id: 'recent', title: 'Recent activity', rows: recent }] : [];
  }
  if (grouping === 'priority') {
    const states = [...new Set(rest.map(row => row.state))];
    return [...sections, ...states.map(state => ({ id: state, title: attentionTitle[state], state, rows: rest.filter(row => row.state === state) }))];
  }
  // Two Runners may have a workspace with the same id: a section is one Runner's workspace.
  const group = grouping === 'runner' ? (row: Attention) => `r:${row.runner || ''}` : (row: Attention) => row.runner ? `w:${row.runner}:${row.session.collectionId}` : `w:${row.session.collectionId}`;
  const byGroup = new Map<string, Attention[]>();
  for (const row of rest) byGroup.set(group(row), [...(byGroup.get(group(row)) || []), row]);
  return [...sections, ...[...byGroup].map(([id, list]) => ({ id, title: grouping === 'runner' ? runnerName(list[0]) : workspaceName(list[0]), rows: list }))];
}

/**
 * An agent tree in a section: the agents an orchestrator started follow it,
 * one level in, when they are in the same section (Session.lineage); an agent
 * whose orchestrator is elsewhere keeps its place and says who started it.
 */
export function nestByLineage(rows: readonly Attention[]): { row: Attention; depth: 0 | 1 }[] {
  const identity = (row: Attention, id: string) => JSON.stringify([row.runner, id]);
  const byId = new Map(rows.map(row => [identity(row, row.session.conversationId || row.session.id), row]));
  const children = new Map<Attention, Attention[]>();
  const roots: Attention[] = [];
  for (const row of rows) {
    const link = row.session.lineage;
    const parent = link?.parentConversationId && link.role !== 'review-peer' && byId.get(identity(row, link.parentConversationId));
    if (!parent) roots.push(row);
    else {
      if (!children.has(parent)) children.set(parent, []);
      children.get(parent)!.push(row);
    }
  }
  const out: { row: Attention; depth: 0 | 1 }[] = [];
  const seen = new Set<Attention>();
  // Flatten deeper descendants visually. Even malformed cycles remain reachable.
  for (const root of [...roots, ...rows]) {
    const stack = [root];
    while (stack.length) {
      const row = stack.pop()!;
      if (seen.has(row)) continue;
      seen.add(row);
      out.push({ row, depth: row === root ? 0 : 1 });
      stack.push(...(children.get(row) || []).reverse());
    }
  }
  return out;
}

/** Where an agent came from, for its row: "started by Search lead · Ship search". */
export function lineageLabel(session: Session): string {
  const l = session.lineage;
  if (!l?.parentConversationId || l.role === 'review-peer') return '';
  return ['started by ' + (l.parentTitle || 'an orchestrator'), l.missionTitle].filter(Boolean).join(' · ');
}

/** The rows in reading order, skipping folded sections: what j/k walk. */
export function visibleRows(sections: readonly AgentSection[], folded: readonly string[]): Attention[] {
  return sections.filter(section => !folded.includes(section.id)).flatMap(section => section.id === 'recent' || section.id === 'inbox' ? section.rows : nestByLineage(section.rows).map(item => item.row));
}

export type SubagentRow = { id: string; name: string; status: string; tone: 'busy' | 'waiting' | 'saved' | 'failed' | 'idle'; detail: string; since: number };
const working = new Set(['starting', 'running', 'switching_profile']);
const waiting = new Set(['waiting_input', 'waiting_approval']);
const ended = new Set(['done', 'failed', 'interrupted', 'stopped']);
/** Keep recent outcomes reachable after the last tool finishes, without flooding the sidebar. */
export function sidebarSubagents(session: Session) {
  const rows = session.agents.filter((agent: AgentActivity) => agent.parentId && agent.id !== 'root' && !isShell(agent))
    .filter(agent => ended.has(agent.status) || (!session.closed && (working.has(agent.status) || waiting.has(agent.status))))
    .map((agent): SubagentRow => {
      const done = ended.has(agent.status);
      const tone = waiting.has(agent.status) ? 'waiting' : !done ? 'busy' : agent.status === 'done' ? 'saved' : agent.status === 'failed' ? 'failed' : 'idle';
      const fallback = done ? (tone === 'saved' ? 'Done' : tone === 'failed' ? 'Failed' : 'Stopped')
        : phaseLabel(agent.phase, agent.tool);
      const summary = agent.activitySummary?.replace(/[*_`]/g, '').replace(/\s+/g, ' ').trim();
      const detail = tone === 'waiting' ? 'Waiting for input or approval'
        : !done && agent.phase === 'tool' && summary && summary !== fallback ? `${fallback} · ${summary}` : summary || fallback;
      const since = done ? millis(agent.turnEndedAtUnixMillis) : millis(agent.phaseSinceUnixMillis) || millis(agent.turnStartedAtUnixMillis);
      return { id: agent.id, name: agent.name || 'Sub-agent', status: agent.status, tone,
        detail, since: since || millis(agent.updatedAtUnixMillis) };
    })
    .sort((a, b) => b.since - a.since || a.id.localeCompare(b.id));
  const active = rows.filter(row => !ended.has(row.status));
  const finished = rows.filter(row => ended.has(row.status));
  const recent = finished.slice(0, 5);
  const total = rows.length;
  const noun = total === 1 ? 'sub-agent' : 'sub-agents';
  const state = active.every(row => row.tone === 'busy') ? ' working' : active.every(row => row.tone === 'waiting') ? ' waiting' : '';
  const label = active.length === total ? `${total} ${noun}${state}`
    : active.length ? `${total} ${noun} · ${active.length} active` : `${total} ${noun} finished`;
  return { total, active: active.length, rows: [...active, ...recent], label,
    limitNote: recent.length < finished.length ? `Showing ${recent.length} of ${finished.length} finished` : '' };
}

/** One line for a row's meta: "Alpha feature · Question · Which version?". */
export function metaLine(row: Attention, workspace: string, withWorkspace: boolean): string {
  const what = row.state === 'needs-input' || row.state === 'failed' ? [row.reason, row.line].filter(Boolean).join(' · ') : row.reason;
  return [withWorkspace ? workspace : '', what].filter(Boolean).join(' · ');
}

/** Lineage lines Lazybox records in a conversation; the retired legacy-mission kinds stay so older transcripts still read as lineage. */
export const LINEAGE_EVENTS = new Set(['agent_spawned', 'agent_message', 'agent_stopped', 'orchestration_granted', 'orchestration_revoked', 'plan_proposed', 'plan_decided', 'budget_exhausted', 'budget_raised', 'overlap_detected', 'wip_held', 'conversation_started', 'conversation_declined', 'continued_elsewhere', 'continuation_failed', 'continuation_brief_failed']);
export const lineageIcon: Record<string, string> = { agent_spawned: 'subagent', agent_message: 'send', agent_stopped: 'stop', orchestration_granted: 'shield', orchestration_revoked: 'lock', plan_proposed: 'checklist', plan_decided: 'check', budget_exhausted: 'alert', budget_raised: 'card', overlap_detected: 'alert', wip_held: 'pending', conversation_started: 'chat', conversation_declined: 'close', continued_elsewhere: 'history', continuation_failed: 'alert', continuation_brief_failed: 'alert' };

// Preserve merged inbox recency within each tier. A pin changes where a
// conversation lives in the sidebar, never the urgency of its next turn.
export function catchUpRows<T extends Attention>(rows: readonly T[]): T[] {
  const waiting: T[] = [], failures: T[] = [], impact: T[] = [], reviews: T[] = [];
  for (const row of rows) {
    if (!eligibleAgent(row)) continue;
    if (row.state === 'needs-input') waiting.push(row);
    else if (row.unread && row.state === 'failed') failures.push(row);
    else if (row.unread && row.state === 'review') {
      (agentHighlight(row.session.lastMessage || '') ? impact : reviews).push(row);
    }
  }
  return [...waiting.sort((a, b) => a.at - b.at), ...failures, ...impact, ...reviews];
}

// Use local midnight, including on days with a clock change. Never age out
// unresolved decisions or unread failures from the catch-up queue.
export function dailyBrief<T extends Attention>(queue: readonly T[], now: number): T[] {
  const midnight = new Date(now).setHours(0, 0, 0, 0);
  return queue.filter(row => row.state === 'needs-input' || row.state === 'failed' || row.at >= midnight);
}
