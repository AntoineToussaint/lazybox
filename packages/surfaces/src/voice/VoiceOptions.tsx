import { useEffect, useState } from 'react';
import type { SpeechVoice } from '@lazybox/platform';
import { cloudVoices } from './cloud-speech';
import { synthesizer } from './voice-session';

export function useInstalledVoices() {
  const [voices, setVoices] = useState<SpeechVoice[]>([]);
  useEffect(() => { void synthesizer()?.voices().then(setVoices, () => setVoices([])); }, []);
  return voices;
}

export function VoiceOptions({ voices }: { voices: SpeechVoice[] }) {
  return <>
    <optgroup label="System voices">
      {voices.map(option => <option key={option.id} value={option.id}>{option.name} · {option.language}</option>)}
    </optgroup>
    <optgroup label="OpenAI · AI-generated · sends text · billed">
      {cloudVoices.map(name => <option key={name} value={'openai:' + name}>OpenAI · {name}</option>)}
    </optgroup>
  </>;
}
