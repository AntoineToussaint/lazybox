// An explicitly fake mission service for browser checks. Legacy missions are
// retired (MISSIONS.md#legacy-missions-retired): as the Runner does, this
// lists and reads the ones a test seeds, as a frozen store, and refuses every
// legacy change. Planned missions are seeded as the Runner lists them, for
// surfaces that only read them (the extension API); the planned flow itself
// runs against the real Runner (test-planned-mission-flow.mjs). It also keeps
// the delivery outcomes and the prompt log the chat reads.

export const LEGACY_RETIRED = 'legacy missions retired; use planned missions';

export function createMissionFake({ sessions }) {
  const legacy = [];
  const planned = [];
  const prompts = [];
  let counter = 0;
  const id = prefix => `${prefix}_${(++counter).toString(16).padStart(6, '0')}`;
  const ms = () => String(Date.now());
  const conversationOf = sessionId => { const s = sessions.find(v => v.id === sessionId); return s ? (s.conversationId || s.id) : sessionId; };
  const refuse = message => ({ error: { code: 'failed_precondition', message } });

  /**
   * A legacy mission as the frozen store holds it. `tasks`: `{ title, status,
   * conversation }`, status as the Runner derived it last (done, canceled, …).
   */
  const seedLegacy = ({ title, brief = '', canceled = false, accepted = false, error = '', tasks = [] }) => {
    const m = { id: id('m'), title, brief, process: 'solo-pair', processDigest: 'sha256:fixture', autonomy: 3, createdAtUnixMillis: ms(), updatedAtUnixMillis: ms(), canceled, accepted, error, seq: String(tasks.length + 1),
      goals: [], events: [], grants: [], messages: [], plans: [], leases: [], overlaps: [], awaitingReview: 0, phases: [], notices: [],
      tasks: tasks.map(t => ({ id: id('t'), goalId: '', title: t.title, brief: t.brief || '', status: t.status || 'ready', trust: '', evidenceTrust: '', reason: '', flags: [], gate: '', evidence: [], blockedBy: [], attempts: [],
        ...(t.conversation ? { attempt: { id: id('a'), conversationId: '', sessionId: '', collectionId: '', title: t.conversation, live: 'closed', liveDetail: '', startedAtUnixMillis: ms(), endedAtUnixMillis: ms(), outcome: 'stopped' } } : {}) })) };
    legacy.push(m);
    return m;
  };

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
      case 'ListMissions': return { value: { missions: [...legacy].reverse() } };
      case 'GetMission': { const m = legacy.find(v => v.id === body.missionId); return m ? { value: m } : { error: { code: 'not_found', message: 'mission not found' } }; }
      case 'CreateMission': case 'UpdateMission': return refuse(LEGACY_RETIRED);
      case 'ListPlannedMissions': return { value: { missions: planned } };
      // Explicitly fake: only the built-in policy, no policies folder.
      case 'ListMissionPolicies': return { value: { directory: '', policies: [{ builtin: true, id: 'default', version: 1, digest: 'fixture-default-policy', roles: [] }] } };
      case 'ListPromptHistory': return { value: { prompts: prompts.filter(p => (!body.conversationId || p.conversationId === conversationOf(body.conversationId)) && (!body.collectionId || p.collectionId === body.collectionId)), lastSnippet: '', nextSnippets: [], recentSnippets: [] } };
    }
    return undefined;
  };
  return { handle, setDelivery, legacy, planned, prompts, seedLegacy, seedPlanned };
}
