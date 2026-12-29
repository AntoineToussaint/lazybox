import { CopyDiagramImage, DiagramConnections } from './DiagramDetails';
import { Drawing, DiagramAnnotation } from './Drawing';
import { useContext, useCallback, useEffect, useId, useLayoutEffect, useRef, useState, type KeyboardEvent, type PointerEvent, type ReactNode, type RefObject } from 'react';
import { beginDrag, preventMouseDown } from './drag-gesture';
import { Icon } from './Icons';
import type { Rendered, Size } from './diagram-svg';
import { diagramFailure, type DiagramFailure } from './diagram-errors';
import { renderMermaid } from './mermaid-render';
import './mermaid-diagram.css';
import { getAppearance } from './appearance/apply';
import { mermaidTheme } from './appearance/integrations';
import { useAppearance } from './appearance/useAppearance';

/** Mounted once near the viewport: off-screen diagrams in a long conversation cost nothing. */
function useNearViewport(ref: RefObject<HTMLElement | null>) {
  const [near, setNear] = useState(false);
  useEffect(() => {
    const node = ref.current;
    if (near || !node) return;
    if (typeof IntersectionObserver === 'undefined') { setNear(true); return; }
    // The margin applies to the observer's root only, so the root is the
    // conversation's scroll pane, not the window it is clipped by.
    let root = node.parentElement;
    while (root && !/(auto|scroll)/.test(getComputedStyle(root).overflowY)) root = root.parentElement;
    const observer = new IntersectionObserver(entries => { if (entries.some(entry => entry.isIntersecting)) setNear(true); }, { root, rootMargin: '600px 0px' });
    observer.observe(node);
    return () => observer.disconnect();
  }, [ref, near]);
  return near;
}

const MIN_SCALE = 0.1, MAX_SCALE = 8, STEP = 1.25, INLINE_HEIGHT = 520;
type View = { scale: number; x: number; y: number; fitMode: 'readable' | 'overview' | 'width' | 'manual' };

/** Zoom and pan state for one viewport onto a diagram of natural size `size`. */
function useDiagramView(size: Size, mode: 'inline' | 'full') {
  const viewport = useRef<HTMLDivElement>(null);
  const [view, setView] = useState<View>({ scale: 1, x: 0, y: 0, fitMode: 'readable' });
  const [frame, setFrame] = useState({ width: 0, height: 0 });
  // Start at readable scale. Fit is an explicit overview, even for extremely wide graphs.
  const fitScale = useCallback((width: number, height: number) =>
    Math.min(mode === 'inline' ? 1 : 3, width / size.width, height / size.height), [mode, size.width, size.height]);
  const minimum = Math.min(MIN_SCALE, fitScale(frame.width || 1, frame.height || 1));
  const place = useCallback((scale: number, x: number, y: number, fitMode: View['fitMode'] = 'manual'): View => {
    const { width, height } = frame;
    scale = Math.min(MAX_SCALE, Math.max(minimum, scale));
    const w = size.width * scale, h = size.height * scale;
    // Smaller than the viewport: centred. Larger: never dragged entirely out of view.
    x = w <= width ? (width - w) / 2 : Math.min(0, Math.max(width - w, x));
    y = h <= height ? (height - h) / 2 : Math.min(0, Math.max(height - h, y));
    return { scale, x, y, fitMode };
  }, [frame, size.width, size.height, minimum]);
  const fitWidth = () => setView(place(frame.width / size.width, 0, 0, 'width'));
  const fit = useCallback(() => setView(place(fitScale(frame.width, frame.height), 0, 0, 'overview')), [place, fitScale, frame]);
  useLayoutEffect(() => {
    const node = viewport.current;
    if (!node) return;
    const observe = () => setFrame(previous => previous.width === node.clientWidth && previous.height === node.clientHeight ? previous : { width: node.clientWidth, height: node.clientHeight });
    observe();
    const observer = new ResizeObserver(observe);
    observer.observe(node);
    return () => observer.disconnect();
  }, []);
  // A new layout starts at its origin even after a manual pan.
  useLayoutEffect(() => {
    setView({ scale: 1, x: 0, y: 0, fitMode: 'readable' });
  }, [size.width, size.height]);
  // A fitted view follows the viewport; one the reader zoomed keeps its scale.
  useLayoutEffect(() => {
    if (!frame.width) return;
    setView(current => {
      if (current.fitMode === 'manual') return place(current.scale, current.x, current.y);
      const overview = fitScale(frame.width, frame.height);
      const scale = current.fitMode === 'width' ? frame.width / size.width :
        current.fitMode === 'overview' ? overview : Math.max(.9, overview);
      return place(scale, 0, 0, current.fitMode);
    });
  }, [frame, place, fitScale, size.width]);
  const zoomAt = useCallback((factor: number, px = frame.width / 2, py = frame.height / 2) => setView(current => {
    const scale = Math.min(MAX_SCALE, Math.max(minimum, current.scale * factor)), ratio = scale / current.scale;
    return place(scale, px - (px - current.x) * ratio, py - (py - current.y) * ratio);
  }), [place, frame, minimum]);
  const actual = useCallback(() => zoomAt(1 / view.scale), [zoomAt, view.scale]);
  const pan = useCallback((dx: number, dy: number) => setView(current => place(current.scale, current.x + dx, current.y + dy)), [place]);
  // Inline the viewport keeps the height of the fitted diagram, so zooming never moves the conversation.
  const inlineHeight = mode === 'inline' && frame.width ? Math.min(INLINE_HEIGHT, Math.ceil(size.height * Math.max(.9, fitScale(frame.width, INLINE_HEIGHT)))) : undefined;
  return { viewport, view, frame, overview: fitScale(frame.width, frame.height), fitWidth, minimum, fit, actual, zoomAt, pan, inlineHeight };
}
type DiagramView = ReturnType<typeof useDiagramView>;

