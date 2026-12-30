import { listSessionCommands } from './command-list';
import { useEffect, useRef, useState } from 'react';
import { Code, ConnectError, type RunnerClient } from '@lazybox/client-core';
import type { Collection, CommandStatus, Session } from '@lazybox/protocol';
import { continueConversation, type ConversationReader } from './transcript-cache';
import { humanError, isCancellation, isTransient, sessionRefreshFailure } from './human-error';

/** The workspace a conversation belongs to, for its branch: the header leads with it until the conversation has a title. */
export function useSessionWorkspace(api: RunnerClient, workspaceId: string, connected: boolean, revision: number) {
  const [workspace, setWorkspace] = useState<Collection>();
  useEffect(() => {
    setWorkspace(undefined);
    if (!workspaceId || !connected) return;
    const control = new AbortController();
    void api.getCollection({ collectionId: workspaceId }, { signal: control.signal }).then(result => { if (!control.signal.aborted) setWorkspace(result.collection); }, () => {});
    return () => control.abort();
  }, [api, workspaceId, connected, revision]);
  return workspace;
}

/** How long one refresh may take: a read that never answers must not stop the polling behind it. */
const REFRESH_TIMEOUT_MS = 10_000;

/**
 * Refreshes the viewed session and its commands while it is shown, and follows
 * a session to its successor execution (unless a send is moving it there).
 * Returns a refresh to call now, after a send: a message queued behind a busy
 * turn shows in the Queued strip without waiting for the next poll.
 */
export function useSessionRefresh({ api, sessionID, connected, showCommands, requestCursor, reader, sending, setSession, setCommands, setRefreshError, onSuccessor }: {
  api: RunnerClient;
  sessionID: string;
  connected: boolean;
  showCommands: boolean;
  requestCursor?: bigint;
  reader: ConversationReader;
  sending: { current: boolean };
  setSession(session: Session | undefined): void;
  setCommands(commands: CommandStatus[]): void;
  setRefreshError(error: string): void;
  onSuccessor(session: Session): void;
}) {
  const [delayed, setDelayed] = useState(false);
  const [missingId, setMissingId] = useState('');
  const now = useRef<() => void>(() => {});
  useEffect(() => {
    setMissingId('');
    setRefreshError(''); setDelayed(false);
    if (!sessionID || !connected) return;
    const control = new AbortController(); setSession(reader.session);
    let refreshing = false, again = false, failingSince: number | undefined;
    let timer: ReturnType<typeof setTimeout>, interval = 1500;
    const options = () => ({ signal: control.signal, timeoutMs: REFRESH_TIMEOUT_MS });
    const update = async () => {
      if (control.signal.aborted) return;
      // Asked while a refresh is out: one more right after it, so what was just sent is in it.
      if (refreshing) { again = true; return; }
      clearTimeout(timer);
      refreshing = true;
      const sentAt = Date.now();
      try {
        // Only the primary lookup can confirm a stale tab. Commands and
        // successor executions may independently return NotFound.
        const state = await api.getSession({ sessionId: sessionID }, options()).then(result => {
          if (!control.signal.aborted) setMissingId('');
          return result;
        }, error => {
          if (!control.signal.aborted) setMissingId(ConnectError.from(error).code === Code.NotFound ? sessionID : '');
          throw error;
        });
        if (!control.signal.aborted) {
          if (state.session?.successorExecutionId && !sending.current) {
            const next = await api.getSession({ sessionId: state.session.successorExecutionId }, options());
            if (!control.signal.aborted && next.session) { continueConversation(api, sessionID, next.session); onSuccessor(next.session); }
          } else { reader.session = state.session; setSession(state.session); }
          interval = 1500; failingSince = undefined; setRefreshError(''); setDelayed(false);
        }
      } catch (e) {
        // A slow or cancelled refresh under load is retried by the next poll: only refreshes that keep failing are shown.
        if (!control.signal.aborted) {
          const next = sessionRefreshFailure(failingSince, sentAt, Date.now(), e);
          failingSince = next.failingSince;
          if (next.shown !== undefined) {
            setRefreshError(next.shown);
            setDelayed(next.delayed);
          }
          interval = next.delayed ? Math.min(interval * 2, 12000) : 1500;
        }
      }
      finally {
        refreshing = false;
        // A slow read must not queue a second poll while it runs. Only an
        // explicit refresh (e.g. after send) can skip the pause.
        if (!control.signal.aborted) {
          if (again) { again = false; void update(); }
          else timer = setTimeout(update, interval);
        }
      }
    };
    now.current = () => void update();
    void update();
    return () => { control.abort(); clearTimeout(timer); now.current = () => {}; };
  }, [api, sessionID, connected]);

  // The stream signals a request, but only the session snapshot has the
  // actionable pending list. Wake the poll even during deadline backoff.
  const lastRequest = useRef({ sessionID, requestCursor });
  useEffect(() => {
    const previous = lastRequest.current;
    lastRequest.current = { sessionID, requestCursor };
    if (sessionID === previous.sessionID && requestCursor !== undefined && requestCursor > (previous.requestCursor ?? 0n)) now.current();
  }, [sessionID, requestCursor]);

  // Port discovery can be slow. Keep the last command list while retrying,
  // without delaying session updates or changing their retry schedule.
  const [commandError, setCommandError] = useState('');
  useEffect(() => {
    setCommands([]);
    setCommandError('');
    if (!connected || !sessionID || !showCommands) return;
    const control = new AbortController();
    let timer: ReturnType<typeof setTimeout>;
    const update = async () => {
      try {
        const output = await listSessionCommands(api, sessionID, control.signal);
        if (control.signal.aborted) return;
        setCommands(output.commands);
        setCommandError('');
      } catch (error) {
        if (control.signal.aborted) return;
        if (!isCancellation(error)) setCommandError(isTransient(error) ? 'Command list delayed. Retrying…' : humanError(error));
      }
      timer = setTimeout(update, 1500);
    };
    void update();
    return () => { control.abort(); clearTimeout(timer); };
  }, [api, sessionID, connected, showCommands, setCommands]);
  return { delayed, commandError, refreshSession: () => now.current(), missing: !!sessionID && missingId === sessionID };
}
