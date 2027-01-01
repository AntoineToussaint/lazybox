import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { ConnectError } from '@lazybox/client-core';
import type { Profile, Session } from '@lazybox/protocol';
import type { ViewStateStore } from '@lazybox/platform';
import { useProviderAvailability } from './useProviderAvailability';
import { helpChoices } from './help-availability';
import { useRunner } from './RunnerContext';
import { DraggableDialog, DialogHeader } from './DraggableDialog';
import { readPreference, writePreference } from './view-state';
import { useRunnerSettings } from './RunnerSettings';
import { backAt, backWhen, comeback, bestChoice, isLimitState, limitHeadline, modelLimit, otherModelNote, profilesFor, resetTime, sessionLimit, subscriptionChoices, subscriptionDetail, subscriptionName, subscriptionReady, switchesItself, switchLabel, usageRefreshable, withConnectorNotes, type ConnectorListing, type SubscriptionChoice, runningSubagents, subagentsRunningText } from './subscription-model';
import { ConfirmDialog } from './ConfirmDialog';
import { Icon } from './Icons';
import { actionEnabled, runAction } from './actions';
import { bestOtherAgent, cardStatus, continuationChoices, groupByProvider, subscriptionGroups } from './subscription-groups';
import { agentTitle } from './providers';
import { ProviderGroups } from './SubscriptionGroups';
import { doubleClickTo } from './double-click';
import './subscription-switch.css';

/** What the Runner said, without the transport's error name and code. */
const failureText = (error: unknown) => ConnectError.from(error).rawMessage || String(error);

const askedKey = 'auto-switch-asked';
const waitKey = (session: string) => `subscription-wait:${session}`;
const providerName = (provider: string) => agentTitle(provider, [], 'this agent');

type Props = {
  session: Session;
  profiles: readonly Profile[];
  viewState?: ViewStateStore;
  /** The ⋯ menu's "Switch subscription…" dialog. */
  dialogOpen: boolean;
  onCloseDialog(): void;
  onSession(session: Session): void;
  onError(message: string): void;
  onOpenContinuation(id: string): void;
  /** Starts a new conversation on this subscription, in the same workspace, with this one's context. */
  onContinueElsewhere?(profileId: string): Promise<void>;
  /** Opens "Continue in another agent…" (ContinueElsewhereDialog). */
  onChooseElsewhere?(): void;
};

/**
 * Everything a conversation shows about its subscription: one card when a
 * limit stops it, and the "Switch subscription…" dialog. Switching is the
 * person's choice and continues the same conversation; a message sent
 * meanwhile is delivered once, after it. Switching by itself at a limit is an
 * extension's account policy (EXTENSIONS.md): only when one covers the
 * provider do "Always switch automatically" and its one-time question show.
 */
export function SubscriptionControls({ session, profiles, viewState, dialogOpen, onCloseDialog, onSession, onError, onContinueElsewhere, onChooseElsewhere, onOpenContinuation }: Props) {
  const { api, refresh } = useRunner();
  const [askEverywhere, setAskEverywhere] = useState(false);
  const provider = session.provider || profiles.find(p => p.id === session.profileId)?.provider || '';
  const { settings } = useRunnerSettings();
  const automatic = !!settings?.automaticSwitchingProviders.includes(provider);
  const limit = sessionLimit(session);
  // Continued in a new conversation (ContinueElsewhere): the Runner keeps the link, so every device offers it.
  // The limit card stays with it: a continuation that did not work out (its brief was refused, its agent
  // is out of capacity too, it was deleted) must not leave this conversation with nothing to do.
  const continuation = limit && session.continuedInSessionId;
  const send = async (profileId: string, always: boolean, stopSubagents = false) => {
    const result = await api.switchSubscription({ sessionId: session.id, profileId, enableRotation: always, stopSubagents });
    if (result.session) onSession(result.session);
    refresh();
    if (always && automatic && profileId !== session.profileId && !readPreference(viewState, askedKey)) setAskEverywhere(true);
  };
  // Switching to another subscription closes the agent's process, and its
  // running sub-agents with it: the person chooses first (SubagentsChoice).
  // Retrying on the current subscription keeps them.
  const running = runningSubagents(session);
  const [asking, setAsking] = useState<{ profileId: string; always: boolean }>();
  const [deferred, setDeferred] = useState<{ profileId: string; always: boolean }>();
  const switchTo = async (profileId: string, always: boolean) => {
    if (profileId !== session.profileId && running.length > 0) { setAsking({ profileId, always }); return; }
    await send(profileId, always);
  };
  // "Switch when they finish": once none runs, while the conversation is open.
  const finished = !!deferred && running.length === 0;
  useEffect(() => {
    if (!finished || !deferred) return;
    setDeferred(undefined);
    send(deferred.profileId, deferred.always).catch(error => onError(failureText(error)));
  }, [finished]);
  useEffect(() => { setAskEverywhere(false); setAsking(undefined); setDeferred(undefined); }, [session.id]);
  const targetName = (id: string) => subscriptionName(profiles.find(p => p.id === id), id);
  return <>
    {limit ? <LimitCard key={session.id} session={session} profiles={profiles} provider={provider} automatic={automatic} viewState={viewState} switchTo={switchTo} onError={onError} onContinueElsewhere={onContinueElsewhere} onChooseElsewhere={onChooseElsewhere}
      continued={continuation ? () => onOpenContinuation(continuation) : undefined}/>
      : askEverywhere ? <EverywherePrompt provider={provider} onAnswer={async everywhere => {
        try { writePreference(viewState, askedKey, '1'); } catch { /* asked again next time */ }
        setAskEverywhere(false);
        if (!everywhere) return;
        try { const result = await api.setSessionRotation({ sessionId: session.id, enabled: true, allSessions: true }); if (result.session) onSession(result.session); refresh(); }
        catch (error) { onError(failureText(error)); }
      }}/> : null}
    {deferred && running.length > 0 && <section className="limit-card is-waiting" aria-label="Switch waiting for sub-agents">
      <p className="limit-card-line"><strong>Switching to {targetName(deferred.profileId)} when the sub-agents finish.</strong> {subagentsRunningText(running.length)}.</p>
      <div className="limit-card-actions">
        <button type="button" onClick={() => { setDeferred(undefined); setAsking(deferred); }}>Switch now…</button>
        <button type="button" onClick={() => setDeferred(undefined)}>Don’t switch</button>
      </div>
    </section>}
    {dialogOpen && <SwitchDialog session={session} profiles={profiles} provider={provider} automatic={automatic} onClose={onCloseDialog} onSession={onSession} switchTo={switchTo}/>}
    {/* After the Switch subscription dialog has closed, so the focus it gives back does not leave this one. */}
    {asking && !dialogOpen && <SubagentsChoice running={running} target={targetName(asking.profileId)}
      onClose={() => setAsking(undefined)}
      onWait={() => { setDeferred(asking); setAsking(undefined); }}
      onStop={async () => { await send(asking.profileId, asking.always, true); setAsking(undefined); }}/>}
  </>;
}

