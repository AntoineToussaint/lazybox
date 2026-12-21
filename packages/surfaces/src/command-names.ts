import type { ViewStateStore } from '@lazybox/platform';
import { PREFERENCE_EVENT, readPreference, writePreference } from './view-state';
import { COMMAND_NAME, GROUP_QUALIFIER, SLASH_GROUPS, nameClaims, type CommandCatalog, type NameChoices, type SlashCommand, type SlashGroup } from './slash-commands';
import { agentTitle } from './providers';
import { writeConfig } from './config-writer';

/**
 * Whose command a slash name runs (COMMANDS.md). A name can be claimed by
 * Lazybox's own command, by a command or skill of the agent's (the person's
 * or their team's), and by a snippet. Lazybox's runs by default; the person
 * can give a name to another claimant in Settings → Shortcuts. This module is
 * the saved choice, the agent commands seen so far (Settings lists them
 * without a running conversation) and the rows Settings shows.
 *
 * The choices are also the `commands:` section of keys.yaml (POWER.md,
 * "Config files"): a choice made here is written there, and the file, saved
 * in an editor, is applied here (applyNameChoices).
 */
const choicesKey = 'command-names:v1';
const seenKey = 'seen-commands:v1';
/** Names a saved choice may hold, and commands remembered per agent. */
const MAX_CHOICES = 400, MAX_SEEN = 200;

/** The saved choices: only well-formed names and known groups, so a damaged preference reads as none. */
export function readNameChoices(store?: ViewStateStore): NameChoices {
  try {
    const raw = JSON.parse(readPreference(store, choicesKey) || '{}');
    if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return {};
    return Object.fromEntries(Object.entries(raw as Record<string, unknown>)
      .filter(([name, group]) => COMMAND_NAME.test(name) && name === name.toLowerCase() && SLASH_GROUPS.includes(group as SlashGroup))
      .slice(0, MAX_CHOICES)) as NameChoices;
  } catch { return {}; }
}
/** Gives a name to a group's command, or back to the default (`undefined`). Every window hears it. */
export function saveNameChoice(store: ViewStateStore | undefined, name: string, group: SlashGroup | undefined): NameChoices {
  const next: Record<string, SlashGroup> = { ...readNameChoices(store) };
  const lower = name.toLowerCase();
  if (group) next[lower] = group; else delete next[lower];
  writePreference(store, choicesKey, JSON.stringify(next));
  void writeConfig({ file: 'keys' }, { quiet: true });
  return next;
}
/** What keys.yaml declares, applied without writing it back. True when anything changed. */
export function applyNameChoices(store: ViewStateStore | undefined, next: NameChoices): boolean {
  const sorted = (choices: NameChoices) => JSON.stringify(Object.keys(choices).sort().map(name => [name, choices[name]]));
  if (sorted(readNameChoices(store)) === sorted(next)) return false;
  writePreference(store, choicesKey, JSON.stringify(next));
  return true;
}
/** Runs `changed` when the choices change, in this window or another. Returns the unsubscribe. */
export function onNameChoices(changed: () => void): () => void {
  const listen = (event: Event) => { if ((event as CustomEvent<{ name?: string }>).detail?.name === choicesKey) changed(); };
  window.addEventListener(PREFERENCE_EVENT, listen);
  return () => window.removeEventListener(PREFERENCE_EVENT, listen);
}

const builtInsKey = 'agent-builtins:v1';
/** Per agent, the names of its own built-in commands, from its last catalog: a skill of such a name cannot take it (COMMANDS.md). */
export function readAgentBuiltIns(store?: ViewStateStore): Record<string, string[]> {
  try {
    const raw = JSON.parse(readPreference(store, builtInsKey) || '{}');
    if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return {};
    return Object.fromEntries(Object.entries(raw as Record<string, unknown>).filter(([, list]) => Array.isArray(list))
      .map(([provider, list]) => [provider, (list as unknown[]).filter((name): name is string => typeof name === 'string' && COMMAND_NAME.test(name)).slice(0, 400)]));
  } catch { return {}; }
}
/** The built-in names of a catalog, lowercased and sorted. */
export const builtInsFrom = (catalog: CommandCatalog) => catalog.commands.filter(command => command.builtin).map(command => command.name.toLowerCase()).sort();

