import { useState } from 'react';
import type { Session } from '@lazybox/protocol';
import { LiveIndicator } from './LiveIndicator';
import type { LiveStatus } from './live-status';
import { humanError } from './human-error';
import { OwnershipPanel } from './OwnershipPanel';
import { useRunner } from './RunnerContext';

/** A saved conversation: continue it by sending, or resume it explicitly when it needs recovery first. */
export function ResumeBar({ busy, onBusy, onRecover, session, canResumeOnSend, onContinue, onResume, onError }: {
  busy: boolean;
  onBusy(value: boolean): void;
  onRecover?: () => void;
  session: Session;
  canResumeOnSend: boolean;
  onContinue?(): void;
  /** Resumes the conversation; true once it continues in a new execution. */
  onResume(processesStopped: boolean): Promise<boolean>;
  onError(message: string): void;
}) {
  const { refresh } = useRunner();
  const [resuming, setResuming] = useState(false);
  // What a previous Lazybox left unconfirmed, settled here (OwnershipPanel):
  // the session says so on its next refresh.
  const [settled, setSettled] = useState('');
  const recovery = session.recoveryRequired && settled !== session.id;
  const resume = async () => {
    if (resuming) return; setResuming(true); onError('');
    try { await onResume(false); }
    catch (error) { onError(humanError(error)); } finally { setResuming(false); }
  };
  const [failure, setFailure] = useState('');
  if (session.fault === 'provider startup failed' && !session.resumeBlocked && !session.recoveryRequired) {
    const tryRecovery = async (action: () => Promise<boolean | void>) => {
      if (busy) return;
      onBusy(true); setFailure(''); onError('');
      try {
        if (await action() === false) setFailure('The Runner did not return a live conversation.');
      } catch (error) { setFailure(humanError(error)); }
      finally { onBusy(false); }
    };
    return <div className="resume-bar startup-recovery">
      <div className="startup-heading"><strong>The agent couldn’t start</strong>
        {onRecover && <span>Recover a draft to review saved messages before sending.</span>}
      </div>
      {canResumeOnSend && <button type="button" disabled={busy} onClick={() => void tryRecovery(() => onResume(false))}>Retry connection</button>}
      {onRecover && <button type="button" disabled={busy} aria-haspopup="dialog" onClick={onRecover}>Recover as draft…</button>}
      {onContinue && <button type="button" disabled={busy} aria-haspopup="dialog" onClick={onContinue}>Continue with context…</button>}
      <details><summary>Show details</summary>
        {canResumeOnSend ? 'Retry uses the saved account and permissions without sending a message.' : 'The provider has no resumable session here.'}
        {' Check the account sign-in and provider setup in Settings.'}
        {onRecover && ' Drafts use Ask for approval. Long histories are shortened. Nothing is sent.'}
      </details>
      {failure && <span role="alert">{failure}</span>}
    </div>;
  }
  return <div className="resume-bar">
    <span>{'Saved conversation'}</span>
    {session.resumeBlocked
      ? <p>{session.resumeBlocked}</p>
      : canResumeOnSend
        ? <><small>{session.status === 'interrupted' ? 'The previous agent stopped. Resume to reconnect before sending.' : 'Continue with this conversation’s saved account and permissions.'}</small>
          <button type="button" disabled={resuming} onClick={() => void resume()}>{resuming ? 'Resuming…' : 'Resume conversation'}</button></>
        : recovery
          ? <OwnershipPanel key={session.id} target={{ sessionId: session.id }} what="Resuming this conversation waits" autoFocus={false} onSettled={() => { setSettled(session.id); refresh(); }}/>
          : <button disabled={resuming || !session.providerReference || !session.capabilities?.resume} onClick={() => void resume()}>{resuming ? 'Resuming…' : 'Resume conversation'}</button>}
    {onContinue && !recovery && !session.resumeBlocked &&
      <button type="button" disabled={resuming} onClick={onContinue}>Continue with context…</button>}
  </div>;
}

export function TranscriptNotice({ error, onRetry }: { error: string; onRetry(): void }) {
  return <div className="transcript-notice error" role="alert"><span>Conversation could not be loaded. {error}</span><button onClick={onRetry}>Retry conversation</button></div>;
}

/** The line above the composer while the agent works, or while the connection recovers. */
export function LiveActivity({ disconnected, live, session }: { disconnected: boolean; live: LiveStatus; session?: Session }) {
  if (disconnected) return <div key="reconnecting" className="live-activity" data-tone="busy" role="status"><LiveIndicator tone="busy"/>Connection interrupted · reconnecting…</div>;
  if ((live.tone === 'busy' || live.tone === 'external') && session && !session.closed) return <div key="working" className="live-activity" data-tone={live.quietFor ? 'idle' : live.tone} aria-hidden="true"><LiveIndicator tone={live.quietFor ? 'idle' : live.tone}/>{live.text}</div>;
  return null;
}
