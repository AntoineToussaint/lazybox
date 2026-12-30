# Factory

> **Experimental.** Factory projects work end to end on one Runner. The design,
> scheduling rules and rollout are in [Missions](../../MISSIONS.md).

To start a new project, enable **Factory** in **Settings → Developer Mode**
and save. Turning it off leaves existing projects available.

An agent saying "done" is a claim. A **Factory project** turns a goal into a plan you
approve, runs each task in its own conversation from pinned commits, and
accepts a delivery only when the approved checks pass on the combined
result. A coordinator agent plans and drives the work; you keep the
decisions: the plan, each task's output and the delivery.

## Read the roadmap

Open **Factory** or type `/factory`. The directory counts accepted task
outputs on the approved revision. A proposed roadmap stays in **Plan**
until approval. **Delivery pending** means the outputs are accepted and
the combined result still needs acceptance. **Delivery accepted** is the
finish line for the approved scope. For a pull request, choose **Require merge**
when delivery includes landing the change. Passing checks alone do not
prove it merged.

When tasks are waiting for inputs, the project shows which prerequisite
has the most direct dependents. Select it to open **Tasks** and focus that
prerequisite. The count excludes accepted work and counts each waiting task once.

## Start with a goal

Choose **New project**, describe the outcome and select **Continue**. Factory
saves the draft and suggests repositories locally using names, available
GitHub descriptions and topics, and matching names of recent workspaces.
You can pick repositories directly or choose **Help me choose in chat**.
The optional chat sends your goal and repository names, descriptions and
topics to the displayed account. It uses that subscription outside the
project cap. The read-only planning assistant has no project workspace or
command access. Large catalogs may be shortened for chat.

Answer any follow-up in chat. Check the repositories you want and choose
**Review selection** to return to the draft and check branches. Nothing is
selected automatically. **None of these** returns to the full picker.
Leaving ends the scoping chat. Its messages do not become project instructions,
so put any new requirements in the goal before starting. For a report without
sources choose **Research without repositories**.

Coordinator chat starts only after you confirm the scope with **Start planning**.
If another window already started that project, open it in Factory. Reopen
**New project** only if you want a separate project. If a save reply is lost,
you can edit the goal and retry in the same window. Factory verifies the
previous save before applying your edits.

A reopened repository audit stays read-only. Switching it to local changes
or pull requests defaults to **Ask before changes**. You can change that
ceiling in **Advanced settings**.

## Launch from a roadmap

On a structured roadmap, open the version you want. Choose **Start Factory
project**, select the milestones, then **Preview project**. The preview
includes every unfinished prerequisite once. Accepted milestones stay out
of the work list. Review the owners, dependencies, open decisions and
definitions of done, then edit the goal and project settings.

**Start planning** starts the coordinator with the selected roadmap version,
workspace, artifact ID and a snapshot of the selected work. Later edits to
the source leave this brief unchanged. You still approve the coordinator’s
execution plan before tasks start.

## Start a project

1. Choose **Factory** in the main navigation, then **New project**.
   **Back to Factory** goes back to the list.
2. Describe what you want to achieve. The first line names the project.
3. Choose **Continue** to save the goal on this Runner. Factory suggests
   catalog matches. Choose **Help me choose in chat** for a conversation,
   select repositories yourself or choose **Research without repositories**.
   If you already know the scope,
   **Choose repositories** skips the suggestions. You can change each starting
   branch in the picker.
4. Choose **Start planning**. The **Coordinator** chat opens so you can
   clarify the scope and review the proposed work. Open **Plan** to approve it.

Continue saves a draft without starting a paid turn. Return to **New project**
on this Runner to reopen it. Start planning saves the selected settings and
confirms that revision. Retry a failed confirmation without changing the
settings to reuse the same project. If a saved coordinator or consultant
account disappears, choose a replacement in **Advanced settings**. Factory
does not send the draft to a substitute account automatically. The roadmap launcher keeps a separate
draft for each pinned brief. Changes since the last save can be lost on close.

Factory uses your conversation profile when available, local delivery,
approval before changes, supervision and a $5 spend cap by default.
Open **Advanced settings** to change these or start from a workspace.

