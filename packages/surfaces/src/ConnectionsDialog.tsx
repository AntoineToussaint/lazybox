import { useContext, useEffect, useRef, useState } from 'react';
import { DialogHeader, DraggableDialog } from './DraggableDialog';
import { GitHubAccountActions, GitHubConnect, GitHubMark, useGitHubConnection } from './GitHubConnection';
import { LocalDiscovery } from './LocalDiscovery';
import { RepositoryHostContext } from './repository-host';
import { repositoryCatalog } from './repository-catalog';
import { useRunner } from './RunnerContext';

/**
 * Where repositories come from, in a dialog of its own over whatever asked:
 * the repository picker, or the first-run setup (folders only there: GitHub
 * is a screen of the setup, and a tab of Settings).
 */
export function ConnectionsDialog({ github = true, onRepository, chooseRepositoryFolder, onClose }: {
  github?: boolean; onRepository?(identity: string): void; chooseRepositoryFolder?(): Promise<string | null>; onClose(): void;
}) {
  const [busy, setBusy] = useState(false);
  const dialog = useRef<HTMLDialogElement>(null);
  useEffect(() => { const node = dialog.current; if (node && !node.open) node.showModal(); }, []);
  const title = github ? 'Connections & folders' : 'Local folders';
  return <DraggableDialog ref={dialog} className="connections-dialog" aria-label={title} onCancel={event => { event.preventDefault(); if (!busy) onClose(); }}>
    <DialogHeader><h2>{title}</h2><button type="button" aria-label={`Close ${title}`} disabled={busy} onClick={onClose}>×</button></DialogHeader>
    {github && <GitHubCard/>}
    <LocalDiscovery busy={busy} setBusy={setBusy} onRepository={onRepository} chooseRepositoryFolder={chooseRepositoryFolder}/>
    <footer><button type="button" className="primary" disabled={busy} onClick={onClose}>Done</button></footer>
  </DraggableDialog>;
}

function GitHubCard() {
  const { api } = useRunner(), host = useContext(RepositoryHostContext);
  const github = useGitHubConnection({ openSignIn: host.openSignIn, copySignInCode: host.copySignInCode, onConnectionChange: () => void repositoryCatalog(api).load(true) });
  return <section className="connections-github" aria-label="GitHub connection">
    <div className="connections-github-heading"><GitHubMark size={24}/><div><strong>GitHub</strong>
      <small className={github.connected ? 'github-connected' : ''}>{github.connected ? `Connected as ${github.connection!.login}` : 'Find your repositories. Nothing is cloned until you use one.'}</small></div></div>
    <GitHubConnect github={github}/>
    <GitHubAccountActions github={github}/>
  </section>;
}
