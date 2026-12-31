import { percentLabel } from './usage-model';
import { useMemo, useState } from 'react';
import { describeToolBrief, THINKING } from './tool-lines';
import type { TranscriptMessage } from './transcript-model';

const textSize = (bytes: number) => bytes < 1000 ? `${bytes} B` : bytes < 1_000_000
  ? `${Number((bytes / 1000).toFixed(1))} kB` : `${Number((bytes / 1_000_000).toFixed(1))} MB`;

type Item = { key: string; label: string; bytes: number; preview: string; input?: string; outputBytes?: number; status?: string };
type Group = { name: string; bytes: number; items: Item[] };

function contributors(messages: readonly TranscriptMessage[]) {
  const tools = new Map<string, Group>(), chat = new Map<string, Group>();
  const encoder = new TextEncoder();
  function add(groups: Map<string, Group>, name: string, item: Item) {
    const group = groups.get(name) ?? {name, bytes: 0, items: []};
    group.bytes += item.bytes;
    group.items.push(item);
    groups.set(name, group);
  }
  for (let i = messages.length - 1; i >= 0; i--) {
    const message = messages[i];
    if (message.compaction) break;
    if (message.text && (message.type === 'operation_accepted' || message.type === 'message_delta')) {
      const name = message.type === 'message_delta' ? 'Assistant replies' : 'Your messages';
      add(chat, name, {key: message.id, label: message.text.trim().split('\n',1)[0].slice(0,100),
        bytes: encoder.encode(message.text).length, preview: message.text.slice(0,500)});
    }
    for (const tool of message.tools || []) {
      if (tool.name === THINKING) continue;
      const title = describeToolBrief(tool);
      const input = typeof tool.input === 'string' ? tool.input : JSON.stringify(tool.input) ?? '';
      const outputBytes = tool.outputBytes ?? encoder.encode(tool.output ?? '').length;
      add(tools, tool.name, {key: message.id+'/'+tool.id, label: [title.verb,title.target].filter(Boolean).join(' ') || tool.name,
        bytes: encoder.encode(input).length + outputBytes, input: input.slice(0,500),
        preview: tool.output?.slice(0,500) ?? '', outputBytes, status: tool.status});
    }
  }
  const largest = (a: {bytes:number}, b: {bytes:number}) => b.bytes - a.bytes;
  for (const group of [...tools.values(), ...chat.values()]) group.items.sort(largest);
  return {tools: [...tools.values()].sort(largest), chat: [...chat.values()].sort(largest)};
}

function ContributorGroup({group, tool}: {group: Group; tool?: boolean}) {
  const [open, setOpen] = useState(false);
  const [limit, setLimit] = useState(20);
  const count = group.items.length;
  return <details className="context-group" onToggle={event => setOpen(event.currentTarget.open)}>
    <summary><span title={group.name}>{group.name}</span>
      <small>{count} {tool ? 'call' : 'message'}{count === 1 ? '' : 's'}</small><small>{textSize(group.bytes)}</small>
    </summary>
    {open && <div className="context-items">
      {group.items.slice(0,limit).map(item => <details key={item.key}>
        <summary><span title={item.label}>{item.label}</span><small>{textSize(item.bytes)}</small></summary>
        {item.status && <small>{item.status} · Input {textSize(item.bytes - (item.outputBytes ?? 0))} · Output {textSize(item.outputBytes ?? 0)}</small>}
        {item.input && <pre aria-label="Input">{item.input}</pre>}
        {item.preview && <pre aria-label={tool ? 'Output' : 'Message'}>{item.preview}</pre>}
      </details>)}
      {limit < count && <button onClick={() => setLimit(limit + 20)}>Show {Math.min(count - limit,20)} more</button>}
    </div>}
  </details>;
}

export function ObservedContributors({messages}: {messages: readonly TranscriptMessage[]}) {
  const {tools, chat} = useMemo(() => contributors(messages), [messages]);
  const mcp = messages.findLast(message => message.mcp)?.mcp;
  const sections = [
    {label:'Tool calls', groups:tools, color:'var(--chart-3)', tool:true},
    {label:'Messages', groups:chat, color:'var(--chart-5)', tool:false},
  ].filter(section => section.groups.length).map(section => ({
    ...section, bytes:section.groups.reduce((sum,group)=>sum+group.bytes,0),
  }));
  const total = sections.reduce((sum,section)=>sum+section.bytes,0);
  return <>
    {sections.length > 0 && <section className="context-deferred" aria-label="Transcript size">
      <div className="context-section-label">Loaded transcript<span>Size · % of text</span></div>
      {sections.map(({label,groups,bytes,color,tool}) =>
        <details className="context-category" key={label}>
          <summary className="context-row">
            <span className="context-swatch" style={{background:color}}/>
            <span>{label} <span className="context-chevron">›</span></span>
            <span title={bytes.toLocaleString()+' bytes'}>{textSize(bytes)}</span>
            <span>{bytes < total && bytes / total > 0.999 ? '>99.9%' : percentLabel(total ? bytes * 100 / total : undefined)}</span>
          </summary>
          <div className="context-contributors">
            {groups.map(group => <ContributorGroup key={group.name} group={group} tool={tool}/>)}
          </div>
        </details>)}
      <p className="telemetry-note">Text since the last observed compaction. Codex reports token counts for the whole request only.</p>
    </section>}
    {!!mcp?.servers.length && <section className="context-contributors" aria-label="MCP tools">
      <details><summary>MCP tools<small>{mcp.servers.length} {mcp.servers.length===1 ? 'server' : 'servers'}</small></summary>
      {mcp.servers.map(server => <details key={server.name}>
        <summary><span>{server.name}</span><small>{server.status} · {server.tools} tools</small></summary>
        <div className="context-items">{server.toolNames.map(name => <div key={name}>{name}</div>)}
          {server.tools > server.toolNames.length && <small>Some tool names were not reported.</small>}
        </div>
      </details>)}
      <p className="telemetry-note">{mcp.more ? 'Partial list' : 'Inventory'} from the latest /mcp report. Availability alone doesn’t imply context usage.</p></details>
    </section>}
  </>;
}
