import { useEffect, useState } from 'react';
import { ConnectError } from '@lazybox/client-core';
import type { MissionPolicy, MissionReviewSubject } from '@lazybox/protocol';
import { useRunner } from './RunnerContext';

/** The policy a new planned mission pins: the built-in one or a file
 * installed in the Runner's policies folder (MISSIONS.md). The value is the
 * policy's digest; empty is the built-in policy. Invalid files are listed,
 * disabled, with the Runner's reason. */
export function MissionPolicyPicker({ value, onChange }: { value: string; onChange(digest: string): void }) {
  const { api } = useRunner();
  const [policies, setPolicies] = useState<MissionPolicy[]>([]);
  const [directory, setDirectory] = useState('');
  const [error, setError] = useState('');
  useEffect(() => {
    const ctrl = new AbortController();
    void api
      .listMissionPolicies({}, { signal: ctrl.signal })
      .then((folder) => {
        setPolicies(folder.policies);
        setDirectory(folder.directory);
        setError('');
      })
      .catch((e) => {
        if (!ctrl.signal.aborted) setError(ConnectError.from(e).rawMessage);
      });
    return () => ctrl.abort();
  }, [api]);
  const chosen = policies.find((p) => (value ? p.digest === value : p.builtin));
  const invalid = policies.filter((p) => p.error);
  return (
    <fieldset className="mission-policy-picker">
      <legend>Policy</legend>
      <label>
        Mission policy
        <select value={value} onChange={(e) => onChange(e.target.value)}>
          {policies
            .filter((p) => !p.error)
            .map((p) => (
              <option key={p.builtin ? '' : p.file} value={p.builtin ? '' : p.digest}>
                {(p.name || p.id) + ' · v' + p.version + (p.builtin ? ' (built-in)' : ' · ' + p.file)}
              </option>
            ))}
          {value && !chosen && <option value={value}>Policy no longer installed</option>}
          {policies.length === 0 && <option value="">Built-in policy</option>}
        </select>
      </label>
      {chosen?.description && <p>{chosen.description}</p>}
      {chosen && (
        <p>
          {chosen.roles.length
            ? 'Consultants: ' + chosen.roles.join(', ')
            : 'One consultant, when you choose a consultant profile'}
        </p>
      )}
      {invalid.length > 0 && (
        <ul aria-label="Invalid policy files">
          {invalid.map((p) => (
            <li key={p.file}>
              {p.file}: {p.error}
            </li>
          ))}
        </ul>
      )}
      {directory && <small>Install policies as .json files in {directory}</small>}
      {error && <p role="alert">{error}</p>}
    </fieldset>
  );
}

/** Each roster seat of the current council round and its state. */
export function CouncilSeats({ council }: { council?: MissionReviewSubject }) {
  if (!council?.seats.length) return null;
  return (
    <ul aria-label="Council seats">
      {council.seats.map((s) => (
        <li key={s.role}>
          {s.role || 'consultant'} · {s.state}
        </li>
      ))}
    </ul>
  );
}
