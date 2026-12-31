/**
 * An agent's question or approval request, read from its provider data into
 * one shape for Claude and Codex: the questions with their options, or what
 * will run, where, what it changes, how risky it looks, and the "always
 * allow" choices the provider supports.
 */
import { changeOf, shortPath } from './tool-lines';

export type QuestionOption = { label: string; description?: string; preview?: string };
export type Question = {
  /** The answer's key: Codex's question id, Claude's question text. */
  key: string;
  header: string;
  text: string;
  options: QuestionOption[];
  multi: boolean;
  /** A free-text answer is accepted beside the options. */
  other: boolean;
  secret: boolean;
};
export type AlwaysChoice = { id: string; scope: string; label: string; detail?: string };
export type Risk = { kind: 'delete' | 'network' | 'outside' | 'root' | 'discard' | 'remote-code' | 'publish'; text: string;
  /** `outside`: the path that is. */
  path?: string };
export type Approval = {
  tool: string;
  /** What the agent says it is doing ("Run the test suite"). */
  description: string;
  /** Claude's prompt sentence, when given. */
  title: string;
  command: string;
  cwd: string;
  file: string;
  /** A unified diff, for file edits. */
  patch: string;
  added: number;
  removed: number;
  risks: Risk[];
  always: AlwaysChoice[];
  /** Approving must not be one stray keystroke (Claude's defaultToNo). */
  defaultToNo: boolean;
  /** Codex permission-subset grants cannot be accepted here. */
  acceptUnsupported: boolean;
  input: unknown;
};

const object = (value: unknown): Record<string, any> => value && typeof value === 'object' && !Array.isArray(value) ? value as Record<string, any> : {};
const text = (value: unknown) => typeof value === 'string' ? value : '';

export function questionsOf(data: Record<string, any>): Question[] {
  const list: unknown[] = Array.isArray(data.questions) ? data.questions : Array.isArray(data.input?.questions) ? data.input.questions : [];
  const codex = Array.isArray(data.questions);
  return list.map((raw, index) => {
    const q = object(raw);
    const options = (Array.isArray(q.options) ? q.options : []).map((o: unknown) => {
      const option = object(o);
      return { label: text(option.label) || String(o), description: text(option.description) || undefined, preview: text(option.preview) || text(option.markdown) || undefined };
    }).filter((o: QuestionOption) => o.label);
    const question = text(q.question) || text(q.header) || `Question ${index + 1}`;
    return {
      key: text(q.id) || question,
      header: text(q.header),
      text: question,
      options,
      multi: !!(q.multiSelect ?? q.multi_select ?? q.multiple),
      // Claude always lets the person type their own answer; Codex says so per question.
      other: !options.length || (codex ? q.isOther !== false : true),
      secret: !!q.isSecret,
    };
  });
}

const NETWORK = /\b(curl|wget|ssh|scp|rsync|nc|ncat|telnet|ftp|sftp|http|https?:\/\/)\b|\bgit\s+(push|fetch|pull|clone)\b|\b(npm|pnpm|yarn|bun)\s+(install|add|i)\b|\bpip3?\s+install\b|\bbrew\s+install\b|\bcargo\s+(install|add)\b|\bgo\s+get\b|\bdocker\s+(pull|push)\b/;

/** A path to read at a glance: `~` for home, and machine-made names (a hash, an ID) cut to their start. The whole path stays in Request details. */
export const elidePath = (path: string, root = '') => shortPath(path, root).split('/').map(part => /^(?=.*\d)(?:[0-9a-f]{24,}|[0-9A-Z]{24,})$/.test(part) ? part.slice(0, 8) + '…' : part).join('/');

const FILE_VERBS: Record<string, string> = { Read: 'Read', Edit: 'Edit', MultiEdit: 'Edit', Write: 'Write', NotebookEdit: 'Edit' };
export type FileRequest = {
  name: string;
  /** "Read notes.md": the request in one breath, for a screen reader. */
  heading: string;
  /** Where it is, on a line of its own. */
  folder: string;
  /** The heading and folder say everything asked: the raw input adds nothing. */
  whole: boolean;
};
/** A request about one file, said by name and folder once. Undefined for anything else. */
export function fileRequest(a: Approval, root: string): FileRequest | undefined {
  const verb = FILE_VERBS[a.tool];
  if (!verb || !a.file || a.command) return;
  const at = a.file.lastIndexOf('/');
  const name = a.file.slice(at + 1) || a.file;
  return { name, heading: `${verb} ${name}`, folder: at > 0 ? elidePath(a.file.slice(0, at), root) : '',
    whole: a.tool === 'Read' && Object.keys(object(a.input)).every(key => key === 'file_path') };
}

