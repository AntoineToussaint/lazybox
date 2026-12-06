import { ConnectError } from '@lazybox/client-core';
import { useEffect, useState } from 'react';
import type { Collection, WorkspaceDeletionPreview, WorkspaceMemberRepair } from '@lazybox/protocol';
import { ConfirmCheckbox, ConfirmDialog, ConfirmWarning } from './ConfirmDialog';
import { OwnershipPanel } from './OwnershipPanel';
import { announceDeletion } from './PendingDeletions';
import { useRunner } from './RunnerContext';

export function DeleteWorkspaceDialog({ workspace, onClose, onDeleted }: {
  workspace: Collection; onClose(): void; onDeleted(): void;
}) {
  const { api, refresh } = useRunner();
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
  const repair = async (item: WorkspaceMemberRepair) => {
    setRepairing(item.repository); setRepairError('');
    try {
      await api.repairWorkspaceMember({ collectionId: workspace.id, repository: item.repository, fromBase: item.fromBase }, { timeoutMs: 60000 });
      setRepaired(count => count + 1); refresh();
    } catch (failure) { setRepairError(`${item.repository}: ${ConnectError.from(failure).rawMessage}`); }
    finally { setRepairing(''); }
  };
  useEffect(() => {
    const control = new AbortController();
    setPreview(undefined); setError('');
    void api.previewWorkspaceDeletion({ collectionId: workspace.id }, { signal: control.signal })
      .then(setPreview, error => { if (!control.signal.aborted) setError(ConnectError.from(error).rawMessage); });
    return () => control.abort();
  }, [api, workspace.id, settled, repaired]);
  const active = preview?.activeSessionIds.length || 0;
  const dirty = !!preview && (preview.dirtyRepositories.length > 0 || preview.filesOutsideRepositories);
  // The one thing that blocks deletion outright: processes a previous Lazybox
  // left here that nothing confirms stopped. The panel says which, and settles it.
  const unconfirmed = !!preview?.blocked && !settled;
  const canDelete = !!preview && !preview.blocked && (!dirty || discard) && (!active || stop);
  const consents = [
    ...(preview?.supportsKeepArtifacts ? [{ checked: deleteArtifacts, onChange: setDeleteArtifacts }] : []),
    ...(active ? [{ checked: stop, onChange: setStop }] : []),
    ...(!unconfirmed && dirty ? [{ checked: discard, onChange: setDiscard }] : []),
  ];
  return <ConfirmDialog title="Delete workspace?" label="Delete workspace" closeLabel="Cancel workspace deletion"
    subject={workspace.name} subjectMeta={`${workspace.members.length} ${workspace.members.length === 1 ? 'repository' : 'repositories'}`}
    kept="Source repositories, branches, saved conversations and subscriptions are kept."
    status={!preview && !error ? 'Checking files and running sessions…' : undefined} error={error || (settled && preview?.blocked) || undefined}
    details={busy => <>
      {preview && (preview.supportsKeepArtifacts
        ? <div><ConfirmCheckbox label="Permanently delete workspace artifacts and all their versions" checked={deleteArtifacts} disabled={busy} onChange={setDeleteArtifacts}/>
          <p>{deleteArtifacts ? 'Artifacts will be removed when the five-minute undo period ends.' : 'Keep artifacts and their version history in Artifacts → All workspaces.'}</p></div>
        : <p>This Runner deletes workspace artifacts. Update the Runner to keep them.</p>)}
      {unconfirmed && <OwnershipPanel target={{ collectionId: workspace.id }} what="Deleting this workspace waits" onSettled={() => setSettled(true)}/>}
      {!!active && <ConfirmWarning title={`${active} running ${active === 1 ? 'session' : 'sessions'}`}>
        <p>When the five minutes end, deletion will stop {active === 1 ? 'this session' : 'these sessions'} and their owned commands.</p>
        <ConfirmCheckbox label={`Stop ${active} active ${active === 1 ? 'session' : 'sessions'} and their owned commands`} checked={stop} disabled={busy} onChange={setStop}/>
      </ConfirmWarning>}
      {!unconfirmed && !!preview?.repairs.length && <ConfirmWarning title="Repair instead of deleting">
        <ul className="workspace-repairs">{preview.repairs.map(item => <li key={item.repository}>
          <span>{item.reason}</span>
          <button type="button" disabled={busy || !!repairing} onClick={() => void repair(item)}>
            {repairing === item.repository ? 'Repairing…' : item.fromBase ? `Repair ${item.repository} from the base` : `Repair ${item.repository}`}
          </button>
        </li>)}</ul>
        {repairError && <p role="alert">{repairError}</p>}
      </ConfirmWarning>}
      {!unconfirmed && dirty && <ConfirmWarning title="Workspace contents will be discarded">
        {preview!.discardReasons.length > 0
          ? <ul>{preview!.discardReasons.map(reason => <li key={reason}>{reason}</li>)}</ul>
          : preview!.dirtyRepositories.length > 0 && <p>Local files or Git state in {preview!.dirtyRepositories.join(', ')}. This Runner does not report which kind.</p>}
        {preview!.filesOutsideRepositories && <p>Files also exist at the workspace root outside the repositories.</p>}
        <ConfirmCheckbox label="Discard these workspace files permanently" checked={discard} disabled={busy} onChange={setDiscard}/>
      </ConfirmWarning>}
    </>}
    consents={consents} canConfirm={canDelete} confirm="Delete workspace" working="Deleting…" onClose={onClose}
    onConfirm={async () => {
      const entry = await api.scheduleDeletion({ target: { case: 'workspace', value: {
        collectionId: workspace.id, confirmName: workspace.name, discardChanges: discard, stopSessions: stop, keepArtifacts: !!preview?.supportsKeepArtifacts && !deleteArtifacts,
      } } }, { timeoutMs: 120000 });
      announceDeletion(entry, async () => { await api.undoDeletion({ id: entry.id }); refresh(); });
      refresh();
      onDeleted();
    }}>
    The workspace moves to Recently deleted for five minutes. Then Lazybox permanently removes the workspace folder and everything inside it.
  </ConfirmDialog>;
}
