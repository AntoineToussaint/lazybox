import { createContext, useContext, useEffect, useRef, useState } from 'react';
import type { RunnerClient } from '@lazybox/client-core';
import type { RememberChip as Chip } from '@lazybox/protocol';
import { runAction } from './actions';
import { humanError } from './human-error';
import { Icon } from './Icons';
import { chipConfirmation, chipSection, type RememberChoice } from './remember-chip-model';
import './remember-chip.css';

/** The conversation's chips by the message they are under, and how to decide one. */
export const RememberChipsContext = createContext<{ chips: Map<string, Chip>; api?: RunnerClient; onError?(message: string): void }>({ chips: new Map() });

/**
 * "Remember?" under one of the person's messages: a lasting rule they stated,
 * in their words, with This repository (a pending lesson in the Lessons
 * inbox), Just me (an item of Know Me) and Dismiss. After a choice it says
 * what it did, with a link to where it went; Dismiss hides it. Every control
 * is a button, and focus follows the choice.
 */
export function RememberChipSlot({ operationId }: { operationId?: string }) {
  const { chips, api, onError } = useContext(RememberChipsContext);
  const shown = operationId ? chips.get(operationId) : undefined;
  const [decided, setDecided] = useState<Chip | 'dismissed'>();
  const [busy, setBusy] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  const moveFocus = useRef(false);
  // What the person just chose wins over a refresh that has not caught up.
  const chip = decided === 'dismissed' ? undefined : decided ?? shown;
  useEffect(() => {
    if (!moveFocus.current) return;
    moveFocus.current = false;
    box.current?.querySelector<HTMLElement>('.remember-chip-open')?.focus();
  }, [chip?.status]);
  if (!chip || !api) return null;
  const decide = async (choice: RememberChoice) => {
    if (busy) return;
    setBusy(true);
    // Dismiss: focus goes back to the message the chip was under.
    const message = box.current?.previousElementSibling?.querySelector<HTMLElement>('button.message-copy, button');
    try {
      const next = await api.decideRememberChip({ chipId: chip.id, choice }, { timeoutMs: 20000 });
      if (choice === 'dismiss') { setDecided('dismissed'); message?.focus(); return; }
      moveFocus.current = true;
      setDecided(next);
      // The Know Me page and the inbox, if open, read what changed.
      window.dispatchEvent(new Event('lazybox-settings-saved'));
    } catch (error) { onError?.(humanError(error)); }
    finally { setBusy(false); }
  };
  const quote = <q className="remember-chip-rule">{chip.text}</q>;
  if (chip.status !== 'offered') {
    const repository = chip.status === 'repository';
    return <div ref={box} className="remember-chip remember-chip-done" role="status" aria-label={`Remembered: ${chip.text}`}>
      <Icon name="check" size={12}/>
      <span>{chipConfirmation(chip)}</span>
      <button type="button" className="text-button remember-chip-open" onClick={() => repository ? runAction('settings.open', 'learning') : runAction('know-me.open')}>
        {repository ? 'Open the Lessons inbox' : 'Open Know Me'}
      </button>
    </div>;
  }
  return <div ref={box} className="remember-chip" role="group" aria-label={`Remember this rule? ${chip.text}`}>
    <Icon name="sparkle" size={12}/>
    <span className="remember-chip-label">Remember:</span>{quote}<span aria-hidden="true" className="remember-chip-arrow">→</span>
    {chip.repositoryAvailable && <button type="button" disabled={busy} title={`Propose it for ${chip.targetPath} in the Lessons inbox`} onClick={() => void decide('repository')}>This repository</button>}
    {chip.personalAvailable && <button type="button" disabled={busy} title={`Add it to Know Me, under ${chipSection(chip)}`} onClick={() => void decide('personal')}>Just me</button>}
    <button type="button" className="text-button" disabled={busy} title="Don’t offer this rule again" onClick={() => void decide('dismiss')}>Dismiss</button>
  </div>;
}
