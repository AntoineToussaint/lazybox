import { useEffect, useRef, useState } from 'react';
import type { PullDiscussionEntry, PullDiscussionPage } from '@lazybox/protocol';
import { useTrackedItems } from './useTrackedPulls';
import { useRunner } from './RunnerContext';
import { useAgentDraft, useWorkConversation } from './use-pr-draft';
import { classifyCommit } from './pr-classification';
import { humanError } from './human-error';
import { RichContent } from './RichContent';
type DiscussionTarget = {
  key: string; collectionId: string; title: string; url: string;
  detail: string; failingChecks: readonly {name:string;url:string}[];
};

const sections = {overview:'Overview', conversation:'Conversation', reviews:'Reviews', inline:'Code comments', commits:'Commits'} as const;
type Section = keyof typeof sections;

export function PullDiscussion({pull}:{pull:DiscussionTarget}) {
  const {api} = useRunner();
  const collectionId = pull.collectionId, key = pull.key;
  const [section,setSection] = useState<Section>('overview');
  const [page,setPage] = useState(1), [revision,refresh] = useState(0);
  const [data,setData] = useState<PullDiscussionPage>(), [error,setError] = useState('');
  const [unread,setUnread] = useState(false), [marking,setMarking] = useState(false);
  const request = useRef(0);
  const [posted, setPosted] = useState('');
  const [target,setTarget] = useState<PullDiscussionEntry | 'general'>();
  useEffect(() => {
    const controller = new AbortController();
    ++request.current;
    setData(undefined); setError('');
    api.readPullDiscussion({collectionId,ref:{provider:'github',key},section,page},{signal:controller.signal,timeoutMs:30000}).then(
      result => { if (!controller.signal.aborted) setData(result); },
      e => { if (!controller.signal.aborted) setError(humanError(e)); });
    return () => controller.abort();
  },[api,collectionId,key,section,page,revision]);
  const mark = async (entry:PullDiscussionEntry) => {
    const generation=request.current;
    setMarking(true);
    try {
      const result=await api.markPullComment({collectionId,ref:{provider:'github',key},key:entry.key,version:entry.version,read:!entry.read});
      if(generation===request.current)setData(old=>old && {...old,entries:old.entries.map(row=>row.key===entry.key ? {...row,read:result.read}:row)});
    } catch(e){if(generation===request.current)setError(humanError(e));}
    finally{setMarking(false);}
  };
  const comments=section==='conversation'||section==='reviews'||section==='inline';
  return <section className="pr-discussion" aria-label={`PR details for ${key}`}>
    <nav aria-label="PR detail sections">{(Object.keys(sections) as Section[]).map(id=><button type="button" key={id} aria-pressed={section===id} onClick={()=>{setSection(id);setPage(1);}}>{sections[id]}</button>)}
      <button type="button" onClick={()=>refresh(v=>v+1)}>Refresh</button></nav>
    {error && <p role="alert">{error}</p>}
    {!data && !error && <p role="status">Loading {sections[section].toLowerCase()}…</p>}
    {data && section==='overview' && <>
      <p>{pull.detail}</p>
      {pull.failingChecks.map(check=><p key={check.name+check.url}><strong>{check.name}</strong> {check.url && <a href={check.url} target="_blank" rel="noreferrer">Failure log</a>}</p>)}
      {!!data.labels.length && <p aria-label="GitHub labels">{data.labels.join(' · ')}</p>}
      {data.description ? <RichContent text={data.description}/> : <p>No PR description.</p>}
    </>}
    {data && section!=='overview' && <>
      {comments && <label><input type="checkbox" checked={unread} onChange={e=>setUnread(e.target.checked)}/>Unread only</label>}
      {data.entries.filter(row=>!comments||!unread||!row.read).map(row=>{
        const kind = classifyCommit(row.body);
        return <article key={row.key} aria-label={row.author+' '+sections[section]}>
          <header><strong>{row.author || 'Unknown author'}</strong> {row.state} {row.path}
            {row.url && <a href={row.url} target="_blank" rel="noreferrer">{row.timestamp ? new Date(row.timestamp).toLocaleString() : 'View on GitHub'}</a>}</header>
          {section==='commits' && <small>{[kind.category,kind.scope,kind.breaking && 'Breaking change'].filter(Boolean).join(' · ')}</small>}
          <RichContent text={row.body}/>
          {comments && <footer><button type="button" disabled={marking} onClick={()=>void mark(row)}>{row.read?'Mark unread':'Mark read'}</button>
            <button type="button" disabled={!!target} onClick={()=>setTarget(row)}>{row.root ? 'Reply in thread':'Reply in conversation'}</button></footer>}
        </article>;
      })}
      {!data.entries.some(row=>!comments||!unread||!row.read) && <p>No {comments && unread?'unread ':''}entries on this page.</p>}
      {(page>1||data.nextPage>0) && <footer><button type="button" disabled={page===1} onClick={()=>setPage(page-1)}>Previous</button> Page {page} <button type="button" disabled={!data.nextPage} onClick={()=>setPage(data.nextPage)}>Next</button></footer>}
    </>}
    {posted && <p role="status">Comment posted. <a href={posted} target="_blank" rel="noreferrer">View on GitHub</a></p>}
    {!target && <button type="button" onClick={()=>setTarget('general')}>Add PR comment</button>}
    {target && <ReplyComposer pull={pull} target={target} close={()=>setTarget(undefined)} sent={url=>{setPosted(url);setTarget(undefined);refresh(v=>v+1);}}/>}
  </section>;
}

