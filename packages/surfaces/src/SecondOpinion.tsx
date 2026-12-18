import { useEffect, useRef, useState } from 'react';
import { DialogHeader, DraggableDialog } from './DraggableDialog';
import { ModelPicker } from './ModelPicker';
import { useProviderAvailability } from './useProviderAvailability';
import { profileModels, modelName } from './conversation-model';
import { reviewerStanding } from './review-model';
import { subscriptionName } from './subscription-model';
import { useRunner } from './RunnerContext';
import { copyText } from './ContextMenu';
import { humanError } from './human-error';
import './second-opinion.css';

const angles = {
  'Second opinion': 'What would you recommend, and why?',
  Challenge: 'What is the strongest objection or overlooked risk?',
  Simplify: 'What is the simplest way to achieve this?',
  Explain: 'Explain this in plain language with a short example.',
};
const clip = (text:string, size:number) => Array.from(text).slice(0,size).join('');

export function SecondOpinion({sessionId, source, provider, onClose, onAdd}: {
  sessionId: string; source: string; provider: string; onClose(): void; onAdd?: (answer:string) => void;
}) {
  const {api,info} = useRunner();
  const {report,error:probeError} = useProviderAvailability();
  const dialog = useRef<HTMLDialogElement>(null);
  const control = useRef<AbortController | undefined>(undefined);
  const [excerpt,setExcerpt] = useState(() => clip(source,2000));
  const [question,setQuestion] = useState(source ? angles['Second opinion'] : '');
  const [chosen,setChosen] = useState<string>();
  const [selectedModel,setModel] = useState<string>();
  const [answer,setAnswer] = useState('');
  const [author,setAuthor] = useState('');
  const [busy,setBusy] = useState(false);
  const [error,setError] = useState('');
  const standing = reviewerStanding(report);
  const profiles = (info?.profiles || []).filter(p => ['claude','codex'].includes(p.provider));
  const available = profiles.filter(p => !standing.providers.has(p.provider) && !standing.profiles.has(p.id));
  const suggested = available.find(p => p.provider !== provider)?.id;
  // Pin the previewed destination. An availability refresh must never reroute text.
  useEffect(() => {
    if (report && chosen === undefined) setChosen(suggested || '');
  }, [chosen, report, suggested]);
  const profileId = chosen || '';
  const profile = available.find(p => p.id === profileId);
  const models = profileModels(report,profile?.provider || '',profileId);
  const model = selectedModel ?? models.find(m => /(?:^|[- ])(?:mini|haiku)(?:[- ]|$)/i.test(m.value))?.value ?? '';
  useEffect(() => {
    dialog.current?.showModal();
    return () => control.current?.abort();
  },[]);
  const stop = () => { control.current?.abort(); control.current = undefined; setBusy(false); };
  const close = () => { stop(); onClose(); };
  const ask = async () => {
    if (busy || !profile || !question.trim()) return;
    const c = new AbortController();
    control.current = c;
    setAuthor(subscriptionName(profile,profileId) + (model ? ' · '+modelName(model,models) : ''));
    setBusy(true); setAnswer(''); setError('');
    try {
      for await (const part of api.secondOpinion({sessionId, profileId, model, question, excerpt}, {signal:c.signal,timeoutMs:50000})) {
        if (c.signal.aborted) return;
        setAnswer(prev => prev + part.delta);
      }
    } catch(e) {
      if (!c.signal.aborted) setError(humanError(e));
    } finally {
      if (control.current === c) { control.current = undefined; setBusy(false); }
    }
  };
  return <DraggableDialog ref={dialog} className="opinion-dialog" aria-label="Second opinion" onCancel={close}>
    <DialogHeader><h2>Second opinion</h2><button type="button" aria-label="Dismiss opinion" onClick={close}>×</button></DialogHeader>
    <div className="opinion-fields">
      <div className="opinion-route">
        <label>Ask<select value={profileId} disabled={busy} onChange={e=>{setChosen(e.target.value);setModel(undefined);}}>
          <option value="" disabled>Choose an account</option>
          {profiles.map(p => <option key={p.id} value={p.id} disabled={!available.includes(p)}>{p.label ? (p.provider === 'codex' ? 'Codex' : 'Claude')+' · '+p.label : subscriptionName(p,p.id)}{!available.includes(p) ? ' (unavailable)' : ''}</option>)}
        </select></label>
        <ModelPicker key={profileId} models={models} value={model} disabled={busy || !profile} onChange={setModel}/>
      </div>
      {report && !available.length && <small>No Claude or Codex account is available. Check Settings → Subscriptions.</small>}
      {probeError && <small>{probeError}</small>}
      <label>Excerpt · {Array.from(excerpt).length} / 2,000
        <textarea rows={source ? 4 : 2} disabled={busy} value={excerpt} placeholder="Optional text for the other agent" onChange={e=>setExcerpt(clip(e.target.value,2000))}/>
      </label>
      {source !== clip(source,2000) && <small>Only the first 2,000 characters were included. Edit the excerpt before sending.</small>}
      <div className="opinion-angles">{Object.entries(angles).map(([name,text])=>
        <button key={name} type="button" disabled={busy} aria-pressed={question===text} onClick={()=>setQuestion(text)}>{name}</button>)}</div>
      <label>Question{question.length >= 950 && ` · ${Array.from(question).length} / 1,000`}<textarea rows={2} autoFocus disabled={busy} value={question} placeholder="What would you like to know?" onChange={e=>setQuestion(clip(e.target.value,1000))}/></label>
      <div className="opinion-actions"><small>Only these two fields are shared. No tools or chat history.</small>
        {busy ? <button type="button" onClick={()=>{stop();setError('Stopped');}}>Stop</button> :
          <button type="button" className="primary" disabled={!profile || !question.trim()} onClick={ask}>{author ? 'Ask again' : 'Ask'}</button>}
      </div>
      {author && <section className="opinion-result" aria-busy={busy}>
        <strong>{author}</strong>
        <p aria-live="polite">{answer || (busy ? 'Thinking…' : '')}</p>
        {error && <div role="status">{error}</div>}
        {answer && !busy && <div className="opinion-actions">
          <button type="button" onClick={()=>copyText(answer)}>Copy</button>
          <button type="button" disabled={!onAdd} onClick={()=>{onAdd?.(answer);close();}}>Add to draft</button>
        </div>}
      </section>}
    </div>
  </DraggableDialog>;
}
