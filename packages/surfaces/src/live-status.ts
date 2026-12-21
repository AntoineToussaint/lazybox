import { startRequestOf } from './conversation-request-model';
import type { JournalEvent, Session } from '@lazybox/protocol';
import { awaitingFirstMessage, backgroundWork, finishedRootStatus, statusLabel, workLabel } from './agent-status';
import { limitStatus } from './subscription-model';

/**
 * What a conversation is doing right now, in one short phrase that moves while
 * the agent works: "Thinking · 4s", "Running · Bash · 12s", "Waiting for approval".
 *
 * Each tone answers "is anything being done, and by whom?" at a glance:
 * - `busy`: the agent itself is on a step; the ring turns.
 * - `external`: nobody works here; the conversation waits on something that
 *   ends without the person (CI, a deploy, a background command) and carries
 *   on by itself then. A still, dashed ring: never the turning one.
 * - `waiting`: the agent is blocked on the person; the dot pulses.
 * - `idle`, `failed`, `saved`: nothing moves, and nothing will until the person acts.
 */
export type LiveTone = 'busy' | 'external' | 'waiting' | 'idle' | 'failed' | 'saved';
/**
 * `label` is stable while a step lasts (for assistive technology); `text` adds the moving elapsed time.
 * `quietFor`: how long the agent has reported nothing new in a step that should report (set once it is long).
 */
export type LiveStatus = { tone: LiveTone; label: string; text: string; since?: number; toolPhase?: boolean; quietFor?: number };
/** A turn that reports nothing for this long, outside a tool call, says so: "nothing new for 3m 10s". */
export const SILENT_MS = 120_000;
const fixed = (tone: LiveTone, label: string): LiveStatus => ({ tone, label, text: label });

const millis = (value: bigint | number | undefined) => { const n = Number(value || 0); return Number.isFinite(n) && n > 0 ? n : 0; };

