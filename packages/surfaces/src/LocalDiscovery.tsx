import { useContext, useLayoutEffect, useRef, useState } from 'react';
import { humanError } from './human-error';
import { useRunner } from './RunnerContext';
import { useRepositoryCatalog } from './repository-catalog';
import { RepositoryHostContext } from './repository-host';
import { scanFolders } from './repository-model';
import { isMac } from './workbench';

/** Finds the repositories already in a folder, and offers to make a plain folder one. */
export function LocalDiscovery({ busy, setBusy, onRepository, chooseRepositoryFolder }: {
  busy: boolean; setBusy(value: boolean): void;
  /** A plain folder became this repository. */
  onRepository?(identity: string): void;
  chooseRepositoryFolder?(): Promise<string | null>;
}) {
  const { api } = useRunner(), host = useContext(RepositoryHostContext);
  const { reload } = useRepositoryCatalog(api);
  const [localPath, setLocalPath] = useState('');
  // The picker can re-render with a new selection while Git is working.
  const repositoryAdded = useRef(onRepository);
  useLayoutEffect(() => { repositoryAdded.current = onRepository; }, [onRepository]);
  const [error, setError] = useState('');
  // Folders the last search could not search, each named: kept apart from
  // an action's error, so tracking another folder does not hide them.
  const [scanError, setScanError] = useState('');
  const [found, setFound] = useState('');
  // Chosen folders with no Git repository in them: Lazybox offers to make each one.
  const [plainFolders, setPlainFolders] = useState<string[]>([]);
  // The folder being made a repository now, if any.
  const [tracking, setTracking] = useState('');
  const choose = chooseRepositoryFolder || host.chooseRepositoryFolder;
  // The desktop picker takes several folders at once (⌘- or Shift-click).
  const chooseMany = host.chooseRepositoryFolders;
  const picks = !!(chooseMany || choose);
  const scan = async () => {
    setBusy(true); setError(''); setFound('');
    try {
      const paths = chooseMany ? await chooseMany() : choose ? [await choose()].filter((p): p is string => !!p) : [localPath.trim()];
      // Cancelled: the folders still waiting to be tracked stay offered.
      if (!paths.some(Boolean)) return;
      setScanError('');
      const { plain, failed } = await scanFolders(paths, async path => (await api.scanRepositoryRoot({ path }, { timeoutMs: 75000 })).roots);
      // What the search found is shown before the list reloads, so a failed reload hides none of it.
      setPlainFolders(plain);
      if (failed.length) setScanError(failed.map(f => paths.length > 1 ? `${f.path}: ${humanError(f.error)}` : humanError(f.error)).join(' · '));
      // A typed folder that could not be searched stays in the box, to correct it.
      if (failed.length < paths.length) setLocalPath('');
      await reload();
      if (plain.length + failed.length < paths.length) setFound('Done. The repositories found are in your list.');
    } catch (error) { setError(humanError(error)); }
    finally { setBusy(false); }
  };
  const notNow = (folder: string) => setPlainFolders(folders => folders.filter(f => f !== folder));
  // The person agreed: make the folder a Git repository (a first commit of
  // its files, in place), register it, and choose it.
  const makeRepository = async (folder: string) => {
    setBusy(true); setTracking(folder); setError('');
    try {
      const { repository } = await api.addLocalRepository({ path: folder, name: '', makeRepository: true }, { timeoutMs: 180000 });
      notNow(folder);
      if (repository?.gitIdentity) repositoryAdded.current?.(repository.gitIdentity);
      setFound('Tracked with Git and added to your list.');
      await reload(true);
    } catch (error) { setError(humanError(error)); }
    finally { setBusy(false); setTracking(''); }
  };
  return <section className="local-discovery" aria-label="Local repositories" aria-busy={busy}>
    <strong>Local repositories</strong>
    <p>Discover repositories in a folder. Existing checkouts are not moved.</p>
    {!picks && <input aria-label="Folder to search" value={localPath} onChange={e => setLocalPath(e.target.value)} placeholder="Folder on the Runner"/>}
    <button type="button" disabled={busy || (!picks && !localPath.trim())} onClick={() => void scan()}>
      {busy ? 'Finding repositories…' : chooseMany ? 'Choose folders…' : choose ? 'Choose folder…' : 'Find repositories in folder'}
    </button>
    {chooseMany && <small>Hold {isMac ? '⌘' : 'Ctrl'} or Shift to choose several folders.</small>}
    {(error || scanError) && <p className="error" role="alert">{[error, scanError].filter(Boolean).join(' · ')}</p>}
    {found && !busy && <p role="status" className="local-found">{found}</p>}
    {plainFolders.map(folder => <div key={folder} className="plain-folder" role="group" aria-label={`Track ${folder} with Git?`}>
      <strong>Track this folder with Git?</strong>
      <p><span className="mono" title={folder}>{folder}</span> is not tracked with Git yet. A workspace needs that to give each task its own copy and show what changed. Lazybox adds a <code>.git</code> folder and a first commit of its files, in place: nothing is moved or uploaded.</p>
      <div className="plain-folder-actions">
        <button type="button" disabled={busy} onClick={() => void makeRepository(folder)}>{tracking === folder ? 'Tracking it…' : 'Track with Git and add'}</button>
        <button type="button" disabled={busy} onClick={() => notNow(folder)}>Not now</button>
      </div>
    </div>)}
  </section>;
}