function ReplyComposer({pull,target,close,sent}:{pull:DiscussionTarget;target:PullDiscussionEntry|'general';close():void;sent(url:string):void}){
  const {api}=useRunner();
  const {links} = useTrackedItems();
  const source = links.find(link => link.collectionId === pull.collectionId && link.role === 'delivers' && link.item?.ref?.provider === 'github' && link.item.ref.key === pull.key)?.sessionId;
  const session=useWorkConversation(pull.collectionId,source || '',false);
  const draft=useAgentDraft(session?.collectionId === pull.collectionId ? session : undefined);
  const [body,setBody]=useState(''),[busy,setBusy]=useState(false),[error,setError]=useState('');
  const operation=useRef(crypto.randomUUID());
  const thread=target==='general'?undefined:target;
  const key=pull.key;
  const edit=(value:string)=>{setBody(value);operation.current=crypto.randomUUID();setError('');};
  const submit=async(content:string)=>{
    setBusy(true);setError('');
    try{
      const text=thread && !thread.root && thread.url ? `In reply to ${thread.url}\n\n${content}` : content;
      const receipt = await api.replyToPull({collectionId:pull.collectionId,ref:{provider:'github',key},root:thread?.root||0n,body:text,operationId:operation.current},{timeoutMs:30000});
      sent(receipt.url);
    }catch(e){setError(humanError(e));}finally{setBusy(false);}
  };
  const askAgent=async(post:boolean)=>{
    try {
      const answer=await draft.ask('reply',key,[thread?.url||pull.url,thread?.body||pull.title,body]);
      if(!answer)return;
      const text=post ? answer+'\n\n— '+(session?.provider || 'Agent')+' via Lazybox' : answer;
      edit(text);
      if(post)await submit(text);
    }catch(e){setError(humanError(e));}
  };
  return <div className="pr-reply"><label>{thread ? `Reply to ${thread.author}`:'New PR comment'}<textarea autoFocus value={body} disabled={busy||draft.waiting} onChange={e=>edit(e.target.value)}/></label>
    <footer><button type="button" disabled={busy||draft.waiting||!draft.available} title={source ? draft.unavailableReason : 'No source conversation linked to this PR'} onClick={()=>void askAgent(false)}>{draft.waiting?'Drafting…':'Draft with agent'}</button>
      <button type="button" disabled={busy||draft.waiting||!draft.available} title="Generate a reply and publish it through the connected GitHub account" onClick={()=>void askAgent(true)}>Post agent reply</button>
      <button type="button" disabled={busy} onClick={close}>Cancel</button>
      <button type="button" disabled={busy||draft.waiting||!body.trim()} onClick={()=>void submit(body)}>{busy?'Posting…':'Post to GitHub'}</button></footer>
    {(error||draft.error) && <p role="alert">{error||draft.error}</p>}</div>;
}
