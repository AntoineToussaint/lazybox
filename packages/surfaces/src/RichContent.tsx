import { FigureTable } from './FigureTable';
import { rehypeReviewFindings } from './review-disclosures';
import { agentHighlight } from './agent-highlight';
import './agent-highlight.css';
import { CanSaveHelpSnippet, SaveHelpSnippet } from './SnippetProposal';
import { ApplyWindowArrangement, ReviewLayoutProposal, windowArrangements } from './layout-proposal';
import { actionEnabled, runAction } from './actions';
import { fileReference, type FileLink } from './file-reference';
import { preloadEditor } from './editor-loader';
import { isMac } from './workbench';
import { COMMAND_NAME, type SlashCommand } from './slash-commands';
import { createContext, Children, isValidElement, memo, useContext, useMemo, useState, type ReactNode } from 'react';
import { MermaidDiagram } from './MermaidDiagram';
import { MarkdownQuote, rehypeCallouts } from './MarkdownQuote';
import Markdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import './rich-content.css';
import { HighlightedCode } from './HighlightedCode';
import { contextMenu } from './ContextMenu';
import { codeBlockItems, fileLinkItems } from './chat-context-menu';
import type { OpenModifiers } from './file-links';
import { inlineRunItems, useRunnableBlock, useRunScope } from './code-runs';
import { inlineCommand, pathProgramsIn, programAt } from './code-run';
import { ConversationSourceContext, conversationSourceFromLink } from './conversation-source';
import { headingSlug } from './docs-model';
import { codeAddress } from './web-address';


// Only candidate links subscribe to composer changes. Re-rendering all the
// markdown in a long transcript on every keystroke is expensive.
export const ReplyCommands = createContext<{
  find(name: string): SlashCommand | undefined;
  insertCommand(command: SlashCommand): void;
} | undefined>(undefined);

function ReplyCommand({ text, fallback }: { text: string; fallback: ReactNode }) {
  const commands = useContext(ReplyCommands);
  const command = commands?.find(text.slice(1));
  if (!commands || !command || command.unsupported) return fallback;
  return <button type="button" className="file-reference inline-command" disabled={!!command.disabled}
    title={command.disabled || `Insert ${text} in the message box`} onClick={() => commands.insertCommand(command)}>{text}</button>;
}

