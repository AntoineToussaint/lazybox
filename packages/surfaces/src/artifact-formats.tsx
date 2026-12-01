import { createContext, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { htmlDocument, readableHtml, readerTheme, serialize, type ReaderTheme } from './artifact-html';
import type { TocEntry } from './artifact-reader';

const previewElements = new Set((
  'a abbr article aside b blockquote br caption code col colgroup dd details div dl dt em figcaption figure footer ' +
  'h1 h2 h3 h4 h5 h6 header hr i img li main mark nav ol p picture pre s section small span strong style summary ' +
  'table tbody td th thead tfoot tr u ul'
).split(' '));
const previewAttributes = new Set('alt aria-label class colspan dir height id lang open role rowspan scope style title width'.split(' '));

export function htmlPreview(source: string): string {
  // Template content is inert while parsing and filtering. Only the filtered
  // result reaches the sandbox, whose CSP also blocks external CSS and images.
  const template = document.createElement('template');
  template.innerHTML = source;
  for (const element of template.content.querySelectorAll('*')) {
    if (element.namespaceURI !== 'http://www.w3.org/1999/xhtml' || !previewElements.has(element.localName)) {
      element.remove();
      continue;
    }
    for (const attribute of Array.from(element.attributes)) {
      const embeddedImage = element.localName === 'img' && attribute.name === 'src' &&
        /^data:image\/(?:png|jpeg|gif|webp);base64,/i.test(attribute.value);
      if (!embeddedImage && !previewAttributes.has(attribute.name)) element.removeAttributeNode(attribute);
    }
  }
  return '<!doctype html><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" ' +
    'content="default-src \'none\'; style-src \'unsafe-inline\'; img-src data:; base-uri \'none\'; form-action \'none\'">' +
    template.innerHTML;
}

export const OpenHtmlInBrowserContext = createContext<((html: string) => Promise<void>) | undefined>(undefined);

export function HtmlPreview({ source, title = 'HTML artifact preview' }: { source: string; title?: string }) {
  const preview = useMemo(() => htmlPreview(source), [source]);
  return <iframe className="artifact-html-preview" title={title} sandbox="" srcDoc={preview}/>;
}

/** A new value whenever the app's theme changes (light or dark, a theme, the text size). */
function useThemeRevision(): number {
  const [revision, setRevision] = useState(0);
  useEffect(() => {
    const bump = () => setRevision(value => value + 1);
    const observer = new MutationObserver(bump);
    observer.observe(document.documentElement, { attributes: true, attributeFilter: ['class', 'style', 'data-scheme', 'data-theme'] });
    const scheme = typeof matchMedia === 'function' ? matchMedia('(prefers-color-scheme: dark)') : undefined;
    scheme?.addEventListener('change', bump);
    return () => { observer.disconnect(); scheme?.removeEventListener('change', bump); };
  }, []);
  return revision;
}

const HEADING_SELECTOR = 'h1, h2, h3, h4, h5, h6';

/** A frame taller than this is not sized to its page: 100 000 px is some 120 screens of text. */
const MAX_FRAME_HEIGHT = 100_000;
/** More resizes than this within the window is a page fighting the frame, not a details opened or a picture loaded. */
const RESIZE_BUDGET = 12, RESIZE_WINDOW_MS = 2000;
/** A height the frame comes back to this many times, untouched, is a page that answers the frame's height. */
const RETURNS = 3;

/** Whether the content grows with the frame (a page sized in `vh`): measured with the frame 200 px taller, then put back. */
function followsFrame(frame: HTMLIFrameElement, doc: Document, height: number): boolean {
  const before = frame.style.height;
  frame.style.height = `${frame.clientHeight + 200}px`;
  const taller = contentHeight(doc);
  frame.style.height = before;
  return taller - height >= 100;
}

/**
 * How tall the page's content is, whatever the frame's height: the lowest
 * edge of anything laid out in its body (overflow included, with its margin
 * below), then the body's own padding, border and margin. Never the root's or
 * the body's box, which a page that sets `height: 100%` makes exactly as tall
 * as the frame; never what a closed details hides, which WebKit still lays out.
 */
function contentHeight(doc: Document): number {
  const body = doc.body, view = doc.defaultView!, scrolled = doc.documentElement.scrollTop || 0;
  let bottom = 0;
  for (const element of [...body.querySelectorAll('*')].slice(0, 4000)) {
    if (element.localName === 'style' || !element.getClientRects().length || (element.checkVisibility && !element.checkVisibility())) continue;
    // A closed details keeps its content's boxes (skipped, not removed): only its summary shows.
    const shut = element.parentElement?.closest('details:not([open])');
    if (shut && element.closest('summary')?.parentElement !== shut) continue;
    const edge = element.getBoundingClientRect().bottom + (parseFloat(view.getComputedStyle(element).marginBottom) || 0);
    if (edge > bottom) bottom = edge;
  }
  const style = view.getComputedStyle(body);
  const below = parseFloat(style.paddingBottom) + parseFloat(style.borderBottomWidth) + parseFloat(style.marginBottom);
  return Math.max(1, Math.ceil(bottom + scrolled + below));
}

/**
 * An HTML artifact in the reader's column, read like a Markdown one: no box
 * and no scroll of its own (the frame is as tall as the page and scrolls
 * with it), the reader's typography and theme underneath the author's own
 * styles. It stays isolated: a sandboxed frame where no script runs (the
 * sandbox and its policy both forbid one), same-origin only so the reader
 * can measure it. Each heading has an anchor beside it in the reader, at
 * its height, so the outline and its scroll-spy work as for Markdown.
 */
export function HtmlDocument({ source, artifactTitle = '', headings = [], title = 'HTML artifact' }: { source: string; artifactTitle?: string; headings?: TocEntry[]; title?: string }) {
  const box = useRef<HTMLDivElement>(null), frame = useRef<HTMLIFrameElement>(null);
  const revision = useThemeRevision();
  const [theme, setTheme] = useState<ReaderTheme>();
  useLayoutEffect(() => { if (box.current) setTheme(readerTheme(box.current)); }, [revision]);
  const markup = useMemo(() => serialize(readableHtml(source, artifactTitle)), [source, artifactTitle]);
  const page = useMemo(() => theme ? htmlDocument(markup, theme) : '', [markup, theme]);
  const [layout, setLayout] = useState<{ height?: number; tops: (number | undefined)[]; scrolls: boolean }>({ tops: [], scrolls: false });
  useEffect(() => {
    const node = frame.current;
    if (!node || !page) return;
    let observer: ResizeObserver | undefined, scrolls = false, last = 0;
    // When the frame's height last changed. A page whose height depends on the frame's in any other way than
    // growing with it (a media query on the height, an animation of it) would resize the frame, and lay the
    // reader out again, on every frame for as long as it is open.
    const changes: number[] = [];
    /** How often the frame came to each height since the person last touched the page. */
    const returns = new Map<number, number>();
    let width = node.clientWidth;
    const measure = () => {
      const doc = node.contentDocument;
      if (!doc?.documentElement || !doc.body) return;
      const root = doc.documentElement, body = doc.body;
      let height = contentHeight(doc);
      // Taller than the frame: is that because it follows the frame's height (100vh)? Asked directly, with
      // the frame a little taller for one layout: content that grows with it would grow the frame forever.
      if (!scrolls && height > node.clientHeight + 1 && followsFrame(node, doc, height)) { scrolls = true; root.style.overflowY = 'auto'; }
      // The reader's column changed width: the page is laid out anew, and what was counted no longer says anything.
      if (node.clientWidth !== width) { width = node.clientWidth; changes.length = 0; returns.clear(); }
      if (!scrolls && height !== last) {
        const now = performance.now();
        changes.push(now);
        while (changes.length && now - changes[0] > RESIZE_WINDOW_MS) changes.shift();
        const back = (returns.get(height) || 0) + 1;
        returns.set(height, back);
        // Too tall to be a page of the reader, resized again and again, or back at the same height a third time with
        // nobody touching the page (however slowly, on a busy machine): it keeps a bounded height and scrolls in place.
        if (height > MAX_FRAME_HEIGHT || changes.length > RESIZE_BUDGET || back >= RETURNS) { scrolls = true; root.style.overflowY = 'auto'; }
      }
      last = height;
      if (scrolls) height = Math.round(Math.max(320, (node.closest<HTMLElement>('.artifact-scroll')?.clientHeight || innerHeight) * 0.85));
      const scrolled = scrolls ? root.scrollTop : 0;
      // A heading not laid out (in a closed details, hidden by the page) has no anchor: the outline cannot jump to it.
      const tops = [...body.querySelectorAll(HEADING_SELECTOR)].filter(heading => heading.textContent?.trim())
        .map(heading => heading.getClientRects().length ? Math.max(0, Math.round(heading.getBoundingClientRect().top + scrolled)) : undefined);
      setLayout(current => current.height === height && current.scrolls === scrolls && current.tops.join() === tops.join() ? current : { height, tops, scrolls });
    };
    let mutations: MutationObserver | undefined, detach = () => {};
    const attach = () => {
      observer?.disconnect(); mutations?.disconnect(); detach();
      const doc = node.contentDocument;
      if (!doc?.body) return;
      // What can change the content's height: the frame's width, any box of the page (a page that sets
      // height: 100% keeps its root and body the frame's size while its content grows past them), a
      // details opened, a picture or a face loaded.
      observer = new ResizeObserver(() => measure());
      for (const element of [node, doc.documentElement, doc.body, ...[...doc.body.querySelectorAll('*')].slice(0, 4000)]) observer.observe(element);
      mutations = new MutationObserver(() => measure());
      mutations.observe(doc.body, { subtree: true, childList: true, attributes: true, characterData: true });
      const loaded = () => measure();
      // A details the person opens and closes brings the frame back to the same heights: that is their doing.
      const touched = () => { changes.length = 0; returns.clear(); measure(); };
      doc.addEventListener('load', loaded, true);
      doc.addEventListener('toggle', touched, true);
      void doc.fonts?.ready.then(loaded);
      detach = () => { doc.removeEventListener('load', loaded, true); doc.removeEventListener('toggle', touched, true); };
      measure();
    };
    node.addEventListener('load', attach);
    if (node.contentDocument?.readyState === 'complete' && node.contentDocument.body?.childNodes.length) attach();
    return () => { node.removeEventListener('load', attach); observer?.disconnect(); mutations?.disconnect(); detach(); };
  }, [page]);
  return <div ref={box} className="doc-body doc-html">
    <iframe ref={frame} className="artifact-html-document" title={title} sandbox="allow-same-origin" srcDoc={page}
      scrolling={layout.scrolls ? 'auto' : 'no'} data-scrolls={layout.scrolls || undefined} style={layout.height ? { height: layout.height } : undefined}/>
    {headings.map((heading, i) => layout.tops[i] !== undefined && <span key={heading.id} id={heading.id} className="doc-html-anchor" style={{ top: layout.tops[i] }} aria-hidden="true"/>)}
  </div>;
}

const markdown = { extension: 'md', mime: 'text/markdown', label: 'Markdown', Preview: undefined };
const formats = new Map<string, Omit<typeof markdown, 'Preview'> & { Preview?: typeof HtmlDocument }>([
  ['markdown', markdown],
  ['html', { extension: 'html', mime: 'text/html', label: 'HTML source', Preview: HtmlDocument }],
]);

export function artifactFormat(format: string) {
  return formats.get(format) ?? markdown;
}
