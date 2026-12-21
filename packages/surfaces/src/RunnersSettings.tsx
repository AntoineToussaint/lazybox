import { humanError } from './human-error';
import { useState, type FormEvent } from 'react';
import { Icon } from './Icons';
import { AddComputerSheet } from './AddComputerSheet';
import { RunnerSection, RestartNotice } from './RunnerControl';
import { RunnerScope, RunnerHealthDot, useRunnerDirectory, type RunnerView } from './RunnerDirectory';
import { OWN_RUNNER, optInRunner, routeLabel, rttText, runnerStateText, withoutRunner, withRunnerShown } from './runner-directory';
import { SettingsHeader } from './settings-parts';

/**
 * Settings → Runners: every Runner this window can show — the launchers'
 * (Dev, Working, the installed release), any the person added, and Runners
 * on other computers (REMOTE_RUNNERS.md) — with its health and version;
 * which one the window opens on (primary), which are hidden, adding one by
 * its locator or endpoint file, and Add a computer. A Runner is never reached
 * with another's credentials: one on another computer is reached through a
 * link this computer's own key opens, and its owner bearer stays there.
 */
export function RunnersSettings({ onShowProcesses }: { onShowProcesses?(): void }) {
  const directory = useRunnerDirectory();
  const [path, setPath] = useState('');
  const [adding, setAdding] = useState(false);
  const [addingComputer, setAddingComputer] = useState(false);
  const [error, setError] = useState('');
  const [selection, select] = useState('');
  const header = <SettingsHeader title="Runners" description={directory && directory.runners.length > 1
    ? 'Select a name to manage that Runner. The primary Runner opens first.'
    : 'Manage the service that runs your agents, commands and terminals.'}/>;
  if (!directory) return <>{header}<RunnerSection onShowProcesses={onShowProcesses}/></>;
  const { runners, preferences, setPreferences, host, active } = directory;
  const selectedRow = runners.find(row => row.id === selection && !row.hidden);
  const selected = selectedRow?.id || active;
  const unavailable = <p className="settings-note" role="status">Settings for {selectedRow?.label} are unavailable while it is disconnected.</p>;
  const setHidden = (row: RunnerView, hidden: boolean) => setPreferences(withRunnerShown(preferences, row.id, !hidden));
  // The primary Runner is shown: the window opens on it.
  const setPrimary = (row: RunnerView) => setPreferences(row.id === OWN_RUNNER ? { ...preferences, primary: '' } : { ...withRunnerShown(preferences, row.id, true), primary: row.id });
  const add = async (event: FormEvent) => {
    event.preventDefault();
    if (!host?.add || !path.trim()) return;
    setAdding(true); setError('');
    try { await host.add(path.trim()); setPath(''); await directory.reread(); }
    catch (failure) { setError(humanError(failure)); }
    finally { setAdding(false); }
  };
  const forget = async (row: RunnerView) => {
    if (!host?.forget) return;
    setError('');
    try { await host.forget(row.id); setPreferences(withoutRunner(preferences, row.id)); await directory.reread(); }
    catch (failure) { setError(humanError(failure)); }
  };
  const remove = async (row: RunnerView) => {
    if (!host?.removeComputer || !row.listing) return;
    setError('');
    try { await host.removeComputer(row.listing.name); setPreferences(withoutRunner(preferences, row.id)); await directory.reread(); }
    catch (failure) { setError(humanError(failure)); }
  };
  return <>
    {header}
    {directory.listError && <p className="settings-error" role="alert">Could not look for Runners: {directory.listError}</p>}
    {error && <p className="settings-error" role="alert">{error}</p>}
    {runners.length > 1 && <ul className="runners-list" aria-label="Runners">
      {runners.map(row => <li key={row.id} className="runners-item" data-runner={row.id} data-selected={row.id === selected || undefined} data-health={row.health} data-hidden={row.hidden || undefined}>
        <div className="runners-item-main">
          <RunnerHealthDot health={row.health}/>
          <div className="runners-item-text">
            <strong><button type="button" className="runner-select" aria-pressed={row.id === selected} disabled={!row.state || row.hidden || row.health === 'stopped'} onClick={() => select(row.id)}>{row.label}</button>
              {row.primary && <span className="runners-tag is-primary" title="The window opens on this Runner">Primary</span>}{row.id === active && <span className="runners-tag">Showing</span>}</strong>
            <small>{[row.channel && row.channel !== row.label ? row.channel : '', row.version ? `version ${row.version.replace(/^v/, '')}` : '', row.hidden ? (row.listing && optInRunner(row.listing) && !preferences.hidden.includes(row.id) ? 'Not shown in this window' : 'Hidden') : runnerStateText(row)].filter(Boolean).join(' · ')}</small>
            {row.listing?.remote
              ? <small className="runners-remote" title={row.listing.remote.fingerprint ? `Pinned Runner key ${row.listing.remote.fingerprint}` : undefined}>{[`On ${row.listing.remote.machine || row.listing.remote.host}`, `${routeLabel(row.listing.remote.route)} ${row.listing.remote.host}`, rttText(row.listing.remote.rttMs), row.listing.remote.fingerprint].filter(Boolean).join(' · ')}</small>
              : row.listing?.locator && <code className="runners-path" title={row.listing.locator}>{row.listing.locator}</code>}
            {(row.listing?.remote?.state === 'refused' ? row.listing.remote.problem : row.health !== 'online' && row.listing?.problem) && <small className="runners-problem">{row.listing?.remote?.state === 'refused' ? row.listing.remote.problem : row.listing?.problem}</small>}
          </div>
        </div>
        <div className="runners-item-actions">
          {row.id !== active && <button type="button" disabled={!row.state || row.hidden || row.health === 'stopped'} onClick={() => directory.activate(row.id)}>Show</button>}
          {!row.primary && <button type="button" title="Open the window on this Runner when it is running" onClick={() => setPrimary(row)}><Icon name="pin" size={12}/>Make primary</button>}
          <label className="settings-switch runners-toggle" title={row.own ? 'This window was opened on it' : row.hidden ? 'Show it in this window' : 'Hide it from this window'}>
            <input type="checkbox" role="switch" checked={!row.hidden} disabled={row.own} onChange={event => setHidden(row, !event.target.checked)}/>
            <span>Show in this window</span>
          </label>
          {row.listing?.source === 'added' && host?.forget && <button type="button" className="danger-link" onClick={() => void forget(row)} aria-label={`Forget ${row.label}`}>Forget</button>}
          {row.listing?.remote && host?.removeComputer && <button type="button" className="danger-link" title={`Forget it here and revoke this computer's key on ${row.listing.remote.host}. Its agents and workspaces stay there.`} onClick={() => void remove(row)} aria-label={`Remove ${row.label} from this computer`}>Remove</button>}
        </div>
      </li>)}
    </ul>}
    {selected !== active && selectedRow?.health === 'stopped' ? unavailable : <RunnerScope key={selected} runner={selected} here={selected === active} fallback={unavailable}>
      {selected !== active && <RestartNotice/>}
      <RunnerSection onShowProcesses={selected === active ? onShowProcesses : undefined}/>
    </RunnerScope>}
    {host?.addComputer && <div className="runners-computers">
      <div><strong>Runners on other computers</strong><small>A Linux box, a cloud VM, another Mac: anything you reach with <code>ssh</code>. Agents there keep working while this computer sleeps.</small></div>
      <button type="button" className="primary" onClick={() => setAddingComputer(true)}><Icon name="plus" size={13}/>Add a computer…</button>
    </div>}
    {addingComputer && host && <AddComputerSheet host={host} onClose={() => setAddingComputer(false)} onAdded={() => void directory.reread()}/>}
    {host?.add && <form className="runners-add" onSubmit={event => void add(event)}>
      <label htmlFor="runner-locator-path"><strong>Add a Runner on this computer</strong><small>Its locator (<code>~/.config/lazybox/runners/*.json</code>) or the endpoint file it writes: another checkout, a standalone Runner. Only a loopback Runner whose file only you can read is accepted.</small></label>
      <div className="runners-add-row">
        <input id="runner-locator-path" className="mono" spellCheck={false} autoComplete="off" placeholder="/path/to/endpoint.json" value={path} disabled={adding} onChange={event => setPath(event.target.value)}/>
        <button type="submit" className="primary" disabled={adding || !path.trim()}>{adding ? 'Adding…' : 'Add'}</button>
      </div>
    </form>}
    {host?.addComputer && <p className="settings-note">Adding a computer grants full owner access over SSH. For limited access, pair a device in Settings → Devices.</p>}
  </>;
}
