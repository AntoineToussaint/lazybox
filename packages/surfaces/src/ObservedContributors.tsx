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
  return <>
    {(tools.length > 0 || chat.length > 0) && <section className="context-contributors" aria-label="Transcript size">
      {tools.length > 0 && <><strong>Tools used</strong>{tools.map(group => <ContributorGroup key={group.name} group={group} tool/>)}</>}
      {chat.length > 0 && <><strong>Messages</strong>{chat.map(group => <ContributorGroup key={group.name} group={group}/>)}</>}
      <p className="telemetry-note">Loaded text since the last observed compaction. Codex doesn’t report tokens per tool.</p>
    </section>}
    {!!mcp?.servers.length && <section className="context-contributors" aria-label="MCP tools">
      <strong>MCP tools</strong>
      {mcp.servers.map(server => <details key={server.name}>
        <summary><span>{server.name}</span><small>{server.status} · {server.tools} tools</small></summary>
        <div className="context-items">{server.toolNames.map(name => <div key={name}>{name}</div>)}
          {server.tools > server.toolNames.length && <small>Some tool names were not reported.</small>}
        </div>
      </details>)}
      <p className="telemetry-note">{mcp.more ? 'Partial list' : 'Inventory'} from the latest /mcp report. Availability alone doesn’t imply context usage.</p>
    </section>}
  </>;
}
