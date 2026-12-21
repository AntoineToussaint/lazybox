import type { ViewStateStore } from '@lazybox/platform';
import { conversationDefaults } from './view-state';
import { showConversation } from './review-client';
import { decisionSubject, deliveryBlocker, factoryProgress, handoffDraft, planChanges, scopeCatalog, scopeSuggestions } from './factory-model';
import { missionOperation } from './mission-operation';
import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react';
import { Code, ConnectError } from '@lazybox/client-core';
import type { Collection, MissionBoardEntry, PlannedMission, PlannedActionRequest } from '@lazybox/protocol';
import { useRunner } from './RunnerContext';
import { showToast } from './toasts';
import { FactoryScopeChat } from './FactoryScopeChat';
import { ChatPanel } from './AgentWindow';
import { ItemPicker } from './WorkItems';
import type { Item } from '@lazybox/protocol';
import { forgetStarts, useRepositoryStarts } from './StartFrom';
import { RepositoryStartChooser, startFromKey } from './RepositoryStartChooser';
import { useRepositoryCatalog } from './repository-catalog';
import { plannedStarts } from './start-from-model';
import { deliveryRequirement, type MissionPlanDocument } from './mission-plan';
import { CouncilSeats, MissionPolicyPicker } from './MissionPolicyPicker';

type Draft = {
  requireMerged: NonNullable<MissionPlanDocument['requireMerged']>;
  goal: string;
  sourceCollectionId: string;
  profileId: string;
  consultantProfileId: string;
  deliveryReview: boolean;
  cap: string;
  permission: string;
  supervised: boolean;
  deliverable: string;
  model: string;
  consultantModel: string;
  /** Repositories chosen as New workspace chooses them (catalog identities), and the branch each starts from. */
  repositories: string[];
  starts: Record<string, string>;
  policyDigest: string;
  origin?: Pick<Item, 'ref' | 'title' | 'kind' | 'url' | 'closingReference'>;
};
const emptyDraft: Draft = {
  requireMerged: [],
  goal: '',
  sourceCollectionId: '',
  profileId: '',
  consultantProfileId: '',
  deliveryReview: false,
  cap: '5',
  permission: 'ask',
  supervised: true,
  deliverable: 'local',
  model: '',
  consultantModel: '',
  repositories: [],
  starts: {},
  policyDigest: '',
};
type Action = Partial<
  Pick<
    PlannedActionRequest,
    | 'taskId'
    | 'subjectId'
    | 'manifestDigest'
    | 'criterion'
    | 'verifierDigest'
    | 'spendCapMicrousd'
    | 'artifactId'
    | 'artifactVersion'
    | 'policyContent'
  >
>;

export function usePlannedCatalog() {
  const { api } = useRunner();
  const [missions, setMissions] = useState<PlannedMission[]>([]);
  const [error, setError] = useState('');
  const [loaded, setLoaded] = useState(false);
  const issued = useRef(0);
  const applied = useRef(0);
  const refresh = useCallback(
    async (signal?: AbortSignal) => {
      const ticket = ++issued.current;
      const { missions } = await api.listPlannedMissions({}, { signal });
      if (!signal?.aborted && ticket > applied.current) {
        applied.current = ticket;
        setError('');
        setLoaded(true);
        setMissions((previous) =>
          missions.map((m) => previous.find((p) => p.id === m.id && p.generation > m.generation) || m),
        );
      }
    },
    [api],
  );
  useEffect(() => {
    const ctrl = new AbortController();
    const read = () => {
      void refresh(ctrl.signal).catch((e) => {
        if (!ctrl.signal.aborted) setError(ConnectError.from(e).rawMessage);
      });
    };
    read();
    const timer = setInterval(read, 3000);
    return () => {
      ctrl.abort();
      clearInterval(timer);
    };
  }, [refresh]);
  return { missions, refresh, error, loaded };
}