function ZoomControls({ control }: { control: DiagramView }) {
  const { view, zoomAt, fit, actual } = control;
  return <div className="diagram-zoom" role="group" aria-label="Zoom">
    <button type="button" className="diagram-tool" aria-label="Zoom out" title="Zoom out (−)" disabled={view.scale <= control.minimum} onClick={() => zoomAt(1 / STEP)}><Icon name="zoomOut" size={14}/></button>
    <output className="diagram-scale" aria-live="polite" aria-label="Zoom level">{Math.round(view.scale * 100)}%</output>
    <button type="button" className="diagram-tool" aria-label="Zoom in" title="Zoom in (+)" disabled={view.scale >= MAX_SCALE} onClick={() => zoomAt(STEP)}><Icon name="zoomIn" size={14}/></button>
    <button type="button" className="diagram-tool" aria-label="Fit diagram" title="Fit to view (0)" aria-pressed={Math.abs(view.scale - control.overview) < .001} onClick={fit}><Icon name="fit" size={14}/></button>
    <button type="button" className="diagram-tool text" aria-label="Fit to width" aria-pressed={view.fitMode === 'width'} title="Fit to width" onClick={control.fitWidth}>Width</button>
    <button type="button" className="diagram-tool text" aria-label="Actual size" title="Actual size, 100% (1)" onClick={actual}>1:1</button>
  </div>;
}

