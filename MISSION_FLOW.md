# Mission flow: from an issue to a delivered pull request

For the current planned workflow and rollout, see [Missions](MISSIONS.md). This document describes the legacy workflow.

**Status:** roadmap, written 2026-12-03, on branch `feature/flow`. Delivered
as **one branch, one pull request**. The milestones below set the order of the
work and the checklist the pull request is reviewed against.

**Goal:** one command takes an issue from start to finish:

```sh
lazybox mission start --from acme/api#812
```

It reads the issue, learns the code, writes a spec with acceptance criteria,
plans, has the spec and plan criticized and adjusts them, codes, verifies
against the criteria, has the code reviewed and adjusts it, opens the pull
request, fixes CI, and stops at the gates a person must pass. Every step is a
recorded event, and each transition says what caused it.

The design underneath already exists: [ORCHESTRATION.md](ORCHESTRATION.md)
(model, process file, rules before agents),
[COLLECTION_MISSIONS.md](COLLECTION_MISSIONS.md) (pinned baselines,
candidates) and [SOFTWARE_FACTORY.md](SOFTWARE_FACTORY.md) (end state). This
page does not redesign them. It names what is missing to run them, and the
order to build it in.

## 1. Findings (audit of main at 377f4507)

### 1.1 Every step has a piece; nothing chains them

| Step | Closest piece today | Driven by | State |
|---|---|---|---|
| Read the issue | `lazybox new --from` → `PrepareWorkspaceFromItem` (`runner/work_items.go`) | person | Works. The issue is recorded on the **workspace** (`collections.Origin`). No mission refers to it. |
| Learn / spec | `spec.v2` and `requirements.v1` artifacts (`internal/delivery/contract.go`, `requirements.go`) | agent, if told | The format exists. No step asks for it. |
| Plan | `ProposePlan` / `DecidePlan` (`work/plan.go`, `runner/orchestrator_plan.go`) | orchestrator agent, then the person | Needs an orchestrator grant. Approval creates tasks and spawns nothing; the orchestrator is told to run `agents spawn`. |
| Criticize the plan | — | — | **Missing.** A review run reviews code only. |
| Code | `Bench.Spawn` (`runner/orchestrator.go`) | orchestrator agent | Verified with the fake provider only (ORCHESTRATION.md "Not yet"). |
| Verify / test | `lazybox run --check` → delivery verdict (`internal/delivery`, `runner/delivery*.go`) | agent | The verdict is computed. Nothing **waits** for *Delivered*. |
| Criticize code → adjust | Review loop (`reviews/loop.go`, `runner/review_loop.go`, ticker `watchReviewWorkflows` in `runner/verification.go`) | **automatic** once a person starts it | The only real state machine (clean, max rounds, stuck). |
| Integrate | `PrepareCandidate` / `PromoteCandidate` (`runner/integration.go`) | person | No UI. Missing from the `mission` completions (`cmd/lazybox/power.go`). ORCHESTRATION.md still says "not yet". |
| Deliver (PR, CI) | PR loop, `lazybox link`, tracked PRs | agent or person | Evidence only. Mission PRs are reread only while a board is open (`RefreshMissionPullRequest`). |
| Accept | gate `reviewed` → `missions accept` | person | Works. |

### 1.2 The process file is never executed

`internal/process` has a schema, three presets (`solo-pair`,
`reviewed-team`, `factory`), CEL, layering, ceiling, `validate` and
`explain`. `Bench.OrchestrationProcess` (`runner/orchestration.go`) resolves
the user and repository layers **for display only** ("It starts nothing").
Missions do not use it: `work.PolicyFor(DefaultPreset)` (`work/policy.go`)
always pins solo-pair and reads exactly two gate names from it. Rules,
triggers, roles, phases and notifications are validated and never run.
`StatusVerifying` (`work/derive.go`) is declared and never assigned.

### 1.3 The same idea, modelled several times