/** What the agent wants, as a sentence, with its icon. */
export function askOf(a: Approval, agentName: string): { icon: string; text: string } {
  const who = agentName.charAt(0).toUpperCase() + agentName.slice(1), verb = FILE_VERBS[a.tool];
  // An MCP tool can also take a command argument. Its identity still matters.
  if (a.command && !a.tool.startsWith('mcp__')) return { icon: 'terminal', text: `${who} wants to run a command` };
  if (a.file && verb === 'Read') return /\.(png|jpe?g|gif|webp|heic|bmp)$/i.test(a.file) ? { icon: 'image', text: `${who} wants to see an image` } : { icon: 'file-text', text: `${who} wants to read a file` };
  if (a.file && verb) return { icon: 'pencil', text: `${who} wants to ${verb === 'Edit' ? 'edit' : 'write'} a file` };
  if (a.tool === 'WebFetch') return { icon: 'globe', text: `${who} wants to open a web page` };
  if (a.tool === 'WebSearch') return { icon: 'search', text: `${who} wants to search the web` };
  return { icon: 'shield', text: `${who} wants to use ${a.tool}` };
}

/** The conversation a path says it was attached to, when it has the shape of a retained attachment. Only the Runner can say it is one. */
export const attachedTo = (path: string) => /\/attachments\/([^/]+)\/[0-9a-f]{64}\/[^/]+$/.exec(path)?.[1] || '';

/** "Always" choices that differ only in how long they last, together. */
export function alwaysGroups(rows: readonly DecisionRow[]): { label: string; rows: DecisionRow[] }[] {
  const groups: { label: string; rows: DecisionRow[] }[] = [];
  for (const row of rows) {
    if (!row.choice) continue;
    const group = groups.find(g => g.label === row.label);
    if (group) group.rows.push(row); else groups.push({ label: row.label, rows: [row] });
  }
  return groups;
}

/** The provider's own words, unless they only say the file again. */
export function wordsBeside(a: Approval): string {
  const says = (value: string) => value.includes(a.file) || value.includes(shortPath(a.file));
  return [a.description, a.title].find(value => value && !says(value)) || '';
}

/** An "always" choice's label on a file request: its own folder is "this folder", any other path is short. */
export function fileChoiceLabel(label: string, file: string): string {
  const folder = file.slice(0, file.lastIndexOf('/') + 1);
  return label.split(' and ').map(part => folder.length > 1 && part.endsWith(' ' + folder) ? part.slice(0, -folder.length) + 'anything in this folder' : part.replace(/(^|\s)(\/\S+)/g, (_, space, path) => space + elidePath(path))).join(' and ');
}

