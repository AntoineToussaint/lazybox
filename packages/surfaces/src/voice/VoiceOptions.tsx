import { useEffect, useState } from 'react';
import type { SpeechVoice } from '@lazybox/platform';
import { cloudVoices } from './cloud-speech';
import { synthesizer } from './voice-session';

export function useInstalledVoices() {
  const [voices, setVoices] = useState<SpeechVoice[]>([]);
  useEffect(() => {
    const refresh = () => { void synthesizer()?.voices().then(setVoices, () => setVoices([])); };
    refresh();
    window.addEventListener('focus', refresh);
    return () => window.removeEventListener('focus', refresh);
  }, []);
  return voices;
}

export function VoiceOptions({ voices, selected, cloud = cloudVoices }: { voices: SpeechVoice[]; selected: string; cloud?: readonly (typeof cloudVoices)[number][] }) {
  const packs = voices.filter(v => v.id.startsWith('local:'));
  const system = voices.filter(v => !v.id.startsWith('local:'));
  const missing = selected && !voices.some(v => v.id === selected) && !cloud.some(v => 'openai:' + v === selected);
  return <>
    {missing && <option value={selected} disabled>Voice unavailable</option>}
    {!!packs.length && <optgroup label="On this device">
      {packs.map(v => <option key={v.id} value={v.id}>{v.name} · Local</option>)}
    </optgroup>}
    {!!system.length && <optgroup label="System voices">
      {system.map(v => <option key={v.id} value={v.id}>{v.name} · {v.language}</option>)}
    </optgroup>}
    {!!cloud.length && <optgroup label="OpenAI · AI-generated · sends text · billed">
      {cloud.map(name => <option key={name} value={'openai:' + name}>OpenAI · {name}</option>)}
    </optgroup>}
  </>;
}