| Field | What it means |
| --- | --- |
| **Delivery** | **Local manifest** (accepted commits on this machine), **Pull request per changed member**, or **Attested report** for research. |
| **Baseline workspace** or **Start from repositories** | The repositories and commits every task starts from. **Start from repositories** is New workspace's chooser: search the repositories (a GitHub one not yet on this computer is cloned when the project is created), then **from main ▾** (or ⌥B) on a chosen one picks the branch of origin it starts from. Each member is named after its repository. The project pins each member's commit when it is created. |
| **Coordinator** and **Coordinator model** | The agent that writes the plan and runs the tasks. |
| **Consultant** | Optional: a second agent that reviews the plan read-only before you approve it. |
| **Permission ceiling** | The most any agent of the project may get: **Read only**, **Ask before changes** or **Full access**. |
| **Supervise idle work and allow two disjoint workers** | On by default. Every minute, if the coordinator is idle and the project is not done, Lazybox asks it to continue; two workers may run on members that do not overlap. Untick it for a manual mission: one worker, and turns start only when you or a mission event start them. |
| **Spend cap (USD)** | The most the project may admit in new paid turns. |
| **Project policy** | The prompts, timings and consultant roster the project pins: the built-in policy or one installed in the Runner's policies folder ([policy files](../../MISSIONS.md#mission-policies)). A file that is not a valid policy is listed below the picker with the reason. |

Use **From an issue…** to link a project to an issue. From the issue sheet in
New task, **Run as a Factory project** uses the issue context, selected
repositories, agent and cap to start a pull request project. An identical
issue launch reuses the project. Starting another workspace explicitly
creates a separate request.

## Audit repositories

Select repositories and enable **Read-only audit** to receive a report.
The Runner pins the chosen commits and gives agents an empty workspace.
They can list and read files with `lazybox mission tree MEMBER [DIRECTORY]`
and `lazybox mission file MEMBER PATH`. A report without repositories
does not get this source access.

> **Warning** Source content can reach your selected provider. Read-only
> limits workspace writes. It does not provide network isolation or redact
> secrets from tracked files. Only select repositories appropriate for that
> provider.

The final report must reference at least one file per selected repository
with `[source:MEMBER@FULL_COMMIT:path]` (64 references maximum). The Runner
checks the commit and file. Review each conclusion against its evidence
before accepting it.

## Approve the plan

Check the scope, dependencies, commands, timeouts, inputs and required
signatures in **Plan**. On revisions, review changes since approval.
Filter by milestone, or search by task or repository on plans over ten tasks.
A milestone groups work. Dependencies enforce order and a person sign-off
can gate a checkpoint.

If planning stalls, open **Coordinator** to answer pending questions or
resolve account access. A repeated delivery failure on the same criterion
puts the project on hold. Inspect the check output, then resume or revise
the plan. Work already in progress may continue during a hold.

The coordinator publishes a structured plan (`mission-plan.v1`, starter:
`lazybox artifact template mission-plan`) with `lazybox mission plan put`:
tasks with stable IDs, their dependencies and members, and the acceptance
criteria with the checks that prove them. The **Plan** tab shows the
proposed revision; you can also attach a revision yourself in **Plan
artifact** and **Attach revision**.

If you chose a consultant, its findings and the coordinator's responses are
listed with the plan. When the policy names several consultant roles (for
example design, security and test), each reviews on its own, the review lists
each role's state, and every finding names its role; the round closes when
every role has reported or the round times out. Read them, then **Approve revision** or **Reject
revision** with a **Decision note**. A blocker left unresolved needs an
exception from you. A later revision asks you again; **Compare approved and
proposed revisions** shows what changed.

## Run the tasks

The **Tasks** tab lists the plan's tasks with their members and the state of
their latest attempt. **Start task** starts an eligible one in a new
conversation, from the commits its dependencies produced. A code worker
commits its output; **Capture clean output** records it. Read the result,
then **Accept task output** with a decision note, or **Retry task**.
Retrying an upstream task makes the attempts that used its old output stale.

Choose **Prepare handoff** on a task to draft a Board message addressed
to its worker. Review the inputs, task brief and definition of done before
choosing **Post**. An existing draft or reply takes priority. Drafts are
limited to 32 KiB of UTF-8. When the approved plan changes, copy any notes
you need and prepare a fresh handoff. A task in a replacement plan cannot
inherit the old handoff. Workers can
read `lazybox mission board` and post blockers with
`lazybox mission post --to coordinator 'message'`. For a threaded reply,
add `--reply SEQUENCE` before the message. Report workers pin an artifact
version and code workers commit their output.

