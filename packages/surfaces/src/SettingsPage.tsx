import { DeveloperSettings } from './DeveloperSettings';
import { panelError } from './human-error';
import { WebSettings } from './WebSettings';
import { BrowserSettingsPanel } from './BrowserSettingsPanel';
import { RuntimeSettings } from './RuntimeSettings';
import { TerminalSettings } from './handoff';
import {KeyboardSettings} from './KeyboardSettings';
import { PowerSettings } from './PowerSettings';
import { SubscriptionPolicyCounts } from './SubscriptionPolicySettings';
import { ExtensionsSettings } from './ExtensionsSettings';
import { LearningSettings } from './LearningSettings';
import { useLessonInbox } from './LessonsInbox';
import { useExtensions } from './useExtensions';
import { extensionHasGrant } from './extension-grants';
import { NotificationSettings } from './NotificationSettings';
import { VoiceSettings } from './voice/VoiceSettings';
import { ChatSettings } from './ChatSettings';
import { AppearanceSettings } from './AppearanceSettings';
import { RunnersSettings } from './RunnersSettings';
import { DevicesSettings } from './DevicesSettings';
import { DraggableDialog, DialogHeader } from './DraggableDialog';
import { Fragment, useEffect, useRef, useState, type FormEvent, type KeyboardEvent, type ReactNode } from 'react';
import type { Profile, SubscriptionEnrollment, UsageWindow } from '@lazybox/protocol';
import type { AppHost, ViewStateStore, ZoomHost } from '@lazybox/platform';
import { Code, ConnectError } from '@lazybox/client-core';
import { useRunner } from './RunnerContext';
import { backWhen, comeback, resetTime, signInDefault, subscriptionName, untilText, type Comeback, type SignInMethod } from './subscription-model';
import { showToast } from './toasts';
import { SettingsHeader, settingsError, useNow } from './settings-parts';
import { ConfirmDialog } from './ConfirmDialog';
import { EmbeddedTerminal } from './TerminalPanel';
import type { TerminalStatus } from '@lazybox/protocol';
import { Icon } from './Icons';
import { ProviderGroups } from './SubscriptionGroups';
import { cardStatus, subscriptionCardGroups } from './subscription-groups';
import './settings.css';
import { GitHubSettings } from './GitHubSettings';
import { LinearSettings } from './LinearSettings';
import { repositoryCatalog } from './repository-catalog';
import { RepositoryBrowser } from './RepositoryBrowser';
import { RepositoryHomesSettings } from './home-checkouts';
import { AcpAgentsSettings } from './AcpAgentsSettings';
import { McpSettings } from './McpSettings';
import { SkillSettings } from './SkillSettings';
import { SharedCredentials } from './SharedCredentials';
import { ClaudeAuthSettings } from './ClaudeAuthSettings';
import { AgentSettings, PricingSettings, useRunnerSettings } from './RunnerSettings';
import { ProviderUpdates } from './ProviderUpdates';
import { AboutSettings } from './AboutSettings';
import { Resizer } from './Resizer';
import { runAction } from './actions';
import { SPLITS } from './resizable-model';
import { useCardHeight } from './useCardHeight';


function bareWindowName(window: UsageWindow) {
  if (window.name.startsWith('model:')) return `Weekly · ${window.name.slice(6)}`;
  if (window.name === 'seven_day_oauth_apps') return 'Weekly · OAuth apps';
  if (window.name === 'seven_day_opus') return 'Weekly · Opus';
  if (window.name === 'seven_day_sonnet') return 'Weekly · Sonnet';
  if (window.durationMinutes === 300n || window.name === 'five_hour') return '5-hour limit';
  if (window.durationMinutes === 10080n || window.name.startsWith('seven_day')) return 'Weekly limit';
  if (window.durationMinutes > 0n) return `${Number(window.durationMinutes) / 60}-hour limit`;
  return window.name.endsWith(':primary') ? 'Primary limit' : window.name.endsWith(':secondary') ? 'Secondary limit' : window.name.replaceAll('_', ' ');
}
function windowName(window: UsageWindow) {
 const bare=bareWindowName(window);
 const bucket=window.name.includes(':') ? window.name.split(':')[0] : '';
 return bucket && bucket!=='codex' && bucket!=='model' ? `${bucket.replaceAll('_',' ')} · ${bare}` : bare;
}
const terminal = (state = '') => ['added', 'failed', 'cancelled', 'expired'].includes(state);
/** A sign-in that could not be read for a reason other than the Runner briefly away (that is the header's Reconnecting). */
const SIGN_IN_UNREADABLE = 'Could not read the sign-in request. It may still be running; retry the connection before adding another account.';
/** Where a sign-in stands: one body-size line with its icon, not a second title. */
function EnrollmentStatus({ tone, icon, children }: { tone: 'waiting' | 'problem' | 'stopped'; icon: string; children: ReactNode }) {
  return <p className={`enrollment-status tone-${tone}`}><Icon name={icon} size={15}/><span>{children}</span></p>;
}
export type SettingsTab = 'developer' | 'appearance' | 'chat' | 'subscriptions' | 'integrations' | 'repositories' | 'agents' | 'mcp' | 'skills' | 'workspaces' | 'pricing' | 'notifications' | 'voice' | 'web' | 'browser' | 'devices' | 'keyboard' | 'runners' | 'power' | 'extensions' | 'learning' | 'about';
/** The sections, in the order and groups the sidebar shows them. */
export const settingsTabs: { id: SettingsTab; label: string; icon: string; group: string }[] = [
  { id: 'subscriptions', label: 'Subscriptions', icon: 'card', group: 'Accounts' },
  { id: 'pricing', label: 'Pricing', icon: 'tag', group: 'Accounts' },
  { id: 'integrations', label: 'Integrations', icon: 'branch', group: 'Accounts' },
  { id: 'repositories', label: 'Repositories', icon: 'repository', group: 'Work' },
  { id: 'agents', label: 'Agents & workspaces', icon: 'sliders', group: 'Work' },
  { id: 'mcp', label: 'MCP servers', icon: 'puzzle', group: 'Work' },
  { id: 'skills', label: 'Skills', icon: 'checklist', group: 'Work' },
  { id: 'workspaces', label: 'Workspaces', icon: 'folder', group: 'Work' },
  { id: 'learning', label: 'Learning', icon: 'notes', group: 'Work' },
  { id: 'appearance', label: 'Appearance', icon: 'palette', group: 'Preferences' },
  { id: 'chat', label: 'Chat', icon: 'chat', group: 'Preferences' },
  { id: 'notifications', label: 'Notifications', icon: 'bell', group: 'Preferences' },
  { id: 'voice', label: 'Voice', icon: 'mic', group: 'Preferences' },
  { id: 'web', label: 'Web & links', icon: 'globe', group: 'Preferences' },
  { id: 'browser', label: 'Browser', icon: 'browser', group: 'Preferences' },
  { id: 'keyboard', label: 'Shortcuts', icon: 'keyboard', group: 'Preferences' },
  { id: 'power', label: 'Actions & hooks', icon: 'play', group: 'Preferences' },
  { id: 'extensions', label: 'Extensions', icon: 'puzzle', group: 'Preferences' },
  { id: 'devices', label: 'Devices', icon: 'phone', group: 'System' },
  { id: 'runners', label: 'Runners', icon: 'collections', group: 'System' },
  { id: 'developer', label: 'Developer Mode', icon: 'sliders', group: 'System' },
  { id: 'about', label: 'About & updates', icon: 'sparkle', group: 'System' },
];

