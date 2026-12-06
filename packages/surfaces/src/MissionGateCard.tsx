import { humanError } from './human-error';
import { useState } from 'react';
import type { Mission, MissionTask, PlanContract } from '@lazybox/protocol';
import { ReviewPlanButton } from './PlanSheet';
import { DeliveryVerdict } from './DeliveryVerdict';
import { useDeliveryOutcome } from './useDeliveryOutcome';
import { useRunner } from './RunnerContext';
import { budgetLine } from './orchestration-model';

function PinnedSpec({ contract }: { contract: PlanContract }) {
  const { api } = useRunner();
  const [text, setText] = useState('');
  return <details onToggle={event => {
    if (!event.currentTarget.open || text || !api) return;
    void api.getArtifact({ collectionId: contract.collectionId, artifactId: contract.artifactId, version: contract.version })
      .then(doc => setText(doc.content)).catch(error => setText(humanError(error)));
  }}><summary>Spec {contract.artifactId}@{contract.version}</summary><pre>{text || 'Loading spec…'}</pre></details>;
}

function ReviewResult({ task }: { task: MissionTask }) {
  return <p>{task.reviewRole === 'critic' ? 'Critique' : 'Review'} · {task.reviewVerdict} · round {task.reviewRound}
    {' '}<code>{task.reviewReference}</code></p>;
}

export function MissionGateCard({ mission, accept, reject }: { mission: Mission; accept(task: MissionTask): void; reject(task: MissionTask): void }) {
  const publication = mission.publication;
  const task = mission.tasks.find(t => t.gate === 'accepted');
  const outcome = useDeliveryOutcome(task ? { missionId: mission.id, taskId: task.id } : undefined, mission.seq);
  if (mission.canceled) return null;
  if (mission.missionGate === 'contract') {
    const plan = mission.plans.find(p => p.state === 'proposed');
    if (!plan?.contract) return null;
    const critic = mission.tasks.find(t => t.reviewRole === 'critic');
    const grant = mission.grants.find(g => g.id === plan.grantId);
    return <section className="mission-gate-card" aria-label="Contract approval">
      <h4>Approve the contract</h4>
      <PinnedSpec key={plan.contract.digest} contract={plan.contract}/>
      <ul>{plan.contract.acceptanceCriteria.map(line => <li key={line}>{line}</li>)}</ul>
      <h5>Plan</h5><p>{plan.summary}</p>
      <ol>{plan.tasks.map(t => <li key={t.key}>{t.title}{t.after.length > 0 && <> · after {t.after.join(', ')}</>}</li>)}</ol>
      {plan.integrationCheck.length > 0 && <p>Combined check <code>{plan.integrationCheck.join(' ')}</code></p>}
      {critic && <ReviewResult task={critic}/>}
      {grant && <p>{budgetLine(grant)}</p>}
      <ReviewPlanButton mission={mission} plan={plan} label="Review contract…"/>
    </section>;
  }
  if (mission.accepted) return <p role="status">Mission accepted{publication && <> · <a href={publication.url}>{publication.repository}#{String(publication.number)}</a></>}</p>;
  if (!task || !publication) return null;
  return <section className="mission-gate-card" aria-label="Delivery acceptance">
    <h4>Accept the delivery</h4>
    <a href={publication.url}>{publication.repository}#{String(publication.number)}</a>
    <p>CI · {publication.outcome} · <code>{publication.head}</code></p>
    {publication.detail && <p>{publication.detail}</p>}
    {task.reviewReference && <ReviewResult task={task}/>}
    {outcome && <DeliveryVerdict outcome={outcome}/>}
    <button type="button" className="primary" disabled={publication.outcome !== 'pass'} onClick={() => accept(task)}>Accept delivery</button>
    <button type="button" onClick={() => reject(task)}>Request changes</button>
  </section>;
}