/**
 * Switching closes the agent's process, and the sub-agents it still runs stop
 * with it: the new subscription's agent learns which, but not their work in
 * progress. The person waits for them, or stops them and switches now.
 */
function SubagentsChoice({ running, target, onClose, onWait, onStop }: { running: { id: string; name: string }[]; target: string; onClose(): void; onWait(): void; onStop(): Promise<void> }) {
  const shown = running.slice(0, 5);
  return <ConfirmDialog title={`${subagentsRunningText(running.length)}`} label="Sub-agents are running" subject={`Switch to ${target}`}
    confirm="Switch now and stop them" working={`Switching to ${target}…`} cancelLabel="Cancel" closeLabel="Cancel the switch"
    alternative={{ label: 'Switch when they finish', working: 'Waiting…', run: onWait }}
    details={<>
      <ul className="subagents-choice-list">{shown.map(agent => <li key={agent.id}>{agent.name}</li>)}{running.length > shown.length && <li>and {running.length - shown.length} more</li>}</ul>
      <p className="confirm-kept">The new subscription’s agent is told which sub-agents were stopped, so it can restart one if it is still needed.</p>
    </>}
    onClose={onClose} onConfirm={onStop}>
    Switching subscription restarts the agent on {target}. The sub-agents it is running stop with it, and their unfinished work stays as it is.
  </ConfirmDialog>;
}

/**
 * Subscriptions to choose from, in the one order (subscription-groups.ts): by
 * provider under a small header when there is more than one, the current one
 * first. Arrow keys move through every choice, across groups. Double-clicking
 * one that can be chosen does what the dialog's main button does with it.
 */
/**
 * The claude.ai connectors of each Claude subscription, read once while
 * connectors are on in Lazybox: a picker says before the switch which ones
 * the conversation would lose (withConnectorNotes).
 */
function useConnectorListings(provider: string): ConnectorListing[] | undefined {
  const { api } = useRunner();
  const { settings } = useRunnerSettings();
  const on = provider === 'claude' && !!settings?.claudeAiConnectors;
  const [listings, setListings] = useState<ConnectorListing[]>();
  useEffect(() => {
    if (!on) { setListings(undefined); return; }
    let live = true;
    api.getMcpCatalog({}, { timeoutMs: 15000 }).then(catalog => { if (live) setListings(catalog.connectorAccounts); }, () => {});
    return () => { live = false; };
  }, [api, on]);
  return listings;
}

function ChoiceList({ choices, value, onChange, onActivate, name, disabled, action }: { choices: SubscriptionChoice[]; value: string; onChange(id: string): void; onActivate(choice: SubscriptionChoice): void; name: string; disabled?: boolean; action?(choice: SubscriptionChoice): ReactNode }) {
  return <div className="subscription-choices" role="radiogroup" aria-label="Subscriptions">
    <ProviderGroups groups={groupByProvider(choices, choice => choice.provider)} className="subscription-choice-group">{items => items.map(choice => {
      const extra = action?.(choice);
      const off = disabled || choice.current || !choice.ready;
      const row = <label key={choice.id} className="subscription-choice" data-ready={choice.ready} data-current={choice.current || undefined}
        {...doubleClickTo(off ? undefined : () => onActivate(choice))}>
        <input type="radio" name={name} value={choice.id} checked={value === choice.id} disabled={off} onChange={() => onChange(choice.id)}/>
        <span className="subscription-choice-name">{choice.name}{choice.current && <small> · current</small>}</span>
        <small className="subscription-choice-detail">{choice.detail}</small>
      </label>;
      // A row's own action sits beside its radio, never inside the label (it would join the radio's name).
      return extra ? <div key={choice.id} className="subscription-choice-row">{row}{extra}</div> : row;
    })}</ProviderGroups>
  </div>;
}

