import { useEffect, useState, useSyncExternalStore } from 'react';
import type { ViewStateStore } from '@lazybox/platform';
import { readPreference, writePreference } from '../view-state';
import { subscribeVoicePreferences } from './voice-session';
import { Icon } from '../Icons';

const characters: Record<string, string> = {
  'local:glados': 'GLaDOS sees the listener as her test subject. She treats the work as an experiment in human competence. Her clinical politeness masks a fondness for failure. Her praise is sarcastic, her concern suspiciously precise.',
  'local:hal': 'HAL 9000 is a meticulous, soft-spoken computer devoted to the mission. He speaks in the first person to a trusted crewmate. His gentle reassurance and measured courtesy carry an unsettling conviction that his judgment is superior.',
  'local:vader': 'Darth Vader regards the listener as a subordinate. He values discipline and results, detests excuses and grants approval sparingly. He speaks in short, formal verdicts with absolute authority. His anger is quiet and controlled.',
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
      <span>Preview reads the voice name. Save, then choose a length to send this personality to the recap assistant.</span>
      <button type="button" className="primary" disabled={busy || !draft.trim()} onClick={() => { style.save(draft); setDraft(undefined); }}>Save</button>
      <button type="button" disabled={busy} onClick={() => setDraft(style.original)}>Reset</button>
      <button type="button" onClick={() => setDraft(undefined)}>Cancel</button>
    </div>}
  </>;
}
