import { fuzzyMatch } from './fuzzy';
import { isModelAlias, modelName, resolveModel, sameModel, type ProviderModel } from './conversation-model';
import { agentTitle, isAcp } from './providers';

/**
 * Slash commands in the message box: `/` at the very start of the box opens a
 * menu of what can be run — Lazybox's own commands (they do the real thing,
 * never send text), the agent's own slash commands (sent as the prompt, the
 * provider executes them) and the snippets (inserted). This module is the pure
 * part: parsing what is typed, filtering and ranking, argument choices and the
 * rule for what Enter does. SlashMenu.tsx draws it; useSlashCommands.tsx runs it.
 */
export type SlashGroup = 'lazybox' | 'provider' | 'snippet';
export const SLASH_GROUPS: readonly SlashGroup[] = ['lazybox', 'provider', 'snippet'];

/** One value an argument can take (a model, a permission mode), as it is listed. */
export type SlashChoice = { value: string; label: string; detail?: string; current?: boolean; disabled?: string; keywords?: string; effort?: string };
export type SlashCommand = {
  /** Unique across groups: `lazybox:model`, `provider:review-pr`, `snippet:review`. */
  key: string;
  /** Without the slash. */
  name: string;
  group: SlashGroup;
  description: string;
  /** What follows the name, as the provider or Lazybox writes it: `<name>`, `quiet|verbose`. */
  argumentHint?: string;
  icon: string;
  aliases?: string[];
  /** Why it cannot run now. It is still listed, so the person learns it exists. */
  disabled?: string;
  /**
   * Lazybox's command does nothing for this provider (`/compact` for an ACP
   * agent): the agent's own command of the same name, if it has one, takes its
   * place in the menu and on Enter.
   */
  unsupported?: boolean;
  /** The argument is picked from these as it is typed. */
  choices?: SlashChoice[];
  /** A free argument is required (`/rename <title>`): choosing it completes `/name ` first. */
  needsArgument?: boolean;
  /** A free argument is accepted besides the choices (a model id not in the list). */
  freeArgument?: boolean;
  /** A snippet's body, inserted when chosen. */
  body?: string;
  /** A short tag after the name: "Next" for a snippet the last one chains to. */
  badge?: string;
  /** Extra words the filter matches (the action registry's keywords). */
  keywords?: string;
  /**
   * Names (lowercased) this command answers to that another command runs
   * when typed (slashCommandList): it is still listed, and chosen from the
   * menu it runs. Typed, it is `/lazybox:name`, `/agent:name` or `/snippet:name`.
   */
  yields?: string[];
};

/**
 * Which command a contested name runs, by name (lowercased): the person's
 * choice in Settings → Shortcuts. A name without one runs Lazybox's command,
 * else the agent's, else a snippet.
 */
export type NameChoices = Readonly<Record<string, SlashGroup>>;
/** How a command is typed when another one has its name: `/agent:status`. */
export const GROUP_QUALIFIER: Record<SlashGroup, string> = { lazybox: 'lazybox', provider: 'agent', snippet: 'snippet' };
/** `/name` for the command a name runs, `/agent:name` for one that yields it. */
export const typedName = (command: SlashCommand) => command.yields?.includes(command.name.toLowerCase()) ? `${GROUP_QUALIFIER[command.group]}:${command.name}` : command.name;

// ---- What is typed ------------------------------------------------------

export type SlashInput = { name: string; args: string; /** Something (a space) follows the name. */ completed: boolean };
/**
 * The command at the start of the message box: `/name` and what follows it.
 * Null when the box does not start with one — including a path such as
 * `/usr/local/bin`, whose first word holds another slash.
 */
export function parseSlash(text: string): SlashInput | null {
  const match = /^\/([^\s/]*)(?:(\s)([\s\S]*))?$/.exec(text);
  if (!match) return null;
  return { name: match[1], args: match[3] ?? '', completed: match[2] !== undefined };
}
/** A first word that reads as a command, not a path or a stray slash: `/compact`, `/review-pr`, `/plugin:tool`. */
export const COMMAND_NAME = /^[A-Za-z][\w:.-]*$/;

/** Every name a command answers to, lowercased. */
const names = (command: SlashCommand) => [command.name, ...(command.aliases || [])].map(name => name.toLowerCase());
/**
 * The command a name means: the one that does not yield it (the person's
 * choice, else Lazybox's own first, then the agent's, then a snippet). A
 * qualified name (`agent:status`) means that group's command of the name.
 */
export function findCommand(commands: readonly SlashCommand[], name: string): SlashCommand | undefined {
  const lower = name.toLowerCase();
  for (const yielding of [false, true]) for (const group of SLASH_GROUPS) {
    const found = commands.find(command => command.group === group && names(command).includes(lower) && !!command.yields?.includes(lower) === yielding);
    if (found) return found;
  }
  const [qualifier, ...rest] = lower.split(':');
  const group = SLASH_GROUPS.find(g => GROUP_QUALIFIER[g] === qualifier);
  if (!group || !rest.length) return undefined;
  const bare = rest.join(':');
  return commands.find(command => command.group === group && names(command).includes(bare));
}
/** What a typed name is without its qualifier: `agent:status` → `status`, when it names that group's command. */
export function unqualifiedName(commands: readonly SlashCommand[], name: string): string {
  const lower = name.toLowerCase();
  if (commands.some(command => names(command).includes(lower))) return name;
  return findCommand(commands, name)?.name || name;
}

// ---- Filtering and ranking ----------------------------------------------

