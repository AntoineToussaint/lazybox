type Item = { id: string; owner?: string; blockedBy?: string; evidence?: string; dependsOn?: string[]; text: string; status: 'todo' | 'done' };

export function todoProgress(content: string) {
  const { items } = JSON.parse(content) as { items: Item[] };
  return { total: items.length, remaining: items.filter(item => item.status === 'todo').length };
}

export function todoMarkdown(content: string) {
  const list = JSON.parse(content) as { items: Item[] };
  return list.items.map(item => `- [${item.status === 'done' ? 'x' : ' '}] ${item.text}`).join('\n');
}

export function TodoList({ content, remainingOnly, disabled, onSave }: { content: string; remainingOnly: boolean; disabled: boolean; onSave(body: string): void }) {
  const list = JSON.parse(content) as { schema: string; items: Item[] };
  return <ol className="artifact-checklist" aria-label="Checklist items">{list.items.map((item, index) =>
    <li key={item.id} hidden={remainingOnly && item.status === 'done'} data-status={item.status}
      data-manual={item.status === 'todo' && (item.owner === 'you' || /^You:/i.test(item.text.trim())) || undefined}>
    <label><span className="task-index" aria-hidden="true">{String(index + 1).padStart(2, '0')}</span>
    <input type="checkbox" checked={item.status === 'done'} disabled={disabled} onChange={event => {
      const status = event.target.checked ? 'done' : 'todo';
      const items = list.items.map(entry => entry.id === item.id ? { ...entry, status } : entry);
      onSave(JSON.stringify({ ...list, items }, null, 2));
    }}/><span className="task-text">{item.owner === 'you' && !/^You:/i.test(item.text.trim()) ? 'You: ' : ''}{item.text}
      {item.status === 'todo' && item.blockedBy && <small> · Waiting for {item.blockedBy}</small>}
      {item.status === 'todo' && !!item.dependsOn?.length && <small> · After {item.dependsOn.map(id => list.items.find(row => row.id === id)?.text || id).join(', ')}</small>}
      {item.status === 'done' && item.evidence && <small> · Reported · {item.evidence}</small>}
    </span>
  </label></li>)}</ol>;
}
