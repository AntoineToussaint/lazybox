import { useEffect, useState } from 'react';
import type { Artifact, Collection } from '@lazybox/protocol';
import type { Reference } from './conductor-model';
import { openArtifact } from './artifact-events';
import { useRunner } from './RunnerContext';

type Evidence = { workspace: Collection; paths: Set<string>; partial: boolean; docs?: Artifact[] };

// Read on demand. A large shared repository can have dozens of worktrees
// and each change listing can start Git processes on the same machine.
export function CoordinationScan({repo, workspaces, close, pin}: {pin(ref:Reference):void; repo:string; workspaces:Collection[]; close():void}) {
  const {api} = useRunner();
  const [scan, start] = useState(0);
  const [rows, show] = useState<Evidence[]>();
  useEffect(() => {
    if (!scan) return;
    const controller = new AbortController();
    const options = {signal:controller.signal,timeoutMs:20000};
    const pending = [...workspaces];
    const results: Evidence[] = [];
    async function worker() {
      while (!controller.signal.aborted && pending.length) {
        const workspace = pending.shift()!;
        const query = {collectionId:workspace.id};
        const [changes, documents] = await Promise.allSettled([
          api.listWorkspaceChanges(query,options),api.listArtifacts(query,options),
        ]);
        const paths = new Set<string>();
        let partial = false;
        for (const member of workspace.members.filter(m => m.spec?.repositoryId === repo)) {
          const diff = changes.status === 'fulfilled' && changes.value.repositories.find(d => d.member === member.spec?.name);
          if (!diff || diff.error || diff.committedError || diff.truncated || diff.committedTruncated) partial = true;
          if (diff) for (const file of [...diff.files,...diff.committed]) {
            if (file.path) paths.add(file.path);
            if (file.originalPath) paths.add(file.originalPath);
          }
        }
        const docs = documents.status === 'fulfilled' ? documents.value.artifacts.filter(a => ['plan','spec','roadmap'].includes(a.kind)) : undefined;
        results.push({workspace, paths, partial, docs});
      }
    }
    void Promise.all([worker(),worker()]).then(() => {
      if (!controller.signal.aborted) show(results.sort((a,b) => a.workspace.name.localeCompare(b.workspace.name)));
    });
    return () => controller.abort();
  },[api, repo, scan]);
  const overlaps = new Map<string,string[]>();
  for (const row of rows || []) for (const path of row.paths) {
    const names = overlaps.get(path) || [];
    names.push(row.workspace.name);
    overlaps.set(path,names);
  }
  const shared = [...overlaps].filter(([,names]) => names.length > 1);
  return <div className="coordination-scan">
    <button type="button" disabled={!!scan && !rows} onClick={() => {show(undefined); start(n => n+1);}}>
      {rows ? 'Scan again' : scan ? 'Checking workspaces…' : 'Check file overlap and existing plans'}
    </button>
    {rows && <div aria-live="polite">
      <strong>{shared.length} shared {shared.length === 1 ? 'path' : 'paths'}</strong>
      <small>Committed since each workspace started and uncommitted. Shared paths may need coordination.</small>
      {rows.some(r => r.partial) && <p>Incomplete file results for {rows.filter(r => r.partial).map(r => r.workspace.name).join(', ')}</p>}
      {shared.slice(0,20).map(([path,names]) => <p key={path}><code>{path}</code> · {names.join(' · ')}</p>)}
      {shared.length > 20 && <small>Showing 20 of {shared.length}</small>}
      {rows.map(({workspace,docs}) => <details key={workspace.id}>
        <summary>{workspace.name} · {docs ? docs.length+' planning documents' : 'Documents unavailable'}</summary>
        {docs?.map(a => <div key={a.id}><button onClick={() => { openArtifact({collectionId:workspace.id,artifactId:a.id}); close(); }}>
          {a.title} · v{a.versions.at(-1)?.number || a.contentVersion} ↗</button>
          <button disabled={!a.versions.length} onClick={() => pin({workspace:workspace.id,id:a.id,version:a.versions.at(-1)!.number})}>Pin revision</button></div>)}
      </details>)}
    </div>}
  </div>;
}

export function useRevisionCheck(reference:Reference | undefined, refresh:string) {
  const { api } = useRunner();
  const [check, save] = useState<{reference:Reference; refresh:string; status:string}>();
  useEffect(() => {
    if (!reference) return;
    const controller = new AbortController();
    const setStatus = (status:string) => save({reference,refresh,status});
    void api.listArtifacts({collectionId:reference.workspace},{signal:controller.signal,timeoutMs:8000}).then(r => {
      if (controller.signal.aborted) return;
      const doc = r.artifacts.find(a => a.id === reference.id);
      const latest = doc?.versions.at(-1)?.number;
      setStatus(!doc || !latest ? 'Pinned revision unavailable' : doc.title + ' · v' + reference.version +
        (latest === reference.version ? ' · Latest at last check' : ' · Now v'+latest+' · Recheck before relying on replies'));
    }, () => { if (!controller.signal.aborted) setStatus('Revision unverified'); });
    return () => controller.abort();
  },[api,reference,refresh]);
  if (!reference) return;
  return check?.reference === reference && check.refresh === refresh ? check.status : 'Checking revision…';
}