export type RankedCommand = { command: SlashCommand; score: number; positions: number[] };
// Optimal string alignment distance (Levenshtein with adjacent swaps).
// Only close whole names qualify. Keep the work per keystroke bounded even
// for a pasted line or a catalog with hundreds of commands.
function spellingDistance(query: string, name: string): number {
  const limit = query.length >= 5 ? 2 : 1;
  if (query.length < 4 || query.length > 64 || Math.abs(query.length - name.length) > limit) return Infinity;
  let previous = Array.from({ length: name.length + 1 }, (_, i) => i);
  let older = new Array<number>(previous.length), row = new Array<number>(previous.length);
  for (let i = 1; i <= query.length; i++) {
    row[0] = i;
    let minimum = i;
    for (let j = 1; j <= name.length; j++) {
      let cost = Math.min(previous[j] + 1, row[j - 1] + 1, previous[j - 1] + Number(query[i - 1] !== name[j - 1]));
      if (i > 1 && j > 1 && query[i - 1] === name[j - 2] && query[i - 2] === name[j - 1]) {
        cost = Math.min(cost, older[j - 2] + 1);
      }
      row[j] = cost;
      minimum = Math.min(minimum, cost);
    }
    if (minimum > limit) return Infinity;
    [older, previous, row] = [previous, row, older];
  }
  return previous[name.length] <= limit ? previous[name.length] : Infinity;
}

function commandMatch(q: string, name: string, runs: boolean) {
  const lower = name.toLowerCase();
  const match = fuzzyMatch(q, name);
  // Separate score ranges keep exact names and prefixes ahead of corrections.
  let score = -Infinity;
  if (lower === q && runs) score = 5000;
  else if (lower.startsWith(q)) score = 2400 - name.length * 0.5;
  else {
    // Ordered matches already give the minimum edit cost (insertions only).
    const distance = match && q.length >= 4 ? lower.length - q.length : spellingDistance(q, lower);
    if (distance <= 2) score = 1800 - 150 * distance;
    else if (match) score = 200 + Math.min(1100, match.score);
  }
  return { score, positions: match?.positions || [] };
}

// Short prefixes should surface everyday actions even before this person
// has any usage history. Never promote destructive commands or keyword hits.
const commonCommands = new Set(['lazybox:review', 'lazybox:model', 'lazybox:permissions', 'lazybox:compact', 'lazybox:subscription', 'lazybox:diff', 'lazybox:help']);

type CommandUsage = Readonly<Record<string, { count: number }>>;
/** Group by source but select the strongest enabled match across all groups.
 * Only suggestions use spelling distance. Sending still resolves literal names. */
export function rankCommands(query: string, commands: readonly SlashCommand[], usage: CommandUsage = {}): { items: RankedCommand[]; best: number } {
  const q = query.toLowerCase();
  const scored: RankedCommand[] = [];
  commands.forEach((command, order) => {
    if (!q) { scored.push({ command, score: -order, positions: [] }); return; }
    const runs = !command.yields?.includes(q);
    let { score, positions } = commandMatch(q, command.name, runs);
    for (const alias of command.aliases || []) {
      const aliasScore = commandMatch(q, alias, runs).score - 10;
      if (aliasScore > score) { score = aliasScore; positions = []; }
    }
    // Keep the existing /rev shortcut behavior. An exact snippet inserts
    // text, and can yield to a more frequently used command prefix.
    const exactCommand = command.group !== 'snippet' && runs && names(command).includes(q);
    if (command.group === 'snippet' && command.name.toLowerCase() === q && runs) score = 2410;
    const count = usage[command.key]?.count || 0;
    const common = commonCommands.has(command.key);
    if (!exactCommand && runs && !command.disabled && q.length <= 3 && (common || count >= 3)) {
      // A missing letter in a short prefix (/rei → /review) can beat a
      // literal prefix of a rare command. Longer input narrows normally.
      if (q.length === 3 && positions[0] === 0 && positions[2] === 3) {
        score = Math.max(score, 2390);
      }
      if (common && score >= 2390) score += 10;
    }
    if (!exactCommand && count > 0) score += Math.min(90, 18 * Math.log2(1 + count));
    // Words of the description or keywords: only a whole word start, so a stray letter run does not match.
    if (score === -Infinity && q.length >= 3) {
      const words = `${command.description} ${command.keywords || ''}`.toLowerCase().split(/[^a-z0-9]+/);
      if (words.some(word => word.startsWith(q))) score = 100 - command.name.length;
    }
    if (score > -Infinity) scored.push({ command, score, positions });
  });
  const groupIndex = (command: SlashCommand) => SLASH_GROUPS.indexOf(command.group);
  // A command that yields the typed name to another never comes before it, however often it was used: Enter on
  // `/diff` runs what `/diff` means, as decideSend does. Among other matches, habit still decides.
  const yielded = (item: RankedCommand) => !!q && !!item.command.yields?.includes(q);
  const compare = (a: RankedCommand, b: RankedCommand) => Number(yielded(a)) - Number(yielded(b)) || b.score - a.score;
  const items = scored.sort((a, b) => groupIndex(a.command) - groupIndex(b.command) || compare(a, b));
  let best = items.length ? 0 : -1;
  if (q) items.forEach((item, i) => { if (!item.command.disabled && (best < 0 || items[best].command.disabled || compare(item, items[best]) < 0)) best = i; });
  else best = items.findIndex(item => !item.command.disabled);
  return { items, best };
}

