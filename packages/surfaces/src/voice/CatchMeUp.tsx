import { useLayoutEffect, useRef, useState, useSyncExternalStore } from 'react';
import type { ViewStateStore } from '@lazybox/platform';
import { readPreference, writePreference } from '../view-state';
import { RecapAttitude, useRecapAttitude } from './RecapAttitude';
import { useInstalledVoices, VoiceOptions } from './VoiceOptions';
import type { ConversationRecap } from '@lazybox/protocol';
import { useRunner } from '../RunnerContext';
import { Icon } from '../Icons';
import { humanError } from '../human-error';
import type { Speaker } from './voice-floor';
import { dictating, readAloud, subscribeVoicePreferences, synthesizer, useVoicePreferences, workspaceVoice } from './voice-session';
import { recapVoices, speakableText } from './voice-model';

const lengths = { short: '10s', medium: '30s', long: '1 min' } as const;
type Length = keyof typeof lengths;

// Mounted for one visible conversation. No automatic playback or model calls.
export function CatchMeUp({ sessionId, speaker, workspace, store }: { sessionId: string; speaker: Speaker; workspace: string; store?: ViewStateStore }) {
  const { api } = useRunner();
  const voices = useInstalledVoices();
  const preference = 'recap-voice:' + speaker.id;
  const [defaults] = useVoicePreferences(store);
  const choice = useSyncExternalStore(subscribeVoicePreferences, () => readPreference(store, preference));
  const inherited = useSyncExternalStore(subscribeVoicePreferences, () => workspaceVoice(store, workspace)) || defaults.voice;
  // Empty means explicitly follow the workspace. Null means no choice yet.
  const { preferred, options, cloud } = recapVoices(voices, navigator.language, choice ?? '');
  const selected = choice ?? (inherited ? '' : preferred);
  const narrator = selected || inherited;
  const style = useRecapAttitude(store, speaker.id, narrator);
  const workspaceName = inherited.startsWith('openai:') ? 'OpenAI · ' + inherited.slice(7)
    : inherited ? voices.find(v => v.id === inherited)?.name || 'Voice unavailable' : 'System default';
  const cache = useRef<ConversationRecap | undefined>(undefined);
  const current = useRef<AbortController | undefined>(undefined);
  const [active, setActive] = useState<Length | 'sample'>();
  const [script, setScript] = useState('');
  const [error, setError] = useState('');

  useLayoutEffect(() => {
    setScript('');
    setError('');
    return () => current.current?.abort();
  }, [narrator, style.attitude]);
  function stop() {
    current.current?.abort();
    current.current = undefined;
    setActive(undefined);
  }
  async function play(length: Length | 'sample') {
    setError('');
    if (length !== 'sample') setScript('');
    const canSpeak = narrator.startsWith('openai:') || !!synthesizer();
    if (dictating()) return setError('Finish dictating before playing a recap.');
    const control = new AbortController();
    current.current = control;
    setActive(length);
    try {
      if (length === 'sample') {
        if (!canSpeak) return setError('No speech voice is available on this device.');
        const sample = style.sample ?? (voices.find(v => v.id === narrator)?.language.startsWith('fr')
          ? 'Bon retour. Les tests sont terminés. Une décision vous attend.'
          : 'Welcome back. The tests passed, and there’s one decision left for you.');
        await readAloud(sample, narrator, api, undefined, control.signal);
        return;
      }
      const previous = cache.current;
      const next = await api.recapConversation({ sessionId, knownRevision: previous?.revision, rate: defaults.rate, attitude: style.attitude },
        { signal: control.signal, timeoutMs: 95_000 });
      if (control.signal.aborted) return;
      const recap = previous && previous.revision === next.revision ? previous : next;
      const text = speakableText(recap[length], 'full');
      if (!text) throw new Error('No recap available yet.');
      cache.current = recap;
      setScript(text);
      if (!canSpeak) return setError('No speech voice is available on this device.');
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
      <label className="recap-voice"><span>Voice</span>
        <select aria-label="Recap voice" title="Recap voice for this workspace" disabled={!!active} value={selected}
          onChange={e => writePreference(store, preference, e.target.value)}>
          <option value="">Workspace · {workspaceName}</option>
          <VoiceOptions voices={options} selected={selected} cloud={cloud}/>
        </select>
      </label>
      <RecapAttitude key={style.key} style={style} busy={!!active}/>
      {narrator.startsWith('openai:') && <span>OpenAI · sends text · billed</span>}
      {!active && <button type="button" aria-label="Preview recap voice" onClick={() => void play('sample')}>Preview</button>}
      {active && <><span role="status">{active === 'sample' ? 'Previewing…' : script ? 'Reading…' : 'Preparing…'}</span>
        <button type="button" onClick={stop} aria-label={active === 'sample' ? 'Stop preview' : 'Stop recap'}><Icon name="stop" size={12}/>Stop</button></>}
      {script && <button type="button" className="icon-button" aria-label="Hide recap text" onClick={() => setScript('')} disabled={!!active}><Icon name="close" size={13}/></button>}
    </div>
    {script && <p tabIndex={0}>{script}</p>}
    {error && <p role="alert">{error}</p>}
  </section>;
}
