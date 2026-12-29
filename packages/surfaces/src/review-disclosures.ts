import { textOf, type HastNode } from './MarkdownQuote';

const element = (tagName: string, children: HastNode[], className = ''): HastNode =>
  ({ type: 'element', tagName, properties: className ? { className: [className] } : {}, children });
const text = (value: string): HastNode => ({ type: 'text', value });
const contents = (node: HastNode) => (node.children || []).filter(n => n.type !== 'text' || n.value?.trim());
const card = (title: HastNode[], body: HastNode[]) => element('details', [
  element('summary', title), element('div', body, 'finding-detail'),
], 'inline-finding');

// A reviewer's numbered bold paragraphs can also arrive as an ordered
// list. Only group explicit findings with a body. Leave other prose alone.
export function rehypeReviewFindings() {
  return (tree: HastNode) => {
    if (!tree.children?.some(node => node.tagName === 'table' || /^h[1-6]$/.test(node.tagName || ''))) return;
    const result: HastNode[] = [];
    let findings = false;
    const blocks = contents(tree);
    for (let i = 0; i < blocks.length; i++) {
      const node = blocks[i];
      if (/^h[1-6]$/.test(node.tagName || '')) {
        findings = /^(?:review |key )?findings\b/i.test(textOf(node).trim());
      }
      if (node.tagName === 'table') {
        const [head, body] = contents(node);
        const labels = head && contents(head)[0];
        const rows = body && contents(body);
        if (labels && rows?.length && contents(labels).length === 2 &&
            /^findings?$/i.test(textOf(contents(labels)[0]).trim()) &&
            /^(?:my )?assessment$/i.test(textOf(contents(labels)[1]).trim()) &&
            rows.every(row => contents(row).length === 2 && contents(row).every(cell => textOf(cell).trim()))) {
          for (const row of rows) {
            const [title, answer] = contents(row);
            result.push(card(title.children!, [element('strong', contents(labels)[1].children!), element('p', answer.children!)]));
          }
          continue;
        }
      }
      if (findings && node.tagName === 'p' && contents(node)[0]?.tagName === 'strong' &&
          /^\d+[.)]\s/.test(textOf(contents(node)[0])) && blocks[i + 1]?.tagName === 'ul') {
        result.push(card(node.children!, [blocks[++i]]));
        continue;
      }
      if (findings && node.tagName === 'ol') {
        const items = contents(node);
        const cards = items.map((item, index) => {
          const parts = contents(item);
          const first = parts[0];
          if (!first) return;
          const title = first.tagName === 'p' ? contents(first)[0] : first;
          if (title?.tagName !== 'strong') return;
          const body = parts.slice(1);
          if (first !== title && contents(first).length > 1) body.unshift(element('p', first.children!.slice(1)));
          if (items.length === 1 && blocks[i + 1]?.tagName === 'ul') body.push(blocks[i + 1]);
          if (!body.length) return;
          return card([text((Number(node.properties?.start) || 1) + index + '. '), title], body);
        });
        if (cards.length && cards.every((c): c is HastNode => !!c)) {
          result.push(...cards);
          if (items.length === 1 && blocks[i + 1]?.tagName === 'ul') i++;
          continue;
        }
      }
      result.push(node);
    }
    if (result.some(node => node.tagName === 'details')) tree.children = result;
  };
}