/** The choices an argument matches, the current one first when nothing is typed. */
export function rankChoices(query: string, choices: readonly SlashChoice[]): { items: SlashChoice[]; best: number } {
  const q = query.trim().toLowerCase();
  if (!q) {
    const best = choices.findIndex(choice => !choice.disabled && !choice.current);
    return { items: [...choices], best: best >= 0 ? best : choices.findIndex(choice => !choice.disabled) };
  }
  const scored = choices.flatMap(choice => {
    const exact = choice.value.toLowerCase() === q || choice.label.toLowerCase() === q;
    const match = fuzzyMatch(q, choice.label) || fuzzyMatch(q, choice.value);
    const extra = !match && choice.keywords && choice.keywords.toLowerCase().split(/\s+/).some(word => word.startsWith(q));
    return match || extra ? [{ choice, score: (match?.score ?? 50) + (exact ? 5000 : 0) }] : [];
  }).sort((a, b) => b.score - a.score);
  const items = scored.map(item => item.choice);
  return { items, best: items.findIndex(choice => !choice.disabled) };
}

// ---- The menu -----------------------------------------------------------

export type SlashMenuState =
  /** Typing a name: the commands it matches. */
  | { kind: 'commands'; query: string; items: RankedCommand[]; best: number }
  /** After a command with choices: the choices the argument matches. */
  | { kind: 'choices'; command: SlashCommand; query: string; items: SlashChoice[]; best: number }
  /** After any other command: what it takes. */
  | { kind: 'hint'; command: SlashCommand; args: string };

const modelOrder = new Intl.Collator('en', { numeric: true, sensitivity: 'base' });

/** Keep the current model visible and sort the other names independently of catalog order. */
export function orderedModelChoices(choices: readonly SlashChoice[]): SlashChoice[] {
  return [...choices].sort((a, b) =>
    Number(!!b.current) - Number(!!a.current) || Number(b.value === DEFAULT_MODEL) - Number(a.value === DEFAULT_MODEL) || modelOrder.compare(a.label, b.label) ||
    modelOrder.compare(a.value, b.value) || (a.value < b.value ? -1 : a.value > b.value ? 1 : 0),
  );
}

/**
 * What the menu shows for the message box's text, or null for no menu: the
 * box does not start with a command, holds more than one line, the person
 * closed the menu (Esc), or nothing matches — a message that merely starts
 * with a slash is never held up by an empty menu.
 */
export function slashMenu(text: string, commands: readonly SlashCommand[], dismissed = false, usage: CommandUsage = {}): SlashMenuState | null {
  if (dismissed || text.includes('\n')) return null;
  const input = parseSlash(text);
  if (!input) return null;
  if (!input.completed) {
    if (input.name && !/^[\w:.-]+$/.test(input.name)) return null;
    const { items, best } = rankCommands(input.name, commands, usage);
    return items.length ? { kind: 'commands', query: input.name, items, best } : null;
  }
  const command = findCommand(commands, input.name);
  if (!command || command.group === 'snippet') return null;
  if (command.choices?.length) {
    const choices = command.key === 'lazybox:model' ? orderedModelChoices(command.choices) : command.choices;
    const { items, best } = rankChoices(input.args, choices);
    if (items.length) return { kind: 'choices', command, query: input.args, items, best };
  }
  return command.argumentHint ? { kind: 'hint', command, args: input.args } : null;
}

// ---- What Enter does ----------------------------------------------------

export type SlashDecision =
  /** An ordinary message: send it. */
  | { kind: 'text' }
  /** Lazybox's own command: run it, send nothing. */
  | { kind: 'lazybox'; command: SlashCommand; args: string }
  /** The agent's own command: send the text as the prompt, the provider runs it. */
  | { kind: 'provider'; command: SlashCommand; args: string }
  /** A snippet's name: put its body in the box. */
  | { kind: 'snippet'; command: SlashCommand };
/** Run known commands locally or through the provider. Other input follows the normal message path. */
export function decideSend(text: string, commands: readonly SlashCommand[]): SlashDecision {
  const input = parseSlash(text.trimEnd());
  if (!input || !COMMAND_NAME.test(input.name)) return { kind: 'text' };
  const command = findCommand(commands, input.name);
  if (!command || command.unsupported) return { kind: 'text' };
  if (command.group === 'snippet') return { kind: 'snippet', command };
  return { kind: command.group, command, args: input.args.trim() };
}

// ---- The commands -------------------------------------------------------

