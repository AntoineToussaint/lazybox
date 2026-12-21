import type { Collection, CommandStatus, PlannedAttempt, PlannedMission, Session, TelemetryReport } from '@lazybox/protocol';
import { buildInbox, activityAt, type Seen, type AttentionState } from './attention';
import { isWorkspaceRun } from './command-runs';
import { conversationName } from './conversation-model';

/**
 * What the extension bridge hands an extension (lazybox.d.ts): plain JSON,
 * projected from the Runner's answers to the extension's own credential.
 * Only what each grant names leaves the app: titles and status, never a
 * conversation's messages, a command's output, a path or an account.
 */
const millis = (value: bigint | number | undefined) => { const n = Number(value || 0); return Number.isFinite(n) && n > 0 ? n : 0; };
const workspaceName = (collections: readonly Collection[], id: string) => collections.find(c => c.id === id)?.name || '';

export function projectWorkspaces(collections: readonly Collection[]) {
  return { workspaces: collections.filter(c => c.state !== 'deleted' && c.state !== 'archived').map(c => ({ id: c.id, name: c.name, repositories: c.members.map(m => m.spec?.name || '').filter(Boolean) })) };
}

export function projectConversations(sessions: readonly Session[], collections: readonly Collection[], workspaceId?: string, planOnly = false) {
  const seen = new Set<string>();
  const conversations = [];
  for (const s of [...sessions].sort((a, b) => activityAt(b) - activityAt(a))) {
    const key = s.conversationId || s.id;
    if (seen.has(key) || (workspaceId && s.collectionId !== workspaceId) || ['help', 'planning', 'summary'].includes(s.purpose)) continue;
    seen.add(key);
    if (planOnly && s.workflow !== 'plan') continue;
    conversations.push({
      sessionId: s.id, conversationId: key, title: conversationName(s, 'Conversation'),
      workspaceId: s.collectionId, workspaceName: workspaceName(collections, s.collectionId),
      provider: s.provider, model: s.model, status: s.status, busy: s.busy, closed: s.closed,
      createdAt: millis(s.createdAtUnixMillis), updatedAt: activityAt(s),
    });
  }
  return { conversations };
}

/** Local comparison only. Never forward the window's session data to a panel. */
export function attentionRevision(sessions: readonly Session[], seen: Seen) {
  const { rows } = buildInbox(sessions, seen);
  rows.sort((a, b) => a.session.id.localeCompare(b.session.id));
  return JSON.stringify(rows.map(row => [row.session.id, row.session.title, row.state, row.reason, row.requests, row.unread]));
}

export function projectAttention(sessions: readonly Session[], collections: readonly Collection[], seen: Seen) {
  const inbox = buildInbox(sessions, seen);
  return {
    items: inbox.rows.map(row => ({
      sessionId: row.session.id, conversationId: row.key, title: conversationName(row.session, 'Conversation'),
      workspaceId: row.session.collectionId, workspaceName: workspaceName(collections, row.session.collectionId),
      state: row.state, reason: row.reason, line: row.line, at: row.at, unread: row.unread,
    })),
    counts: inbox.counts as Record<AttentionState, number>,
  };
}

export function projectCommands(commands: readonly CommandStatus[]) {
  return {
    commands: commands.map(c => ({
      id: c.id, title: c.title, ...(isWorkspaceRun(c) ? { workspace: true } : {}),
      ...(!c.done && c.queued ? { queued: true } : {}),
      ...(c.report?.piped ? { piped: true } : {}),
      state: !c.done ? 'running' : c.signal ? 'stopped' : c.exitCode === 0 ? 'succeeded' : 'failed',
      ...(c.exitCode !== undefined ? { exitCode: c.exitCode } : {}),
      startedAt: millis(c.startedAtUnixMillis),
    })),
  };
}

// An attempt still holds its task while it starts, runs or waits for acceptance.
const liveAttempt = new Set(['preparing', 'starting', 'running', 'reported']);

type PlanTask = { id: string; title: string; dependsOn: string[] };

/** The tasks of the plan the mission runs (approved) or waits on (proposed); undefined when unreadable. */
function planTasks(mission: PlannedMission): PlanTask[] | undefined {
  const pin = mission.approvedPlan || mission.proposedPlan;
  if (!pin) return [];
  try {
    const plan = JSON.parse(pin.content) as { tasks?: unknown };
    if (!Array.isArray(plan.tasks)) return undefined;
    return plan.tasks.filter((t): t is { id: string; title?: unknown; dependsOn?: unknown } => typeof t?.id === 'string')
      .map(t => ({ id: t.id, title: String(t.title || t.id), dependsOn: Array.isArray(t.dependsOn) ? t.dependsOn.map(String) : [] }));
  } catch { return undefined; }
}