function Copy({text}:{text:string}) {
 const [state,setState]=useState('Copy');
 return <button type="button" aria-label="Copy code" onClick={()=>void navigator.clipboard.writeText(text).then(()=>setState('Copied'),()=>setState('Copy failed'))}>{state}</button>;
}
/** `runnable`: a block of a message's Markdown, which can offer Run when it is a shell block in an agent's message (code-runs.tsx). */
export const CodeBlock=memo(function CodeBlock({text,language='',label,runnable=false,action,offset}:{text:string;language?:string;label?:string;runnable?:boolean;offset?:number;action?:ReactNode}) {
 const canSaveSnippet = useContext(CanSaveHelpSnippet);
 if (canSaveSnippet && (language === 'lazybox-snippet' || (language === 'yaml' && /^\s*-\s+key:/u.test(text)))) action = <SaveHelpSnippet key={text} yaml={text}/>;
 const reviewLayout = useContext(ReviewLayoutProposal);
 if (language === 'lazybox-layout' && reviewLayout) action = <button type="button" onClick={() => reviewLayout(text)}>Review layout</button>;
 const run=useRunnableBlock(text,language,runnable,offset);
 const name=label||language||'Text';
 return <div className={'code-block'+(run?' is-runnable':'')} tabIndex={run?0:undefined} role={run?'group':undefined} aria-label={run?`${name} commands`:undefined} aria-keyshortcuts={run?'Enter Alt+Enter':undefined} onKeyDown={run?.onKeyDown}
  onContextMenu={contextMenu('code-block',()=>run?[...run.menu(),'separator',...codeBlockItems(text,language)]:codeBlockItems(text,language),{text,language})}>
  <header><span>{name}</span>{run||action?<span className="code-block-actions">{run?.header}{action}<Copy text={text}/></span>:<Copy text={text}/>}</header>
  <pre aria-label={label||`${language||'Plain text'} code`}><HighlightedCode text={text} language={language}/></pre>
  {run?.footer}</div>;
});
const mermaidSource=(text:string)=><CodeBlock text={text} language="mermaid"/>;
function codeText(node:ReactNode):string {if(typeof node==='string')return node;if(Array.isArray(node))return node.map(codeText).join('');return '';}
const components={
 table: FigureTable,
 blockquote: MarkdownQuote,
 pre:({children,node}:{children?:ReactNode;node?:{position?:{start:{offset?:number}}}})=>{
  const child=Children.toArray(children)[0];
  if(!isValidElement<{className?:string;children?:ReactNode}>(child))return <pre>{children}</pre>;
  const language=/language-([^\s]+)/.exec(child.props.className||'')?.[1]?.toLowerCase()||'';
  const text=codeText(child.props.children).replace(/\n$/,'');
  return language==='mermaid'?<MermaidDiagram text={text} sourceView={mermaidSource}/>:<CodeBlock text={text} language={language} runnable offset={node?.position?.start.offset}/>;
 },
 a:({href,children}:{href?:string;children?:ReactNode})=>href&&/^https?:\/\//i.test(href)?<a href={href} target="_blank" rel="noopener noreferrer">{children}</a>:<span className="content-reference">{children}</span>,
 // Inline code that is one web address (`http://localhost:3000/`) opens like a bare link. A
 // block's code is drawn by `pre` above, which reads these children as text.
 code:({className,children}:{className?:string;children?:ReactNode})=>{
  const url=!className?codeAddress(codeText(children)):'';
  return url?<a href={url} target="_blank" rel="noopener noreferrer"><code>{children}</code></a>:<code className={className}>{children}</code>;
 },
 // Do not load external images from model output just by viewing a message.
 img:({alt}:{alt?:string})=><span className="content-reference">{alt||'Image reference'}</span>,
};
const fileTitle=`Open file · ${isMac?'⌥':'Alt+'}click for a quick look · ${isMac?'⌘':'Ctrl+'}click to open beside`;
/** All agent-authored prose uses this renderer, including help and planning.
 * Raw HTML is never interpreted; code and diagram source remain copyable. */
/** `onOpenFile` gets the click's modifiers: Alt asks for a quick look, Cmd/Ctrl for the file beside the current one. */
/**
 * A document the app ships (the in-app documentation, DocsViewer.tsx): its
 * relative links and anchors stay inside the viewer, its images are the
 * bundled files, and headings get GitHub-style ids for anchors to land on.
 */
export type RichDocument = { link(href: string): void; image(src: string): string | undefined };
const headingText=(node:ReactNode):string=>typeof node==='string'||typeof node==='number'?String(node):Array.isArray(node)?node.map(headingText).join(''):isValidElement<{children?:ReactNode}>(node)?headingText(node.props.children):'';
function documentComponents(doc:RichDocument){
 const heading=(Tag:'h1'|'h2'|'h3'|'h4')=>({children}:{children?:ReactNode})=><Tag id={headingSlug(headingText(children))}>{children}</Tag>;
 return {
  h1:heading('h1'),h2:heading('h2'),h3:heading('h3'),h4:heading('h4'),
  a:({href,children}:{href?:string;children?:ReactNode})=>!href?<span>{children}</span>:/^(https?:|mailto:)/i.test(href)?components.a({href,children}):<a href={href} className="doc-link" onClick={event=>{event.preventDefault();doc.link(href);}}>{children}</a>,
  img:({src,alt}:{src?:string;alt?:string})=>{const url=typeof src==='string'?doc.image(src):undefined;return url?<img src={url} alt={alt||''} loading="lazy"/>:<span className="content-reference">{alt||'Image'}</span>;},
 };
}
// Attach the attribute to the Markdown tree. A fresh paragraph component
// on every delta would replace the text nodes holding native selections.
function rehypeHighlight(highlight: NonNullable<ReturnType<typeof agentHighlight>>) {
 return () => (tree: { children: { tagName?: string; position?: {start: {offset?: number}}; properties?: Record<string, unknown> }[] }) => {
  const last = tree.children.at(-1);
  if (last?.tagName === 'p' && last.position?.start.offset === highlight.start) {
   last.properties = {...last.properties, 'data-agent-highlight': highlight.tone};
  }
 };
}