export function PlannedMissions({
  collections,
  viewState,
  onBack,
  initialMission = '',
  launch,
  catalog,
}: {
  collections: Collection[];
  viewState?: ViewStateStore;
  onBack?(): void;
  initialMission?: string;
  launch?: { title: string; brief: string; sourceCollectionId: string; onBusy(value: boolean): void };
  catalog: ReturnType<typeof usePlannedCatalog>;
}) {
  const { missions, refresh } = catalog;
  const { api, info } = useRunner();
  const runner = info?.runnerId;
  const [selected, setSelected] = useState(initialMission);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [draft, setDraft] = useState(() => launch ? { ...emptyDraft, goal: launch.title,
    sourceCollectionId: launch.sourceCollectionId } : emptyDraft);
  const [pickIssue, setPickIssue] = useState(false);
  // The repositories and where each starts: New workspace's chooser.
  const { catalog: repositoryCatalog } = useRepositoryCatalog(api);
  const [startInfo, setStartInfo] = useRepositoryStarts(api, draft.repositories);
  const [startPicker, setStartPicker] = useState<string>();
  const [saved, setSaved] = useState<{ slot: string; revision: string; newProject: boolean }>();
  const [dismissedGoal, setDismissedGoal] = useState<string>();
  const picker = useRef<HTMLFieldSetElement>(null);
  const [choosing, setChoosing] = useState(false);
  const [guided, setGuided] = useState(false);
  const uncertainSave = useRef<{
    input: Parameters<typeof api.saveFactoryDraft>[0];
    draft: Draft;
    profileId: string;
  } | undefined>(undefined);
  const [pending, setPending] = useState('');
  const [scope, setScope] = useState<{ id: string; choices: ReturnType<typeof scopeCatalog>['choices'] }>();
  const scopeLifetime = useRef<AbortController | undefined>(undefined);
  useEffect(() => {
    setScope(undefined);
    setBusy(false);
    return () => {
      scopeLifetime.current?.abort();
      scopeLifetime.current = undefined;
    };
  }, [api, runner, launch?.brief]);
  useEffect(() => {
    if (!runner || initialMission) return;
    const ctrl = new AbortController();
    void (async () => {
      const slot = launch ? 'roadmap-' + Array.from(new Uint8Array(await crypto.subtle.digest('SHA-256',
        new TextEncoder().encode(launch.brief)))).join('-') : 'direct';
      const { revision, request, confirmed } = await api.getFactoryDraft({ slot }, { signal: ctrl.signal });
      if (ctrl.signal.aborted) return;
      uncertainSave.current = undefined;
      setSaved({ slot, revision, newProject: confirmed });
      if (!request || confirmed) return;
      const { members, spendCapMicrousd, supervised, goal, requestKey, title, $typeName, $unknown, ...rest } = request;
      // A stored audit ceiling describes the report, not the user's choice for edits.
      const restoredAudit = request.deliverable === 'report' && (members.length > 0 || !!request.sourceCollectionId);
      setDraft({ ...emptyDraft, ...rest, permission: restoredAudit ? emptyDraft.permission : request.permission,
        goal: launch ? goal.slice(0, -launch.brief.length - 2) : goal,
        supervised: supervised ?? true, cap: String(Number(spendCapMicrousd) / 1e6),
        repositories: members.map(m => m.identity), starts: Object.fromEntries(members.map(m => [m.identity, m.branch])) });
      setChoosing(true);
      setGuided(!members.length && !request.sourceCollectionId);
    })().catch(e => { if (!ctrl.signal.aborted) setError(ConnectError.from(e).rawMessage); });
    return () => ctrl.abort();
  }, [api, runner, initialMission, launch?.brief]);
  const run = async (fn: () => Promise<void>) => {
    if (busy) return;
    setBusy(true);
    launch?.onBusy(true);
    setError('');
    try {
      await fn();
      await refresh();
    } catch (e) {
      setError(ConnectError.from(e).rawMessage);
    } finally {
      setBusy(false);
      launch?.onBusy(false);
    }
  };
  const names = Object.fromEntries((repositoryCatalog?.entries || []).map(e => [e.identity, e.name]));
  const starts = plannedStarts(draft.repositories, names, draft.starts);
  const memberNames = draft.sourceCollectionId
    ? collections.find(c => c.id === draft.sourceCollectionId)?.members.flatMap(m => m.spec?.name ? [m.spec.name] : []) || []
    : starts.map(m => m.key);
  const goal = launch ? draft.goal + '\n\n' + launch.brief : draft.goal;
  const tooLarge = new TextEncoder().encode(goal).length > 65536;
  const profiles = info?.profiles || [];
  const defaults = conversationDefaults(viewState, info);
  const preferred = profiles.filter(p => p.provider === defaults.provider);
  const missingConsultant = draft.consultantProfileId && !profiles.some(p => p.id === draft.consultantProfileId && ['claude', 'codex'].includes(p.provider));
  const coordinator = draft.profileId ? profiles.find(p => p.id === draft.profileId)
    : profiles.find(p => p.id === defaults.profile)
    ?? preferred.find(p => p.managed) ?? preferred[0] ?? profiles.find(p => p.managed) ?? profiles[0];
  const needsRepository = draft.deliverable !== 'report' && !draft.sourceCollectionId && !starts.length;
  const audit = draft.deliverable === 'report' && !!(starts.length || draft.sourceCollectionId);
  const suggestions = guided && !draft.sourceCollectionId && dismissedGoal !== draft.goal
    ? scopeSuggestions(draft.goal, repositoryCatalog?.entries ?? [], collections)
      .filter(r => !draft.repositories.includes(r.identity)).slice(0, 6)
    : [];
  const askAboutScope = async () => {
    if (!coordinator || !repositoryCatalog || !draft.goal.trim() || scopeLifetime.current) return;
    // Put likely candidates first in case the catalog exceeds the context limit.
    const ranked = new Set(scopeSuggestions(draft.goal, repositoryCatalog.entries, collections));
    const catalog = scopeCatalog([...ranked, ...repositoryCatalog.entries.filter(entry => !ranked.has(entry))]);
    if (!catalog.choices.length) return;
    const controller = new AbortController();
    scopeLifetime.current = controller;
    setBusy(true);
    setError('');
    try {
      const { session } = await api.openAssistant({
        profileId: coordinator.id, purpose: 'planning', context: catalog.context,
        options: { model: draft.model, noRotation: true },
      });
      if (!session?.id) throw new Error('The Runner did not return a planning assistant.');
      const end = () => {
        void api.closeSession({ sessionId: session.id }).catch(error => {
          showToast({ tone: 'failed', title: 'Could not end repository chat', body: ConnectError.from(error).rawMessage });
        });
      };
      if (controller.signal.aborted) { end(); return; }
      controller.signal.addEventListener('abort', end, { once: true });
      if (session.collectionId || session.purpose !== 'planning' || session.profileId !== coordinator.id) {
        throw new Error('The planning assistant did not match the selected account or scope.');
      }
      setScope({ id: session.id, choices: catalog.choices });
      await api.apply({ sessionId: session.id, operationId: crypto.randomUUID(),
        operation: { case: 'message', value: { text: draft.goal, attachments: [] } },
      }, { signal: AbortSignal.any([controller.signal, AbortSignal.timeout(30000)]) });
    } catch (e) {
      if (controller.signal.aborted) return;
      controller.abort();
      scopeLifetime.current = undefined;
      setScope(undefined);
      setError('Could not start repository chat. Your goal is still here. ' + ConnectError.from(e).rawMessage);
    } finally {
      if (scopeLifetime.current === controller || !scopeLifetime.current) setBusy(false);
    }
  };
  const create = (e: FormEvent) => {
    e.preventDefault();
    if (!saved || !draft.goal.trim() || tooLarge || (!needsRepository && (!coordinator || missingConsultant))) return;
    // The Runner limits titles to 128 UTF-8 bytes. Keep the complete goal in the brief.
    const encoder = new TextEncoder();
    let title = '';
    for (const char of draft.goal.trim().split('\n', 1)[0]) {
      if (encoder.encode(title + char).length > 128) break;
      title += char;
    }
    void run(async () => {
      const { repositories, starts: _starts, cap, ...fields } = draft;
      const { slot } = saved;
      let revision = pending;
      if (!revision) {
        const profileId = coordinator?.id || draft.profileId;
        const prior = uncertainSave.current;
        const unchanged = prior && prior.draft === draft && prior.profileId === profileId;
        let base = saved;
        if (prior && !unchanged) {
          // Don't resurrect an unsaved draft. If the slot advanced, only an
          // exact replay can prove it was our write, not another window's.
          const current = await api.getFactoryDraft({ slot });
          if (current.revision !== saved.revision) {
            const recovered = await api.saveFactoryDraft(prior.input);
            base = { slot, revision: recovered.revision, newProject: false };
            setSaved(base);
          }
        }
        const input = unchanged ? prior.input : {
          slot, expectedRevision: base.revision, newProject: base.newProject,
          request: { ...fields, requestKey: crypto.randomUUID(), title, goal, profileId,
            permission: audit ? 'read-only' : draft.permission, members: starts,
            spendCapMicrousd: BigInt(Math.round(Number(cap) * 1000000)) },
        };
        uncertainSave.current = { input, draft, profileId };
        const result = await api.saveFactoryDraft(input).catch(error => {
          const code = ConnectError.from(error).code;
          if ([Code.InvalidArgument, Code.FailedPrecondition, Code.Aborted, Code.PermissionDenied].includes(code)) {
            uncertainSave.current = undefined;
          }
          throw error;
        });
        uncertainSave.current = undefined;
        revision = result.revision;
        setSaved({ slot, revision, newProject: false });
      }
      if (needsRepository) {
        setGuided(true);
        setChoosing(true);
        return;
      }
      // Retry lost confirmation replies with the same Runner creation identity.
      setPending(revision);
      const m = await api.confirmFactoryDraft({ slot, revision });
      forgetStarts(api, repositories);
      setSelected(m.id);
    });
  };
  const update = (fields: Partial<Draft>) => {
    setPending('');
    setDraft(d => ({ ...d, ...fields }));
  };
  const current = missions.find((m) => m.id === selected);
  return (
    <section className="missions-panel" aria-label="Factory project">
      <header className="missions-header">
        {onBack && <button type="button" onClick={onBack}>Back to Factory</button>}
        <strong>{current?.title || 'New project'}</strong>
        <span className="factory-stage">Experimental</span>
      </header>
      <div className="missions-body">
        {(error || catalog.error) && (
          <p role="alert" className="missions-error">
            {error || catalog.error}
          </p>
        )}
        {current ? (
          <PlannedDetail key={current.id} mission={current} run={run} busy={busy} />
        ) : scope ? (
          <FactoryScopeChat sessionId={scope.id} choices={scope.choices} entries={repositoryCatalog?.entries ?? []}
            viewState={viewState} onFinish={repositories => {
              scopeLifetime.current?.abort();
              scopeLifetime.current = undefined;
              setScope(undefined);
              setBusy(false);
              if (repositories.length) update({ repositories });
              else {
                setDismissedGoal(draft.goal);
                requestAnimationFrame(() => picker.current?.querySelector<HTMLInputElement>('input[type="search"]')?.focus());
              }
            }} />
        ) : selected ? (
          <p role="status">Opening the confirmed project… <button disabled={busy} onClick={() => void refresh().catch(e => setError(ConnectError.from(e).rawMessage))}>Refresh</button></p>
        ) : (
          <>
            <form className="mission-form" onSubmit={create} inert={busy}>
              <label className="factory-goal">
                What do you want to achieve?
                <textarea autoFocus required rows={4} value={draft.goal} disabled={busy} readOnly={!saved}
                  placeholder="Describe the result you want. The coordinator will break it into tasks for your approval."
                  onChange={(e) => update({ goal: e.target.value })} />
              </label>
              {launch && <details open><summary>Pinned roadmap brief</summary><pre>{launch.brief}</pre></details>}
              {draft.sourceCollectionId && <p>Workspace · {collections.find(c => c.id === draft.sourceCollectionId)?.name}
                {' '}<button type="button" onClick={() => { setChoosing(true); update({ sourceCollectionId: '', requireMerged: [] }); }}>Choose repositories</button>
              </p>}
              {guided && !draft.sourceCollectionId && <section className="factory-guidance" aria-label="Choose project scope">
                <strong>Which repositories should I use?</strong>
                {needsRepository && coordinator && !!repositoryCatalog?.entries.length && (
                  <div className="factory-scope-offer">
                    <button className="primary" type="button" disabled={!draft.goal.trim() || tooLarge} onClick={() => void askAboutScope()}>Help me choose in chat</button>
                    <small>Send your goal and catalog names, descriptions and topics to {coordinator.label || coordinator.id} for read-only advice. Uses your subscription outside the project cap.</small>
                  </div>
                )}
                <p>Coordinator chat starts after you confirm with Start planning.</p>
                {repositoryCatalog && needsRepository && !suggestions.length && dismissedGoal !== draft.goal &&
                  <p>No matching repositories. Search below or choose Research without repositories for a report.</p>}
                {suggestions.map(r =>
                  <button type="button" key={r.identity} onClick={() => update({ repositories: [...draft.repositories, r.identity] })}>
                    Add {r.name} · {r.identity}
                  </button>)}
                {suggestions.length > 0 && <button type="button" onClick={() => {
                  setDismissedGoal(draft.goal);
                  picker.current?.querySelector<HTMLInputElement>('input[type="search"]')?.focus();
                }}>None of these</button>}
                {draft.deliverable !== 'report' && <button type="button" onClick={() => update({ deliverable: 'report', requireMerged: [] })}>
                  {starts.length ? 'Audit these repositories' : 'Research without repositories'}
                </button>}
              </section>}
              {!draft.sourceCollectionId && !choosing && <button type="button" onClick={() => setChoosing(true)}>Choose repositories</button>}
              {!draft.sourceCollectionId && choosing && (
                <fieldset
                  ref={picker} className="mission-repositories"
                  onKeyDownCapture={(e) => {
                    // ⌥B: where the focused (else the first) repository starts, as in New workspace.
                    startFromKey(e, draft.repositories, setStartPicker);
                  }}
                  onKeyDown={(e) => {
                    // Enter in the repository search filters; it does not create the mission.
                    if (e.key === 'Enter' && (e.target as HTMLElement).matches('input[type="search"]')) e.preventDefault();
                  }}
                >
                  <legend>Start from repositories</legend>
                  <RepositoryStartChooser
                    autoFocus={false}
                    disabled={busy}
                    selected={new Set(draft.repositories)}
                    onSelected={(value) => {
                      const repositories = [...value];
                      const previous = new Map(starts.map(m => [m.identity, m.key]));
                      const retained = plannedStarts(repositories, names, draft.starts).filter(m => previous.get(m.identity) === m.key);
                      update({
                        repositories, ...(audit && !repositories.length ? { deliverable: 'local' as const } : {}), requireMerged: draft.requireMerged.filter(g => retained.some(m => m.key === g.member)),
                        starts: Object.fromEntries(Object.entries(draft.starts).filter(([id]) => value.has(id))),
                      });
                    }}
                    starts={draft.starts}
                    onStart={(identity, branch) => update({ starts: { ...draft.starts, [identity]: branch } })}
                    startInfo={startInfo}
                    onStartInfo={setStartInfo}
                    startPicker={startPicker}
                    onStartPicker={setStartPicker}
                  />
                </fieldset>
              )}
              {!!(starts.length || draft.sourceCollectionId) && draft.deliverable !== 'pull-requests' && (
                <label className="factory-audit"><input type="checkbox" checked={audit}
                  onChange={e => update({ deliverable: e.target.checked ? 'report' : 'local', requireMerged: [] })}/>
                  Read-only audit · deliver a report</label>
              )}
              {audit && <p className="mission-muted">Agents read files at pinned commits without repository worktrees. Source content goes to the selected provider. Network access is not isolated.</p>}
              <details className="factory-options">
                <summary>Advanced settings</summary>
                <div>
                  <label>
                    Delivery
                    <select
                      value={draft.deliverable}
                      onChange={(e) =>
                        update({
                          deliverable: e.target.value, requireMerged: [],
                        })
                      }
                    >
                      <option value="local">Local manifest</option>
                      <option value="report">Attested report</option>
                      <option value="pull-requests">Pull request per changed member</option>
                    </select>
                  </label>
                  {draft.origin ? (
                    <p>
                      {draft.origin.title}{' '}
                      <button type="button" onClick={() => update({ origin: undefined })}>
                        Remove issue
                      </button>
                    </p>
                  ) : (
                    <button type="button" onClick={() => setPickIssue((v) => !v)}>
                      From an issue…
                    </button>
                  )}
                  {pickIssue && (
                    <ItemPicker
                      onClose={() => setPickIssue(false)}
                      onPick={(item) => {
                        update({
                          origin: {
                            ref: item.ref,
                            title: item.title,
                            kind: item.kind,
                            url: item.url,
                            closingReference: item.closingReference,
                          },
                        });
                        setPickIssue(false);
                      }}
                    />
                  )}
                  <label>
                      Baseline workspace
                      <select
                        value={draft.sourceCollectionId}
                        onChange={(e) => update({ sourceCollectionId: e.target.value, repositories: [], starts: {}, requireMerged: [] })}
                      >
                        <option value="">Choose workspace</option>
                        {collections
                          .filter((c) => c.state === 'ready' && c.members.length > 0)
                          .map((c) => (
                            <option key={c.id} value={c.id}>
                              {c.name}
                            </option>
                          ))}
                      </select>
                    </label>
                  {draft.deliverable === 'pull-requests' && memberNames.length > 0 &&
                    <fieldset className="factory-checks">
                      <legend>Verify delivery on GitHub</legend>
                      <p>Passing CI is required. Select changed repositories that must also merge. Optional release and deployment checks use the merge commit.</p>
                      {memberNames.map(member => {
                        const gate = draft.requireMerged.find(g => g.member === member);
                        const others = draft.requireMerged.filter(g => g.member !== member);
                        return <section key={member}>
                          <label><input type="checkbox" checked={!!gate} onChange={e =>
                            update({ requireMerged: e.target.checked ? [...others, { member }] : others })}/>
                            Require merge for {member}</label>
                          {gate && <>
                            <label>Release tag for {member}<input placeholder="v1.2.3" value={gate.releaseTag || ''}
                              onChange={e => update({ requireMerged: [...others, { ...gate, releaseTag: e.target.value }] })}/></label>
                            <label>Deployment environment for {member}<input placeholder="production" value={gate.environment || ''}
                              onChange={e => update({ requireMerged: [...others, { ...gate, environment: e.target.value }] })}/></label>
                          </>}
                        </section>;
                      })}
                    </fieldset>}
                  <label>
                    Coordinator model
                    <input
                      value={draft.model}
                      placeholder="Provider default"
                      onChange={(e) => update({ model: e.target.value })}
                    />
                  </label>
                  <label>
                    Coordinator
                    <select
                      aria-label="Coordinator"
                      required
                      value={coordinator?.id || ''}
                      onChange={(e) => update({ profileId: e.target.value })}
                    >
                      {!coordinator && <option value="">Choose a coordinator</option>}
                      {profiles.map((p) => (
                        <option value={p.id} key={p.id}>
                          {p.label || p.id}
                        </option>
                      ))}
                    </select>
                  </label>
                  <label>
                    Consultant
                    <select
                      value={draft.consultantProfileId}
                      onChange={(e) =>
                        update({
                          consultantProfileId: e.target.value,
                          deliveryReview: !!e.target.value && draft.deliveryReview,
                        })
                      }
                    >
                      {missingConsultant && <option disabled value={draft.consultantProfileId}>Unavailable · {draft.consultantProfileId}</option>}
                      <option value="">No consultant</option>
                      {profiles
                        .filter((p) => ['claude', 'codex'].includes(p.provider))
                        .map((p) => (
                          <option key={p.id} value={p.id}>
                            {p.label || p.id}
                          </option>
                        ))}
                    </select>
                  </label>
                  {draft.consultantProfileId && (
                    <label>
                      Consultant model
                      <input
                        value={draft.consultantModel}
                        placeholder="Provider default"
                        onChange={(e) => update({ consultantModel: e.target.value })}
                      />
                    </label>
                  )}
                  {draft.consultantProfileId && (
                    <label>
                      <input
                        type="checkbox"
                        checked={draft.deliveryReview}
                        onChange={(e) => update({ deliveryReview: e.target.checked })}
                      />
                      Review the delivery candidate
                    </label>
                  )}
                  <label>
                    Permission ceiling
                    <select disabled={audit} value={audit ? 'read-only' : draft.permission} onChange={(e) => update({ permission: e.target.value })}>
                      <option value="read-only">Read only</option>
                      <option value="ask">Ask before changes</option>
                      <option value="yolo">Full access</option>
                    </select>
                  </label>
                  <label>
                    <input
                      type="checkbox"
                      checked={draft.supervised}
                      onChange={(e) => update({ supervised: e.target.checked })}
                    />
                    Supervise idle work and allow two disjoint workers
                  </label>
                  <label>
                    Spend cap (USD)
                    <input
                      type="number"
                      required
                      min="0.01"
                      step="0.01"
                      value={draft.cap}
                      onChange={(e) => update({ cap: e.target.value })}
                    />
                  </label>
                  <MissionPolicyPicker
                    value={draft.policyDigest}
                    onChange={(policyDigest) => update({ policyDigest })}
                  />
                </div>
              </details>
              {!coordinator && info && <p role="alert">{draft.profileId
                ? 'Coordinator ' + draft.profileId + ' is unavailable. Choose another in Advanced settings.'
                : 'Connect an agent account to start planning.'}</p>}
              {missingConsultant && <p role="alert">Consultant {draft.consultantProfileId} is unavailable. Update Advanced settings.</p>}
              {tooLarge && <p role="alert">The goal and roadmap exceed 64 KiB. Shorten the goal or select fewer milestones.</p>}
              <div className="mission-form-actions">
                <small>{coordinator?.label || coordinator?.id} · {draft.deliverable === 'local' ? 'Local changes' : draft.deliverable === 'report' ? 'Report' : 'Pull requests'} · ${draft.cap} cap</small>
                <button className="primary" disabled={busy || !saved || ((!coordinator || !!missingConsultant) && !needsRepository) || tooLarge || (guided && needsRepository) || !draft.goal.trim()}>
                  {busy ? 'Working…' : needsRepository ? 'Continue' : 'Start planning'}
                </button>
              </div>
            </form>
          </>
        )}
      </div>
    </section>
  );
}

