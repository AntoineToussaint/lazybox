import { useMemo, useState } from 'react';
import type { Rendered } from './diagram-svg';

// Read geometry only. Never mount Mermaid's SVG, markup, styles or links in the DOM.
function flowGeometry(svg: string) {
  const root = new DOMParser().parseFromString(svg, 'image/svg+xml').documentElement;
  const box = root.getAttribute('viewBox');
  const nodes = [...root.querySelectorAll('g.node')].flatMap(node => {
    const translate = /translate\(\s*([-\d.]+)[,\s]+([-\d.]+)/.exec(node.getAttribute('transform') || '');
    if (!translate || node.parentElement?.closest('[transform]')) return [];
    const shape = node.querySelector('rect,foreignObject');
    const width = Number(shape?.getAttribute('width')) || 70;
    const height = Number(shape?.getAttribute('height')) || 40;
    return [{ x: Number(translate[1]), y: Number(translate[2]), width, height }];
  });
  const edges = [...root.querySelectorAll<SVGPathElement>('path.flowchart-link')].flatMap(path => {
    const d = path.getAttribute('d');
    if (!d || !nodes.length || path.closest('[transform]')) return [];
    // Match endpoints to node boundaries, including diagrams with custom edge IDs.
    function nearest(point: DOMPoint) {
      const distance = (node: typeof nodes[number]) => Math.hypot(Math.max(0, Math.abs(point.x-node.x)-node.width/2), Math.max(0, Math.abs(point.y-node.y)-node.height/2));
      return nodes.reduce((a,b) => distance(a) <= distance(b) ? a : b);
    }
    try {
      return [{ d, from: nearest(path.getPointAtLength(0)), to: nearest(path.getPointAtLength(path.getTotalLength())) }];
    } catch { return []; }
  });
  return { box, nodes, edges };
}

export function DiagramConnections({ svg }: { svg: string }) {
  const { box, nodes, edges } = useMemo(() => flowGeometry(svg), [svg]);
  const [hover, setHover] = useState(-1);
  if (!box || !edges.length) return null;
  const active = nodes[hover];
  const paths = active ? edges.filter(edge => edge.from === active || edge.to === active) : [];
  const related = new Set(paths.flatMap(edge => [edge.from, edge.to]));
  return <svg className="diagram-connections" aria-hidden="true" viewBox={box} onPointerLeave={() => setHover(-1)}>
    {paths.map(({ d }, i) => <path key={i} d={d}/>)}
    {nodes.map((node, i) => <rect key={i} x={node.x-node.width/2} y={node.y-node.height/2} width={node.width} height={node.height}
      rx={5} data-related={related.has(node)} onPointerEnter={() => setHover(i)} onPointerLeave={() => setHover(-1)}/>)}
  </svg>;
}

async function png(rendered: Rendered) {
  const image = new Image();
  image.src = rendered.src;
  await image.decode();
  const canvas = document.createElement('canvas');
  const scale = Math.min(2, 8192 / Math.max(rendered.width, rendered.height), Math.sqrt(16000000 / (rendered.width * rendered.height)));
  canvas.width = Math.ceil(rendered.width * scale);
  canvas.height = Math.ceil(rendered.height * scale);
  const context = canvas.getContext('2d');
  if (!context) throw new Error('Canvas unavailable');
  context.drawImage(image, 0, 0, canvas.width, canvas.height);
  return new Promise<Blob>((resolve, reject) => canvas.toBlob(blob => blob ? resolve(blob) : reject(), 'image/png'));
}

export function CopyDiagramImage({ rendered }: { rendered: Rendered }) {
  const [status, setStatus] = useState('');
  return <button type="button" className="diagram-tool text" title="Copy PNG image" onClick={async () => {
    try {
      await navigator.clipboard.write([new ClipboardItem({ 'image/png': png(rendered) })]);
      setStatus('Copied');
    } catch { setStatus('Use Copy SVG'); }
    setTimeout(() => setStatus(''), 2200);
  }}>{status || 'Copy image'}</button>;
}
