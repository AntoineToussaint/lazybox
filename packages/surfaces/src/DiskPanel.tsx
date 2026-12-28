import { useEffect, useRef, useState, type ReactNode } from 'react';
import { ConnectError } from '@lazybox/client-core';
import type { DiskStorage, StorageItem } from '@lazybox/protocol';
import { useRunner } from './RunnerContext';
import { useRunnerIdentity } from './RunnerDirectory';
import { ConfirmDialog } from './ConfirmDialog';
import { Icon } from './Icons';
import './disk-panel.css';

const GiB = 1024 ** 3;
const tabs = ['Caches', 'Explore', 'Growth', 'Autopilot'] as const;
type Tab = typeof tabs[number];
const size = (bytes: number) => {
  const unit = Math.min(4, Math.floor(Math.log2(Math.max(1, Math.abs(bytes))) / 10));
  return (bytes / 1024 ** unit).toFixed(unit ? 1 : 0) + ' ' + ['B', 'KiB', 'MiB', 'GiB', 'TiB'][unit];
};
const sum = (items: StorageItem[]) => items.reduce((n, item) => n + (item.unknown ? 0 : Number(item.bytes)), 0);
const date = (at: bigint) => new Date(Number(at)).toLocaleString(undefined, { month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' });
const toggle = (keys: string[], key: string) => keys.includes(key) ? keys.filter(k => k !== key) : [...keys, key];

function Volume({ data, selected, show }: { data: DiskStorage; selected: number; show(tab: Tab): void }) {
  const free = Number(data.free), total = Number(data.total), caches = sum(data.items);
  const percent = (n: number) => Math.min(100, Math.max(0, n * 100 / total));
  const parts = [percent(free), Math.min(percent(caches), 100 - percent(free))];
  return <section className="ds-volume" aria-label="Home volume">
    <svg viewBox="0 0 120 120" role="img" aria-label={size(free) + ' free of ' + size(total)}>
      <circle cx="60" cy="60" r="50" fill="none" stroke="var(--line)" strokeWidth="13"/>
      {parts.map((part, i) => <circle key={i} cx="60" cy="60" r="50" pathLength="100" fill="none" transform="rotate(-90 60 60)"
        stroke={i ? 'var(--ds-cache)' : 'var(--ds-free)'} strokeWidth="13" strokeDasharray={part + ' 100'} strokeDashoffset={i ? -parts[0] : 0}/>)}
      <text x="60" y="60" textAnchor="middle">{Math.round(100 - percent(free))}%</text>
      <text x="60" y="76" textAnchor="middle" className="ds-caption">used</text>
    </svg>
    <div>
      <span className="ds-eyebrow">Home volume · {size(total)}</span>
      <h2>{size(free)} free</h2>
      <button className="quiet" onClick={() => show('Caches')}><i/>Measured caches <b>{size(caches)}</b></button>
      <button className="quiet" onClick={() => show('Explore')}><i/>Other usage › <b>{size(Math.max(0, total - free - caches))}</b></button>
      {selected > 0 && <strong>≈ {size(free + selected)} free after cleanup</strong>}
    </div>
  </section>;
}

function Growth({ data }: { data: DiskStorage }) {
  const [key, setKey] = useState('');
  const points = data.history.map(p => ({ at: p.at, value: key ? p.sizes[key] : p.free }));
  const known = points.filter(p => p.value != null);
  const peak = Math.max(1, ...known.map(p => Number(p.value)));
  const delta = known.length > 1 ? Number(known.at(-1)!.value - known[0].value) : null;
  const growth = data.items.flatMap(item => {
    const samples = data.history.flatMap(p => p.sizes[item.key] == null ? [] : [p.sizes[item.key]]);
    return samples.length < 2 ? [] : [{ item, delta: Number(samples.at(-1)! - samples[0]) }];
  }).sort((a,b) => b.delta - a.delta);
  return <section className="ds-growth">
    <select aria-label="History series" value={key} onChange={e => setKey(e.target.value)}>
      <option value="">Free space</option>
      {data.items.map(t => <option key={t.key} value={t.key}>{t.label}</option>)}
    </select>
    <h2>{delta === null ? 'Collecting history' : (delta > 0 ? '+' : '') + size(delta)}</h2>
    <p>{known.length} measurements · last 30 scans</p>
    <div className="ds-chart" aria-label="Size history">
      {points.map(p => <div key={String(p.at)} title={date(p.at) + ' · ' + (p.value == null ? 'Unknown' : size(Number(p.value)))}>
        {p.value != null && <i style={{ height: Number(p.value) * 100 / peak + '%' }}/>}
      </div>)}
    </div>
    <div className="ds-line"><small>{points.length > 0 && date(points[0].at)}</small><small>{points.length > 1 && date(points.at(-1)!.at)}</small></div>
    <h3>Change by cache</h3>
    {!growth.length && <p>Compare cache growth after a second scan. Missing sizes are excluded.</p>}
    {growth.map(({item,delta}) => <button key={item.key} className="ds-line quiet" onClick={() => setKey(item.key)}>
      {item.label}<b>{delta > 0 ? '+' : ''}{size(delta)}</b>
    </button>)}
    <details><summary>View measurements</summary>{points.map(p => <p key={String(p.at)}>{date(p.at)} · {p.value == null ? 'Unknown' : size(Number(p.value))}</p>)}</details>
  </section>;
}

export function DiskPanel(props: { legacy: ReactNode; onManage(): void }) {
  const runner = useRunnerIdentity();
  return <Storage key={runner.id} {...props}/>;
}

function Storage({ legacy, onManage }: { legacy: ReactNode; onManage(): void }) {
  const { api } = useRunner();
  const [data, setData] = useState<DiskStorage>();
  const [fallback, setFallback] = useState(false);
  const [busy, setBusy] = useState('');
  const [error, setError] = useState('');
  const [tab, setTab] = useState<Tab>('Caches');
  const [query, setQuery] = useState('');
  const [selected, setSelected] = useState<string[]>([]);
  const [allowed, setAllowed] = useState<string[]>([]);
  const [limit, setLimit] = useState('50');
  const [confirm, setConfirm] = useState<'clean' | 'policy'>();
  const [explored, setExplored] = useState(false);
  const current = useRef<AbortController | null>(null);

  async function request(action: string, directory = '', disable = false) {
    if (current.current) return;
    const control = new AbortController();
    current.current = control;
    setError('');
    setBusy(action);
    try {
      const next = await api.manageDiskStorage({ action, directory,
        keys: action === 'clean' ? selected : action === 'policy' && !disable ? allowed : [],
        scannedAt: data?.scannedAt, thresholdGib: action === 'policy' && !disable ? Number(limit) : 0,
      }, { signal: control.signal, timeoutMs: action === 'clean' || action === 'status' ? 1810000 : 910000 });
      if (control.signal.aborted) return;
      if (!next.supported) { setFallback(true); return; }
      setData(next);
      if (next.scannedAt !== data?.scannedAt || action === 'clean') setSelected([]);
      if (action === 'status' || action === 'policy') {
        setAllowed(next.keys);
        setLimit(String(next.thresholdGib || 50));
      }
      setExplored(action === 'explore');
      setConfirm(undefined);
    } catch (e) {
      if (control.signal.aborted) return;
      if (action === 'status' && ConnectError.from(e).code === 12) setFallback(true);
      else setError(ConnectError.from(e).rawMessage);
      setConfirm(undefined);
    } finally {
      if (current.current === control) { current.current = null; setBusy(''); }
    }
  }
  useEffect(() => {
    void request('status');
    return () => { current.current?.abort(); current.current = null; };
  }, [api]);

  // A cancelled first scan stays cancelled until the person retries it.
  const tried = useRef(false);
  useEffect(() => {
    if (!tried.current && data && !data.scannedAt && !data.lastResult && !busy) {
      tried.current = true;
      void request('scan');
    }
  }, [data, busy]);

  if (fallback) return legacy;
  const items = data?.items ?? [];
  const choices = items.filter(item => selected.includes(item.key));
  const automatic = items.filter(item => allowed.includes(item.key));
  const visible = items.filter(item => (item.label + ' ' + item.path).toLowerCase().includes(query.toLowerCase()));
  const dirs = data?.directories ?? [];
  const largest = Math.max(1, ...items.map(i => Number(i.bytes)));
  const parts = data?.directory.split('/').filter(Boolean) ?? [];
  const recommended = items.find(i => !i.unknown && i.bytes > 0n);
  const scanning = busy === 'scan';
  const planned = confirm === 'policy' ? automatic : choices;
  const estimate = size(sum(choices)) + (choices.some(i => i.unknown) ? ' + unknown' : '');
  return <div className="disk-studio" aria-label="Disk Cleanup">
    <header>
      <div><span className="ds-eyebrow">Runner storage</span><h1>Disk Cleanup</h1></div>
      <button className="primary" disabled={!!busy} onClick={() => void request('scan')}><Icon name="refresh" size={14}/> {scanning ? 'Scanning…' : 'Scan now'}</button>
      <button className="quiet" aria-label="Manage Disk Cleanup" onClick={onManage}><Icon name="sliders" size={15}/></button>
    </header>
    <div className="ds-body">
      {error && <p className="ds-warning" role="alert">{error}</p>}
      {busy && <div role="status" className="ds-busy">{busy === 'explore' ? 'Measuring folders…' : busy === 'clean' ? 'Clearing selected caches and checking free space…' : scanning ? 'Measuring caches…' : 'Updating…'}
        {(busy === 'explore' || scanning) && <button onClick={() => current.current?.abort()}>Cancel</button>}</div>}
      {data && data.total > 0n ? <>
        <Volume data={data} selected={sum(choices)} show={setTab}/>
        <div className="ds-line"><small>Scanned {date(data.scannedAt)}</small>
          <button className="quiet" onClick={() => setTab('Autopilot')}>Autopilot · {data.thresholdGib ? data.thresholdGib + ' GiB' : 'Off'}</button>
        </div>
        {data.lastResult && <p role="status">{data.lastResult}</p>}
        {data.warnings.length > 0 && <details className="ds-warning"><summary>Scan warnings · {data.warnings.length}</summary>{data.warnings.map((w,i) => <p key={i}>{w}</p>)}</details>}
        <nav aria-label="Storage views">{tabs.map(t => <button key={t} aria-pressed={tab === t} onClick={() => setTab(t)}>{t}</button>)}</nav>
        {tab === 'Caches' && <>
          {recommended && !query && <button className="ds-tip" onClick={() => setSelected(toggle(selected, recommended.key))}>
            <span>{selected.includes(recommended.key) ? 'Selected' : 'Largest opportunity'} · {size(Number(recommended.bytes))}</span>
            <strong>{recommended.label} {selected.includes(recommended.key) ? '✓' : '+'}</strong>
          </button>}
          <div className="ds-line"><h3>Largest first</h3><small>{items.length} caches</small></div>
          <input type="search" aria-label="Find a cache" value={query} placeholder="Filter by cache or path" onChange={e => setQuery(e.target.value)}/>
          {!visible.length && <p>{query ? 'No matching caches.' : 'No supported caches found.'}</p>}
          {visible.map(item => <article className="ds-row" key={item.key} data-selected={selected.includes(item.key)}>
            <label><input type="checkbox" checked={selected.includes(item.key)} onChange={() => setSelected(toggle(selected,item.key))}/>
              <strong>{item.label}</strong><b>{item.unknown ? 'Unknown' : size(Number(item.bytes))}</b>
            </label>
            {!item.unknown && <progress aria-label={item.label} max={largest} value={Number(item.bytes)}/>}
            <p>{item.note}</p>
            {item.issue && <small>{item.issue}</small>}
            <details><summary>Location</summary><code>{item.path}</code></details>
          </article>)}
        </>}
        {tab === 'Growth' && <Growth data={data}/>}
        {tab === 'Explore' && <>
          <h3>Explore folders</h3>
          <p>Read-only · Measure one level at a time. Large folders can take several minutes. Showing up to 200 directories.</p>
          <div className="ds-path"><button disabled={!!busy} onClick={() => void request('explore')}>{explored ? 'Home' : 'Measure home'}</button>
            {parts.map((p,i) => <button key={i} disabled={!!busy} onClick={() => void request('explore', parts.slice(0,i+1).join('/'))}>› {p}</button>)}</div>
          {explored && !dirs.length && <p>No subdirectories.</p>}
          {dirs.map(item => <button className="ds-folder" key={item.path} disabled={!!busy} onClick={() => void request('explore', item.path)}>
            <span>{item.label}</span><b>{size(Number(item.bytes))} ›</b>
            <progress aria-label={item.label} max={Math.max(1,Number(dirs[0].bytes))} value={Number(item.bytes)}/>
          </button>)}
        </>}
        {tab === 'Autopilot' && <>
          <h3>Daily cleanup</h3>
          {!!data.thresholdGib && <p>Approved now · {data.keys.map(key => items.find(item => item.key === key)?.label || key).join(', ')}</p>}
          <p>Once a day, clear approved caches largest first if space is low. Stop when the threshold is reached. Unknown sizes are skipped.</p>
          {data.thresholdGib > 0 && <button disabled={!!busy} onClick={() => void request('policy', '', true)}>Turn off Autopilot</button>}
          <label className="ds-limit">When free space falls below <input type="number" min="1" max="4096" value={limit} onChange={e => setLimit(e.target.value)}/> GiB</label>
          {items.map(item => <label key={item.key} className="ds-allow"><input type="checkbox" checked={allowed.includes(item.key)} onChange={() => setAllowed(toggle(allowed,item.key))}/>{item.label}</label>)}
          <button className="primary" disabled={!!busy || !automatic.length || !Number.isInteger(Number(limit)) || Number(limit)<1 || Number(limit)>4096} onClick={() => setConfirm('policy')}>Review automation…</button>
        </>}
      </> : data && !busy && <>
        <p>Start a scan to see cache sizes and what you can reclaim. Scanning leaves your files in place.</p>
        {data.lastResult && <p>{data.lastResult}</p>}
        {!!data.thresholdGib && <button onClick={() => void request('policy', '', true)}>Turn off Autopilot</button>}
      </>}
    </div>
    {tab === 'Caches' && !!choices.length && <footer><div><strong>{estimate}</strong><small>{choices.length} selected · estimated</small></div>
      <button className="quiet" aria-label="Clear selection" onClick={() => setSelected([])}>Reset</button>
      <button className="primary" disabled={!!busy} onClick={() => setConfirm('clean')}>Review…</button></footer>}
    {confirm && <ConfirmDialog title={confirm === 'policy' ? 'Enable automatic cleanup?' : 'Clear selected caches?'}
      confirm={confirm === 'policy' ? 'Enable Autopilot' : 'Clear caches'} working="Updating…"
      subject={confirm === 'policy' ? 'Daily below ' + limit + ' GiB free' : estimate + ' estimated'}
      kept="Projects, downloaded Go modules and unselected caches stay in place."
      warning="Removal can interrupt builds and tests. Cleared files cannot be restored."
      onClose={() => setConfirm(undefined)} onConfirm={() => request(confirm)}>
      {confirm === 'policy' ? 'Lazybox may clear these caches without asking again, even with this panel closed. ' : 'Cleanup continues if you close this panel. Clear the contents of these caches. '}
      {planned.map(i => i.label).join(', ')}
    </ConfirmDialog>}
  </div>;
}
