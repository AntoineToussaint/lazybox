/**
 * Which pasted links get a card in the message box, without React. Nothing
 * here contacts a site: a card asks the Runner for its preview only when the
 * person chooses Show preview.
 */
import { itemNumber, itemReference, itemRepository } from './item-context';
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

/** Full-width punctuation that ends a sentence, not an address. */
const WIDE_END = /[。，、！？；：」』】》”’…]$/;
const count = (text: string, char: string) => text.split(char).length - 1;

/**
 * How much of `raw` (an address and whatever follows it without a space) is
 * the first address: up to Markdown's `](`; a separator right before another
 * address, unless this one already holds an address (a list in its query);
 * or a full-width stop or quote after a plain ASCII address. One written with
 * its own characters (/wiki/你好，李焕英) keeps its punctuation.
 */
function addressLength(raw: string): number {
  const ends = [raw.length, raw.indexOf('](')];
  for (const match of raw.matchAll(/[,;|](?=https?:\/\/)/gi)) {
    if (!/:\/\/|%3a%2f%2f/i.test(raw.slice('https://'.length, match.index))) { ends.push(match.index); break; }
  }
  const wide = raw.search(/[^\x21-\x7e]/);
  if (wide > 0 && /[。，「」『』“”]/.test(raw[wide]) && !/[/=_-]/.test(raw[wide - 1])) ends.push(wide);
  return Math.min(...ends.filter(end => end > 0));
}

/** An address less the punctuation, ASCII or full-width, that ends the sentence around it. */
function trimWritten(written: string): string {
  for (let url = written;;) {
    let next = trimLink(url);
    if (WIDE_END.test(next) || (next.endsWith('）') && count(next, '）') > count(next, '（'))) next = next.slice(0, -1);
    if (next === url) return url;
    url = next;
  }
}

/** The public web pages `text` links to, in order, each once. */
export function linksIn(text: string): string[] {
  const links = new Set<string>();
  // An apostrophe is part of an address (/Moore's_law), unless one opened a
  // quote around it. (No lookbehind: the WebKit of macOS 12 cannot parse it.)
  const pattern = /'(https?:\/\/[^\s<>"'`]+)|\b(https?:\/\/[^\s<>"`]+)/gi;
  for (let match = pattern.exec(text); match; match = pattern.exec(text)) {
    const raw = match[1] ?? match[2], length = addressLength(raw);
    pattern.lastIndex -= raw.length - length;
    const page = webPage(trimWritten(raw.slice(0, length)));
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

type GitHubCard = { repository: string; icon: 'repository' | 'pullRequest' | 'issue'; detail: string };

// These GitHub routes also have two path segments, e.g. /settings/tokens.
const githubRoutes = new Set(['account', 'apps', 'codespaces', 'collections', 'contact', 'enterprise', 'enterprises',
  'events', 'explore', 'features', 'issues', 'login', 'marketplace', 'notifications', 'orgs', 'organizations',
  'pricing', 'pulls', 'search', 'security', 'settings', 'site', 'sponsors', 'topics', 'trending', 'users']);

function githubCard(url: URL): GitHubCard | undefined {
  if (!/^(www\.)?github\.com$/.test(url.host) || url.username || url.password) return;
  const [, owner, repo, section] = url.pathname.split('/');
  if (!owner || !repo || githubRoutes.has(owner.toLowerCase())) return;
  const item = itemReference(url.href);
  if (item) {
    const pull = section.toLowerCase() === 'pull';
    return { repository: itemRepository(item), icon: pull ? 'pullRequest' : 'issue',
      detail: `GitHub · ${pull ? 'PR' : 'Issue'} #${itemNumber(item)}` };
  }
  if (!/^\/[a-z0-9-]+\/[a-z0-9_.-]+\/?$/i.test(url.pathname)) return;
  const name = repo.replace(/\.git$/i, '');
  if (name) return { repository: `${owner}/${name}`, icon: 'repository', detail: 'GitHub · Repository' };
}

/** Keep the actual host for the preview permission, even on a recognized card. */
export function linkLabel(link: string): { host: string; path: string; github?: GitHubCard } {
  const url = new URL(link);
  const github = githubCard(url);
  const label = { host: url.host, path: url.pathname === '/' ? '' : url.pathname };
  return github ? { ...label, github } : label;
}
