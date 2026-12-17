/**
 * An HTML artifact read as a document (ARTIFACTS.md → HTML artifacts): its
 * markup, filtered to inert elements and attributes, shown in the reader's
 * own column. It renders isolated (a sandboxed frame without scripts, its
 * own CSP), starting from the reader's typography and theme so a page with
 * no styles reads like a Markdown one; the author's styles apply on top.
 */
import type { TocEntry } from './artifact-reader';
import { isSummaryHeading, repeatsTitle, slugger } from './artifact-reader';

const allowedElements = new Set((
  'a abbr article aside b blockquote br caption code col colgroup dd details div dl dt em figcaption figure footer ' +
  'h1 h2 h3 h4 h5 h6 header hr i img li main mark nav ol p picture pre s section small span strong style summary ' +
  'table tbody td th thead tfoot tr u ul'
).split(' '));
const allowedAttributes = new Set('alt aria-label class colspan dir height id lang open role rowspan scope style title width'.split(' '));
const HEADINGS = 'h1, h2, h3, h4, h5, h6';

/**
 * The markup with only inert elements and attributes: no script, frame,
 * form, link or external resource survives (an image only as an embedded
 * picture). Parsed in an inert template.
 */
export function sanitizedHtml(source: string): DocumentFragment {
  const template = document.createElement('template');
  template.innerHTML = source;
  for (const element of template.content.querySelectorAll('*')) {
    if (element.namespaceURI !== 'http://www.w3.org/1999/xhtml' || !allowedElements.has(element.localName)) {
      element.remove();
      continue;
    }
    for (const attribute of Array.from(element.attributes)) {
      const embeddedImage = element.localName === 'img' && attribute.name === 'src' &&
        /^data:image\/(?:png|jpeg|gif|webp);base64,/i.test(attribute.value);
      if (!embeddedImage && !allowedAttributes.has(attribute.name)) element.removeAttributeNode(attribute);
    }
  }
  return template.content;
}

/** The document's markup for the reader: sanitized, without a leading heading that only repeats the title. */
export function readableHtml(source: string, title = ''): DocumentFragment {
  const content = sanitizedHtml(source);
  const first = content.querySelector(HEADINGS);
  if (first?.localName === 'h1' && title && repeatsTitle(first.textContent || '', title) && !precededByText(content, first)) first.remove();
  for (const heading of content.querySelectorAll(HEADINGS)) {
    if (isSummaryHeading(heading.textContent || '')) heading.classList.add('lazybox-summary');
  }
  return content;
}
function precededByText(root: DocumentFragment, heading: Element): boolean {
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
  for (let node = walker.nextNode(); node; node = walker.nextNode()) {
    if (heading.contains(node) || heading.compareDocumentPosition(node) & Node.DOCUMENT_POSITION_FOLLOWING) return false;
    if (node.parentElement?.closest('style')) continue;
    if (node.textContent?.trim()) return true;
  }
  return false;
}

/** Its headings in order, as the outline lists them; `line` is the heading's index among them. */
export function htmlHeadings(content: DocumentFragment): TocEntry[] {
  const slug = slugger();
  return [...content.querySelectorAll(HEADINGS)].map((heading, line) => {
    const text = (heading.textContent || '').replace(/\s+/g, ' ').trim();
    return { id: `html-${slug(text)}`, text, level: Number(heading.localName[1]), line };
  }).filter(entry => entry.text);
}

/** Its words as reading time counts them (style rules are not words). */
export function htmlText(content: DocumentFragment): string {
  const copy = content.cloneNode(true) as DocumentFragment;
  for (const style of copy.querySelectorAll('style')) style.remove();
  return (copy.textContent || '').replace(/[ \t]+/g, ' ');
}

export function serialize(content: DocumentFragment): string {
  const box = document.createElement('div');
  box.append(content.cloneNode(true));
  return box.innerHTML;
}

/** What the reader looks like where the document is shown, read from its computed styles. */
export type ReaderTheme = {
  scheme: 'light' | 'dark';
  font: string; display: string; mono: string; size: string; lineHeight: string;
  /** The reading measure prose keeps to (`76ch`). */
  measure: string;
  text: string; heading: string; muted: string; accent: string; line: string; lineStrong: string; code: string;
  /** The reader's own font faces (bundled), so the document is set in them. */
  faces: string;
};

const property = (style: CSSStyleDeclaration, name: string, fallback: string) => style.getPropertyValue(name).trim() || fallback;