/** A command or skill of the person's or their team's that an agent reported. */
export type SeenCommand = { name: string; description: string };
/** Per agent ("claude", "acp:gemini"): the commands its last catalog held that are not built in. */
export function readSeenCommands(store?: ViewStateStore): Record<string, SeenCommand[]> {
  try {
    const raw = JSON.parse(readPreference(store, seenKey) || '{}');
    if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return {};
    return Object.fromEntries(Object.entries(raw as Record<string, unknown>).filter(([, list]) => Array.isArray(list)).map(([provider, list]) => [provider,
      (list as unknown[]).flatMap((entry): SeenCommand[] => {
        const c = entry as Record<string, unknown>;
        return typeof c?.name === 'string' && COMMAND_NAME.test(c.name) ? [{ name: c.name, description: typeof c.description === 'string' ? c.description.slice(0, 300) : '' }] : [];
      }).slice(0, MAX_SEEN)]));
  } catch { return {}; }
}
/** The commands of a catalog worth remembering: the agent's own that are not built in. None for an agent that does not tell them apart. */
export function seenFrom(catalog: CommandCatalog): SeenCommand[] {
  if (!catalog.commands.some(command => command.builtin)) return [];
  return catalog.commands.filter(command => !command.builtin).slice(0, MAX_SEEN).map(command => ({ name: command.name, description: command.description }));
}
/** Remembers an agent's own commands; nothing is written when they are the ones already known. */
export function rememberCommands(store: ViewStateStore | undefined, provider: string, catalog: CommandCatalog): void {
  const builtIns = builtInsFrom(catalog);
  if (!provider || !builtIns.length) return;
  const known = readAgentBuiltIns(store);
  if (JSON.stringify(known[provider]) !== JSON.stringify(builtIns)) writePreference(store, builtInsKey, JSON.stringify({ ...known, [provider]: builtIns }));
  const seen = seenFrom(catalog);
  const all = readSeenCommands(store);
  if (JSON.stringify(all[provider] || []) === JSON.stringify(seen)) return;
  writePreference(store, seenKey, JSON.stringify({ ...all, [provider]: seen }));
}

/** A skill the person keeps or chose in Settings → Skills. */
export type KnownSkill = { name: string; description: string };
/**
 * The skills that are agent commands for Settings, added to what agents
 * listed: a skill reaches Claude as a slash command, so one just chosen
 * contests a name before any conversation has listed it. A skill whose name
 * the agent's own built-in has is left out: it is in keptNames.
 */
export function withSkills(agents: Readonly<Record<string, readonly SeenCommand[]>>, skills: readonly KnownSkill[], builtIns: Readonly<Record<string, readonly string[]>>): Record<string, SeenCommand[]> {
  const claude = [...(agents.claude || [])];
  const kept = new Set(builtIns.claude || []);
  for (const skill of skills) {
    const lower = skill.name.toLowerCase();
    if (!COMMAND_NAME.test(skill.name) || kept.has(lower) || claude.some(command => command.name.toLowerCase() === lower)) continue;
    claude.push({ name: skill.name, description: skill.description });
  }
  return { ...Object.fromEntries(Object.entries(agents).map(([agent, commands]) => [agent, [...commands]])), ...(claude.length ? { claude } : {}) };
}
/** A skill that cannot take its name, because the agent runs its own built-in command of that name. */
export type KeptName = { name: string; description: string; /** Lazybox has a command of the name too: typed in Lazybox, it is Lazybox's. */ lazybox: boolean };
/**
 * The skills whose name Claude keeps for a built-in command. Lazybox cannot
 * give such a name to the skill: `/name` sent to the agent runs the built-in.
 * Known once a Claude conversation has listed its commands.
 */
