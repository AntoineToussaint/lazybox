import { LearningExtensionPage } from './LearningExtensionPage';
import { SubscriptionPolicySettings } from './SubscriptionPolicySettings';
import { ExtensionPreview, useExtensionCatalog } from './ExtensionCatalog';
import { useEffect, useRef, useState } from 'react';
import type { Extension } from '@lazybox/protocol';
import { ConfirmDialog } from './ConfirmDialog';
import { ExtensionApprovalSheet } from './ExtensionApprovalSheet';
import { CLAUDE_SWITCHING_WARNING, CLAUDE_TERMS_URL, describeGrant, describeHost, extensionStateLabel, extensionHasGrant, switchedProviders, widening } from './extension-grants';
import type { ExtensionPanelChoice } from './PanelRegistry';
import { Icon } from './Icons';
import { SettingsGroup, SettingsHeader } from './settings-parts';
import { WorkspaceInstructionsSettings } from './WorkspaceInstructionsSettings';
import { useExtensions } from './useExtensions';
import { noticeLabel, readRetiredSeen, retiredSummary, unseenRetired, unseenUpdated, updatedLine, updatedSummary, writeRetiredSeen } from './retired-extensions';
import { ShippedDiffDialog } from './ShippedDiffDialog';
import './extensions.css';