/** What could make a command or edit worth a second look, in plain words. */
export function risksOf(command: string, paths: string[], root: string, extra: { network?: string; outside?: string } = {}): Risk[] {
  const risks: Risk[] = [];
  const add = (risk: Risk) => { if (!risks.some(r => r.kind === risk.kind)) risks.push(risk); };
  if (command) {
    if (/\brm\s+(-[a-z]*r[a-z]*f|-[a-z]*f[a-z]*r|-r\b|-R\b|--recursive)/i.test(command) || /\bfind\b.*\s-delete\b/.test(command)) add({ kind: 'delete', text: 'Deletes files recursively' });
    if (/(^|[;&|]\s*)sudo\b/.test(command)) add({ kind: 'root', text: 'Runs as root' });
    if (/\b(curl|wget)\b[^|]*\|\s*(ba|z)?sh\b/.test(command)) add({ kind: 'remote-code', text: 'Runs code it downloads' });
    if (/\bgit\s+push\b.*(--force|-f\b)/.test(command) || /\bgit\s+(reset\s+--hard|clean\s+-[a-z]*f|checkout\s+--\s|restore\s)/.test(command)) add({ kind: 'discard', text: 'Can discard work' });
    if (/\b(npm|pnpm|yarn)\s+publish\b|\bcargo\s+publish\b|\bgh\s+(release|pr\s+merge)\b/.test(command)) add({ kind: 'publish', text: 'Publishes' });
    if (NETWORK.test(command)) add({ kind: 'network', text: 'Uses the network' });
    // Codex wraps commands in a login shell. Inspect the script's paths;
    // the shell executable itself is not a requested file.
    const script = command.replace(/^\s*\/(?:usr\/)?bin\/(?:ba|z|da|k)?sh\s+-l?c\s+['"]?/, '');
    for (const match of script.matchAll(/(?:^|\s|=)((?:\/|~\/)[^\s'";|&)]+)/g)) paths.push(match[1]);
  }
  if (extra.network) add({ kind: 'network', text: extra.network });
  const home = /^~\//;
  const outside = [extra.outside, ...paths].filter((p): p is string => !!p && (home.test(p) || p.startsWith('/')) && !(root && (p === root || p.startsWith(root.endsWith('/') ? root : root + '/'))) && !/^\/dev\/null$/.test(p));
  if (outside.length && root) add({ kind: 'outside', text: `Outside the workspace: ${elidePath(outside[0])}`, path: outside[0] });
  return risks;
}

export function approvalOf(data: Record<string, any>, requestText: string, root: string): Approval {
  const input = data.input ?? data.arguments ?? data;
  const i = object(input);
  const tool = text(data.tool) || text(data.displayName) || (requestText.startsWith('item/') ? requestText.split('/')[1] : requestText) || 'Tool';
  const command = typeof i.command === 'string' ? i.command : Array.isArray(i.command) ? i.command.join(' ') : Array.isArray(i.argv) ? i.argv.join(' ') : text(data.command);
  const cwd = text(data.cwd) || text(i.cwd) || root;
  const file = text(i.file_path) || text(i.notebook_path) || (typeof i.path === 'string' && tool !== 'Bash' ? i.path : '');
  const change = changeOf(tool, input) || (Array.isArray(data.changes) ? changeOf('File changes', data.changes) : undefined);
  const network = data.networkApprovalContext ? `Network access${text(object(data.networkApprovalContext).host) ? ` to ${object(data.networkApprovalContext).host}` : ''}` : tool === 'WebFetch' && typeof i.url === 'string' ? `Fetches ${safeHost(i.url)}` : undefined;
  const paths = [file, ...(change?.diff.files || [])].filter(Boolean);
  return {
    tool,
    description: text(i.description) || text(data.reason) || text(data.description) || text(data.decisionReason),
    title: text(data.title),
    command, cwd, file,
    patch: change?.patch || '',
    added: change?.diff.added || 0,
    removed: change?.diff.removed || 0,
    risks: risksOf(command, paths, root, { network, outside: text(data.blockedPath) || text(data.grantRoot) }),
    always: (Array.isArray(data.always) ? data.always : []).map(object).filter(c => typeof c.id === 'string' && typeof c.label === 'string').map(c => ({ id: c.id, scope: text(c.scope) || 'conversation', label: c.label, detail: text(c.detail) || undefined })),
    defaultToNo: !!data.defaultToNo,
    // Codex asking for more access: a Runner that can grant it says so (grantable).
    acceptUnsupported: requestText === 'item/permissions/requestApproval' && data.grantable !== true,
    input,
  };
}
const safeHost = (url: string) => { try { return new URL(url).host; } catch { return url; } };

/**
 * An approval card's choices, in order, with the keys that pick them: a digit
 * (its place) and a letter (y, a for the first "always", n, f for Full
 * access). "Allow and enable Full access" comes after Deny, so the other
 * rows keep their digits whether or not it is offered. A request the agent
 * marks default-to-no (Claude's defaultToNo) is never approved by one key:
 * only Deny keeps a key, so no digit or letter picks an allow row.
 */
export type DecisionRow = { id: string; label: string; detail?: string; tone: 'allow' | 'always' | 'deny'; choice?: AlwaysChoice; digit?: string; key?: string; fullAccess?: boolean };
export function decisionRows(approval: Pick<Approval, 'always' | 'defaultToNo'>, agentName: string, { fullAccess = false }: { fullAccess?: boolean } = {}): DecisionRow[] {
  const careful = approval.defaultToNo;
  const rows: DecisionRow[] = [
    { id: 'once', label: 'Allow once', key: 'y', tone: 'allow' },
    ...approval.always.map((choice, i): DecisionRow => ({ id: `always:${choice.id}`, label: `Always allow ${choice.label}`, detail: choice.detail, key: i === 0 ? 'a' : undefined, tone: 'always', choice })),
    { id: 'deny', label: 'Deny', detail: `Tell ${agentName} what to do instead`, key: 'n', tone: 'deny' },
    ...(fullAccess ? [{ id: 'full', label: 'Allow and enable Full access', detail: 'Approves this request and enables Full access for the rest of this conversation. The agent can access files and run ordinary commands without asking.', key: 'f', tone: 'always', fullAccess: true } satisfies DecisionRow] : []),
  ];
  return rows.map((row, i) => careful && row.tone !== 'deny' ? { ...row, key: undefined } : careful ? row : { ...row, digit: i < 9 ? String(i + 1) : undefined });
}
/** The row a key picks, if any: its digit or its letter. */
export function decisionForKey(rows: readonly DecisionRow[], key: string): DecisionRow | undefined {
  const lower = key.toLowerCase();
  return rows.find(row => row.digit === key || row.key === lower);
}

/** "this conversation", "this workspace": where an always choice applies. */
export function scopeWords(scope: string): string {
  return ({ conversation: 'in this conversation', workspace: 'in this workspace', prefix: 'in this conversation', host: 'in Codex’s network policy' } as Record<string, string>)[scope] || '';
}

/** What the conversation keeps of a request, to say later how it was answered. */
export type RequestNote =
  | { kind: 'question'; questions: { key: string; header: string; text: string }[] }
  | { kind: 'approval'; tool: string; target: string; always: AlwaysChoice[] };

export function requestNote(type: string, data: Record<string, any>, requestText: string): RequestNote | undefined {
  if (type === 'question') return { kind: 'question', questions: questionsOf(data).map(({ key, header, text }) => ({ key, header, text })) };
  if (type !== 'approval') return;
  const a = approvalOf(data, requestText, '');
  return { kind: 'approval', tool: a.tool, target: (a.command || a.file || a.description).slice(0, 200), always: a.always };
}

/** How a request was answered, in one quiet line of the conversation. */
export type AnswerNote =
  | { kind: 'answered'; from?: string; answers: { question: string; answer: string }[]; operationId?: string }
  | { kind: 'always'; tool: string; target: string; label: string; scope: string }
  | { kind: 'declined'; tool: string; target: string; reason: string };

export function answerNote(note: RequestNote | undefined, response: Record<string, any>, operationId = ''): AnswerNote | undefined {
  if (response.kind === 'answer') {
    const answers = Object.entries(object(response.answers)).map(([key, values]) => {
      const q = note?.kind === 'question' ? note.questions.find(q => q.key === key) : undefined;
      return { question: q?.header || q?.text || key, answer: (Array.isArray(values) ? values : [values]).join(', ') };
    });
    // Who answered for the person (Know Me), and the operation its log names.
    return answers.length ? { kind: 'answered', answers, ...(response.from ? {from: text(response.from), ...(operationId ? { operationId } : {})} : {}) } : undefined;
  }
  if (response.kind !== 'approve') return;
  const tool = note?.kind === 'approval' ? note.tool : 'Request', target = note?.kind === 'approval' ? note.target : '';
  if (response.decision === 'accept' && response.always) {
    const choice = note?.kind === 'approval' ? note.always.find(c => c.id === response.always) : undefined;
    return { kind: 'always', tool, target, label: choice?.label || response.always, scope: choice?.scope || '' };
  }
  if (response.decision === 'decline' || response.decision === 'cancel') return { kind: 'declined', tool, target, reason: text(response.reason) };
  return;
}
