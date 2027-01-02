import { useEffect, useState } from 'react';
import { equals } from '@bufbuild/protobuf';
import { DeveloperSettingsSchema, type RunnerSettings } from '@lazybox/protocol';
import { traceRows, WorkspaceFeedbackReview } from './WorkspaceFeedbackReview';
import { developerActive } from './experiments';
import { useRunner } from './RunnerContext';
import { useRunnerSettings } from './RunnerSettings';
import { SettingsGroup, SettingsHeader, SettingsRow, settingsError } from './settings-parts';

export function DeveloperSettings() {
  const { settings, error, loading, setSettings } = useRunnerSettings();
  return <>
    <SettingsHeader title="Developer Mode" description="Choose experiments for everyone on this Runner. Switching the mode off remembers your choices."/>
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
  // A settings refresh creates fresh message objects even with no edits.
  const dirty = !!settings.developer && !equals(DeveloperSettingsSchema, dev, settings.developer);
  const active = developerActive(dev);
  const feedback = active && dev.experiments.some(e => e.id === 'workspace-feedback' && e.enabled);
  const loadWorkspaces = feedback || (active && !!settings.developer && developerActive(settings.developer));
  useEffect(() => {
    setListError('');
    if (!loadWorkspaces) { setWorkspaces(undefined); return; }
    const controller = new AbortController();
    void api.listCollections({}, {signal:controller.signal, timeoutMs:10000}).then(result => {
      if (!controller.signal.aborted) setWorkspaces(result.collections.filter(c => c.state === 'ready'));
    }, failure => { if (!controller.signal.aborted) setListError(settingsError(failure, 'load')); });
    return () => controller.abort();
  }, [loadWorkspaces, api, attempt]);
  const unavailable = feedback && workspaces && dev.feedbackWorkspace && !workspaces.some(ws=>ws.id===dev.feedbackWorkspace);
  return <form className="runner-preferences agent-settings" onSubmit={async event => {
    event.preventDefault();
    if (!dirty || busy) return;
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
      <SettingsRow label="Developer Mode" htmlFor="developer-mode" description="Choose On to keep Developer Mode enabled across restarts. Runner default follows the launch channel. Off keeps your choices but resets the structured memory index.">
        <select id="developer-mode" disabled={busy} value={dev.mode} onChange={e=>setDev({...dev,mode:e.target.value})}>
          <option value="default">Runner default ({dev.defaultEnabled ? 'On' : 'Off'})</option>
          <option value="on">On</option><option value="off">Off</option>
        </select>
      </SettingsRow>
    </SettingsGroup>
    <SettingsGroup title="Experiments" description={active ? dev.experiments.filter(e => e.enabled).length + ' of ' + dev.experiments.length + ' enabled. Turn on only the ones you want.' : 'Turn on Developer Mode to use these features.'}>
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
      <SettingsGroup title="Running Lazybox" description="Choose a launch in Run. Your saved Developer Mode preference overrides the app default.">
        <SettingsRow label="Developer" description="Latest main in Dev. Keeps your sessions and enables Developer Mode by default."><code>make developer</code></SettingsRow>
        <SettingsRow label="Production" description="Latest main in Working. Uses separate data and defaults to Developer Mode off."><code>make production</code></SettingsRow>
        <SettingsRow label="Fake setup" description="Start fresh on this branch with simulated accounts. Leaves Dev and Working running."><code>make fake-setup</code></SettingsRow>
        <SettingsRow label="Live editing" description="Run in a terminal for hot reload while editing the checkout."><code>make dev</code></SettingsRow>
        <SettingsRow label="Test with an agent" description="Use simulated accounts on this branch. Help → Send feedback → Draft UI test prepares a request you can watch in Agent browser."><code>test-lazybox-ui</code></SettingsRow>
      </SettingsGroup>
      {!feedback && listError && <p role="alert">{listError} <button type="button" onClick={()=>setAttempt(n=>n+1)}>Retry workspace list</button></p>}
      <Diagnostics settings={settings} workspaces={workspaces}/>
    </>}
    <div className="settings-savebar">
      {error ? <p role="alert">{error}</p> : <p className="settings-dirty">{dirty ? 'Unsaved changes' : ''}</p>}
      <button className="primary" type="submit" disabled={busy || !dirty || (feedback && !workspaces)}>{busy ? 'Saving…' : 'Save developer settings'}</button>
    </div>
  </form>;
}

// Inspect only on demand. Keep event metadata in memory, never the payloads.
function Diagnostics({settings,workspaces}: {settings: RunnerSettings; workspaces?: {id:string;name:string}[]}) {
  const {api} = useRunner();
  const [sessions,setSessions] = useState<{id:string;title:string}[]>([]);
  const [sessionId,select] = useState('');
  const [trace,setTrace] = useState<ReturnType<typeof traceRows>>();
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
    setError(''); setTrace(undefined);
    void api.readSessionTail({sessionId,maxBytes:128<<10},{signal:ctrl.signal,timeoutMs:8000}).then(page=>{
      if (ctrl.signal.aborted) return;
      setTrace(traceRows(page.events));
    },e=>{if(!ctrl.signal.aborted)setError(settingsError(e,'load'));});
    return ()=>ctrl.abort();
  },[api,sessionId,refresh]);
  // Apply visibility before limiting the list. An older event counted in
  // the review must remain inspectable even after a noisy burst of tools.
  const visible = trace?.filter(row => internal || !row.internal) || [];
  const shown = visible.filter((row, i) => row.signal || i >= visible.length - 100);
  return <>
    <WorkspaceFeedbackReview workspaces={workspaces} clearTrace={() => {
      select(''); setTrace(undefined); setError(''); showInternal(false);
    }} inspect={chat => {
      setSessions(list => list.some(s => s.id === chat.id) ? list : [chat, ...list]);
      setTrace(undefined); showInternal(false); select(chat.id); reload(n => n+1);
      document.getElementById('dev-trace')?.focus();
    }}/>
    <SettingsGroup title="Diagnostics" description="Inspect this Runner without changing the conversation.">
    <details><summary>Inspect agent instructions</summary>
      <p>Current Runner defaults. Repository guidance and live conversation updates are separate.</p>
      {Object.entries({Shared:settings.context,Claude:settings.claudeContext,Codex:settings.codexContext}).map(([label,text])=>text &&
        <div key={label}><strong>{label}</strong><p style={{whiteSpace:'pre-wrap',overflowWrap:'anywhere'}}>{text}</p></div>)}
    </details>
    <SettingsRow label="Execution trace" htmlFor="dev-trace" description="The latest 100 visible events plus earlier review signals in the sampled history. Message text and tool payloads are hidden.">
      <select id="dev-trace" value={sessionId} onChange={e=>{setTrace(undefined); select(e.target.value);}}>
        <option value="">Choose a conversation…</option>
        {sessions.map(s=><option key={s.id} value={s.id}>{s.title||s.id}</option>)}
      </select>
    </SettingsRow>
    {error && <p role="alert">{error}</p>}
    {sessionId && <>
      <div className="dev-trace-controls">
        <label><input type="checkbox" checked={internal} onChange={e=>showInternal(e.target.checked)}/> Show internal events</label>
        <button type="button" onClick={()=>reload(n=>n+1)}>Refresh trace</button>
      </div>
      {!trace && !error && <p role="status">Loading trace…</p>}
      {trace && <pre className="dev-trace" tabIndex={0}>{shown.length ? shown.map(row =>
        <span key={row.line} data-signal={row.signal}>{row.line}{'\n'}</span>) : 'No matching events'}</pre>}
    </>}
  </SettingsGroup></>;
}
