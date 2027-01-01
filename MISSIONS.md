# Factory (Experimental)

Choose **Factory → New project** to start planning. A mission can deliver a local manifest, pull requests on GitHub, or a versioned report. From an issue in New task, **Run as a Factory project** uses the selected repository starts, issue context, agent profile and spend cap. The owner controls plan approval and final acceptance.

## Scope and recovery

Direct and roadmap launches use `GetFactoryDraft`, `SaveFactoryDraft` and
`ConfirmFactoryDraft`. The Runner rejects stale revisions and uses the
confirmed revision as its creation key. A retried confirmation reads the
project journal. A save using a fresh client request key can be replayed
with the same parent revision and payload after a lost reply. A damaged
journal blocks that draft. Unrelated draft slots can proceed independently.
Issue launches use the workspace preparation flow and a
stable request key for identical launch settings.

A report with repositories separates pinned audit sources from writable
members. `ReadMissionSource` resolves files from the assigned Git commits.
Audit workspaces have no source worktrees. The report requires file citations
for all selected sources. See [Audit repositories](docs/guides/missions.md#audit-repositories)
for the format and provider exposure. Repeated failures of the same delivery
criterion hold further dispatch until the owner intervenes.

## From goal to delivery

1. Describe the goal. **Continue** saves a Runner draft and suggests catalog matches without a paid turn. Select repositories directly or choose **Help me choose in chat** to send the goal and bounded catalog metadata to a separate read-only planning assistant on the displayed subscription, outside the project cap. Recommendations are checked against the current catalog and require an explicit selection. Choose **Start planning** to confirm. The coordinator opens in chat. **Advanced settings** lets you select a source workspace, delivery type, permission ceiling, coordinator profile and spend cap. Repository starts use New workspace's chooser: catalog identities, each with the branch of origin it starts from; the Runner adds or clones a repository it does not have yet, as `PrepareWorkspace` does. For a report-only mission choose **Attested report** and give the coordinator the research goal. The creation request pins each member’s starting commit and reserves one coordinator identity.
2. The coordinator publishes a structured plan with `lazybox mission plan put`. The coordinator receives the starter for the selected delivery. Use `lazybox artifact template mission-report-plan` for reports and `lazybox artifact template mission-plan` for code. Adapt the example checks to the goal. The report starter checks that `delivery.txt` contains data and leaves content review to the signer. The plan names stable task and criterion IDs, dependencies, writers, recipes, working members, verifier inputs and who signs off. An optional task field `milestone` groups related outcomes (trimmed, at most 128 UTF-8 bytes). Tasks that write the same member need an explicit dependency chain.
3. If a consultant was selected, it reviews the pinned snapshot with its read-only provider tools. Each finding names a location in the plan or snapshot. The head responds, and the owner records an exception for each unresolved blocker or missing required review. A cycle allows two rounds. Revising the plan gives the person another approval decision. When the pinned policy names a [consultant roster](#mission-policies), every role reviews in the same round, as its own read-only session on its own snapshot. A consultant never sees another role's findings, in that round or later rounds. The round closes when every role has submitted, or when the round times out. A role that did not submit is recorded as missing. Each finding carries its role. The head answers a finding by its role, and the owner's decision rows are prefixed with the role, such as `security/f1` or `design/missing-review`. For a criterion signed off by `reviewer`, every role must pass it.
4. Start eligible tasks from the Tasks view. Each attempt receives its input commits and a snapshot of relevant board messages, including an explicit indication when empty. Use `lazybox factory board` for a refresh. If an agent sandbox blocks the connection, the CLI suggests requesting local Runner access for that command. A code worker commits its output before reporting. A research worker submits the ID and exact version of its report artifact. The Runner retains output commits by mission, attempt and member. Retrying an upstream task invalidates descendants that consumed its old output.
5. Assemble the candidate. Its manifest takes the last current output of each writer chain and the baseline for untouched members. The Runner builds the candidate without merging branches. Run each approved check against that candidate. Checks materialize the full manifest in a fresh checkout and use the approved command, environment and timeout. Report checks receive copies of the pinned reports with the final one available as `delivery.txt`.
6. Review changed verifier inputs, failed checks, sign-offs and any delivery council findings. Approving changed verifier material requires a fresh run. A failed candidate check creates a repair task. Its worker receives the exit result, up to 512 characters of the approved expectation and the first eight verifier input patterns (up to 256 characters each). The check console stays with the coordinator. For pull requests, publish the reviewed heads and let CI finish. Acceptance verifies the candidate identity, current remote heads, required evidence and the owner’s decisions.

Delivery decisions are tied to the candidate ID, manifest and approved
plan. Each delivery review exception has its own `delivery/` key. A missing
review, unresolved concern, blocking finding or negative criterion result
needs an explicit owner decision before publication or acceptance. Mandatory
reviewer sign-offs always require a passing review. After upgrading, if a
stored review cannot be tied to the candidate, request a fresh review cycle.
An intermediate audit report promoted to final delivery needs fresh evidence.

The **Board** shows recipients and delivery receipts. Consultant findings and the head’s private responses belong to the review view. Extensions require a separate `read:mission-board` grant. Paired clients require the `mission-decisions` grant to review a plan or accept delivery. See [remote access](REMOTE.md) and [extension grants](docs/reference/extensions.md).

On macOS, isolated checks can read Homebrew's OpenSSL configuration file
so Homebrew Node can start. This read permission covers only `openssl.cnf`
in the OpenSSL configuration directory. It excludes adjacent private keys
and certificate stores.

## Scheduling and cost

Missions are supervised unless the creation request says `supervised: false` (the New mission form's **Supervise idle work** checkbox, ticked by default). Supervised missions allow two workers on disjoint member chains, with a bounded clock and watchdog: each minute, an idle coordinator of an unfinished mission is asked to continue. Manual missions allow one worker and start turns on request or an explicit mission event. The Runner checks the observed conversation sequence again at dispatch. A pending question or approval, a running turn, an interrupted session or a queued message changes eligibility. A draft still in the client becomes visible to this check when the client submits it.

Each mission pins its policy bytes and digest. The bundled policy sets a 30-second idle grace period, ten-minute quiet reminder, five-minute worker stall threshold, twenty-minute council timeout and hourly rate limits. Inspect the shipped values in the [policy manifest](services/runner/code/internal/missionv2/default-policy.json). The spend ceiling controls **admission of a new turn**. An admitted provider turn can cost more than its reservation. Missing prices consume the reservation conservatively. Hold the mission to suspend new paid work or change its policy.

## Mission policies

A policy sets the prompts, timings and limits a mission runs under, and optionally its consultant roster. The **Project policy** picker in Advanced settings lists the built-in policy and every installed one. The mission pins the chosen policy's bytes and digest at creation. Editing or deleting the file later never changes a mission that pinned it. A creation request that names a digest which is no longer installed is refused with that reason. Only **Mission controls → Pinned policy** changes the policy of a held mission.

Install a policy by placing a `.json` file in the `mission-policies` folder under the Runner's resolved state directory (the `missionPolicyDirectory` Runner setting overrides it). `ListMissionPolicies` reads the folder on every call, so the form shows a new or edited file the next time it opens. The Runner lists at most 64 files. It skips hidden files, links and subdirectories. A file that is larger than 64 KiB or is not a valid policy is still listed, with the reason, and cannot be chosen.

A policy file is a `mission-policy.v1` document. Start from the [built-in policy](services/runner/code/internal/missionv2/default-policy.json) and add the optional fields you need:

```json
{
  "schema": "mission-policy.v1",
  "id": "council",
  "version": 1,
  "name": "Design, security and test council",
  "description": "Three consultants review every plan revision.",
  "consultants": [
    {"role": "design", "prompt": "Review the architecture and interfaces."},
    {"role": "security", "prompt": "Review authentication, secrets and input handling."},
    {"role": "test", "prompt": "Review whether the checks prove the done-when criteria."}
  ],
  "coordinatorPrompt": "…", "taskPrompt": "…", "wakePrompt": "…",
  "idleGrace": "30s", "quietReminder": "10m", "watchdog": true, "workerStall": "5m", "roundTimeout": "20m",
  "noProgressLimit": 3, "startsPerHour": 12, "wakesPerHour": 12
}
```

| Field | Rule |
| --- | --- |
| `schema`, `id`, `version` | `mission-policy.v1`, a lowercase identifier, and a positive integer. |
| `name`, `description` | Optional labels for the picker. A name is at most 80 bytes and a description at most 1 KiB. |
| `consultants` | Optional roster of up to four roles. Each `role` is a unique lowercase identifier, and each `prompt` is non-empty and at most 8 KiB. Every role runs on the mission's consultant profile and model. Without a roster, the mission has one unnamed consultant, as before. The roster applies only when the mission has a consultant profile. |
| Prompts | `coordinatorPrompt`, `taskPrompt` and `wakePrompt` are required. |
| Durations | `idleGrace`, `quietReminder`, `workerStall` and `roundTimeout` are Go durations between one second and one day. All seats of a round share `roundTimeout`. |
| Limits | `noProgressLimit`, `startsPerHour` and `wakesPerHour` are between 1 and 60. |

Unknown fields are refused. A Runner from before rosters cannot read a policy that uses `name`, `description` or `consultants`. After a downgrade, that Runner holds any mission that pinned such a policy because the pinned policy is unavailable.

## Storage, compatibility and rollout

Planned missions have separate journals under the Runner’s resolved state directory in `missions-v2`. Resources and managed commands use reserved identifiers so recovery can look up earlier effects. The checkpoint contains operation outcomes, pending work and the material needed to reconstruct previous responses. Historic segments preserve earlier decisions. Logs of legacy missions that an earlier Runner wrote under `<Runner state>/work/missions` are left on disk; nothing reads them.

| Owner operation | Effect |
| --- | --- |
| `lazybox missions preflight` | Inspect counts of active and unreadable planned missions, whether they are quiesced, and whether legacy retirement closed the downgrade. |
| `lazybox missions quiesce` | Hold planned missions, withdraw queued turns, stop mission-owned hosts and commands, and lower the compatibility fence after cleanup is confirmed. Workspaces and retained refs survive. Refused on an installation where the owner retired legacy missions with an earlier Runner (`<Runner state>/work/legacy-retired`): that decision closed the downgrade and still stands. |

Deploy the fence-capable release 0 before enabling planned missions. The first planned creation raises the minimum Runner generation before shared runtime recovery can encounter a planned session. The owner can reopen accepted work with a reason. The new coordinator starts against the pinned baseline, with the approved plan and retained outputs. The earlier acceptance stays in history.

On a supported downgrade, quiesce on the newer Runner first. After returning to the newer Runner, the owner can resume a quiesced mission. A pre-fence binary cannot enforce the marker. Rollback to such a binary is unsupported.

## Legacy missions (retired)

The first mission design is retired. It covered the task board with Assign, Report and Accept; orchestrator grants given with `/orchestrate` and driven with `lazybox agents`; path leases (`lazybox lease`); the repository orchestration process (`.lazybox/process.yaml`, Settings → Process); orchestrator plans (`ProposePlan`) and **Run as a mission** from an issue. Planned missions replace all of it.

- **Old missions are no longer shown.** The Runner does not read the legacy journals under `<Runner state>/work/missions`, and the Missions page, `lazybox mission` and the protocol have no legacy list. The files stay on disk: nothing deletes them.
- **The legacy protocol is removed.** `ListMissions`, `GetMission`, `CreateMission`, `UpdateMission`, the agent-lineage calls (`SpawnAgent`, `AgentMissionBoard`, `ListAgentLineage`, `SendAgentMessage`, `WaitAgents`, `StopChildAgent`, `ReportAgentTask`), `ProposePlan`, the lease calls and the orchestration-process calls are gone from `api.proto` with their messages, as are the `drain-legacy` and `retire-legacy` maintenance operations. A client older than this release that still calls one gets `Unimplemented`. The decision is recorded in [DECISIONS.md](DECISIONS.md#legacy-mission-protocol-removed). A conversation that asks to start another conversation still works: see [Ask an agent to start another conversation](docs/guides/orchestrator.md#ask-an-agent-to-start-another-conversation).
- **Extensions.** `lazybox.missions.list()` (grant `read:missions`) returns planned missions in the shape extensions read before: `id`, `title`, `canceled`, `accepted`, `unreadable`, `awaitingReview` and `tasks` (with `id`, `title`, `status`, `blockedBy` and the current `owner`). The tasks come from the pinned plan; a task's status is its latest attempt's.

## Verification

For UI work, include a reproducible [dogfood journey](RELEASE_GATES.md#dogfooding-a-session)
in the acceptance criteria. Require the corresponding CI gate on the proposed
revision and record a separate UX judgment with the observed screens. A fresh
Factory verifier checkout needs provisioned dependencies and a browser to run
a Playwright gate offline. Until those are available, keep that evidence in CI
and the review step. A simulated handoff does not verify the Runner itself.

Run `make factory-trial` for a disposable end-to-end exercise. It builds
the standalone Runner, CLI and worker, creates a private home and Git
repository, and drives a signed-addition goal through the CLI. It needs
Node on the verifier's system path and the platform verification sandbox.

The trial scripts the owner and provider responses. The first worker
commits an incorrect implementation. The real check must reject it for
the expected reason and open a repair. A second worker must receive the
failed expectation in its assignment and fix the inherited commit.
Acceptance requires a different delivery manifest, the same verifier
and a passing check. The trial verifies the original checkout is clean,
stops its Runner and removes the temporary files. It uses no subscription
and makes no changes to Dev or Working.

### Live Factory trial

`make factory-trial-live` uses the installed Codex CLI and the signed-in
profile selected by `CODEX_HOME`. It sends the sample task to the provider
and consumes subscription usage. The Runner has a temporary home and
repository. Codex keeps its normal profile state. The six-minute exercise
uses manual dispatch with a $2 admission cap. An admitted turn can cost
more. The deterministic trial above remains the default offline exercise.

The operator script checks the proposed task scope, signoffs and exact
verification command before approving this disposable plan. A real worker
must repair the seeded bug and commit feedback in `FRICTION.md`. The
operator checks the changed paths, verifier and manifest before acceptance.
The transcript includes the feedback and observed requests. The sample
repository and Runner state are deleted on exit.

Agents run with Ask permissions. The trial prints its temporary endpoint
path and session IDs. An operator can inspect a waiting session with
`bin/lazybox debug SESSION --json --endpoint ENDPOINT` and review each
pending command before using `bin/lazybox approve SESSION --endpoint ENDPOINT`
or `bin/lazybox deny SESSION --endpoint ENDPOINT`. Keep the endpoint file
private. Use the trial endpoint for every operator command.

The [planned browser gate](scripts/test-planned-mission-flow.mjs) drives the desktop creation, plan approval, worker, candidate, check and acceptance path against the Runner. The [transport scenarios](services/runner/code/internal/transport/planned_delivery_test.go) cover grounded council review, changed verifier approval, report immutability, remote CI and downgrade using a release-0 binary when supplied through `LAZYBOX_TEST_R0_RUNNER`. The [store tests](services/runner/code/internal/missionv2/store_test.go) exercise dependency topology, historical outcomes, torn tails and stale descendants. The [roster scenario](services/runner/code/internal/transport/planned_roster_test.go) covers blind review by several roles, per-role findings, a round that stays open until every role reports, and a policy pinned by digest while its file is edited.