/** The pannable, zoomable surface: drag, arrows, Ctrl/⌘+wheel, pinch, double-click. */
function DiagramCanvas({ rendered, control, mode, onExpand, label }: { rendered: Rendered; control: DiagramView; mode: 'inline' | 'full'; onExpand?(): void; label: string }) {
  const { viewport, view, zoomAt, pan, fit, actual, inlineHeight } = control;
  const pointers = useRef(new Map<number, { x: number; y: number }>());
  const [dragging, setDragging] = useState(false);
  // Wheel and Safari's gesture events must be non-passive to keep the page from zooming.
  useEffect(() => {
    const node = viewport.current;
    if (!node) return;
    const point = (event: { clientX: number; clientY: number }) => { const box = node.getBoundingClientRect(); return [event.clientX - box.left, event.clientY - box.top] as const; };
    const wheel = (event: WheelEvent) => {
      const scale = event.deltaMode === 1 ? 16 : event.deltaMode === 2 ? node.clientHeight : 1;
      if (event.ctrlKey || event.metaKey) {
        event.preventDefault();
        const delta = Math.max(-50, Math.min(50, event.deltaY * scale));
        zoomAt(Math.exp(-delta * 0.01), ...point(event));
      } else if (mode === 'full') {
        // Full screen there is no page to scroll: the wheel pans.
        event.preventDefault();
        pan(-event.deltaX * scale, -event.deltaY * scale);
      }
    };
    let gestureScale = 1;
    const gestureStart = (event: Event) => { event.preventDefault(); gestureScale = 1; };
    const gestureChange = (event: Event) => {
      event.preventDefault();
      const gesture = event as Event & { scale: number; clientX: number; clientY: number };
      zoomAt(gesture.scale / gestureScale, ...point(gesture)); gestureScale = gesture.scale;
    };
    node.addEventListener('wheel', wheel, { passive: false });
    node.addEventListener('gesturestart', gestureStart);
    node.addEventListener('gesturechange', gestureChange);
    return () => { node.removeEventListener('wheel', wheel); node.removeEventListener('gesturestart', gestureStart); node.removeEventListener('gesturechange', gestureChange); };
  }, [viewport, zoomAt, pan, mode]);
  const down = (event: PointerEvent<HTMLDivElement>) => {
    if (event.pointerType === 'mouse' && event.button !== 0) return;
    // Panned with the mouse: a drag gesture, so no text is selected meanwhile.
    if (event.pointerType === 'mouse') { event.preventDefault(); event.currentTarget.focus({ preventScroll: true }); beginDrag('move', { pointerId: event.pointerId, onEnd: () => { pointers.current.clear(); setDragging(false); } }); }
    event.currentTarget.setPointerCapture(event.pointerId);
    pointers.current.set(event.pointerId, { x: event.clientX, y: event.clientY });
    setDragging(true);
  };
  const move = (event: PointerEvent<HTMLDivElement>) => {
    const previous = pointers.current.get(event.pointerId);
    if (!previous) return;
    const others = [...pointers.current].filter(([id]) => id !== event.pointerId).map(([, p]) => p);
    if (others.length === 1) {
      // Two fingers: zoom by the change in their distance, about their midpoint.
      const other = others[0], box = event.currentTarget.getBoundingClientRect();
      const before = Math.hypot(previous.x - other.x, previous.y - other.y), after = Math.hypot(event.clientX - other.x, event.clientY - other.y);
      if (before > 0) zoomAt(after / before, (event.clientX + other.x) / 2 - box.left, (event.clientY + other.y) / 2 - box.top);
    } else if (!others.length) pan(event.clientX - previous.x, event.clientY - previous.y);
    pointers.current.set(event.pointerId, { x: event.clientX, y: event.clientY });
  };
  const up = (event: PointerEvent<HTMLDivElement>) => { pointers.current.delete(event.pointerId); if (!pointers.current.size) setDragging(false); };
  const key = (event: KeyboardEvent<HTMLDivElement>) => {
    if (event.target !== event.currentTarget) return;
    const step = event.shiftKey ? 192 : 48;
    const action: Record<string, () => void> = {
      ArrowLeft: () => pan(step, 0), ArrowRight: () => pan(-step, 0), ArrowUp: () => pan(0, step), ArrowDown: () => pan(0, -step),
      '+': () => zoomAt(STEP), '=': () => zoomAt(STEP), '-': () => zoomAt(1 / STEP), _: () => zoomAt(1 / STEP), '0': fit, '1': actual,
      ...(onExpand ? { f: onExpand, Enter: onExpand } : {}),
    };
    const run = !event.metaKey && !event.ctrlKey && !event.altKey && action[event.key];
    if (run) { event.preventDefault(); run(); }
  };
  const help = useId();
  const { frame } = control;
  const width = rendered.width * view.scale, height = rendered.height * view.scale;
  const clipped = width > frame.width + 1 || height > frame.height + 1;
  const mapScale = Math.min(160 / rendered.width, 94 / rendered.height);
  return <div ref={viewport} className={`diagram-viewport ${mode}${dragging ? ' dragging' : ''}`} style={inlineHeight ? { height: inlineHeight } : undefined}
    tabIndex={0} role="group" aria-roledescription="zoomable diagram" aria-label={label} aria-describedby={help}
    title={mode === 'inline' ? 'Drag to pan · Ctrl/⌘ + scroll or pinch to zoom · double-click to zoom in · Enter for full screen' : undefined}
    onPointerDown={down} onMouseDown={preventMouseDown} onPointerMove={move} onPointerUp={up} onPointerCancel={up} onKeyDown={key}
    onDoubleClick={event => { const box = event.currentTarget.getBoundingClientRect(); zoomAt(event.shiftKey ? 1 / 2 : 2, event.clientX - box.left, event.clientY - box.top); }}>
    <span id={help} className="diagram-help">Arrow keys pan. Plus and minus zoom. 0 fits the diagram, 1 shows it at actual size.{onExpand ? ' Enter opens it full screen.' : ''}</span>
    <div className="diagram-overlay" style={{ width, height, transform: `translate(${view.x}px, ${view.y}px)` }}>
      <DiagramConnections svg={rendered.svg}/>
    </div>
    <img src={rendered.src} alt="Mermaid diagram" draggable={false} width={Math.round(rendered.width * view.scale)} height={Math.round(rendered.height * view.scale)} style={{ transform: `translate(${view.x}px, ${view.y}px)` }}/>
    {clipped && mode === 'full' && <button type="button" className="diagram-map" aria-label="Recenter diagram" title="Click to navigate"
      onPointerDown={event => event.stopPropagation()} onDoubleClick={event => event.stopPropagation()}
      onClick={event => {
        const box = event.currentTarget.getBoundingClientRect();
        const x = event.detail ? (event.clientX - box.left) / box.width : .5;
        const y = event.detail ? (event.clientY - box.top) / box.height : .5;
        pan(frame.width / 2 - x * width - view.x, frame.height / 2 - y * height - view.y);
      }} style={{ width: Math.max(32, rendered.width * mapScale), height: Math.max(32, rendered.height * mapScale), backgroundImage: `url("${rendered.src}")` }}>
      <span style={{ left: Math.max(0, -view.x / width * 100) + '%', top: Math.max(0, -view.y / height * 100) + '%',
        width: Math.min(100, frame.width / width * 100) + '%', height: Math.min(100, frame.height / height * 100) + '%' }}/>
    </button>}
  </div>;
}