export function ExtensionsSettings({ chooseMarkdownFile, collectionId, initialExtension, onBackToCatalog, onOpenPanel, onManageAccounts }: {
  chooseMarkdownFile?(): Promise<string | null>;
  collectionId?: string;
  initialExtension?: string;
  onBackToCatalog?(): void;
  onOpenPanel?(choice: ExtensionPanelChoice): void;
  onManageAccounts(): void;
}) {
  const { value, error, change, refresh } = useExtensions();
  const [selectedId, setSelectedId] = useState(initialExtension);
  const followInstall = useRef(false);
  const [installing, setInstalling] = useState('');
  const [installedId, setInstalledId] = useState('');
  const installed = value?.extensions.find(ext => ext.id === installedId && ext.state === 'new');
  useEffect(() => {
    setSelectedId(initialExtension);
    return () => { followInstall.current = false; };
  }, [initialExtension]);
  const [lastOpened, setLastOpened] = useState(initialExtension);
  const openedByName = useRef(false);
  const selected = value?.extensions.find(ext => ext.id === selectedId);
  const available = value?.examples.find(entry => entry.id === selectedId && !entry.installed);
  const page = selected || available;
  const root = useRef<HTMLDivElement>(null);
  const backButton = useRef<HTMLButtonElement>(null);
  const detailButton = useRef<HTMLButtonElement>(null);
  const focusCatalog = useRef(false);
  useEffect(() => {
    if (selectedId && value && !page) setSelectedId(undefined);
  }, [page?.id, selectedId, value]);
  useEffect(() => {
    if (page) backButton.current?.focus();
    else if (focusCatalog.current) {
      (detailButton.current || root.current?.querySelector<HTMLInputElement>('input[type=search]'))?.focus();
      focusCatalog.current = false;
    }
  }, [page?.id]);
  const [reviewing, setReviewing] = useState<Extension>();
  const [removing, setRemoving] = useState<Extension>();
  const [problem, setProblem] = useState('');
  const [busy, setBusy] = useState('');
  const [copied, setCopied] = useState(false);
  const [seenRetired, setSeenRetired] = useState<bigint>();
  const [comparing, setComparing] = useState<Extension>();
  const seen = value ? seenRetired ?? readRetiredSeen(value.directory) : 0n;
  const retired = value ? unseenRetired(value.retired, seen) : [];
  const updated = value ? unseenUpdated(value.updated, seen) : [];
  const dismissRetired = () => { if (!value) return; setSeenRetired(writeRetiredSeen(value.directory, value.retired, undefined, value.updated)); };
  const run = async (id: string, act: Parameters<typeof change>[0]) => {
    setBusy(id); setProblem('');
    const failed = await change(act);
    setBusy('');
    if (failed) setProblem(failed);
  };
  const toggle = (ext: Extension, on: boolean) => {
    const added = widening(ext);
    // Turning on what was never approved, or asks for more, is the sheet's.
    if (on && (ext.state === 'new' || added.grants.length || added.hosts.length)) { setReviewing(ext); return; }
    void run(ext.id, api => api.setExtensionEnabled({ id: ext.id, enabled: on }));
  };
  const openPage = (id: string, byName: boolean) => {
    openedByName.current = byName;
    setLastOpened(id);
    if (onBackToCatalog && onOpenPanel) onOpenPanel({ id, panel: '' });
    else setSelectedId(id);
  };
  const [repository, setRepository] = useState('');
  const [directory, setDirectory] = useState('');
  const [commit, setCommit] = useState('');
  const add = async (example?: string) => {
    followInstall.current = true;
    setInstalling(example ? value?.examples.find(entry => entry.id === example)?.name || example : repository.trim());
    setBusy(example || 'github'); setProblem('');
    let added: Extension | undefined;
    const failed = await change(async api => {
      const { catalog, id } = example
        ? { catalog: await api.installExampleExtension({ example }), id: example }
        : await api.installGithubExtension({ repository: repository.trim(), directory: directory.trim(), commit: commit.trim() }, { timeoutMs: 35000 });
      added = catalog?.extensions.find(e => e.id === id);
      if (!catalog || !added) throw new Error('The Runner did not return the installed extension. Refresh the catalog.');
      return catalog;
    });
    setBusy(''); setInstalling('');
    if (failed) setProblem(failed);
    else if (added && !followInstall.current) setInstalledId(added.id);
    else if (added) {
      openPage(added.id, true);
      setReviewing(added);
    }
  };
  const copy = (text: string) => void navigator.clipboard.writeText(text).then(() => { setCopied(true); setTimeout(() => setCopied(false), 1500); }, () => undefined);
  const { entries, controls, total, reviewButton } = useExtensionCatalog(value?.extensions || [], value?.examples || []);
  const pageLink = (id: string, name: string) => <button type="button" className="extension-page-link" ref={openedByName.current && lastOpened === id ? detailButton : undefined} aria-label={`Open ${name} page`} onClick={() => openPage(id, true)}>{name}<Icon name="chevronRight" size={14}/></button>;
  const openPanels = (ext: Extension) => onOpenPanel && ext.panels.map(panel =>
    <button type="button" key={panel.id} aria-label={`Open ${panel.title}`} onClick={() => onOpenPanel({ id: ext.id, panel: panel.id })}>
      Open {panel.title}
    </button>);
  const on = selected?.state === 'enabled' || selected?.state === 'review';
  const added = selected && widening(selected);
  // Keep the approval sheet available without interrupting a newer interaction.
  const keepBrowsing = () => { followInstall.current = false; };
  return <div ref={root} className="extensions-settings" onClickCapture={keepBrowsing} onChangeCapture={keepBrowsing}>
    {page ? <>
      <button type="button" className="extension-back" ref={backButton} onClick={() => { focusCatalog.current = true; setSelectedId(undefined); onBackToCatalog?.(); }}>Back to extensions</button>
      <SettingsHeader title={page.name || page.id} description={page.description}
        actions={selected && <span className={`extension-chip state-${selected.state}`}>{extensionStateLabel[selected.state]}</span>}/>
    </> : <SettingsHeader title="Extensions" actions={reviewButton} description={value && `${value.extensions.length} installed · ${total - value.extensions.length} available to install`}/>}
    {error && <div className="extension-refresh" role="status">
      <span>{value ? 'Showing the last catalog. ' : 'Couldn’t load extensions. '}{error}</span>
      <button type="button" onClick={() => void refresh()}>Retry</button>
    </div>}
    {installing && <p role="status">Installing {installing}… You can keep browsing.</p>}
    {installed && installed.id !== selectedId && <div className="extension-refresh" role="status">
      <span>{installed.name || installed.id} installed. Review access to enable it.</span>
      <button type="button" onClick={() => { setInstalledId(''); openPage(installed.id, true); setReviewing(installed); }}>Review access</button>
    </div>}
    {problem && <p className="settings-error" role="alert">{problem}</p>}
    {!value && !error && <p className="settings-empty" role="status">Loading extensions…</p>}
    {available && !selected ? <section className="extension-details extension-overview" aria-label={available.name + ' details'}>
      <ExtensionPreview entry={available}/>
      <button type="button" className="primary" disabled={!!busy} onClick={() => void add(available.id)}>{busy === available.id ? 'Installing…' : 'Install'}</button>
    </section> : selected && added ? <div className="extension-details" role="region" aria-label={`${selected.name || selected.id} details`}>
      {selected.state !== 'broken' && selected.accountPolicy?.switchOnLimit && <SubscriptionPolicySettings extension={selected} installed={value?.extensions ?? []} manage={onManageAccounts}/>}
      {selected.panels.length > 0 && <SettingsGroup title="Panels" description={on ? 'Open it here, from the workspace’s Panels menu, or by searching its name in command search.' : undefined}>
        {selected.panels.map(panel => <div key={panel.id} className="settings-row">
          <div className="settings-row-text"><span className="settings-row-label">{panel.title}</span>{panel.description && <small>{panel.description}</small>}</div>
          {on && onOpenPanel && <div className="settings-row-control"><button type="button" className="primary" onClick={() => onOpenPanel({ id: selected.id, panel: panel.id })}>Open {panel.title}</button></div>}
        </div>)}
      </SettingsGroup>}
      {selected.shippedUpdate && <section className="extension-update settings-row is-stacked" role="note" aria-label="Update available">
        <p><strong>Update available: you edited this extension.</strong> Lazybox ships {[selected.shippedUpdate.name, selected.shippedUpdate.version && `version ${selected.shippedUpdate.version}`].filter(Boolean).join(' ')}. Your copy is left as it is until you replace it.</p>
        <div className="settings-row-control"><button type="button" disabled={!!busy} onClick={() => setComparing(selected)}>Show the difference</button></div>
      </section>}
      {['clone-me', 'compound-engineering'].includes(selected.id) && <LearningExtensionPage extension={selected} collectionId={collectionId}/>}
      {selected.id === 'workspace-instructions' && extensionHasGrant(selected, 'workspace:instructions') && <WorkspaceInstructionsSettings chooseMarkdownFile={chooseMarkdownFile}/>}
      <SettingsGroup title="Settings">
        {selected.state !== 'broken' && <div className="settings-row extension-controls">
          {selected.state !== 'broken' && selected.state !== 'new' && <label className="extension-switch">
            <span className="settings-switch"><input type="checkbox" role="switch" aria-label={`${selected.name || selected.id} on`} checked={on}
              disabled={!!busy} onChange={event => toggle(selected, event.target.checked)}/></span> Enabled
          </label>}
          {(selected.state === 'new' || selected.state === 'review') && <button type="button" className="primary" onClick={() => setReviewing(selected)}>
            {selected.state === 'new' ? 'Enable…' : 'Review new access'}
          </button>}
          {selected.state === 'enabled' && <button type="button" onClick={() => setReviewing(selected)}>Review access</button>}
          {selected.id !== 'clone-me' && on && selected.grants.includes('answer:preferences') && selected.approvedGrants.includes('answer:preferences') &&
            <button type="button" onClick={() => openPage('clone-me', true)}>Open Know Me</button>}
        </div>}
        {on && selected.accountPolicy && switchedProviders(selected).includes('claude') && <p className="extension-caution" role="note"><Icon name="alert" size={13}/> <span>{CLAUDE_SWITCHING_WARNING} <a href={CLAUDE_TERMS_URL} target="_blank" rel="noreferrer">Anthropic’s terms</a></span></p>}
        {selected.state === 'broken' && <ul className="extension-problems settings-row" aria-label={`Problems in ${selected.id}/extension.yaml`}>
          {selected.error && <li>{selected.error}</li>}
          {selected.issues.filter(issue => issue.severity === 'error').map((issue, index) => <li key={index}><span className="where">line {issue.line}</span> {issue.message}</li>)}
        </ul>}
      </SettingsGroup>
      {selected.state !== 'broken' && <SettingsGroup title="Requested access">
        <ul className="extension-summary settings-row" aria-label={`What ${selected.name || selected.id} may do`}>
          {selected.grants.map(grant => {
            const description = describeGrant(grant);
            return <li key={grant} className={`grant-${description.tone}${added.grants.includes(grant) ? ' is-new' : ''}`} title={description.detail}>
              <Icon name={description.icon} size={12}/>{description.title}{added.grants.includes(grant) && selected.state !== 'new' ? ' · new' : ''}
            </li>;
          })}
          {selected.hosts.map(host => <li key={host} className={`grant-act${added.hosts.includes(host) ? ' is-new' : ''}`} title={host}><Icon name="globe" size={12}/>{describeHost(host).title}</li>)}
          {!selected.grants.length && !selected.hosts.length && <li><Icon name="lock" size={12}/>No access or network hosts requested</li>}
        </ul>
      </SettingsGroup>}
      <SettingsGroup title="Extension files" description="Edit extension.yaml in this folder on the Runner to change manifest settings.">
        <div className="extension-folder settings-row"><code title={selected.path}>{selected.path}</code><button type="button" onClick={() => copy(selected.path)}>{copied ? 'Copied' : 'Copy folder path'}</button></div>
        <div className="settings-row"><small>{[selected.author, selected.version && `Version ${selected.version}`].filter(Boolean).join(' · ')}</small>
          <div className="settings-row-control"><button type="button" disabled={!!busy} onClick={() => setRemoving(selected)}>Remove extension</button></div>
        </div>
      </SettingsGroup>
      <ExtensionPreview entry={selected}/>
    </div> : value && <>
      {(retired.length > 0 || updated.length > 0) && <section className="extension-retired settings-row is-stacked" role="status" aria-label={noticeLabel(retired.length, updated.length)}>
        {updated.length > 0 && <>
          <p><strong>{updatedSummary(updated)}</strong> They keep what you allowed them.</p>
          <ul aria-label="Updated">{updated.map(u => <li key={`${u.id}-${u.updatedAtUnixMillis}`}>{updatedLine(u)}{u.needsApproval ? ' · needs your approval for what it now asks' : ''}</li>)}</ul>
        </>}
        {retired.length > 0 && <>
          <p><strong>{retiredSummary(retired)}</strong> They were removed with what you allowed them.</p>
          <ul aria-label="Retired">{retired.map(r => <li key={`${r.id}-${r.retiredAtUnixMillis}`}>{r.name || r.id}{r.edited && r.keptAt ? <> · you had changed it, so its folder is kept at <code>{r.keptAt}</code></> : null}</li>)}</ul>
        </>}
        <div className="settings-row-control"><button type="button" onClick={dismissRetired}>Dismiss</button></div>
      </section>}
      <details className="github-install">
        <summary>Install from GitHub</summary>
        <form onSubmit={event => { event.preventDefault(); if (!busy && repository.trim()) void add(); }}>
          <p>Install a snapshot of a public repository. Choose the folder containing extension.yaml. Review access before enabling it.</p>
          <label>Public GitHub repository<input required placeholder="https://github.com/owner/repo" value={repository} onChange={event => setRepository(event.target.value)}/></label>
          <label>Extension folder (optional)<input placeholder="Repository root" value={directory} onChange={event => setDirectory(event.target.value)}/></label>
          <label>Commit SHA (optional)<input placeholder="Default branch" pattern="[a-fA-F0-9]{40}" title="Full 40-character commit SHA" value={commit} onChange={event => setCommit(event.target.value)}/></label>
          <button className="primary" type="submit" disabled={!!busy || !repository.trim()}>Install snapshot</button>
        </form>
      </details>
      {controls}
      {!entries.length && !value.extensions.length && !value.examples.length && <p className="settings-empty">No extensions are available on this Runner.</p>}
      <ul className="extension-cards extension-gallery" aria-label="Extension catalog">{entries.map(ext => {
        if (!('state' in ext)) return <li key={ext.id} className="extension-card" aria-label={ext.name}>
          <div className="extension-card-body"><div className="extension-card-title">{pageLink(ext.id, ext.name)}</div><p>{ext.description}</p><ExtensionPreview entry={ext}/></div>
          <div className="extension-card-actions"><button type="button" className="primary" disabled={!!busy} onClick={() => void add(ext.id)}>{busy === ext.id ? 'Installing…' : 'Install'}</button></div>
        </li>;
        const active = ext.state === 'enabled' || ext.state === 'review';
        return <li key={ext.id} className={`extension-card state-${ext.state}`} aria-label={ext.name || ext.id}>
          <div className="extension-card-body">
            <div className="extension-card-title">{pageLink(ext.id, ext.name || ext.id)}<span className={`extension-chip state-${ext.state}`}>{extensionStateLabel[ext.state]}</span>{ext.shippedUpdate && <span className="extension-chip state-update">Update available</span>}</div>
            {ext.description && <p>{ext.description}</p>}<ExtensionPreview entry={ext}/>
          </div>
          <div className="extension-card-actions">
            <button type="button" ref={!openedByName.current && lastOpened === ext.id ? detailButton : undefined} aria-label={`Details for ${ext.name || ext.id}`} onClick={() => openPage(ext.id, false)}>Details</button>
            {active && openPanels(ext)}
          </div>
        </li>;
      })}</ul>
      <SettingsGroup title="Make your own" description="A folder with an extension.yaml and its pages. Lazybox reloads an open panel when you save a file in it.">
        <div className="settings-row"><div className="settings-row-text"><span className="settings-row-label">Extensions folder</span><small>One folder per extension, named by its id.</small></div>
          <div className="settings-row-control extension-folder"><code title={value.directory}>{value.directory}</code><button aria-label="Copy the extensions folder path" title="Copy path" onClick={() => copy(value.directory)}><Icon name="copy" size={13}/>{copied ? ' Copied' : ''}</button></div></div>
        <div className="settings-row is-stacked"><div className="extension-commands">
          <code>lazybox extension new my-panel</code><small>A starting extension, with the bridge’s types for your editor</small>
          <code>lazybox extension validate</code><small>Every extension checked, problems by file:line</small>
          <code>lazybox extension list</code><small>What each may do, and whether it is on</small>
        </div></div>
      </SettingsGroup>
    </>}
    {reviewing && <ExtensionApprovalSheet extension={reviewing} onClose={() => setReviewing(undefined)}/>}
    {comparing && <ShippedDiffDialog extension={comparing} onClose={() => setComparing(undefined)} onReplace={async () => {
      let replaced: Extension | undefined;
      const failed = await change(async api => { const list = await api.installExampleExtension({ example: comparing.id, replaceEdited: true }); replaced = list.extensions.find(e => e.id === comparing.id); return list; });
      if (failed) throw failed;
      setComparing(undefined);
      // What the shipped version asks for beyond what was approved is the sheet's, as for any update.
      if (replaced && replaced.state === 'review') setReviewing(replaced);
    }}/>}
    {removing && <RemoveExtensionDialog extension={removing} onClose={() => setRemoving(undefined)} onRemove={async () => {
      const failed = await change(api => api.removeExtension({ id: removing.id }));
      if (failed) throw failed;
      focusCatalog.current = true;
      setSelectedId(undefined);
      onBackToCatalog?.();
      setRemoving(undefined);
    }}/>}
  </div>;
}

function RemoveExtensionDialog({ extension, onClose, onRemove }: { extension: Extension; onClose(): void; onRemove(): Promise<void> }) {
  return <ConfirmDialog title={`Remove ${extension.name || extension.id}?`} closeLabel="Keep it" cancelLabel="Keep it" confirm="Remove" working="Removing…" onClose={onClose} onConfirm={onRemove}>
    This deletes its folder, <span className="mono">{extension.path}</span>, and what you allowed it. Its open panels close.
  </ConfirmDialog>;
}
