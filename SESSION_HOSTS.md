# Agents outlive the Runner

**Requirement.** Restarting the Runner (promoting a release, a Dev hot reload,
Restart Runner in the app, a crash, `launchctl kickstart`) is a no-op for running agents and the commands
they started. The next Runner re-attaches to the same native processes, with
their turn, pending approvals, queued messages and command output intact.
"History plus resume" is the fallback, not the plan.

## Shape

```
Runner              restarts and upgrades often; a client of its session hosts
  │  authenticated loopback control connection, one per agent or command
Session host        one per native agent or managed command, its own session
  │                 (setsid); owns the program's pipes and a sequenced output
  │                 buffer; for agents also a session-stable gateway proxy
Program             Claude SDK worker, codex app-server, or a managed command,
                    in a processguard group
```

A session host (`internal/sessionhost`) is the Runner binary re-executed in a
private helper mode, exactly as `processguard` does. It is not a child of the
Runner's process group or session, so a Runner exit, crash, group kill, launchd
job stop or terminal hangup does not reach it. The program runs under
`processguard` inside the host, so its descendants in its process group die
with the host. Not every descendant stays there: Claude Code runs each Bash
tool command in a session of its own (its shell is spawned detached), so what
a command starts in the background is outside that group. The Runner sets
Claude Code's `CLAUDE_CODE_SHELL_PREFIX` to a launcher (`<state>/bin/lazybox-tool-shell`,
`internal/toolshell`) that runs each command and, when its shell ends, stops
what the command left in its group, telling the agent. Codex offers no such
seam: its app-server runs each shell command as the leader of a process group
(or, with a terminal, a session) of its own, and has no setting to wrap its
shell. So an agent's session host keeps a ledger (`toolshell.Ledger`): every
2 seconds it reads the process table and records the group of every process
descending from the agent. A recorded group whose leader (the command's
shell) has ended holds only what the command left running, re-parented to
init, and is stopped; when the agent ends, every group it started is stopped.
A command still running is never touched, nor is a Lazybox helper (its
arguments name a `--lazybox-` mode: a `lazybox run` follower, a session host).
The host notes what it stopped in the agent's stderr. A process that leaves
before the ledger reads it (a group started and abandoned within 2 seconds),
one whose ancestry the table no longer shows, or one an older Lazybox left,
is listed as escaped in the Processes panel, with Stop.

A host runs its program in one of three modes:

- **Lines** (agents): JSONL on stdin/stdout. Each line is one sequenced entry;
  requests and responses are tracked so an unanswered request is redelivered.
- **Stream** (managed commands): no stdin; every read from stdout or stderr is
  one sequenced chunk. Cancelling a command kills its group at once: there is no
  graceful stdin close to wait for.