const settingsTopics: { id: SettingsTab; label: string; keywords: string; anchor?: string }[] = [
  { id: 'runners', label: 'Status and restart', keywords: 'runner restart service status connection', anchor: 'runner-heading' },
  { id: 'runners', label: 'Process hosting', keywords: 'runner processes hosting tmux session hosts', anchor: 'hosting-heading' },
  { id: 'chat', label: 'Activity detail', anchor: 'chat-activity-detail', keywords: 'quiet verbose output command commands ran logs tool tools activity less noisy fold hide reduce verbosity transcript' },
  { id: 'chat', label: 'Conversation tabs', anchor: 'chat-conversation-tabs', keywords: 'open close preview conversations chat tabs' },
  { id: 'appearance', label: 'Display and zoom', keywords: 'theme dark light font text size zoom scale colour color' },
  { id: 'extensions', label: 'Extensions', keywords: 'plugin plugins installed panels' },
  { id: 'learning', label: 'Lessons inbox', keywords: 'learning lessons compound engineering agents.md instructions review proposals accept reject pull request clone know me' },
  { id: 'mcp', label: 'MCP servers and connectors', keywords: 'mcp model context protocol server servers tool tools integration integrations connector connectors import claude codex stdio http' },
  { id: 'skills', label: 'Skills from a shared folder', keywords: 'skill skills agent skills shared team folder checkout repository source catalog devtools slash command procedure workflow inject claude codex' },
  { id: 'keyboard', label: 'Slash command names', anchor: 'command-names-title', keywords: 'slash command commands name names clash conflict contested skill skills snippet agent lazybox rebind choose override shortcut' },
  { id: 'agents', label: 'About you', anchor: 'about-you', keywords: 'profile me myself background experience expertise seniority junior senior strengths weaknesses learning growing communication style tone language personalize personalise' },
  { id: 'agents', label: 'Agent configuration', keywords: 'claude codex model effort permissions acp terminal updates update version upgrade' },
  { id: 'subscriptions', label: 'Subscription accounts', keywords: 'sign in login account claude codex usage limit rotation switch rename name label' },
  { id: 'integrations', label: 'GitHub and Linear', keywords: 'connect token mailbox inbox deployments issues' },
  { id: 'repositories', label: 'Repository home checkouts', keywords: 'git checkout clone home folder github' },
];

const usedText = (percent: number) => `${percent.toLocaleString(undefined, { maximumFractionDigits: 1 })}% used`;

/** The one line a subscription that cannot take work leads with. */
function comebackLine(back: Comeback, now: number, refreshing: boolean, wrongAccount = false): { text: string; tone: 'warn' | 'bad' | 'muted' } | undefined {
  switch (back.kind) {
    case 'available': return undefined;
    case 'back': { const when = backWhen(back.resetAt, now); return { text: `${when[0].toUpperCase()}${when.slice(1)}`, tone: 'warn' }; }
    case 'due': return { text: refreshing ? 'Should be available again — checking…' : 'Should be available again. Refresh to confirm.', tone: 'muted' };
    case 'unknown': return { text: 'Limit reached · reset time not reported. Refresh to check again.', tone: 'warn' };
    case 'sign-in': return { text: wrongAccount ? 'This sign-in is not confirmed as the address above. Sign in again with that address.' : 'Signed out by the provider.', tone: 'bad' };
    case 'billing': return { text: 'The provider reports a billing problem with this account.', tone: 'bad' };
  }
}

function SubscriptionCard({ profile, now, refreshing, error, onRefresh, onRename, signIn, footer }: { /** Signs in to this subscription again; absent where Lazybox cannot. */ signIn?: { label: string; disabled: boolean; title?: string; start(): void }; profile: Profile; now: number; refreshing: boolean; error?: string; onRefresh(): void; onRename(): void; footer: ReactNode }) {
  const usage = profile.availability, windows = usage?.windows || [], codex = profile.provider === 'codex';
  const name = profile.label || (codex ? 'Current Codex account' : 'Current Claude account');
  const back = comeback(profile, now), line = comebackLine(back, now, refreshing, usage?.reason === 'wrong_account');
  const state = cardStatus(profile, back);
  const tone = back.kind === 'available' ? (state === 'Available' ? 'ok' : 'muted') : back.kind === 'sign-in' || back.kind === 'billing' ? 'bad' : back.kind === 'due' ? 'muted' : 'warn';
  const passed = (w: UsageWindow) => w.resetAt > 0n && Number(w.resetAt) * 1000 <= now;
  // An available card names only its next reset: the one of its most-used window.
  const busiest = back.kind === 'available' ? windows.filter(w => Number.isFinite(w.usedPercent) && !passed(w) && w.resetAt > 0n).sort((a, b) => b.usedPercent - a.usedPercent)[0] : undefined;
  const observed = usage && usage.observedAtUnixMillis > 0n ? `Last reported ${new Date(Number(usage.observedAtUnixMillis)).toLocaleString()}` : 'Not reported yet';
  return <article className={`subscription-card tone-${tone}`} aria-label={`${name} subscription`}>
    <header>
      <span className={`provider-mark ${profile.provider}`} aria-hidden="true">{codex ? '›' : '✳'}</span>
      <div className="subscription-identity"><div className="subscription-name"><h3 title={name}>{name}</h3><button type="button" className="icon-button" onClick={onRename} aria-label="Rename subscription" title="Rename subscription"><Icon name="pencil" size={13}/></button></div>{usage?.email && <small className="subscription-email">{usage.email}</small>}<div className="subscription-meta"><span>{codex ? 'Codex' : 'Claude'}{usage?.plan ? ` · ${usage.plan[0].toUpperCase()}${usage.plan.slice(1)}` : ''}</span><span className={`account-state tone-${tone}`}>{state}</span></div></div>
    </header>
    {line && <p className={`subscription-back tone-${line.tone}`} role="status" title={back.kind === 'back' || back.kind === 'due' ? new Date(back.resetAt * 1000).toLocaleString() : undefined}>{line.text}</p>}
    {back.kind === 'sign-in' && signIn && <button type="button" className="primary subscription-sign-in" disabled={signIn.disabled} title={signIn.title} aria-label={`${signIn.label}: ${name}`} onClick={signIn.start}>{signIn.label}</button>}
    <div className="subscription-usage">{windows.length ? windows.map(window => {
      const label = windowName(window), stale = passed(window), known = Number.isFinite(window.usedPercent);
      return <div className={`usage-window${stale ? ' is-reset' : ''}${known && window.usedPercent >= 100 && !stale ? ' is-full' : ''}`} key={window.name} title={window.resetAt > 0n ? `${label}: ${stale ? 'reset' : 'resets'} ${new Date(Number(window.resetAt) * 1000).toLocaleString()}${stale ? '. Refresh for current usage.' : ''}` : 'Reset time not reported'}>
        <div><span>{label}</span><strong>{stale ? 'Reset' : known ? usedText(window.usedPercent) : 'Unavailable'}</strong></div>
        <progress max="100" value={stale || !known ? 0 : Math.max(0, Math.min(100, window.usedPercent))} aria-label={`${label} used`}/>
      </div>;
    }) : <div className="usage-unavailable"><span>Usage not reported yet</span><small>Refresh to read this account’s current usage.</small></div>}
    {busiest && <small className="subscription-next-reset">{windowName(busiest)} resets {resetTime(busiest.resetAt, now)} ({untilText(busiest.resetAt, now)})</small>}
    </div>
    {error && <p className="settings-error" role="alert">{error}</p>}
    <footer>{footer}<button type="button" className="quiet" disabled={refreshing} aria-label={refreshing ? "Refreshing…" : "Refresh usage"} title={observed} onClick={onRefresh}><Icon name="refresh" size={13}/>{refreshing ? "Refreshing…" : "Refresh"}</button></footer>
  </article>;
}
function RenameSubscriptionDialog({ profile, onClose }: { profile: Profile; onClose(): void }) {
  const { api, refresh } = useRunner();
  const dialog = useRef<HTMLDialogElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const pending = useRef(false);
  const [name, setName] = useState(profile.label);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const trimmed = name.trim();
  const tooLong = new TextEncoder().encode(trimmed).length > 64;
  const canSave = !!trimmed && trimmed !== profile.label && !tooLong;
  useEffect(() => {
    dialog.current?.showModal();
    input.current?.focus();
    input.current?.select();
  }, []);
  return <DraggableDialog ref={dialog} className="subscription-dialog" aria-label="Rename subscription"
    onCancel={event => { event.preventDefault(); if (!pending.current) onClose(); }}>
    <DialogHeader><h2>Rename subscription</h2><button type="button" disabled={saving} onClick={onClose} aria-label="Close rename dialog">×</button></DialogHeader>
    <form onSubmit={async event => {
      event.preventDefault();
      if (!canSave || pending.current) return;
      pending.current = true;
      setSaving(true);
      setError('');
      try {
        await api.renameSubscription({ profileId: profile.id, label: trimmed }, { timeoutMs: 10000 });
        refresh();
        onClose();
      } catch (err) {
        setError(settingsError(err, 'rename subscription'));
      } finally {
        pending.current = false;
        setSaving(false);
      }
    }}>
      <label>Account name<input ref={input} autoComplete="off" maxLength={64} value={name} disabled={saving} required onChange={event => setName(event.target.value)}/></label>
      {tooLong && <p className="settings-error" role="alert">This name exceeds 64 bytes.</p>}
      {error && <p className="settings-error" role="alert">{error}</p>}
      <div className="dialog-actions"><button type="button" disabled={saving} onClick={onClose}>Cancel</button><button className="primary" disabled={!canSave || saving}>{saving ? 'Saving…' : 'Save name'}</button></div>
    </form>
  </DraggableDialog>;
}

