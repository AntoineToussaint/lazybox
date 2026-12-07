import { useEffect, useState, type FormEvent } from 'react';
import type { ConfigFiles } from '@lazybox/protocol';
import { useRunner } from './RunnerContext';
import { showToast } from './toasts';
import { humanError } from './human-error';

const name = 'extensions/workspace-instructions';

type Source = {
  mode: '' | 'link' | 'managed';
  path: string;
  text: string;
  linked: number;
  skipped: string[] | null;
  problem: string;
  workspaces?: { id: string; name: string; status: 'linked' | 'skipped' | 'pending' | 'unavailable'; detail?: string }[] | null;
};

function coverageLabel(source: Source): string {
  if (source.workspaces) return `${source.linked} of ${source.workspaces.length} workspaces linked`;
  return `${source.linked} ${source.linked === 1 ? 'workspace linked' : 'workspaces linked'}`;
}

function readSource(files: ConfigFiles): Source {
  const file = files.files.find(file => file.name === name);
  if (!file) throw new Error('Workspace instructions are unavailable on this Runner.');
  return JSON.parse(file.json) as Source;
}

export function WorkspaceInstructionsSettings({ chooseMarkdownFile }: { chooseMarkdownFile?(): Promise<string | null> }) {
  const { api } = useRunner();
  const [source, setSource] = useState<Source>();
  const [mode, setMode] = useState<'link' | 'managed'>('link');
  const [path, setPath] = useState('');
  const [text, setText] = useState('');
  const [working, setWorking] = useState(false);
  const [checking, setChecking] = useState(false);
  const [error, setError] = useState('');
  useEffect(() => {
    const control = new AbortController();
    setSource(undefined);
    setError('');
    void api.getConfigFiles({}, { signal: control.signal }).then(files => {
      if (control.signal.aborted) return;
      const next = readSource(files);
      setSource(next);
      setMode(next.mode || 'link');
      setPath(next.mode === 'link' ? next.path : '');
      setText(next.text);
    }).catch(error => { if (!control.signal.aborted) setError(humanError(error)); });
    return () => control.abort();
  }, [api]);

  const save = async (event: FormEvent) => {
    event.preventDefault();
    setWorking(true);
    setError('');
    try {
      const saved = readSource(await api.updateConfigFile({ name, content: JSON.stringify({ mode, path, text }) }));
      setSource(saved);
      showToast({ id: name, tone: 'info', title: 'Workspace instructions saved', body: coverageLabel(saved) });
    } catch (error) {
      setError(humanError(error));
    } finally {
      setWorking(false);
    }
  };

  const browse = async () => {
    setError('');
    try {
      const file = await chooseMarkdownFile?.();
      if (file) setPath(file);
    } catch (error) {
      setError(humanError(error));
    }
  };
  const refresh = async () => {
    setChecking(true);
    setError('');
    try {
      setSource(readSource(await api.getConfigFiles({}, { timeoutMs: 5000 })));
    } catch (error) {
      setError(humanError(error));
    } finally {
      setChecking(false);
    }
  };
  const workspaces = source?.workspaces;

  return <div className="settings-row is-stacked workspace-instructions-settings">
    {source ? <form onSubmit={save}>
      <p>One file for existing and new workspaces on this Runner. Edit the source once and every linked workspace sees the change.</p>
      <label>Instruction source <select aria-label="Instruction source" value={mode} onChange={event => setMode(event.target.value === 'managed' ? 'managed' : 'link')}>
        <option value="link">Link an existing file</option>
        <option value="managed">Write in Lazybox</option>
      </select></label>
      {mode === 'link'
        ? <div className="workspace-instructions-picker">
          <label>File path on the Runner <input type="text" value={path} onChange={event => setPath(event.target.value)} placeholder="/path/to/AGENTS.md" required /></label>
          {chooseMarkdownFile && <button type="button" onClick={() => void browse()}>Choose file…</button>}
        </div>
        : <label>Shared AGENTS.md <textarea rows={8} value={text} onChange={event => setText(event.target.value)} /></label>}
      <button type="submit" className="primary" disabled={working || checking}>{working ? 'Saving…' : 'Save and link workspaces'}</button>
      {source.mode && <section className="workspace-instructions-coverage" aria-label="Workspace coverage">
        <div className="workspace-instructions-coverage-heading">
          <strong role="status">{coverageLabel(source)}</strong>
          <button type="button" disabled={working || checking} onClick={() => void refresh()}>{checking ? 'Checking…' : 'Refresh status'}</button>
        </div>
        <p>Active source <code>{source.path}</code></p>
        {source.problem && <p role="alert">{source.problem}</p>}
        {workspaces ? <details open={workspaces.some(workspace => workspace.status !== 'linked')}>
          <summary>Workspace status</summary>
          <ul>{workspaces.map(workspace => <li key={workspace.id}>
            <span>{workspace.name}</span>
            <span>{workspace.status === 'linked' ? 'Linked' : workspace.detail}</span>
          </li>)}</ul>
        </details> : !!source.skipped?.length && <p>Workspaces skipped (existing instructions or inaccessible folder) {source.skipped.join(', ')}.</p>}
      </section>}
    </form> : !error && <p role="status">Loading workspace instructions…</p>}
    {error && <p role="alert">{error}</p>}
  </div>;
}
