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

/** The public web pages `text` links to, in order, each once. */
export function linksIn(text: string): string[] {
  const links = new Set<string>();
  // An apostrophe is part of an address (/Moore's_law), unless one opened a
  // quote around it. (No lookbehind: the WebKit of macOS 12 cannot parse it.)
  for (const [, quoted, plain] of text.matchAll(/'(https?:\/\/[^\s<>"'`]+)|\b(https?:\/\/[^\s<>"`]+)/gi)) {
    const written = quoted ?? plain;
    const page = webPage(trimLink(written));
    if (page && !originOf(page)?.local && !localHost(new URL(page).hostname.replace(/\.$/, ''))) links.add(page);
  }
  return [...links];
}

/** The remembered links after a paste: its links are the latest. */
export function rememberLinks(remembered: readonly string[], pasted: readonly string[]): string[] {
  return [...remembered.filter(link => !pasted.includes(link)), ...pasted].slice(-MAX_REMEMBERED);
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
