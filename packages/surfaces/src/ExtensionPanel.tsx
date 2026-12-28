import { DiskPanel } from './DiskPanel';
import { ExtensionsSettings } from './ExtensionsSettings';
import { Component, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { ConnectError, createRunnerClient, type RunnerClient } from '@lazybox/client-core';
import type { Collection, Extension, ExtensionPanelSession } from '@lazybox/protocol';
import { runAction } from './actions';
import { openReportedSubagent } from './SubagentHost';
import { showMenuNotice } from './ContextMenu';
import { getAppearance, subscribeAppearance } from './appearance/apply';
import { BRIDGE_PROTOCOL, BridgeRefusal, bridgeLimits, createBridgeHost, stringParam, type BridgeHandlers, type BridgeRefused } from './extension-bridge';
import { attentionRevision, projectAttention, projectCommands, projectConversations, projectPlannedMissions, projectUsage, projectWorkspaces } from './extension-data';
import { describeGrant, extensionStateLabel, reviewRequest } from './extension-grants';
import { ExtensionApprovalSheet } from './ExtensionApprovalSheet';
import { ConfirmDialog } from './ConfirmDialog';
import { runActive, startExtensionRun, useExtensionRun, type ExtensionCommand, type ExtensionRun } from './extension-runs';
import { ExtensionRunCard } from './ExtensionRunCard';
import { Icon } from './Icons';
import { requestTerminal } from './TerminalPanel';
import type { ExtensionPanelChoice, ModuleProps } from './PanelRegistry';
import { useRunner } from './RunnerContext';
import { useRunnerIdentity } from './RunnerDirectory';
import { conversationName } from './conversation-model';
import { listReminders, createReminder, removeReminder } from './reminders';
import { useAttentionRoot, useSeen } from './useAttention';
import { useExtensions } from './useExtensions';
import { extensionChoiceKey, readExtensionChoice } from './extension-panels';
import { openInBrowser } from './web-links';
import { TrackArtifactDialog } from './ArtifactDialogs';
import { requestActionFocus, requestPreview } from './workspace-runtime';
import { deliveredPulls } from './pull-requests-model';
import './extensions.css';

/**
 * An extension panel (EXTENSIONS.md): one panel of one of the person's
 * extensions, in a sandboxed frame on the extension content origin, talking
 * to Lazybox only through the bridge. With nothing chosen it lists what can
 * be shown, what waits for approval, and the bundled examples.
 *
 * What the extension does never reaches Lazybox's own state: its frame is
 * opaque-origin (sandbox="allow-scripts" only), its messages are parsed and
 * answered by the bridge host (extension-bridge.ts) and the Runner checks the
 * panel's own credential again; a crash, a refusal or a page it tries to leave
 * for is a quiet notice here, never an error elsewhere.
 */
type Choice = ExtensionPanelChoice;
type Notice = { key: string; tone: 'info' | 'warn' | 'bad'; text: string; review?: boolean; reload?: boolean };

function githubPage(raw: string) {
  const url = URL.canParse(raw) ? new URL(raw) : undefined;
  if (url?.origin !== 'https://github.com' || url.username || url.password) return undefined;
  return /^\/[\w.-]+\/[\w.-]+\/(?:deployments\/?$|(?:pull|issues|actions\/runs)\/\d+(?:\/|$))/.test(url.pathname) ? url.href : undefined;
}

function themePayload() {
  const { theme, typography } = getAppearance();
  return { scheme: theme.scheme, tokens: theme.tokens, fonts: { ui: getComputedStyle(document.documentElement).getPropertyValue('--font-ui').trim(), code: getComputedStyle(document.documentElement).getPropertyValue('--font-mono').trim() }, textScale: typography.uiFontSize / 13, density: typography.density };
}

// Disk Cleanup's commands, as the Runner names them (extension_runs.go), which fixes what each runs.
const cleanGoCaches: ExtensionCommand = { run: 'disk-cleanup/go', title: 'Clean Go caches', interactive: false };
const reviewTargets: ExtensionCommand = { run: 'disk-cleanup/all', title: 'Review cleanup targets', interactive: true };
const cleanupCommands = [cleanGoCaches, reviewTargets];

/** A load that never finished: the window froze or was killed while an extension started. */
const loadingKey = (id: string) => `lazybox:extension-loading:${id}`;
function storage(): Storage | undefined { try { return globalThis.localStorage; } catch { return undefined; } }

export function ExtensionModule(props: ModuleProps) {
  return <ExtensionBoundary><ExtensionPanel {...props}/></ExtensionBoundary>;
}

/** A bug in this panel's own code is shown here, never thrown into the workspace. */
class ExtensionBoundary extends Component<{ children: ReactNode }, { error?: string }> {
  state: { error?: string } = {};
  static getDerivedStateFromError(error: unknown) { return { error: String((error as Error)?.message || error) }; }
  render() {
    if (this.state.error) return <div className="extension-state" role="alert"><Icon name="alert" size={18}/><p>This panel stopped: {this.state.error}</p><button type="button" onClick={() => this.setState({ error: undefined })}>Try again</button></div>;
    return this.props.children;
  }
}

function ExtensionPanel({ chooseMarkdownFile, viewState, collections, workspaceId, target, onShowPanel, onPanelTitle, extensionRequest }: ModuleProps) {
  const key = extensionChoiceKey(viewState);
  const [choice, setChoiceState] = useState<Choice | undefined>(() => extensionRequest ? extensionRequest.choice : readExtensionChoice(viewState));
  const setChoice = (next?: Choice) => { setChoiceState(next); try { viewState?.setItem(key, next ? JSON.stringify(next) : ''); } catch { /* a convenience */ } };
  const { value, error, refresh } = useExtensions();
  // An extension asked for from outside (an alert's Open, a command) may have been installed since the list was last
  // read (it is polled every two seconds): read it again before deciding the extension is not there.
  // True from the first render of a panel opened by a request, so nothing gives the extension up before the read.
  const [checking, setChecking] = useState(!!extensionRequest);
  const checks = useRef(0);
  useEffect(() => {
    if (!extensionRequest) return;
    setChoice(extensionRequest.choice);
    extensionRequest.onOpened();
    // Twice: the first may join a read that began before the extension was installed. The request is cleared by
    // onOpened, so the check ends by its own count, not by this effect's cleanup.
    const check = ++checks.current;
    setChecking(true);
    void refresh().then(refresh).finally(() => { if (checks.current === check) setChecking(false); });
  }, [extensionRequest]);
  const extension = choice ? value?.extensions.find(e => e.id === choice.id) : undefined;
  const example = choice ? value?.examples.find(e => e.id === choice.id) : undefined;
  const page = extension || example;
  useEffect(() => {
    if (!checking && choice?.panel && !extension && example && !example.installed) setChoice({ id: choice.id, panel: '' });
  }, [checking, choice, extension, example]);
  const panel = choice?.panel ? extension?.panels.find(p => p.id === choice.panel) : undefined;
  const name = page?.name || page?.id;
  useEffect(() => {
    onPanelTitle?.(name ? { text: panel?.title || name, tooltip: panel ? `${panel.title} · ${name} (extension)` : `${name} (extension)` } : undefined);
    return () => onPanelTitle?.(undefined);
  }, [name, panel?.title]);
  if (!value) return <div className="extension-state" role="status">{error ? <><Icon name="alert" size={18}/><p>Extensions are not available: {error}</p></> : <p>Loading extensions…</p>}</div>;
  if (checking && choice && !extension) return <div className="extension-state" role="status"><p>Loading extensions…</p></div>;
  if (!choice || !extension || !panel) return <div className="extension-home">
    {choice?.panel && extension && !panel && <p role="status">The panel you opened is no longer available in {extension.name || extension.id}. Choose one of its current panels below.</p>}
    {choice && !page && <p role="status">The extension this panel showed ({choice.id}) is no longer in your extensions folder.</p>}
    <ExtensionsSettings chooseMarkdownFile={chooseMarkdownFile} collectionId={workspaceId} initialExtension={page?.id} onBackToCatalog={() => setChoice(undefined)} onOpenPanel={setChoice} onManageAccounts={() => runAction('settings.open', 'subscriptions')}/>
  </div>;
  const legacy = <RunningExtension key={`${extension.id}/${panel.id}`} extension={extension} panelId={panel.id} collections={collections} workspaceId={workspaceId} target={target} onShowPanel={onShowPanel} onClose={() => setChoice(undefined)} onManage={() => setChoice({ id: extension.id, panel: '' })} onSwitch={setChoice}/>;
  if (extension.id === 'disk-cleanup' && panel.id === 'main' && ['enabled', 'review'].includes(extension.state) && extension.grants.includes('scan:disk') && extension.approvedGrants.includes('scan:disk')) {
    return <DiskPanel legacy={extension.version.startsWith("3.") ? <p role="status">Update the Lazybox Runner to use Disk Cleanup.</p> : legacy} onManage={() => setChoice({ id: extension.id, panel: '' })}/>;
  }
  return legacy;
}

/** One running panel: its session, its frame and its bridge. */
function RunningExtension({ extension, panelId, collections, workspaceId, target, onShowPanel, onClose, onManage, onSwitch }: { extension: Extension; panelId: string; collections: Collection[]; workspaceId: string; target: ModuleProps['target']; onShowPanel?: ModuleProps['onShowPanel']; onClose(): void; onManage(): void; onSwitch(choice: Choice): void }) {
  const { api, connection, info } = useRunner();
  const sessionsRef = useRef(info?.sessions); sessionsRef.current = info?.sessions;
  const runner = useRunnerIdentity();
  const { value } = useExtensions();
  const { seen } = useSeen();
  const seenRef = useRef(seen); seenRef.current = seen;
  const [draft, setDraft] = useState<{ workspaceId: string; content: string }>();
  const current = useRef({ workspaceId, target, onShowPanel, runnerId: runner.id, runnerLabel: runner.label });
  current.current = { workspaceId, target, onShowPanel, runnerId: runner.id, runnerLabel: runner.label };
  const collectionsRef = useRef(collections); collectionsRef.current = collections;
  const frame = useRef<HTMLIFrameElement>(null);
  const [session, setSession] = useState<ExtensionPanelSession>();
  const [opening, setOpening] = useState('');
  const [notices, setNotices] = useState<Notice[]>([]);
  // Who opened the approval sheet: the person, from one of Lazybox's own buttons, or the panel (lazybox.access.review).
  const [reviewing, setReviewing] = useState<'' | 'person' | 'panel'>('');
  // The ask the person closed the sheet on when the panel had opened it: the panel does not raise it for that ask again.
  const declinedAsk = useRef('');
  const [confirmingClean, setConfirmingClean] = useState(false);
  const cleans = extension.id === 'disk-cleanup' && panelId === 'main' && extension.grants.includes('scan:disk') && extension.approvedGrants.includes('scan:disk');
  const runOwner = `${runner.id}/disk-cleanup`;
  const run = useExtensionRun(runOwner, api, cleans || extension.id === 'disk-cleanup' ? 'disk-cleanup' : '', cleanupCommands);
  const start = (command: ExtensionCommand) => void startExtensionRun(runOwner, workspaceId || collections.find(c => c.state === 'ready')?.id || '', command);
  const openRunInTerminal = ({ terminal }: ExtensionRun) => {
    if (!terminal) return;
    // Only once the Terminal panel is there: otherwise its output would show nowhere.
    if (onShowPanel?.('terminal', { collectionId: terminal.collectionId, sessionId: '', commandId: '' })) requestTerminal(terminal.collectionId, terminal.id);
  };
  const [stalled, setStalled] = useState(() => { const at = Number(storage()?.getItem(loadingKey(extension.id)) || 0); return at > 0 && Date.now() - at > 15_000; });
  const [reopen, setReopen] = useState(0);
  const panel = extension.panels.find(p => p.id === panelId) || extension.panels[0];
  const reminderRoot = useAttentionRoot();
  const runs = extension.state === 'enabled' || extension.state === 'review';
  const livePanel = useRef<ExtensionPanelSession | undefined>(undefined);
  useLayoutEffect(() => {
    livePanel.current = runs ? session : undefined;
    return () => { livePanel.current = undefined; };
  }, [runs, session]);
  // Wake panels on inbox transitions, never on each streamed token. Only
  // the panel credential can fetch the new rows via attention.list.
  const watchesAttention = runs && session?.grants.includes('read:attention') &&
    extension.grants.includes('read:attention') && extension.approvedGrants.includes('read:attention');
  const revision = useMemo(() => watchesAttention && info?.sessions
    ? attentionRevision(info.sessions, seen) : undefined, [watchesAttention, info?.sessions, seen]);
  useEffect(() => {
    if (revision === undefined || !session || session !== livePanel.current) return;
    frame.current?.contentWindow?.postMessage({ lazybox: 1, to: 'extension', message: { lazybox: 1, event: 'attention.changed' } }, '*');
  }, [revision, session]);
  const notify = (notice: Notice) => setNotices(list => [notice, ...list.filter(n => n.key !== notice.key)].slice(0, 3));
  // A session per panel, and a new one whenever its files or grants change (hot reload).
  useEffect(() => {
    if (!runs || stalled) { setSession(undefined); return; }
    const control = new AbortController();
    setOpening('');
    api.openExtensionPanel({ id: extension.id, panel: panel.id, origin: location.origin }, { signal: control.signal, timeoutMs: 8000 })
      .then(next => { if (!control.signal.aborted) setSession(next); })
      .catch(error => { if (!control.signal.aborted) setOpening(ConnectError.from(error).rawMessage); });
    return () => control.abort();
  }, [api, extension.id, panel.id, runs, extension.digest, extension.approvedGrants.join(), extension.grants.join(), stalled, reopen]);
  // The bridge: the Runner, called with this panel's credential alone.
  const client = useMemo<RunnerClient | undefined>(() => session ? createRunnerClient(connection.baseUrl, session.credential, connection.fetch) : undefined, [session?.credential, connection.baseUrl, connection.fetch]);
  const host = useMemo(() => {
    if (!session || !client) return undefined;
    const wait = async (id: string) => {
      const done = await client.waitUiRequest({ id, timeoutMs: 8000 });
      if (done.state === 'failed') throw new BridgeRefusal('failed', done.error || 'The window could not do that');
      return done;
    };
    const focused = () => {
      const { target: { sessionId, collectionId }, runnerId } = current.current;
      const stillFocused = () => livePanel.current === session && current.current.runnerId === runnerId &&
        current.current.target.sessionId === sessionId && current.current.target.collectionId === collectionId;
      return { sessionId, collectionId, stillFocused };
    };
    const focusedActivity = async () => {
      const { sessionId, collectionId, stillFocused } = focused();
      const activity = sessionId ? await client.listSubagentActivity({ sessionId }) : undefined;
      if (!stillFocused()) throw new BridgeRefusal('unavailable', 'The selected conversation changed');
      return { sessionId, collectionId, stillFocused, operations: activity?.operations || [], agents: activity?.agents || [], touches: activity?.touches || [], backgroundCommands: activity?.backgroundCommands || 0, mainStatus: activity?.mainStatus || '', truncated: activity?.truncated || false };
    };
    const showConversation = async (sessionId: string, collectionId?: string) =>
      wait((await client.postUiRequest({ kind: 'open', sessionId, collectionId })).id);
    const handlers: BridgeHandlers = {
      hello: async () => ({ protocol: BRIDGE_PROTOCOL, extension: { id: extension.id, name: extension.name || extension.id, version: extension.version }, panel: { id: panel.id, title: panel.title }, grants: session.grants, hosts: session.hosts, runnerLabel: current.current.runnerLabel, theme: themePayload() }),
      'access.review': async () => {
        const { ask, opens } = reviewRequest(extension, declinedAsk.current);
        if (opens) setReviewing(open => open || 'panel');
        else if (ask) notify({ key: 'access.review', tone: 'warn', review: true, text: `${extension.name || extension.id} asks for more access; you closed that request.` });
        return { shown: opens };
      },
      'workspaces.focused': async () => {
        const workspace = collectionsRef.current.find(value => value.id === current.current.workspaceId);
        return { workspace: workspace ? projectWorkspaces([workspace]).workspaces[0] : null };
      },
      'github.open': async params => {
        const url = githubPage(stringParam(params, 'url', 2048));
        if (!url) throw new BridgeRefusal('bad-request', 'Choose a GitHub issue, pull request or Actions run');
        await openInBrowser(url);
        return { shown: true };
      },
      'git.focused': async () => {
        const { collectionId, stillFocused } = focused();
        if (!collectionId) throw new BridgeRefusal('unavailable', 'Select a workspace');
        const result = await client.listWorkspaceGitSummaries({ collectionIds: [collectionId] });
        const workspace = result.workspaces.find(w => w.collectionId === collectionId);
        if (!workspace || !stillFocused()) throw new BridgeRefusal('unavailable', 'Workspace unavailable');
        return { workspaceId: collectionId, repositories: workspace.repositories.map(r => ({
          member: r.member, branch: r.branch, head: r.head, upstream: r.upstream, ahead: r.ahead, behind: r.behind,
          dirty: r.dirty, dirtyTruncated: r.dirtyTruncated, unavailable: !!r.error,
        })) };
      },
      'runtime.read': async params => {
        const runtime = await client.getWorkspaceRuntime({ collectionId: stringParam(params, 'workspaceId') });
        return {
          services: runtime.actions.map(action => ({ id: action.key, name: action.name, member: action.member, port: action.port,
            preview: !!action.url && action.runState?.state === 'running', state: action.runState?.state || 'idle', hasLog: !!action.runState?.commandId })),
          setups: runtime.setups.map(setup => ({ member: setup.member, pendingApproval: setup.pendingApproval, state: setup.runState?.state || 'idle',
            copied: setup.copiedFiles.length, missing: setup.missingFiles.length })),
        };
      },
      'runtime.show': async params => {
        const { workspaceId, onShowPanel } = current.current;
        if (!workspaceId || workspaceId !== stringParam(params, 'workspaceId') || !onShowPanel) throw new BridgeRefusal('bad-request', 'Choose the active workspace first');
        const target = stringParam(params, 'target');
        const runtime = await client.getWorkspaceRuntime({ collectionId: workspaceId });
        if (params.kind === 'preview' && runtime.actions.some(action => action.key === target && action.url && action.runState?.state === 'running')) {
          requestPreview(workspaceId, target);
          onShowPanel('preview');
        } else if (params.kind === 'setup' && runtime.setups.some(setup => setup.member === target)) {
          requestActionFocus(workspaceId, 'setup:' + target);
          onShowPanel('actions');
        } else if (runtime.actions.some(action => action.key === target &&
          (params.kind === 'service' || (params.kind === 'logs' && action.runState?.commandId)))) {
          requestActionFocus(workspaceId, target);
          onShowPanel('actions');
        } else throw new BridgeRefusal('bad-request', 'That runtime target is unavailable');
        return { shown: true };
      },
      'releases.list': async params => {
        const workspaceId = typeof params.workspaceId === 'string' ? stringParam(params, 'workspaceId') : undefined;
        const { items: all, truncated } = await client.listReleaseWatch({}, { timeoutMs: 40_000 });
        const items = workspaceId ? all.filter(item => item.workspaceIds.includes(workspaceId)) : all;
        return { items: items.slice(0, 100).map(({ id, repository, environment, reason, url }) => ({ id, repository, environment, reason, url })), truncated: truncated || items.length > 100 };
      },
      'pulls.list': async params => {
        const workspaceId = typeof params.workspaceId === 'string' ? stringParam(params, 'workspaceId') : undefined;
        const result = await client.listLinks(workspaceId ? { collectionId: workspaceId } : { all: true });
        const delivered = deliveredPulls(result.links);
        return { truncated: delivered.length > 100, pulls: delivered.slice(0, 100).map(pull => ({
          key: pull.key, title: pull.title, repository: pull.repository, number: pull.number, status: pull.status,
          workspaceId: pull.link.collectionId, conversationId: pull.link.conversationId, sessionId: pull.link.sessionId, url: pull.url, detail: pull.detail,
          checkUrl: pull.link.item?.pullRequest?.failingChecks?.[0]?.url || '',
          checks: pull.link.item?.pullRequest?.checks || '',
          failingChecks: (pull.link.item?.pullRequest?.failingChecks || []).map(check => ({
            name: check.name, url: githubPage(check.url) || (pull.url && githubPage(pull.url.split(/[?#]/)[0] + '/checks')) || '',
          })),
        })), error: result.trackingError };
      },
      'artifacts.list': async params => {
        const result = await client.listArtifacts({ collectionId: stringParam(params, 'workspaceId') });
        return { truncated: result.artifacts.length > 100, artifacts: result.artifacts.slice(0, 100).map(({ id, title, kind }) => ({ id, title, kind })) };
      },
      'artifacts.draft': async params => {
        const workspaceId = stringParam(params, 'workspaceId');
        if (workspaceId !== current.current.workspaceId) throw new BridgeRefusal('bad-request', 'Choose the active workspace first');
        const content = stringParam(params, 'content', 12_000);
        setDraft(existing => existing || { workspaceId, content });
        return { shown: true };
      },
      'mailbox.list': async () => {
        const { items, truncated } = await client.listMailbox({});
        return { items: items.map(({ id, repository, title, reason, url, updatedAt }) => ({ id, repository, title, reason, url, updatedAt })), truncated };
      },
      'workspaces.list': async () => projectWorkspaces((await client.listCollections({})).collections),
      'sessions.list': async params => {
        const limit = Math.min(100, Math.max(1, Number(params.limit) || 100));
        const workspaceId = typeof params.workspaceId === 'string' ? params.workspaceId : undefined;
        return projectConversations((await client.listHistory({ limit, ...(workspaceId ? { collectionId: workspaceId } : {}) })).sessions, collectionsRef.current, workspaceId, params.planOnly === true);
      },
      'subagents.focused': async () => {
        const { sessionId, collectionId, operations, agents, touches, backgroundCommands, mainStatus, truncated } = await focusedActivity();
        // Mirror the Runner's independent name and message approvals.
        const names = session.grants.includes('read:subagent-names');
        const messages = session.grants.includes('read:subagent-messages');
        const files = session.grants.includes('read:subagent-files');
        const activity = session.grants.includes('read:operations');
        return { sessionId, mainStatus, truncated, backgroundCommands,
          workspaceId: activity ? collectionId : '',
          operations: activity ? operations.map(op => ({ sequence: Number(op.sequence), at: Number(op.atUnixMillis),
            agentId: op.agentId, station: op.station, label: op.label, state: op.state, observation: op.observation })) : [],
          touches: files ? touches.map(t => ({ sequence: Number(t.sequence), path: t.path, agentId: t.agentId, kind: t.kind, at: Number(t.atUnixMillis) })) : [],
          agents: agents.map(a => ({ id: a.id, parentId: a.parentId, status: a.status,
          agentType: a.agentType, phase: a.phase, tool: a.tool, tokens: Number(a.tokens), toolUses: Number(a.toolUses),
          name: names ? a.name : '', brief: messages ? a.brief : '', detail: messages ? a.detail : '', outcome: messages ? a.outcome : '',
          startedAt: Number(a.startedAtUnixMillis), endedAt: Number(a.endedAtUnixMillis) })) };
      },
      'subagents.open': async params => {
        const agentId = stringParam(params, 'id');
        if (!session.grants.includes('read:subagents')) throw new BridgeRefusal('not-granted', 'This extension was not given read:subagents', 'read:subagents');
        const { sessionId, collectionId, agents, stillFocused } = await focusedActivity();
        if (!agents.some(agent => agent.id === agentId)) throw new BridgeRefusal('bad-request', 'That subagent is not in the selected conversation');
        const navigation = await showConversation(sessionId, collectionId);
        if (navigation.state !== 'done' || !stillFocused()) return { shown: false };
        // The extension can be disabled elsewhere while the window opens the conversation.
        const latest = await focusedActivity();
        const shown = stillFocused() && latest.agents.some(agent => agent.id === agentId) && openReportedSubagent({ api, sessionId, agentId });
        if (!shown && stillFocused()) showMenuNotice('No recorded transcript is available here. Check Background work in the conversation window.');
        return { shown };
      },
      'reminders.list': async () => listReminders(localStorage, reminderRoot, extension.id),
      'reminders.create': async params => createReminder(localStorage, reminderRoot, extension.id, stringParam(params, 'text', 240), params.due),
      'reminders.remove': async params => removeReminder(localStorage, reminderRoot, extension.id, stringParam(params, 'id', 64)),
      'attention.list': async params => {
        const offset = params.offset ?? 0;
        if (typeof offset !== 'number' || !Number.isSafeInteger(offset) || offset < 0 || offset > 0xffffffff) throw new BridgeRefusal('bad-request', 'Invalid history offset');
        const { sessions, hasMore } = await client.listHistory({ limit: 100, offset });
        return { ...projectAttention(sessions, collectionsRef.current, seenRef.current), hasMore };
      },
      'commands.list': async params => projectCommands((await client.listCommands({ sessionId: stringParam(params, 'sessionId') })).commands),
      'missions.board': async params => {
        const after = String(params.afterSequence ?? '0');
        if (!/^\d{1,20}$/.test(after) || BigInt(after) > 18446744073709551615n) throw new BridgeRefusal('bad-request', 'Invalid board cursor');
        const rows = await client.missionBoardRead({ missionId: stringParam(params,'missionId'), afterSequence: BigInt(after) });
        return { entries: rows.entries.map(p => ({sequence: String(p.sequence), replyTo: String(p.replyTo), actor:p.actor, recipient:p.recipient, text:p.text})) };
      },
      'missions.list': async () => projectPlannedMissions((await client.listPlannedMissions({})).missions, id => { const s = sessionsRef.current?.find(v => v.id === id); return s ? conversationName(s) : ''; }),
      'usage.read': async params => {
        const ids = typeof params.workspaceId === 'string' ? [params.workspaceId] : collectionsRef.current.filter(c => c.state !== 'deleted').map(c => c.id);
        const series = params.series === true;
        // Bound concurrent Runner reads without dropping workspaces from the totals.
        const reports = [];
        const signal = AbortSignal.timeout(25_000);
        for (let i = 0; i < ids.length; i += 4) {
          const batch = ids.slice(i, i + 4);
          reports.push(...await Promise.all(batch.map(async workspaceId => ({
            workspaceId, report: await client.getTelemetry({ workspace: workspaceId, series }, { signal }),
          }))));
        }
        return projectUsage(reports, collectionsRef.current, { series });
      },
      'conversations.show': async params => {
        const sessionId = stringParam(params, 'sessionId');
        const target = current.current.target;
        await showConversation(sessionId, target.sessionId === sessionId ? target.collectionId : undefined);
        return { shown: true };
      },
      'messages.send': async params => {
        const sessionId = stringParam(params, 'sessionId'), text = stringParam(params, 'text', bridgeLimits.messageChars);
        await client.apply({ sessionId, operationId: crypto.randomUUID(), operation: { case: 'message', value: { text } } });
        return { sent: true };
      },
      do: async params => {
        const action = stringParam(params, 'action', 80), argument = typeof params.argument === 'string' ? params.argument.slice(0, 200) : '';
        const done = await wait((await client.postUiRequest({ kind: 'do', actionId: action, argument })).id);
        return { done: true, detail: done.detail };
      },
    };
    const refusedAt = new Map<string, number>();
    return createBridgeHost({ grants: session.grants, handlers, onRefused: (refused: BridgeRefused) => {
      // Said once a minute per kind: a polling extension does not flood the panel.
      const k = `${refused.code}:${refused.grant || refused.method}`;
      if (Date.now() - (refusedAt.get(k) || 0) < 60_000) return;
      refusedAt.set(k, Date.now());
      if (refused.code === 'not-granted') notify({ key: k, tone: 'warn', review: true, text: `${extension.name || extension.id} asked to ${describeGrant(refused.grant || '').title.toLowerCase()}; you have not allowed it.` });
      else if (refused.code === 'refused') { notify({ key: k, tone: 'warn', text: 'Lazybox refused a request from this extension; reconnecting it.' }); setReopen(n => n + 1); }
      else notify({ key: k, tone: refused.code === 'rate-limited' ? 'warn' : 'info', text: refused.message });
    } });
  }, [session, client, api, reminderRoot, extension.id]);
  // Messages from the frame: only from this panel's own shell.
  useEffect(() => {
    if (!host || !session) return;
    let listening = true;
    // An iframe in an inactive dock tab still sees a visible document.
    const element = frame.current;
    let visible = !!element?.getClientRects().length;
    const visibility = new IntersectionObserver(entries => {
      const last = entries[entries.length - 1];
      if (!listening || !last || last.isIntersecting === visible) return;
      visible = last.isIntersecting;
      element?.contentWindow?.postMessage({ lazybox: 1, to: 'extension', message: { lazybox: 1, event: 'visibility', data: visible } }, '*');
    });
    if (element) visibility.observe(element);
    const receive = async (event: MessageEvent) => {
      const source = frame.current?.contentWindow;
      if (!source || event.source !== source) return;
      const data = event.data as { lazybox?: unknown; from?: unknown; event?: unknown; data?: Record<string, unknown>; message?: { event?: unknown; data?: Record<string, unknown> } };
      if (!data || data.lazybox !== 1) return;
      const post = (message: unknown) => {
        if (listening && frame.current?.contentWindow === source) source.postMessage({ lazybox: 1, to: 'extension', message }, '*');
      };
      if (data.from === 'shell') {
        if (data.event === 'blocked') notify({ key: 'left', tone: 'bad', text: `${extension.name || extension.id} tried to leave its panel for ${String(data.data?.uri || 'another page')}; it stays on its own pages.`, reload: true });
        return;
      }
      if (data.from !== 'extension' || !data.message || typeof data.message !== 'object') return;
      const message = data.message;
      if (message.event === 'blocked') { notify({ key: `blocked:${String(message.data?.uri)}`, tone: 'warn', text: `Blocked ${String(message.data?.directive || '').replace(/-src(-elem|-attr)?$/, '')} to ${String(message.data?.uri || 'an inline source')}: ${extension.hosts.length ? 'not one of the hosts you allowed' : 'this extension may not use the network'}.` }); return; }
      if (message.event === 'error') { notify({ key: 'error', tone: 'info', text: `Script error in the extension: ${String(message.data?.message || '').slice(0, 200)}` }); return; }
      const reply = await host(message);
      if (!reply) return;
      if ((message as { method?: unknown }).method === 'hello' && !reply.error) {
        // Resend on each handshake, including a reload of an inactive panel.
        post({ lazybox: 1, event: 'visibility', data: visible });
        // Loaded: it got far enough to say hello.
        setTimeout(() => storage()?.removeItem(loadingKey(extension.id)), 3000);
      }
      post(reply);
    };
    window.addEventListener('message', receive);
    const theme = subscribeAppearance(() => frame.current?.contentWindow?.postMessage({ lazybox: 1, to: 'extension', message: { lazybox: 1, event: 'theme', data: themePayload() } }, '*'));
    return () => { listening = false; visibility.disconnect(); window.removeEventListener('message', receive); theme(); };
  }, [host, session]);
  // A load in progress is recorded until it says hello, so a frozen window offers safe mode next time.
  useEffect(() => {
    if (!session) return;
    try { storage()?.setItem(loadingKey(extension.id), String(Date.now())); } catch { /* best effort */ }
    const clear = () => storage()?.removeItem(loadingKey(extension.id));
    window.addEventListener('pagehide', clear);
    return () => window.removeEventListener('pagehide', clear);
  }, [session?.url]);
  const others = (value?.extensions || []).filter(e => e.state === 'enabled' || e.state === 'review').flatMap(e => e.panels.map(p => ({ e, p })));
  const title = panel.title;
  const reload = () => frame.current?.contentWindow?.postMessage({ lazybox: 1, to: 'shell', command: 'reload' }, '*');
  // However it ended, a run may have changed what the page reports (free space): read it again.
  const lastRun = useRef(run);
  useEffect(() => {
    const before = lastRun.current; lastRun.current = run;
    if (run && before?.id === run.id && (before.state === 'running' || before.state === 'stopping') && !runActive(run)) reload();
  }, [run]);
  return <div className="extension-panel">
    <div className="extension-bar">
      <span className="extension-mark is-small" aria-hidden="true"><Icon name={panel.icon || 'puzzle'} size={13}/></span>
      <select aria-label="Extension panel" title="Show another extension" value={`${extension.id}/${panel.id}`} onChange={event => { const [id, p] = event.target.value.split('/'); if (id === '') onClose(); else onSwitch({ id, panel: p }); }}>
        {others.map(({ e, p }) => <option key={`${e.id}/${p.id}`} value={`${e.id}/${p.id}`}>{p.title}{e.panels.length > 1 ? ` · ${e.name}` : ''}</option>)}
        <option value="/">All extensions…</option>
      </select>
      {extension.state === 'review' && <button type="button" className="extension-chip tone-warn" onClick={() => setReviewing('person')}>Asks for more · Review</button>}
      <span className="extension-spacer"/>
      <button type="button" className="quiet" aria-label={`Manage ${extension.name || extension.id}`} title="Extension details" onClick={onManage}><Icon name="sliders" size={13}/></button>
      <button type="button" className="quiet" aria-label={`What ${extension.name || extension.id} may do`} title="What it may read and do" onClick={() => setReviewing('person')}><Icon name="shield" size={13}/></button>
      <button type="button" className="quiet" aria-label="Reload the extension" title="Reload" disabled={!session} onClick={reload}><Icon name="refresh" size={13}/></button>
    </div>
    {runs && cleans &&
      <div className="disk-cleanup-actions">
        <button type="button" className="primary" disabled={runActive(run)} onClick={() => start(reviewTargets)}>Review all targets…</button>
        <button type="button" className="quiet" disabled={runActive(run)} onClick={() => setConfirmingClean(true)}>Clean Go caches…</button>
        <p>Removing caches can interrupt active builds and tests.</p>
      </div>}
    {run && (runs && cleans || runActive(run)) && <ExtensionRunCard key={run.id} api={api} owner={runOwner} run={run} onOpenTerminal={onShowPanel && workspaceId === run.terminal?.collectionId ? openRunInTerminal : undefined}/>}
    {!runs ? <div className="extension-state"><Icon name="lock" size={18}/><p>{extension.name || extension.id}: {extensionStateLabel[extension.state]?.toLowerCase()}.</p>
        {extension.state === 'new' ? <button type="button" className="primary" onClick={() => setReviewing('person')}>Enable…</button> : <button type="button" onClick={() => runAction('settings.open', 'extensions')}>Open Settings → Extensions</button>}</div>
      : stalled ? <div className="extension-state" role="alert"><Icon name="alert" size={18}/><p>{extension.name || extension.id} did not finish loading last time; the window may have frozen.</p>
        <div className="extension-state-actions"><button type="button" className="primary" onClick={() => { storage()?.removeItem(loadingKey(extension.id)); setStalled(false); }}>Load it</button><button type="button" onClick={onClose}>Show something else</button></div></div>
      : opening ? <div className="extension-state" role="alert"><Icon name="alert" size={18}/><p>{opening}</p><button type="button" onClick={() => setReopen(n => n + 1)}>Try again</button></div>
      : session ? <iframe ref={frame} key={session.url} className="extension-frame" title={`${title} (extension)`} src={session.url} sandbox="allow-scripts" referrerPolicy="no-referrer"/>
      : <div className="extension-state" role="status"><p>Starting {title}…</p></div>}
    {notices.length > 0 && <ul className="extension-notices" aria-label="Extension notices">{notices.map(n => <li key={n.key} className={`extension-notice tone-${n.tone}`} role="status">
      <Icon name={n.tone === 'info' ? 'alert' : 'shield'} size={13}/><span>{n.text}</span>
      {n.review && <button type="button" onClick={() => setReviewing('person')}>Review access</button>}
      {n.reload && <button type="button" onClick={() => { reload(); setNotices(list => list.filter(x => x.key !== n.key)); }}>Reload</button>}
      <button type="button" className="quiet" aria-label="Dismiss" onClick={() => setNotices(list => list.filter(x => x.key !== n.key))}>×</button>
    </li>)}</ul>}
    {confirmingClean && <ConfirmDialog title="Clean Go caches?" subject={runner.label || undefined} confirm="Clean Go caches" working="Starting…"
      kept="Downloaded Go modules, your projects and caches of other tools are kept."
      warning="Go builds, tests and linters running on this Runner now, including your agents’, can fail. Run them again afterwards."
      onClose={() => setConfirmingClean(false)} onConfirm={() => { setConfirmingClean(false); start(cleanGoCaches); }}>
      Removes the Go build, golangci-lint, gopls, goimports and staticcheck caches. They are rebuilt when needed, so the next build and check are slower.
    </ConfirmDialog>}
    {reviewing && <ExtensionApprovalSheet extension={extension} onClose={() => { if (reviewing === 'panel') declinedAsk.current = reviewRequest(extension, '').ask; setReviewing(''); }}/>}
    {draft && <TrackArtifactDialog collectionId={draft.workspaceId} content={draft.content} source={{ kind: 'edit' }}
      onClose={() => setDraft(undefined)} onTracked={() => setDraft(undefined)}/>}

  </div>;
}