function CopyButton({ text, label, children }: { text: string; label: string; children: ReactNode }) {
  const [state, setState] = useState('');
  useEffect(() => { if (!state) return; const timer = setTimeout(() => setState(''), 1600); return () => clearTimeout(timer); }, [state]);
  return <button type="button" className="diagram-tool text" aria-label={label} title={label} onClick={() => void navigator.clipboard.writeText(text).then(() => setState('Copied'), () => setState('Copy failed'))}>{state || children}</button>;
}

function FullScreenDiagram({ rendered: original, onClose }: { rendered: Rendered; onClose(): void }) {
  const [vertical, setVertical] = useState<Rendered>();
  const [layout, setLayout] = useState<'original'|'loading'|'vertical'|'failed'>('original');
  const rendered = vertical ?? original;
  const horizontal = /^(\s*(?:flowchart|graph)\s+)(?:LR|RL)\b/m;
  const canRotate = original.width > original.height * 2 && horizontal.test(original.text);
  async function toggleLayout() {
    if (vertical) { setVertical(undefined); setLayout('original'); return; }
    setLayout('loading');
    try {
      const result = await renderMermaid(original.text.replace(horizontal, '$1TD'), mermaidTheme(getAppearance()));
      setVertical(result);
      setLayout('vertical');
    } catch { setLayout('failed'); }
  }
  const dialog = useRef<HTMLDialogElement>(null);
  const control = useDiagramView(rendered, 'full');
  useEffect(() => {
    const node = dialog.current;
    if (!node) return;
    node.showModal();
    node.querySelector<HTMLElement>('.diagram-viewport')?.focus();
    return () => node.close();
  }, []);
  return <dialog ref={dialog} className="diagram-fullscreen" aria-label="Mermaid diagram, full screen" onCancel={event => { event.preventDefault(); onClose(); }}>
    <header>
      <strong>{figureTitle(original.text)}</strong>
      {canRotate && <button type="button" className="diagram-tool text" aria-pressed={!!vertical}
        disabled={layout === 'loading'} onClick={() => void toggleLayout()}>
        {layout === 'loading' ? 'Drawing…' : vertical ? 'Original layout' : layout === 'failed' ? 'Retry vertical layout' : 'Vertical layout'}
      </button>}
      <ZoomControls control={control}/>
      <div className="diagram-actions"><CopyDiagramImage rendered={rendered}/><CopyButton text={original.text} label="Copy Mermaid source">Copy source</CopyButton><CopyButton text={rendered.svg} label="Copy SVG">Copy SVG</CopyButton>
        <button type="button" className="diagram-tool" aria-label="Close full screen" title="Close (Esc)" onClick={onClose}><Icon name="close" size={16}/></button></div>
    </header>
    <DiagramCanvas rendered={rendered} control={control} mode="full" label="Mermaid diagram viewer, full screen"/>
    <footer>Drag, scroll or use the arrow keys to pan · Ctrl/⌘ + scroll, pinch, or + and − to zoom · 0 fits · 1 is actual size · Esc closes</footer>
  </dialog>;
}