/** "12s", "3m 04s", "1h 02m": short enough for a sidebar row. */
export function elapsedLabel(ms: number): string {
  const s = Math.max(0, Math.floor(ms / 1000));
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m ${String(s % 60).padStart(2, '0')}s`;
  return `${Math.floor(m / 60)}h ${String(m % 60).padStart(2, '0')}m`;
}

const toolWords: Record<string, string> = {
  bash: 'Running a command', shell: 'Running a command', exec_command: 'Running a command', command: 'Running a command', lazybox_command: 'Running a command', local_shell: 'Running a command',
  read: 'Reading files', read_file: 'Reading files', view: 'Reading files', notebookread: 'Reading a notebook',
  edit: 'Editing files', multiedit: 'Editing files', write: 'Writing files', apply_patch: 'Editing files', notebookedit: 'Editing a notebook',
  grep: 'Searching the code', glob: 'Finding files', ls: 'Listing files', search: 'Searching',
  webfetch: 'Reading a web page', websearch: 'Searching the web', web_search: 'Searching the web',
  task: 'Running a sub-agent', agent: 'Running a sub-agent', todowrite: 'Updating its plan', update_plan: 'Updating its plan',
  update_settings: 'Proposing a settings change', read_settings: 'Reading settings',
};
/**
 * A tool as a person says it: "Running a command", not "mcp__lazybox__command".
 * MCP tools (mcp__server__tool) use the tool's words, else "Using <server>".
 */
export function toolLabel(tool: string): string {
  const mcp = /^mcp__(.+?)__(.+)$/.exec(tool);
  const name = (mcp ? mcp[2] : tool).toLowerCase();
  if (toolWords[name]) return toolWords[name];
  if (mcp) return `Using ${mcp[1].replace(/^lazybox_?/, 'Lazybox ').replaceAll('_', ' ').trim()} · ${mcp[2].replaceAll('_', ' ')}`;
  return `Using ${tool.replaceAll('_', ' ')}`;
}

/** A step's words, without timing. Unknown phases read as working. */
export function phaseLabel(phase: string, tool = ''): string {
  switch (phase) {
    case 'tool': return tool ? toolLabel(tool) : 'Running a tool';
    case 'thinking': return 'Thinking';
    case 'responding': return 'Writing';
    case 'requesting': return 'Waiting for the model';
    case 'compacting': return 'Compacting context';
    case 'starting': return 'Starting';
    case 'switching': return 'Switching subscription';
    case 'background': return 'Background agents working';
    default: return 'Working';
  }
}

/** A step and when it began; `at` is undefined when no time was observed. */
export type Phase = { phase: string; tool: string; at?: number };

/**
 * The main agent's current step, from the conversation's own journal: the
 * freshest evidence a chat has. Empty when the last turn ended.
 */
export function phaseFromEvents(events: readonly JournalEvent[]): Phase | undefined {
  let found: Phase | undefined;
  for (let i = events.length - 1; i >= 0; i--) {
    const { event: e, capturedAt } = events[i];
    if (!e || (e.agentId && e.agentId !== 'root')) continue;
    const parsed = Date.parse(capturedAt), at = Number.isFinite(parsed) ? parsed : undefined;
    let step: Phase | undefined;
    if (['turn_ended', 'session_closed', 'failure', 'question', 'approval'].includes(e.type)) return found;
    if (e.type === 'activity') step = { phase: e.status || 'working', tool: e.status === 'tool' ? e.name : '', at };
    else if (e.type === 'message_delta') step = { phase: 'responding', tool: '', at };
    else if (e.type === 'turn_started' || e.type === 'operation_accepted' || e.type === 'request_resolved') step = { phase: 'working', tool: '', at };
    if (!step) continue;
    // The step began at the earliest consecutive report of the same step.
    if (!found) found = step;
    else if (step.phase === found.phase && step.tool === found.tool) found = { ...found, at: step.at ?? found.at };
    else return found;
  }
  return found;
}

/** The journal's latest word on the main agent's turn is that it ended. */
export function turnEndedInJournal(events: readonly JournalEvent[]): boolean {
  for (let i = events.length - 1; i >= 0; i--) {
    const e = events[i].event;
    if (!e || (e.agentId && e.agentId !== 'root')) continue;
    if (['turn_ended', 'session_closed'].includes(e.type)) return true;
    if (['turn_started', 'operation_accepted', 'activity', 'message_delta'].includes(e.type)) return false;
  }
  return false;
}

/**
 * The live status of a conversation. `events` (a chat's journal) refines the
 * step when supplied; rows pass only the session the Runner lists.
 */
/** `subagentsShown`: the place showing this status lists the sub-agents itself (the Agents list's nested row), so it does not count them. */
/**
 * `wait`: the tool call the agent is in, when all it does is wait, and on what
 * (`stepWait` of `live-step.ts`; the caller reads it from the journal, so this
 * model stays free of the transcript's code).
 */
export function liveStatus(session: Session | undefined, now: number, events?: readonly JournalEvent[], { subagentsShown = false, wait }: { subagentsShown?: boolean; wait?: { on: string; startedAt?: number } } = {}): LiveStatus {
  if (!session) return fixed('busy', 'Connecting…');
  if (session.fault === 'native_exit_unconfirmed') return fixed('failed', 'Status unknown');
  if (session.historical && session.status === 'interrupted') return fixed('failed', 'Interrupted');
  if (session.closed) return fixed('saved', 'Saved');
  if (session.pending.length || session.status === 'waiting_input' || session.status === 'waiting_approval') {
    const question = session.pending[0] ? session.pending[0].type === 'question' : session.status === 'waiting_input';
    const more = session.pending.length > 1 ? ` · ${session.pending.length} waiting` : '';
    if (session.pending[0]?.type === 'terminal_handoff') return fixed('waiting', 'Waiting for terminal approval' + more);
    if (session.pending[0]?.type === 'repository_request') return fixed('waiting', 'Waiting for a repository' + more);
    if (session.pending[0]?.type === 'browser_request') return fixed('waiting', 'Waiting for you' + more);
    if (session.pending[0]?.type === 'conversation_request') return fixed('waiting', (startRequestOf(session.pending[0]).peer ? 'Waiting to send a follow-up' : 'Waiting to start a conversation') + more);
    if (session.pending[0]?.type === 'profile_proposal') return fixed('waiting', 'Suggests a profile entry' + more);
    return fixed('waiting', (question ? 'Waiting for your answer' : 'Waiting for approval') + more);
  }
  // A subscription limit is a decision for the person, not a failure.
  const limit = limitStatus(session, now);
  if (limit) return session.status === 'switching_profile' ? timed(limit, millis(session.agents.find(a => a.id === 'root')?.phaseSinceUnixMillis), now) : fixed('waiting', limit);
  if (session.fault || session.status === 'failed') return fixed('failed', 'Needs attention');
  if (session.status === 'switching_profile') return timed('Switching subscription', millis(session.agents.find(a => a.id === 'root')?.phaseSinceUnixMillis), now);
  const work = workLabel(session);
  if (work) return fixed(work === 'Status unknown' ? 'failed' : 'external', work);
  if (awaitingFirstMessage(session)) return fixed('idle', 'Ready');
  const root = session.agents.find(agent => agent.id === 'root');
  const background = backgroundWork(session, { subagentsShown });
  // The journal is fresher than the polled session: a turn it saw end is over.
  const finished = finishedRootStatus(session);
  const ended = !!finished || (!!events && turnEndedInJournal(events));
  const rootWorking = !ended && (session.busy || root?.status === 'running' || (!root && session.status === 'running'));
  if (rootWorking) {
    const journal = events ? phaseFromEvents(events) : undefined;
    const step: Phase = journal || { phase: root?.phase || (session.status === 'starting' ? 'starting' : 'working'), tool: root?.tool || '', at: millis(root?.phaseSinceUnixMillis) || millis(root?.turnStartedAtUnixMillis) || undefined };
    if (step.phase === 'tool') {
      // A tool call that only waits (on CI, on a command) is not the agent working, for as long as it lasts.
      if (wait) return { ...timed(`Waiting on ${wait.on}`, wait.startedAt ?? step.at, now, 'external'), toolPhase: true };
      return { ...timed(phaseLabel(step.phase, step.tool), step.at, now), toolPhase: true };
    }
    const status = timed(phaseLabel(step.phase, step.tool), step.at, now);
    // Outside a tool call the agent reports as it goes; a long silence is worth saying.
    const reported = events ? lastReportAt(events) : 0;
    const last = reported ? Math.max(reported, millis(root?.turnStartedAtUnixMillis) || 0) : 0;
    const quietFor = last ? now - last : 0;
    if (quietFor < SILENT_MS) return status;
    // Keep the Runner's busy state for Stop, Steer and delivery.
    const label = 'No recent activity';
    return { ...status, label, text: `${label} · last update ${elapsedLabel(quietFor)} ago`, quietFor };
  }
  // Its turn ended. Sub-agents are work, and the ring turns for them. Background
  // commands are not the agent working: it does nothing until one ends (or the
  // person writes), so nothing turns, and the line says what it waits on.
  if (background.working) return fixed('busy', background.label);
  if (background.commands) return fixed('external', background.label);
  if (finished && session.status === 'running') return fixed(finished === 'done' ? 'idle' : 'failed', statusLabel(finished));
  if (session.status === 'starting') return fixed('busy', 'Starting…');
  if (session.status === 'running' && !ended) return fixed('busy', 'Working…');
  if (ended && ['running', 'starting'].includes(session.status)) return fixed('idle', 'Turn done');
  return fixed(session.status === 'interrupted' ? 'failed' : 'idle', statusLabel(session.status || 'ready'));
}

/** When anything in the conversation last reported (any agent): 0 when no event carries a time. */
function lastReportAt(events: readonly JournalEvent[]): number {
  for (let i = events.length - 1; i >= 0 && i >= events.length - 50; i--) {
    const at = Date.parse(events[i].capturedAt);
    if (Number.isFinite(at)) return at;
  }
  return 0;
}

function timed(text: string, at: number | undefined, now: number, tone: LiveTone = 'busy'): LiveStatus {
  // A step that started after the shared clock's last tick is still a timed step ("0s"): whether a status
  // is timed must not depend on the instant it is read at, or the ticker that reads it turns itself off and on.
  return at ? { tone, label: text, text: `${text} · ${elapsedLabel(Math.max(0, now - at))}`, since: at } : { tone, label: text, text: `${text}…` };
}