The **Board** tab is the project's discussion: you, the coordinator and the
workers post and reply there, with delivery receipts per recipient. The
**Coordinator** tab opens the coordinator's conversation.

## Review the delivery candidate

Open **Delivery** to inspect the commits or pinned reports. Expand **Check
evidence** for the run, manifest, recipe and verifier. Wait for each running
check to finish. Opening a second window cannot start a second copy of the
same check on that candidate while it is running.

If a delivery consultant misses review, requests changes, flags a blocker
or cannot verify a criterion, review the findings in **Plan**. Request a new
review cycle or record an explicit decision for each exception. An approval
from planning cannot waive a delivery finding. If the plan requires a
reviewer to sign off, every assigned reviewer must pass that criterion.
An exception cannot replace that sign-off.

A revised plan or replacement candidate can require a fresh review even if
the files are identical. Check the active revision before signing. Decision
notes reset when the review subject changes.

## Verify delivery on GitHub

Choose **Pull request per changed member**, select your repositories, then
choose **Require merge** for each repository that must land. Optionally
enter a release tag such as `v1.2.3` and a deployment environment such as
`production`. Select only repositories that will change.

The coordinator must preserve the requested checks in every proposed
`mission-plan.v1` revision. For example, a plan can contain this field.

```json
{"requireMerged":[{"member":"api","releaseTag":"v1.2.3","environment":"production"}]}
```

**Accept delivery** automatically checks GitHub, using the PR number and
the tested head. For each selected repository the PR must have merged into
the default branch. A requested stable release must be published and its
tag must resolve to the merge commit. The latest deployment to the requested
environment must be for that same commit and its latest status must be
successful. A missing permission or missing evidence blocks acceptance.
Retry after the external work finishes. These checks perform read-only
requests. They do not merge, release or deploy anything.

The **Delivery** tab retains the evidence at acceptance. A later rollback
does not automatically reopen an accepted project. Without **Require merge**,
a passing open PR can satisfy pull request delivery.

## Deliver

On the **Delivery** tab, **Prepare delivery candidate** assembles the last
accepted output of every task, plus the baseline for untouched members, into
one candidate without merging branches. Run each approved **Check** against
it: a check runs in a fresh checkout with the approved command and timeout.
A failed check creates a repair task. For pull requests, **Publish pull
requests** and let CI finish. **Accept delivery** verifies the candidate,
the current remote heads and the evidence, then closes the project.

**Project controls** hold the project (no new paid turns), change its spend
cap, apply a policy revision, or cancel it (**Cancel project and preserve
files**). An accepted project can be reopened with a reason and a fresh
coordinator.