- **Terminal** (a person's shell): a pseudo-terminal; raw input and
  resizes from the Runner, every read one sequenced chunk, plus a bounded
  scrollback a re-attaching Runner gets in its welcome instead of a replay. The
  shell is not under `processguard`; a hang-up ends it. See
  [TERMINALS.md](TERMINALS.md).

Agent hosts live under `<state>/hosts/<id>/`, command hosts under
`<state>/command-hosts/<id>/`, terminal hosts under
`<state>/terminal-hosts/<id>/` (all 0700). The private `host.json` (0600) carries
the loopback port and a random token; there are no fixed ports or paths. Working
and Dev have separate state, so separate hosts. A host reads at most 64 KiB from
a connection before it has authenticated, and refuses a client that does not
speak the version in its record without displacing the attached Runner.

## Delivery contract

- An agent's output is JSON lines, and only JSON is sequenced: a line that is
  not JSON (a stray print) cannot travel in a frame, so the host keeps it in
  the bounded, redacted stderr tail its exit report carries instead (its
  first 512 bytes, redacted before they are cut). Before,
  such a line cut the connection, and stayed at the head of the log so that
  every re-attachment failed on it. JSON that is not a message (`42`, a
  string, `null`) reaches the Runner, which acknowledges it in order with the
  lines before it and keeps a diagnostic of it, reported with the agent's
  stderr when its stream ends (an exit, a lost connection, a close); the
  agent goes on being supervised. A local pipe does the same.
- Every output line or chunk gets a transport sequence number. The Runner
  acknowledges it only after what it derived is durable: for agents, the
  events in the execution journal (each records its `transportCursor`); for
  commands, the chunk in the command's output journal (with its `seq`). A
  re-attaching Runner resumes from exactly what it holds.
- One agent line can yield several events. All but the last are marked
  `transportPartial`, and the line is acknowledged only with its last event. A
  Runner that dies in between gets the whole line again; the events it had
  already recorded are recognised by content and recorded once.
- Unacknowledged output is replayed on re-attachment. Agent requests that were
  acknowledged but never answered are replayed too: the agent is still waiting.
  A request the Runner answered is never replayed, and neither is one the agent
  stopped waiting on without a reply: when the Codex app-server resolves a
  request itself (`serverRequest/resolved`) or ends the turn it belonged to
  (the main agent's or a sub-agent's), or an ACP agent answers the prompt the
  request was asked in, the adapter sends the host a `resolve` frame and the
  host forgets it, as it would an answer. The adapter also records
  `request_resolved` (status `turn_ended` for a turn's end, with the agent
  that asked), so the conversation stops showing it. Otherwise every re-attach showed a phantom "waiting for
  approval", and enough of them (64) faulted adoption. `resolve` is additive: a
  host older than it ignores the frame (and keeps redelivering, as before), so
  the wire version did not change.
- Any replayed line a previous Runner already received is marked
  **redelivered**. Adapters never act twice on a redelivered request whose first
  handling may have had effects:
  - reading or waiting for a managed command has no effect (and the command
    outlived the Runner), so a redelivered `read` or `wait` simply runs again;
  - a redelivered `start` or `cancel` is answered with an explicit "outcome
    unknown" error, recorded as `outcome_unknown_after_restart`, and shown in
    the conversation;
  - a declined command is declined again: nothing ran;
  - a native approval or question the user answered (its reply never reached
    the agent, or the host would not replay it) is answered again with the
    user's response, which the journal records with its decision and answers,
    and is recorded resolved (`answered_after_restart`) so its card clears.
    Until then the Runner refuses a second answer to it; if the adapter
    cannot give the recorded answer and asks again, the person can answer;
  - an unanswered approval simply stays pending (recorded once, not twice).
- While no Runner is attached the host keeps reading until a 64 MiB buffer is
  full, then stops: the program blocks on its own output instead of losing it.
  A Runner that is slow to read gets the same backpressure; only its process
  dying, or a newer Runner attaching, ends its connection. Once the program
  has been waited for, the host takes what is left in its pipes or its
  terminal past the limit, up to 1 MiB more: a stopped program's exit is
  reported even when no Runner is left to make room. Output beyond that,
  from a descendant that outlived the program (a background job still
  holding a terminal), is dropped, and the exit report says so.
- Only the attached Runner's operations count. A connection a newer Runner
  superseded is closed at its next operation, which is not applied.
- The Runner's input to an agent is queued and written by its own goroutine, so
  an agent that stops reading stdin never holds up acknowledgements.
- After the program exits, the Runner releases the host only once it has
  recorded the last output it received. A Runner that dies in between leaves
  that output and the exit for the next one.

## What a re-attaching Runner restores

| Restored exactly | How |
| --- | --- |
| Live native process, its conversation and in-flight turn | session host |
| Pending approvals and questions | journal (asked, not resolved) + host redelivery, deduplicated |
| Whether a turn is running | journal (the main agent's last turn started and did not end); a message delivered whose turn has not started yet, from the snapshot |
| Queued, undelivered messages (including image bytes) | `<id>.attach.json` |
| Operation idempotency and receipts | journal scan; the latest 4,096 operations, plus any queued or running, keep their identity (live too) |
| Codex turn ID, model, provider settings and overrides | adapter state in `<id>.attach.json` |
| Subscription-rotation attempt and current profile | rotation state |
| The conversation excerpt a later rotation hands over | rebuilt from the journal |
| Metering attempt identity | telemetry state; a fresh gateway route is registered |
| Provider traffic through the metered gateway | the host's proxy is re-pointed at the new Runner's gateway |
| Workspace ownership | `collections.Manager.Adopted` clears the uncertainty for adopted owners |
| Running managed commands, their output and exit status | command hosts, re-attached when the command registry opens |

A message the old Runner accepted but cannot prove it delivered gets an explicit
`unknown_after_runner_restart` receipt. It is never silently re-sent. The app
shows it, `runner_reattached` and `outcome_unknown_after_restart` as Runner
notices in the conversation.

## Lifecycle

- `Bench.Detach` (used on shutdown when `LAZYBOX_V2_KEEP_AGENTS=1`) records each
  execution's snapshot and attachment, then leaves its host running; running
  managed commands stay too. `Bench.Close` and ending a session still stop them.
- A Runner shutting down closes every journal under its readers, but a live
  conversation goes on in the next Runner. So a `WatchEvents` stream it cuts
  ends `Unavailable`, and the app reconnects from its cursor. The same holds
  for a conversation Resume re-attaches in place (below): its old engine is
  detached (`engine.ErrDetached`) and its journal handle released, and its
  readers reconnect to the new one; only a
  conversation that is over (closed, or read-only history) ends its stream
  cleanly, which tells a reader to stop following. A `ReadSessionTail` page a
  restart interrupts is read again from the next Runner: journals keep their
  cursors across restarts, and their turn index is rebuilt as they open.
  The client opens the latest turns with a backward read, then rebuilds in
  order with an inclusive `from_cursor` and an exclusive `before`. Each
  forward page includes the next record even when it alone exceeds the byte
  budget. A client connected to a backward-only Runner can replay through
  `WatchEvents` from its last folded cursor.
- Cancelling a hosted process's context stops it, exactly as for a local pipe.
  Only an explicit `Detach`, or the Runner dying outright, leaves it running.
- A hosted process sends its host nothing once it starts to detach
  (`jsonl.Process` refuses with `ErrDetached`). Detaching cancels the work the
  Runner was doing for the agent, and a reply of that cancelled work would
  answer the request, so the next Runner would never be given it again.
- A command's connection to its host that ends without the host saying why
  (not superseded, not this Runner detaching) is re-attached from the last
  chunk recorded, as a restart would; the command was not stopped. A host
  that is gone is reported as `command outcome unknown`. The host's own
  "attached" is not a reason to stand down (it counts the dead connection
  until it reads its close); attaching supersedes that stale client. A
  connection that keeps ending before anything arrives on it is given up
  after three attempts and the command stopped. Before, the command was
  marked done while it ran, and the next Runner's sweep stopped it.
- A command's completion is recorded before its host is released, in room
  its journal keeps for it: a command whose output filled its journal still
  records how it ended. If the completion cannot be written, the host keeps
  the exit for the next Runner instead of being released.
- A stop or a move to the background asked of a followed `lazybox run` is
  journalled before it is asked; the next Runner asks it again if this one
  restarts before the run polls.
- Opening the command registry re-attaches every unfinished command with a host.
  A command whose host is gone is reported as `command outcome unknown` (its
  host's exit killed its group); one whose host cannot be adopted is stopped.
  A Runner that fails to start detaches from what it re-attached rather than
  stopping it.
- `Bench.Adopt` runs once at startup. It re-attaches every unclosed execution
  with an attachment record, and installs the turn hooks (checkpoints,
  reviews) before it reads the agent (`engine.AdoptStopped`, then `Start`), so
  a turn that ends at once is checkpointed like any other. Then it stops any agent or command host nobody
  attached: a program this Runner cannot supervise must not keep writing in a
  workspace. The record of a host it cannot reach is removed only if the host
  is gone; a slow or interrupted probe is reported and the host left alone.
  "Attached" means a client in this Runner's process holds the host
  (`sessionhost.Held`), never the host's own report: a host counts a crashed
  or detached predecessor as attached until it has read that connection's
  close, which can take longer than a Runner restart.
  An execution it could not re-attach for another reason than its host being
  gone (an attachment it cannot read, a profile no longer configured) is
  stopped by that sweep and then ended like a lost agent (below): interrupted,
  resumable, with an `agent_lost` notice saying why. It is never left open.
- A fault that says only that the Runner lost its stream from the agent
  (`agent.TransportFault`: "provider stream ended", "event capture failed") is
  settled by re-attaching: `engine.Adopt` clears it, and so does any event the
  agent sends after it. The agent is evidently alive; what it reports says how
  it is. An agent that really exited reports its exit again from its host and
  fails again; one whose host is gone cannot be re-attached at all. Provider
  faults (limits, sign-in, billing, a turn's error) are never cleared this way.
- Resume on a live conversation with such a fault re-attaches it in place, as
  a restart would (`Bench.reconnect`: Detach, then adopt). A receive loop
  that has not returned can already have lost its supervisor; Resume never
  clears a transport fault on that evidence alone. An already closed host
  connection counts as detached, so Resume can check for the host even
  after the provider released its socket. A Detach that failed is
  not remembered: the engine keeps supervising, and the next Resume tries
  again. If its receive loop stopped reading while it detached, the failed
  Detach leaves a transport fault, never a conversation that silently stops
  hearing its agent: the receive loop decides why it ends under the lock the
  failed Detach takes, so one of the two always says so. No second agent is
  started. If the host is gone, or cannot be adopted (it is stopped), the
  conversation ends as interrupted and resumes natively.
- A message the provider refused outright (a JSON-RPC error, a Codex reply
  that names no turn, `agent.ErrRejected`) is a turn's failure
  (`delivery_rejected`): nothing is in flight, and the person's next message
  continues the conversation. Messages queued behind it stay queued, in order,
  and go first then (or when a turn ends): never dispatched in a burst that a
  refusal that persists would refuse the same way. A message the adapter did
  not send because the agent is still in a turn the engine did not know of
  (`agent.ErrTurnRunning`) is neither failed nor lost: it stays first in line,
  the conversation counts as busy (Stop ends that turn), and it goes when that
  turn ends. Only a delivery whose outcome is unknown (the write or the
  connection failed) faults the conversation with "provider delivery failed",
  and that never replaces a lost-stream fault said meanwhile, which Resume
  settles.
- The Runner's own writes (the journal, the saved snapshot, metering, account
  state) can fail while the agent is fine: a full disk. That never ends the
  supervision of a live agent. The failure is said once in the conversation
  (`storage_error`) and in the log, and retried: a journal write with the same
  event, while nothing more is read from the agent or acknowledged to its host
  (the host keeps the output; the agent blocks once that buffer is full); a
  snapshot with the next event, or by a retry. A message sent meanwhile is
  refused, saying the disk is full. A journal that takes nothing more stops
  the Runner reading the agent, never the agent: Resume or the next Runner
  re-attaches it.
- Closing an agent whose host connection was lost asks the host to stop it;
  a host that is gone took its agent's group with it, which confirms the exit.
  A conversation whose agent's exit stays unconfirmed resumes once the person
  confirms the agent is stopped (`processesStopped`).
- A Runner that loses its stream from an agent (the host connection, its own
  record keeping) faults the conversation as a lost stream
  (`agent.TransportFault`): re-attaching settles it, and Resume re-attaches in
  place. An agent whose process exited is not that: its exit was observed (the
  host's exit report, `agent.ErrProcessExited`), the conversation's fault is
  `provider_process_exit` (`agent.ProcessExitFault`), which neither
  re-adoption nor a later event clears and no message continues, and Resume
  ends the session and continues the provider's conversation in a new process
  (`TestAnAgentThatExitedIsResumedInANewProcess`,
  `TestAnObservedExitIsNotSettledByReadoption`).
- A newer client attaching to a host supersedes the old one and tells it so; the
  superseded Runner stands down and never stops a program it no longer owns.
  Whatever closes the superseded connection (the notice, the old Runner's next
  frame, a failed write) writes the notice first, within two seconds: a Runner
  that read a bare end of connection would take the host for lost, re-attach
  and displace the Runner that adopted it.
- A host whose program exited while no Runner was attached keeps the remaining
  output and the exit status until a Runner collects them, or until the orphan
  limit below.
- A host left with no Runner attached for 24 hours (`DefaultOrphanAfter`) stops
  its program. A restart takes seconds; a day means its environment is no
  longer run, and the program would only spend quota or hold ports for no one.
  The conversation still resumes natively when its Runner returns.
- A host whose directory was deleted (its state is gone) stops its program and
  exits. Deleted is asked of the directory itself, which the host holds open:
  it no longer holds the host's record. A state root that is renamed, moved
  within its volume or briefly replaced by a link is the same state; the host
  keeps running and a Runner finds it again once the path is back. A move
  across volumes copies and deletes, which is a deletion. A host removes its
  directory when it exits.
- A host that ends itself (state deleted, orphaned, a stop nobody collected,
  never used, SIGTERM) appends why to `host-exits.jsonl` beside the host
  directories: time, host, kind, PID and reason. A host a Runner stopped or
  released records nothing, and one that vanished without a line was killed
  from outside or crashed.
- A host told to stop whose program is still not stopped a minute past its
  stop grace, with no Runner attached, abandons the program and exits: the
  Runner that asked went away, and nothing else would ever end the host.
- `scripts/runner-command.mjs` sets `LAZYBOX_V2_KEEP_AGENTS=1` for Dev, Working
  and the Codefly service; an installed release's `lazybox-runner serve` keeps
  agents by default, and its service (a launchd job; on Linux a systemd user
  unit, or Lazybox's own supervisor without systemd) is the supervisor that offers Restart
  Runner (`--supervised`, [INSTALL.md](INSTALL.md)). Updating the app replaces
  the job (`lazybox service install`: bootout, then bootstrap of the new
  release's Runner); `TestReleaseServiceUpdateKeepsWhatRuns` checks a
  terminal's shell survives that against the built artifacts. Ephemeral test Runners keep the old contract: their
  agents and commands stop with them, and at startup they stop any agent host
  a crashed predecessor left behind.
- `RestartRunner` (owner only, `internal/restart`) records a request for the
  launcher and then takes the same SIGTERM shutdown, so it detaches exactly as
  above. It is offered only when a launcher declared it will start the Runner
  again (`LAZYBOX_V2_RESTART_REQUEST`) and agents are kept; see
  [ENVIRONMENTS.md](ENVIRONMENTS.md#restart-the-runner-from-the-app).

## After a reboot

A reboot is the one restart session hosts do not survive: it ends the Runner,
every agent, command and terminal host, and the programs in them, at once.
launchd starts the Runner again at login, and `Bench.Adopt` finds each
conversation's host record left on disk with nothing listening on it.

- **The agent.** When adopting an execution fails because its host is gone
  (`sessionhost.Gone`) and no host started for it still answers, the Runner
  knows nothing of the old agent runs. It ends the conversation as
  *interrupted*, **not** "recovery required": the person is never asked to
  confirm that processes they cannot see are stopped. The journal gets one
  `agent_lost` event whose text says what happened, what the interruption cost
  (a turn in progress, a request that was waiting, queued messages) and what to
  do; the app shows it as a notice line. After confirming old hosts are gone,
  the Runner resumes eligible conversations using the saved provider reference.
  Completed turns stay idle. For a running turn it delivers queued messages
  first, or asks the agent to verify command outcomes and continue unfinished work.
  A pending approval or input request requires the person to continue. A session ended on purpose stays ended.
- **The workspace.** Its record still names that session as working in it,
  which a Runner that did not re-attach it reads as "Owner uncertain". The
  Runner checks at startup that none of the session's recorded processes
  runs (no host left, a PID free or another program's, a command from before
  the computer started) and clears the mark itself
  ([unconfirmed ownership](RESOURCE_OWNERSHIP.md#unconfirmed-ownership)).
  Before this, the mark stayed until someone reconciled it from the CLI.
- **Queued messages.** The messages waiting behind the interrupted turn move
  from the attachment record to `<id>.carried.json` (private: it can hold image
  bytes). The conversation keeps listing them as queued, and resuming delivers
  them to the resumed agent first, in order, before anything sent next.
  Deleting the conversation deletes them.
- **Everything else is on disk and simply reloads**: the transcript (the
  journal), turn checkpoints (`code-checkpoints`), missions (the work log),
  and command history with its output. A command that was running ends with
  "command outcome unknown"; a terminal host that is gone is forgotten.

Each step is repeatable: a Runner that dies part way through leaves either
the attachment record (and the next Runner finishes the job, writing the
notice once) or an ended conversation it skips.

**The reboot gate** (`make test-reboot`, the `reboot` entry of
[`scripts/release-gates.json`](scripts/release-gates.json), also part of
`make test`) proves this without credentials or network. A fixture Runner (the
test binary re-executed, with a fake Claude worker) leaves a conversation as a
working day would: a finished turn with its checkpoint, a second turn waiting
for an approval, a message queued behind it, a finished command and a running
one, and a mission task the conversation works on. The test then SIGKILLs what
a reboot kills (the Runner's process group, every host and every program's
group), waits until none is left, starts a new Runner on the same state and
checks: Adopt reports no failure; the conversation is whole (both questions,
the answer, the queued message), interrupted, resumable and not "recovery
required", with one notice; the queued message is still listed; the
checkpoint, the mission and both commands with their output are there, the
running one marked "outcome unknown"; resuming opens the provider session it
had (`resume=fixture-ref`) as the same conversation, and delivers the queued
message to it. A second test checks the notice is written once across further
restarts.

It does not reboot a Mac: launchd starting the Runner at login, a session host
whose port another process took meanwhile, and the real providers' resume are
not exercised here (`make test-real-outlive` covers real resume after a
Runner restart, with logins). Terminals are not part of the fixture.

## Upgrades

A host speaks the wire protocol of the binary that started it, for its whole
life. A Runner reads the host's version from `host.json` and says hello in that
version if it is inside its window (`supported` in `wire.go`). A wire change
bumps `Protocol` and keeps the window's lower bound at the oldest version a
supported release could have launched a host with. Terminate and release are
version-stable, so a host outside the window can still be stopped; its
conversation then falls back to native resume.

The version guards a host against frames it cannot understand, so a change only
existing hosts could receive bumps it. Terminal mode did not: its spec field and
`input`/`resize` frames go only to terminal hosts, which only a binary that knows
terminals launches, and agent and command frames are unchanged. Bumping would
have cost a rollback its live agents: an older Runner cannot adopt a host of a
newer version.

## On Linux

A host's own session is not enough under systemd: stopping or restarting a
service kills every process in its cgroup, whatever its session or process
group (`KillMode=control-group`, the default). So on Linux each host starts
through `systemd-run --user --scope`, in a transient scope of its own,
`lazybox-host-<id>.scope` under the user manager
(`systemctl --user list-units 'lazybox-host-*'`). The host keeps its PID,
pipes and session; only its cgroup changes. A tmux client that may start the
private server runs in a scope too (`lazybox-tmux-<id>.scope`), so the server
and its hosts leave the Runner's cgroup as well.

- **Where it works:** whenever `systemd-run --user --scope true` does for the
  Runner: under the installed `lazybox-runner.service`, and from a login
  session. The Runner tries one trial scope at the first launch and
  remembers the answer (a failure for a minute).
- **Where it does not:** no systemd (a container, WSL without systemd), no
  user manager (`su`, `sudo -u`). Hosts then start as on macOS. They outlive
  a Runner restart, which is all a container has (Lazybox's own supervisor,
  [INSTALL.md](docs/install.md#runner-on-a-linux-machine)), but not a restart
  of the container: that is a reboot for them ([After a reboot](#after-a-reboot)).
  A scope that fails after the trial passed makes that launch retry without
  one: an agent never fails to start for want of a scope.
- **Second line:** the installed unit has `KillMode=process`, so a stop
  signals the Runner alone even for a host that got no scope.
- **Logging out.** The scopes belong to the user manager, which runs while
  the person has a session or lingering is on. Without lingering, the end of
  the last session stops the user manager and everything under it: the
  Runner and its hosts, as a reboot would. `lazybox doctor` says whether
  lingering is on (verified on Ubuntu 24.04: lingering turned off with no
  session stopped the agent; the next Runner ended its conversation).
- `lazybox doctor` says which applies (**Agents outlive**).
- In a container, give it an init that reaps orphans (`docker run --init`,
  a devcontainer's `"init": true`): hosts outlive the Runner that started
  them, and when they exit their parent is PID 1.

## Why there is no local daemon

A per-user launchd daemon was considered as the owner of hosts. Every job it
would have had is already covered without a second long-lived process to
install and upgrade:

- **Surviving the Runner's service manager.** Hosts leave the Runner's session
  and process group; a launchd job boot-out was verified not to reach them.
- **Limits across Runner generations.** Adopted executions and commands count
  against the new Runner's limits like any other.
- **Garbage collection.** Runner startup stops unclaimed hosts; a host with no
  Runner for a day stops itself.

A daemon becomes worth its cost if hosts must be reachable without any Runner
(for example a client attaching directly), which nothing needs today.

## See every hosted process: the Processes panel

**Panels → Processes** (workspace bar) (or **Settings → Runners → Show
processes**) lists every process the Runner hosts, whether this Runner holds it
or not:

- **Agents** (named by their conversation, with provider and workspace),
  **Commands** (with the conversation that started them) and **Terminals**.
- **Left running with no owner** (first): process groups an agent or a command
  of this Runner started that left every host (re-parented to init, or detached
  on purpose), found by Lazybox's mark: an environment naming this Runner's
  state, or a Claude Code shell-snapshot command line under its subscriptions
  (`internal/runner/escaped.go`). Each shows the conversation that started it,
  CPU now, CPU used so far and process count; **Stop…** ends every process of
  the group, each checked to be the one seen.
- **Not supervised by this Runner**: hosts no Runner holds, for example after a
  Runner crashed before it could hand them over. Each stops by itself after a
  day without a Runner (`DefaultOrphanAfter`).
- For each: state (running, starting, exited, not answering), the program's
  PID (the host's on hover), uptime, CPU and memory summed over the host and
  everything still linked under it by parent (one `ps` sample per refresh,
  every 3 seconds; a process re-parented away is counted under "Left running
  with no owner" instead), and the backend that started it.
- The header shows the machine's load average against its cores, warning when
  programs wait for a core, whoever the cause.
- **Open** goes to the agent's conversation, the command's console or the
  shell's terminal tab, switching workspace if needed. **Copy attach** (tmux
  only) copies `tmux -S <socket> attach -t <host>`. **Stop…** asks first and says
  what happens; it stops a process the way its owner would: the agent's session
  is closed (the conversation stays and can continue), the command is cancelled,
  the terminal is closed; an orphan is stopped directly. **Clean up orphans…**
  runs the same safe sweep as Runner startup (`stopOrphanHosts`): it stops only
  hosts this Runner does not hold, leaves a host it cannot probe alone, and
  forgets records of hosts that are gone.

`ListProcesses`, `StopProcess` and `CleanUpOrphanProcesses` are the owner's
alone: neither an agent's nor a terminal's credential may call them
(`TestProcessRPCsAreTheOwnersAlone`, and the exhaustive allowlist tests in
`internal/transport`). A host being launched counts as held from before it
exists until its client holds it, so a sweep never takes a process on its way up
for an orphan (`TestAHostBeingLaunchedIsHeld`).

## Hosting backends: session hosts (default) or tmux

How a host is *started* is pluggable (`sessionhost.Backend`): Launch, attach,
stop, probe, list, forget and held. Two backends exist:

- **Session hosts** (`sessionhost`, the default): the host is a detached process
  in its own session, as described above.
- **tmux** (`tmux`, optional): the same host runs in a window of a private tmux
  server, so you can watch any agent, command or shell from any terminal.

Only launching differs. The host in a tmux window is the same session host: it
owns the program's pipes or pseudo-terminal, sequences and buffers its output,
answers on the same authenticated wire and keeps the gateway proxy. So **every
guarantee in the delivery contract above holds in tmux mode unchanged**:
acknowledged cursors, replay and redelivery, backpressure, exactly-once
journaling, terminal scrollback handed to a re-attaching Runner. The Runner never
reads anything back from tmux; the window is a view. Records carry the backend,
and attach, stop, probe and the sweep work on any host whichever backend started
it, so switching backends never strands a running process.

### Choose it

**Settings → Runners → Process hosting**, or in the private Runner configuration:

```json
{ "processes": { "backend": "tmux", "tmux": "/opt/homebrew/bin/tmux", "tmuxConfig": "" } }
```

- `backend`: `sessionhost` (default) or `tmux`. A choice in Settings wins over
  the configuration; choosing the configured one there follows the
  configuration again.
- `tmux`: the executable; `tmux` on the Runner's PATH when empty. tmux 3.0 or
  newer.
- `tmuxConfig`: a file the private server loads; none by default, so a personal
  `tmux.conf` cannot change how hosts behave. The options hosts depend on
  (`exit-unattached off`, `destroy-unattached off`, `remain-on-exit off`) are set
  after it either way.

A change applies to the next process started, without a restart; running
processes keep the backend they started with. If tmux is chosen but cannot
start a host (not installed, too old, the server refuses), the process starts in
a session host anyway and the Processes panel and Settings say why: an optional
backend never stops an agent from starting.

### What you get

- One tmux server per Runner state directory, on its own socket
  (`tmux -L lazybox-<hash of the state directory>`), so Dev and Working never
  share one and your own tmux is untouched. One session per host, named after
  the host; the window is named after the conversation, command or terminal.
- `tmux -S <socket> ls` lists every hosted process; **Copy attach** gives the
  command for one. Detach with your prefix, then `d`.
- An **agent's** window shows each JSONL line to (`>`) and from (`<`) the agent,
  cut to 400 bytes, with Runner attach and detach events. A **command's** window
  shows its output, stderr in red. A **terminal's** window *is* the shell: its
  output, and keys you type there go to the shell. The window takes the size the
  app's panel sets.

### What tmux does worse

- **One server hosts them all.** `tmux kill-server` on that socket, or the
  server crashing, hangs up every host: each stops its program (the next Runner
  still collects the output and exits). Session hosts have no shared process.
- **Closing a window stops its process** (kill-window, kill-session), as
  closing a terminal window would. Detaching does not.
- **The window is a lossy view.** Writes to it are queued and dropped (with a
  marker) when tmux falls behind, so a stopped or slow tmux never holds the
  program up. Agent lines are truncated. The app, the console and the journals
  are complete; the window may not be.
- **Window scrollback is tmux's** `history-limit` (2,000 lines with no
  `tmuxConfig`), separate from the app's 1 MiB terminal scrollback and the
  journals.
- **Terminal size belongs to the app.** A tmux client of another size sees the
  panel's size (padded or cut); resizing tmux does not resize the shell.
- The tmux server's environment is the Runner's without `LAZYBOX_V2_*`,
  `TMUX` and `TMUX_PANE`; a window you open yourself in that server (prefix `c`)
  gets it. Hosted programs get exactly the environment they would in a session
  host.
- tmux leaves its socket file after the server exits (the last host ended); the
  next host reuses it.

### Not verified

- Linux with another tmux than 3.4 (Ubuntu 24.04); macOS with tmux 3.8.
- `kill-server` and a crashing tmux server are not tested separately: they take
  the same hang-up path as `kill-window`, which `TestClosingATmuxWindowStopsItsProgram`
  covers.
- A Runner restart in Dev with tmux selected, live (the restart path is covered
  by `TestBackendChosenInSettingsHostsTheNextProcess`, which detaches and
  re-opens the Runner with one host of each backend).

## Testing

| Command (from the repository root) | What it runs | Accounts |
| --- | --- | --- |
| `make test-outlive` | Every deterministic test below, with the race detector | none |
| `make test` | The whole Go suite, which includes them | none |
| `cd services/runner/code && go test ./internal/runner -run TestStoppingTheRunnersSystemdService ./internal/sessionhost -run TestAHostStartsInItsOwnScope` | Linux with a systemd user manager: the fixture Runner runs as a transient service with `KillMode=control-group`; stopping it leaves the agent, which the next Runner re-adopts and which finishes its turn; with no scope the same stop kills it (the control). Skipped where `systemd-run --user --scope` cannot run | none |
| `LAZYBOX_V2_RELEASE_RUNTIME=<runtime> LAZYBOX_V2_RELEASE_SERVICE=1 go test ./cmd/lazybox -run TestReleaseService` | Installs a test service with the platform's manager (launchd, systemd, the supervisor) from a built release and keeps an agent mid-turn, a command and a terminal across an update and a restart | none |
| `make test-reboot` | The reboot gate: everything a reboot kills is killed, and what must come back does ([After a reboot](#after-a-reboot)) | none |
| `make test-real-outlive` | The live restart check with real agents | `claude` and `codex` logins; billable |
| `cd services/runner/code && go test ./internal/sessionhost -run 'Tmux\|Launched\|LocalBackend'` | The backends: tmux keeps the delivery contract (replay, redelivery), shows the traffic in its window, takes a terminal's keys and follows its size; closing a window stops its program; a missing tmux fails clearly. Skipped without tmux | none |
| `cd services/runner/code && go test ./internal/runner -run 'Processes\|Tmux\|ProcessBackend\|BackendChosen'` | The inventory names every agent, command, terminal and orphan; the sweep stops only the orphan; Stop goes through each owner; tmux chosen but missing still starts and says why; a Settings choice applies to the next process and both backends are re-attached | none |
| `cd services/runner/code && go test ./internal/transport -run TestProcessRPCs` | Process RPCs refuse agent and terminal credentials | none |
| `npm run test:processes` (from the repository root) | The Processes panel and Settings → Runners → Process hosting against the fake Runner (Chromium; `TEST_WEBKIT=1` for WebKit) | none |

The deterministic tests start real processes: a session host, a fake agent or
a shell command, and a Runner that is itself a re-executed test binary, so it
can be SIGKILLed together with its process group. No provider is called. To
run one test while iterating, from `services/runner/code`:

```bash
go test -race -count=1 ./internal/runner/commands -run TestHostedCommandOutlivesARunnerKilledWithItsGroup -v
```

`test-outlive` also collects data races found inside the session hosts, which
are re-executed test binaries: their reports would otherwise go to a `host.log`
deleted on exit. It fails if any process reported one.

A test that fails can leave a host running. List them with
`pgrep -fl lazybox-session-host-v1`. Each host stops itself once its
directory, under the test's temporary directory, is gone.

### By hand, in Dev

1. `make dev`, then start a conversation.
2. Ask for something long that uses a command, for example: *Run
   `sleep 90 && echo finished` with lazybox_command, wait for it, then tell me
   what it printed.* Approve the command.
3. While it waits, restart the Runner in any of these ways: save a Go file under
   `services/runner/code` (hot reload); Ctrl-C the launcher and run
   `make dev` again; or SIGKILL the Runner and run `make dev`
   again.
4. Expect the following:
   - `pgrep -fl lazybox-session-host-v1` shows the same agent host and command
     host before and after the restart.
   - The conversation shows a **Runner** notice.
   - The turn finishes and the agent reports `finished`, with nothing resent.
   - The command's output appears once.
5. End the session. Its hosts disappear.

Host directories and their `host.log` are under the environment's state
directory, in `hosts/` and `command-hosts/`.

### Evidence

- `TestRunnerKilledMidTurnIsANoOpForTheAgent`: a Runner process blocked on an
  approval is SIGKILLed together with its process group. A new Runner adopts
  the execution, the user approves, and the *same worker PID* finishes the turn.
  The journal shows one approval, one `runner_reattached` and no process exit.
- `TestGracefulDetachHandsTheLiveAgentToTheNextRunner` and
  `TestGracefulDetachHandsRunningCommandsToTheNextRunner`: the same through
  `Detach`, for an agent and for a managed command.
- `TestHostedCommandOutlivesARunnerKilledWithItsGroup`: a command keeps running
  through a Runner SIGKILL and its output is recorded exactly once. Removing
  `setsid` makes it fail.
- `TestLineRecordedInPartIsCompletedOnceAfterAdoption`: a line recorded in part
  is completed once. Disabling the content match makes it fail.
- `TestRotationAfterReattachHandsOverTheRecordedConversation`: a rotation after
  a restart still hands over the conversation. Dropping the rebuilt excerpt
  makes it fail.
- Review fixes, each failing without its fix:
  `TestOrphanSweepLeavesAHostItCouldNotProbe`,
  `TestRunnerThatDoesNotAdoptStopsAPredecessorsAgents`,
  `TestSweepStopsAHostThatStillShowsAPredecessorAttached`,
  `TestExitedAgentHostKeepsOutputUntilRecorded`,
  `TestReattachedRunnerUsesFreshRequestIDs`,
  `TestOrphanedHostWithAFullBufferExits`,
  `TestOutputBeforeTheSpawnReplyIsKept`,
  `TestFailedOpenLeavesAdoptedCommandsRunning`,
  `TestCloseDuringAHostedStartStopsTheCommand`,
  `TestReplayDeduplicationEndsWithTheReplayedLine`,
  `TestUnreadStdinDoesNotBlockAcknowledgements`,
  `TestOversizedHelloIsRefusedAtOnce`,
  `TestIncompatibleHelloDoesNotSupersede`,
  `TestASupersededClientIsToldBeforeItsConnectionEnds`,
  `TestCommandAdoptedElsewhereEndsHereWithoutStopping`,
  `TestRedeliveredDeclinedCallIsDeclinedAgain`,
  `TestRedeliveredAnsweredApprovalIsAnsweredAgain`,
  `TestAdoptionPassesTheRecordedDecision`,
  `TestAdoptedConversationPlacesMessagesWhereTheyWereDelivered`,
  `TestReplayedReplyTextIsHandedOverOnce`,
  `TestResolvedRequestIsNotReplayedAfterReattach` (Codex),
  `TestASubAgentsUnansweredApprovalEndsWithItsTurn` (Codex),
  `TestARequestOpenWhenTheTurnEndsIsResolved` (ACP),
  `TestATurnWhosePromptWasNotRecordedStillEnds` (ACP),
  `TestWatchEventsAskToReconnectWhenResumeReattaches`,
  `TestAdoptionReadsBusyAndPendingFromTheJournal`,
  `TestAnAnsweredApprovalIsNotAnsweredTwiceAfterAdoption`,
  `TestAFailedDetachCanBeRetried`,
  `TestADetachThatFailsAfterTheLoopStoppedIsALostStream`, and in `internal/redact`
  `TestSecretCutByTheWindowDoesNotLeak`.
- Robustness fixes, each failing without its fix:
  `TestALineThatIsNotJSONDoesNotBlockTheConnection`,
  `TestAStopWithAFullBufferEndsTheHost`, `TestAStopNoRunnerSeesThroughIsAbandoned`,
  `TestOutputAfterTheProgramIsGoneIsBounded`,
  `TestANonJSONLineCutThroughACredentialDoesNotLeakIt`
  (`internal/sessionhost`); `TestJSONThatIsNotAMessageKeepsTheAgentSupervised`,
  `TestALastLineThatIsNotAMessageIsAcknowledged`,
  `TestCloseAfterALineThatIsNotAMessageStopsTheAgent` (`adapters/jsonl`);
  `TestACommandThatFillsItsJournalKeepsItsCompletion`,
  `TestAnUnrecordedCompletionLeavesTheExitWithTheHost`,
  `TestADroppedHostConnectionIsReattached`,
  `TestADroppedConnectionTheHostStillCountsIsReattached`,
  `TestRequestsToAFollowedRunOutliveARunnerRestart` (`runner/commands`).
- Redelivery, backpressure, proxy re-pointing, token authentication, the
  version window, stream mode, orphan limit, terminate-kills-descendants, and
  exit while detached: `internal/sessionhost`.
- Adapter rules: `TestRedeliveredApprovedCommandIsNeverRunTwice`,
  `TestRedeliveredApprovedWaitRunsAgain` (Codex),
  `TestRedeliveredToolCallIsRejectedNotRerun`, `TestRedeliveredWaitRunsAgain`
  (Claude). Making every tool call unsafe to replay fails the wait tests.

Live:

- `make test-real-outlive` with Claude Code 2.1.322 through the metered gateway:
  the Runner detached while a reply was streaming; a new Runner adopted it, and
  the same agent process finished the reply and remembered the earlier turn.
- A user launchd job that launched a session host was booted out with default
  keys (no `AbandonProcessGroup`): the host and its agent survived and still
  answered a probe.

**Not verified yet:**
- Codex live: the account was at its usage limit on 2026-11-10. Run
  `LAZYBOX_V2_REAL_PROVIDER=codex make test-real-outlive` once it resets.
- Codefly's own `service stop` path (only a plain launchd job was tested).
- A Dev hot reload, live.
- A machine reboot still ends every agent and command. Native resume remains
  the fallback there.
- The call in `work.go` that sweeps a crashed predecessor's agent hosts when
  `LAZYBOX_V2_KEEP_AGENTS` is not set: the sweep itself is tested, the Codefly
  service wiring is not.

**Fixed without a regression test**, because no test could fail on the old
behaviour quickly or reliably:
- a slow Runner is no longer disconnected (the old limit was 30 seconds);
- a superseded connection's operations are no longer applied (the old window
  was the moment before its connection closed);
- the host retries a failed `Accept` instead of exiting (needs descriptor
  exhaustion);
- a command is refused before its host is launched when the registry is full,
  and `Cancel` no longer holds the command's lock across a host write.


New hosts advertise a per-attachment control capability. Request resolution uses
an authenticated, acknowledged control connection: it completes before detach
can hand ownership to the next Runner, and a full agent-output buffer cannot
block the acknowledgement. A superseded attachment cannot resolve requests.
Older hosts without the capability keep their existing asynchronous resolve
protocol; this guarantee applies when the host was launched with the new binary.
No live user host is restarted by this change.

Interactive commands can request agent input. After the person approves that mode, the requesting conversation can read terminal output and send keystrokes while the terminal runs. Login handoffs keep input with the person.
