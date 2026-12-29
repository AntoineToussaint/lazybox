import type { ReactNode } from 'react';
import type { ExtraProps } from 'react-markdown';
import { Icon } from './Icons';
import { calloutLabel, parseCallout, type CalloutKind } from './artifact-reader';
import './markdown-quote.css';

/** The few hast shapes the callout plugin reads and rewrites. */
export type HastNode = { type: string; tagName?: string; position?: { start: { line: number } }; value?: string; properties?: Record<string, unknown>; children?: HastNode[] };
export type HastNodeProp = ExtraProps['node'];
export const textOf = (node: HastNode | HastNodeProp | undefined): string => !node ? '' : node.type === 'text' ? (node as HastNode).value || '' : ((node as HastNode).children || []).map(child => textOf(child)).join('');

/**
 * Blockquotes that open with `[!NOTE]` or a bold label (`**Warning**`,
 * `**Decision:**`) become callouts: the label leaves the text and becomes
 * `data-callout` (and `data-callout-title`) on the blockquote.
 */
export function rehypeCallouts() {
  const visit = (node: HastNode) => {
    for (const child of node.children || []) visit(child);
    if (node.tagName !== 'blockquote') return;
    const paragraph = node.children?.find(child => child.type === 'element');
    if (paragraph?.tagName !== 'p' || !paragraph.children?.length) return;
    const [first, second] = paragraph.children;
    const start = first.type === 'text' ? first.value || '' : first.tagName === 'strong' ? `**${textOf(first)}**${second?.type === 'text' ? second.value : ''}` : '';
    const callout = parseCallout(start);
    if (!callout) return;
    if (first.type === 'text') first.value = callout.rest;
    else {
      paragraph.children.shift();
      if (second?.type === 'text') second.value = (second.value || '').replace(/^\s*:?\s*/, '');
    }
    // A label alone on its first line leaves a line break or nothing behind.
    while (paragraph.children.length && ((paragraph.children[0].type === 'text' && !paragraph.children[0].value?.trim()) || paragraph.children[0].tagName === 'br')) paragraph.children.shift();
    if (!paragraph.children.length) node.children = node.children!.filter(child => child !== paragraph);
    node.properties = { ...node.properties, dataCallout: callout.kind, dataCalloutTitle: callout.title };
  };
  return (tree: HastNode) => visit(tree);
}

const calloutIcon: Record<CalloutKind, string> = { note: 'notes', tip: 'sparkle', important: 'alert', warning: 'alert', caution: 'alert', decision: 'check',
  finding:'search', recommendation:'arrowRight', verified:'check', risk:'alert', limitation:'alert', blocker:'cross',
  evidence:'file-text', principle:'notes', metrics:'chart', comparison:'panels' };

export function MarkdownQuote({ node, children }: ExtraProps & { children?: ReactNode }) {
  const kind = node?.properties?.dataCallout as CalloutKind | undefined;
  if (!kind) return <blockquote>{children}</blockquote>;
  const title = String(node?.properties?.dataCalloutTitle || '');
  if (kind === 'principle') return <blockquote className="doc-principle">{title && <strong>{title}</strong>}{children}</blockquote>;
  if (kind === 'evidence') return <details className="doc-evidence"><summary>{title || 'Evidence'}</summary>{children}</details>;
  return <aside className={`doc-callout is-${kind}`} role="note" aria-label={title ? `${calloutLabel[kind]}: ${title}` : calloutLabel[kind]}>
    <div className="doc-callout-head"><span className="doc-callout-icon"><Icon name={calloutIcon[kind]} size={12}/></span><strong>{calloutLabel[kind]}</strong>{title && <span className="doc-callout-title">{title}</span>}</div>
    <div className="doc-callout-body">{children}</div>
  </aside>;
}