/**
 * Usage as the provider reports it now (RefreshSubscription), two
 * subscriptions at a time; a newer report replaces what the list shows.
 */
function useUsageCheck(profiles: readonly Profile[]) {
  const { api, refresh } = useRunner();
  const [updated, setUpdated] = useState<Record<string, Profile>>({});
  const current = useMemo(() => profiles.map(profile => {
    const fresh = updated[profile.id];
    return fresh && (fresh.availability?.observedAtUnixMillis ?? 0n) >= (profile.availability?.observedAtUnixMillis ?? 0n) ? fresh : profile;
  }), [profiles, updated]);
  const adopt = (fresh: readonly Profile[]) => setUpdated(previous => {
    const next = { ...previous };
    for (const profile of fresh) next[profile.id] = profile;
    return next;
  });
  const check = async (targets: readonly Profile[]) => {
    let failures = 0;
    for (let index = 0; index < targets.length; index += 2) {
      const results = await Promise.allSettled(targets.slice(index, index + 2).map(profile =>
        api.refreshSubscription({ profileId: profile.id }, { timeoutMs: 30_000 })));
      adopt(results.flatMap(result => result.status === 'fulfilled' ? [result.value] : []));
      failures += results.filter(result => result.status === 'rejected').length;
    }
    refresh();
    if (failures) throw new Error('Some subscription usage could not be refreshed. The last reports are still shown.');
  };
  return { profiles: current, updated, adopt, check };
}

/** Opens the add-a-subscription sign-in from a list of them. A window without Settings has nowhere to open it. */
const canAddSubscription = () => actionEnabled('settings.open');
function AddSubscriptionButton({ disabled, onClose }: { disabled: boolean; onClose(): void }) {
  if (!canAddSubscription()) return null;
  return <button type="button" className="add-subscription" disabled={disabled} onClick={() => { onClose(); runAction('settings.open', 'add-subscription'); }}><Icon name="plus" size={13}/>Add subscription…</button>;
}

// Usage can be cached even after a sign-out. Apply the same provider veto to
// every destination, preserving usage details and older Runners' fallback.
function useAccountReadiness(provider: string, now: number) {
  const { api } = useRunner();
  const availability = useProviderAvailability();
  const checking = availability.checking || (!availability.report && !availability.error);
  const blocked = new Map(helpChoices(availability.report, provider, now)
    .filter(c => !c.usable).map(c => [c.profileId, c.detail]));
  const apply = (choice: SubscriptionChoice) => {
    const reason = blocked.get(choice.id);
    return choice.ready && reason ? { ...choice, ready: false, detail: reason } : choice;
  };
  // The card or picker may have been open for hours. Check the exact account
  // at handoff time, without silently redirecting the brief to a new default.
  const verify = async (id: string) => {
    if (!availability.report) return; // Explicit picker on a legacy or restricted Runner.
    const previous = helpChoices(availability.report, provider).find(c => c.profileId === id);
    if (!previous) return; // The report only covers Claude and Codex.
    const report = await api.getProviderAvailability({ refresh: true });
    const account = helpChoices(report, provider).find(c => c.profileId === id);
    if (!account?.usable) {
      await availability.refresh();
      throw new Error(`${previous.name} · ${account?.detail || 'Account unavailable'}. Choose another account. Nothing was sent.`);
    }
  };
  return { ...availability, checking, blocked, apply, verify };
}

/**
 * Every subscription and how it stands. A ready one is a choice: the agent's
 * own switches this conversation to it; another agent's continues in a new
 * conversation with this one's context (ContinueElsewhere).
 */
