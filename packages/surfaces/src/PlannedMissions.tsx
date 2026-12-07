import { missionOperation } from './mission-operation';
import { useCallback, useEffect, useState, type FormEvent } from 'react';
import { ConnectError } from '@lazybox/client-core';
import type { Collection, MissionBoardEntry, PlannedMission, PlannedActionRequest } from '@lazybox/protocol';
import { useRunner } from './RunnerContext';
import { ChatPanel } from './AgentWindow';
import { ItemPicker } from './WorkItems';
import type { Item, Repository } from '@lazybox/protocol';
import type { MissionPlanDocument } from './mission-plan';
import { CouncilSeats, MissionPolicyPicker } from './MissionPolicyPicker';

type Draft = {
  title: string;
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
  members: { key: string; repositoryId: string; branch: string }[];
  policyDigest: string;
  origin?: Pick<Item, 'ref' | 'title' | 'kind' | 'url' | 'closingReference'>;
};
const emptyDraft: Draft = {
  title: '',
  goal: '',
  sourceCollectionId: '',
  profileId: '',
  consultantProfileId: '',
  deliveryReview: false,
  cap: '5',
  permission: 'ask',
  supervised: false,
  deliverable: 'local',
  model: '',
  consultantModel: '',
  members: [],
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
  const refresh = useCallback(
    async (signal?: AbortSignal) => {
      const { missions } = await api.listPlannedMissions({}, { signal });
      if (!signal?.aborted) {
        setError('');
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
  return { missions, refresh, error };
}

export function PlannedMissions({
  collections,
  onBack,
  initialMission = '',
  catalog,
}: {
  collections: Collection[];
  onBack(): void;
  initialMission?: string;
  catalog: ReturnType<typeof usePlannedCatalog>;
}) {
  const { missions, refresh } = catalog;
  const { api, info } = useRunner();
  const runner = info?.runnerId;
  const [selected, setSelected] = useState(initialMission);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [draft, setDraft] = useState(emptyDraft);
  const [repos, setRepos] = useState<Repository[]>([]);
  const [pickIssue, setPickIssue] = useState(false);
  useEffect(() => {
    const ctrl = new AbortController();
    void api
      .listRepositories({}, { signal: ctrl.signal })
      .then((r) => setRepos(r.repositories))
      .catch((e) => {
        if (!ctrl.signal.aborted) setError(ConnectError.from(e).rawMessage);
      });
    return () => ctrl.abort();
  }, [api]);
  const storage = 'planned-mission-create/' + runner;
  useEffect(() => {
    if (!runner) return;
    try {
      const saved = JSON.parse(sessionStorage.getItem(storage) || 'null') as { draft: Draft } | null;
      setDraft({ ...emptyDraft, ...saved?.draft });
    } catch {
      setError('The saved mission request could not be read.');
    }
  }, [storage, runner]);
  const run = async (fn: () => Promise<void>) => {
    if (busy) return;
    setBusy(true);
    setError('');
    try {
      await fn();
      await refresh();
    } catch (e) {
      setError(ConnectError.from(e).rawMessage);
    } finally {
      setBusy(false);
    }
  };
  const create = (e: FormEvent) => {
    e.preventDefault();
    void run(async () => {
      const saved = JSON.parse(sessionStorage.getItem(storage) || 'null') as { draft: Draft; key: string } | null;
      const key = saved && JSON.stringify(saved.draft) === JSON.stringify(draft) ? saved.key : crypto.randomUUID();
      sessionStorage.setItem(storage, JSON.stringify({ key, draft }));
      const m = await api.createPlannedMission({
        ...draft,
        requestKey: key,
        spendCapMicrousd: BigInt(Math.round(Number(draft.cap) * 1000000)),
      });
      sessionStorage.removeItem(storage);
      setDraft(emptyDraft);
      setSelected(m.id);
    });
  };
  const update = (fields: Partial<Draft>) => setDraft((d) => ({ ...d, ...fields }));
  const current = missions.find((m) => m.id === selected);
  const profiles = info?.profiles || [];
  return (
    <section className="missions-panel" aria-label="Planned missions">
      <header className="missions-header">
        <button type="button" onClick={current ? () => setSelected('') : onBack}>
          {current ? 'Planned missions' : 'All missions'}
        </button>
        <strong>{current?.title || 'Planned missions'}</strong>
      </header>
      <div className="missions-body">
        {(error || catalog.error) && (
          <p role="alert" className="missions-error">
            {error || catalog.error}
          </p>
        )}
        {current ? (
          <PlannedDetail key={current.id} mission={current} run={run} busy={busy} />
        ) : (
          <>
            {missions.map((m) => (
              <button className="mission-directory-row" key={m.id} onClick={() => setSelected(m.id)}>
                <strong>{m.title}</strong>
                <span>{m.status}</span>
              </button>
            ))}
            <form className="mission-form" onSubmit={create}>
              <h3>New planned mission</h3>
              <label>
                Outcome
                <input
                  required
                  maxLength={128}
                  value={draft.title}
                  onChange={(e) => update({ title: e.target.value })}
                />
              </label>
              <label>
                Goal
                <textarea required value={draft.goal} onChange={(e) => update({ goal: e.target.value })} />
              </label>
              <label>
                Delivery
                <select
                  value={draft.deliverable}
                  onChange={(e) =>
                    update({
                      deliverable: e.target.value,
                      ...(e.target.value === 'report' ? { members: [], sourceCollectionId: '' } : {}),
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
              {draft.deliverable !== 'report' && (
                <label>
                  Baseline workspace
                  <select
                    required={!draft.members.length}
                    value={draft.sourceCollectionId}
                    onChange={(e) => update({ sourceCollectionId: e.target.value, members: [] })}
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
              )}
              {draft.deliverable !== 'report' && !draft.sourceCollectionId && (
                <fieldset>
                  <legend>Start from repositories</legend>
                  {draft.members.map((m, i) => (
                    <div key={i}>
                      <label>
                        Member name
                        <input
                          required
                          value={m.key}
                          onChange={(e) =>
                            update({
                              members: draft.members.map((v, n) => (n === i ? { ...v, key: e.target.value } : v)),
                            })
                          }
                        />
                      </label>
                      <label>
                        Starting branch
                        <input
                          placeholder="Default branch"
                          value={m.branch}
                          onChange={(e) =>
                            update({
                              members: draft.members.map((v, n) =>
                                n === i ? { ...v, branch: e.target.value } : v,
                              ),
                            })
                          }
                        />
                      </label>
                      <button
                        type="button"
                        onClick={() => update({ members: draft.members.filter((_, n) => n !== i) })}
                      >
                        Remove member
                      </button>
                    </div>
                  ))}
                  <label>
                    Add repository
                    <select
                      value=""
                      onChange={(e) => {
                        const repo = repos.find((r) => r.id === e.target.value);
                        if (repo)
                          update({
                            members: [...draft.members, { repositoryId: repo.id, key: repo.name, branch: '' }],
                          });
                      }}
                    >
                      <option value="">Choose repository</option>
                      {repos.map((r) => (
                        <option key={r.id} value={r.id}>
                          {r.name}
                        </option>
                      ))}
                    </select>
                  </label>
                </fieldset>
              )}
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
                  value={draft.profileId}
                  onChange={(e) => update({ profileId: e.target.value })}
                >
                  <option value="">Choose profile</option>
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
                <select value={draft.permission} onChange={(e) => update({ permission: e.target.value })}>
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
              <button className="primary" disabled={busy || !runner}>
                Create planned mission
              </button>
            </form>
          </>
        )}
      </div>
    </section>
  );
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
  const [tab, setTab] = useState('Plan');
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
    });
  const decision = (approve: boolean) =>
    void run(async () => {
      await missionOperation(
        m,
        'decideMissionPlan',
        { digest: m.proposedPlan!.digest, approve, note, exceptions },
        (req) => api.decideMissionPlan(req),
      );
    });
  const pin = m.proposedPlan || m.approvedPlan;
  const plan: MissionPlanDocument | undefined = pin && JSON.parse(pin.content);
  const tasks = [
    ...(plan?.tasks || []),
    ...m.repairs.map((r) => ({
      id: r.id,
      brief: r.brief,
      title: 'Repair ' + r.criterion,
      members: [r.member],
      dependsOn: r.dependsOn,
      doneWhen: [{ id: r.id, text: 'Accept corrected output', signoff: 'coordinator' }],
    })),
  ];
  const check = (criterion: string, subjectId: string, manifestDigest: string) =>
    void run(async () => {
      await missionOperation(m, 'missionCheck', { criterion, subjectId, manifestDigest }, (req) =>
        api.missionCheck(req),
      );
    });
  const [policy, setPolicy] = useState('');
  const [newCap, setNewCap] = useState('');
  const terminal = m.status === 'accepted' || m.status === 'cancelled';
  const controls = (criteria: MissionPlanDocument['doneWhen'], subjectId: string, digest: string) =>
    criteria.map((c) => (
      <div key={c.id}>
        {c.text}{' '}
        {c.check && (
          <button disabled={busy || m.held || terminal} onClick={() => check(c.id, subjectId, digest)}>
            Check {c.id}
          </button>
        )}
        {m.checks
          .filter((r) => r.subjectId === subjectId && r.criterion === c.id)
          .map((r) => (
            <div key={r.id}>
              <code>{r.status}</code> {r.detail}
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
      <p>{m.goal}</p>
      <p role="status">
        {m.status}
        {m.held ? ' · on hold' : ''}
      </p>
      {m.lastTick && (
        <p>
          Supervisor · {m.lastTick.action} · {m.lastTick.outcome} · idle{' '}
          {Math.round(Number(m.lastTick.idleMillis) / 1000)}s · {m.lastTick.slotsElapsed.toString()} slots elapsed
        </p>
      )}

      {m.metrics && (
        <p>
          Charged ${(Number(m.metrics.chargedMicrousd) / 1e6).toFixed(2)} · reserved $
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
          {m.held ? 'Resume mission' : 'Hold mission'}
        </button>
      )}
      {!terminal && (
        <details>
          <summary>Mission controls</summary>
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
          <p>Cancel stops mission work and preserves the workspaces, including uncommitted files.</p>
          <button disabled={busy || !note.trim()} onClick={() => act('cancel')}>
            Cancel mission and preserve files
          </button>
        </details>
      )}
      {m.status === 'accepted' && (
        <details>
          <summary>Reopen mission</summary>
          <label>
            Reason
            <input value={note} onChange={(e) => setNote(e.target.value)} />
          </label>
          <button disabled={busy || !note.trim()} onClick={() => act('reopen')}>
            Reopen with a fresh coordinator
          </button>
        </details>
      )}
      <nav aria-label="Mission views">
        {['Plan', 'Board', 'Coordinator', 'Tasks', 'Delivery'].map((t) => (
          <button key={t} aria-pressed={t === tab} onClick={() => setTab(t)}>
            {t}
          </button>
        ))}
      </nav>
      {tab !== 'Board' && !terminal && (
        <label>
          Decision note
          <input value={note} onChange={(e) => setNote(e.target.value)} />
        </label>
      )}
      {tab === 'Coordinator' && (
        <ChatPanel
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
            <ul>
              {tasks.map((t) => (
                <li key={t.id}>
                  {t.title}
                  {t.dependsOn.length > 0 && ' · after ' + t.dependsOn.join(', ')}
                </li>
              ))}
            </ul>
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
                <summary>Approved commands and verifier inputs</summary>
                <pre>{JSON.stringify(plan, null, 2)}</pre>
              </details>
            </>
          )}
          {!terminal && (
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
          {m.detail && <p role="status">{m.detail}</p>}
          {(m.proposedPlan || m.council?.phase === 'delivery') && (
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
                  <button disabled={busy || m.council?.state === 'open'} onClick={() => decision(false)}>
                    Reject revision
                  </button>
                </>
              )}
              {m.council && m.council.state !== 'open' && (
                <button disabled={busy} onClick={() => act('review-cycle')}>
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
              void run(async () => {
                await missionOperation(
                  m,
                  'missionBoardPost',
                  { text: message, recipient, replyTo: reply },
                  (req) => api.missionBoardPost(req),
                );
                setMessage('');
                setReply(0n);
              });
            }}
          >
            <label>
              To
              <select value={recipient} onChange={(e) => setRecipient(e.target.value)}>
                {['all', 'coordinator', ...tasks.map((t) => t.id)].map((id) => (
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
              <textarea required value={message} onChange={(e) => setMessage(e.target.value)} />
            </label>
            <button disabled={busy}>Post</button>
          </form>
        </>
      )}
      {tab === 'Tasks' &&
        tasks.map((t) => {
          const a = m.attempts.filter((a) => a.taskId === t.id).at(-1);
          return (
            <section key={t.id}>
              <h3>{t.title}</h3>
              <p>{t.brief}</p>
              <p>
                {t.members.join(', ')} · {a?.status || 'planned'}
              </p>
              {!terminal && m.approvedPlan && (!a || ['stale', 'done', 'stopped'].includes(a.status)) && (
                <button disabled={busy || m.held} onClick={() => act('start', { taskId: t.id })}>
                  {a ? 'Retry task' : 'Start task'}
                </button>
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
                  disabled={busy || m.held}
                  onClick={() =>
                    act('report', {
                      taskId: t.id,
                      subjectId: a.id,
                      artifactId: report,
                      artifactVersion: report ? Number(reportVersion) : 0,
                    })
                  }
                >
                  Capture clean output
                </button>
              )}
              {a?.status === 'reported' && (
                <>
                  {controls(t.doneWhen, a.id, a.manifestDigest)}
                  <button
                    disabled={busy || m.held}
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
              {plan &&
                m.candidate.status === 'ready' &&
                controls(plan.doneWhen, m.candidate.id, m.candidate.manifestDigest)}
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
                </p>
              ))}
              {m.deliverable === 'pull-requests' && !m.pulls.length && m.candidate.status === 'ready' && (
                <button
                  disabled={busy || m.held}
                  onClick={() =>
                    act('publish', { subjectId: m.candidate!.id, manifestDigest: m.candidate!.manifestDigest })
                  }
                >
                  Publish pull requests
                </button>
              )}
              {m.candidate.status === 'ready' && (m.deliverable !== 'pull-requests' || m.pulls.length > 0) && (
                <button
                  disabled={busy || m.held}
                  onClick={() =>
                    act('accept', { subjectId: m.candidate!.id, manifestDigest: m.candidate!.manifestDigest })
                  }
                >
                  Accept delivery
                </button>
              )}
            </>
          ) : (
            <button disabled={busy || !m.approvedPlan || m.held || terminal} onClick={() => act('candidate')}>
              Prepare delivery candidate
            </button>
          )}
        </>
      )}
    </>
  );
}
