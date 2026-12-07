import { ConnectError } from '@lazybox/client-core';
import { useState } from 'react';
import type { Collection, CollectionMemberHealth } from '@lazybox/protocol';
import { DeleteWorkspaceDialog } from './DeleteWorkspaceDialog';
import { Icon } from './Icons';
import { useRunner } from './RunnerContext';
import { brokenRepositories, healthHeadline, healthSentence } from './workspace-health';

/**
 * The open workspace's repositories that do not work, under its bar: which
 * one, why in plain words, and the way forward. Repair where the Runner can
 * bring it back (its source clone is gone and the repository is registered
 * again), Delete otherwise, and Details for what Lazybox found.
 */
export function WorkspaceHealthBanner({ workspace, onChanged, onDeleted }: { workspace?: Collection; /** The workspace list should be read again. */ onChanged(): void; onDeleted(): void }) {
  const { api, refresh } = useRunner();
  const [repairing, setRepairing] = useState('');
  const [failure, setFailure] = useState('');
  const [deleting, setDeleting] = useState(false);
  const [details, setDetails] = useState(false);
  const broken = brokenRepositories(workspace);
  if (!workspace || !broken.length) return null;
  const repair = async (entry: CollectionMemberHealth) => {
    setRepairing(entry.member); setFailure('');
    try {
      // The Runner says how (from the repository's branch, or from the base) in its deletion preview.
      const preview = await api.previewWorkspaceDeletion({ collectionId: workspace.id }, { timeoutMs: 30000 });
      const plan = preview.repairs.find(item => item.repository === entry.member);
      if (!plan) { setFailure(`${entry.member} can no longer be repaired here. Delete the workspace, or register its repository again.`); return; }
      await api.repairWorkspaceMember({ collectionId: workspace.id, repository: entry.member, fromBase: plan.fromBase }, { timeoutMs: 60000 });
      refresh(); onChanged();
    } catch (error) { setFailure(`${entry.member}: ${ConnectError.from(error).rawMessage}`); }
    finally { setRepairing(''); }
  };
  const title = broken.length === 1 ? `${broken[0].member} does not work` : `${broken.length} repositories do not work`;
  return <section className="workspace-health-banner" aria-label="Broken repositories">
    <Icon name="alert" size={14}/>
    <div className="workspace-health-body">
      <strong>{title}</strong>
      <ul>{broken.map(entry => <li key={entry.member}>
        <span>{healthSentence(entry)}</span>
        {entry.repairable && <button type="button" disabled={!!repairing} onClick={() => void repair(entry)}>{repairing === entry.member ? 'Repairing…' : `Repair ${entry.member}`}</button>}
      </li>)}</ul>
      {details && <div className="workspace-health-details" role="region" aria-label="Broken repository details">
        {broken.map(entry => <p key={entry.member}><b>{entry.member}</b> · {healthHeadline(entry)}. {entry.repairable
          ? 'Repair attaches its checkout to its repository again and keeps every file in it.'
          : 'Lazybox cannot repair it here: delete the workspace and start again from its branch, or fix the checkout by hand.'}</p>)}
        <p>Until then, its turns are not checkpointed and its agents are told not to work in it.</p>
      </div>}
      {failure && <p className="workspace-health-failure" role="status">{failure}</p>}
    </div>
    <div className="workspace-health-actions">
      <button type="button" aria-expanded={details} onClick={() => setDetails(value => !value)}>{details ? 'Hide details' : 'Details'}</button>
      <button type="button" onClick={() => setDeleting(true)}>Delete workspace…</button>
    </div>
    {deleting && <DeleteWorkspaceDialog workspace={workspace} onClose={() => setDeleting(false)} onDeleted={() => { setDeleting(false); onChanged(); onDeleted(); }}/>}
  </section>;
}
