import { create } from '@bufbuild/protobuf';
import { SessionWorkSchema } from '@lazybox/protocol';
import type { Session } from '@lazybox/protocol';
import { managedWait, waitLabel, waitSubject, waitsOnly } from './waits';
import { limitStatus } from './subscription-model';
export function statusLabel(status: string): string {
  return ({ starting: 'Starting', ready: 'Ready', running: 'Running', waiting_input: 'Waiting for your answer', waiting_approval: 'Waiting for approval', done: 'Turn done', interrupted: 'Interrupted', failed: 'Needs attention', stopped: 'Session ended', unknown: 'Status unknown', switching_profile: 'Switching subscription' } as Record<string, string>)[status] || 'Status unknown';
}
const millis = (value: bigint | number | undefined) => { const n = Number(value || 0); return Number.isFinite(n) && n > 0 ? n : 0; };
export const COMMAND_TASKS: ReadonlySet<string> = new Set(['local_bash', 'command', 'shell', 'bash']);
export function isShell(agent: Session['agents'][number]) {
  return COMMAND_TASKS.has(agent.kind);
}
export function runningChild(agent: Session['agents'][number]): boolean {
  return agent.id !== 'root' && (agent.status === 'running' || agent.status === 'starting');
}

const counted = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;
/**
 * What a conversation still runs once its agent's turn is over, in words that
 * say whether anything is being done: "2 sub-agents working" (work),
 * "1 background command running" (a build, a test run: the agent is told when
 * it ends), "Waiting on CI" (a command that only waits). `working` is true
 * only for sub-agents: a background command never means the agent works.
 */
export function backgroundWork(session: Session, { subagentsShown = false }: { subagentsShown?: boolean } = {}): { children: number; commands: number; waits: number; working: boolean; label: string } {
  const running = session.agents.filter(runningChild);
  // A background shell command (Claude's run_in_background) is not a sub-agent; its name is what the agent said it does.
  const shells = running.filter(isShell);
  const waiting = shells.filter(agent => waitsOnly({ command: '', description: agent.name }));
  const children = running.length - shells.length, commands = shells.length, waits = waiting.length, builds = commands - waits;
  const waitWords = waits === 1 ? `Waiting on ${waitSubject({ command: '', description: waiting[0].name })}` : `Waiting on ${waits} commands`;
  const parts = [
    !subagentsShown && children && `${counted(children, 'sub-agent', 'sub-agents')} working`,
    builds && `${counted(builds, 'background command', 'background commands')} running`,
  ].filter(Boolean) as string[];
  const label = !waits ? parts.join(' · ') || 'Running' : parts.length ? `${parts.join(' · ')} · ${counted(waits, 'command', 'commands')} waiting` : waitWords;
  return { children, commands, waits, working: children > 0, label };
}

/**
 * True for a session that opened and never ran a turn. Providers such as the
 * Claude SDK report `session_ready` only after the first prompt, so "starting"
 * would otherwise last until the person sends something: it is ready for them.
 */
export function awaitingFirstMessage(session: Session): boolean {
  if (session.closed || session.fault || session.busy || session.queued > 0 || session.pending.length) return false;
  if (session.status !== 'starting' && session.status !== 'ready') return false;
  if (session.agents.some(runningChild)) return false;
  const root = session.agents.find(agent => agent.id === 'root');
  return !root || (!root.lastTurnStatus && !millis(root.turnStartedAtUnixMillis) && !millis(root.turnEndedAtUnixMillis) && root.status !== 'running');
}
/** Older Runners can still report a running root after a late tool acknowledgement. */
export function finishedRootStatus(session: Session) {
  if (session.busy) return;
  const root = session.agents.find(agent => agent.id === 'root');
  const end = millis(root?.turnEndedAtUnixMillis);
  if (!root || !end || end < millis(root.turnStartedAtUnixMillis)) return;
  switch (root.lastTurnStatus) {
    case 'completed': case 'success': return 'done';
    case 'interrupted': case 'canceled': case 'cancelled': case 'stopped': return 'interrupted';
    case 'failed': case 'error': return 'failed';
  }
}
export function sessionStatus(session?: Session): string {
  if (!session) return 'Connecting…';
  if (!session.closed && session.pending.length) return session.pending[0].type === 'question' ? 'Waiting for your answer' : 'Waiting for you';
  const activity = workLabel(session);
  if (activity) return activity;
  if (session.historical && session.status === 'interrupted') return 'Interrupted';
  if (session.closed) return 'Saved';
  const limit = limitStatus(session);
  if (limit) return limit;
  if (awaitingFirstMessage(session)) return 'Ready';
  // Its turn is over and something of its own still runs: say what, never a bare "Running in the background".
  if (!session.busy && ['ready', 'done', 'starting'].includes(session.status) && session.agents.some(runningChild)) return backgroundWork(session).label;
  const finished = session.status === 'running' && finishedRootStatus(session);
  if (finished) return session.agents.some(runningChild) ? backgroundWork(session).label : statusLabel(finished);
  if (session.status) return statusLabel(session.status);
  if (session.fault) return 'Needs attention';
  return session.busy ? 'Running' : 'Ready';
}
export function accountLabel(state = ''): string {
  return ({ auth_required: 'Sign-in required', exhausted: 'Subscription limit reached', throttled: 'Rate limited', billing_error: 'Billing issue', context_full: 'Context window full', budget_exceeded: 'Session budget reached', available: 'Available', unknown: 'Not checked' } as Record<string, string>)[state] || 'Not checked';
}

