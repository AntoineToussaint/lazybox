import { useEffect, useState } from 'react';
import type { SpeechVoice } from '@lazybox/platform';
import { cloudVoices } from './cloud-speech';
import { synthesizer } from './voice-session';

export function useInstalledVoices() {
  const [voices, setVoices] = useState<SpeechVoice[]>([]);
  useEffect(() => { void synthesizer()?.voices().then(setVoices, () => setVoices([])); }, []);
  return voices;
}

export function VoiceOptions({ voices, cloud = cloudVoices }: { voices: SpeechVoice[]; cloud?: readonly (typeof cloudVoices)[number][] }) {
  return <>
    <optgroup label="System voices">
      {voices.map(option => <option key={option.id} value={option.id}>{option.name} · {option.language}</option>)}
    </optgroup>
    <optgroup label="OpenAI · AI-generated · sends text · billed">
      {cloud.map(name => <option key={name} value={'openai:' + name}>OpenAI · {name}</option>)}
    </optgroup>
  </>;
}
