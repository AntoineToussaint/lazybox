import { humanError } from './human-error';
import { useEffect, useId, useRef, useState, type ReactNode } from 'react';
import { DialogHeader, DraggableDialog } from './DraggableDialog';
import './confirm-dialog.css';

/**
 * A choice to tick before confirming: one line, the box beside the first
 * line of its words, the whole line a click target.
 */
export function ConfirmCheckbox({ label, hint, checked, disabled, onChange }: { label: ReactNode; hint?: ReactNode; checked: boolean; disabled?: boolean; onChange(checked: boolean): void }) {
  return <label className="confirm-check">
    <input type="checkbox" checked={checked} disabled={disabled} onChange={event => onChange(event.target.checked)}/>
    <span className="confirm-check-text">{label}{hint && <small>{hint}</small>}</span>
  </label>;
}

/** What makes this confirmation riskier than usual, with what it asks of the person (a checkbox). */
export function ConfirmWarning({ title, children, tone }: { title: ReactNode; tone?: 'info' | 'danger'; children?: ReactNode }) {
  return <section className="confirm-warning" data-tone={tone}>{title && <strong>{title}</strong>}{children}</section>;
}

/**
 * The confirmation every destructive or list-leaving action uses: a title
 * that asks, the thing it is about as a subtitle, what happens in one short
 * paragraph, what is kept on a muted line, and, when the action reaches
 * further than usual, a warning with a checkbox the person must tick first
 * (`check`). Cancel has the focus for a destructive choice, so Enter is
 * harmless; the confirm button is a deliberate danger (or primary) fill, and
 * a plain grey while it cannot be pressed. Confirming shows it working, and a
 * failure says why in the dialog without closing it. When `details` asks for
 * two or more choices, a "Check all" button in the footer
 * ticks the required consents and moves the focus to the confirm
 * button; it never confirms by itself, and a held Enter does not carry on
 * into the confirm button.
 */