/**
 * A planned task's state in the words extensions read (the board columns of
 * the legacy missions): an attempt that reported waits for the person
 * (needs_you), a stale or stopped one failed, and a task without one is ready
 * or blocked on the tasks it depends on.
 */
function taskStatus(mission: PlannedMission, attempt: PlannedAttempt | undefined, blocked: boolean) {
  const status = attempt?.status || '';
  if (status === 'done' || status === 'accepted') return 'done';
  if (mission.status === 'cancelled') return 'canceled';
  if (status === 'reported') return 'needs_you';
  if (liveAttempt.has(status)) return 'working';
  if (status === 'stale' || status === 'stopped' || status === 'failed') return 'failed';
  if (status) return status;
  return blocked ? 'blocked' : 'ready';
}

/**
 * `lazybox.missions.list()` (grant read:missions): the planned missions, in
 * the shape extensions read before legacy missions were retired (MISSIONS.md).
 * Repairs are tasks; a task's owner is its latest attempt's conversation.
 */
export function projectPlannedMissions(missions: readonly PlannedMission[], conversationTitle: (sessionId: string) => string = () => '') {
  return { missions: missions.map(m => {
    const plan = planTasks(m);
    const tasks: PlanTask[] = [...(plan || []), ...m.repairs.map(r => ({ id: r.id, title: 'Repair ' + r.criterion, dependsOn: r.dependsOn }))];
    const latest = new Map(tasks.map(t => [t.id, m.attempts.filter(a => a.taskId === t.id).at(-1)]));
    const status = new Map<string, string>();
    const statusOf = (t: PlanTask): string => {
      if (!status.has(t.id)) {
        status.set(t.id, 'blocked'); // a cycle reads as blocked
        status.set(t.id, taskStatus(m, latest.get(t.id), t.dependsOn.some(id => { const d = tasks.find(v => v.id === id); return !d || statusOf(d) !== 'done'; })));
      }
      return status.get(t.id)!;
    };
    return {
      id: m.id, title: m.title, canceled: m.status === 'cancelled', accepted: m.status === 'accepted',
      unreadable: plan === undefined,
      awaitingReview: tasks.filter(t => latest.get(t.id)?.status === 'reported').length,
      tasks: tasks.map(t => {
        const attempt = latest.get(t.id);
        return { id: t.id, title: t.title, status: statusOf(t), reason: '', blockedBy: t.dependsOn,
          ...(attempt ? { owner: { title: attempt.sessionId ? conversationTitle(attempt.sessionId) : '', role: '', ended: !liveAttempt.has(attempt.status), sessionId: attempt.sessionId, canOpen: !!attempt.sessionId } } : {}) };
      }),
    };
  }) };
}

const tokenCounts = (t: TelemetryReport['groups'][number]['tokens']) => ({
  inputTokens: Number(t?.input || 0n), outputTokens: Number(t?.output || 0n),
  cacheReadTokens: Number(t?.cacheRead || 0n), cacheWriteTokens: Number(t?.cacheWrite5m || 0n) + Number(t?.cacheWrite1h || 0n),
});

/**
 * Usage across workspaces, one group per workspace, conversation and model;
 * with `series`, also hour by hour (`at`: the hour's start), oldest first.
 */
export function projectUsage(reports: readonly { workspaceId: string; report: TelemetryReport }[], collections: readonly Collection[], options: { series?: boolean } = {}) {
  const groups = [], series = [];
  let totalUsd = 0, unpriced = 0;
  for (const { workspaceId, report } of reports) {
    const name = workspaceName(collections, workspaceId);
    for (const g of report.groups) {
      const usd = g.nanos === undefined ? null : Number(g.nanos) / 1e9;
      if (usd !== null) totalUsd += usd;
      unpriced += Number(g.unpriced || 0n);
      groups.push({
        workspaceId, workspaceName: name, conversationId: g.scope?.conversation || '',
        model: g.model, provider: g.scope?.provider || '',
        ...tokenCounts(g.tokens),
        usd, unpriced: Number(g.unpriced || 0n), records: Number(g.records || 0n),
      });
    }
    if (options.series) for (const b of report.series) {
      series.push({
        at: Number(b.hourUnixMillis), workspaceId, workspaceName: name, conversationId: b.conversation,
        model: b.model, provider: b.provider,
        ...tokenCounts(b.tokens),
        usd: b.nanos === undefined ? null : Number(b.nanos) / 1e9, records: Number(b.records || 0n), unpriced: Number(b.unpriced || 0n),
      });
    }
  }
  const usage = { totalUsd: Math.round(totalUsd * 1e6) / 1e6, unpriced, groups };
  return options.series ? { ...usage, series: series.sort((a, b) => a.at - b.at) } : usage;
}
