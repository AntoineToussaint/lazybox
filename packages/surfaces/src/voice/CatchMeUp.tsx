import { useLayoutEffect, useRef, useState } from 'react';
import type { ViewStateStore } from '@lazybox/platform';
import { readPreference, writePreference } from '../view-state';
import { useInstalledVoices, VoiceOptions } from './VoiceOptions';
import type { ConversationRecap } from '@lazybox/protocol';
import { useRunner } from '../RunnerContext';
import { Icon } from '../Icons';
import { humanError } from '../human-error';
import type { Speaker } from './voice-floor';
import { currentVoicePreferences, dictating, readAloud, synthesizer } from './voice-session';
import { speakableText } from './voice-model';

const lengths = { short: '10s', medium: '30s', long: '1 min' } as const;
type Length = keyof typeof lengths;

// Mounted for one visible conversation. No automatic playback or model calls.
export function CatchMeUp({ sessionId, speaker, voice, store }: { sessionId: string; speaker: Speaker; voice: string; store?: ViewStateStore }) {
  const { api } = useRunner();
  const voices = useInstalledVoices();
  const preference = 'recap-voice:' + speaker.id;
  const [choice, setChoice] = useState(() => readPreference(store, preference));
  // Only upgrade an unconfigured default. Never opt someone into cloud speech.
  const language = navigator.language.split('-')[0];
  const premium = !voice && !currentVoicePreferences().voice && voices.find(v =>
    v.language.split('-')[0] === language && v.name.endsWith(' (Premium)'));
  const selected = choice ?? (premium ? premium.id : '');
  const cache = useRef<ConversationRecap | undefined>(undefined);
  const current = useRef<AbortController | undefined>(undefined);
  const [active, setActive] = useState<Length | 'sample'>();
  const [script, setScript] = useState('');
  const [error, setError] = useState('');

  useLayoutEffect(() => () => current.current?.abort(), []);
  function stop() {
    current.current?.abort();
    current.current = undefined;
    setActive(undefined);
  }
  async function play(length: Length | 'sample') {
    setError('');
    if (length !== 'sample') setScript('');
    const { rate, voice: defaultVoice } = currentVoicePreferences();
    const narrator = selected || voice || defaultVoice;
    if (!narrator.startsWith('openai:') && !synthesizer()) return setError('No speech voice is available on this device.');
    if (dictating()) return setError('Finish dictating before playing a recap.');
    const control = new AbortController();
    current.current = control;
    setActive(length);
    try {
      if (length === 'sample') {
        const sample = voices.find(v => v.id === narrator)?.language.startsWith('fr')
          ? 'Bon retour. Les tests sont terminés. Il reste une décision à prendre.'
          : 'Welcome back. The tests passed, and there’s one decision left for you.';
        await readAloud(sample, narrator, api, undefined, control.signal);
        return;
      }
      const previous = cache.current;
      const next = await api.recapConversation({ sessionId, knownRevision: previous?.revision, rate },
        { signal: control.signal, timeoutMs: 95_000 });
      if (control.signal.aborted) return;
      const recap = previous && previous.revision === next.revision ? previous : next;
      const text = speakableText(recap[length], 'full');
      if (!text) throw new Error('No recap available yet.');
      cache.current = recap;
      setScript(text);
      await readAloud(text, narrator, api, speaker, control.signal);
    } catch (e) {
      if (!control.signal.aborted) setError(humanError(e));
    } finally {
      if (current.current === control) {
        current.current = undefined;
        setActive(undefined);
      }
    }
  }

  return <section className="voice-recap" aria-label="Catch Me Up">
    <div className="recap-actions">
      <strong><Icon name="waveform" size={16}/>Catch Me Up</strong>
      {(Object.keys(lengths) as Length[]).map(length => <button key={length} type="button"
        aria-label={`Play ${lengths[length]} recap`} disabled={!!active} data-active={active === length}
        onClick={() => void play(length)}><Icon name="play" size={11}/>{lengths[length]}</button>)}
      <select aria-label="Recap voice" title="Recap voice" disabled={!!active} value={selected}
        onChange={e => { setChoice(e.target.value); writePreference(store, preference, e.target.value); setError(''); }}>
        <option value="">Workspace voice</option>
        {selected && !selected.startsWith('openai:') && !voices.some(v => v.id === selected) &&
          <option value={selected} disabled>Voice unavailable</option>}
        <VoiceOptions voices={voices}/>
      </select>
      {!active && <button type="button" aria-label="Preview recap voice" onClick={() => void play('sample')}>Preview</button>}
      {active && <><span role="status">{active === 'sample' ? 'Previewing…' : script ? 'Reading…' : 'Preparing…'}</span>
        <button type="button" onClick={stop} aria-label="Stop recap"><Icon name="stop" size={12}/>Stop</button></>}
      {script && <button type="button" className="icon-button" aria-label="Hide recap text" onClick={() => setScript('')} disabled={!!active}><Icon name="close" size={13}/></button>}
    </div>
    {script && <p tabIndex={0}>{script}</p>}
    {error && <p role="alert">{error}</p>}
  </section>;
}