function SubscriptionStatusDialog({ readiness, profiles, provider, currentId, currentLimit, now, busy: cardBusy, onSwitch, onContinueElsewhere, onClose }: { readiness: ReturnType<typeof useAccountReadiness>; profiles: readonly Profile[]; provider: string; currentId: string; currentLimit?: string; now: number; /** The card's own action in flight: nothing here starts meanwhile. */ busy: string; onSwitch(id: string): Promise<void>; onContinueElsewhere?(id: string): Promise<void>; onClose(): void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  useEffect(() => { dialog.current?.showModal(); }, []);
  const [picked, setPicked] = useState<{ id: string; pending: string }>(), [error, setError] = useState('');
  const busy = picked?.id || cardBusy;
  const pick = async (id: string, pending: string, work: () => Promise<void>) => {
    if (busy) return;
    setPicked({ id, pending }); setError('');
    try { await work(); onClose(); } catch (e) { setError(failureText(e)); setPicked(undefined); }
  };
  return <DraggableDialog ref={dialog} className="switch-subscription-dialog" aria-label="All subscriptions" onCancel={event => { if (picked) event.preventDefault(); else onClose(); }}>
    <DialogHeader><h2>All subscriptions</h2><button type="button" disabled={!!picked} onClick={onClose} aria-label="Close subscription status">×</button></DialogHeader>
    {onContinueElsewhere && <p>Switch keeps this chat. Starting a new conversation sends its context, including tool results and your draft, to the selected account.</p>}
    <ProviderGroups groups={subscriptionGroups(profiles, { currentId, now })}>{items => <ul className="subscription-status-list">{items.map(profile => {
      const status = cardStatus(profile, comeback(profile, now));
      const name = subscriptionName(profile, profile.id);
      const current = profile.id === currentId;
      const reason = readiness.blocked.get(profile.id);
      const detail = current && currentLimit || reason || (status === 'Not checked' ? status : subscriptionDetail(profile, now));
      const own = profile.provider === provider;
      const action = current || reason || !subscriptionReady(profile, now) || status === 'Not checked' ? undefined
        : own ? { label: 'Switch', title: `Continue this conversation on ${name}`, pending: `Switching to ${name}…`, run: () => onSwitch(profile.id) }
        : onContinueElsewhere ? { label: `New ${agentTitle(profile.provider, profiles)} conversation`, title: `Continue in a new ${agentTitle(profile.provider, profiles)} conversation on ${name}, with this one's context`, pending: `Sending context to ${agentTitle(profile.provider, profiles)}…`, run: () => onContinueElsewhere(profile.id) }
        : undefined;
      const body = <><span className="subscription-status-name">{name}{current && <small> · current</small>}</span><small className="subscription-status-detail">{picked?.id === profile.id ? picked.pending : detail}</small></>;
      return <li key={profile.id}>{action
        ? <button type="button" className="subscription-status-row" title={action.title} disabled={!!busy || readiness.checking} onClick={() => void pick(profile.id, action.pending, action.run)}>{body}<span className="subscription-status-action">{action.label}</span></button>
        : <div className="subscription-status-row" data-current={current || undefined}>{body}</div>}</li>;
    })}</ul>}</ProviderGroups>
    {!profiles.length && <p>No subscriptions reported.</p>}
    {error && <p className="settings-error" role="alert">{error}</p>}
    <footer><AddSubscriptionButton disabled={!!busy} onClose={onClose}/><button type="button" data-autofocus disabled={!!picked} onClick={onClose}>Close</button></footer>
  </DraggableDialog>;
}

function LimitCard({ session, profiles, provider, automatic, viewState, switchTo, onError, onContinueElsewhere, onChooseElsewhere, continued }: Pick<Props, 'session' | 'profiles' | 'viewState' | 'onError' | 'onContinueElsewhere' | 'onChooseElsewhere'> & { provider: string; automatic: boolean; switchTo(id: string, always: boolean): Promise<void>; /** Opens the conversation this one was continued in, when it was. */ continued?(): void }) {
  const usage = useUsageCheck(profiles);
  const { updated } = usage;
  const currentProfiles = useMemo(() => profilesFor(session, usage.profiles), [session, usage.profiles]);
  const [showStatus, setShowStatus] = useState(false);
  const currentProfile = currentProfiles.find(profile => profile.id === session.profileId);
  const checkedCurrent = updated[session.profileId] && currentProfile;
  const [now, setNow] = useState(Date.now);
  const readiness = useAccountReadiness(provider, now);
  const currentReady = !readiness.blocked.has(session.profileId) && !!checkedCurrent && checkedCurrent.availability?.state === 'available' && subscriptionReady(checkedCurrent, Date.now());
  const targets = profiles.filter(profile => profile.provider === provider && usageRefreshable(profile));
  const limit = sessionLimit(session) as Exclude<ReturnType<typeof sessionLimit>, ''>;
  useEffect(() => { const timer = setInterval(() => setNow(Date.now()), 15000); return () => clearInterval(timer); }, []);
  const listings = useConnectorListings(provider);
  const choices = useMemo(() => withConnectorNotes(subscriptionChoices(currentProfiles, provider, session.profileId, now), session.profileId, listings), [currentProfiles, provider, session.profileId, now, listings]);
  const others = choices.filter(c => !c.current && c.ready && !readiness.blocked.has(c.id));
  const [choice, setChoice] = useState('');
  const selected = choice ? others.find(c => c.id === choice) : others[0];
  // No other account of this agent is ready: one click continues in a new conversation with another agent.
  const elsewhere = !others.length && !currentReady && !readiness.error && onContinueElsewhere ? bestOtherAgent(continuationChoices(currentProfiles, session.profileId, now).map(readiness.apply), provider) : undefined;
  // A pool only switches while an account policy covers the provider.
  const rotating = switchesItself(session, automatic ? [provider] : [], provider);
  const [always, setAlways] = useState(true);
  const [busy, setBusy] = useState('');
  const current = subscriptionName(profiles.find(p => p.id === session.profileId), session.profileId);
  // At one model's limit, that limit's reset, or the whole subscription's when it is limited too and later.
  const stoppedModel = modelLimit(session), currentBack = comeback(checkedCurrent || undefined, now);
  const reportedReset = !stoppedModel ? checkedCurrent?.availability?.resetAt || session.account?.resetAt
    : BigInt(Math.max(Number(session.account?.resetAt || 0n), 'resetAt' in currentBack ? currentBack.resetAt : 0, isLimitState(checkedCurrent?.availability?.state) ? Number(checkedCurrent?.availability?.resetAt || 0n) : 0));
  const resetAt = Number(reportedReset || 0n) * 1000;
  const reset = resetTime(reportedReset, now);
  const waitable = (limit === 'exhausted' || limit === 'throttled') && !!reset;
  const [waiting, setWaiting] = useState(() => { try { return Number(readPreference(viewState, waitKey(session.id)) || 0) === resetAt && resetAt > 0; } catch { return false; } });
  const act = async (label: string, work: () => Promise<void>) => {
    if (busy) return;
    setBusy(label); onError('');
    try { await work(); } catch (error) { onError(failureText(error)); } finally { setBusy(''); }
  };
  // act() for the status dialog: it shows the failure itself, so the error comes back to it.
  const guarded = async (label: string, work: () => Promise<void>) => {
    if (busy) throw new Error('Another subscription action is in progress.');
    setBusy(label); onError('');
    try { await work(); } finally { setBusy(''); }
  };
  const forgetWait = () => { try { writePreference(viewState, waitKey(session.id), ''); } catch { /* nothing kept */ } };
  const checkUsage = async () => { try { await usage.check(targets); } finally { await readiness.refresh(); } };
  const refreshButton = <button type="button" disabled={!!busy} onClick={() => void act('refresh', checkUsage)}>
    {busy === 'refresh' ? 'Refreshing…' : 'Refresh'}
  </button>;
  const continueOnCurrent = currentReady && !readiness.checking && <button type="button" className="primary" disabled={!!busy}
    onClick={() => void act('retry', async () => { forgetWait(); setWaiting(false); await switchTo(session.profileId, false); })}>
    {busy === 'retry' ? 'Continuing…' : `Continue on ${current}`}
  </button>;
  // Waiting resumes on its own at the reset while the conversation is open (or
  // the next time it is opened): the same request continues, once.
  const resumed = useRef(false);
  useEffect(() => {
    if (!waiting || resumed.current || !resetAt) return;
    const resume = () => { if (resumed.current) return; resumed.current = true; forgetWait(); void act('resume', () => switchTo(session.profileId, false)).finally(() => setWaiting(false)); };
    const delay = resetAt + 2000 - Date.now();
    if (delay <= 0) { resume(); return; }
    const timer = setTimeout(resume, Math.min(delay, 2 ** 31 - 1));
    return () => clearTimeout(timer);
  }, [waiting, resetAt]);
  const headline = currentReady ? `${current} is available again` : limitHeadline(current, limit, reportedReset, now, stoppedModel?.model);
  const switchNow = (to: SubscriptionChoice) => { setChoice(to.id); void act('switch', async () => { forgetWait(); await switchTo(to.id, automatic && always && !rotating); }); };
  const continueWith = selected && !readiness.checking && <button type="button" className="primary" disabled={!!busy} onClick={() => switchNow(selected)}>{busy === 'switch' ? `Switching to ${selected.name}…` : switchLabel(selected.name)}</button>;
  const elsewhereAgent = elsewhere && agentTitle(elsewhere.provider, profiles);
  const sendContext = onContinueElsewhere && (async (id: string) => {
    await readiness.verify(id);
    forgetWait(); setWaiting(false);
    await onContinueElsewhere(id);
  });
  const continueElsewhere = <>
    {elsewhere && !readiness.checking && sendContext &&
      <button type="button" className="primary" disabled={!!busy} onClick={() => void act('elsewhere', () => sendContext(elsewhere.id))}>
        {busy === 'elsewhere' ? `Sending context to ${elsewhereAgent}…` : `Continue in a new ${elsewhereAgent} conversation`}
        <span className="handoff-account">{elsewhere.name}</span>
      </button>}
    {onChooseElsewhere && <button type="button" aria-haspopup="dialog" disabled={!!busy} onClick={onChooseElsewhere}>Continue in another agent…</button>}
  </>;
  // The work went on in a new conversation; everything else stays possible here, should that one not do.
  const continuedNote = continued && <p className="limit-card-note limit-card-continued">This conversation was continued in a new one. <button type="button" className="text-button" onClick={continued}>Open continued conversation</button> If that one cannot go on, continue here or start another.</p>;
  // At one model's own limit, another model continues now (the Runner lifts the limit for it).
  // Only where the model can change mid-conversation (the Runner refuses /model otherwise).
  const otherModel = stoppedModel && session.capabilities?.liveModel && <p className="limit-card-note limit-card-model">{otherModelNote(stoppedModel.model, session.queued)}</p>;
  const queued = session.queued > 0 && <p className="limit-card-note">Your {session.queued === 1 ? 'message is' : `${session.queued} messages are`} saved and will be sent once, when the conversation continues.</p>;
  const currentLimit = !checkedCurrent && !isLimitState(currentProfile?.availability?.state) ? headline : undefined;
  const statusControl = <>
    <button type="button" aria-haspopup="dialog" onClick={() => setShowStatus(true)}>Show all subscriptions</button>
    {showStatus && <SubscriptionStatusDialog readiness={readiness} profiles={currentProfiles} provider={provider} currentId={session.profileId} currentLimit={currentLimit} now={now} onClose={() => setShowStatus(false)}
      busy={busy}
      // The card's own Switch, in every respect: one action at a time, and its "Always switch automatically".
      onSwitch={id => guarded('switch', async () => { forgetWait(); setWaiting(false); await switchTo(id, automatic && always && !rotating); })}
      onContinueElsewhere={sendContext && !readiness.error ? id => guarded('elsewhere', () => sendContext(id)) : undefined}/>}
  </>;
  if (waiting && !currentReady) return <section className="limit-card is-waiting" aria-label="Subscription limit" data-limit={limit}>
    <p className="limit-card-line"><strong>Waiting for {current}: {backWhen(reportedReset, now)}.</strong> The conversation continues on its own then.</p>
    {continuedNote}
    {otherModel}
    {queued}
    <div className="limit-card-actions">{continueWith}{continueElsewhere}{refreshButton}{statusControl}<button type="button" disabled={!!busy} onClick={() => { forgetWait(); setWaiting(false); }}>Don’t wait</button></div>
  </section>;
  return <section className="limit-card" aria-label="Subscription limit" data-limit={limit}>
    <h3>{headline}</h3>
    {continuedNote}
    {readiness.error && <p role="status">Couldn’t verify sign-in. Showing saved usage.</p>}
    {readiness.checking ? <p role="status">Checking accounts…</p> : currentReady ? <p>Continue the interrupted request on this subscription.</p> : choice && !selected && others.length ? <p role="alert">That account is unavailable. Choose another account.</p> : selected ? <p>Continue this conversation on {others.length > 1 ? 'another subscription' : selected.name}. The interrupted request picks up where it stopped.</p>
      : <p>No other {providerName(provider)} subscription is available right now. {elsewhere ? `Send the chat, tool results, queued messages and draft to ${elsewhereAgent} in this workspace.` : `Add another subscription in Settings → Subscriptions${onChooseElsewhere ? ', or continue in another agent' : ''}.`}</p>}
    {!currentReady && otherModel}
    {!currentReady && (others.length > 1 || (others.length === 1 && !selected) ? <ChoiceList choices={others} value={selected?.id || ''} onChange={setChoice} onActivate={switchNow} name={`limit-${session.id}`} disabled={!!busy || readiness.checking}/> : selected && <p className="limit-card-detail">{selected.name} · {selected.detail}</p>)}
    {queued}
    <div className="limit-card-actions">
      {continueOnCurrent}
      {!currentReady && continueWith}
      {continueElsewhere}
      {refreshButton}
      {statusControl}
      {!currentReady && (waitable ? <button type="button" disabled={!!busy} onClick={() => { try { writePreference(viewState, waitKey(session.id), String(resetAt)); } catch { /* waits while open */ } resumed.current = false; setWaiting(true); }}>Wait for reset</button>
        : limit === 'throttled' || limit === 'exhausted' ? <button type="button" disabled={!!busy} onClick={() => void act('retry', () => switchTo(session.profileId, false))}>{busy === 'retry' ? 'Trying again…' : `Try again on ${current}`}</button> : null)}
    </div>
    {!currentReady && others.length > 0 && automatic && !rotating && <label className="limit-card-auto"><input type="checkbox" checked={always} disabled={!!busy} onChange={event => setAlways(event.target.checked)}/>Always switch automatically</label>}
  </section>;
}

/**
 * "Continue in another agent…": a new conversation in the same workspace, on
 * any other subscription of any agent, that starts from this one's context
 * (continuation-prompt.ts). The files are shared, so the work's state carries
 * over; this conversation stays as it is.
 */
export function ContinueElsewhereDialog({ session, profiles, onClose, onContinue, draft = false }: { draft?: boolean; session: Session; profiles: readonly Profile[]; onClose(): void; onContinue(profileId: string): Promise<void> }) {
  const dialog = useRef<HTMLDialogElement>(null);
  useEffect(() => { dialog.current?.showModal(); }, []);
  const usage = useUsageCheck(profiles);
  const now = Date.now();
  const provider = session.provider || profiles.find(p => p.id === session.profileId)?.provider || '';
  // A closed thread can have a changed account binding. A fresh conversation
  // can use today's configuration, even when this is the only subscription.
  const availability = useAccountReadiness(provider, now);
  const choices = continuationChoices(usage.profiles, session.closed ? '' : session.profileId, now)
    .map(availability.apply).sort((a, b) => Number(b.ready) - Number(a.ready));
  // Never silently redirect a person's selection after a refresh.
  const [choice, setChoice] = useState('');
  const original = draft && choices.find(c => c.id === session.profileId && c.ready);
  const target = choice ? choices.find(c => c.id === choice && c.ready)
    : original || bestOtherAgent(choices, provider) || choices.find(c => c.ready);
  const title = draft ? 'Recover as draft' : session.closed ? 'Continue with context' : 'Continue in another agent';
  const [busy, setBusy] = useState(false), [error, setError] = useState('');
  const targets = usage.profiles.filter(usageRefreshable);
  const [refreshing, setChecking] = useState(false);
  const checking = refreshing || availability.checking;
  const agent = target ? agentTitle(target.provider, profiles) : '';
  const go = async (to = target) => {
    if (!to?.ready || busy || checking) return;
    setChoice(to.id); setBusy(true); setError('');
    try {
      await availability.verify(to.id);
      await onContinue(to.id);
      onClose();
    } catch (e) { setError(failureText(e)); setBusy(false); }
  };
  return <DraggableDialog ref={dialog} className="switch-subscription-dialog" aria-labelledby="continue-elsewhere-title" onCancel={event => { if (busy) event.preventDefault(); else onClose(); }}>
    <DialogHeader><h2 id="continue-elsewhere-title">{title}</h2><span className="switch-subscription-tools">
      <button type="button" className={checking ? 'is-refreshing' : undefined} aria-label="Refresh usage" title="Refresh usage" aria-busy={checking || undefined} disabled={busy || checking}
        onClick={() => { setChecking(true); setError(''); void usage.check(targets).finally(() => availability.refresh()).catch(e => setError(failureText(e))).finally(() => setChecking(false)); }}><Icon name="refresh" size={15}/></button>
      <button type="button" disabled={busy} aria-label={`Close ${title.toLowerCase()}`} onClick={onClose}>×</button>
    </span></DialogHeader>
    {draft ? <p>Open saved messages in a new chat with <strong>Ask for approval</strong>. Nothing is sent until you review and send the draft. Long histories are shortened.</p>
      : <p>Start a new chat in this workspace. The selected account receives the messages, tool results, queued requests and your draft. The original chat stays intact.</p>}
    {checking && <p role="status">Checking accounts…</p>}
    {availability.error && <p role="status">Couldn’t verify sign-in. Showing saved usage.</p>}
    {!checking && !target && choices.length > 0 && <p role="alert">{choice && choices.some(c => c.ready)
      ? 'That account is unavailable. Choose another account.'
      : 'No accounts are ready. Check the reasons below, then refresh or add an account.'}</p>}
    {session.busy && !sessionLimit(session) && <p className="limit-card-note">This conversation is still working. Stop it first, so two agents do not edit the same files.</p>}
    {choices.length > 0 ? <ChoiceList choices={choices} value={target?.id || ''} onChange={setChoice} onActivate={to => void go(to)} name={`elsewhere-${session.id}`} disabled={busy || checking}/>
      : <p className="limit-card-detail">No other subscription is signed in. {canAddSubscription() ? 'Add one to continue.' : 'Add one in Settings → Subscriptions, in the main window.'}</p>}
    {error && <p className="settings-error" role="alert">{error}</p>}
    <footer>
      {target && !checking && <div className="handoff-destination">{draft ? 'Open draft with' : 'Send context to'} <strong>{agent} · {target.name}</strong></div>}
      <AddSubscriptionButton disabled={busy} onClose={onClose}/>
      <button disabled={busy} onClick={onClose}>Cancel</button>
      <button className="primary" disabled={busy || checking || !target} onClick={() => void go()}>
        {draft ? busy ? 'Opening…' : 'Open draft' : busy && target ? `Sending context to ${agent}…` : target ? `Continue in ${agent}` : 'Continue'}
      </button>
    </footer>
  </DraggableDialog>;
}

function EverywherePrompt({ provider, onAnswer }: { provider: string; onAnswer(everywhere: boolean): void }) {
  return <section className="limit-card is-question" aria-label="Automatic switching">
    <p className="limit-card-line">This conversation now switches subscription by itself at a limit. Do the same for every {providerName(provider)} conversation?</p>
    <div className="limit-card-actions"><button type="button" className="primary" onClick={() => onAnswer(true)}>Every conversation</button><button type="button" onClick={() => onAnswer(false)}>Just this one</button></div>
  </section>;
}

function SwitchDialog({ session, profiles, provider, automatic, onClose, onSession, switchTo }: { session: Session; profiles: readonly Profile[]; provider: string; automatic: boolean; onClose(): void; onSession(session: Session): void; switchTo(id: string, always: boolean): Promise<void> }) {
  const { api, refresh } = useRunner();
  const dialog = useRef<HTMLDialogElement>(null);
  useEffect(() => { dialog.current?.showModal(); }, []);
  const usage = useUsageCheck(profiles);
  // Where the conversation is now comes first, then where it can go (subscriptionChoices).
  const now = Date.now();
  // One out of the model this conversation was refused at says so and is never the default, but the person may still pick it.
  const stoppedModel = modelLimit(session);
  const readiness = useAccountReadiness(provider, now);
  const able = subscriptionChoices(profilesFor(session, usage.profiles), provider, session.profileId, now).map(readiness.apply).filter(c => c.ready);
  const listings = useConnectorListings(provider);
  const choices = withConnectorNotes(subscriptionChoices(usage.profiles, provider, session.profileId, now)
    .map(readiness.apply)
    .map(c => stoppedModel && c.ready && !able.some(a => a.id === c.id) ? { ...c, detail: `${c.detail} · ${stoppedModel.model} limit reached` } : c), session.profileId, listings);
  const others = choices.filter(c => !c.current);
  const best = bestChoice(able) || bestChoice(choices);
  const [choice, setChoice] = useState('');
  const target = choice ? others.find(c => c.id === choice && c.ready) : best;
  const [busy, setBusy] = useState(false), [error, setError] = useState('');
  const go = async (to = target) => {
    if (!to?.ready || busy || pending || readiness.checking) return;
    setChoice(to.id); setBusy(true); setError('');
    try { await switchTo(to.id, false); onClose(); } catch (e) { setError(failureText(e)); setBusy(false); }
  };
  // A usage check or a cleared limit in flight: 'refresh', or the subscription being marked.
  const [pending, setPending] = useState('');
  const [confirming, setConfirming] = useState('');
  const targets = usage.profiles.filter(profile => profile.provider === provider && usageRefreshable(profile));
  const work = async (label: string, task: () => Promise<void>) => {
    if (pending) return;
    setPending(label); setError('');
    try { await task(); } catch (e) { setError(failureText(e)); } finally { setPending(''); }
  };
  const markAvailable = (row: SubscriptionChoice) => work(row.id, async () => {
    setConfirming('');
    usage.adopt([await api.clearSubscriptionLimit({ profileId: row.id })]);
    refresh(); await readiness.refresh();
  });
  // Shown at once; put back if the Runner refuses.
  const [rotating, setRotating] = useState(switchesItself(session, automatic ? [provider] : [], provider));
  const toggle = async (enabled: boolean) => {
    setBusy(true); setError(''); setRotating(enabled);
    try { const result = await api.setSessionRotation({ sessionId: session.id, enabled }); if (result.session) onSession(result.session); refresh(); }
    catch (e) { setRotating(!enabled); setError(failureText(e)); } finally { setBusy(false); }
  };
  // "Mark available" clears a recorded limit: at once when its reset has passed, after a word when it has not.
  const rowAction = (row: SubscriptionChoice) => {
    if (!row.clear) return null;
    const label = `Mark ${row.name} available`;
    if (confirming === row.id) {
      const back = backAt(row.resetAt, now);
      return <div className="subscription-choice-confirm" role="group" aria-label={`Confirm: ${label}`}
        onKeyDown={event => { if (event.key === 'Escape') { event.preventDefault(); event.stopPropagation(); setConfirming(''); } }}>
        <p>Its last report says it is limited{back ? `, ${back}` : ''}. Lazybox will offer it until the provider says otherwise.</p>
        <button type="button" className="primary" autoFocus disabled={!!pending} onClick={() => void markAvailable(row)}>Mark available</button>
        <button type="button" onClick={() => setConfirming('')}>Keep limit</button>
      </div>;
    }
    return <button type="button" className="subscription-choice-action" aria-label={row.clear === 'confirm' ? `${label}…` : label} title={row.clear === 'confirm' ? 'Clear this limit before its reset' : 'Its reset has passed: clear the stale limit'}
      disabled={busy || !!pending} onClick={() => row.clear === 'direct' ? void markAvailable(row) : setConfirming(row.id)}>
      {pending === row.id ? 'Marking…' : row.clear === 'confirm' ? 'Mark available…' : 'Mark available'}
    </button>;
  };
  return <DraggableDialog ref={dialog} className="switch-subscription-dialog" aria-labelledby="switch-subscription-title" onCancel={event => { if (busy) event.preventDefault(); else onClose(); }}>
    <DialogHeader><h2 id="switch-subscription-title">Switch subscription</h2><span className="switch-subscription-tools">
      {targets.length > 0 && <button type="button" className={pending === 'refresh' ? 'is-refreshing' : undefined} aria-label="Refresh usage" title="Refresh usage" aria-busy={pending === 'refresh' || undefined} disabled={busy || !!pending} onClick={() => void work('refresh', async () => { try { await usage.check(targets); } finally { await readiness.refresh(); } })}><Icon name="refresh" size={15}/></button>}
      <button type="button" disabled={busy} aria-label="Close switch subscription" onClick={onClose}>×</button>
    </span></DialogHeader>
    <p>The conversation continues on the subscription you choose, with everything so far. {session.busy ? 'The current turn moves with it.' : session.fault === 'model_required' && session.queued > 0 ? 'Your held message is sent there at once.' : 'Your next message goes to the new subscription.'}</p>
    {(choices.length > 1 || choices.some(c => c.clear)) && <ChoiceList choices={choices} value={target?.id || ''} onChange={setChoice} onActivate={to => void go(to)} name={`switch-${session.id}`} disabled={busy || !!pending || readiness.checking} action={rowAction}/>}
    {choice && !target && !readiness.checking && <p role="alert">That account is unavailable. Choose another account.</p>}
    {choices.length <= 1 && <p className="limit-card-detail">No other {providerName(provider)} subscription is signed in. {canAddSubscription() ? 'Add one to continue.' : 'Add one in Settings → Subscriptions, in the main window.'}</p>}
    {automatic ? <label className="limit-card-auto"><input type="checkbox" checked={rotating} disabled={busy || (!rotating && others.every(c => profiles.find(p => p.id === c.id)?.isolation !== 'environment'))} onChange={event => void toggle(event.target.checked)}/>Switch automatically when a subscription reaches its limit</label>
      : others.length > 0 && <p className="limit-card-note">Lazybox switches only when you ask. Switching by itself at a limit is an extension: Settings → Extensions.</p>}
    {error && <p className="settings-error" role="alert">{error}</p>}
    <footer><AddSubscriptionButton disabled={busy} onClose={onClose}/><button disabled={busy} onClick={onClose}>Cancel</button><button className="primary" data-autofocus disabled={busy || !!pending || readiness.checking || !target} onClick={() => void go()}>{busy && target ? `Switching to ${target.name}…` : target ? switchLabel(target.name) : 'Switch'}</button></footer>
  </DraggableDialog>;
}
