import type { Extension } from '@lazybox/protocol';
import { actionDefinitions } from './actions';
import { agentTitle } from './providers';

/**
 * What each grant lets an extension do, as the approval sheet says it
 * (EXTENSIONS.md, "Grants"). `tone` is how much it matters: reading is
 * quiet, acting is marked, sending as the person is the strongest.
 */
export type GrantTone = 'read' | 'act' | 'send';
export type GrantText = { grant: string; icon: string; title: string; detail: string; tone: GrantTone };

const fixed: Record<string, Omit<GrantText, 'grant'>> = {
  'recap:conversation': { icon: 'waveform', title: 'Summarize this chat on request', detail: 'Send conversation excerpts and related artifact text to a read-only assistant on the conversation’s account. Uses your subscription and keeps the assistant context in Runner history. If you choose an OpenAI voice, the spoken recap also goes to OpenAI.', tone: 'act' },
  'workspace:instructions': { icon: 'pencil', title: 'Link shared workspace instructions', detail: 'Use the file you configure as AGENTS.md in existing and new workspaces on this Runner. Existing workspace instructions are kept.', tone: 'act' },
  'fill:login': { icon: 'lock', title: 'Fill a login during browser takeover', detail: 'When you choose a 1Password item, fill the focused field on its saved HTTPS site using the Runner’s 1Password CLI.', tone: 'act' },
  'edit:messages': { icon: 'pencil', title: 'Enable editing delivered messages', detail: 'When you edit a Claude or Codex message, stop its current execution and continue the same conversation from your revised prompt, using the current workspace files.', tone: 'act' },
  'manage:reminders': { icon: 'bell', title: 'Manage follow-up reminders', detail: 'Schedule, view and cancel this extension’s reminders on this device', tone: 'act' },
  'answer:preferences': { icon: 'ask', title: 'Learn and reuse your confirmed profile and coding preferences', detail: 'On request, review recent chats with your account to suggest preferences and entries for About you, and share what you confirm with coding agents. While “Answer routine questions for me” is on, consult your account for matching coding choices and reuse answers you marked, logging each answer on the Know Me page.', tone: 'act' },
  'review:archives': { icon: 'notes', title: 'Review closed work for lessons', detail: 'Send recent conversation text and repository AGENTS.md files to an agent on your account to propose documentation changes: a read-only assistant when you archive, or, when you choose to review work you close, a conversation in its workspace that asks before writing. Uses your subscription.', tone: 'act' },
  'scan:disk': { icon: 'activity', title: 'Scan this Runner for reclaimable space', detail: 'See cache paths and sizes in daily scans. Disk Cleanup asks you to confirm deletion or separately enable Autopilot for approved caches.', tone: 'act' },
  'read:workspaces': { icon: 'collections', title: 'See your workspaces', detail: 'Their names and repositories', tone: 'read' },
  'read:sessions': { icon: 'history', title: 'See your conversations', detail: 'Titles, workspace, provider, model and status — not their messages', tone: 'read' },
  'read:subagent-names': { icon: 'agent', title: 'See subagent task names', detail: 'Task names can include excerpts from the instructions sent to subagents', tone: 'read' },
  'read:subagent-messages': { icon: 'agent', title: 'Read subagent assignments and reports', detail: 'Captured excerpts of instructions, progress updates and replies for the conversation shown in the panel', tone: 'read' },
  'read:operations': { icon: 'terminal', title: 'See agent operations', detail: 'Which agent requested a shell operation, its category, timing, result and Devbox health counts. Excludes command arguments and raw output.', tone: 'read' },
  'read:git': { icon: 'branch', title: 'See Git status', detail: 'Workspace repository names, branches, commit IDs, upstream and change counts', tone: 'read' },
  'read:subagent-files': { icon: 'agent', title: 'See which files agents touch', detail: 'Paths of the files the conversation’s agents read or change, inside its workspace — never their contents', tone: 'read' },
  'read:subagents': { icon: 'agent', title: 'See subagent activity', detail: 'Parent and child relationships, status, timing and token counts for the conversation shown in the panel, and how many background commands it has', tone: 'read' },
  'read:attention': { icon: 'inbox', title: 'See what needs you', detail: 'The Inbox: which conversations wait for you, with the question or the agent’s last line', tone: 'read' },
  'read:runtime': { icon: 'play', title: 'See workspace runtime status', detail: 'Services, ports and setup status without scripts or logs', tone: 'read' },
  'read:releases': { icon: 'bell', title: 'See deployment activity', detail: 'Failed deployments and approvals you can give for workspace repositories', tone: 'read' },
  'read:pulls': { icon: 'pullRequest', title: 'See tracked pull requests', detail: 'Titles, check status and tracked activity', tone: 'read' },
  'read:artifacts': { icon: 'artifact', title: 'See workspace artifact titles', detail: 'Artifact names and kinds without document contents', tone: 'read' },
  'read:mailbox': { icon: 'inbox', title: 'See your GitHub notifications', detail: 'Unread issue and pull request activity for this Runner’s connected account', tone: 'read' },
  'show:github': { icon: 'external', title: 'Open GitHub links', detail: 'Open an issue, pull request or Actions run in the browser', tone: 'act' },
  'show:runtime': { icon: 'play', title: 'Open workspace runtime panels', detail: 'Focus a preview, command log or setup row', tone: 'act' },
  'draft:artifact': { icon: 'artifact', title: 'Suggest a new workspace artifact', detail: 'Open a review dialog for you to save', tone: 'act' },
  'read:commands': { icon: 'output', title: 'See a conversation’s commands', detail: 'Run titles (may include shell text) and results for the conversation and shared workspace, excluding output', tone: 'read' },
  'read:mission-board': { icon: 'target', title: 'Read mission boards', detail: 'Messages posted to a planned mission', tone: 'read' },
  'read:missions': { icon: 'target', title: 'See your missions', detail: 'Missions, their tasks and status', tone: 'read' },
  'read:usage': { icon: 'chart', title: 'See token use and cost', detail: 'Tokens and dollars by workspace, conversation and model, hour by hour', tone: 'read' },
  'show:conversations': { icon: 'eye', title: 'Show a conversation', detail: 'Bring a conversation or a workspace forward in the window', tone: 'act' },
  'send:messages': { icon: 'send', title: 'Send messages as you', detail: 'Write to any of your conversations; the agent acts on them as if you had', tone: 'send' },
  // Account policy grants (EXTENSIONS.md, "Account policy"): the Runner acts on them, no panel does.
  'switch:claude': { icon: 'card', title: 'Move Claude conversations to another of your Claude accounts', detail: 'When one reaches its subscription’s limit, it continues on another account you signed in', tone: 'act' },
  'switch:codex': { icon: 'card', title: 'Move Codex conversations to another of your Codex accounts', detail: 'When one reaches its subscription’s limit, it continues on another account you signed in', tone: 'act' },
};

