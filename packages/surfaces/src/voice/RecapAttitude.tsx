import { useEffect, useState, useSyncExternalStore } from 'react';
import type { ViewStateStore } from '@lazybox/platform';
import { readPreference, writePreference } from '../view-state';
import { subscribeVoicePreferences } from './voice-session';
import { Icon } from '../Icons';

const characters: Record<string, { prompt: string; sample: string }> = {
  'local:glados': {
    prompt: 'GLaDOS. State facts clinically. End with a tiny, viciously sarcastic backhanded compliment about this exact task. Mock the obvious obstacle or feign awe at basic competence. Six words, bone dry.',
    sample: 'The tests passed. I’ve recorded your unexpected competence. One decision remains.',
  },
  'local:hal': {
    prompt: 'Speak like HAL 9000. Be calm, precise and unfailingly polite. Express concern about any real uncertainty with quiet understatement.',
    sample: 'The tests have passed. There is one decision I believe we should discuss.',
  },
  'local:vader': {
    prompt: 'Speak like Darth Vader. Use short, commanding sentences and restrained menace. State what remains to be done with absolute clarity.',
    sample: 'The tests have passed. One decision remains. Choose wisely.',
  },
};

export function useRecapAttitude(store: ViewStateStore | undefined, speaker: string, voice: string) {
  const key = 'recap-attitude:' + JSON.stringify([speaker, voice]);
  const enabled = useSyncExternalStore(subscribeVoicePreferences, () => readPreference(store, key) === 'on');
  const custom = useSyncExternalStore(subscribeVoicePreferences, () => readPreference(store, key + ':prompt'));
  const preset = Object.hasOwn(characters, voice) ? characters[voice] : undefined;
  const original = preset?.prompt ?? 'Be a witty, encouraging colleague. Use one dry observation when it fits.';
  const prompt = custom || original;
  return {
    key, enabled, original, prompt, attitude: enabled ? prompt : '',
    sample: enabled ? preset?.sample : undefined,
    toggle: () => writePreference(store, key, enabled ? 'off' : 'on'),
    save: (text: string) => writePreference(store, key + ':prompt', text.trim() === original ? '' : text.trim()),
  };
}

export function RecapAttitude({ style, busy }: { style: ReturnType<typeof useRecapAttitude>; busy: boolean }) {
  const [draft, setDraft] = useState<string>();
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
        <textarea autoFocus rows={2} maxLength={240} value={draft} disabled={busy}
          onChange={e => setDraft(e.target.value)} onKeyDown={e => {
            if (e.key === 'Escape') { e.stopPropagation(); setDraft(undefined); }
          }}/>
      </label>
      <span>Preview uses a fixed sample. Your prompt goes to the recap assistant when you play a recap.</span>
      <button type="button" className="primary" disabled={busy || !draft.trim()} onClick={() => { style.save(draft); setDraft(undefined); }}>Save</button>
      <button type="button" disabled={busy} onClick={() => setDraft(style.original)}>Reset</button>
      <button type="button" onClick={() => setDraft(undefined)}>Cancel</button>
    </div>}
  </>;
}
