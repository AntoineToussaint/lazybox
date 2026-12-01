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

/** A page whose height follows the frame's (`100vh` slides) grows with it: past this many growths in a row it scrolls in place instead. */
const RUNAWAY = 6;
const HEADING_SELECTOR = 'h1, h2, h3, h4, h5, h6';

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
  const [layout, setLayout] = useState<{ height?: number; tops: number[]; scrolls: boolean }>({ tops: [], scrolls: false });
  useEffect(() => {
    const node = frame.current;
    if (!node || !page) return;
    let observer: ResizeObserver | undefined, growths = 0, scrolls = false, last = 0;
    const measure = () => {
      const doc = node.contentDocument;
      if (!doc?.documentElement || !doc.body) return;
      const root = doc.documentElement;
      let height = Math.ceil(root.getBoundingClientRect().height);
      if (!scrolls) {
        growths = height > last + 1 && last > 0 ? growths + 1 : 0;
        if (growths >= RUNAWAY) { scrolls = true; root.style.overflowY = 'auto'; }
      }
      if (scrolls) height = Math.round(Math.max(320, (node.closest<HTMLElement>('.artifact-scroll')?.clientHeight || innerHeight) * 0.85));
      last = height;
      const scrolled = scrolls ? root.scrollTop : 0;
      const tops = [...doc.querySelectorAll(HEADING_SELECTOR)].filter(heading => heading.textContent?.trim())
        .map(heading => Math.max(0, Math.round(heading.getBoundingClientRect().top + scrolled)));
      setLayout(current => current.height === height && current.scrolls === scrolls && current.tops.join() === tops.join() ? current : { height, tops, scrolls });
    };
    const attach = () => {
      observer?.disconnect();
      const doc = node.contentDocument;
      if (!doc?.body) return;
      observer = new ResizeObserver(() => measure());
      observer.observe(node); observer.observe(doc.documentElement); observer.observe(doc.body);
      measure();
    };
    node.addEventListener('load', attach);
    if (node.contentDocument?.readyState === 'complete' && node.contentDocument.body?.childNodes.length) attach();
    return () => { node.removeEventListener('load', attach); observer?.disconnect(); };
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
