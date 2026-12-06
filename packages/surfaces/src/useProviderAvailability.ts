import { humanError } from './human-error';
import { useCallback, useEffect, useRef, useState } from 'react';
import type { ProviderAvailability } from '@lazybox/protocol';
import { useRunner } from './RunnerContext';

const REPORT_EVERY_MS = 30 * 60 * 1000;

/**
 * The Runner's provider availability report (GetProviderAvailability): which
 * agents are installed and which subscriptions can take work. Read when
 * mounted, whenever the Runner's profiles change and every half hour, so a
 * window left open offers the models the Runner learned of since (the model
 * catalog, EXTENSIONS.md); `refresh` probes the programs again. A Runner without the RPC (an older one) reports nothing,
 * and the caller falls back to its own choices.
 */
export function useProviderAvailability(enabled = true, checkUpdates = false) {
  const { api, info } = useRunner();
  const [report, setReport] = useState<ProviderAvailability>();
  const [error, setError] = useState('');
  const [checking, setChecking] = useState(false);
  const latest = useRef(0);
  const load = useCallback(async (refresh: boolean, quiet = false) => {
    const call = ++latest.current;
    if (!quiet) setChecking(true);
    try {
      const next = await api.getProviderAvailability({ refresh, checkUpdates });
      if (call === latest.current) { setReport(next); setError(''); }
    } catch (e) {
      if (call === latest.current) setError(humanError(e));
    } finally {
      if (call === latest.current) setChecking(false);
    }
  }, [api, checkUpdates]);
  // Profiles and their states, as Info reports them: a sign-in, a new
  // subscription or a limit reached elsewhere changes what can be used.
  const profiles = (info?.profiles || []).map(p => `${p.id}:${p.availability?.state || ''}:${p.availability?.resetAt || ''}`).join('|');
  useEffect(() => { if (enabled && info) void load(false); }, [enabled, !!info, profiles, load]);
  useEffect(() => {
    if (!enabled || !info) return;
    const timer = setInterval(() => void load(false, true), REPORT_EVERY_MS);
    return () => clearInterval(timer);
  }, [enabled, !!info, load]);
  return { report, error, checking, refresh: () => load(true) };
}
