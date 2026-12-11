import { useId, useState } from 'react';
import { profileModels, sameModel } from './conversation-model';
import { useProviderAvailability } from './useProviderAvailability';

export function ModelFields({ profile, onModel, provider, model, value, disabled, onChange }: {
  profile: string;
  onModel(model: string): void;
  provider: string;
  model: string;
  value: string;
  disabled: boolean;
  onChange(value: string): void;
}) {
  const supported = provider === 'claude' || provider === 'codex';
  const { report, checking, syncModels } = useProviderAvailability();
  const list = useId();
  const [result, setResult] = useState<{ profile: string; message: string }>();
  const models = profileModels(report, provider, profile);
  const selected = models.find(entry => sameModel(entry, model));
  const levels = selected?.effortLevels?.length
    ? selected.effortLevels
    : [...new Set(models.flatMap(entry => entry.effortLevels || []))];
  // Claude exposes model capabilities after the worker starts. A launch
  // override is still available before then, and the CLI resolves it.
  const choices = levels.length ? levels : ['low', 'medium', 'high', 'xhigh', 'max'];
  return <>
    <label>Model<input aria-label="Model" list={list} placeholder="Provider default" value={model} disabled={disabled} onChange={event => onModel(event.target.value)}/></label>
    <datalist id={list}>{models.map(m => <option key={m.value} value={m.value}>{m.displayName}</option>)}</datalist>
    {supported && <label className="reasoning-effort">Reasoning effort
      <select value={value} disabled={disabled} onChange={event => onChange(event.target.value)}>
        <option value="">Provider default</option>
        {[...new Set([...choices, ...(value ? [value] : [])])].map(level =>
          <option key={level} value={level}>{level}</option>
        )}
      </select>
    </label>}
    <button type="button" disabled={disabled || checking || !profile} title="Check this profile and the approved feed or Lazybox’s public catalog on GitHub" onClick={async () => {
      setResult(undefined);
      setResult({ profile, message: await syncModels(profile) });
    }}>{checking ? 'Checking…' : 'Sync models'}</button>
    {result?.profile === profile && <small role="status">{result.message}</small>}
  </>;
}
