// An explicitly fake mission service for browser checks. Planned missions are
// seeded as the Runner lists them, for surfaces that only read them (the
// extension API); the planned flow itself runs against the real Runner
// (test-planned-mission-flow.mjs). It also keeps the delivery outcomes and the
// prompt log the chat reads.

export function createMissionFake({ sessions, nowMs = Date.now }) {
  const planned = [];
  const prompts = [];
  let counter = 0;
  const id = prefix => `${prefix}_${(++counter).toString(16).padStart(6, '0')}`;
  const ms = () => String(nowMs());
  const conversationOf = sessionId => { const s = sessions.find(v => v.id === sessionId); return s ? (s.conversationId || s.id) : sessionId; };
  const refuse = message => ({ error: { code: 'failed_precondition', message } });

  /**
   * A planned mission as ListPlannedMissions answers it. `tasks`: the
   * approved plan's `{ id, title, dependsOn }`; `attempts`: `{ taskId, status,
   * sessionId }`, oldest first.
   */
  const seedPlanned = ({ title, goal = '', status = 'running', tasks = [], attempts = [] }) => {
    const plan = { schema: 'mission-plan.v1', summary: title, doneWhen: [], tasks: tasks.map(t => ({ id: t.id, title: t.title, brief: '', kind: 'change', members: ['api'], dependsOn: t.dependsOn || [], doneWhen: [] })) };
    const m = { id: id('pm'), title, goal, status, generation: '1', approvedPlan: tasks.length ? { workspaceId: 'alpha', artifactId: id('artifact'), version: 1, digest: 'sha256:plan', content: JSON.stringify(plan) } : undefined,
      attempts: attempts.map(a => ({ id: id('pa'), taskId: a.taskId, status: a.status, workspaceId: 'alpha', sessionId: a.sessionId || '' })), repairs: [], baseline: [], reviews: [], responses: [], checks: [], requiredExceptions: [], pulls: [] };
    planned.push(m);
    return m;
  };

  // Delivery outcomes (GetDeliveryOutcome), set by the test per lookup: the
  // Runner serves one projection by conversation.
  const deliveryOutcomes = new Map();
  const setDelivery = (lookup, outcome) => deliveryOutcomes.set(lookup.sessionId ? 's:' + lookup.sessionId : `t:${lookup.missionId}/${lookup.taskId}`, outcome);

  /** One RPC, or undefined when it is not a mission RPC. */
  const handle = (method, body) => {
    switch (method) {
      case 'GetDeliveryOutcome': { const o = deliveryOutcomes.get(body.sessionId ? 's:' + body.sessionId : `t:${body.missionId}/${body.taskId}`); return o ? { value: o } : refuse('no delivery contract'); }
      case 'ListPlannedMissions': return { value: { missions: planned } };
      // Explicitly fake: only the built-in policy, no policies folder.
      case 'ListMissionPolicies': return { value: { directory: '', policies: [{ builtin: true, id: 'default', version: 1, digest: 'fixture-default-policy', roles: [] }] } };
      case 'ListPromptHistory': return { value: { prompts: prompts.filter(p => (!body.conversationId || p.conversationId === conversationOf(body.conversationId)) && (!body.collectionId || p.collectionId === body.collectionId)), lastSnippet: '', nextSnippets: [], recentSnippets: [] } };
    }
    return undefined;
  };
  return { handle, setDelivery, planned, prompts, seedPlanned };
}