/** Anthropic's terms for Claude Code and the Agent SDK (CLAUDE_COMPLIANCE.md). */
export const CLAUDE_TERMS_URL = 'https://code.claude.com/docs/en/legal-and-compliance';

/** The providers an extension's account policy would switch, from what it asks for. */
export const switchedProviders = (ext: Pick<Extension, 'grants'>) => ext.grants.filter(g => g.startsWith('switch:')).map(g => g.slice('switch:'.length));

/** The warning shown wherever an account policy covers Claude, in one sentence. */
export const CLAUDE_SWITCHING_WARNING = 'Anthropic’s terms may not allow moving between Claude subscriptions to keep working past a usage limit. Read them before allowing this for Claude.';

/** One grant in plain words. */
export function describeGrant(grant: string): GrantText {
  if (fixed[grant]) return { grant, ...fixed[grant] };
  if (grant.startsWith('continue:')) {
    const agent = agentTitle(grant.slice('continue:'.length), [], grant.slice('continue:'.length));
    return { grant, icon: 'history', title: `Continue conversations in ${agent}`, detail: `When no account of a conversation's agent can take work, a new ${agent} conversation in the same workspace takes it over`, tone: 'act' };
  }
  if (grant.startsWith('models:')) {
    return { grant, icon: 'sliders', title: 'Update the model list and prices', detail: `Lazybox downloads ${grant.slice('models:'.length)} every six hours. It names and prices models; it never chooses one, and your own prices win`, tone: 'act' };
  }
  if (grant.startsWith('do:')) {
    const id = grant.slice(3), action = actionDefinitions.find(a => a.id === id);
    return { grant, icon: action?.icon || 'play', title: `Run “${action?.title || id}”`, detail: 'An action that only shows, focuses or arranges the window', tone: 'act' };
  }
  return { grant, icon: 'alert', title: grant, detail: 'Not a grant this Lazybox knows', tone: 'send' };
}

/** A network origin in plain words. */
export function describeHost(host: string): { host: string; title: string; detail: string } {
  const url = (() => { try { return new URL(host.replace('*.', 'wildcard.')); } catch { return undefined; } })();
  const local = url && (url.hostname === 'localhost' || url.hostname === '127.0.0.1');
  if (host.includes('*.')) return { host, title: host.replace(/^https:\/\/\*\./, ''), detail: 'Any subdomain of it, over https' };
  return { host, title: url ? url.host : host, detail: local ? 'A service on this computer' : 'Over https' };
}

/** What no extension can ever do, whatever it asks for. */
export const extensionNever = [
  'Read your files, terminals or a conversation’s messages',
  'Run commands, start or stop agents, or approve anything',
  'Change a setting or see your credentials',
  'Reach any site you did not allow, or leave its panel',
];

/** What an update asks for beyond what was approved. */
export function widening(ext: Pick<Extension, 'grants' | 'hosts' | 'approvedGrants' | 'approvedHosts'>) {
  return { grants: ext.grants.filter(g => !ext.approvedGrants.includes(g)), hosts: ext.hosts.filter(h => !ext.approvedHosts.includes(h)) };
}

/**
 * What a panel's own request to review its access does (lazybox.access.review).
 * The person decides when Lazybox's dialogs open, never the frame: the sheet
 * opens only while the extension asks for something not yet allowed, and once
 * per ask. `declined` is the ask the person last closed the sheet on.
 */
export function reviewRequest(ext: Pick<Extension, 'grants' | 'hosts' | 'approvedGrants' | 'approvedHosts'>, declined: string): { ask: string; opens: boolean } {
  const { grants, hosts } = widening(ext);
  const ask = [...grants, ...hosts].join(' ');
  return { ask, opens: ask !== '' && ask !== declined };
}

export const extensionStateLabel: Record<string, string> = { new: 'Needs your approval', enabled: 'On', disabled: 'Off', review: 'Asks for more', broken: 'Does not load' };

/** A Runner workflow needs both a running extension and its approved grant. */
export function extensionHasGrant(extension: Pick<Extension, 'state' | 'grants' | 'approvedGrants'>, grant: string): boolean {
  return (extension.state === 'enabled' || extension.state === 'review') && extension.grants.includes(grant) && extension.approvedGrants.includes(grant);
}
