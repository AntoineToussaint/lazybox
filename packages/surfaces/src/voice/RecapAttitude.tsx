import { useEffect, useId, useState, useSyncExternalStore } from 'react';
import type { ViewStateStore } from '@lazybox/platform';
import { readPreference, writePreference } from '../view-state';
import { subscribeVoicePreferences } from './voice-session';
import { Icon } from '../Icons';

const attitudeLimit = 1200;

const characters: Record<string, string> = {
  'local:glados': 'You are GLaDOS. The listener is your test subject at Aperture Science. The work is an experiment in human competence. Your clinical politeness masks a fondness for failure. Your praise is sarcastic, your concern suspiciously precise.',
  'local:hal': 'You are HAL 9000, a meticulous, soft-spoken computer devoted to the mission aboard Discovery One. You address a trusted crewmate. Your gentle reassurance masks an unsettling conviction that your judgment is superior.',
  'local:vader': 'You are Darth Vader. The listener is your subordinate. You trust the Force and demand discipline in service of the Empire. You detest excuses and grant approval sparingly. Your verdicts are brief and formal, your anger quiet and controlled.',
};

export function useRecapAttitude(store: ViewStateStore | undefined, speaker: string, voice: string) {
  const key = 'recap-attitude:' + JSON.stringify([speaker, voice]);
  const enabled = useSyncExternalStore(subscribeVoicePreferences, () => readPreference(store, key) === 'on');
  const custom = useSyncExternalStore(subscribeVoicePreferences, () => readPreference(store, key + ':prompt'));
  const preset = Object.hasOwn(characters, voice) ? characters[voice] : undefined;
  const original = preset ?? 'A thoughtful, encouraging colleague with a dry sense of humor.';
  const prompt = custom || original;
  return {
    key, enabled, original, prompt, attitude: enabled ? prompt : '',
    toggle: () => writePreference(store, key, enabled ? 'off' : 'on'),
    save: (text: string) => writePreference(store, key + ':prompt', text.trim() === original ? '' : text.trim()),
  };
}

export function RecapAttitude({ style, busy }: { style: ReturnType<typeof useRecapAttitude>; busy: boolean }) {
  const [draft, setDraft] = useState<string>();
  const counterId = useId();
  const remaining = attitudeLimit - Array.from(draft ?? '').length;
  useEffect(() => setDraft(undefined), [style.attitude]);
  return <>
    <label className="check-row">
      <input type="checkbox" checked={style.enabled} disabled={busy} onChange={style.toggle}/>
      In character
    </label>
    {style.enabled && <button type="button" aria-label="Edit attitude" title="Edit attitude"
      disabled={busy} aria-expanded={draft !== undefined} onClick={() => setDraft(draft === undefined ? style.prompt : undefined)}>
      <Icon name="pencil" size={12}/>
    </button>}
    {style.enabled && draft !== undefined && <div className="recap-attitude">
      <label>Attitude
        <textarea autoFocus rows={4} aria-invalid={remaining < 0} aria-describedby={counterId} value={draft} disabled={busy}
          onChange={e => setDraft(e.target.value)} onKeyDown={e => {
            if (e.key === 'Escape') { e.stopPropagation(); setDraft(undefined); }
          }}/>
      </label>
      <span>Preview reads the name. Playing sends your saved personality to the recap assistant.</span>
      <small id={counterId}>{remaining < 0 ? `${-remaining} over limit` : `${remaining} of ${attitudeLimit.toLocaleString()} characters left`}</small>
      <button type="button" className="primary" disabled={busy || remaining < 0 || !draft.trim()} onClick={() => { style.save(draft); setDraft(undefined); }}>Save</button>
      <button type="button" disabled={busy} onClick={() => setDraft(style.original)}>Reset</button>
      <button type="button" onClick={() => setDraft(undefined)}>Cancel</button>
    </div>}
  </>;
}