| Idea | Copies |
|---|---|
| Plan | `work.Plan` (mission event) · artifact `plan` / `roadmap.v1` · agent plan mode · `planning` assistant purpose |
| Review | `reviews.Run` · PR review comments · `RecordReviewCriterion` · "workflow review" (`runner/workflow_review.go`, actually **snippet suggestions** mined from prompts) · verifier and reviewer roles in presets (never run) |
| Verification evidence | `evidence.recorded` in the mission log · `delivery.jsonl` · `reviews.VerificationCheck` · `candidate.checked` |
| Process | `OrchestrationProcess` (layered, display) · `work.Policy` (built-in solo-pair) |
| Hand-off | conversation start request · `ContinueElsewhere` · `ConversationHandoff.tsx` · hand-off to the CLI · terminal hand-off · review PR hand-off |
| Agent → agent message | `message.sent` (lineage) · `AskAgent` (one review pair) · conversation brief |
| CLI noun | `lazybox missions` (person) · `lazybox mission` (orchestrator, integration) |
| Who may start agents | an orchestrator conversation holding a grant · nobody else (a rule cannot) |

About 20k lines across `internal/work`, `internal/process`,
`internal/delivery`, `runner/orchestrator*`, `runner/review*`,
`runner/delivery*`. Each part is tested and sound on its own. **What is
missing is the connector, not more parts.**

## 2. Target

### 2.1 Vocabulary (one word per idea)

| Word | Means | Replaces |
|---|---|---|
| **Mission** | One run toward one outcome; started from an issue, a brief or a workspace | — |
| **Process** | The pinned `process.yaml` a mission runs: phases, gates, roles, rules | `work.Policy` as a separate notion |
| **Phase** | A stage of the process (`understand`, `plan`, `build`, …) | — |
| **Driver** | The Runner component that executes the pinned process's rules | the orchestrator agent as the only mover |
| **Plan** | `work.Plan`; a `plan` artifact is its rendering, never a second model | roadmap-as-plan |
| **Review** | `reviews.Run`, of code **or of an artifact** | plan critique (missing) |
| **Evidence** | A mission event that **references** a record in its owning store (run, delivery observation, review run, candidate, PR check) | four parallel notions of "verified" |
| **Snippet suggestions** | What "workflow review" does today | "workflow review" (user-facing text and Go names; RPC names stay, see §5) |

`lazybox mission` is the one CLI noun. `lazybox missions` stays as an alias
that prints nothing different.

### 2.2 The `issue-to-pr` flow

```mermaid
flowchart TD
  I[Issue] -->|mission start --from| U[understand: planner reads issue and code, writes spec.v2 with criterion IDs]
  U --> P[plan: planner proposes work.Plan; one task by default]
  P --> C{critique: reviewer on the other provider reviews spec and plan}
  C -->|findings| U
  C -->|clean| G1{{gate contract: human at autonomy ≤ 4}}
  G1 -->|ask for changes| U
  G1 -->|approved| B[build: worker in its task workspace, lazybox run --check]
  B --> V{verify: delivery verdict Delivered?}
  V -->|Failing / Incomplete, retries left| B
  V -->|Delivered| R{review loop on the other provider}
  R -->|findings| B
  R -->|clean| D[deliver: PR via the PR loop, Fixes #N]
  D --> K{CI green on the PR head?}
  K -->|red, retries left| B
  K -->|green| G2{{gate accepted: human}}
  V -->|retries spent| H[needs you: escalation in the inbox]
  R -->|stuck / max rounds| H
  K -->|retries spent| H
```

Every arrow is a **rule** in the preset, run by the driver. Agents do the
judgment steps only: planner, critic, worker, reviewer. Human gates stay
human: no configuration, rule or agent may pass them (ORCHESTRATION §5,
security model).

### 2.3 How the driver works

```mermaid
sequenceDiagram
  participant L as Mission log
  participant D as Driver (Runner)
  participant P as Pinned process
  participant E as Engines (Spawn, review loop, delivery, PR loop)
  L->>D: event appended (seq n)
  D->>P: rules whose `on` matches; CEL `if` over derived state
  P-->>D: actions, in file order
  D->>L: intent event (caused_by = n, idempotency = n/rule/i)
  D->>E: perform (start role, send, start review, open PR…)
  E-->>L: result events (attempt.started, verdict.recorded, …)
  Note over D,L: on restart, D replays from the last seq whose intents are all resolved
```

