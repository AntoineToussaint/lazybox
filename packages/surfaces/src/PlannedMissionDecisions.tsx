import { decisionSubject, deliveryBlocker } from './factory-model';
import { missionOperation } from './mission-operation';
import { useEffect, useState } from 'react';
import { ConnectError } from '@lazybox/client-core';
import type { PlannedMission } from '@lazybox/protocol';
import { useRunner } from './RunnerContext';

export function PlannedMissionDecisions() {
  const { api } = useRunner();
  const [missions, setMissions] = useState<PlannedMission[]>([]);
  const [error, setError] = useState('');
  useEffect(() => {
    const controller = new AbortController();
    async function refresh() {
      try {
        const { missions } = await api.listPlannedMissions({}, { signal: controller.signal });
        if (!controller.signal.aborted) {
          setMissions(
            missions
              .filter((m) => m.held || m.proposedPlan || m.candidate?.status === 'ready')
              .filter((m) => m.status !== 'accepted' && m.status !== 'cancelled'),
          );
          setError('');
        }
      } catch (e) {
        if (!controller.signal.aborted) setError(ConnectError.from(e).rawMessage);
      }
    }
    void refresh();
    const timer = setInterval(refresh, 4000);
    return () => {
      controller.abort();
      clearInterval(timer);
    };
  }, [api]);
  if (!missions.length && !error) return null;
  return (
    <section aria-label="Mission decisions">
      <h2>Mission decisions</h2>
      {error && <p role="alert">{error}</p>}
      {missions.map((m) => (
        <Decision
          key={decisionSubject(m)}
          mission={m}
        />
      ))}
    </section>
  );
}
function Decision({ mission: m }: { mission: PlannedMission }) {
  const { api } = useRunner();
  const [note, setNote] = useState(''),
    [rows, setRows] = useState<Record<string, string>>({});
  const [error, setError] = useState(''),
    [busy, setBusy] = useState(false),
    [done, setDone] = useState(false);
  const blocker = m.proposedPlan ? '' : deliveryBlocker(m, note) ||
    (m.deliverable === 'pull-requests' && !m.pulls.length ? 'Publish pull requests in Factory first' : '');
  const decide = async (approve: boolean) => {
    if (busy || done || blocker) return;
    setBusy(true);
    try {
      if (m.proposedPlan)
        await missionOperation(
          m,
          'decideMissionPlan',
          { digest: m.proposedPlan.digest, approve, note, exceptions: rows },
          (req) => api.decideMissionPlan(req),
        );
      else if (m.candidate)
        await missionOperation(
          m,
          'actOnPlannedMission',
          {
            action: 'accept',
            subjectId: m.candidate.id,
            manifestDigest: m.candidate.manifestDigest,
            note,
            exceptions: rows,
          },
          (req) => api.actOnPlannedMission(req),
        );
      setDone(true);
    } catch (e) {
      setError(ConnectError.from(e).rawMessage);
    } finally {
      setBusy(false);
    }
  };
  if (done) return <p role="status">Recorded your decision for {m.title}</p>;
  return (
    <details>
      <summary>
        {m.title} · {m.held ? 'On hold' : m.proposedPlan ? 'Plan approval' : 'Delivery acceptance'}
      </summary>
      <p>{m.goal}</p>
      {m.held && <p>{m.detail || m.lastTick?.detail || 'The owner placed this project on hold.'}</p>}
      {m.proposedPlan && <pre>{m.proposedPlan.content}</pre>}
      {m.reviews.flatMap((r) =>
        r.findings.map((f) => (
          <p key={r.digest + '/' + r.round + '/' + f.id}>
            {f.severity} · {f.claim} · {f.citations.join(', ')}
          </p>
        )),
      )}
      {m.candidate && (
        <>
          <p>
            Candidate <code>{m.candidate.manifestDigest}</code>
          </p>
          {m.candidate.members.map((v) => (
            <p key={v.key}>
              {v.key} · {v.commit}
            </p>
          ))}
          {m.candidate.reports.map(r => <details key={r.task}>
            <summary>{r.task} · report revision {r.version}</summary>
            <pre>{r.content}</pre><code>{r.digest}</code>
          </details>)}
          {m.checks
            .filter((v) => v.subjectId === m.candidate?.id && v.manifestDigest === m.candidate.manifestDigest)
            .map((v) => (
              <p key={v.id}>
                {v.criterion} · {v.status}
              </p>
            ))}
        </>
      )}
      {!m.held && (
        <>
          <label>
            Decision note
            <input value={note} onChange={(e) => setNote(e.target.value)} />
          </label>
          {m.requiredExceptions.map((k) => (
            <label key={k}>
              Decision for {k}
              <input value={rows[k] || ''} onChange={(e) => setRows({ ...rows, [k]: e.target.value })} />
            </label>
          ))}
          {blocker && <p role="status">{blocker}</p>}
          <button
            disabled={busy || !!blocker || m.council?.state === 'open' || m.requiredExceptions.some((k) => !rows[k]?.trim())}
            onClick={() => void decide(true)}
          >
            {m.proposedPlan ? 'Approve plan' : 'Accept delivery'}
          </button>
          {m.proposedPlan && (
            <button disabled={busy || m.council?.state === 'open'} onClick={() => void decide(false)}>
              Reject plan
            </button>
          )}
        </>
      )}
      {error && <p role="alert">{error}</p>}
    </details>
  );
}
