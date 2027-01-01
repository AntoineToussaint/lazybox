import { useEffect, useState } from 'react';
import type { RunnerSettings } from '@lazybox/protocol';
import { developerActive } from './experiments';
import { useRunner } from './RunnerContext';
import { useRunnerSettings } from './RunnerSettings';
import { SettingsGroup, SettingsHeader, SettingsRow, settingsError } from './settings-parts';

export function DeveloperSettings() {
  const { settings, error, loading, setSettings } = useRunnerSettings();
  return <>
    <SettingsHeader title="Developer Mode" description="Experiments on this Runner. These settings never change agent permissions or grant Full Access."/>
    {error ? <p role="alert">{error}</p> : settings?.developer
      ? <DeveloperForm key={String(settings.revision)} settings={settings} onSave={setSettings}/>
      : <p className="settings-empty">{loading ? 'Loading experiments…' : 'Update this Runner to configure Developer Mode.'}</p>}
  </>;
}

function DeveloperForm({settings, onSave}: {settings: RunnerSettings; onSave(value: RunnerSettings): void}) {
  const {api} = useRunner();
  const [dev, setDev] = useState(settings.developer!);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [listError, setListError] = useState('');
  const [attempt, setAttempt] = useState(0);
  const [workspaces, setWorkspaces] = useState<{id:string;name:string}[]>();
  const active = developerActive(dev);
  const feedback = active && dev.experiments.some(e => e.id === 'workspace-feedback' && e.enabled);
  useEffect(() => {
    setListError('');
    if (!feedback) { setWorkspaces(undefined); return; }
    const controller = new AbortController();
    void api.listCollections({}, {signal:controller.signal, timeoutMs:10000}).then(result => {
      if (!controller.signal.aborted) setWorkspaces(result.collections.filter(c => c.state === 'ready'));
    }, failure => { if (!controller.signal.aborted) setListError(settingsError(failure, 'load')); });
    return () => controller.abort();
  }, [feedback, api, attempt]);
  const unavailable = feedback && workspaces && dev.feedbackWorkspace && !workspaces.some(ws=>ws.id===dev.feedbackWorkspace);
  return <form className="runner-preferences agent-settings" onSubmit={async event => {
    event.preventDefault();
    setBusy(true); setError('');
    try {
      // A paused, incomplete selection must never activate after switching channels.
      const developer = !active && !dev.feedbackWorkspace
        ? {...dev, experiments:dev.experiments.map(e => e.id === 'workspace-feedback' ? {...e, enabled:false} : e)}
        : dev;
      onSave(await api.saveRunnerSettings({...settings, developer}, {timeoutMs:10000}));
      window.dispatchEvent(new Event('lazybox-settings-saved'));
    } catch (failure) { setError(settingsError(failure)); }
    finally { setBusy(false); }
  }}>
    <SettingsGroup title="Runner">
      <SettingsRow label="Developer Mode" htmlFor="developer-mode" description="Off pauses experiments and keeps your choices. Pausing structured memory resets its index.">
        <select id="developer-mode" disabled={busy} value={dev.mode} onChange={e=>setDev({...dev,mode:e.target.value})}>
          <option value="default">Runner default ({dev.defaultEnabled ? 'On' : 'Off'})</option>
          <option value="on">On</option><option value="off">Off</option>
        </select>
      </SettingsRow>
    </SettingsGroup>
    <SettingsGroup title="Experiments" description={active ? 'Choose which features to use.' : 'Turn on Developer Mode to use these features.'}>
      {dev.experiments.map(feature => <div key={feature.id}>
        <SettingsRow label={feature.title} htmlFor={'experiment-'+feature.id} description={feature.description}>
          <span className="settings-switch"><input type="checkbox" role="switch" id={'experiment-'+feature.id}
            disabled={!active || busy} checked={active && feature.enabled}
            onChange={e=>setDev({...dev, experiments:dev.experiments.map(item=>item.id===feature.id ? {...item, enabled:e.target.checked} : item)})}/></span>
        </SettingsRow>
        {feature.id==='artifact-style' && active && feature.enabled &&
          <SettingsRow stacked label="Design guidance" htmlFor="developer-style" description="Sent to coding agents on their next message. Leave blank for the built-in suggestions.">
            <textarea rows={4} id="developer-style" disabled={busy} value={dev.artifactStyle} placeholder="Editorial layout, restrained colors, wide diagrams and tables…" onChange={e=>setDev({...dev,artifactStyle:e.target.value})}/>
          </SettingsRow>}
        {feature.id==='workspace-feedback' && dev.feedbackWorkspace && !feature.enabled &&
          <p className="settings-empty">Feedback is off. Your destination is saved, but each channel needs its own opt-in.</p>}
        {feature.id==='workspace-feedback' && feedback &&
          <SettingsRow label="Feedback workspace" htmlFor="developer-feedback" description="Choose a private workspace, for example Lazybox Dev. People and agents there can read the counts. Agents can also retire the report.">
            <select id="developer-feedback" required disabled={busy || !workspaces} value={unavailable ? '' : dev.feedbackWorkspace} onChange={e=>setDev({...dev,feedbackWorkspace:e.target.value})}>
              <option value="">Choose a workspace…</option>
              {workspaces?.map(ws=><option key={ws.id} value={ws.id}>{ws.name || ws.id}</option>)}
            </select>
            {listError && <p role="alert">{listError} <button type="button" onClick={()=>setAttempt(n=>n+1)}>Retry workspace list</button></p>}
            {unavailable && <p role="alert">Feedback is paused. The saved workspace is unavailable. Choose an active workspace.</p>}
          </SettingsRow>}
      </div>)}
    </SettingsGroup>
    {active && settings.developer && developerActive(settings.developer) && <>
      <SettingsGroup title="Test Lazybox with an agent"><p className="settings-empty">In a Lazybox checkout, choose Run → test-lazybox-ui for a disposable workspace with simulated accounts. Use Help → Send feedback → Draft UI test to prepare a conversation. Watch or take over in Agent browser.</p></SettingsGroup>
      <Diagnostics settings={settings}/>
    </>}
    <div className="settings-savebar">
      {error ? <p role="alert">{error}</p> : <p className="settings-dirty">{dev!==settings.developer ? 'Unsaved changes' : ''}</p>}
      <button className="primary" type="submit" disabled={busy || dev===settings.developer || (feedback && !workspaces)}>{busy ? 'Saving…' : 'Save developer settings'}</button>
    </div>
  </form>;
}