export const RichContent=memo(function RichContent({text,onOpenFile,document:doc,agentReply}:{agentReply?:boolean;text:string;onOpenFile?(reference:FileLink,how:OpenModifiers):void;document?:RichDocument}) {
 const highlight=agentReply?agentHighlight(text):undefined;
 const fileMenu=(file:FileLink)=>contextMenu('file-link',()=>fileLinkItems(file,onOpenFile!),file);
 // In an agent's message, inline code that reads as a command offers to run it, from its menu only.
 const arrangeWindows = useContext(ApplyWindowArrangement);
 const run=useRunScope();
 const openSource = useContext(ConversationSourceContext);
 const programs=useMemo(()=>run?pathProgramsIn(text):[],[run,text]);
 const rawJSON=useMemo(()=>{if(doc||text.length>200000||!/^\s*[\[{]/.test(text))return false;try{JSON.parse(text);return true;}catch{return false;}},[text,doc]);
 const docComponents=useMemo(()=>doc?documentComponents(doc):undefined,[doc]);
 if(docComponents)return <div className="rich-content rich-document"><Markdown remarkPlugins={[remarkGfm]} rehypePlugins={[rehypeCallouts]} components={{...components,...docComponents}}>{text}</Markdown></div>;
 return <div className="rich-content">{rawJSON?<CodeBlock text={text} language="json"/>:<Markdown remarkPlugins={[remarkGfm]} rehypePlugins={[...(agentReply ? [rehypeCallouts, rehypeReviewFindings] : []), ...(highlight ? [rehypeHighlight(highlight)] : [])]} components={{...components,
 a:({href,children})=>{
  if (arrangeWindows && href?.startsWith('#lazybox-arrange-')) {
    const choice = href.slice('#lazybox-arrange-'.length);
    const label = windowArrangements.get(choice);
    if (label) return <button className="file-reference" onClick={() => arrangeWindows(choice)}>{label}</button>;
  }
  if (href === '#lazybox-add-subscription' && actionEnabled('settings.open')) {
    return <button className="file-reference" onClick={() => runAction('settings.open', 'add-subscription')}>{children}</button>;
  }
  const source = openSource && href && conversationSourceFromLink(href);
  if (source) return <a href={href} onClick={event => { event.preventDefault(); openSource(source); }}>{children}</a>;
  const file=href&&fileReference(href);return file&&onOpenFile?<button className="file-reference" title={fileTitle} onPointerEnter={preloadEditor} onClick={event=>onOpenFile(file,event)} onContextMenu={fileMenu(file)}>{children}</button>:components.a({href,children});},
 code:({children,className,node})=>{
  if (!className && typeof children === 'string') {
    const file = fileReference(children, 'automatic');
    const link = file && onOpenFile && <button className="file-reference inline-file" title={fileTitle} onPointerEnter={preloadEditor} onClick={event=>onOpenFile(file,event)} onContextMenu={fileMenu(file)}>{children}</button>;
    if (agentReply && children.startsWith('/') && COMMAND_NAME.test(children.slice(1))) {
      return <ReplyCommand text={children} fallback={link || <code>{children}</code>}/>;
    }
    if (link) return link;
  }
  if(!className&&typeof children==='string'&&codeAddress(children))return components.code({className,children});
  const command=run&&!className&&typeof children==='string'?inlineCommand(children,programAt(programs,node?.position?.start.offset)):'';
  return <code className={className} onContextMenu={command?contextMenu('inline-code',()=>inlineRunItems(run!.host,run!.messageId,command,run!.text,node?.position?.start.offset),{text:children,command}):undefined}>{children}</code>;}
 }}>{text}</Markdown>}</div>;
});