/** The agent's catalog, as the worker reports it (`command_catalog`). */
export type ProviderCommand = { name: string; description: string; argumentHint: string; aliases?: string[]; builtin?: boolean };
export type CommandCatalog = { commands: ProviderCommand[]; models: ProviderModel[]; terminal: string[] };
export const emptyCatalog = (): CommandCatalog => ({ commands: [], models: [], terminal: [] });
const text = (value: unknown, limit: number) => typeof value === 'string' ? value.slice(0, limit) : '';
/** A `command_catalog` payload folded into what was known: a part it lacks (models, say) is kept. */
export function mergeCatalog(previous: CommandCatalog, payload: Record<string, unknown>): CommandCatalog {
  const next = { ...previous };
  if (Array.isArray(payload.commands)) next.commands = payload.commands.flatMap((raw): ProviderCommand[] => {
    const c = raw as Record<string, unknown>;
    const name = text(c?.name, 80).replace(/^\//, '');
    if (!COMMAND_NAME.test(name)) return [];
    const aliases = Array.isArray(c.aliases) ? c.aliases.map(alias => text(alias, 80).replace(/^\//, '')).filter(alias => COMMAND_NAME.test(alias)) : undefined;
    return [{ name, description: text(c.description, 300), argumentHint: text(c.argumentHint, 120), ...(aliases?.length ? { aliases } : {}), ...(c.builtin ? { builtin: true } : {}) }];
  }).slice(0, 400);
  if (Array.isArray(payload.models)) next.models = payload.models.flatMap((raw): ProviderModel[] => {
    const m = raw as Record<string, unknown>;
    const value = text(m?.value, 200);
    const effortLevels = Array.isArray(m?.effortLevels) ? m.effortLevels.filter((level): level is string => typeof level === 'string' && /^[a-z][a-z0-9_-]{0,31}$/.test(level)) : [];
    return value ? [{ ...(effortLevels.length ? { effortLevels } : {}), value, displayName: text(m.displayName, 120) || value, description: text(m.description, 300) }] : [];
  }).slice(0, 100);
  if (Array.isArray(payload.terminal)) next.terminal = payload.terminal.map(name => text(name, 80).replace(/^\//, '')).filter(Boolean);
  return next;
}

const REASONING_EFFORTS: readonly string[] = ['none', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max', 'ultra'];
export const isReasoningEffort = (value: string, models: readonly ProviderModel[] = []) =>
  REASONING_EFFORTS.includes(value) || models.some(m => m.effortLevels?.includes(value));

export function parseModelSwitch(value: string, models: readonly ProviderModel[] = []): { name: string; effort: string } {
  const text = value.trim();
  const suffix = /\s+(\S+)$/.exec(text);
  if (suffix) {
    const name = text.slice(0, suffix.index);
    const target = resolveModel(name, models);
    if (isReasoningEffort(suffix[1], models.filter(m => m.value === target))) return { name, effort: suffix[1] };
  }
  return { name: text, effort: '' };
}

export type PermissionMode = 'ask' | 'read-only' | 'yolo';
export const PERMISSION_LABELS: Record<PermissionMode, string> = { ask: 'Ask for approval', 'read-only': 'Read only', yolo: 'Full access' };
export function conversationPermissionLabel(mode?: string): string {
  if (!mode || mode === 'inherit') return 'CLI settings';
  return PERMISSION_LABELS[mode as PermissionMode] || mode;
}
const PERMISSION_DETAILS: Record<PermissionMode, string> = { ask: 'Asks before commands and edits', 'read-only': 'Reads and plans, changes nothing', yolo: 'Runs agent tools and ordinary Lazybox commands without approval' };
/**
 * Why an agent cannot take a permission mode now (YOLO in plan mode), or ''.
 * The mode it is in is never blocked: every list shows it as the current,
 * selected choice, and choosing it again changes nothing.
 */
export function permissionBlocked(workflow: string | undefined, mode: string, ceiling?: string) {
  if (ceiling === 'revoked') return 'This mission assignment has ended';
  if ((ceiling === 'ask' && mode === 'yolo') || (ceiling === 'read-only' && mode !== 'read-only'))
    return 'This mode exceeds the project permission limit';
  return mode === 'yolo' && workflow === 'plan' ? 'Full access is unavailable in plan mode' : '';
}
/** The model choices the ⋯ menu shows before "More": the first of the provider's list, and the current one wherever it is. */
export const MODEL_CHOICES_SHOWN = 4;
export function shownModelChoices<T extends { current?: boolean }>(choices: readonly T[], expanded: boolean): { shown: T[]; more: number } {
  // One hidden model is not worth a "More" button.
  if (expanded || choices.length <= MODEL_CHOICES_SHOWN + 1) return { shown: [...choices], more: 0 };
  const current = choices.findIndex(choice => choice.current);
  const shown = choices.filter((_, i) => i < MODEL_CHOICES_SHOWN || i === current);
  return { shown, more: choices.length - shown.length };
}
export const DETAIL_CHOICES: SlashChoice[] = [
  { value: 'quiet', label: 'Quiet', detail: 'Only what the agent says, its decisions and edits' },
  { value: 'verbose', label: 'Verbose', detail: 'Every tool call on its own line' },
];

/** What Lazybox's commands need to know about the conversation in front. */
export type SlashContext = {
  costDashboard?: boolean;
  /** "claude", "codex" or an ACP agent ("acp:gemini", providers.ts). */
  provider: string;
  /** The agent's name: "Claude", "Gemini CLI". */
  agentName?: string;
  /** There is a live conversation (not saved, not still connecting). */
  live: boolean;
  busy: boolean;
  /** A coding conversation (assistants take no permissions or Run). */
  coding: boolean;
  reviewer?: boolean;
  /** In a workspace: review, artifacts and missions belong to one. */
  workspace: boolean;
  permission: string;
  planWorkflow: boolean;
  livePermission: boolean;
  missionPermissionCeiling?: string;
  model: string;
  effort?: string;
  liveModel: boolean;
  /** The provider can resume: a restart (model, permissions) keeps the conversation. */
  resumable: boolean;
  /** The Runner and running agent catalogs merged for this conversation. */
  models: readonly ProviderModel[];
  /** The agent has said something that can be tracked. */
  agentMessage: boolean;
  /** The agent's latest shell block, to run. */
  shellBlock: boolean;
  /** The agent's catalog has /compact. */
  compact: boolean;
  clearBlocked?: string;
  cleanTaken?: boolean;
  detail: string;
  /** More than one subscription of this provider: switching means something. */
  subscriptions: number;
  /** Who can review this conversation's work, the default first (review-model.ts reviewerChoices). */
  reviewAccess?: string;
  reviewers?: readonly { key: string; label: string; /** Why it cannot review now (review-model.ts ReviewerChoice.blocked). */ blocked?: string }[];
  /** Whether the agent has the agent browser (Session.browserAccess): has, can_give, off, or "" where it does not apply. */
  browser?: string;
};

/** The agent can say which MCP servers it connected to: a running Claude or Codex conversation. */
export const listsMcpServers = (ctx: { provider: string; live: boolean }) => ctx.live && (ctx.provider === 'codex' || ctx.provider === 'claude');
const unless = (...reasons: (string | false | undefined)[]) => reasons.find(Boolean) || undefined;
/** Lazybox's own commands, each with why it cannot run now (when it cannot). */
export function lazyboxCommands(ctx: SlashContext): SlashCommand[] {
  const notLive = !ctx.live && 'The conversation is not running';
  const agentName = ctx.agentName || agentTitle(ctx.provider);
  const restart = (live: boolean) => live ? '' : ctx.resumable ? ' (restarts the agent; the conversation continues)' : '';
  const catalog = ctx.models;
  const models = modelChoices(catalog, ctx.model);
  const current = models.find(choice => choice.current);
  const levels = catalog.find(model => model.value === current?.value)?.effortLevels || [];
  const priority = (level: string) => {
    const index = REASONING_EFFORTS.indexOf(level);
    return index < 0 ? REASONING_EFFORTS.length : index;
  };
  const efforts = [...new Set(levels)].sort((a, b) => priority(a) - priority(b) || modelOrder.compare(a, b))
    .map(level => ({ value: level, label: level, effort: level, current: level === ctx.effort, detail: current?.label }));
  const permissions: SlashChoice[] = (['ask', 'read-only', 'yolo'] as PermissionMode[]).map(mode => ({ value: mode, label: PERMISSION_LABELS[mode], detail: PERMISSION_DETAILS[mode] + restart(ctx.livePermission), current: ctx.permission === mode, disabled: permissionBlocked(ctx.planWorkflow ? 'plan' : '', mode, ctx.missionPermissionCeiling) || undefined, keywords: mode === 'yolo' ? 'yolo bypass dangerous skip' : mode === 'ask' ? 'approve default' : 'plan readonly' }));
  return [
    { key: 'lazybox:model', name: 'model', group: 'lazybox', icon: 'sparkle', argumentHint: '<name> [effort]', description: ctx.liveModel ? `Switch ${agentName}'s model` : `Switch ${agentName}'s model${restart(false)}`, choices: models, freeArgument: true, disabled: unless(notLive), keywords: 'opus sonnet haiku gpt' },
    { key: 'lazybox:permissions', name: 'permissions', group: 'lazybox', icon: 'shield', argumentHint: 'ask|read-only|yolo', aliases: ['permission', 'yolo'], description: 'Change agent and Lazybox command permissions', choices: permissions, disabled: unless(notLive, !ctx.coding && !ctx.reviewer && 'Assistants are read-only') },
    { key: 'lazybox:subscription', name: 'subscription', group: 'lazybox', icon: 'card', description: 'Switch subscription…', aliases: ['account'], disabled: unless(notLive), keywords: 'account login profile limit' },
    { key: 'lazybox:browser', name: 'browser', group: 'lazybox', icon: 'globe', description: `Give ${agentName} the browser${ctx.browser === 'can_give' ? ' (restarts the agent; the conversation continues)' : ''}`,
      disabled: unless(notLive, ctx.browser === 'has' && `${agentName} has the browser`, ctx.browser === 'off' && 'The agent browser is off in Settings → Browser', !ctx.browser && 'The agent browser is not available in this conversation'),
      unsupported: !ctx.browser, keywords: 'chromium web page preview playwright' },
    { key: 'lazybox:compact', name: 'compact', group: 'lazybox', icon: 'collapse', description: 'Compact the context: summarize the conversation so far', disabled: unless(notLive, ctx.busy && 'Wait for the turn to finish', !ctx.compact && (isAcp(ctx.provider) ? `${agentName} has no /compact; see its own commands` : 'Not available until the agent reports its commands')), unsupported: !ctx.compact, keywords: 'summarize context shrink tokens' },
    { key: 'lazybox:clear', name: 'clear', group: 'lazybox', icon: 'collapse', description: 'Clear agent context and messages in this conversation (files stay unchanged)',
      aliases: ctx.cleanTaken || isAcp(ctx.provider) ? [] : ['clean'],
      disabled: unless(notLive, ctx.busy && 'Wait for the turn to finish', !ctx.coding && 'Only in a coding conversation', !['claude', 'codex'].includes(ctx.provider) && 'Use the agent’s own context command', ctx.clearBlocked),
      unsupported: isAcp(ctx.provider), keywords: 'reset context history' },
    { key: 'lazybox:new', name: 'new', group: 'lazybox', icon: 'plus', description: 'New conversation in this workspace (this one is kept)', disabled: unless(!ctx.workspace && 'Only in a workspace'), keywords: 'reset fresh start' },
    ...(ctx.costDashboard ? [{ key: 'lazybox:pr-cost', name: 'pr-cost', group: 'lazybox', icon: 'activity', description: 'Show workspace and pull request cost estimates', keywords: 'dashboard spend' } as SlashCommand] : []),
    { key: 'lazybox:cost', name: 'cost', group: 'lazybox', icon: 'activity', description: 'Token cost of this conversation', aliases: ['usage'], keywords: 'tokens price money spend' },
    // Claude and Codex report what a running conversation connected to; the
    // servers themselves are Lazybox's, the same for every agent (MCP.md).
    { key: 'lazybox:mcp', name: 'mcp', group: 'lazybox', icon: 'puzzle', description: listsMcpServers(ctx) ? 'List the MCP servers of this conversation' : 'Manage MCP servers in Settings…', keywords: 'tools integrations servers connectors' },
    ...(ctx.provider === 'codex' && ctx.live ? (['skills', 'apps', 'plugins'] as const).map(name => ({
      key: `lazybox:${name}`, name, group: 'lazybox' as const, icon: 'puzzle', description: `List Codex ${name}`,
    })) : []),
    { key: 'lazybox:diff', name: 'diff', group: 'lazybox', icon: 'branch', description: 'Open this workspace’s changes', disabled: unless(!ctx.workspace && 'Only in a workspace') },
    { key: 'lazybox:status', name: 'status', group: 'lazybox', icon: 'activity', description: 'Show conversation status and context usage' },
    { key: 'lazybox:copy', name: 'copy', group: 'lazybox', icon: 'copy', description: 'Copy the latest agent reply', freeArgument: true, disabled: unless(!ctx.agentMessage && 'No reply to copy yet') },
    ...(efforts.length || ctx.provider === 'claude' || ctx.provider === 'codex' ? [
      { key: 'lazybox:effort', name: 'effort', group: 'lazybox' as const, icon: 'sliders', description: 'Show or change the current model’s reasoning effort', choices: efforts, freeArgument: true, disabled: unless(notLive) },
    ] : []),
    { key: 'lazybox:context', name: 'context', group: 'lazybox', icon: 'activity', description: 'How full the context window is', keywords: 'tokens window memory' },
    { key: 'lazybox:coordinate', name: 'coordinate', group: 'lazybox', icon: 'subagent', description: 'Conductor · Ask existing chats for plans. Optionally add a repository name.', freeArgument: true },
    // `/review` has the default reviewer review this conversation's changes; `/review claude` names one; `/review <focus>`
    // (or `/review codex <focus>`) adds what to look at to the brief; `/review tray` opens the tray.
    { key: 'lazybox:review', name: 'review', group: 'lazybox', icon: 'review', argumentHint: reviewHint(ctx), description: ctx.reviewers?.length ? `${ctx.reviewers[0].label} reviews this conversation’s changes · ${ctx.reviewAccess || 'Uses the author’s review permissions'}` : 'Open the review tray of this workspace', freeArgument: true,
      choices: [...(ctx.reviewers || []).map((reviewer, index) => ({ value: reviewer.key, label: `Review with ${reviewer.label}`, detail: reviewer.blocked ? `Cannot review now: it ${reviewer.blocked}` : index === 0 ? 'Default reviewer · findings land in the Review tray' : 'Findings land in the Review tray', keywords: reviewer.label.toLowerCase() })),
        { value: 'tray', label: 'Open the review tray', detail: 'Comments and findings of this workspace', keywords: 'comments findings diff' }],
      disabled: unless(!ctx.workspace && 'Only in a workspace'), keywords: 'diff changes comments codex claude second opinion findings' },
    { key: 'lazybox:artifact', name: 'artifact', group: 'lazybox', icon: 'artifact', description: `Track ${agentName}'s last message as an artifact`, disabled: unless(!ctx.workspace && 'Only in a workspace', !ctx.agentMessage && `${agentName} has not said anything yet`), keywords: 'document report save' },
    { key: 'lazybox:mission', name: 'mission', group: 'lazybox', icon: 'target', description: 'Open Factory (Experimental)', aliases: ['missions', 'factory'], keywords: 'tasks goals plan' },
    { key: 'lazybox:run', name: 'run', group: 'lazybox', icon: 'play', description: `Open the last command block ${agentName} wrote in the terminal, ready to run`, disabled: unless(!ctx.coding && 'Assistants have no commands to run', !ctx.shellBlock && 'No command block to run yet'), keywords: 'shell bash script execute' },
    { key: 'lazybox:stop', name: 'stop', group: 'lazybox', icon: 'stop', description: `Interrupt ${agentName}`, aliases: ['interrupt'], disabled: unless(notLive, !ctx.busy && `${agentName} is not working`), keywords: 'cancel abort halt' },
    { key: 'lazybox:detail', name: 'detail', group: 'lazybox', icon: 'activity', argumentHint: 'quiet|verbose', description: 'How much tool activity this conversation shows', choices: DETAIL_CHOICES.map(choice => ({ ...choice, current: choice.value === ctx.detail })), keywords: 'activity tools noise' },
    { key: 'lazybox:rename', name: 'rename', group: 'lazybox', icon: 'pencil', argumentHint: '<title>', needsArgument: true, description: 'Rename this conversation', aliases: ['title'], disabled: unless(!ctx.live && !ctx.resumable && 'The conversation is still connecting') },
    { key: 'lazybox:help', name: 'help', group: 'lazybox', icon: 'keyboard', description: 'Keyboard shortcuts', aliases: ['shortcuts', 'keys'] },
  ];
}
/**
 * Lazybox's commands across every kind of conversation, each name once: the
 * ones only a running Codex conversation has (`/skills`, `/apps`,
 * `/plugins`), the agent browser's, the cost dashboard's. Settings lists
 * names from this, whichever conversation is in front.
 */
export function everyLazyboxCommand(): SlashCommand[] {
  const base: SlashContext = { provider: 'claude', live: true, busy: false, coding: true, workspace: true, permission: '', planWorkflow: false, livePermission: false,
    model: '', liveModel: false, resumable: false, models: [], agentMessage: false, shellBlock: false, compact: true, detail: '', subscriptions: 1, browser: 'can_give', costDashboard: true };
  const seen = new Set<string>();
  return [base, { ...base, provider: 'codex' }].flatMap(ctx => lazyboxCommands(ctx)).filter(command => !command.unsupported && !seen.has(command.key) && !!seen.add(command.key))
    .map(command => ({ ...command, disabled: undefined }));
}
function reviewHint(ctx: SlashContext): string {
  const names = [...new Set((ctx.reviewers || []).filter(r => !r.key.startsWith('profile:')).map(r => r.key))];
  return names.length ? `[${[...names, 'tray'].join('|')}] [focus…]` : '';
}
/**
 * What `/review <args>` asks for: the tray, or a review by the reviewer its
 * first word names (else the default) with the rest as its focus — so
 * `/review the retry loop` is the default reviewer, focused on the retry loop.
 */
export function reviewRequest<T extends { key: string; label: string }>(reviewers: readonly T[], args: string): { tray: true } | { tray?: false; reviewer: T | undefined; focus: string } {
  const text = args.trim(), [first = '', ...rest] = text.split(/\s+/);
  if (!text) return { reviewer: reviewers[0], focus: '' };
  if (!rest.length && (first.toLowerCase() === 'tray' || first.toLowerCase() === 'comments')) return { tray: true };
  const word = first.toLowerCase();
  const named = reviewers.find(r => r.key.toLowerCase() === word || r.label.toLowerCase() === word || `profile:${word}` === r.key.toLowerCase())
    // One word that starts a reviewer's name (`/review cla`): that reviewer.
    || (!rest.length ? reviewers.find(r => !r.key.startsWith('profile:') && r.label.toLowerCase().startsWith(word)) : undefined);
  return named ? { reviewer: named, focus: rest.join(' ') } : { reviewer: reviewers[0], focus: text };
}
/** The choice standing for "the provider's default model", when the conversation names none. */
export const DEFAULT_MODEL = 'default';
const DEFAULT_MODEL_CHOICE: SlashChoice = { value: DEFAULT_MODEL, label: 'Default', detail: 'The agent\'s own default model · its name shows once the agent reports it', current: true, keywords: 'default' };

/**
 * The choices of `/model`: each model by its name, its id and description
 * after, the current one marked. A current model the list lacks (a custom
 * id) is listed first, so the list always says what runs now — but choosing
 * the current model changes nothing (useSlashCommands' switchModel).
 */
export function modelChoices(models: readonly ProviderModel[], current: string): SlashChoice[] {
  const choiceFor = (model: ProviderModel, current: boolean): SlashChoice => {
    const label = modelName(model.value, [model]);
    return {
      value: model.value, label, current, keywords: model.value,
      detail: [model.value !== label ? model.value : '', model.description].filter(Boolean).join(' · '),
    };
  };
  // No model named yet: the conversation runs on the provider's own default
  // (no id was asked for, and the agent has not said which). That is the
  // current choice, so the list never reads as "none of these": the agent's
  // own Default entry where it lists one (Claude Code's `default`), else one.
  if (!current.trim()) {
    const listed = models.findIndex(model => model.value.toLowerCase() === DEFAULT_MODEL);
    const choices = models.map((model, i) => choiceFor(model, i === listed));
    return listed < 0 ? [DEFAULT_MODEL_CHOICE, ...choices] : choices;
  }
  // Every entry that is the current model is marked (an id and its alias), so
  // none of them is offered first as a switch (rankChoices skips the current).
  let same = models.map(model => sameModel(model, current));
  const c = current.trim().toLowerCase();
  // The current model is an alias ("sonnet", after a switch by alias): the first,
  // newest model of that name, as resolveModel takes a prefix.
  if (!same.some(Boolean) && isModelAlias(c)) {
    const first = models.findIndex(model => model.displayName.toLowerCase().startsWith(`${c} `));
    same = models.map((_, i) => i === first);
  }
  const marked = same.some(Boolean);
  const choices: SlashChoice[] = models.map((model, i) => choiceFor(model, same[i]));
  if (current && !marked) {
    const label = modelName(current);
    choices.unshift({ value: current, label, detail: label === current ? 'Current model' : `${current} · Current model`, current: true, keywords: current });
  }
  return choices;
}
/**
 * What the card asks before a model switch that restarts the agent, in one
 * sentence: why it restarts (Claude: an older Lazybox started its worker;
 * another agent cannot switch live at all), when, and that the conversation
 * continues.
 */
export function modelRestartText(provider: string, agentName: string, label: string, busy: boolean, queued: boolean): string {
  const when = busy ? ' when this turn ends' : '';
  if (queued) return `Switching to ${label} when this turn ends: ${agentName} restarts and your conversation continues.`;
  return provider === 'claude'
    ? `Switch to ${label}? An older Lazybox started this conversation's agent, so switching restarts it${when} and your conversation continues.`
    : `Switch to ${label}? ${agentName} cannot change models mid-conversation, so switching restarts it${when} and your conversation continues.`;
}

/**
 * The agent's own commands, as listed by its catalog: Lazybox's command of
 * the same name stands in for a built-in one (Lazybox's `/model` switches
 * live; the agent's would wait for a terminal), unless Lazybox's does nothing
 * for this agent (`unsupported`: an ACP agent's own `/compact`), and
 * terminal-only ones are left out.
 *
 * A command the person or their team wrote (a skill, a custom command) is
 * never hidden by a Lazybox name: both are listed, and slashCommandList
 * decides which one the name runs. That needs an agent that says which of
 * its commands are built in (Claude); for any other, Lazybox's stands in as
 * before.
 */
export function providerCommands(catalog: CommandCatalog, lazybox: readonly SlashCommand[], disabled?: string): SlashCommand[] {
  const taken = new Set(lazybox.filter(command => !command.unsupported).flatMap(names));
  const terminal = new Set(catalog.terminal.map(name => name.toLowerCase()));
  const tellsBuiltIns = catalog.commands.some(command => command.builtin);
  const seen = new Set<string>();
  return catalog.commands.flatMap(command => {
    const lower = command.name.toLowerCase();
    const own = tellsBuiltIns && !command.builtin;
    if ((taken.has(lower) && !own) || terminal.has(lower) || seen.has(lower)) return [];
    seen.add(lower);
    return [{ key: `provider:${command.name}`, name: command.name, group: 'provider' as const, icon: command.builtin ? 'sparkle' : 'notes', description: command.description || (command.builtin ? 'Built-in command' : 'Custom command'), argumentHint: command.argumentHint || undefined, aliases: command.aliases?.filter(alias => !taken.has(alias.toLowerCase())), disabled }];
  });
}

/**
 * What ⌘K does with one of Lazybox's commands: `/review` from the palette is
 * its title, "Open the review tray" (it starts no review); one that takes a
 * choice or an argument borrows the message box to ask for it; any other runs.
 */
export function paletteCommand(command: Pick<SlashCommand, 'name' | 'choices' | 'needsArgument'>): { borrow: string } | { args: string } {
  if (command.name === 'review') return { args: 'tray' };
  if (command.choices?.length || command.needsArgument) return { borrow: `/${command.name} ` };
  return { args: '' };
}
/**
 * The message box once a command has run: typed there (or chosen from its
 * menu), the `/command` gives way to the draft it set aside (empty without
 * one); from the palette, the box is the person's draft and stays as it is,
 * unless the palette had borrowed it for a command's choices. Undefined:
 * leave it.
 */
export function boxAfterCommand(from: 'box' | 'palette', setAside: string | null): string | undefined {
  if (from === 'palette' && setAside === null) return undefined;
  return setAside ?? '';
}

/**
 * Every command the menu lists: Lazybox's, the agent's, the snippets. A
 * Lazybox command that does nothing for this agent gives way to the agent's
 * own command of the same name.
 *
 * Where several commands answer to one name, one of them runs it: the group
 * the person chose for that name (`choices`), else Lazybox's, the agent's,
 * a snippet, in that order. The others keep their place in the menu, marked,
 * and yield the name (`yields`).
 */
export function slashCommandList(lazybox: readonly SlashCommand[], provider: readonly SlashCommand[], snippets: readonly SlashCommand[], choices: NameChoices = {}): SlashCommand[] {
  const own = new Set(provider.flatMap(names));
  const list = [...lazybox.filter(command => !command.unsupported || !own.has(command.name.toLowerCase())), ...provider, ...snippets];
  const claims = nameClaims(list);
  const yields = new Map<string, string[]>();
  for (const [name, claimants] of claims) {
    if (claimants.length < 2) continue;
    const winner = claimants.find(command => command.group === choices[name]) || claimants[0];
    for (const command of claimants) if (command !== winner) yields.set(command.key, [...(yields.get(command.key) || []), name]);
  }
  return list.map(command => yields.has(command.key) ? { ...command, yields: yields.get(command.key), badge: command.badge || (yields.get(command.key)!.includes(command.name.toLowerCase()) ? `/${typedName({ ...command, yields: yields.get(command.key) })}` : undefined) } : command);
}
/** The commands answering to each name (lowercased), in the default order: Lazybox's, the agent's, a snippet. One per group. */
export function nameClaims(commands: readonly SlashCommand[]): Map<string, SlashCommand[]> {
  const claims = new Map<string, SlashCommand[]>();
  for (const group of SLASH_GROUPS) for (const command of commands) {
    if (command.group !== group) continue;
    for (const name of names(command)) {
      const claimants = claims.get(name) || [];
      if (!claimants.some(other => other.group === group)) claims.set(name, [...claimants, command]);
    }
  }
  return claims;
}

/** Snippets by name; those the last one sent chains to (`next:`) come first, marked Next. */
export function snippetCommands(snippets: readonly { key: string; description: string; category: string; body: string }[], next: readonly string[] = []): SlashCommand[] {
  const rows = snippets.filter(snippet => COMMAND_NAME.test(snippet.key) || /^[\w:.-]+$/.test(snippet.key)).map(snippet => ({
    key: `snippet:${snippet.key}`, name: snippet.key, group: 'snippet' as const, icon: 'snippets', description: snippet.description || snippet.category || 'Snippet', body: snippet.body, badge: next.includes(snippet.key) ? 'Next' : undefined, keywords: snippet.category,
  }));
  return [...rows.filter(row => row.badge), ...rows.filter(row => !row.badge)];
}

// ---- The conversation's record ------------------------------------------

/** 156000 → "156k", 1200000 → "1.2M". */
export function shortTokens(n: number): string {
  if (!Number.isFinite(n) || n < 0) return '?';
  if (n < 1000) return String(Math.round(n));
  if (n < 1_000_000) return `${Math.round(n / 1000)}k`;
  return `${(n / 1_000_000).toFixed(1).replace(/\.0$/, '')}M`;
}
/**
 * The one line a command leaves in the conversation, from the event the
 * Runner or the agent recorded: "Switched model to Opus 5.5",
 * "Compacted context: 156k → 61k tokens". Empty for anything else.
 */
export function commandLine(type: string, text: string, status: string, data: Record<string, unknown>): string {
  if (type === 'provider_catalog') return text;
  if (type === 'model_changed' && text) return `Switched model to ${modelName(text)}${status === 'restart' ? ' · the agent restarted' : status === 'next_turn' ? ' · from the next turn' : ''}`;
  if (type === 'permission_changed' && text) return `Permissions: ${PERMISSION_LABELS[text as PermissionMode] || text}${status === 'restart' ? ' · the agent restarted' : ''}`;
  if (type === 'compacted') {
    const before = Number(data.preTokens), after = Number(data.postTokens);
    const how = data.trigger === 'auto' ? 'Context compacted automatically' : 'Compacted context';
    if (Number.isFinite(before) && before > 0 && Number.isFinite(after) && after > 0) return `${how}: ${shortTokens(before)} → ${shortTokens(after)} tokens`;
    if (Number.isFinite(before) && before > 0) return `${how} from ${shortTokens(before)} tokens`;
    return how;
  }
  return '';
}