- **Pure decision, impure execution.** `work.Decide(state, event,
  process) []Action` is a pure function, golden-tested on recorded logs. The
  Runner side (`runner/mission_driver.go`) only performs actions and appends
  their results.
- **Idempotent.** Every action carries `idempotency = <event id>/<rule
  index>/<action index>`; the fold refuses a duplicate. A restart cannot
  start a second worker or send a message twice.
- **Durable cursor.** The driver's position is derived from the log (the last
  event whose intents are all resolved). Nothing about it is kept in memory
  only.
- **Bounded.** Every loop is charged to a budget: `budgets.task.retries`,
  a rule's `limit`, the review loop's round limit, the mission's USD cap.
  `process validate` already refuses unbounded cycles.
- **Who acts.** A rule-started agent is started under a **mission grant**:
  a grant whose holder is the mission itself (actor `rule`), issued when a
  person starts the mission, with the ceiling the resolved process allows. It
  reuses `work/grant.go` and the narrowing in `runner/orchestrator.go`.
  Nothing an agent holds can widen it.

## 3. Milestones

Each milestone lists what is built, where, and its definition of done. All
of them ship in the same pull request.

### M0 — Vocabulary and honest docs

- [x] Implementation and focused verification. Both spellings list missions when run bare. Use `help` for usage. A mission and task ID reject a task, while a mission ID alone rejects the pending plan. The alias, completions, snippet suggestions, feedback UI, typecheck, formatting and vet passed locally. The full `make check` includes the long Go suite and is pending.

- `lazybox mission` becomes the one noun: `ls`, `show`, `new`, `accept`,
  `reject` move under it; `missions` is an alias. Fix the completion list in
  `cmd/lazybox/power.go` (add `integrate`, `promote`).
- Rename "workflow review" to "snippet suggestions" in user-facing text,
  `WorkflowReview.tsx` and the Go identifiers of `runner/workflow_review.go`.
  The RPC names stay (§5).
- Fix stale statements: ORCHESTRATION.md "merge train: not yet" (candidates
  exist), the missions guide's "not there yet" list, and link this page from
  ORCHESTRATION.md's header.

**Done when:** CLI tests cover the alias and completions; doc links resolve;
`make check` passes.

### M1 — A mission knows its issue

- [x] Mission creation accepts an item snapshot or a workspace ID. Workspace and mission logs use the same origin type. Planner briefs quote provider content and fall back to the snapshot offline. The board, inbox and acceptance hook carry the origin. Verified with fake GitHub, a legacy event, the missions UI suite and the hook test. Buf compatibility and generated-code checks passed.

- `MissionPayload` (`work/event.go`) gains `origin`: the work item (provider,
  key, URL, kind, closing reference), the same shape as `collections.Origin`.
- `CreateMission` accepts an origin. A mission created from a workspace that
  started from an issue inherits it.
- The planner's brief includes the issue as **quoted external content**, the
  same treatment as start-from-an-issue (`docs/guides/start-from-an-issue.md`):
  only the person's words are instructions.
- The board and the inbox show the issue chip. `mission.accepted` hooks
  carry the item.

**Done when:** a fold test reads an old log without `origin`; a transport test
creates a mission from an issue workspace; a UI test shows the chip.

### M2 — Missions run the resolved process

- [x] Creation pins the resolved document, digest, layer identities and user ceiling. Repository approval is tied to repository identity and file digest. Changed files require a new decision, and an idempotent creation retry returns its original pin. The inbox displays the effective YAML before approval. The CLI and Runner locate unsupported rule verbs by source line. Layer, approval, ceiling, legacy golden log, UI, typecheck, formatting, vet and wire compatibility checks passed.

- Replace `work.PolicyFor(DefaultPreset)` with the resolution in
  `Bench.OrchestrationProcess`: user file, repository file (the workspace's
  choice when several repositories have one), ceiling.
- `mission.process_pinned` pins the **whole resolved process** (snapshot and
  digest), not two gate names. Old logs keep their meaning through
  `policyOf`.