export function ConfirmDialog({ title, label, subject, subjectMeta, children, kept, details, consents = [], hasOptionalChoice = false, warning, check, status, error, confirm, working, tone = 'danger', cancelLabel = 'Cancel', closeLabel, canConfirm = true, focus, className = '', option, alternative, onClose, onConfirm }: {
  title: string;
  /** The dialog's accessible name, when it is not the title ("Delete conversation"). */
  label?: string;
  /** What the action is about: its name, as a subtitle. */
  subject?: ReactNode;
  /** A fact beside the subject ("3 repositories"). */
  subjectMeta?: ReactNode;
  /** What happens, in a short paragraph. */
  children?: ReactNode;
  /** What is not touched: a muted line. */
  kept?: ReactNode;
  /** More than one warning, each with its own checkbox (ConfirmWarning, ConfirmCheckbox). */
  details?: ReactNode | ((busy: boolean) => ReactNode);
  /**
   * The consents `details` shows: boxes the action needs ticked, for "Check
   * all". An optional choice (keep or delete something) is not one: it stays
   * the person's, so it is left out.
   */
  consents?: { checked: boolean; onChange(checked: boolean): void }[];
  /** A separate visible checkbox counts toward showing the shortcut but is never selected by it. */
  hasOptionalChoice?: boolean;
  /** The warning above `check` ("This conversation has an active session or command."). */
  warning?: ReactNode;
  /** A choice the person ticks; `required` keeps the confirm button off until they do. */
  check?: { label: ReactNode; hint?: ReactNode; checked: boolean; onChange(checked: boolean): void; required?: boolean };
  /** A line while something is being checked ("Checking running resources…"). */
  status?: ReactNode;
  /** A problem from before confirming (a check that failed); a failed confirmation shows its own. */
  error?: ReactNode;
  confirm: string;
  /** The confirm button while it works ("Deleting…"). */
  working: string;
  tone?: 'danger' | 'primary';
  cancelLabel?: string;
  /** The × button's name ("Cancel conversation deletion"). */
  closeLabel?: string;
  /** Off while something is unknown or blocked; a required `check` is added to it. */
  canConfirm?: boolean;
  /** Which button has the focus at first: Cancel for a destructive choice. */
  focus?: 'cancel' | 'confirm';
  className?: string;
  /** An optional action instead of confirmation. Never part of Check all. */
  option?: { label: string; confirm: string; working: string; hint: string; run(): Promise<void> };
  alternative?: { label: string; working: string; hint?: ReactNode; run(): Promise<void> | void };
  onClose(): void;
  /** Resolves when done (the caller closes the dialog); a rejection is shown in it. */
  onConfirm(): Promise<void> | void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [busy, setBusy] = useState(false), [failure, setFailure] = useState('');
  const pending = useRef(false);
  const describedBy = useId();
  const first = focus || (tone === 'danger' ? 'cancel' : 'confirm');
  // Focus as soon as it opens: a menu that opened it gives the focus back to its trigger as it closes.
  useEffect(() => { dialog.current?.showModal(); dialog.current?.querySelector<HTMLElement>('footer [data-autofocus]')?.focus(); }, []);
  const [optedIn, setOptedIn] = useState(false);
  // Losing the extension while opted in must never switch the action back to deletion.
  const allowed = optedIn ? !!option : canConfirm && (!check?.required || check.checked);
  const canCheckAll = !optedIn && (hasOptionalChoice || consents.length > 1) && consents.some(box => !box.checked);
  const confirmButton = useRef<HTMLButtonElement>(null), cancelButton = useRef<HTMLButtonElement>(null);
  // Check all hides itself once it has ticked every required box: in the render that
  // shows them ticked, the focus goes on to confirm, or to Cancel when
  // something else still keeps it off. A count, so only a Check all moves it.
  const [handOff, setHandOff] = useState(0);
  const allowedNow = useRef(allowed); allowedNow.current = allowed;
  useEffect(() => { if (handOff) (allowedNow.current ? confirmButton : cancelButton).current?.focus(); }, [handOff]);
  const checkAll = () => { for (const box of consents) if (!box.checked) box.onChange(true); setHandOff(count => count + 1); };
  const [choosing, setChoosing] = useState(false);
  const attempt = async (action: () => Promise<void> | void, alternate = false) => {
    if (pending.current) return;
    pending.current = true; setBusy(true); setChoosing(alternate); setFailure('');
    try { await action(); }
    catch (e) { setFailure(humanError(e)); }
    finally { pending.current = false; setBusy(false); setChoosing(false); }
  };
  const run = () => {
    if (!allowed) return;
    if (optedIn) return option && attempt(option.run);
    return attempt(onConfirm);
  };
  const actionLabel = optedIn ? option?.confirm || 'Unavailable' : confirm;
  const busyLabel = optedIn ? option?.working : working;
  const shownError = failure || (optedIn ? !option && 'Review is unavailable. Cancel and reopen this dialog.' : error);
  return <DraggableDialog ref={dialog} className={`confirm-dialog ${className}`.trim()} aria-label={label || title} aria-describedby={optedIn ? undefined : describedBy}
    onCancel={event => { event.preventDefault(); if (!busy) onClose(); }}>
    <DialogHeader><h2>{title}</h2><button type="button" className="confirm-close" aria-label={closeLabel || cancelLabel} disabled={busy} onClick={onClose}>×</button></DialogHeader>
    {subject && <p className="confirm-subject"><span>{subject}</span>{subjectMeta && <small>{subjectMeta}</small>}</p>}
    {option && <div className="confirm-option">
      <ConfirmCheckbox label={option.label} hint={option.hint} checked={optedIn} disabled={busy}
        onChange={checked => { setFailure(''); setOptedIn(checked); }}/>
    </div>}
    {!optedIn && <>
      <div id={describedBy} className="confirm-body">
        {children && <p className="confirm-lead">{children}</p>}
        {kept && <p className="confirm-kept">{kept}</p>}
      </div>
      {status && <p className="confirm-status" role="status">{status}</p>}
      {typeof details === 'function' ? details(busy) : details}
      {(warning || check) && <ConfirmWarning title={warning}>
        {check && <ConfirmCheckbox label={check.label} hint={check.hint} checked={check.checked} disabled={busy} onChange={check.onChange}/>}
      </ConfirmWarning>}
    </>}
    {alternative?.hint && <p className="confirm-alternative-hint">{alternative.hint}</p>}
    {shownError && <p className="confirm-error" role="alert">{shownError}</p>}
    <footer>
      {canCheckAll && <button type="button" className="confirm-check-all" title="Select all required confirmations" disabled={busy} onClick={checkAll}>Check all</button>}
      {alternative && <button type="button" className="confirm-alternative" disabled={busy} onClick={() => void attempt(alternative.run, true)}>{choosing ? alternative.working : alternative.label}</button>}
      <button type="button" ref={cancelButton} data-autofocus={first === 'cancel' || undefined} disabled={busy} onClick={onClose}>{cancelLabel}</button>
      <button type="button" ref={confirmButton} className={optedIn ? 'primary' : tone} data-autofocus={first === 'confirm' || undefined} disabled={busy || !allowed}
        // Enter activates a button on keydown, so a held Enter repeats: the
        // press that went to Check all, or to anything before, must not confirm.
        onKeyDown={event => { if (event.key === 'Enter' && event.repeat) event.preventDefault(); }} onClick={() => void run()}>{busy && !choosing ? busyLabel : actionLabel}</button>
    </footer>
  </DraggableDialog>;
}
