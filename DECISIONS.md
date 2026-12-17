# Lazybox V2 decisions

This log separates direction confirmed in the design discussion from implementation proposals. A proposal becomes an implementation decision when its rationale, alternatives, and validation evidence have been reviewed and recorded. Changes remain explicit so older V1 assumptions cannot silently settle V2 behavior.

## Confirmed direction

**2026-11-09 — C19 (user direction):** make development from the phone the target,
with intentionally different phone, iPad and laptop/multi-display experiences.
Remote continuity and mobile UX enter the first release. This supersedes the
November 3 mobile deferral; C17's external Hub ownership remains in force.
[Device experience](DEVICE_EXPERIENCE.md) proposes the interaction and integration
contract. The [audit](audits/2026-11-09/README.md) records current evidence; it does
not approve a Hub API, backend framework replacement or the staged workflow.

| ID | Decision | Consequence |
| --- | --- | --- |
| C01 | Start with the core problems of coordination, continuity, and usable visual work. | The first release follows the [reference journey](PRODUCT.md#the-reference-journey). |
| C02 | Support several humans and several collaborating agents from the beginning. | Individual identity, attribution, concurrent actions, and shared decisions are foundational. |
| C03 | Support starting in one place and finishing elsewhere. | Remote execution, portable evidence, reconnect, and personal context restoration enter the MVP. |
| C04 | Build a smart desktop environment with independent windows and multiple screens. | Native interaction and display adaptation are tested early. |
| C05 | Make UI development practical through visual components and running applications. | The MVP includes a real preview, annotated feedback, and revision-aware review. |
| C06 | Separate coordination and execution into Hub and Runner. | The Hub has the shared view; Runners own worktrees, processes, agents, and development services. |
| C07 | Support local and remote deployment. | The same component contracts apply in both topologies. |
| C08 | Audit every V1 implementation brought into V2. | Reuse requires [recorded admission evidence](REUSE_AUDIT.md). |
| C09 | Create a dedicated planning folder, full roadmap, and explicit MVP definition. | This folder is the V2 planning entry point. |
| C10 | Preserve shared shell output: agents can inspect command output while humans watch it in live consoles through a simple publishing workflow. | The log pipe, shared command identity, replayable consoles, and output access are MVP requirements. |
| C11 | Use Go for Hub/Runner, a shared TypeScript client core, React for desktop/web surfaces, Tauri for the desktop host, and Expo/React Native for iPhone. | [Stack](STACK.md) records the selected direction; framework and adapter integration tests remain open. |
| C12 | Treat product views as reusable surfaces with shared, personal, and per-view state ownership. | Detaching or restoring a console cannot create another execution or redirect another window's navigation. |
| C13 | Support multiple subscriptions/accounts and continue work when the current one has no capacity. | Account profiles, credential isolation, verified resume, and checkpoint handoff are foundational execution requirements. |
| C14 | Start repository work from a Runner repo library; a Collection contains one or more repositories and their worktrees, and coding sessions attach to it. Confirmed 2026-10-29. | Single-repo starts use a one-member Collection through a direct shortcut. Selecting a Collection changes the view; Git mutations remain explicit. See [Collections](COLLECTIONS.md#agreed-entry-model). |
| C15 | Use Claude Code and Codex as LLM providers for application features as well as coding agents. Confirmed 2026-10-29. | Help, planning, and summaries share the provider boundary, selected account, streaming, and cancellation. Their requests do not implicitly provision worktrees or grant execution tools. See [provider use modes](INTERFACES.md#provider-use-modes). |

| C16 | Start Settings in the main workspace with Subscriptions as its first tab. Confirmed 2026-10-29. | Add Claude/Codex profiles and show each account’s provider-reported usage. Missing data stays explicit; subscription allowance and session cost remain distinct. |

## Current scope corrections — 2026-11-03

- **C17 (user direction):** build the shared Hub in a separate platform, not here.
  Local workflow experiments must not quietly become a competing Hub or claim
  distributed ownership. This supersedes older repository-placement assumptions.
- **C18 (user direction):** the workspace is the primary UI unit, with multiple
  conversations and a unified repository picker. A physical checkout is an
  implementation resource, not a separate product identity or mandatory library
  registration step. This supersedes C14's user-facing Collection/library flow.
- **D14 (review proposal, not an implemented guarantee):** preserve native
  harnesses and introduce a narrow workspace coordination domain; separate task,
  assignment, attempt, evidence and integration; start with one writer per
  mutable checkout, and admit isolated parallel writers only after L1/L2.
  [Rationale and alternatives](ARCHITECTURE.md#critical-coordination-review--2026-11-03).
- **D15 (review proposal):** role/model policies and evidence-backed completion
  precede automatic routing, arbitrary workflow plugins or a general agent mesh.
  Measure a single-agent baseline and expose unsupported capabilities explicitly.

The isolated workflow board experiment is not a disposition of D03, D07 or D08.
It proves useful wiring and interactions, not fenced execution or verified
integration. No framework replacement or external Hub API was selected by this review.

## Remote control — 2026-11-16

- **D16 (user direction, implemented as a first increment):** control a local
  Runner from a phone. Transport: `tailscale serve` (tailnet-only HTTPS,
  WireGuard end to end, never Funnel) in front of a loopback-only device
  gateway that accepts paired device credentials alone. Pairing: one-time,
  five-minute QR offer; the phone's non-extractable ECDSA P-256 key; 15-minute
  credentials from signed single-use challenges; explicit read/respond/start
  grants; revoke ends access at the next request. A LAN TLS listener was
  rejected (no trusted origin on a phone, LAN exposure); a relay with Noise IK
  is deferred to the native app, where the Runner key can be pinned in signed
  code. Reopen if Tailscale is unacceptable as a dependency. See [Remote](REMOTE.md).

## Memory admission for managed commands — 2026-12-01

- **D17 (agent proposal answering a user requirement; implemented in the
  Runner and on the wire; the owner confirms the defaults):** a Runner
  starts a managed command only while there is memory for it.
  *Evidence.* An agent started a 40-service stack through one managed command
  (104 Postgres backends, 52 Python processes, 8.4 GB in the container VM,
  swap nearly full) and the machine stopped answering, the Runner environments
  with it. The Makefile throttles builds; nothing bounded what agents launch.
  *Chosen behaviour.* Before starting a command with an argv
  (`commands.Manager.Start`), the Runner asks two things: is the machine's
  kernel at its **critical** memory pressure level, and do this Runner's
  unfinished managed commands already hold the **command memory budget**
  between them (the resident memory of each command's process tree, measured
  when asked). If either, the command is registered and listed but not
  started: its status says `queued` with the reason, naming the heaviest
  command and what it holds. Queued commands start first-asked-first, one each
  time the queue is looked at (when a command ends, and every five seconds),
  so the one just started shows its memory before the next goes. Stopping a
  queued command ends it without running it. A command still queued when its
  Runner goes away is finished as never started (its environment is not
  journalled, so no later Runner can start it). The budget is
  `commandMemoryBudget` in the Runner configuration, in bytes; omitted or
  zero, it is half of the machine's physical memory. A measurement that fails
  holds nothing back.
  *What it never does.* It never stops, signals or slows a command that runs:
  agents and their commands outlive the Runner
  ([Session hosts](SESSION_HOSTS.md)), and a limit that kills work to protect
  the machine would trade one outage for another. The person stops the
  heaviest command, which the queue reason and the process inventory name.
  *Alternatives rejected.* (1) Kill or freeze the heaviest command under
  pressure: breaks the boundary above and loses work. (2) A count limit only
  (`maxLiveCommands`): one command was enough to take the machine down.
  (3) Refuse the command with an error: the agent retries in a loop, and the
  person sees nothing waiting. (4) Reserve a declared size per command: no
  caller knows it, and a wrong guess either blocks light work or admits heavy.
  (5) Queue at the kernel's *warning* level: a development laptop sits there
  for hours, and all commands would wait.
  *Known limits, stated so nobody takes this for more.* Memory is measured,
  not predicted: commands started together are each admitted before any of
  them has grown. Memory a command causes outside its process tree (a
  container VM, a database daemon it talks to) is not attributed to it; only
  the machine's critical level catches that, and only for the commands that
  come after. So this would not have stopped the stack in the evidence from
  starting; it stops the Runner from adding to it. A pipe (`lazybox run`,
  `lazybox log`) is not admitted this way: its program is started by the CLI,
  not by the Runner. Pipes need the same check in the CLI before it runs the
  program; open.
  *On the wire.* `CommandStatus.queued` (field 23, additive) carries the
  reason; the console says *Queued · …* for such a command, never *Running*.
  *Reopen if* queued commands are seen to wait while the machine has memory
  (the budget default is wrong), or a machine goes down again with commands
  admitted in a burst (then admission needs a reservation, not a measurement).
  Affected: Runner execution (V2 008), [resource ownership](RESOURCE_OWNERSHIP.md#admission-configuration).

## Missions redesign — minimum Runner generation

Generation 0 introduces a startup compatibility check for shared Runner state.
After acquiring the environment's Runner lock and before opening session,
command or workspace stores, the Runner reads `compat.json` in the configured
state directory. A missing file means legacy state. A present file must contain
a nonnegative integer `minRunnerGeneration`. An unreadable or invalid marker,
or a minimum above the binary's generation, stops startup with an error.

Ship this reader before introducing state that requires generation 1. The
first v2 mission must durably raise the minimum before it creates shared
resources. Once that happens, rollback to a binary predating generation 0 is
unsupported because it cannot enforce the marker. Lowering the minimum
requires a compatible Runner to quiesce v2 work first.

## Proposed implementation defaults

These defaults make the plan concrete. They remain proposals until their validation gates pass.

| Topic | Proposed default | Resolution gate |
| --- | --- | --- |
| Shared authority | One authoritative Hub per collaboration space. | M0 protocol and failure walkthrough. |
| Initial layout | D01: Codefly Runner service Go module and root npm workspace under `v2/`. | Runnable local bench; production Hub/Desktop behavior open. |
| Language and framework selection | Selected in C11; Go services, React/TypeScript client, Tauri desktop, Expo iPhone. | D02 and D12 track validation; V1 code remains unaudited. |
| Docking | Evaluate Dockview for desktop/web panel layouts; implement native detachment through a platform host interface. | V2 003 |
| RPC | Runner: Codefly `go-grpc`, one gRPC implementation and a generated Connect listener. Hub/Runner control remains proposed. | D04; local browser consumption verified. |
| First platforms | macOS Desktop; macOS and Linux Hub/Runner; Linux remote reference deployment. | Native experiment and deployment baseline. |
| First agents | Claude Code and Codex, each through a verified structured adapter. | Adapter conformance experiment. |
| Agent runtime | Structured bidirectional headless sessions with actual protocol requests and responses; terminals for command consoles and interactive shell programs. | D11 and V2 008 |
| Tracker | Initial GitHub linkage and explicit integration, respecting tracker/workspace continuity. | Provider audit and controlled integration test. |
| Shared persistence | Transactional Hub store with durable mutation/event records. | D04 and storage audit. |
| Artifacts | Durable metadata plus Hub-accessible blob storage for saved evidence. | D06 |
| Placement | Explicit Runner selection and capacity reservations first. | M2 |
| Initial roles | Maintainer and contributor, plus bounded agent/Runner credentials. | D05 |
| Disconnected desktop | Cached reads and unsent drafts; shared writes resume after reconnection. | M1/M4 |
| Execution continuity | Reconcile known attempts; no automatic process migration. | M2 partition tests. |

## Decisions required before implementation

### D01 Repository and implementation boundary

**Status:** source layout selected and scaffolded. **Needed for:** V2 007.

**2026-11-16: own repository.** V2 moved out of the V1 repository (since
retired and not published) into this one, imported without history, with the
former `v2/` folder as the repository root; `v2/` in older records means this
root. Native identifiers (`ai.lazybox.v2.*`), `LAZYBOX_V2_*` settings, the
wire namespace and every state location are unchanged, so existing Dev and
Working installations keep their state. The Runner's Go module path changed from
`github.com/AntoineToussaint/lazybox/v2` to `github.com/AntoineToussaint/lazybox/services/runner/code`: a path
ending in `/v2` is a major-version suffix, which Go resolves only for a module
at the repository root or in a `v2/` directory, so it never named where the
module is. The new path does. The proto `go_package` follows, and the
`contracts/runner-v1.binpb` baseline's `go_package` option was rewritten to
match: an option change with no wire effect, which keeps `buf breaking`'s FILE
rules, FILE_SAME_GO_PACKAGE included, in force.

Use an independent Runner Go module at `services/runner/code/go.mod` and an npm workspace at `package.json`. On 2026-10-27 the Runner adopted the user-requested Codefly `go-grpc` service layout; its generated composition and listener lifecycle replace the initial root-module scaffold. [Source structure](STRUCTURE.md) defines executable composition roots, Hub/Runner internals, provider-neutral interfaces, account profiles, checkpoints, service schemas, generated contracts, shared clients, platform applications, and tests. The user authorized scaffolding this structure after accepting the stack direction.

The initial scaffold imported no V1 implementation. The current Runner uses Codefly and the supported provider integration dependencies; React and the Claude SDK are pinned in the npm lockfile. The native Tauri host has its own Cargo manifest, lockfile, and checks and shares AgentWindow through a platform-supplied fetch transport. Dependency isolation and framework admission must continue to be checked as implementation lands.

Decide naming for configuration and storage independently of V1's existing versioned paths. Capture coexistence, versioning, and a future repository split if needed.

### D02 Desktop technology and window ownership

**Status:** stack and state ownership selected on 2026-10-25; native integration validation open. **Needed for:** V2 003 and V2 004.

Use React/TypeScript surfaces in a Tauri host, with a small Rust native layer. The shared TypeScript client core also serves web and the Expo/React Native iPhone app. [Stack](STACK.md) defines shared Hub records, personal working context, and independent surface/device state. This supersedes the earlier unspecialized Tauri/TypeScript evaluation and the conversational Svelte suggestion.

Evaluate Dockview for layout within windows. Native Tauri detachment, focus, multiple physical displays, browser previews, screenshot annotation, and restoration require their own proof. The first native test detaches a live console, closes its original host, and restores its view after reconnect and display changes while execution continues.

Decision basis: the user accepted this direction in the design discussion. The alternative native Rust UI approach was discussed; browser and mobile sharing favor the selected shared application layer. Reopen if required native behavior, preview access, or measured interaction budgets cannot be met. No native experiment has yet validated this selection.

### D03 Work and execution state machines

**Status:** open. **Needed for:** V2 002 and M1.

Settle work readiness, dependency satisfaction, ownership, result proposal, review, acceptance, integration, failure, and reopening. Define execution observation separately, including unknown state and replacement attempts. Specify how actor identity and source revisions bind each transition.

Use explicit transition tables and example races before encoding the model.

### D04 Protocol and durable change delivery

**Status:** open. **Needed for:** V2 005 and M1.

The Runner now uses Codefly `go-grpc:0.1.70` (0.1.69 until 2026-11-16, whose listeners bound every interface): Protobuf with generated Go/TypeScript clients, one native gRPC service implementation, and Codefly's Connect listener transcoding to that same implementation. The user requested reusing this service framework on 2026-10-27. The local React browser path has runtime evidence. Use unary commands and server streams for browser clients; evaluate a Runner-initiated gRPC bidirectional control stream for Hub/Runner traffic. [Interfaces](INTERFACES.md) records the proposal. Browser and iPhone streaming behavior must be verified rather than assuming native gRPC is portable to them.

Settle schema generation, capability negotiation, event ordering, snapshot boundaries, replay retention, and cursor recovery. Define idempotency and conflict semantics independently of transport.

Specify separate flow control for shared records, process output, preview traffic, and artifact transfer. Establish bounded buffers and the sequence of durable writes and acknowledgements.

### D05 Identity and operation authority

**Status:** open. **Needed for:** V2 102 and Runner enrollment.

Choose local and remote enrollment, human login, device binding, Runner trust, membership, revocation, agent scopes, and maintainer/contributor operations. Decide which principal owns source-control actions and execution credentials.

The same individual must be recognizable from another device. A shared server token cannot substitute for distinct human authorship.

### D06 Preview routing and durable artifacts

**Status:** open. **Needed for:** V2 004 and V2 206.

Choose endpoint discovery, remote reachability, authentication, preview origin boundaries, WebSocket support, capture, artifact transfer, and retention. Decide which saved evidence must be uploaded before it is advertised as available.

Prove the proposed route with a real application from another computer. V1's relay and encrypted transport remain candidates to audit if selected.

### D07 Runner disconnection and fencing

**Status:** open. **Needed for:** V2 202 and V2 205.

Define assignment epochs, deduplication, heartbeat interpretation, disconnected execution policy, capacity reservations, and reconciliation. Specify how an old attempt is prevented from integrating after a reassignment.

Define when an operator can declare an execution lost and what evidence is required before dispatching another writer. Timeout alone cannot prove that an old process stopped editing.

### D08 Review and integration authority

**Status:** open. **Needed for:** V2 305 and V2 306.

Define which evidence and source revision an acceptance covers, how findings are resolved, what changes invalidate review, and who can request integration. Specify ambiguous provider outcomes and recovery after a response is lost.

### D09 MVP workload and performance budgets

**Status:** open. **Needed for:** V2 007 and V2 503.

Calibrate the [proposed benchmark and targets](MVP.md#scale-and-responsiveness), record hardware and network conditions, and freeze the initial budgets. Distinguish control-plane simulation from real-agent and native interaction evidence.

### D10 Migration and retirement

**Status:** deferred until after the first working journey. **Needed for:** V2 803 and V2 804.

Choose which V1 records and workflows to migrate, how provenance is preserved, and how imports can be validated, resumed, and reversed. Define coexistence and support boundaries before retiring a V1 path.

### D11 Agent runtime and shared command output

**Status:** proposed direction; integration details open. **Needed for:** V2 008, before the main Desktop prototype.

Evaluate structured bidirectional sessions for repeated messages, images, queueing, supported steering, interruption, questions, approval responses, and resume. Candidate integrations are Codex app-server and Claude Agent SDK streaming input. Pin tested versions and record advertised versus demonstrated capabilities.

Prove the [shared command contract](EXECUTION.md), including pipe publication that retains output access for the agent, live human consoles, managed command lifecycle, background services, and reconnect. Decide how each harness's shell tools publish or delegate execution without bypassing its operation authority.

The reviewed V1 approval handler in `crates/server/src/agent_runs.rs` currently turns a decision into ordinary message text. Audit the actual protocol response path; message delivery alone cannot establish approval resolution. V1's log pipe currently drains stdin to a tailed file, so preservation of agent-facing output must be verified explicitly when adapting it.

### D12 Service language and shared application core

**Status:** selected on 2026-10-25; implementation validation open. **Needed for:** V2 007 and later service packages.

Implement Hub and Runner in Go with the standard HTTP foundation. Share TypeScript protocol clients, record models, reducers, commands, and suitable interaction logic across desktop, web, and iPhone. Keep native APIs behind platform host interfaces. A supported provider SDK may use a small supervised worker in its required language; the generic Runner remains Go.

Decision owner: the user, through acceptance of the stack recommendation. Rationale: service maintainability and the user's Go preference, while visual surfaces share a productive web ecosystem. Rust service continuity was considered; there is no measured service requirement establishing its necessity. Actual performance, dependency boundaries, and provider integration remain unverified. A Go port of V1 behavior still requires a scoped reuse audit.

Affected packages include V2 007, V2 008, M1 through M4, and V2 805. Reopen if concrete integration or measured workload requirements invalidate the selected boundary. Database technology remains a separate persistence decision.

### D13 Subscription selection and session continuation

**Status:** local mechanism implemented 2026-10-29; live multi-account validation and distributed policy remain open. **Needed for:** V2 008 and Runner execution.

Account/subscription profiles are explicit execution context from the first agent contract. Pin attempts to a profile; detect and classify capacity/authentication failures; choose an eligible replacement; preserve shared work identity. Prefer verified native resume and fall back to an attributable checkpoint handoff where necessary.

On 2026-10-29 the user explicitly required authenticating each subscription once
and rotating without repeated login. The local implementation selects only
from an explicitly enabled same-provider pool and retains credentials in
isolated contexts. It closes and confirms the old native process before a
portable checkpoint handoff inside the same Runner execution. No global login
is changed and native cross-account resume is refused. Native permissions are
inherited for coding sessions; explicit restrictions remain pinned. Account
renewal/removal UI and validation with two real paid subscriptions remain open.

[Subscriptions](SUBSCRIPTIONS.md) defines required credential isolation, predecessor fencing, state capture, sibling-session behavior, and real-provider evidence. A logout/login may preserve resumability in some environments but is not assumed to be safe for concurrent sessions or portable across profiles. Test the actual supported integration before advertising a capability.

## Recording a resolved decision

For each resolved entry, add the date, decision owner, chosen behavior, alternatives considered, rationale, experiment or audit evidence, affected roadmap packages, and conditions that would reopen it. Update the relevant product, architecture, or MVP document in the same change so the log and working plan remain aligned.

## Planned missions use an additive protocol and a startup generation fence

The fence-only release checks the minimum Runner generation before opening sessions, commands or mission stores. The planned release raises that floor before its first creation. Downgrading to the fence-only release requires confirmed quiescence. Rollback to a pre-fence binary is unsupported. Permanent legacy retirement closes downgrade to a legacy writer.

Planned operations use a separate journal and additive RPCs. Keep the existing Buf baseline and legacy verbs throughout the compatibility window. Retiring the legacy writer on one installation preserves a read-only fold of its journals. Removing protocol fields or methods requires a separate versioned contract decision after the drain. [Mission rollout](MISSIONS.md#storage-compatibility-and-rollout)

## Legacy missions retired, protocol kept deprecated

The clients no longer create, drive or decide legacy missions: the task board, orchestrator grants, `lazybox agents`, leases, the orchestration process and orchestrator plans are gone. The Runner serves `ListMissions` and `GetMission` from a frozen read-only reader and refuses every mutating legacy RPC with `FailedPrecondition` ("legacy missions retired; use planned missions"). The Missions page lists old missions read-only.

The legacy RPCs and messages stay in `api.proto`, deprecated, and `contracts/runner-v1.binpb` is unchanged, so older clients get a clear refusal rather than an unknown method. Removing them from the protocol is a separate contract decision, taken once no supported client calls them. That decision is [Legacy mission protocol removed](#legacy-mission-protocol-removed). [Legacy missions](MISSIONS.md#legacy-missions-retired)

## Legacy mission protocol removed

2026-12-08, decided by the owner. The compatibility window opened by "Legacy missions retired, protocol kept deprecated" is closed: the 17 deprecated legacy RPCs are removed from `api.proto` with the 65 messages only they used.

- **Removed RPCs:** `ListMissions`, `GetMission`, `CreateMission`, `UpdateMission`, `SpawnAgent`, `AgentMissionBoard`, `ListAgentLineage`, `SendAgentMessage`, `WaitAgents`, `StopChildAgent`, `ReportAgentTask`, `ProposePlan`, `ClaimLease`, `ReleaseLease`, `ListLeases`, `GetOrchestrationProcess`, `ExplainOrchestrationProcess`.
- **Removed with them:** the read-only legacy reader (`internal/legacymissions`), the **Legacy** list on the Missions page, `lazybox mission ls|show`, the `drain-legacy` and `retire-legacy` maintenance operations, and the `active_legacy`, `unreadable_legacy` and `legacy_drain` fields of `MissionMaintenanceStatus` (their numbers and names are reserved).
- **Kept:** legacy mission logs under `<Runner state>/work/missions` stay on disk, unread; nothing deletes them. An installation whose owner retired legacy missions earlier keeps its `legacy-retired` marker, and `quiesce` still refuses there, so a downgrade that the owner closed stays closed.
- **Compatibility:** a client older than this release that calls a removed RPC gets `Unimplemented` instead of the `FailedPrecondition` refusal. No current client, script or CLI verb calls one. `contracts/runner-v1.binpb` is unchanged: the baseline predates these RPCs, so `buf breaking` passes against it without an update.
- **Alternative considered:** removing only the 15 mutating RPCs and keeping `ListMissions` and `GetMission` for the Legacy list. Rejected by the owner in favour of a full removal; the two environments in use held one legacy mission each.
- **Reopen if:** legacy history must be shown again. The logs are still on disk, and the reader is in history (removed in this change).

[Legacy missions](MISSIONS.md#legacy-missions-retired)

## Live events: previews that are never journaled

2026-12-10. A file edit's input while Claude writes it (`tool_input_live`) is the first **live event**: a preview for whoever follows the conversation at that moment, never a record.

- **Path:** the Claude worker forwards the `input_json_delta` chunks of the main agent's `Edit`, `MultiEdit` and `Write` calls, at most one event per 100 ms and 64 KiB per call (`workers/claude-sdk/src/live-input.ts`). The engine hands them to its live readers (`engine/live.go`) and acknowledges their lines without journaling, saving or observing them; a reader that falls behind loses the newest, never holds the agent up. A preview the session host redelivers after a Runner restart is dropped by the adapter.
- **Wire:** `WatchEventsRequest.live_events` asks for them; each arrives as a `JournalEvent` with `live` set and `cursor` repeating the last record sent, like a heartbeat. Both fields are additive: `buf breaking` passes against `contracts/runner-v1.binpb` unchanged, a Runner from before them sends none, and a client from before them never asks.
- **Why not journal them:** the finished call's `tool_call` already carries the whole input, so journaling the chunks would store every edit twice and replay a preview nobody can watch any more. `ReadSessionTail` and replays are unchanged.
- **Reopen if:** a preview must survive a reconnect (the reader then shows the edit only once it is recorded), or another provider streams tool input.

[Activity detail](docs/guides/activity-detail.md#edits-as-they-are-written)

## Tool calls state their files

2026-12-14. A `tool_call` event may carry `files`: the files the call names to read or change, `[{path, kind}]` with `kind` `read` or `edit` (`agent.ToolFile`).

- **Owner:** the provider boundary. The Claude worker states the file of its file tools, the Codex adapter every file of a change and each file Codex parsed a command as reading, the ACP adapter the files of a call's diffs and locations. `STRUCTURE.md` keeps provider parsing in the adapters; the first version of the file map broke that by reading tool names and a cut preview in the engine, and lost or repeated touches outside Claude.
- **Reader:** the engine's live ring of file touches (`engine/activity.go`), served by `ListSubagentActivity` under `read:subagent-files`. It knows no tool name. Nothing rebuilds touches from the journal.
- **Why journaled, on the call:** the call's event is already journaled and attributed to its agent, so the files cost a few bytes and need no second event or wire field. A live-only event would not spare the worker upgrade below.
- **Once per call:** an emitter states each file on the first event of the call that names it, so a reader counts the files of every event and an emitter that reports a call in several updates (ACP) needs no reader-side memory. The cost: one event does not describe its call; a reader of history takes the files of all the call's events.
- **What it states:** what the call set out to do when announced. A declined or failed edit has stated its file.
- **Bounds:** at most 128 files of 4,096 bytes an event (`agent.ToolFiles`); the worker and the adapters drop what is past them, and the engine applies them again.
- **Compatibility:** additive. Events journaled before it have no `files`; a Runner or client from before it ignores the key. A Claude worker started before it outlives the Runner upgrade and states none, so that conversation's map stays empty until its agent restarts.
- **Reopen if:** a reader needs what a call actually did (state the outcome on the completed event), or the files of one call exceed the bounds.

### A script Codex gave up on states what its reading commands name

2026-12-17. Codex states a command's reads only when it can summarise the whole command line: one command it does not know (`pwd`, `git status`) and the script is one `unknown` action, with no file. In a recorded investigation (codex-cli 0.177.4, [RUNTIME_EVIDENCE.md](RUNTIME_EVIDENCE.md)) that was 15 of 18 command lines.

- **What is stated:** for an `unknown` action, the files named to a command that only prints files: `cat`, `bat`, `batcat`, `less`, `more`, `head`, `tail`, `nl`, and `sed -n` with line ranges alone. These are commands Codex itself reports as a read when one is the whole command line. Kind `read`, as before: nothing else about `files`, the touch ring, the wire or the extension contract changes.
- **What is not:** a search (`rg`, `grep`) and a listing name patterns and folders, as Codex's own `search` and `listFiles` actions do, and leave nothing. A command that may change a file (`rm`, `git mv`, `sed -i`, a formatter) says nothing of what it read. So a search leaves nothing whether Codex summarised it or not, and no file is called read that a command may have changed. Codex's own reads are kept as it states them; the rule is stricter (a name must be a file, under the folder the command ran in).
- **Owner:** the Codex adapter (`adapters/codex/scriptreads.go`), the provider boundary, as above. The script is parsed with `mvdan.cc/sh/v3`, already the Runner's shell parser; Lazybox keeps no table of what tools do with their arguments beyond those names.
- **The filesystem is asked.** A reading command's arguments mix files with option values and line counts, and only the filesystem tells them apart: the adapter asks whether a name is a file (`os.Stat`, so a link to a file is one, as it is to the command). It asks only about names in the folder the command ran in or below it, at most 256 a script, for scripts of at most 16 KiB. Nothing is opened. The transport still serves a path only when it is lexically inside the conversation's working directory.
- **When it is asked:** as the Runner reads the item. A file gone by then (a fast `rm`, or a line read after a Runner restart) is not stated. A touch was never a record of what happened.
- **Where the script stands:** a relative name is taken from the item's folder, moved by a `cd` to a plain path. After anything else that may move the shell (`cd` to a variable, `pushd`, a condition, a loop) relative names are no longer stated: a same-named file elsewhere would be a wrong answer.
- **Fix or hack:** a stopgap in Lazybox for information Codex has and drops: every command in that list is one Codex recognises alone. The owner's fix is for Codex to report the actions of the commands it knows in a script that also holds one it does not; no issue is filed with Codex yet (that is the person's to ask for).
- **Other providers:** Claude's `Bash` states no file (its worker has no shell parser, and its shell keeps a working directory between calls that the worker does not see). ACP agents state their own locations. Neither changes.
- **Cost:** the touch ring holds 256. A run that reads through scripts fills it faster, so a panel opened late sees fewer of the earlier touches.
- **Reopen if:** Codex reports per-command actions (remove this), a mutating command must be shown (it needs a kind of its own, with what old readers do with it), or Claude's shell commands should state files (the rule then moves beside `agent.ToolFile` and needs each call's working directory).

[Extension contract](EXTENSIONS.md#grants)