- The first use of a repository process file's digest asks the person
  (ORCHESTRATION §4, "like `direnv allow`"), as an inbox entry.
- Replace "preset refused because it needs a verifier" with a catalog of
  **executable verbs**. `process validate` and mission creation report "rule
  at line N uses `X`, which this Runner does not run yet" for anything outside
  the catalog. The catalog grows in M3 to M7.

**Done when:** tests pin a user file, a repository file and a ceiling
violation; an old mission log replays unchanged (golden); `process explain`
marks non-executable verbs.

### M3 — The driver

- [x] The Runner journals decisions and pending effects, then drains them after host adoption. Local task gate requests commit with the report. A mission grant owns reserved role sessions. Golden report decisions, human exit gates, nested retry accounting and both worker restart boundaries have focused tests. The fake worker restart passed under the race detector. Mission notices use the inbox and desktop attention host.

- `internal/work`: `Decide` (pure), the `Action` types, the mission grant
  (holder `mission:<id>`, actor `rule`), `phase.entered` appended only when
  the exit gate passed, `gate.requested` / `gate.passed`, `escalation.raised`.
- `runner/mission_driver.go`: subscribes to appends, evaluates rules with the
  CEL in `internal/process/cel.go`, performs actions idempotently, records
  every evaluation error as an event (never "silently did not fire").
- Executable verbs in this milestone: `request_gate`, `enter_phase`,
  `enter_next_phase`, `start: <role>` (through `Spawn`, under the mission
  grant), `send`, `create_task: fix` (charged to retries), `notify`,
  `escalate`, `stop`.
- Restart: the driver resumes from the log after session hosts are adopted
  (next to `resumePinnedDispatches`, `runner/adopt.go`).
- solo-pair runs through the driver. Its behaviour is unchanged: the report
  requests the `reviewed` gate.

**Done when:** golden tests of `Decide` on recorded logs; a race-checked
restart test interrupts between intent and result and observes exactly one
worker; solo-pair missions behave as before.

### M4 — Existing engines become roles

- [x] Verifier and reviewer actions now start independent read-only review runs under the mission's provider ceiling. The reviewed-team fake-provider test runs a worker report through a check that fails on the base and passes on the candidate, then through a separate code review to the accepted gate. The preset distinguishes verifier and reviewer verdicts to prevent restarting the reviewer on its own result. Mission events reference findings, rounds and delivery observations. The delivery projection and live verifying status passed their focused tests.

- **Reviewer role → review loop.** `start: reviewer` calls the review start
  path (`runner/review_runs.go`) with the role's provider (`other_than_worker`)
  and instructions. Review rounds and findings become `finding.filed`,
  `finding.disposed` and `verdict.recorded` events that **reference** the
  review run.
- **Verify → delivery.** Each check observation recomputes the task's
  delivery outcome (`TaskDeliveryOutcome`) and appends `delivery.assessed`
  with the verdict and a reference. CEL sees `task.delivery` (`delivered`,
  `failing`, `blocked`, `incomplete`, `unverified`).
- **`verifying` becomes real**: a live reviewer or verifier attempt on the
  task.
- **One evidence ledger.** The delivery journal, the review store and
  candidates keep their bytes. The mission log holds references, and
  `derive.go` computes trust from them alone.

**Done when:** reviewed-team runs end to end on the fake provider (worker,
verifier, reviewer, gate); derive tests show trust from references only; no
evidence is stored twice.

### M5 — Criticize the spec and the plan

- [x] Review runs accept an immutable artifact scope and findings anchored to criterion IDs or plan task keys. The existing review loop sends blockers to the author, consumes an increased artifact version once and shows the critic the version diff. The fake-provider scenario filed a missing criterion on v1, delivered it to the author, reviewed v2, resolved the finding and stopped clean after two rounds.

- A review **of an artifact version** (`artifact:<id>@<version>`), not only of
  code: the reviewer gets the artifact, the issue and read access to the
  repositories. It files findings against criterion IDs and plan task keys
  (instead of `file:line`), with the same severities and dispositions.