function AcceptanceCriterion({ criterion }: { criterion: MissionPlanDocument['doneWhen'][number] }) {
  const { text, check, signoff } = criterion;
  return <div className="factory-criterion">
    <span>{text}</span>
    {signoff && <small>Sign-off · {signoff}</small>}
    {check && <>
      <code>{JSON.stringify(check.argv)}</code>
      <small>{check.member} · {check.timeout} · Inputs {check.inputs.join(', ')}</small>
    </>}
  </div>;
}

function PlannedDetail({
  mission: m,
  run,
  busy,
}: {
  mission: PlannedMission;
  run(fn: () => Promise<void>): Promise<void>;
  busy: boolean;
}) {
  const { api } = useRunner();
  const [recipient, setRecipient] = useState('all'),
    [reply, setReply] = useState(0n);
  const [tab, setTab] = useState((m.status === 'preparing' || m.status === 'planning') && !m.proposedPlan && !m.approvedPlan && !m.held ? 'Coordinator' : 'Plan');
  const [note, setNote] = useState(''),
    [message, setMessage] = useState('');
  const [report, setReport] = useState(''),
    [reportVersion, setReportVersion] = useState('1');
  const [artifact, setArtifact] = useState(''),
    [version, setVersion] = useState('1');
  const [exceptions, setExceptions] = useState<Record<string, string>>({});
  const [board, setBoard] = useState<MissionBoardEntry[]>([]);
  const [boardError, setBoardError] = useState('');
  useEffect(() => {
    if (tab !== 'Board') return;
    const ctrl = new AbortController();
    const load = async () => {
      let afterSequence = 0n;
      const rows: MissionBoardEntry[] = [];
      while (!ctrl.signal.aborted) {
        const { entries } = await api.missionBoardRead(
          { missionId: m.id, afterSequence },
          { signal: ctrl.signal },
        );
        rows.push(...entries);
        if (entries.length < 100) break;
        afterSequence = entries[entries.length - 1].sequence;
      }
      if (!ctrl.signal.aborted) {
        setBoard(rows);
        setBoardError('');
      }
    };
    void load().catch((e) => {
      if (!ctrl.signal.aborted) setBoardError(ConnectError.from(e).rawMessage);
    });
    return () => ctrl.abort();
  }, [api, m.id, m.generation, tab]);
  const act = (action: string, fields?: Action) =>
    void run(async () => {
      await missionOperation(m, 'actOnPlannedMission', { action, note, exceptions, ...fields }, (req) =>
        api.actOnPlannedMission(req),
      );
      if (['finish', 'accept', 'publish', 'approve-verifier'].includes(action)) setNote('');
    });
  const decision = (approve: boolean) =>
    void run(async () => {
      await missionOperation(
        m,
        'decideMissionPlan',
        { digest: m.proposedPlan!.digest, approve, note, exceptions },
        (req) => api.decideMissionPlan(req),
      );
      setNote('');
      setExceptions({});
    });
  const pin = m.proposedPlan || m.approvedPlan;
  const { approved, proposed, rows: tasks, count, status, blocker } = factoryProgress(m);
  const blockerHeading = useRef<HTMLHeadingElement>(null);
  const jumpToBlocker = () => {
    const heading = blockerHeading.current;
    heading?.focus({ preventScroll: true });
    heading?.scrollIntoView({ block: 'center', behavior: 'instant' });
  };
  const pendingJump = useRef(false);
  useEffect(() => {
    if (tab === 'Tasks' && pendingJump.current) {
      pendingJump.current = false;
      jumpToBlocker();
    }
  }, [tab]);
  const plan = m.proposedPlan ? proposed : approved;
  const blocked = m.blockedActions ?? {};
  const [milestone, setMilestone] = useState('');
  const roadmapRows = m.proposedPlan ? plan?.tasks ?? [] : tasks;
  const milestones = [...new Set(roadmapRows.map(t => t.milestone).filter((name): name is string => !!name))];
  useEffect(() => { setMilestone(''); setFilter(''); }, [pin?.digest]);
  const [filter, setFilter] = useState('');
  const changes = proposed && approved ? planChanges(approved, proposed) : [];
  const finishBlock = (id: string) => blocked['finish/' + id] || (!note.trim() && blocked['note/' + id]);
  const subject = decisionSubject(m);
  const [previousSubject, setPreviousSubject] = useState(subject);
  if (subject !== previousSubject) {
    setPreviousSubject(subject);
    setNote('');
    setExceptions({});
    setReport('');
    setReportVersion('1');
  }
  const deliveryBlock = deliveryBlocker(m, note) || (m.requiredExceptions.some(k => !exceptions[k]?.trim()) ? 'Record the missing review decisions in Plan' : '');
  const [draftDigest, setDraftDigest] = useState('');
  const recipients = ['all', 'coordinator', ...tasks.map(t => t.id)];
  const outdated = (draftDigest && draftDigest !== m.approvedPlan?.digest) || !recipients.includes(recipient);
  const oversized = new TextEncoder().encode(message).length > 32768;
  const check = (criterion: string, subjectId: string, manifestDigest: string) =>
    void run(async () => {
      await missionOperation(m, 'missionCheck', { criterion, subjectId, manifestDigest }, (req) =>
        api.missionCheck(req),
      );
    });
  const [policy, setPolicy] = useState('');
  const [newCap, setNewCap] = useState('');
  const terminal = m.status === 'accepted' || m.status === 'cancelled';
  const decisions = [
    ...(m.proposedPlan ? [{ view: 'Plan', label: 'Review proposed plan' }] : []),
    ...(!m.proposedPlan && m.requiredExceptions.length ? [{ view: 'Plan', label: 'Resolve review exceptions' }] : []),
    ...tasks.filter(t => t.attempt?.status === 'reported').map(t => ({ view: 'Tasks', label: 'Review output · ' + t.title })),
    ...(m.candidate?.status === 'ready' ? [{ view: 'Delivery', label: 'Review delivery evidence' }] : []),
  ];
  const controls = (criteria: MissionPlanDocument['doneWhen'], subjectId: string, digest: string) =>
    criteria.map((c) => (
      <div key={c.id}>
        {c.text}{' '}
        {c.check && (
          m.checks.some(r => r.subjectId === subjectId && r.manifestDigest === digest && r.criterion === c.id && r.status === 'requested')
            ? <button disabled>Checking {c.id}…</button>
            : <button disabled={busy || m.held || terminal} onClick={() => check(c.id, subjectId, digest)}>
              Check {c.id}
            </button>
        )}
        {m.checks
          .filter((r) => r.subjectId === subjectId && r.manifestDigest === digest && r.criterion === c.id)
          .map((r) => (
            <div key={r.id}>
              <code>{r.status}</code> {r.detail}
              <details><summary>Check evidence</summary>
                <p>Run · <code>{r.id}</code> {['passed', 'failed'].includes(r.status) && ' · exit ' + r.exitCode}{r.signalled && ' · interrupted'}</p>
                <p>Manifest · <code>{r.manifestDigest}</code></p>
                <p>Recipe · <code>{r.recipeDigest}</code></p>
                <p>Verifier · <code>{r.verifierDigest}</code></p>
              </details>
              {r.status === 'verifier-changed' && !terminal && (
                <button
                  disabled={busy || !note.trim()}
                  onClick={() =>
                    act('approve-verifier', {
                      subjectId,
                      manifestDigest: digest,
                      criterion: c.id,
                      verifierDigest: r.verifierDigest,
                    })
                  }
                >
                  Approve changed verifier
                </button>
              )}
            </div>
          ))}
      </div>
    ));
  return (
    <>
      {!terminal && (m.detail || blocked.attention || m.held) && <div role="status" className="missions-notice tone-warn">
        {m.detail || blocked.attention || 'On hold. New paid turns are paused. Work already running may continue.'}
      </div>}
      {tab !== 'Coordinator' && <p>{m.goal}</p>}
      {!!m.auditSources?.length && <details>
        <summary>Read-only audit · {m.auditSources.length} sources</summary>
        {m.auditSources.map(src => <p key={src.key}>{src.key} · <code>{src.commit}</code></p>)}
      </details>}
      {!terminal && decisions.some(d => d.view !== tab) && <nav aria-label="Pending decisions">
        {decisions.filter(d => d.view !== tab).map((d, index) =>
          <button key={index} onClick={() => setTab(d.view)}>{d.label}</button>)}
      </nav>}
      <div className="factory-progress" role="status" data-accepted={m.status === 'accepted'}>
        <b>{status}</b>
        {!!tasks.length && <>
          <progress aria-label="Accepted task outputs" max={tasks.length} value={count}/>
          {count}/{tasks.length} outputs accepted · approved v{m.approvedPlan?.version}
        </>}
      </div>
      {!terminal && blocker && <button type="button" className="factory-blocker" onClick={() => {
        if (tab === 'Tasks') jumpToBlocker();
        else { pendingJump.current = true; setTab('Tasks'); }
      }}>
        {blocker.count} {blocker.count === 1 ? 'task waits' : 'tasks wait'} on {blocker.title} <span aria-hidden="true">→</span>
      </button>}
      {tab !== 'Coordinator' && m.lastTick && (
        <p>
          Supervisor · {m.lastTick.action} · {m.lastTick.outcome} · idle{' '}
          {Math.round(Number(m.lastTick.idleMillis) / 1000)}s · {m.lastTick.slotsElapsed.toString()} slots elapsed
        </p>
      )}

      {tab !== 'Coordinator' && m.metrics && (
        <p>
          Admission cap ${(Number(m.spendCapMicrousd) / 1e6).toFixed(2)} · charged ${(Number(m.metrics.chargedMicrousd) / 1e6).toFixed(2)} · reserved $
          {(Number(m.metrics.reservedMicrousd) / 1e6).toFixed(2)} · {m.metrics.acceptedTasks} accepted tasks
          {m.metrics.acceptedTasks > 0 && (
            <>
              {' '}
              · ${(Number(m.metrics.chargedMicrousd) / 1e6 / m.metrics.acceptedTasks).toFixed(2)} per accepted task
            </>
          )}
          {m.supervised && (
            <>
              {' '}
              · {m.metrics.wakeIntents.toString()} wake intents · {m.metrics.recoveredWakeReceipts.toString()}{' '}
              recovered receipts · {m.metrics.unknownWakes.toString()} unknown deliveries
            </>
          )}
        </p>
      )}
      {!terminal && (
        <button disabled={busy} onClick={() => act(m.held ? 'resume' : 'hold')}>
          {m.held ? 'Resume project' : 'Hold project'}
        </button>
      )}
      {!terminal && (
        <details>
          <summary>Project controls</summary>
          {(tab === 'Coordinator' || tab === 'Board') && (
            <label>Decision note<input value={note} onChange={(e) => setNote(e.target.value)} /></label>
          )}
          <details>
            <summary>Pinned policy</summary>
            <code>{m.policyDigest}</code>
            {m.held ? (
              <>
                <label>
                  Policy JSON
                  <textarea value={policy || m.policyContent} onChange={(e) => setPolicy(e.target.value)} />
                </label>
                <button
                  disabled={busy || !note.trim() || !policy || policy === m.policyContent}
                  onClick={() => act('transition-policy', { policyContent: policy })}
                >
                  Apply policy revision
                </button>
              </>
            ) : (
              <pre>{m.policyContent}</pre>
            )}
          </details>
          <label>
            New spend cap (USD)
            <input
              type="number"
              step="any"
              min="0.000001"
              value={newCap}
              onChange={(e) => setNewCap(e.target.value)}
            />
          </label>
          <button
            disabled={busy || !Number.isFinite(Number(newCap)) || Number(newCap) < 0.000001}
            onClick={() => act('budget', { spendCapMicrousd: BigInt(Math.round(Number(newCap) * 1000000)) })}
          >
            Update cap
          </button>
          <p>Cancel stops project work and preserves the workspaces, including uncommitted files.</p>
          <button disabled={busy || !note.trim()} onClick={() => act('cancel')}>
            Cancel project and preserve files
          </button>
        </details>
      )}
      {m.status === 'accepted' && (
        <details>
          <summary>Reopen project</summary>
          <label>
            Reason
            <input value={note} onChange={(e) => setNote(e.target.value)} />
          </label>
          <button disabled={busy || !note.trim()} onClick={() => act('reopen')}>
            Reopen with a fresh coordinator
          </button>
        </details>
      )}
      <nav aria-label="Project views">
        {['Plan', 'Board', 'Coordinator', 'Tasks', 'Delivery'].map((t) => (
          <button key={t} aria-pressed={t === tab} onClick={() => setTab(t)}>
            {t}
          </button>
        ))}
      </nav>
      {tab !== 'Board' && tab !== 'Coordinator' && !terminal && (
        <label>
          Decision note
          <input value={note} onChange={(e) => setNote(e.target.value)} />
        </label>
      )}
      {tab === 'Coordinator' && (m.status === 'preparing' || !m.coordinatorSession
        ? <p role="status">Preparing the coordinator workspace…</p>
        : <ChatPanel key={m.coordinatorSession}
          embedded
          showCommands={false}
          allowStart={false}
          initialSessionId={m.coordinatorSession}
          collectionId={m.coordinatorWorkspace}
        />
      )}
      {tab === 'Plan' && (
        <>
          {plan && (
            <section className="factory-roadmap">
              <h3>{m.proposedPlan ? 'Proposed roadmap' : 'Approved roadmap'} · v{pin?.version}</h3>
              <p>{plan.tasks.length} tasks · up to {m.maxRunningTasks} workers · {m.deliverable === 'report' ? 'Report' : m.deliverable === 'local' ? 'Local changes' : 'Pull requests'}</p>
              {changes.length > 0 && <section><h4>Changes since approval</h4>
                <ul>{changes.map((change, i) => <li key={i}>{change}</li>)}</ul></section>}
              <p>{plan.summary}</p>
              {!!milestones.length && <label>Milestone <select value={milestone} onChange={e => setMilestone(e.target.value)}>
                <option value="">All tasks</option>
                {milestones.map(name => {
                  const group = roadmapRows.filter(t => t.milestone === name);
                  const done = group.filter(t => 'state' in t && t.state === 'Output accepted').length;
                  return <option key={name} value={name}>{name} · {m.proposedPlan ? '' : done + '/'}{group.length} tasks</option>;
                })}
              </select></label>}
              {plan.tasks.length > 10 && <input type="search" aria-label="Filter roadmap tasks" placeholder="Find a task or repository"
                value={filter} onChange={e => setFilter(e.target.value)}/>}
              <ol>
                {roadmapRows.filter(t => !milestone || t.milestone === milestone).filter(t => plan.tasks.length <= 10 ||
                  [t.title, t.id, ...t.members].join(' ').toLowerCase().includes(filter.trim().toLowerCase())).map(t => (
                  <li key={t.id}>
                    <strong>{t.title}</strong>
                    {t.milestone && <small>{t.milestone}</small>}
                    {'state' in t && <small>{String(t.state)}</small>}
                    <p>{t.members.length ? 'Writes · ' + t.members.join(', ') : 'Research · no repository writes'}</p>
                    {!!t.dependsOn?.length && <p>After {t.dependsOn.map(id => plan.tasks.find(dep => dep.id === id)?.title || id).join(', ')}</p>}
                    <details><summary>Brief and {t.doneWhen.length} acceptance criteria</summary>
                      <p>{t.brief}</p>
                      {t.doneWhen.map(c => <AcceptanceCriterion key={c.id} criterion={c}/>)}
                    </details>
                  </li>
                ))}
              </ol>
              <h4>Definition of done</h4>
              {plan.requireMerged?.map(g => <p key={g.member}>{deliveryRequirement(g)}</p>)}
              {plan.doneWhen.map(c => <AcceptanceCriterion key={c.id} criterion={c}/>)}
            </section>
          )}
          {m.proposedPlan && m.approvedPlan && (
            <details>
              <summary>Compare approved and proposed revisions</summary>
              <section>
                <h4>Approved revision {m.approvedPlan.version}</h4>
                <pre>{m.approvedPlan.content}</pre>
              </section>
              <section>
                <h4>Proposed revision {m.proposedPlan.version}</h4>
                <pre>{m.proposedPlan.content}</pre>
              </section>
            </details>
          )}
          {pin && (
            <>
              <h3>{plan?.summary}</h3>
              <p>
                Revision {pin.version} · <code>{pin.digest}</code>
              </p>
              <details>
                <summary>{m.proposedPlan ? 'Proposed' : 'Approved'} commands and verifier inputs</summary>
                <pre>{JSON.stringify(plan, null, 2)}</pre>
              </details>
            </>
          )}
          {!terminal && (
            <details><summary>Attach a plan manually</summary>
            <form
              className="mission-form"
              onSubmit={(e) => {
                e.preventDefault();
                void run(async () => {
                  await missionOperation(
                    m,
                    'attachMissionPlan',
                    { artifactId: artifact, version: Number(version) },
                    (req) => api.attachMissionPlan(req),
                  );
                });
              }}
            >
              <label>
                Plan artifact
                <input required value={artifact} onChange={(e) => setArtifact(e.target.value)} />
              </label>
              <label>
                Revision
                <input
                  type="number"
                  required
                  min="1"
                  value={version}
                  onChange={(e) => setVersion(e.target.value)}
                />
              </label>
              <button disabled={busy || m.held}>Attach revision</button>
            </form>
            </details>
          )}
          {m.council && (
            <p>
              {m.council.phase} review · cycle {m.council.cycle}, round {m.council.round} · {m.council.state}
            </p>
          )}
          <CouncilSeats council={m.council} />
          {m.reviews.map((r) => (
            <section key={r.cycle + '/' + r.round + '/' + r.digest + '/' + r.role}>
              <h4>{r.role ? r.role + ' · ' + r.verdict : r.verdict}</h4>
              {r.findings.map((f) => (
                <p key={f.id}>
                  {f.id} · {f.severity} · {f.claim} {f.citations.join(', ')} {f.proposal}
                </p>
              ))}
            </section>
          ))}
          {m.responses.map((r) => (
            <p key={r.cycle + '/' + r.round + '/' + r.role + '/' + r.findingId}>
              {r.role && r.role + ' · '}
              {r.findingId} · {r.decision} · {r.note}
            </p>
          ))}
          {m.affectedTasks.length > 0 && (
            <p>Approval makes these task outputs stale: {m.affectedTasks.join(', ')}</p>
          )}

          {!terminal && (m.proposedPlan || (m.candidate?.status === 'ready' && (m.council?.phase === 'delivery' || blocked['delivery-review']))) && (
            <>
              {m.requiredExceptions.map((k) => (
                <label key={k}>
                  Decision for {k}
                  <input
                    value={exceptions[k] || ''}
                    onChange={(e) => setExceptions({ ...exceptions, [k]: e.target.value })}
                  />
                </label>
              ))}
              {m.proposedPlan && (
                <>
                  <button
                    disabled={
                      busy ||
                      m.held ||
                      m.council?.state === 'open' ||
                      m.requiredExceptions.some((k) => !exceptions[k]?.trim())
                    }
                    onClick={() => decision(true)}
                  >
                    Approve revision
                  </button>
                  <button disabled={busy || m.held || m.council?.state === 'open'} onClick={() => decision(false)}>
                    Reject revision
                  </button>
                </>
              )}
              {m.council && m.council.state !== 'open' && (
                <button disabled={busy || m.held} onClick={() => act('review-cycle')}>
                  Request new review cycle
                </button>
              )}
            </>
          )}
        </>
      )}
      {tab === 'Board' && (
        <>
          {boardError && <p role="alert">{boardError}</p>}
          <ol>
            {board.map((p) => (
              <li key={p.sequence.toString()}>
                <strong>{p.actor}</strong> → {p.recipient}
                <p>{p.text}</p>
                {p.deliveries.map((d) => (
                  <small key={d.execution}>
                    {d.execution} · {d.state}{' '}
                  </small>
                ))}
                {p.replyTo > 0n && <small>Reply to #{p.replyTo.toString()}</small>}{' '}
                <button onClick={() => setReply(p.sequence)}>Reply to #{p.sequence.toString()}</button>
              </li>
            ))}
          </ol>
          <form
            onSubmit={(e) => {
              e.preventDefault();
              if (outdated || oversized || terminal || !message.trim()) return;
              void run(async () => {
                await missionOperation(
                  m,
                  'missionBoardPost',
                  { text: message, recipient, replyTo: reply, approvedPlanDigest: draftDigest },
                  (req) => api.missionBoardPost(req),
                );
                setDraftDigest('');
                setMessage('');
                setReply(0n);
              });
            }}
          >
            <label>
              To
              <select disabled={busy || !!outdated} value={recipient} onChange={(e) => setRecipient(e.target.value)}>
                {!recipients.includes(recipient) && <option value={recipient}>{recipient} (removed)</option>}
                {recipients.map((id) => (
                  <option key={id}>{id}</option>
                ))}
              </select>
            </label>
            {reply > 0n && (
              <button type="button" onClick={() => setReply(0n)}>
                Cancel reply to #{reply.toString()}
              </button>
            )}
            <label>
              Board message
              <textarea required disabled={busy} value={message} onChange={(e) => setMessage(e.target.value)} />
            </label>
            {oversized && <p role="alert">Shorten the message to 32 KiB or less.</p>}
            {outdated && <p role="alert">The approved plan changed. Copy any notes you need before discarding this draft.</p>}
            {(message || outdated) && <button type="button" disabled={busy} onClick={() => {
              setMessage(''); setDraftDigest(''); setRecipient('all'); setReply(0n);
            }}>Discard draft</button>}
            <button disabled={busy || terminal || !!outdated || oversized || !message.trim()}>Post</button>
          </form>
        </>
      )}
      {tab === 'Tasks' &&
        tasks.map((t) => {
          const a = t.attempt;
          return (
            <section key={t.id}>
              <h3 className="factory-task-title" tabIndex={-1} ref={blocker?.id === t.id ? blockerHeading : undefined}>{t.title}</h3>
              <p>{t.brief}</p>
              {a?.sessionId && <button type="button" onClick={() => showConversation({sessionId:a.sessionId, collectionId:a.workspaceId})}>Open worker</button>}
              <p>
                {t.members.join(', ')} · {t.state}
              </p>
              {t.inputs.map(input => <p key={input.id}>{input.title} · {input.accepted ? 'Input accepted' : 'Input pending'}</p>)}
              {!terminal && m.approvedPlan && (
                <button disabled={busy || !!message || reply !== 0n}
                  title={message || reply ? 'Finish your Board draft first' : 'Draft a message for this task'}
                  onClick={() => {
                    setDraftDigest(m.approvedPlan!.digest);
                    setRecipient(t.id);
                    setMessage(handoffDraft(t, m.approvedPlan!.version));
                    setTab('Board');
                  }}>Prepare handoff</button>
              )}
              {!terminal && m.approvedPlan && (!a || ['stale', 'done', 'stopped'].includes(a.status)) && (
                <>
                {blocked['start/' + t.id] && <p>{blocked['start/' + t.id]}</p>}
                <button disabled={busy || m.held || !!blocked['start/' + t.id] || !!t.waiting.length || !!m.proposedPlan} onClick={() => act('start', { taskId: t.id })}>
                  {a ? 'Retry task' : 'Start task'}
                </button></>
              )}
              {a?.status === 'running' && m.deliverable === 'report' && (
                <>
                  <label>
                    Output artifact
                    <input value={report} onChange={(e) => setReport(e.target.value)} />
                  </label>
                  <label>
                    Artifact output revision
                    <input
                      type="number"
                      min="1"
                      value={reportVersion}
                      onChange={(e) => setReportVersion(e.target.value)}
                    />
                  </label>
                </>
              )}
              {a?.status === 'running' && (
                <button
                  disabled={busy || m.held || (m.deliverable === 'report' && (!report.trim() || Number(reportVersion) < 1))}
                  onClick={() =>
                    act('report', {
                      taskId: t.id,
                      subjectId: a.id,
                      artifactId: report,
                      artifactVersion: report ? Number(reportVersion) : 0,
                    })
                  }
                >
                  {m.deliverable === 'report' ? 'Capture report' : 'Capture clean output'}
                </button>
              )}
              {a?.status === 'reported' && (
                <>
                  {controls(t.doneWhen, a.id, a.manifestDigest)}
                  {finishBlock(t.id) && <p>{finishBlock(t.id)}</p>}
                  <button
                    disabled={busy || m.held || !!finishBlock(t.id)}
                    onClick={() =>
                      act('finish', { taskId: t.id, subjectId: a.id, manifestDigest: a.manifestDigest })
                    }
                  >
                    Accept task output
                  </button>
                </>
              )}
            </section>
          );
        })}
      {tab === 'Delivery' && (
        <>
          {approved?.requireMerged?.map(g => <p key={g.member}>{deliveryRequirement(g)}</p>)}
          {m.candidate ? (
            <>
              <p>
                Candidate {m.candidate.status} · <code>{m.candidate.manifestDigest}</code>
              </p>
              <ul>
                {m.candidate.members.map((x) => (
                  <li key={x.key}>
                    {x.key} · <code>{x.commit}</code>
                  </li>
                ))}
              </ul>
              {m.candidate.reports.map((r) => (
                <details key={r.task}>
                  <summary>
                    {r.task} · report revision {r.version}
                  </summary>
                  <pre>{r.content}</pre>
                  <code>{r.digest}</code>
                </details>
              ))}
              {approved &&
                m.candidate.status === 'ready' &&
                controls(approved.doneWhen, m.candidate.id, m.candidate.manifestDigest)}
              {m.pulls.map((p) => (
                <p key={p.member}>
                  {p.member} ·{' '}
                  {p.number ? (
                    <a href={p.url} target="_blank" rel="noreferrer">
                      Pull request #{p.number.toString()}
                    </a>
                  ) : (
                    'Publishing'
                  )}{' '}
                  · {p.head} · {p.checks}
                  {p.deliveryEvidence && <strong> · {p.deliveryEvidence}</strong>}
                </p>
              ))}
              {!terminal && deliveryBlock && <p role="status">{deliveryBlock}</p>}
              {m.deliverable === 'pull-requests' && !m.pulls.length && m.candidate.status === 'ready' && (
                <button
                  disabled={busy || m.held || !!deliveryBlock || terminal}
                  onClick={() =>
                    act('publish', { subjectId: m.candidate!.id, manifestDigest: m.candidate!.manifestDigest })
                  }
                >
                  Publish pull requests
                </button>
              )}
              {m.candidate.status === 'ready' && (m.deliverable !== 'pull-requests' || m.pulls.length > 0) && (
                <button
                  disabled={busy || m.held || !!deliveryBlock || terminal}
                  onClick={() =>
                    act('accept', { subjectId: m.candidate!.id, manifestDigest: m.candidate!.manifestDigest })
                  }
                >
                  Accept delivery
                </button>
              )}
            </>
          ) : (
            <>
            {blocked.candidate && <p>{blocked.candidate}</p>}
            <button disabled={busy || !m.approvedPlan || m.held || terminal || !!blocked.candidate || !!m.proposedPlan} onClick={() => act('candidate')}>
              Prepare delivery candidate
            </button></>
          )}
        </>
      )}
    </>
  );
}
