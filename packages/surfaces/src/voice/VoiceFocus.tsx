import { useRunner } from '../RunnerContext';
import { useWorkspaceCatalog } from '../useWorkspaceCatalog';
import { useRunnerDirectory } from '../RunnerDirectory';
import { useEffect, useState } from 'react';
import type { Collection } from '@lazybox/protocol';
import { activeSpeaker, changeFocus, floorLock, focus, replyLock, subscribe, useFloorValue, workspaceSpeaker } from './voice-floor';

export function VoiceFocus({ collections, runner }: { collections: Collection[]; runner?: string }) {
  const directory = useRunnerDirectory();
  const choices = new Map(collections.map(row => [workspaceSpeaker(runner, row.id, row.name).id, row.name]));
  for (const other of directory?.shown || []) {
    if (!other.state?.info) continue;
    for (const row of other.collections) choices.set(workspaceSpeaker(other.state.info.runnerId, row.id, row.name).id,
      directory?.multi ? other.label + ' · ' + row.name : row.name);
  }
  const selected = useFloorValue(focus);
  const [status, setStatus] = useState('');
  useEffect(() => {
    let live = true, version = 0;
    async function refresh() {
      const sequence = ++version;
      const locks = await navigator.locks?.query();
      if (!live || sequence !== version) return;
      const active = locks?.held?.some(lock => lock.name === floorLock) && activeSpeaker();
      const waiting = locks?.pending?.filter(lock => lock.name === replyLock || lock.name === floorLock).length || 0;
      setStatus([active && 'Speaking with ' + active, waiting && waiting + ' waiting'].filter(Boolean).join(' · '));
    }
    void refresh();
    const unsubscribe = subscribe(refresh);
    const timer = setInterval(refresh, 1500);
    return () => { live = false; clearInterval(timer); unsubscribe(); };
  }, []);
  return <div className="voice-focus"><label>Focus <select aria-label="Voice focus" value={selected} onChange={e => changeFocus(e.target.value)}>
    <option value="">All workspaces</option>
    {selected && !choices.has(selected) && <option value={selected}>Another workspace</option>}
    {Array.from(choices, ([id, name]) => <option key={id} value={id}>{name}</option>)}
  </select></label> {status && <small role="status">{status}</small>}</div>;
}

export function DetachedVoiceFocus() {
  const { api, info } = useRunner();
  const { collections } = useWorkspaceCatalog(api);
  return <VoiceFocus collections={collections} runner={info?.runnerId}/>;
}