export function SettingsPage({ initialAddSubscription = false, onOpenExtensionPanel, app, zoom, viewState, openSignIn, openIncognitoSignIn, copySignInCode, chooseRepositoryFolder, chooseMarkdownFile, tab: shownTab, onTab, onShowProcesses, onRunInShell }: { initialAddSubscription?: boolean; /** The desktop app: version and updates (Settings → About & updates). */ app?: AppHost; onOpenExtensionPanel?(choice?: import('./PanelRegistry').ExtensionPanelChoice): void; zoom?: ZoomHost; onShowProcesses?(): void; /** Types a command into a workspace's shell panel and shows it (Install Claude Code). */ onRunInShell?(command: string): Promise<void>; chooseRepositoryFolder?(): Promise<string | null>; chooseMarkdownFile?(): Promise<string | null>; viewState?: ViewStateStore; openSignIn?(url: string): Promise<void>; openIncognitoSignIn?(url: string): Promise<void>; copySignInCode?(code: string): Promise<void>; tab?: SettingsTab; onTab?(tab: SettingsTab): void }) {
  const subscriptionsPanel = useRef<HTMLElement>(null);
  useCardHeight(subscriptionsPanel);
  const { api, info, refresh } = useRunner();
  const [query, setQuery] = useState('');
  const [ownTab, setOwnTab] = useState<SettingsTab>('subscriptions');
  const tab = shownTab || ownTab, setTab = (next: SettingsTab) => { setOwnTab(next); onTab?.(next); };
  const storageKey = `${viewState?.scope || viewState?.key}:subscription-enrollment`;
  const [flowID, setFlowID] = useState(() => { try { return viewState?.getItem(storageKey) || ''; } catch { return ''; } });
  const [restoreRequest, setRestoreRequest] = useState<{ key: string; provider: string; profileId?: string } | undefined>(() => { try { const value = JSON.parse(viewState?.getItem(`${storageKey}:request`) || 'null'); return value && typeof value.key === 'string' && ['codex', 'claude'].includes(value.provider) ? value : undefined; } catch { return undefined; } });
  const [flow, setFlow] = useState<SubscriptionEnrollment>();
  const [adding, setAdding] = useState(initialAddSubscription);
  // The saved subscription the dialog signs in to again; undefined when it adds one.
  const [again, setAgain] = useState<Pick<Profile, 'id' | 'label' | 'provider'>>();
  const [provider, setProvider] = useState<'claude' | 'codex'>('codex');
  // Codex: the browser from this computer (its callback reaches Codex on the Runner's computer), a code from anywhere else.
  const [local] = useState(() => signInDefault(typeof location === 'undefined' ? '' : location.hostname) === 'browser');
  const [method, setMethod] = useState<SignInMethod>(local ? 'browser' : 'device');
  const [label, setLabel] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [switching, setSwitching] = useState(false);
  const [error, setError] = useState('');
  const [copied, setCopied] = useState(false);
  const [copyError, setCopyError] = useState('');
  // Claude's own sign-in prompt, when the sign-in moved to a terminal.
  const [signInTerminal, setSignInTerminal] = useState<TerminalStatus>();
  // The person chose to finish the sign-in at Claude's own prompt.
  const [inTerminal, setInTerminal] = useState(false);
  useEffect(() => { setCopied(false); setCopyError(''); }, [flow?.id, flow?.userCode]);
  const [refreshing, setRefreshing] = useState<ReadonlySet<string>>(() => new Set());
  const usageInFlight = useRef(new Set<string>());
  const [refreshErrors, setRefreshErrors] = useState<Record<string, string>>({});
  const [updated, setUpdated] = useState<Record<string, Profile>>({});
  const dialog = useRef<HTMLDialogElement>(null), labelInput = useRef<HTMLInputElement>(null);
  const attempt = useRef<{ key: string; provider: string; label: string; method: SignInMethod | ''; profileId: string } | undefined>(undefined);
  const inFlight = useRef(false);
  const autoOpen = useRef(false);
  const dismissed = useRef(new Set<string>());
  const lifetime = useRef<AbortController | null>(null);
  useEffect(() => { const controller = new AbortController(); lifetime.current = controller; return () => controller.abort(); }, []);
  const rememberFlow = (id: string) => {
    setFlowID(id);
    try { viewState?.setItem(storageKey, id); } catch { setError('Could not retain this sign-in view. The Runner still owns the request.'); }
  };
  useEffect(() => {
    if (adding) { dialog.current?.showModal(); if (!flowID) labelInput.current?.focus(); }
    else dialog.current?.close();
  }, [adding]);
  useEffect(() => {
    const pending = info?.pendingEnrollments.find(value => !dismissed.current.has(value.id));
    if (!flowID && pending) rememberFlow(pending.id);
  }, [info, flowID]);
  useEffect(() => {
    if (flowID || !restoreRequest) return;
    const controller = new AbortController();
    void api.getSubscriptionEnrollment({ requestKey: restoreRequest.key, provider: restoreRequest.provider }, { signal: controller.signal, timeoutMs: 10000 }).then(next => {
      if (controller.signal.aborted) return;
      setFlow(next);
      if (next.id) rememberFlow(next.id);
      else { if (!restoreRequest.profileId) setAdding(true); setError(next.error || 'Sign-in request not found.'); }
      setRestoreRequest(undefined);
      try { viewState?.setItem(`${storageKey}:request`, ''); } catch { /* the non-secret request reference can be retried */ }
    }).catch(() => { if (!controller.signal.aborted) setError('Could not recover the previous enrollment. Reconnect before adding another account.'); });
    return () => controller.abort();
  }, [api, flowID, restoreRequest]);
  useEffect(() => {
    if (!flowID) return;
    const controller = new AbortController(); let loading = false, done = false;
    const update = async () => {
      if (loading || done) return; loading = true;
      try {
        const next = await api.getSubscriptionEnrollment({ enrollmentId: flowID }, { signal: controller.signal, timeoutMs: 10000 });
        if (controller.signal.aborted) return;
        setFlow(next); attempt.current = undefined; setError(current => current === SIGN_IN_UNREADABLE ? '' : current);
        if (terminal(next.state)) { done = true; if (next.state === 'added') refresh(); }
        // The Runner briefly away is the header's Reconnecting: the next read goes on as before.
      } catch (error) { if (!controller.signal.aborted && panelError(error)) setError(SIGN_IN_UNREADABLE); }
      finally { loading = false; }
    };
    void update(); const timer = setInterval(() => void update(), 1500);
    return () => { controller.abort(); clearInterval(timer); };
  }, [api, flowID]);
  const start = async (kind: 'claude' | 'codex', name: string, how: SignInMethod, profileId = '') => {
    if (inFlight.current || (!name.trim() && !profileId)) return;
    inFlight.current = true; autoOpen.current = true; setSubmitting(true); setError('');
    // Claude signs in only in the browser: its request names no method (the Runner's default).
    const signInMethod: SignInMethod | '' = kind === 'codex' ? how : '';
    const old = attempt.current;
    const next = old?.provider === kind && old.label === name && old.method === signInMethod && old.profileId === profileId ? old : { key: crypto.randomUUID(), provider: kind, label: name, method: signInMethod, profileId };
    attempt.current = next;
    try { viewState?.setItem(`${storageKey}:request`, JSON.stringify({ key: next.key, provider: kind, profileId })); } catch { setError('Could not retain the sign-in request reference.'); }
    try {
      const result = await api.addSubscription({ requestKey: next.key, provider: kind, label: name.trim(), subscriptionToken: '', signInMethod, profileId }, { signal: lifetime.current!.signal, timeoutMs: 30000 });
      if (!lifetime.current?.signal.aborted) { setFlow(result); rememberFlow(result.id); attempt.current = undefined; viewState?.setItem(`${storageKey}:request`, ''); }
    } catch (failure) {
      // A refusal says why (it is still signed in, or another sign-in has it); nothing started.
      const refused = !!profileId && [Code.FailedPrecondition, Code.NotFound].includes(ConnectError.from(failure).code);
      if (refused) { attempt.current = undefined; try { viewState?.setItem(`${storageKey}:request`, ''); } catch { /* the non-secret request reference can be retried */ } }
      if (!lifetime.current?.signal.aborted) setError(refused ? settingsError(failure, 'sign in') : 'Could not confirm the subscription request. Retry unchanged to check the same request.');
    }
    finally { inFlight.current = false; if (!lifetime.current?.signal.aborted) {setSubmitting(false);if(!dialog.current?.open && attempt.current) {setRestoreRequest({key:attempt.current.key,provider:attempt.current.provider,profileId:attempt.current.profileId});attempt.current=undefined;}} }
  };
  // Signs in to a saved subscription again: the dialog names the account, then the person opens the provider's page.
  const signInAgain = (profile: Pick<Profile, 'id' | 'label' | 'provider'>, how = method) => {
    if (inFlight.current) return;
    if (flowID) { dismissed.current.add(flowID); rememberFlow(''); setFlow(undefined); }
    setAgain(profile); setAdding(true);
    void start(profile.provider === 'claude' ? 'claude' : 'codex', profile.label, how, profile.id);
  };
  const add = (event: FormEvent) => { event.preventDefault(); void start(provider, label, method); };
  // The same account another way (a code for another device, or the browser):
  // a sign-in still waiting is cancelled first, then the other one starts.
  const signInWith = async (how: SignInMethod) => {
    setMethod(how);
    if (!flowID) return;
    const name = flow?.label || label, kind = flow?.provider === 'claude' ? 'claude' : 'codex';
    const profileId = flow?.signInAgain ? flow.profileId : '';
    setSwitching(true); setError('');
    try {
      if (!terminal(flow?.state)) await api.cancelSubscriptionEnrollment({ enrollmentId: flowID }, { signal: lifetime.current!.signal, timeoutMs: 10000 });
    } catch { if (!lifetime.current?.signal.aborted) { setSwitching(false); setError('Could not stop the current sign-in. Cancel it, then try again.'); } return; }
    dismissed.current.add(flowID); rememberFlow(''); setFlow(undefined); attempt.current = undefined;
    if (profileId) setAgain({ id: profileId, label: name, provider: kind }); else { setProvider(kind); setLabel(name); }
    try { await start(kind, name, how, profileId); } finally { if (!lifetime.current?.signal.aborted) setSwitching(false); }
  };
  const close = () => { setAdding(false); if (!inFlight.current && attempt.current) {setRestoreRequest({key:attempt.current.key,provider:attempt.current.provider,profileId:attempt.current.profileId});attempt.current=undefined;} };
  const clear = () => { setSignInTerminal(undefined); setInTerminal(false); setRestoreRequest(undefined); try {viewState?.setItem(`${storageKey}:request`, '');} catch {} dismissed.current.add(flowID); rememberFlow(''); setFlow(undefined); setAgain(undefined); setLabel(''); attempt.current = undefined; setError(''); close(); };
  const cancel = async () => {
    if (!flowID) return;
    try {
      const next = await api.cancelSubscriptionEnrollment({ enrollmentId: flowID }, { signal: lifetime.current!.signal, timeoutMs: 10000 });
      // The person asked to cancel: nothing to report, the dialog just closes.
      if (next.state === 'cancelled') clear(); else setFlow(next);
    }
    catch { setError('Could not confirm cancellation. The sign-in request remains visible.'); }
  };
  const copyCode = async () => {
    if (!flow?.userCode) return;
    setCopied(false); setCopyError('');
    try {
      if (copySignInCode) await copySignInCode(flow.userCode);
      else await navigator.clipboard.writeText(flow.userCode);
      setCopied(true);
    } catch { setCopyError('Could not copy. Select the code and copy it manually.'); }
  };
  const copyLink = async () => {
    if (!flow?.signInUrl) return;
    setCopied(false); setCopyError('');
    try { await navigator.clipboard.writeText(flow.signInUrl); setCopied(true); } catch { setCopyError('Could not copy the link.'); }
  };
  // Claude's sign-in runs in a terminal of the Runner from its start, the
  // same attempt as the page it opened: found by its id from any window, with
  // or without a workspace, once the person asks to finish it there.
  useEffect(() => {
    const id = flow?.terminalId;
    if (!inTerminal || !id || signInTerminal?.id === id) return;
    const controller = new AbortController();
    void api.listTerminals({ collectionId: '' }, { signal: controller.signal, timeoutMs: 10000 }).then(list => {
      const found = list.terminals.find(value => value.id === id);
      if (controller.signal.aborted) return;
      if (found) setSignInTerminal(found); else setError('Could not find this sign-in’s terminal. Cancel, then sign in again.');
    }).catch(() => { if (!controller.signal.aborted) setError('Could not open this sign-in’s terminal. Try again.'); });
    return () => controller.abort();
  }, [api, inTerminal, flow?.terminalId]);
  const chooseBrowser = !!flow && (flow.signInAgain || info?.profiles.some(profile =>
    profile.managed && profile.provider === flow.provider && profile.id !== flow.profileId));
  const open = async (incognito = false) => {
    if (!flow?.signInUrl) return;
    try {
      setError('');
      if (incognito && openIncognitoSignIn) await openIncognitoSignIn(flow.signInUrl);
      else if (openSignIn) await openSignIn(flow.signInUrl);
      else { const url = new URL(flow.signInUrl); if (url.protocol !== 'https:' || url.username || url.password) throw new Error(); window.open(url.href, '_blank', 'noopener,noreferrer'); }
    } catch { setError(incognito ? 'Could not open Chrome Incognito. Open a private window manually or use your regular browser.' : 'Could not open the sign-in page in your browser. Open it again to retry.'); }
  };
  useEffect(() => {
    // A second account can inherit the same browser session as a renewal.
    if (flow?.state === 'awaiting_login' && flow.signInUrl && autoOpen.current) {
      autoOpen.current = false;
      if (chooseBrowser) return;
      // Native hosts can open the system browser after the asynchronous RPC.
      // Browser hosts retain the explicit button to avoid popup blockers.
      if (openSignIn) void open();
    }
  }, [flow?.state, flow?.signInUrl]);
  // A new step of the sign-in takes the focus to its main action when the
  // button the person used is gone (or the focus sits on the dialog's title bar).
  useEffect(() => {
    const node = dialog.current, active = document.activeElement;
    if (!node?.open || (active && active !== document.body && node.contains(active) && !active.hasAttribute('data-dialog-drag-handle'))) return;
    node.querySelector<HTMLElement>('[data-autofocus]')?.focus();
  }, [flow?.state, flow?.userCode, flow?.errorCode, switching]);
  // Signed in: the dialog closes by itself and the subscription is in the list.
  useEffect(() => {
    if (flow?.state !== 'added' || !flowID) return;
    showToast({ id: `subscription-added:${flow.id}`, tone: 'info', title: flow.signInAgain ? `Signed in to ${flow.label || 'the subscription'} again` : `${flow.label || 'Subscription'} added`, body: 'Agents can run on it now.' });
    clear();
  }, [flow?.state, flow?.id, flowID]);
  const updateUsage = async (profile: Profile) => {
    if (usageInFlight.current.has(profile.id)) return;
    usageInFlight.current.add(profile.id);
    setRefreshing(new Set(usageInFlight.current)); setRefreshErrors(value => ({ ...value, [profile.id]: '' }));
    const signal = lifetime.current!.signal;
    try {
      const next = await api.refreshSubscription({ profileId: profile.id }, { signal, timeoutMs: 30000 });
      if (!signal.aborted) setUpdated(value => ({ ...value, [next.id]: next }));
    } catch { if (!signal.aborted) setRefreshErrors(value => ({ ...value, [profile.id]: 'Usage could not be refreshed. The last report is still shown.' })); }
    finally { usageInFlight.current.delete(profile.id); if (!signal.aborted) setRefreshing(new Set(usageInFlight.current)); }
  };
  // Per-account opt-out of automatic switching; every saved subscription is in by default.
  const { settings: runnerSettings, setSettings: setRunnerSettings } = useRunnerSettings(tab === 'subscriptions');
  // An account imported from a token earlier: Settings → Subscriptions → Remove.
  const [removing, setRemoving] = useState<Profile>();
  const [statusFilter, setStatusFilter] = useState("All statuses");
  const [cardOrder, setCardOrder] = useState("Availability");
  const [renaming, setRenaming] = useState<Profile>();
  // Claude sign-in in Lazybox is off unless the person turned it on (CLAUDE_COMPLIANCE.md).
  const claudeGated = !!runnerSettings && !runnerSettings.claudeSubscriptionSignIn;
  const [rotationSaving, setRotationSaving] = useState('');
  const excluded = runnerSettings?.rotationExcludedProfileIds || [];
  const setRotation = async (profile: Profile, use: boolean) => {
    if (!runnerSettings || rotationSaving) return;
    setRotationSaving(profile.id); setRefreshErrors(value => ({ ...value, [profile.id]: '' }));
    try {
      const next = use ? excluded.filter(id => id !== profile.id) : [...excluded.filter(id => id !== profile.id), profile.id];
      const request = { ...runnerSettings, rotationExcludedProfileIds: next };
      setRunnerSettings(request); // The switch moves now; a failed save reloads the Runner's value.
      setRunnerSettings(await api.saveRunnerSettings(request, { timeoutMs: 10000 }));
      window.dispatchEvent(new Event('lazybox-settings-saved'));
    } catch { setRefreshErrors(value => ({ ...value, [profile.id]: 'Could not save automatic switching. Settings may have changed in another window; try again.' })); window.dispatchEvent(new Event('lazybox-settings-saved')); }
    finally { setRotationSaving(''); }
  };
  const profiles = info?.profiles.filter(profile => profile.managed).map(profile => (updated[profile.id]?.availability?.observedAtUnixMillis || 0n) > (profile.availability?.observedAtUnixMillis || 0n) ? { ...profile, availability: updated[profile.id].availability } : profile) || [];
  const pending = !!flowID && !terminal(flow?.state);
  // Whose sign-in it must be, as the provider last named it.
  const againEmail = flow?.signInAgain ? profiles.find(profile => profile.id === flow.profileId)?.availability?.email : '';
  const privateOption = chooseBrowser && openIncognitoSignIn;
  const signInAs = chooseBrowser && flow && <p className="sign-in-as">
    {againEmail && <>Sign in as <strong>{againEmail}</strong>. Lazybox checks the email after sign-in. </>}
    {privateOption ? 'Close existing Chrome Incognito windows first to start a fresh session.'
      : flow.userCode ? 'Enter the code in a private window to avoid using the wrong account.'
      : 'To avoid using the wrong account, copy the link into a private window.'}
    {flow.provider === 'claude' && <> If Claude’s email link opens in another browser, choose <strong>Finish in a terminal</strong> below.</>}
  </p>;
  const browserButtons = <>
    {privateOption && <button className="primary" data-autofocus disabled={!flow?.signInUrl} onClick={() => void open(true)}>Open Chrome Incognito <Icon name="external"/></button>}
    <button className={privateOption ? undefined : 'primary'} data-autofocus={privateOption ? undefined : true} disabled={!flow?.signInUrl} onClick={() => void open()}>
      {chooseBrowser || flow?.userCode || inTerminal ? 'Open sign-in page' : 'Open again'} <Icon name="external"/>
    </button>
  </>;
  // Where Lazybox can sign in again: an account it signed in itself, and for
  // Claude only while Claude sign-in in Lazybox is on (CLAUDE_COMPLIANCE.md).
  const cardSignIn = (profile: Profile) => {
    if (profile.isolation !== 'environment' || profile.tokenImported) return undefined;
    if (profile.provider === 'claude' && !runnerSettings?.claudeSubscriptionSignIn) return undefined;
    if (pending && flow?.signInAgain && flow.profileId === profile.id) return { label: 'Continue sign-in', disabled: false, start: () => setAdding(true) };
    return { label: 'Sign in again', disabled: pending || submitting || switching, title: pending ? 'Finish or cancel the sign-in that is open first' : undefined, start: () => signInAgain(profile) };
  };
  const now = useNow(30_000);
  const visibleGroups = subscriptionCardGroups(profiles, statusFilter, cardOrder, now);
  // A limit whose reported reset has passed is checked once, by itself: the
  // card says "checking" and then shows what the provider reports now.
  const autoChecked = useRef(new Set<string>());
  const openingUsage = useRef(false);
  const accountsLoaded = !!info;
  // Once per visit, including a direct open before Runner info arrives.
  // Keep capacity available for manual refreshes and other windows.
  useEffect(() => {
    if (tab !== 'subscriptions' || !accountsLoaded) return;
    const targets = profiles.filter(profile => profile.isolation === 'environment');
    let active = true;
    openingUsage.current = true;
    const timer = setTimeout(async () => {
      for (let index = 0; active && index < targets.length; index += 2) {
        await Promise.all(targets.slice(index, index + 2).map(profile => {
          const back = comeback(profile, Date.now());
          if (back.kind === 'due') autoChecked.current.add(`${profile.id}:${back.resetAt}`);
          return updateUsage(profile);
        }));
      }
      if (active) openingUsage.current = false;
    }, 0);
    return () => { active = false; clearTimeout(timer); openingUsage.current = false; };
  }, [tab, api, accountsLoaded]);
  // Started from a timer, so an effect React runs twice in development starts it once.
  useEffect(() => {
    if (tab !== 'subscriptions' || openingUsage.current) return;
    const timers = profiles.flatMap(profile => {
      if (profile.isolation !== 'environment') return [];
      const back = comeback(profile, now);
      const key = back.kind === 'due' ? `${profile.id}:${back.resetAt}` : '';
      if (!key || autoChecked.current.has(key)) return [];
      return [setTimeout(() => { if (autoChecked.current.has(key)) return; autoChecked.current.add(key); void updateUsage(profile); }, 0)];
    });
    return () => timers.forEach(clearTimeout);
  });
  // Lessons (Compound Engineering): its inbox's pending count badges the Learning section.
  const { value: extensions } = useExtensions();
  const lessonsOn = !!extensions?.extensions.some(extension => extension.id === 'compound-engineering' && extensionHasGrant(extension, 'review:archives'));
  const lessons = useLessonInbox(lessonsOn);
  const [extensionPage, setExtensionPage] = useState<string>();
  const select = (next: SettingsTab, focus = false) => { if (next !== 'extensions') setExtensionPage(undefined); setTab(next); if (focus) requestAnimationFrame(() => document.getElementById(`${next}-tab`)?.focus()); };
  const words = query.toLowerCase().match(/[\p{L}\p{N}]+/gu) || [];
  const terms = words.filter(word => !['the', 'a', 'in', 'to', 'of', 'how', 'do', 'i', 'show', 'can', 'make'].includes(word));
  const results = terms.length ? [...settingsTopics, ...settingsTabs.map(section => ({ ...section, keywords: section.group, anchor: undefined }))]
    .filter(result => terms.every(term => `${result.label} ${result.keywords}`.toLowerCase().includes(term)))
    .filter((result, index, all) => all.findIndex(item => item.id === result.id && item.label === result.label) === index) : [];
  const openResult = (result: typeof results[number]) => {
    setQuery('');
    select(result.id, !result.anchor);
    if (result.anchor) requestAnimationFrame(() => {
      const heading = document.getElementById(result.anchor!);
      heading?.scrollIntoView({ block: 'start' });
      heading?.focus({ preventScroll: true });
    });
  };
  const onTabKey = (event: KeyboardEvent) => {
    const index = settingsTabs.findIndex(t => t.id === tab), last = settingsTabs.length - 1;
    const next = ({ ArrowDown: index + 1, ArrowRight: index + 1, ArrowUp: index - 1, ArrowLeft: index - 1, Home: 0, End: last } as Record<string, number>)[event.key];
    if (next === undefined) return;
    event.preventDefault(); select(settingsTabs[(next + settingsTabs.length) % settingsTabs.length].id, true);
  };
  // The chosen section stays in view in the narrow strip of sections.
  useEffect(() => { document.getElementById(`${tab}-tab`)?.scrollIntoView?.({ block: 'nearest', inline: 'nearest' }); }, [tab]);
  const panel = (id: SettingsTab, body: ReactNode) => tab === id && <section role="tabpanel" className="settings-panel" id={`${id}-panel`} aria-labelledby={`${id}-tab`}>{body}</section>;
  return <section className="settings-page" aria-labelledby="settings-title">
   <div className="settings-layout">
    <aside className="settings-sidebar">
      <h1 id="settings-title">Settings</h1>
      <form className="settings-search" role="search" onSubmit={event => { event.preventDefault(); if (results[0]) openResult(results[0]); }}>
        <input type="search" aria-label="Search settings" placeholder="Search settings…" value={query} onChange={event => setQuery(event.target.value)}
          onKeyDown={event => { if (event.key === 'Escape' && query) { event.stopPropagation(); setQuery(''); } }}/>
        {query.trim() && <div className="settings-search-results">
          <ul aria-label="Settings search results">
            {results.map(result => <li key={`${result.id}:${result.label}`}><button type="button" onClick={() => openResult(result)}>{result.label}<small>{settingsTabs.find(section => section.id === result.id)?.label}</small></button></li>)}
          </ul>
          {!results.length && <p role="status">No matching settings.</p>}
          <button type="button" className="settings-ask" onClick={() => runAction('help.ask')}><Icon name="ask" size={15}/> Ask Lazybox</button>
        </div>}
      </form>
      <nav hidden={!!query.trim()} className="settings-tabs" role="tablist" aria-label="Settings sections" aria-orientation="vertical" onKeyDown={onTabKey}>
        {settingsTabs.map((t, i) => <Fragment key={t.id}>
          {t.group !== settingsTabs[i - 1]?.group && <span className="settings-nav-group" aria-hidden="true">{t.group}</span>}
          <button type="button" id={`${t.id}-tab`} role="tab" aria-selected={tab === t.id} aria-controls={`${t.id}-panel`} tabIndex={tab === t.id ? 0 : -1} onClick={() => select(t.id)}><Icon name={t.icon} size={15}/><span>{t.label}</span>{t.id === 'learning' && !!lessons.inbox?.pending && <span className="settings-tab-badge" aria-label={`${lessons.inbox.pending} pending lessons`}>{lessons.inbox.pending}</span>}</button>
        </Fragment>)}
      </nav>
    </aside>
    <Resizer split={SPLITS.settingsNav} label="settings sections" store={viewState}/>
    <div className="settings-content">
    {panel('chat', <ChatSettings store={viewState}/>)}
    {panel('appearance', <AppearanceSettings store={viewState} zoom={zoom}/>)}
    {panel('notifications', <NotificationSettings/>)}
    {panel('voice', <VoiceSettings store={viewState}/>)}
    {panel('web', <WebSettings store={viewState}/>)}
    {panel('browser', <BrowserSettingsPanel/>)}
    {panel('keyboard', <KeyboardSettings store={viewState}/>)}
    {panel('power', <PowerSettings viewState={viewState}/>)}
    {panel('runners', <RunnersSettings onShowProcesses={onShowProcesses}/>)}
    {panel('learning', <LearningSettings lessonsOn={lessonsOn} extensions={extensions?.extensions || []} lessons={lessons} onOpenExtension={id => { select('extensions'); setExtensionPage(id); }}/>)}
    {panel('extensions', <ExtensionsSettings initialExtension={extensionPage} chooseMarkdownFile={chooseMarkdownFile} onOpenPanel={onOpenExtensionPanel} onManageAccounts={() => { setStatusFilter('All statuses'); select('subscriptions', true); }}/>)}
    {panel('about', <AboutSettings app={app}/>)}
    {panel('developer', <DeveloperSettings/>)}
    {panel('agents', <><ProviderUpdates onOpenAbout={() => select('about', true)}/><AgentSettings/><ClaudeAuthSettings onRunInShell={onRunInShell}/><AcpAgentsSettings/><TerminalSettings/></>)}
    {panel('mcp', <McpSettings onOpenAgents={() => select('agents', true)}/>)}
    {panel('skills', <SkillSettings/>)}
    {panel('workspaces', <RuntimeSettings/>)}
    {panel('devices', <DevicesSettings/>)}
    {panel('pricing', <PricingSettings/>)}
    {panel('integrations', <>
      <SettingsHeader title="Integrations" description="Manage services connected to this Runner."/>
      <div className="integrations-list">
        <GitHubSettings openSignIn={openSignIn} copySignInCode={copySignInCode} onConnectionChange={() => void repositoryCatalog(api).load(true)}/>
        <LinearSettings/>
      </div>
    </>)}
    {panel('repositories', <><SettingsHeader title="Repositories" description="Repositories you can add to a workspace: the ones on this machine, and those your GitHub connection can see."/><RepositoryBrowser onManageIntegrations={() => select('integrations', true)} chooseRepositoryFolder={chooseRepositoryFolder}/><RepositoryHomesSettings chooseFolder={chooseRepositoryFolder}/></>)}
    <section ref={subscriptionsPanel} hidden={tab !== 'subscriptions'} role="tabpanel" className="settings-panel" id="subscriptions-panel" aria-labelledby="subscriptions-tab">
      <SettingsHeader title="Subscriptions" description={info?.sharedSubscriptions ? 'Claude and Codex accounts agents run on. Shared with your other Lazybox environments.' : 'Claude and Codex accounts agents run on, kept separate from your own CLI sign-ins.'}
        actions={<button className="primary" onClick={() => { setError(''); if (!submitting) setAgain(undefined); setAdding(true); }}><Icon name="plus" size={14}/> {pending ? 'Continue sign-in' : 'Add subscription'}</button>}/>
      {error && <p className="settings-error" role="alert">{error}</p>}
      {pending && !adding && <div className="sign-in-banner"><span>{flow?.label || 'Subscription'} · sign-in pending</span><button onClick={() => setAdding(true)}>Continue sign-in</button></div>}
      {!info && <p className="settings-empty" role="status">Loading subscriptions…</p>}
      {info && !profiles.length && <div className="settings-empty"><h3>No subscriptions yet</h3><p>Add a Claude or Codex account so agents can run on it. Your CLI sign-ins keep working either way.</p></div>}
      {profiles.length > 0 && <div className="subscription-controls">
        <label>Status <select aria-label="Subscription status" value={statusFilter} onChange={event => setStatusFilter(event.target.value)}>{['All statuses', 'Available', 'Limited', 'Resetting', 'Sign-in required', 'Billing issue', 'Not checked'].map(value => <option key={value}>{value}</option>)}</select></label>
        <label>Sort by <select aria-label="Sort subscriptions by" value={cardOrder} onChange={event => setCardOrder(event.target.value)}>{['Availability', 'Earliest limit reset', 'Name'].map(value => <option key={value}>{value}</option>)}</select></label>
      </div>}
      {tab === 'subscriptions' && runnerSettings && info && runnerSettings.automaticSwitchingProviders.length > 0 &&
        <SubscriptionPolicyCounts settings={runnerSettings} profiles={info.profiles}/>}
      {profiles.length > 0 && !visibleGroups.length && <p role="status">No subscriptions match this status.</p>}
      <ProviderGroups groups={visibleGroups} className="subscription-grid">{items => items.map(profile => <SubscriptionCard key={profile.id} profile={profile} now={now} refreshing={refreshing.has(profile.id)} error={refreshErrors[profile.id]} onRefresh={() => void updateUsage(profile)} onRename={() => setRenaming(profile)} signIn={cardSignIn(profile)}
        footer={profile.tokenImported ? <span className="subscription-imported"><small className="subscription-gated" title="Lazybox no longer imports subscription tokens: Anthropic does not allow apps to store Claude.ai credentials. Sign in again, or use an API key.">Imported token; not recommended</small><button type="button" className="quiet" onClick={() => setRemoving(profile)}>Remove</button></span>
          : profile.provider === 'claude' && profile.isolation === 'environment' && runnerSettings && !runnerSettings.claudeSubscriptionSignIn
          ? <small className="subscription-gated" title="Claude sign-in in Lazybox is off (Settings → Agents & workspaces → Claude)">Not used: Claude sign-in in Lazybox is off</small>
          // Only an account policy switches by itself (Settings → Extensions); this leaves one account out of it.
          : profile.isolation === 'environment' && runnerSettings?.automaticSwitchingProviders.includes(profile.provider) ? <label className="rotation-toggle" title={`When another ${profile.provider === 'codex' ? 'Codex' : 'Claude'} subscription hits a limit, its conversations can continue on this one. Applies to conversations started afterwards.`}><input type="checkbox" role="switch" checked={!excluded.includes(profile.id)} disabled={!runnerSettings || !!rotationSaving} onChange={event => void setRotation(profile, event.target.checked)}/><span>Automatic switching</span></label> : <small>{profile.isolation === 'inherited' ? 'Uses current CLI sign-in' : info?.sharedSubscriptions ? 'Shared subscription' : 'Saved on this Runner'}</small>}/>)}</ProviderGroups>
      <SharedCredentials enabled={tab === 'subscriptions'}/>
      {profiles.length > 0 && <p className="usage-note">Usage is what each provider reports for the subscription. Lazybox never guesses a number it was not given.</p>}
      {renaming && <RenameSubscriptionDialog profile={renaming} onClose={() => setRenaming(undefined)}/>}
      {removing && <ConfirmDialog title={`Remove ${subscriptionName(removing, removing.id)}?`} closeLabel="Keep it" cancelLabel="Keep it" confirm="Remove" working="Removing…" onClose={() => setRemoving(undefined)}
        onConfirm={async () => { try { await api.removeSubscription({ profileId: removing.id }, { timeoutMs: 10000 }); refresh(); setRemoving(undefined); } catch (e) { setError(settingsError(e)); setRemoving(undefined); } }}>
        Lazybox forgets this account and deletes its saved credential. Your own Claude Code sign-in is not touched. A conversation on it must be switched or closed first.
      </ConfirmDialog>}
    </section>
    </div>
   </div>
    <DraggableDialog ref={dialog} className="subscription-dialog" onCancel={() => close()} onClose={() => setAdding(false)} aria-labelledby="add-subscription-title">
      <DialogHeader><h2 id="add-subscription-title">{flow?.signInAgain || (!flowID && again) ? `Sign in to ${(flow?.signInAgain ? flow.label : again?.label) || 'this subscription'} again` : flowID ? 'Add subscription' : 'Connect a subscription'}</h2><button aria-label="Close subscription dialog" onClick={close}>×</button></DialogHeader>
      {error && <p className="settings-error" role="alert">{error}</p>}
      {!flowID ? switching ? <div className="enrollment-state"><p role="status">Preparing sign-in…</p></div> : again ? <div className="enrollment-state">
        {submitting ? <p role="status">Preparing sign-in…</p> : <div className="enrollment-actions"><button className="primary" data-autofocus onClick={() => signInAgain(again)}>Try again</button><button onClick={clear}>Close</button></div>}
      </div> : <form onSubmit={add}>
        <label>Provider<select aria-label="Provider" value={provider} disabled={submitting} onChange={e => setProvider(e.target.value as 'claude' | 'codex')}><option value="codex">Codex</option><option value="claude">Claude</option></select></label>
        <label>Account name<input ref={labelInput} autoComplete="off" maxLength={64} placeholder="e.g. Personal or Work" value={label} disabled={submitting} onChange={e => setLabel(e.target.value)} required/></label>
        {provider === 'claude' && claudeGated
          ? <p className="settings-callout tone-warn" role="note"><Icon name="alert" size={14}/><span>Lazybox does not offer a Claude sign-in: Anthropic does not allow apps built on its Agent SDK to, without its approval. Use an Anthropic API key, or your own Claude Code sign-in, in <button type="button" className="link-button" onClick={() => { close(); select('agents'); requestAnimationFrame(() => document.getElementById('claude-settings')?.scrollIntoView?.({ block: 'start' })); }}>Agents & workspaces → Claude</button>.</span></p>
          : provider === 'codex' && method === 'device'
          ? <p>Get a one-time code to enter at ChatGPT on any device, such as your phone. Your account will be saved for next time.</p>
          : <p>Sign in with {provider === 'claude' ? 'Claude' : 'ChatGPT'} in your browser. Your account will be saved for next time.</p>}
        <button className="primary" disabled={submitting || !label.trim() || (provider === 'claude' && claudeGated)}>{submitting ? 'Connecting…' : provider === 'claude' ? 'Continue with Claude' : method === 'device' ? 'Get a sign-in code' : 'Continue in your browser'}{(provider === 'claude' || method === 'browser') && <Icon name="external"/>}</button>
        {provider === 'codex' && (method === 'browser'
          ? <button type="button" className="quiet sign-in-other" disabled={submitting} onClick={() => setMethod('device')}>Use a code instead (for another device)</button>
          : local && <button type="button" className="quiet sign-in-other" disabled={submitting} onClick={() => setMethod('browser')}>Sign in with the browser instead</button>)}
        <small>Your existing CLI sign-ins stay separate.</small>
      </form> : <div className="enrollment-state">
        {flow?.state === 'awaiting_login' && flow.userCode ? <>
          <EnrollmentStatus tone="waiting" icon="pending">Finish signing in with {flow.provider === 'claude' ? 'Claude' : 'ChatGPT'}</EnrollmentStatus>
          {signInAs}
          <p>Enter this code on the sign-in page:</p>
          <div className="device-code-control"><input className="device-code" aria-label="Sign-in code" readOnly value={flow.userCode} onFocus={event => event.currentTarget.select()}/><button onClick={() => void copyCode()}>{copied ? 'Copied' : 'Copy code'}</button><span className="copy-status" role="status">{copied ? 'Code copied to clipboard' : ''}</span>{copyError && <p role="alert">{copyError}</p>}</div>
          <div className="enrollment-actions">{browserButtons}<button className="cancel-sign-in" onClick={() => void cancel()}>Cancel</button></div>
          {local && <p className="sign-in-hint">ChatGPT says device code sign-in is off? <button className="quiet sign-in-other" onClick={() => void signInWith('browser')}>Sign in with the browser instead</button></p>}
        </> : flow?.state === 'awaiting_login' && flow.terminalId && inTerminal ? <>
          <EnrollmentStatus tone="waiting" icon="pending">Finish signing in in the terminal</EnrollmentStatus>
          {flow.signInAgain && againEmail && <p className="sign-in-as">Sign in as <strong>{againEmail}</strong>.</p>}
          <ol className="sign-in-steps">
            <li>Open Claude’s sign-in page and enter your email there. <span className="sign-in-step-actions">{browserButtons}<button disabled={!flow.signInUrl} onClick={() => void copyLink()}>{copied ? 'Link copied' : 'Copy link'}</button></span></li>
            <li>Claude emails you a 6-digit code: type it <strong>on that page</strong>, never in the terminal.</li>
            <li>If the page then shows a long code with <strong>Copy code</strong>, paste it at Claude’s prompt below (click the terminal, then ⌘V). Otherwise there’s nothing to paste.</li>
          </ol>
          {copyError && <p role="alert">{copyError}</p>}
          <p className="sign-in-hint">Lazybox continues by itself when Claude says you’re signed in.</p>
          {signInTerminal?.id === flow.terminalId
            ? <div className="sign-in-terminal"><EmbeddedTerminal api={api} terminal={signInTerminal} focus={false} onClose={() => void cancel()}/></div>
            : <p role="status">Opening the terminal…</p>}
          <div className="enrollment-actions"><button className="cancel-sign-in" onClick={() => void cancel()}>Cancel</button></div>
        </> : flow?.state === 'awaiting_login' ? <>
          <EnrollmentStatus tone="waiting" icon="pending">Finish signing in in your browser</EnrollmentStatus>
          {signInAs}
          <p>Lazybox continues when you’re done.</p>
          <div className="enrollment-actions">{chooseBrowser && <button onClick={() => void copyLink()}>{copied ? 'Link copied' : 'Copy link'}</button>}{browserButtons}<button className="cancel-sign-in" onClick={() => void cancel()}>Cancel</button></div>
          {copyError && <p role="alert">{copyError}</p>}
          {flow.provider === 'codex' && <button className="quiet sign-in-other" onClick={() => void signInWith('device')}>Use a code instead (for another device)</button>}
          {flow.terminalId && <p className="sign-in-hint">Signed in from an email link in another browser, and Lazybox is still waiting? <button className="quiet sign-in-other" onClick={() => setInTerminal(true)}>Finish in a terminal</button></p>}
        </> : flow?.state === 'failed' && flow.errorCode === 'device_sign_in_disabled' ? <>
          <EnrollmentStatus tone="problem" icon="alert">Could not sign in with a code</EnrollmentStatus>
          <p>{flow.error}</p>
          <div className="enrollment-actions"><button className="primary" data-autofocus onClick={() => void signInWith('browser')}>Sign in with the browser instead <Icon name="external"/></button><button onClick={clear}>Close</button></div>
        </> : flow?.state === 'failed' && flow.errorCode === 'sign_in_in_progress' ? <>
          <EnrollmentStatus tone="problem" icon="alert">Another sign-in is open</EnrollmentStatus>
          <p>{flow.error}</p>
          <div className="enrollment-actions"><button className="primary" data-autofocus onClick={() => void signInWith('browser')}>Try again</button><button onClick={() => void signInWith('device')}>Use a code instead</button><button onClick={clear}>Close</button></div>
        </> : flow?.state === 'failed' || flow?.state === 'cancelled' || flow?.state === 'expired' ? <>
          <EnrollmentStatus tone={flow.state === 'failed' ? 'problem' : 'stopped'} icon={flow.state === 'failed' ? 'alert' : 'pending'}>{flow.state === 'cancelled' ? 'Sign-in cancelled' : flow.state === 'expired' ? 'Sign-in timed out' : flow.errorCode === 'wrong_account' ? 'That is another account' : flow.signInAgain ? 'Could not sign in' : 'Could not add subscription'}</EnrollmentStatus>
          {flow.error && <p>{flow.error}</p>}
          <div className="enrollment-actions"><button className="primary" data-autofocus onClick={() => { if (flow.signInAgain || again) { signInAgain(again || { id: flow.profileId, label: flow.label, provider: flow.provider }); return; } const label0 = flow.label || label; clear(); setLabel(label0); setAdding(true); }}>Try again</button><button onClick={clear}>Close</button></div>
        </> : <p role="status">{flow?.state === 'cancelling' ? 'Cancelling sign-in…' : flow?.state === 'added' ? 'Subscription added' : 'Preparing sign-in…'}</p>}
        {(!flow || flow.state === 'starting' || flow.state === 'cancelling') && <button className="cancel-sign-in" disabled={flow?.state === 'cancelling'} onClick={() => void cancel()}>Cancel</button>}
      </div>}
    </DraggableDialog>
  </section>;
}
