/**
 * Which pasted links get a card in the message box, without React. Nothing
 * here contacts a site: a card asks the Runner for its preview only when the
 * person chooses Show preview.
 */
import { trimLink } from './terminal-links';
import { originOf, webPage } from './web-address';

/** How many cards a message shows, the latest pasted. */
export const MAX_LINK_CARDS = 3;
/** How many pasted links are remembered, so one deleted and put back (undo, a failed send) has its card again. */
const MAX_REMEMBERED = 20;

/** An address the Runner would refuse by its text alone: no card offers what cannot be shown. The Runner's own check is the guard. */
function localHost(host: string): boolean {
  if (host.startsWith('[')) return /^\[(::|f[cd]|fe[89a-f])/i.test(host);
  const ip = /^(\d+)\.(\d+)\.\d+\.\d+$/.exec(host);
  if (!ip) return !host.includes('.') || host.endsWith('.local') || host.endsWith('.localhost');
  const a = Number(ip[1]), b = Number(ip[2]);
  return a === 0 || a === 10 || a === 127 || (a === 100 && b >= 64 && b < 128) || (a === 169 && b === 254) || (a === 172 && b >= 16 && b < 32) || (a === 192 && b === 168) || a >= 224;
}

/**
 * Where one address ends and the next begins with no space between them:
 * Markdown's `](`, a separator right before another address, and the
 * full-width stops and quotes that follow an address in Chinese or Japanese.
 * A URL inside another's path or query stays part of it.
 */
const BOUNDARY = /\]\(|[,;|](?=https?:\/\/)|[。，「」『』“”]/gi;
/** Full-width punctuation that ends a sentence, not an address. */
const WIDE_END = /[、！？；：】》’…]+$/;
function trimWritten(written: string): string {
  const url = trimLink(written.replace(WIDE_END, ''));
  return url.endsWith('）') && !url.includes('（') ? trimLink(url.slice(0, -1).replace(WIDE_END, '')) : url;
}

/** The public web pages `text` links to, in order, each once. */
export function linksIn(text: string): string[] {
  const links = new Set<string>();
  // An apostrophe is part of an address (/Moore's_law), unless one opened a
  // quote around it. (No lookbehind: the WebKit of macOS 12 cannot parse it.)
  for (const [, quoted, plain] of text.replace(BOUNDARY, ' ').matchAll(/'(https?:\/\/[^\s<>"'`]+)|\b(https?:\/\/[^\s<>"`]+)/gi)) {
    const written = quoted ?? plain;
    const page = webPage(trimWritten(written));
    if (page && !originOf(page)?.local && !localHost(new URL(page).hostname.replace(/\.$/, ''))) links.add(page);
  }
  return [...links];
}

/** The remembered links after a paste: its links are the latest. */
export function rememberLinks(remembered: readonly string[], pasted: readonly string[]): string[] {
  return [...remembered.filter(link => !pasted.includes(link)), ...pasted].slice(-MAX_REMEMBERED);
}

/** How many conversations' pasted links this window remembers. */
const MAX_CONVERSATIONS = 50;
// Not in the message box: showing another conversation makes a new one.
const pasted = new Map<string, string[]>();
export const pastedLinks = (session: string): readonly string[] => pasted.get(session) ?? [];
/** Keeps a conversation's pasted links until the window reloads, the latest conversations first. */
export function keepPastedLinks(session: string, links: string[]) {
  pasted.delete(session);
  if (links.length) pasted.set(session, links);
  if (pasted.size > MAX_CONVERSATIONS) pasted.delete(pasted.keys().next().value!);
}

/** The links that have a card now: pasted, and still in the message. */
export function shownLinks(remembered: readonly string[], message: string): string[] {
  if (!remembered.length) return [];
  const present = new Set(linksIn(message));
  return remembered.filter(link => present.has(link)).slice(-MAX_LINK_CARDS);
}

/** A card's lines before its page has a title: the site, and where on it. */
export function linkLabel(link: string): { host: string; path: string } {
  const url = new URL(link);
  return { host: url.host, path: url.pathname === '/' ? '' : url.pathname };
}
