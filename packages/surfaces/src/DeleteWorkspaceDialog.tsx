import { ConnectError } from '@lazybox/client-core';
import { useEffect, useState } from 'react';
import type { Collection, RepositoryRevival, RevivedMember, WorkspaceDeletionPreview, WorkspaceMemberRepair } from '@lazybox/protocol';
import { ConfirmCheckbox, ConfirmDialog, ConfirmWarning } from './ConfirmDialog';
import { OwnershipPanel } from './OwnershipPanel';
import { announceDeletion } from './PendingDeletions';
import { useRunner } from './RunnerContext';
import { useLessonOffer } from './useLessonReviews';

/** What one workspace got back when its repository was cloned again. */
export function revivedText(member: RevivedMember, source: string): string {
  const changes = `${member.changes} uncommitted ${member.changes === 1 ? 'change' : 'changes'}`;
  if (member.skipped) return `${member.workspace}: not re-attached. ${member.skipped}`;
  if (member.fromBase) return `${member.workspace}: ${member.branch} was never pushed; recreated at the workspace's base with ${changes}.`;
  const from = /github\.com/.test(source) ? 'GitHub' : source;
  return `${member.workspace}: ${member.branch} restored from ${from}, ${changes} kept.`;
}

export function DeleteWorkspaceDialog({ workspace, offerReview = true, onClose, onDeleted }: {
  workspace: Collection;
  /** Offer Compound Engineering's review first, while it is on; not where deleting is that review's finish. */
  offerReview?: boolean;
  onClose(): void; onDeleted(): void;
}) {
  const { api, refresh } = useRunner();
  const review = useLessonOffer({ collectionId: workspace.id }, 'delete_workspace', onClose, offerReview && workspace.state === 'ready');
  const [preview, setPreview] = useState<WorkspaceDeletionPreview>();
  const [error, setError] = useState('');
  const [discard, setDiscard] = useState(false);
  const [deleteArtifacts, setDeleteArtifacts] = useState(false);
  const [stop, setStop] = useState(false);
  // Checked again once what a previous Lazybox left here is settled; the panel
  // is not shown a second time (a block that remains is then an error).
  const [settled, setSettled] = useState(false);
  // A repository whose source copy is gone can often be repaired instead of deleted.
  const [repaired, setRepaired] = useState(0);
  const [repairing, setRepairing] = useState('');
  const [repairError, setRepairError] = useState('');
  // A repository with no copy left is cloned again; what each workspace using
  // it got back is reported (revival), and unpushed branches wait for consent.
  const [revival, setRevival] = useState<{ repository: string; result: RepositoryRevival }>();
  const repair = async (item: Pick<WorkspaceMemberRepair, 'repository' | 'fromBase' | 'reclone'>, fromBase = item.fromBase) => {
    setRepairing(item.repository); setRepairError('');
    try {
      if (item.reclone) {
        const result = await api.reviveWorkspaceRepository({ collectionId: workspace.id, repository: item.repository, fromBase }, { timeoutMs: 600000 });
        setRevival({ repository: item.repository, result });
      } else {
        await api.repairWorkspaceMember({ collectionId: workspace.id, repository: item.repository, fromBase: item.fromBase }, { timeoutMs: 60000 });
      }
      setRepaired(count => count + 1); refresh();
    } catch (failure) { setRepairError(`${item.repository}: ${ConnectError.from(failure).rawMessage}`); }
    finally { setRepairing(''); }
  };
  const waiting = revival?.result.members.filter(member => member.skipped && member.fromBase) || [];
  useEffect(() => {
    const control = new AbortController();
    setPreview(undefined); setError('');
    setDeleteArtifacts(false); setDiscard(false); setStop(false);
    void api.previewWorkspaceDeletion({ collectionId: workspace.id }, { signal: control.signal })
      .then(setPreview, error => { if (!control.signal.aborted) setError(ConnectError.from(error).rawMessage); });
    return () => control.abort();
  }, [api, workspace.id, settled, repaired]);
  const hasArtifacts = preview?.artifactCount !== 0;
  const offersArtifactDeletion = !!preview?.supportsKeepArtifacts && hasArtifacts;
  // Older Runners and mixed workspaces have no per-repository flag. Match
  // only a complete reason paired with its repository, never a substring.
  const repositories = preview?.dirtyRepositories ?? [];
  const reasons = preview?.discardReasons ?? [];
  const ignored = preview?.onlyIgnoredFiles ? repositories : repositories.filter((name, index) =>
    reasons.length === repositories.length && reasons[index] === `${name}: Git-ignored files.`);
  const risks = reasons.filter((_, index) => !ignored.includes(repositories[index]));
  const hasRisk = !!preview?.filesOutsideRepositories || repositories.length > ignored.length || risks.length > 0;
  const discardConsent = (busy: boolean) => <ConfirmCheckbox label="Discard these workspace files permanently" checked={discard} disabled={busy} onChange={setDiscard}/>;
  const active = preview?.activeSessionIds.length || 0;
  const dirty = !!preview && (preview.dirtyRepositories.length > 0 || preview.filesOutsideRepositories);
  // The one thing that blocks deletion outright: processes a previous Lazybox
  // left here that nothing confirms stopped. The panel says which, and settles it.
  const unconfirmed = !!preview?.blocked && !settled;
  const canDelete = !!preview && !preview.blocked && (!dirty || discard) && (!active || stop);
  const consents = [
    ...(active ? [{ checked: stop, onChange: setStop }] : []),
    ...(!unconfirmed && dirty ? [{ checked: discard, onChange: setDiscard }] : []),
  ];
  return <ConfirmDialog title="Delete workspace?" label="Delete workspace" closeLabel="Cancel workspace deletion"
    subject={workspace.name} subjectMeta={`${workspace.members.length} ${workspace.members.length === 1 ? 'repository' : 'repositories'}`}
    kept="Source repositories, branches, saved conversations and subscriptions are kept."
    status={!preview && !error ? 'Checking files and running sessions…' : undefined} error={error || (settled && preview?.blocked) || undefined}
    details={busy => <>
      {preview && hasArtifacts && (offersArtifactDeletion
        ? <div className="workspace-artifact-choice"><ConfirmCheckbox label="Permanently delete workspace artifacts and all their versions" checked={deleteArtifacts} disabled={busy} onChange={setDeleteArtifacts}/>
          <p>Optional. {preview.artifactCount !== undefined && `${preview.artifactCount} ${preview.artifactCount === 1 ? 'artifact' : 'artifacts'} in this workspace. `}{deleteArtifacts ? 'Artifacts will be removed when the one-minute undo period ends.' : 'Keep artifacts and their version history in Artifacts → All workspaces.'}{consents.length > 0 && ' “Check all” leaves this choice unchanged.'}</p></div>
        : <p>This Runner deletes workspace artifacts. Update the Runner to keep them.</p>)}
      {unconfirmed && <OwnershipPanel target={{ collectionId: workspace.id }} what="Deleting this workspace waits" onSettled={() => setSettled(true)}/>}
      {!!active && <ConfirmWarning title={`${active} running ${active === 1 ? 'session' : 'sessions'}`}>
        <p>{active === 1 ? 'This session and its commands' : 'These sessions and their commands'} will stop when the one-minute undo period ends.</p>
        <ConfirmCheckbox label={`Stop ${active} active ${active === 1 ? 'session and its commands' : 'sessions and their commands'}`} checked={stop} disabled={busy} onChange={setStop}/>
      </ConfirmWarning>}
      {!unconfirmed && !!preview?.repairs.length && <ConfirmWarning title="Repair instead of deleting">
        <ul className="workspace-repairs">{preview.repairs.map(item => <li key={item.repository}>
          <span>{item.reason}</span>
          <button type="button" disabled={busy || !!repairing} onClick={() => void repair(item)}>
            {repairing === item.repository ? (item.reclone ? 'Cloning…' : 'Repairing…') : item.reclone ? `Clone ${item.repository} again` : item.fromBase ? `Repair ${item.repository} from the base` : `Repair ${item.repository}`}
          </button>
        </li>)}</ul>
        {repairError && <p role="alert">{repairError}</p>}
      </ConfirmWarning>}
      {revival && <ConfirmWarning title={revival.result.cloned ? `${revival.result.repository} cloned again` : `${revival.result.repository} is back`}>
        <ul className="workspace-revival">{revival.result.members.map(member => <li key={`${member.collectionId}/${member.repository}`}>
          {revivedText(member, revival.result.source)}
        </li>)}</ul>
        {waiting.length > 0 && <button type="button" disabled={!!repairing} onClick={() => void repair({ repository: revival.repository, fromBase: true, reclone: true })}>
          {repairing ? 'Re-attaching…' : `Start ${waiting.length === 1 ? 'the unpushed branch' : `the ${waiting.length} unpushed branches`} again at the base`}
        </button>}
      </ConfirmWarning>}
      {!unconfirmed && ignored.length > 0 && <ConfirmWarning tone="info" title={preview?.onlyIgnoredFiles ? 'Only Git-ignored files will be discarded' : 'Git-ignored files'}>
        <p>Git cannot restore ignored files in {ignored.join(', ')}. Check for local settings such as <code>.env</code> before deleting.</p>
        {!preview?.onlyIgnoredFiles && <p>Older Runners may skip the Git history check. Check for unsaved commits before deleting.</p>}
        {!hasRisk && discardConsent(busy)}
      </ConfirmWarning>}
      {!unconfirmed && dirty && hasRisk && <ConfirmWarning tone="danger" title="Workspace contents will be discarded">
        {risks.length > 0
          ? <ul>{risks.map(reason => <li key={reason}>{reason}</li>)}</ul>
          : repositories.length > ignored.length && <p>Local files or Git state in {repositories.join(', ')}. This Runner does not report which kind.</p>}
        {preview?.filesOutsideRepositories && <p>Files also exist at the workspace root outside the repositories.</p>}
        {discardConsent(busy)}
      </ConfirmWarning>}
    </>}
    consents={consents} hasOptionalChoice={offersArtifactDeletion} canConfirm={canDelete} confirm="Delete workspace" working="Deleting…" onClose={onClose} option={review}
    onConfirm={async () => {
      const entry = await api.scheduleDeletion({ target: { case: 'workspace', value: {
        collectionId: workspace.id, confirmName: workspace.name, discardChanges: discard, stopSessions: stop, keepArtifacts: !!preview?.supportsKeepArtifacts && (!hasArtifacts || !deleteArtifacts),
      } } }, { timeoutMs: 120000 });
      announceDeletion(entry, async () => { await api.undoDeletion({ id: entry.id }); refresh(); });
      refresh();
      onDeleted();
    }}>
    The workspace moves to Recently deleted for one minute. Then Lazybox permanently removes the workspace folder and everything inside it.
  </ConfirmDialog>;
}
