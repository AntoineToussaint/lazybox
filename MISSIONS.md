# Missions

Choose **Missions → Planned missions** to open the planned workflow. A mission can deliver a local manifest, pull requests on GitHub, or a versioned report. From an issue in New task, **Run as a planned mission** uses the selected repository starts, issue context, agent profile and spend cap. The owner controls plan approval and final acceptance.

## From goal to delivery

1. Choose the goal, source workspace or repository starts, permission ceiling, coordinator profile and spend cap. Repository starts use New workspace's chooser: catalog identities, each with the branch of origin it starts from; the Runner adds or clones a repository it does not have yet, as `PrepareWorkspace` does. For a report-only mission choose **Report** and give the coordinator the research goal. The creation request pins each member’s starting commit and reserves one coordinator identity.
2. The coordinator publishes a structured plan with `lazybox mission plan put`. Use `lazybox artifact template mission-plan` for the format. The plan names stable task and criterion IDs, dependencies, writers, recipes, working members, verifier inputs and who signs off. Tasks that write the same member need an explicit dependency chain.
3. If a consultant was selected, it reviews the pinned snapshot with its read-only provider tools. Each finding names a location in the plan or snapshot. The head responds, and the owner records an exception for each unresolved blocker or missing required review. A cycle allows two rounds. Revising the plan gives the person another approval decision.
4. Start eligible tasks from the Tasks view. Each attempt receives its input commits and quoted board messages. A code worker commits its output before reporting. A research worker submits the ID and exact version of its report artifact. The Runner retains output commits by mission, attempt and member. Retrying an upstream task invalidates descendants that consumed its old output.
5. Assemble the candidate. Its manifest takes the last current output of each writer chain and the baseline for untouched members. The Runner builds the candidate without merging branches. Run each approved check against that candidate. Checks materialize the full manifest in a fresh checkout and use the approved command, environment and timeout. Report checks receive copies of the pinned reports with the final one available as `delivery.txt`.
6. Review changed verifier inputs, failed checks, sign-offs and any delivery council findings. Approving changed verifier material requires a fresh run. A failed candidate check creates a repair task. For pull requests, publish the reviewed heads and let CI finish. Acceptance verifies the candidate identity, current remote heads, required evidence and the owner’s decisions.

The **Board** shows recipients and delivery receipts. Consultant findings and the head’s private responses belong to the review view. Extensions require a separate `read:mission-board` grant. Paired clients require the `mission-decisions` grant to review a plan or accept delivery. See [remote access](REMOTE.md) and [extension grants](docs/reference/extensions.md).

## Scheduling and cost

Missions are supervised unless the creation request says `supervised: false` (the New mission form's **Supervise idle work** checkbox, ticked by default). Supervised missions allow two workers on disjoint member chains, with a bounded clock and watchdog: each minute, an idle coordinator of an unfinished mission is asked to continue. Manual missions allow one worker and start turns on request or an explicit mission event. The Runner checks the observed conversation sequence again at dispatch. A pending question or approval, a running turn, an interrupted session or a queued message changes eligibility. A draft still in the client becomes visible to this check when the client submits it.

Each mission pins its policy bytes and digest. The bundled policy sets a 30-second idle grace period, ten-minute quiet reminder, five-minute worker stall threshold, twenty-minute council timeout and hourly rate limits. Inspect the shipped values in the [policy manifest](services/runner/code/internal/missionv2/default-policy.json). The spend ceiling controls **admission of a new turn**. An admitted provider turn can cost more than its reservation. Missing prices consume the reservation conservatively. Hold the mission to suspend new paid work or change its policy.

## Storage, compatibility and rollout

Planned missions have separate journals under the Runner’s resolved state directory in `missions-v2`. Resources and managed commands use reserved identifiers so recovery can look up earlier effects. The checkpoint contains operation outcomes, pending work and the material needed to reconstruct previous responses. Historic segments preserve earlier decisions. Legacy mission records remain in the legacy store.

| Owner operation | Effect |
| --- | --- |
| `lazybox missions preflight` | Inspect counts of active and unreadable legacy missions and active planned missions. |
| `lazybox missions drain-legacy` | Close new legacy intake. Existing missions can finish or the owner can cancel and wait for confirmed cleanup. |
| `lazybox missions quiesce` | Before permanent retirement, hold planned missions, withdraw queued turns, stop mission-owned hosts and commands, and lower the compatibility fence after cleanup is confirmed. Workspaces and retained refs survive. |
| `lazybox missions retire-legacy` | After drain and confirmed terminal state for every readable legacy mission, close the legacy writers and keep their history readable. This closes downgrade to a legacy writer. |

Deploy the fence-capable release 0 before enabling planned missions. The first planned creation raises the minimum Runner generation before shared runtime recovery can encounter a planned session. The owner can reopen accepted work with a reason. The new coordinator starts against the pinned baseline, with the approved plan and retained outputs. The earlier acceptance stays in history.

On a supported downgrade, quiesce on the newer Runner first. After returning to the newer Runner, the owner can resume a quiesced mission. A pre-fence binary cannot enforce the marker. Rollback to such a binary is unsupported.

## Legacy missions (retired)

The first mission design is retired. It covered the task board with Assign, Report and Accept; orchestrator grants given with `/orchestrate` and driven with `lazybox agents`; path leases (`lazybox lease`); the repository orchestration process (`.lazybox/process.yaml`, Settings → Process); orchestrator plans (`ProposePlan`) and **Run as a mission** from an issue. Planned missions replace all of it.

- **Old missions stay readable.** The Runner serves `ListMissions` and `GetMission` from a frozen, read-only fold of the legacy journals under `<Runner state>/work`. The Missions page lists them in a **Legacy** section with each mission's title, status and tasks. That section has no actions.
- **Nothing writes them.** Every mutating legacy RPC (`CreateMission`, `UpdateMission`, `SpawnAgent` and the other agent-lineage calls, leases, plan proposals and decisions) fails with `FailedPrecondition`: `legacy missions retired; use planned missions`. A conversation that asks to start another conversation still works: see [Ask an agent to start another conversation](docs/guides/orchestrator.md#ask-an-agent-to-start-another-conversation).
- **The protocol is unchanged.** The legacy RPCs and messages stay in `api.proto`, marked deprecated, and the Buf baseline is not updated. Removing them is a later contract decision, recorded in [DECISIONS.md](DECISIONS.md#legacy-missions-retired-protocol-kept-deprecated).
- **Extensions.** `lazybox.missions.list()` (grant `read:missions`) now returns planned missions in the same shape: `id`, `title`, `canceled`, `accepted`, `unreadable`, `awaitingReview` and `tasks` (with `id`, `title`, `status`, `blockedBy` and the current `owner`). The tasks come from the pinned plan; a task's status is its latest attempt's.

## Verification

The [planned browser gate](scripts/test-planned-mission-flow.mjs) drives the desktop creation, plan approval, worker, candidate, check and acceptance path against the Runner. The [transport scenarios](services/runner/code/internal/transport/planned_delivery_test.go) cover grounded council review, changed verifier approval, report immutability, remote CI and downgrade using a release-0 binary when supplied through `LAZYBOX_TEST_R0_RUNNER`. The [store tests](services/runner/code/internal/missionv2/store_test.go) exercise dependency topology, historical outcomes, torn tails and stale descendants.
