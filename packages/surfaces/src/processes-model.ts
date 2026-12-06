import type { HostedProcess } from '@lazybox/protocol';

/** The Processes view's sections, in order: what escaped every owner first, what this Runner supervises, then hosts nobody holds. */
export type ProcessGroup = { key: 'escaped' | 'agent' | 'command' | 'terminal' | 'orphan'; title: string; processes: HostedProcess[] };

const titles = { escaped: 'Left running with no owner', agent: 'Agents', command: 'Commands', terminal: 'Terminals', orphan: 'Not supervised by this Runner' } as const;

/** Processes this Runner holds, by kind; a host no Runner holds is an orphan whatever it runs; what left every host (kind "escaped") leads. */
export function groupProcesses(processes: readonly HostedProcess[], workspaceId = ''): ProcessGroup[] {
  const shown = workspaceId ? processes.filter(p => p.workspaceId === workspaceId) : processes;
  const belongs = (key: ProcessGroup['key'], p: HostedProcess) =>
    key === 'escaped' ? p.kind === 'escaped' : p.kind === 'escaped' ? false : key === 'orphan' ? !p.attached : p.attached && p.kind === key;
  return (['escaped', 'agent', 'command', 'terminal', 'orphan'] as const)
    .map(key => ({ key, title: titles[key], processes: shown.filter(p => belongs(key, p)) }))
    .filter(group => group.processes.length > 0);
}

/** "Load 17.5 on 15 cores": the machine's 1-minute load, and whether it is more than the cores can serve. */
export function machineLoad(machine: { load1: number; cores: number } | undefined): { label: string; busy: boolean } | undefined {
  if (!machine || !machine.cores) return;
  return { label: `Load ${machine.load1.toFixed(1)} on ${machine.cores} cores`, busy: machine.load1 > machine.cores };
}

/** "2d 3h", "4h 12m", "7m", "12s". */
export function formatUptime(seconds: bigint | number): string {
  const s = Number(seconds);
  if (!Number.isFinite(s) || s <= 0) return '';
  const d = Math.floor(s / 86400), h = Math.floor(s % 86400 / 3600), m = Math.floor(s % 3600 / 60);
  if (d) return `${d}d ${h}h`;
  if (h) return `${h}h ${m}m`;
  if (m) return `${m}m`;
  return `${Math.floor(s)}s`;
}

/** "312 MB", "1.4 GB", "820 KB". */
export function formatMemory(bytes: bigint | number): string {
  const b = Number(bytes);
  if (!Number.isFinite(b) || b <= 0) return '';
  if (b >= 1 << 30) return `${(b / (1 << 30)).toFixed(1)} GB`;
  if (b >= 1 << 20) return `${Math.round(b / (1 << 20))} MB`;
  return `${Math.max(1, Math.round(b / 1024))} KB`;
}

/** Plain words for a process's state, and whether it needs attention. */
export function processState(p: HostedProcess): { label: string; tone: 'ok' | 'idle' | 'warn' } {
  if (p.kind === 'escaped') return { label: 'No owner', tone: 'warn' };
  if (!p.attached && p.state !== 'unreachable') return { label: 'Orphaned', tone: 'warn' };
  switch (p.state) {
    case 'running': return { label: 'Running', tone: 'ok' };
    case 'starting': return { label: 'Starting', tone: 'idle' };
    case 'exited': return { label: 'Exited', tone: 'idle' };
    default: return { label: 'Not answering', tone: 'warn' };
  }
}

/** What hosts a process: tmux, a session host, or (for a `lazybox run` that went on in the background) the CLI that started it. */
export const backendLabel = (backend: string, kind = '') => kind === 'escaped' ? 'outside every host' : backend === 'tmux' ? 'tmux' : backend === 'run' ? 'lazybox run' : 'session host';

/** "listening on :3000", "listening on :3000, :3001": where a process serves, or ''. */
export function listeningLabel(ports: readonly number[] | undefined): string {
  return ports?.length ? `listening on ${ports.map(port => `:${port}`).join(', ')}` : '';
}

/** What stopping does, said before it happens. */
export function stopConsequence(p: HostedProcess): string {
  if (p.kind === 'escaped') return 'An agent or a command started these and left them running when it ended; nothing supervises them. Stopping ends every process in the group.';
  if (!p.attached) return 'No Runner supervises this process. Stopping it ends it and everything it started.';
  if (p.kind === 'agent') return 'The agent’s process ends and its conversation stops. The conversation stays in your history: continue it to start a new process.';
  if (p.kind === 'command' && p.backend === 'run') return 'The command gets SIGTERM, then SIGKILL after 5 seconds, with everything it started. Its output so far stays in the console.';
  if (p.kind === 'command') return 'The command and everything it started are stopped. Its output so far stays in the console.';
  return 'The shell is hung up, as closing its terminal tab does: programs it started get SIGHUP.';
}