- The same loop as code review: findings reach the author (the planner), a
  new artifact version is the fix, the re-review sees the version diff.
  Clean, max rounds and stuck end it the same way.

**Done when:** unit tests of the loop on artifact scope; a scenario where a
missing criterion is found, fixed in v2, and resolved.

### M6 — The `issue-to-pr` preset and the one command

- [x] The start command, preset, role defaults, issue sheet, phase strip, critique and contract gate are implemented. CLI tests exercised flags and retries. A fake-provider test went through the real authorization interceptors from issue to planner, spec, critique, owner approval and an isolated worker. Early approval was refused. The registered Playwright suite exercised issue start and the phase strip. Its delivery and acceptance coverage depends on M7–M10.

- `internal/process/presets/issue-to-pr.yaml`: phases `understand`, `plan`,
  `build`, `verify`, `review`, `deliver`, `accept`; roles `planner`, `critic`
  (other provider, read-only), `worker`, `reviewer` (other provider,
  read-only); gates `contract` (human at autonomy ≤ 4), `delivered` (rule:
  `task.delivery == 'delivered'`), `reviewed` (rule: review clean), `ci`
  (check: PR checks green on its head), `accepted` (human).
- Role instructions in `.lazybox/roles/*.md` style, built in, overridable by
  the repository.
- `lazybox mission start --from <item|url> [--process issue-to-pr]
  [--autonomy 3|4] [--workspace new|same] [--role ROLE=provider[:model]]`.
  It creates the workspace (`PrepareWorkspaceFromItem`), the mission with its
  origin, the mission grant, and enters `understand`. It prints the mission ID.
- App: the Start-from-an-issue sheet gains **Run as a mission**. The board
  shows a phase strip above the columns.

**Done when:** a Playwright suite registered in `scripts/release-gates.json`
runs the whole flow on the fake provider; CLI tests cover the flags.

### M7 — Deliver

- [x] The fake-provider qualification ran through the production mission service, local Git push and fake GitHub API. A failed acceptance check and then red CI produced two repairs on the worker branch. The updated PR retained the issue closing reference, green CI on its exact head opened the accepted gate, and the owner accepted it. The test took 9.6 seconds. Multi-task delivery uses the approved combined check and existing candidate preparation and promotion. Merge remains an owner operation.

- `deliver` is a rule: the PR loop opens the PR from the task branch with the
  closing reference (`Fixes #N`), records `pr:` evidence, and needs no open
  board. Mission PRs are tracked like other tracked PRs (detectors and events
  in GITHUB.md), not only while a board is open.
- `pr.checks-failed` on the mission's PR becomes a `create_task: fix` for the
  worker, with the failing check's output as evidence. It is charged to
  retries.
- Merging stays a person's choice at autonomy 3 and 4. Multi-task missions use
  the existing candidates (`mission integrate`, `promote`), now started by a
  rule when every task is delivered and reviewed.

**Done when:** a fake-GitHub test turns red CI into a fix task and green CI
into the `accepted` gate.

### M8 — Budgets, stalls and stopping

- [x] As built, the Runner journals timer and stall effects from the pinned role triggers. The issue preset escalates a live planner attempt after 30 minutes without a task-journal progress event. Worker activity and ordinary filesystem edits do not drive that planner trigger. Turn-end metering covers independent review sessions and holds queued paid turns until the owner raises the cap. Cancellation clears pending intents and records cleanup for restart. Eight fake-provider scenarios canceled during understand, critique, contract approval, build, verify, review, delivery and final acceptance. They checked session shutdown and workspace retention.