function figureTitle(text: string) {
  return /^\s*(?:accTitle|title):[ \t]*(.+)$/m.exec(text)?.[1] || 'Mermaid diagram';
}

function DiagramViewer({ rendered, actions }: { rendered: Rendered; actions: ReactNode }) {
  const control = useDiagramView(rendered, 'inline');
  const title = figureTitle(rendered.text);
  const caption = /^\s*accDescr:\s*(.+)$/m.exec(rendered.text)?.[1];
  const cropped = control.frame.width > 0 && (rendered.width * .9 > control.frame.width + 1 || rendered.height * .9 > INLINE_HEIGHT);
  const annotate = useContext(DiagramAnnotation);
  const [drawing, setDrawing] = useState(false);
  const [expanded, setExpanded] = useState(false);
  const expand = useRef<HTMLButtonElement>(null);
  const close = () => { setExpanded(false); requestAnimationFrame(() => expand.current?.focus({ preventScroll: true })); };
  return <>
    <header><span>{title}</span><div className="diagram-toolbar"><ZoomControls control={control}/>
      {annotate && <button type="button" className="diagram-tool text" onClick={() => setDrawing(true)}>Annotate</button>}
      {drawing && annotate && <Drawing diagram={rendered} onClose={() => setDrawing(false)} onAttach={file => { annotate(file, rendered.text); setDrawing(false); }}/>}
      <button ref={expand} type="button" className="diagram-tool" aria-label="Open full screen" title="Full screen (Enter)" onClick={() => setExpanded(true)}><Icon name="expand" size={14}/></button>
      {actions}<CopyDiagramImage rendered={rendered}/><CopyButton text={rendered.svg} label="Copy SVG">SVG</CopyButton></div></header>
    <DiagramCanvas rendered={rendered} control={control} mode="inline" onExpand={() => setExpanded(true)} label="Mermaid diagram viewer"/>
    {caption && <figcaption>{caption}</figcaption>}
    {cropped && <button className="diagram-explore" type="button" onClick={() => setExpanded(true)}>Drag to explore · Expand diagram ↗</button>}
    {expanded && <FullScreenDiagram rendered={rendered} onClose={close}/>}
  </>;
}

/** The figure has a box, is not hidden (a folded group) and its window is showing. */
function showing(node: HTMLElement | null): boolean {
  return !!node && node.isConnected && node.getBoundingClientRect().width > 0 && (node.checkVisibility?.({ visibilityProperty: true }) ?? true) && document.visibilityState !== 'hidden';
}

/** Calls `onShown` each time the node goes from hidden or zero-width to shown, or its window becomes visible. */
function useWhenShown(ref: RefObject<HTMLElement | null>, active: boolean, onShown: () => void) {
  useEffect(() => {
    const node = ref.current;
    if (!active || !node) return;
    let was = showing(node);
    const check = () => { const now = showing(node); if (now && !was) onShown(); was = now; };
    const resize = new ResizeObserver(check);
    resize.observe(node);
    // Unfolding a group may not resize the figure's own box: watch it come into view too.
    const view = typeof IntersectionObserver === 'undefined' ? undefined : new IntersectionObserver(check);
    view?.observe(node);
    document.addEventListener('visibilitychange', check);
    return () => { resize.disconnect(); view?.disconnect(); document.removeEventListener('visibilitychange', check); };
  }, [ref, active, onShown]);
}