export function readerTheme(element: Element): ReaderTheme {
  const style = getComputedStyle(element);
  const scheme = getComputedStyle(document.documentElement).colorScheme.includes('dark') || document.documentElement.dataset.scheme === 'dark' ? 'dark' : 'light';
  const font = property(style, '--font-reading', style.fontFamily), display = property(style, '--font-display', font);
  return {
    scheme, font, display, mono: property(style, '--font-mono', 'ui-monospace, monospace'),
    size: style.fontSize, lineHeight: style.lineHeight, measure: property(style, '--measure', '76ch'),
    text: style.color, heading: property(style, '--reader-heading', style.color), muted: property(style, '--text-muted', style.color),
    accent: property(style, '--accent', 'LinkText'), line: property(style, '--line-subtle', 'rgba(127,127,127,.25)'),
    lineStrong: property(style, '--line-strong', 'rgba(127,127,127,.45)'), code: property(style, '--surface-active', 'rgba(127,127,127,.12)'),
    faces: fontFaces([font, display]),
  };
}

/** The @font-face rules of the families these stacks name, with their sources made absolute. */
function fontFaces(stacks: string[]): string {
  const names = new Set(stacks.flatMap(stack => stack.split(',').map(name => name.trim().replace(/^['"]|['"]$/g, '').toLowerCase())));
  const out: string[] = [];
  for (const sheet of Array.from(document.styleSheets)) {
    let rules: CSSRuleList;
    try { rules = sheet.cssRules; } catch { continue; }
    const base = sheet.href || document.baseURI;
    for (const rule of Array.from(rules)) {
      if (!(rule instanceof CSSFontFaceRule)) continue;
      const family = rule.style.getPropertyValue('font-family').trim().replace(/^['"]|['"]$/g, '').toLowerCase();
      if (!names.has(family)) continue;
      out.push(rule.cssText.replace(/url\((['"]?)([^'")]+)\1\)/g, (_, quote: string, url: string) => {
        try { return `url(${quote}${new URL(url, base).href}${quote})`; } catch { return `url(${quote}${url}${quote})`; }
      }));
    }
  }
  return out.join('\n');
}

/**
 * The frame's whole document: its policy (no script, no network but the
 * reader's own fonts and embedded pictures), the reader's base styles (every
 * rule wrapped in :where(), so any rule of the author's wins), then the markup.
 */
export function htmlDocument(markup: string, theme: ReaderTheme): string {
  const base = `${theme.faces}
:root{color-scheme:${theme.scheme};background:transparent}
:where(html){overflow-y:hidden}
:where(body){margin:0;overflow-x:auto;font-family:${theme.font};font-size:${theme.size};line-height:${theme.lineHeight};color:${theme.text};overflow-wrap:break-word;-webkit-font-smoothing:antialiased}
:where(body>:first-child){margin-top:0}
:where(body>:is(p,ul,ol,dl,blockquote,h1,h2,h3,h4,h5,h6,details)){max-inline-size:${theme.measure}}
:where(p){margin:0 0 1.15em}
:where(h1,h2,h3,h4,h5,h6){color:${theme.heading};text-wrap:balance}
:where(h1){margin:2em 0 .55em;font-family:${theme.display};font-size:1.75em;line-height:1.15;font-weight:540}
:where(h2){margin:2em 0 .6em;font-size:1.4em;line-height:1.28;font-weight:640}
:where(h3){margin:1.7em 0 .5em;font-size:1.15em;line-height:1.38;font-weight:630}
:where(h4,h5,h6){margin:1.7em 0 .45em;font-size:1em;font-weight:640}
:where(.lazybox-summary){color:${theme.accent}}
:where(.lazybox-summary + :is(p,ul,ol)){border-inline-start:3px solid ${theme.accent};padding-inline-start:1.4em;color:${theme.heading}}
:where(strong,b){font-weight:620;color:${theme.heading}}
:where(a){color:${theme.accent}}
:where(ul,ol){margin:0 0 1.15em;padding-left:1.45em}
:where(li){margin:.38em 0}
:where(hr){border:0;height:1px;margin:2.6em 0;background:${theme.line}}
:where(blockquote){margin:1.4em 0;padding:.1em 0 .1em 1.2em;border-left:2px solid ${theme.lineStrong};color:${theme.muted}}
:where(code,pre){font-family:${theme.mono};font-size:.86em}
:where(:not(pre)>code){padding:.14em .4em;border-radius:5px;background:${theme.code}}
:where(pre){padding:.9em 1em;border-radius:8px;background:${theme.code};overflow-x:auto}
:where(table){border-collapse:collapse;margin:1.2em 0;font-size:.92em}
:where(th,td){padding:.5em .75em;border-bottom:1px solid ${theme.line};text-align:left;vertical-align:top}
:where(th){color:${theme.heading};font-weight:620}
:where(img){max-width:100%;height:auto}
:where(details){margin:1em 0}:where(summary){cursor:pointer}`;
  return '<!doctype html><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" ' +
    'content="default-src \'none\'; style-src \'unsafe-inline\'; img-src data:; font-src \'self\' data:; base-uri \'none\'; form-action \'none\'">' +
    `<style>${base}</style>` + markup;
}