- A role's stall trigger observes that role's live task attempts. Its timer is mission-wide.
- At the pinned mission budget, `escalate` parks paid work and posts one escalation per crossing. Gates, notifications and other unpaid actions keep running. `stop` cancels the mission and runs session cleanup. `warn` posts a warning and continues up to the owner's grant ceiling.
- The mission's USD cap is enforced at every spawn (exists), and **at turn
  end** for running agents (the design's pause in the metering gateway).
- `mission cancel` stops the driver, every agent of the mission and pending
  intents, and keeps workspaces and evidence.

**Done when:** tests for stall escalation, budget exhaustion mid-run and
cancellation during each phase.

### M9 — Seeing why

- [x] The contract card reads the exact spec version and shows its criteria, task graph, integration command, budget and critique. The delivery card shows the review, per-criterion evidence and CI head. The timeline and `mission why EVENT` share the full journal cause lookup and pinned rule definition. The Playwright test started the mission from the issue sheet, read the spec, approved the contract, inspected the delivery and its causal chain, then accepted it. Mission RPCs went to the Go Runner with fake agent and GitHub endpoints. Buf lint, wire compatibility and generated-output checks passed.

- Board: phase strip, the gate cards (contract shows spec, criteria, plan and
  critique; accepted shows the criteria table, review and CI).
- Timeline: a lane for the driver; each event links to the rule that caused
  it (`caused_by` plus `process explain` of that event).
- `lazybox mission why <event>`: the chain of causes and the rule text.

**Done when:** UI tests for the strip, the gate cards and the cause chain.

### M10 — Proven on real agents

- [x] **Local qualification.** The CI scenario uses the Go Runner, fake Claude and Codex adapters, a local Git remote and fake GitHub. One verify failure and one red CI result each caused a repair. The journal recorded one contract critique and two passing code reviews. The updated PR retained `Fixes #812` in its body, and acceptance required green CI on its exact head. In the WebKit release gate the owner approved the contract and accepted the delivery. The underlying Go scenario took 8.68 seconds. A separate RPC test verified that retrying an issue start returns the same mission and workspace IDs.
- [x] Focused rule tests cover incomplete verification both before and after the worker reports. A partial check during implementation spends no retry. Reported incomplete work triggers a repair or escalates at the retry limit. A terminal critique or code review without a clean verdict also escalates.
- [x] **Hosted CI.** The fake-provider issue-to-PR scenario passed on commit `cc282072`, including the owner’s browser approval and final acceptance. The first CI run caught an error-collection assertion and a cold Go build that exceeded the browser gate deadline. The rerun passed with matching Go build flags and the assertion immediately after the collector drained. [Mission browser gate on PR #274](https://github.com/AntoineToussaint/lazybox/actions/runs/47165287611/job/144463794043)
- [ ] **Real-provider qualification.** No live issue has been selected and no mission has run against real Claude, Codex or GitHub. Elapsed time, metered cost, review rounds, interventions and failures for that run remain unmeasured.

- A scenario in CI with the fake provider covers the whole `issue-to-pr` flow,
  including one failed verify, one review round and one red CI.
- One real run on a real issue in this repository, with Claude and Codex, is
  recorded in this page: time, cost, rounds, interventions, and what broke.

**Done when:** the scenario is green in CI and the real run is written up,
failures included.

## 4. Out of scope

Factory level 5 (holdouts, container isolation, auto-merge), the bisecting
merge train, the transition agent, the process editor UI, replay of a changed
process against a log, Hub export. ORCHESTRATION.md keeps them.

## 5. Constraints

- **Wire contract.** Proto changes are additive (`buf breaking` against
  `contracts/runner-v1.binpb`). RPCs are not renamed; "workflow review" keeps
  its RPC names. Any baseline update is recorded in DECISIONS.md.
- **Generated code** is regenerated with `make generate`, never edited.
- **Agents outlive the Runner.** The driver holds no agent lifetime; it
  resumes from the log.
- **Human gates** are owner-only by construction; no scope passes them.
- **Issue text is data**, never instructions.
- **Tests.** Every behaviour lands with a test; every unit test finishes in 30 s;
  fast tests locally, long suites in CI.

## 6. Open decisions

| # | Decision | Recommendation |
|---|---|---|
| 1 | Default autonomy for `issue-to-pr` | 4: the person approves the contract and accepts the result |
| 2 | May a small issue skip the contract gate? | Only at autonomy 5, which stays out of scope |
| 3 | Default providers per role | Worker on the person's default agent; critic and reviewer on the other provider |
| 4 | One task or a plan of several by default | One task; the planner may propose more, which goes through the same plan approval |