/** Renders of one text in one theme, at most, when the failures were the moment's and not the text's. */
const MAX_ATTEMPTS = 4;
type Failed = { text: string; key: string; failure: DiagramFailure; attempts: number; error: unknown };

/**
 * A Mermaid block in agent prose: rendered when it nears the screen, then
 * zoomable. `eager` renders it at once: a document has few diagrams, and a
 * printed one must not be a placeholder. A failure says why; one that is not
 * the text's fault (hidden, renderer not loaded) is tried again when shown.
 */
export function MermaidDiagram({ text, sourceView, eager = false }: { text: string; sourceView(text: string): ReactNode; eager?: boolean }) {
  const figure = useRef<HTMLElement>(null);
  const near = useNearViewport(figure) || eager;
  const [result, setResult] = useState<Rendered | Failed>();
  const [source, setSource] = useState(false);
  const [retry, setRetry] = useState(0);
  // A new theme redraws the diagram in its colours.
  const look = useAppearance(), lookKey = `${look.theme.id}|${look.theme.tokens.accent}|${look.theme.tokens.surface}|${look.theme.tokens.text}|${look.typography.uiFont}`;
  const key = `${lookKey}\u0000${text}`;
  useEffect(() => {
    if (!near) return;
    let cancelled = false;
    // Debounce partial fenced blocks while the answer is streaming.
    const timer = setTimeout(() => {
      renderMermaid(text, mermaidTheme(getAppearance())).then(rendered => { if (!cancelled) setResult(rendered); }, error => {
        if (cancelled) return;
        const failure = diagramFailure(error, text, { hidden: !showing(figure.current) });
        setResult(previous => ({ text, key, failure, error, attempts: previous && 'failure' in previous && previous.key === key ? previous.attempts + 1 : 1 }));
      });
    }, 180);
    return () => { cancelled = true; clearTimeout(timer); };
  }, [text, key, near, retry]);
  const current = result?.text === text ? result : undefined;
  const failed = current && 'failure' in current ? current : undefined;
  // Again when shown, or after a pause if it already is; never for a text or theme Mermaid refused.
  const again = useCallback(() => setRetry(n => n + 1), []);
  const retrying = !!failed && failed.failure.retry && failed.attempts < MAX_ATTEMPTS;
  useWhenShown(figure, retrying, again);
  useEffect(() => {
    if (!retrying || !failed || !showing(figure.current)) return;
    const timer = setTimeout(again, 1000 * failed.attempts);
    return () => clearTimeout(timer);
  }, [retrying, failed, again]);
  // The whole error, once per text that stays put: not for every partial block of a streaming answer.
  const logged = useRef('');
  useEffect(() => {
    if (!failed || logged.current === failed.key) return;
    const timer = setTimeout(() => { logged.current = failed.key; console.error(`Mermaid diagram not rendered (${failed.failure.kind}): ${failed.failure.message}`, failed.error); }, 1000);
    return () => clearTimeout(timer);
  }, [failed]);
  const sourceToggle = <button type="button" className="diagram-tool text" aria-pressed={source} title={source ? 'Show the diagram' : 'Show the Mermaid source'} onClick={() => setSource(!source)}>{source ? 'Diagram' : 'Source'}</button>;
  const copySource = <CopyButton text={text} label="Copy Mermaid source">Copy</CopyButton>;
  const tryAgain = failed?.failure.retry && !retrying && <button type="button" className="diagram-tool text" title="Render the diagram again" onClick={() => { setResult(undefined); again(); }}>Try again</button>;
  return <figure ref={figure} className="mermaid-block">
    {current && 'svg' in current && !source
      ? <DiagramViewer rendered={current} actions={<>{sourceToggle}{copySource}</>}/>
      : <>
        <header><span>Mermaid diagram</span><div className="diagram-toolbar">{current && 'svg' in current && sourceToggle}{tryAgain}{copySource}</div></header>
        {failed && <p role="status" className="diagram-error">{failed.failure.message}</p>}
        {source || failed ? sourceView(text) : <p role="status" className="diagram-pending" style={{ minHeight: 120 }}>Rendering diagram…</p>}
      </>}
  </figure>;
}
