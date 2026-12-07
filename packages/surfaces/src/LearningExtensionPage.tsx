import { humanError } from './human-error';
import { useEffect, useState } from 'react';
import type { CloneProfile, Collection, Extension } from '@lazybox/protocol';
import { ArtifactPage } from './ArtifactPage';
import { CloneInterview } from './CloneInterview';

import { extensionHasGrant } from './extension-grants';
import { useRunner } from './RunnerContext';
import { useArtifacts } from './useArtifacts';
import './learning-extension.css';

function LoadError({ error, retry }: { error: string; retry(): void }) {
  return <div role="alert">{error} <button type="button" onClick={retry}>Retry</button></div>;
}

function CloneLearning() {
  const { api } = useRunner();
  const [profile, setProfile] = useState<CloneProfile>();
  const [error, setError] = useState('');
  const [revision, setRevision] = useState(0);
  const [teaching, setTeaching] = useState(false);
  useEffect(() => {
    const controller = new AbortController();
    setProfile(undefined);
    setError('');
    api.getCloneProfile({}, { signal: controller.signal, timeoutMs: 10000 }).then(value => {
      if (!controller.signal.aborted) setProfile(value);
    }, reason => { if (!controller.signal.aborted) setError(humanError(reason)); });
    return () => controller.abort();
  }, [api, revision]);
  const reload = () => setRevision(value => value + 1);
  const preferences = [['Code style', profile?.style], ['Verification', profile?.testing], ['Decisions to ask about', profile?.askWhen]].filter(([, value]) => value);
  const about = profile?.aboutYou;
  const personal = [['Background', about?.background], ['Strengths', about?.strengths], ['Growing in', about?.growing],
    ['Communication', about?.communication], ['Expertise', about?.expertise.map(item => item.area + ' (' + item.level + ')').join(', ')]].filter(([, value]) => value);
  return <section className="learning-extension" aria-label="Clone Me preferences">
    <div className="learning-extension-heading"><h3>Working preferences</h3><button type="button" onClick={() => setTeaching(true)}>Teach Clone Me</button></div>
    {error ? <LoadError error={error} retry={reload}/> : !profile ? <p role="status">Loading preferences…</p> : <>
      {preferences.length ? <dl className="learning-extension-facts">{preferences.map(([label, value]) => <div key={label}><dt>{label}</dt><dd>{value}</dd></div>)}</dl> : <p>Teach Clone Me how you write code, verify changes, and decide when an agent should ask you.</p>}
      {personal.length > 0 && <details><summary>About you</summary><dl className="learning-extension-facts">{personal.map(([label, value]) => <div key={label}><dt>{label}</dt><dd>{value}</dd></div>)}</dl></details>}
      <h3>Remembered answers</h3>
      {profile.rememberedAnswers.length ? <dl className="learning-extension-facts">{profile.rememberedAnswers.map(item => <div key={item.id}><dt>{item.question}</dt><dd>{item.answer}</dd><dd className="learning-extension-meta">{item.workspace}</dd></div>)}</dl> : <p>Answers you choose to remember in a workspace appear here.</p>}
    </>}
    {teaching && <CloneInterview onClose={() => { setTeaching(false); reload(); }}/>}
  </section>;
}

function ArchiveReviews({ workspace }: { workspace: Collection }) {
  const { artifacts, retired, loaded, error, reload } = useArtifacts(workspace.id);
  const [selected, setSelected] = useState('');
  const items = (workspace.state === 'deleted' ? [...artifacts, ...retired] : artifacts)
    .filter(item => item.kind === 'report' && /^archive-[a-f0-9]{64}$/.test(item.id));
  const review = items.find(item => item.id === selected);
  if (error) return <LoadError error={error} retry={reload}/>;
  if (!loaded) return <p role="status">Loading reviews…</p>;
  if (!items.length) return <p>Archive a conversation or workspace, or choose Review for lessons, to review it for reusable lessons. Each review is listed here, including one that found no new lesson.</p>;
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
  if (!extensionHasGrant(extension, clone ? 'answer:preferences' : 'review:archives')) return <p className="learning-extension">Enable {extension.name} to {clone ? 'review and teach working preferences' : 'browse archive reviews'}.</p>;
  return clone ? <CloneLearning/> : <CompoundLearning collectionId={collectionId}/>;
}
