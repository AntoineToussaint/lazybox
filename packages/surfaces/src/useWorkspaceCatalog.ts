import { useEffect, useMemo, useState } from 'react';
import type { RunnerClient } from '@lazybox/client-core';
import type { Collection } from '@lazybox/protocol';
import { refreshFailure } from './human-error';

/** The Runner's workspaces, polled while the window is open. */
export function useWorkspaceCatalog(api: RunnerClient) {
  const [allCollections, setCollections] = useState<Collection[]>([]), [catalogError, setCatalogError] = useState(''), [revision, setRevision] = useState(0);
  // Whether this window has heard the Runner's list at all: until then there is
  // nothing to show, which is not the same as having no workspaces.
  const [catalogLoaded, setCatalogLoaded] = useState(false);
  useEffect(() => {
    const control = new AbortController(); let updating = false;
    // One late answer under load is no outage: the list stays as it is and
    // nothing is said until the refresh has kept failing (human-error.ts).
    let failingSince: number | undefined;
    const update = async () => {
      if (updating) return; updating = true;
      const sentAt = Date.now();
      // Bounded: a request stuck on a Runner that is going away must not stop
      // this poll from reaching its successor.
      try { const result = await api.listCollections({}, { signal: control.signal, timeoutMs: 10000 }); if (!control.signal.aborted) { failingSince = undefined; setCollections(result.collections); setCatalogLoaded(true); setCatalogError(''); } }
      catch (error) {
        if (control.signal.aborted) return;
        const failure = refreshFailure(failingSince, sentAt, Date.now(), error);
        failingSince = failure.failingSince;
        if (failure.shown !== undefined) setCatalogError(failure.shown);
      }
      finally { updating = false; }
    };
    void update(); const timer = setInterval(() => void update(), 3000);
    return () => { control.abort(); clearInterval(timer); };
  }, [api, revision]);
  const refreshCatalog = () => setRevision(value => value + 1);
  // Mission tasks have their own list, but can still open in a workspace window.
  const collections = useMemo(() => allCollections.filter(c => !c.missionId), [allCollections]);
  return { collections, allCollections, catalogError, catalogLoaded, refreshCatalog };
}
