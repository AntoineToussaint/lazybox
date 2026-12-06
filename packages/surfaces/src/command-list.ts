import { runnerLink, type RunnerClient } from '@lazybox/client-core';
import type { ListCommandsResponse } from '@lazybox/protocol';

/**
 * One conversation's commands, read once for everyone who asks at about the
 * same time. The session's polling, the command panel, the console follower,
 * code runs and the live bar each poll it every 1.5 s or so; each read made
 * the Runner list the commands and their ports (ps, lsof) again, a new
 * connection per read on the desktop. Readers of the same window and session
 * now share one request in flight, and an answer younger than SHARED_FOR_MS.
 * A failed read is never kept: the next reader asks again.
 */
export const SHARED_FOR_MS = 1000;
type Read = (api: RunnerClient, sessionId: string) => Promise<ListCommandsResponse>;
type Entry = { promise: Promise<ListCommandsResponse>; settledAt?: number };
const shared = new WeakMap<object, Map<string, Entry>>();

export function listSessionCommands(api: RunnerClient, sessionId: string, signal?: AbortSignal, { now = Date.now, read = (client, id) => client.listCommands({ sessionId: id }, { timeoutMs: 8000 }) }: { now?: () => number; read?: Read } = {}): Promise<ListCommandsResponse> {
  // Per window: every client of one Runner link shares; another Runner does not.
  const owner = runnerLink(api) ?? api;
  let bySession = shared.get(owner);
  if (!bySession) { bySession = new Map(); shared.set(owner, bySession); }
  let entry = bySession.get(sessionId);
  if (!entry || (entry.settledAt !== undefined && now() - entry.settledAt > SHARED_FOR_MS)) {
    const next: Entry = { promise: read(api, sessionId) };
    next.promise.then(() => { next.settledAt = now(); }, () => { if (bySession!.get(sessionId) === next) bySession!.delete(sessionId); });
    bySession.set(sessionId, next);
    entry = next;
  }
  if (!signal) return entry.promise;
  // A reader that gives up stops waiting; the shared read goes on for the others.
  return new Promise((resolve, reject) => {
    if (signal.aborted) { reject(signal.reason); return; }
    const abort = () => reject(signal.reason);
    signal.addEventListener('abort', abort, { once: true });
    entry!.promise.then(resolve, reject).finally(() => signal.removeEventListener('abort', abort));
  });
}