export function commandSummary(running: number, queued: number, waiting = '') {
  return [
    running && counted(running, 'command running', 'commands running'),
    waiting,
    queued && counted(queued, 'command queued', 'commands queued'),
  ].filter(Boolean).join(' · ');
}

/** The Runner owns activity. Older links can report only provider work and
 * messages. The current chat can additionally see its own command listing. */
export function sessionWork(s: Session) {
  if (s.work?.state) return s.work.state;
  if (s.fault === 'native_exit_unconfirmed' || s.recoveryRequired) return 'unknown';
  if (s.closed) return 'idle';
  if (s.pending.length || ['waiting_input','waiting_approval'].includes(s.status)) return 'needs-input';
  if (s.fault || s.status === 'failed') return 'failed';
  const background = backgroundWork(s);
  if (s.busy || background.working || s.status === 'switching_profile') return 'working';
  if (background.commands) return 'waiting';
  if (!finishedRootStatus(s) && !awaitingFirstMessage(s) && ['running','starting'].includes(s.status)) return 'working';
  if (s.queued || s.queuedMessages.length) return 'queued';
  const follow = s.followThrough;
  if (follow?.enabled && !follow.workspacePaused && !s.checklistProgress?.manual &&
    (follow.state === 'working' || (follow.state === 'waiting' &&
      (follow.reason.startsWith('Checks running') || ['Waiting for commands', 'Waiting for subagents', 'Auto Pilot owns the CI repair'].includes(follow.reason))))) return 'waiting';
  return s.status === 'unknown' || s.activityTruncated ? 'unknown' : 'idle';
}

export function workLabel(s: Session & { commandLabel?: string }) {
  const state = sessionWork(s);
  if (state === 'unknown') return 'Status unknown';
  if (state !== 'waiting' && state !== 'queued') return '';
  const summary = s.commandLabel || commandSummary(s.work?.runningCommands || 0, s.work?.queuedCommands || 0);
  if (summary) return summary;
  if (state === 'queued') return 'Message queued';
  const background = backgroundWork(s);
  if (background.commands) return background.label;
  return s.followThrough?.reason || 'Waiting for background work';
}

// A chat has a more detailed command feed, including from older Runners.
// Never let it replace a pending request, a fault or a live agent.
export function withCommands(s: Session | undefined, commands?: readonly {done:boolean; queued:string; argv?: readonly string[]; title?: string}[] | null) {
  if (!s || !['idle','waiting','queued'].includes(sessionWork(s))) return s;
  if (commands === null) return {...s, work:{...(s.work ?? create(SessionWorkSchema)), state:'unknown'}};
  if (!commands?.length) return s;
  const active = commands.filter(c => !c.done);
  if (!active.length) return s;
  const queuedCommands = active.filter(c => c.queued).length;
  const runningCommands = active.length - queuedCommands;
  const waits = active.map(managedWait).filter(w => w !== undefined);
  const commandLabel = commandSummary(runningCommands - waits.length, queuedCommands, waitLabel(waits));
  return {...s, commandLabel, work:{...(s.work ?? create(SessionWorkSchema)), runningCommands, queuedCommands, state:runningCommands ? 'waiting' : 'queued'}};
}
