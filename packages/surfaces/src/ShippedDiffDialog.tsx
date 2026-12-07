import { useEffect, useState } from 'react';
import { ConnectError } from '@lazybox/client-core';
import type { Extension, ShippedExtensionDiff, ShippedFileDiff } from '@lazybox/protocol';
import { ConfirmDialog } from './ConfirmDialog';
import { hunks, lineDiff } from './artifact-model';
import { useRunner } from './RunnerContext';

const changeLabel: Record<string, string> = { changed: 'changed', added: 'only in the shipped version', removed: 'only in your copy' };

/**
 * How an edited copy of a bundled example differs from the version Lazybox
 * ships now (EXTENSIONS.md, "When Lazybox updates a bundled extension"), and
 * the choice to replace it. The person's copy is moved aside, never deleted.
 */
export function ShippedDiffDialog({ extension, onClose, onReplace }: { extension: Extension; onClose(): void; onReplace(): Promise<void> }) {
  const { api } = useRunner();
  const [diff, setDiff] = useState<ShippedExtensionDiff>();
  const [error, setError] = useState('');
  useEffect(() => {
    let live = true;
    api.diffShippedExtension({ id: extension.id }).then(value => { if (live) setDiff(value); }, e => { if (live) setError(ConnectError.from(e).rawMessage || String(e)); });
    return () => { live = false; };
  }, [api, extension.id]);
  const shipped = diff ? [diff.name, diff.version && `version ${diff.version}`].filter(Boolean).join(' ') : extension.shippedUpdate?.name || extension.id;
  return <ConfirmDialog title="Replace with the shipped version?" label={`Difference from the shipped ${extension.name || extension.id}`} className="extension-shipped-diff"
    subject={extension.name || extension.id} subjectMeta={shipped && `Lazybox ships ${shipped}`}
    kept={<>Your copy is moved to <code>.retired/{extension.id}-&lt;date&gt;</code> in the extensions folder. What you allowed it is kept; anything more the shipped version asks for waits for your approval.</>}
    status={!diff && !error ? 'Comparing…' : undefined} error={error || undefined}
    details={diff && <ul className="shipped-diff-files" aria-label="Changed files">{diff.files.map(file => <FileDiff key={file.path} file={file}/>)}</ul>}
    confirm="Replace with the shipped version" working="Replacing…" tone="primary" focus="cancel" cancelLabel="Keep my copy" canConfirm={!!diff}
    onClose={onClose} onConfirm={onReplace}/>;
}

function FileDiff({ file }: { file: ShippedFileDiff }) {
  const lines = file.binary ? [] : hunks(lineDiff(file.installed, file.shipped));
  return <li aria-label={file.path}>
    <p className="shipped-diff-path"><code>{file.path}</code> <small>{changeLabel[file.change] || file.change}</small></p>
    {file.binary ? <p className="shipped-diff-binary">Not shown: it is not text, or too large.</p>
      : <pre className="shipped-diff-lines">{lines.map((hunk, h) => <span key={h}>
        {hunk.hiddenBefore > 0 && <span className="diff-fold">… {hunk.hiddenBefore} unchanged line{hunk.hiddenBefore === 1 ? '' : 's'}</span>}
        {hunk.lines.map((line, i) => <span key={i} className={`diff-${line.kind}`}>{line.kind === 'add' ? '+ ' : line.kind === 'remove' ? '- ' : '  '}{line.text}</span>)}
      </span>)}</pre>}
  </li>;
}