From a terminal, `lazybox mission pilot ls` and `lazybox mission pilot show
MISSION` read missions; see the [CLI reference](../reference/cli.md#missions-artifacts-actions-hooks).

## Older missions

Missions created before planned missions are retired and no longer shown:
their logs stay on disk, unread. See
[Legacy missions](../../MISSIONS.md#legacy-missions-retired).

## Delivery criteria in a conversation

You can hold any conversation to a delivery spec, mission or not.

### Compare two implementations

In **Agents → Compare**, choose conversations in two separate workspaces on
the current Runner. Start with the same repositories and base commits. Existing
edits and conversation history still affect the result.

For a new comparison, choose two idle conversations without bound specs.
Enter an objective and one acceptance check per line. **Start both** saves
identical specs, binds each conversation and sends the same brief to both.
Both turns use their existing permissions and may incur charges. If one side
fails, inspect both conversations before retrying. Specs already saved remain
available and a message already delivered keeps running.

To revisit results, select the pair again. Matching spec contents unlock a
side-by-side view of current checks and their evidence. Earlier results stay
out of the comparison after edits. The view refreshes every ten seconds while
visible. Open either conversation to inspect the work. You choose which
implementation to keep.

Choose **Compare files, reviews and cost** for a timestamped snapshot. Files
and unresolved comments cover each entire workspace. Estimated cost covers
the conversation or the current execution when there is no conversation ID.
Partial totals exclude missing prices or records. The elapsed time covers
the latest turn only. Use **Refresh snapshot** to read these values again.
They are context for your decision and do not affect acceptance checks.

### Naming delivery criteria

A structured spec can use `spec.v2` to give each acceptance criterion a stable ID and mark it required or optional. Start from `lazybox artifact template delivery-spec` and publish it with `lazybox artifact put spec.json --title "…"` (the Runner recognizes the schema). The artifact reader lists each criterion by ID and requirement level.

```json
{
  "schema": "spec.v2",
  "problem": "Deliver an authenticated catalog",
  "requirements": ["Persist and retrieve work items"],
  "acceptanceCriteria": [
    {"id": "storage", "expected": "Duplicate inserts retain one work item", "required": true},
    {"id": "api", "expected": "An authorized client retrieves that item after restart", "required": true}
  ]
}
```

Existing spec.v1 specs continue to use text criteria.

### Checking delivery criteria

A conversation first pins a published spec.v2 version (a `requirements.v1` version, from `lazybox artifact template requirements`, binds the same way):

```bash
lazybox delivery bind spec-catalog@3
```

Then run each criterion's check through `lazybox run`, naming the criterion:

```bash
lazybox run --needs generate -- codefly add service catalog
lazybox run --check storage -- psql -f checks/storage.sql
lazybox run --check api -- go test ./api -run TestAuthorized
```

| Run | Exit | Effect on the criterion |
|---|---|---|
| `--check` | 0 | passed |
| `--check` | non-zero | failed |
| `--needs` | non-zero | blocked: a prerequisite failed |
| `--needs` | 0 | clears a blocked criterion; proves nothing else, so run its `--check` |
| either | 126 or 127 (could not start) | blocked |
| either | stopped (Stop in Lazybox, an interrupt) | marks an unrun criterion unverified; never erases a result |

Only a `--check`, or a prerequisite that failed, replaces a criterion's result: a later `--needs` or a stopped rerun never clears an earlier failure or pass.

A check waits for its result: it never moves to the background, and `--background` is refused. The run ends with one line saying what was recorded, for example `check storage: passed on candidate:3f2a… (“Catalog spec” v3)`, and `lazybox ls` repeats it.

The candidate is the files the check ran on: each workspace repository's commit and any uncommitted changes, taken when the run starts. Checking before you commit is fine, but committing changes the candidate, so run the checks again on what you commit. A run whose files change while it runs (an edit or a commit) records nothing and says so. A check is refused before it runs when a workspace repository is not ready.

Each bind of a different version, even one bound before, starts a new attempt with no results yet; earlier results stay with the attempt they were checked in. A check is refused before it runs when no contract names its criterion. The Runner saves each result with the run's completion and records it once, including after a restart.

### Reading the delivery outcome

The conversation shows the outcome under its messages once a turn ends (open it for every criterion). From the agent or your terminal:

```bash
lazybox delivery status          # the verdict, what blocks it, each criterion's evidence
lazybox delivery status --json   # the same, machine-readable
```

| Verdict | Means |
|---|---|
| Delivered | every required criterion passed on the workspace's current files |
| Failing | a required check failed |
| Blocked | a required criterion's prerequisite failed |
| Incomplete | a required criterion is not yet proven on these files |
| Unverified | nothing names required criteria (no spec, or a text-only spec.v1) |

The verdict is for the workspace's current files, uncommitted changes included, read again on every lookup: right after a commit the new files read Incomplete until their checks run. The spec and each run are named by their titles (`lazybox run --title` names a run). Files nobody checked yet read Incomplete, and the files checked earlier are listed with their own verdicts. A failure a later check resolved stays in the evidence, marked resolved. Select a run to open its output; output the Runner no longer keeps says so.

A reviewer of a contract-bound review records its verdict on each criterion with `lazybox delivery review <criterion> passed|failed`. It counts for the files under review and is refused once the work has new commits.

### Publishing a verdict

`lazybox delivery publish` keeps the outcome as a report artifact (schema `delivery-outcome.v1`); `lazybox delivery publish --id ID` publishes the next version. Each version keeps the verdict it was published with: publish while blocked, repair, publish again, and the first version still reads Blocked. The reader shows a verdict per candidate with each criterion's state and evidence, and says which run outputs were no longer kept when it was published.
