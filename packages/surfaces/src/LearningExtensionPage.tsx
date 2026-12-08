import { humanError } from './human-error';
import { useEffect, useState } from 'react';
import type { Collection, Extension } from '@lazybox/protocol';
import { ArtifactPage } from './ArtifactPage';
import { KnowMePage } from './KnowMePage';

import { extensionHasGrant } from './extension-grants';
import { useRunner } from './RunnerContext';
import { useArtifacts } from './useArtifacts';
import './learning-extension.css';

function LoadError({ error, retry }: { error: string; retry(): void }) {
  return <div role="alert">{error} <button type="button" onClick={retry}>Retry</button></div>;
}

function ArchiveReviews({ workspace }: { workspace: Collection }) {
  const { artifacts, retired, loaded, error, reload } = useArtifacts(workspace.id);
  const [selected, setSelected] = useState('');
  const items = (workspace.state === 'deleted' ? [...artifacts, ...retired] : artifacts)
    .filter(item => item.kind === 'report' && /^archive-[a-f0-9]{64}$/.test(item.id));
  const review = items.find(item => item.id === selected);
  if (error) return <LoadError error={error} retry={reload}/>;
  if (!loaded) return <p role="status">Loading reviews…</p>;
  if (!items.length) return <p>Archive a conversation or workspace, or choose Compound Engineering Session, to review it for reusable lessons. Each review is listed here, including one that found no new lesson.</p>;
  if (review) return <>
    <button type="button" onClick={() => setSelected('')}>Back to archive reviews</button>
    <div className="learning-extension-reader"><ArtifactPage collectionId={workspace.id} artifactId={review.id} summary={review} collection={workspace} onDeleted={() => setSelected('')}/></div>
  </>;
  return <ul>{items.map(item => <li key={item.id}>
    <button type="button" onClick={() => setSelected(item.id)}>{item.title}</button>
    <span className="learning-extension-meta">{{ failure: 'Review failed', started: 'Review in progress' }[item.versions.at(-1)?.source?.turnId || ''] || (item.versions.at(-1)?.schema === 'lessons.v1' ? 'Review result' : 'Review proposal')} · {new Date(Number(item.updatedAtUnixMillis)).toLocaleString()}</span>
  </li>)}</ul>;
}

function CompoundLearning({ collectionId }: { collectionId: string }) {
  const { api } = useRunner();
  const [workspaces, setWorkspaces] = useState<Collection[]>();
  const [selection, setSelection] = useState(collectionId);
  const [error, setError] = useState('');
  const [revision, setRevision] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    setError('');
    setWorkspaces(undefined);
    api.listCollections({ includeRetainedArtifactWorkspaces: true }, { signal: controller.signal, timeoutMs: 10000 }).then(value => {
      if (!controller.signal.aborted) setWorkspaces(value.collections);
    }, reason => { if (!controller.signal.aborted) setError(humanError(reason)); });
    return () => controller.abort();
  }, [api, revision]);
  const workspace = workspaces?.find(item => item.id === selection) ?? workspaces?.[0];
  return <section className="learning-extension" aria-label="Lessons reviews"><h3>Reviews</h3>
    <p>Decide on each proposed lesson in Settings → Learning, where they are gathered from every workspace.</p>
    {error ? <LoadError error={error} retry={() => setRevision(value => value + 1)}/> : !workspaces ? <p role="status">Loading workspaces…</p> : !workspace ? <p>Archive reviews appear here once you have a workspace.</p> : <>
      <label>Workspace <select value={workspace.id} onChange={event => setSelection(event.target.value)}>{workspaces.map(item => <option key={item.id} value={item.id}>{item.name}{item.state === 'deleted' ? ' (deleted workspace)' : ''}</option>)}</select></label>
      <ArchiveReviews key={workspace.id} workspace={workspace}/>
    </>}
  </section>;
}

export function LearningExtensionPage({ extension, collectionId = '' }: { extension: Extension; collectionId?: string }) {
  const clone = extension.id === 'clone-me';
  if (!clone && extension.id !== 'compound-engineering') return null;
  if (!extensionHasGrant(extension, clone ? 'answer:preferences' : 'review:archives')) return <p className="learning-extension">Enable {clone ? 'Know Me' : extension.name} to {clone ? 'tell your agents who you are and how you work' : 'browse archive reviews'}.</p>;
  return clone ? <KnowMePage/> : <CompoundLearning collectionId={collectionId}/>;
}