// Inspect only on demand. Keep event metadata in memory, never the payloads.
function Diagnostics({settings}: {settings: RunnerSettings}) {
  const {api} = useRunner();
  const [sessions,setSessions] = useState<{id:string;title:string}[]>([]);
  const [sessionId,select] = useState('');
  const [trace,setTrace] = useState<{line:string;internal:boolean}[]>();
  const [internal,showInternal] = useState(false);
  const [error,setError] = useState('');
  const [refresh,reload] = useState(0);
  useEffect(()=>{
    const ctrl = new AbortController();
    void api.listHistory({limit:50},{signal:ctrl.signal,timeoutMs:8000}).then(page=>{
      if (!ctrl.signal.aborted) setSessions(page.sessions.map(({id,title})=>({id,title})));
    },e=>{if(!ctrl.signal.aborted)setError(settingsError(e,'load'));});
    return ()=>ctrl.abort();
  },[api]);
  useEffect(()=>{
    if (!sessionId) return;
    const ctrl = new AbortController();
    setError('');
    void api.readSessionTail({sessionId,maxBytes:128<<10},{signal:ctrl.signal,timeoutMs:8000}).then(page=>{
      if (ctrl.signal.aborted) return;
      setTrace(page.events.slice(-100).map(({event,cursor,capturedAt,receipt})=>({
        line:[String(cursor),capturedAt,event?.type || (receipt?'receipt':'metadata'),event?.status].filter(Boolean).join('  '),
        internal:!event || !['turn_started','turn_ended','approval','question','failure','operation_accepted','tool_activity'].includes(event.type)
      })));
    },e=>{if(!ctrl.signal.aborted)setError(settingsError(e,'load'));});
    return ()=>ctrl.abort();
  },[api,sessionId,refresh]);
  return <SettingsGroup title="Diagnostics" description="Inspect this Runner without changing the conversation.">
    <details><summary>Inspect agent instructions</summary>
      <p>Current Runner defaults. Repository guidance and live conversation updates are separate.</p>
      {Object.entries({Shared:settings.context,Claude:settings.claudeContext,Codex:settings.codexContext}).map(([label,text])=>text &&
        <div key={label}><strong>{label}</strong><p style={{whiteSpace:'pre-wrap',overflowWrap:'anywhere'}}>{text}</p></div>)}
    </details>
    <SettingsRow label="Execution trace" htmlFor="dev-trace" description="Up to 100 recent events. Message text and tool payloads are hidden.">
      <select id="dev-trace" value={sessionId} onChange={e=>{setTrace(undefined); select(e.target.value);}}>
        <option value="">Choose a conversation…</option>
        {sessions.map(s=><option key={s.id} value={s.id}>{s.title||s.id}</option>)}
      </select>
    </SettingsRow>
    {error && <p role="alert">{error}</p>}
    {sessionId && <>
      <label><input type="checkbox" checked={internal} onChange={e=>showInternal(e.target.checked)}/> Show internal events</label>
      <button type="button" onClick={()=>reload(n=>n+1)}>Refresh trace</button>
      {trace && <pre style={{overflow:'auto',maxHeight:'18rem'}}>{trace.filter(row=>internal||!row.internal).map(row=>row.line).join('\n')||'No matching events'}</pre>}
    </>}
  </SettingsGroup>;
}