export function keptNames(skills: readonly KnownSkill[], builtIns: Readonly<Record<string, readonly string[]>>, lazybox: readonly SlashCommand[]): KeptName[] {
  const kept = new Set(builtIns.claude || []);
  const ours = new Set(lazybox.flatMap(command => [command.name, ...(command.aliases || [])]).map(name => name.toLowerCase()));
  const seen = new Set<string>();
  return skills.flatMap(skill => {
    const lower = skill.name.toLowerCase();
    if (!kept.has(lower) || seen.has(lower)) return [];
    seen.add(lower);
    return [{ name: lower, description: skill.description, lazybox: ours.has(lower) }];
  }).sort((a, b) => a.name.localeCompare(b.name));
}
/** What Settings says about a kept name, in one sentence each. */
export function keptSaid(kept: KeptName): string {
  return `Claude runs its own /${kept.name}, so your ${kept.name} skill cannot take the name${kept.lazybox ? `; typed here, /${kept.name} is Lazybox’s command` : ''}. Claude still uses the skill when the work calls for it: ask for it in words, such as “use the ${kept.name} skill”.`;
}

/** One claimant of a name, as Settings shows it. */
export type NameClaimant = { group: SlashGroup; /** "Lazybox", "Claude", "Snippet". */ owner: string; description: string };
export type NameRow = {
  name: string;
  claimants: NameClaimant[];
  /** The group whose command the name runs now. */
  runs: SlashGroup;
  /** The group it runs without a choice: the first claimant. */
  standard: SlashGroup;
  /** The person chose, and the choice differs from the default. */
  chosen: boolean;
};
const OWNER: Record<SlashGroup, string> = { lazybox: 'Lazybox', provider: 'Agent', snippet: 'Snippet' };
/**
 * Every slash name with who claims it, contested names first, then by name.
 * `agents` are the remembered commands per agent: an agent's command is one
 * claimant whichever agents have it, named after them ("Claude", "Claude and
 * Gemini CLI"). An alias is a name too (`/clean` is Lazybox's `/clear`).
 */
export function nameRows(lazybox: readonly SlashCommand[], agents: Readonly<Record<string, readonly SeenCommand[]>>, snippets: readonly SlashCommand[], choices: NameChoices): NameRow[] {
  const owners = new Map<string, string[]>();
  const provider: SlashCommand[] = [];
  for (const [agent, commands] of Object.entries(agents)) for (const command of commands) {
    const lower = command.name.toLowerCase();
    if (!owners.has(lower)) provider.push({ key: `provider:${command.name}`, name: command.name, group: 'provider', icon: 'notes', description: command.description });
    owners.set(lower, [...(owners.get(lower) || []), agentTitle(agent)]);
  }
  const rows: NameRow[] = [];
  for (const [name, commands] of nameClaims([...lazybox.filter(command => !command.unsupported), ...provider, ...snippets])) {
    const claimants = commands.map(command => ({
      group: command.group,
      owner: command.group === 'provider' ? listed(owners.get(name) || []) || OWNER.provider : OWNER[command.group],
      description: command.name.toLowerCase() === name ? command.description : `${command.description} (/${command.name})`,
    }));
    const standard = claimants[0].group;
    const runs = claimants.find(claimant => claimant.group === choices[name])?.group || standard;
    rows.push({ name, claimants, runs, standard, chosen: runs !== standard });
  }
  return rows.sort((a, b) => Number(b.claimants.length > 1) - Number(a.claimants.length > 1) || a.name.localeCompare(b.name));
}
const listed = (names: readonly string[]) => names.length < 2 ? names[0] || '' : `${names.slice(0, -1).join(', ')} and ${names.at(-1)}`;
/** The rows a search keeps: its words in the name, an owner or a description. */
export function filterNameRows(rows: readonly NameRow[], query: string): NameRow[] {
  const words = query.toLowerCase().replace(/^\//, '').split(/\s+/).filter(Boolean);
  if (!words.length) return [...rows];
  return rows.filter(row => words.every(word => row.name.includes(word) || row.claimants.some(claimant => `${claimant.owner} ${claimant.description}`.toLowerCase().includes(word))));
}

const possessive = (claimant: NameClaimant) => claimant.group === 'snippet' ? 'the snippet' : `${claimant.owner}’s command`;
/** What the page says after a choice: what the name runs now, and how the others are still typed. */
export function choiceSaid(row: NameRow, group: SlashGroup): string {
  const now = row.claimants.find(claimant => claimant.group === group)!;
  const others = row.claimants.filter(claimant => claimant.group !== group).map(claimant => `/${GROUP_QUALIFIER[claimant.group]}:${row.name}`);
  return `/${row.name} now runs ${possessive(now)}${group === row.standard ? ', the default' : ''}. Still there: ${others.join(' and ')}.`;
}

