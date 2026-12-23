# Extensions: sandboxed panels

herdr's power comes from JavaScript mods that run unsandboxed, with the
person's permissions ([audit, row 34](audits/2026-11-16/herdr-gui.md#what-not-to-copy)).
Lazybox has the same reach — any panel you can write in HTML, JavaScript and
CSS, hot-reloaded — but an extension holds **only what the person allowed it,
in a sheet that says it in words**, and nothing it does can reach Lazybox's own
state, the person's files or the network beyond the hosts they approved. This
is fix brief R10 of the herdr re-audit.

How to use and write one: the [Extensions guide](docs/guides/extensions.md) and
the [bridge reference](docs/reference/extensions.md).

## What an extension is

A folder in the config folder (`lazybox config path`), `extensions/<id>/`:

```
extensions/
  extension.schema.json        written by Lazybox, for your editor
  agent-board/
    extension.yaml             what it is, its panels, the grants it asks for, its network hosts
    index.html  board.js  board.css
```

```yaml
# yaml-language-server: $schema=../extension.schema.json
lazybox: 1                       # the bridge protocol
name: Agent board
version: 2.0.0
panels:
  - {id: board, title: Agent board, icon: columns, entry: index.html}
grants: [read:missions, show:conversations]
network: []                      # https:// origins it may fetch from
```

The folder's name is its id. Limits: 50 extensions, 8 panels, 400 files and
8 MiB per extension (4 MiB a file), 16 hosts, 40 grants. A symbolic link in
the folder makes it not load (its files are its own). The manifest is checked
like every config file: every problem by line, with the closest name when one
is mistyped (`lazybox extension validate`); **any error makes the whole
extension not load** — a manifest is never half-read, so what runs is what the
person read.

## Grants

| Grant | What the extension can do | What the Runner admits for it |
|---|---|---|
| `read:workspaces` | names and repositories of the workspaces | `ListCollections` |
| `read:sessions` | conversations: title, workspace, provider, model, status — not messages | `ListHistory` |
| `read:subagent-files` | paths of the files the conversation’s agents read or change, relative to its working directory; never contents, and never a path that is not lexically inside that directory (no symbolic link is followed: a path is the name the agent used) | Adds touches to `ListSubagentActivity` only when `read:subagents` is also approved |
| `read:attention` | what needs the person, as the Inbox shows it (the question or the last line) | `ListHistory` |
| `read:subagents` | one conversation’s reported subagent relationships, status, timing, token and tool-call counts, activity-tree truncation, and how many background commands that bounded activity holds (a number, never their names or output) | `ListSubagentActivity` for one conversation |
| `read:subagent-names` | task names, which can excerpt instructions | Adds name to `ListSubagentActivity` only when `read:subagents` is also approved |
| `read:subagent-messages` | captured assignment, progress and reply excerpts | Adds brief, detail and outcome to `ListSubagentActivity` only when `read:subagents` is also approved; initial assignment and last report may belong to earlier runs |
| `read:operations` | workspace ID and recent provider-reported shell requests with agent ID, fixed labels, whole-call results, timestamps and optional Devbox inspection counts, without arguments or raw output | Adds operations to `ListSubagentActivity` only with `read:subagents` |
| `read:git` | local branch, commit ID, upstream and change counts by repository | `ListWorkspaceGitSummaries` for one workspace without line counts, branch registration or pull request lookup. The bridge selects the focused workspace. |
| `read:commands` | conversation and shared workspace runs with titles (can include shell text), state and exit code, excluding output | `ListCommands` for one conversation |
| `read:runtime` | workspace service, port and setup status | `GetWorkspaceRuntime` with script bodies and command output removed |
| `read:pulls` | tracked PR titles, check results and status | `ListLinks` without changing poll rate |
| `read:releases` | failures and approvals for deployments in workspace repositories | `ListReleaseWatch` |
| `read:mailbox` | unread GitHub issue and PR notifications | `ListMailbox` |
| `read:artifacts` | workspace artifact titles and kinds | `ListArtifacts` without document content |
| `show:github` | open a GitHub item or deployment in the browser | Client navigation |
| `show:runtime` | open an Actions or Preview panel | Client navigation for the current workspace |
| `manage:reminders` | create, list and cancel the extension’s follow-ups on this device | Client storage scoped by Runner and extension. The client discards reminders when it observes that their extension was removed, disabled or lost this grant. |
| `scan:disk` | enables a daily background scan, including with every panel closed, and reveals candidate paths and sizes | runs the installed cleaner with `--dry-run --sizes --json` and serves the report to approved sessions |
| `draft:artifact` | open a draft for the person to review and save | Client-side confirmation |
| `read:missions` | planned missions and the tasks of their pinned plans | `ListPlannedMissions` |
| `read:usage` | tokens and cost by workspace, conversation and model, and hour by hour | `GetTelemetry` (with `series` for the hours) |
| `show:conversations` | bring a conversation or workspace forward in the window | `PostUiRequest` `open` with a conversation or workspace only (no file, panel or screenshot) |
| `do:<action>` | run that one action of the app's registry; only actions marked safe (show, focus, arrange) can be named | `PostUiRequest` `do` of exactly that action |
| `send:messages` | send a message to a conversation, as the person | `Apply` with a message only (never interrupt, permission, model, approval) |

For subagent activity, the Runner admits one specified conversation per request
under the approved grant. The trusted bridge takes that conversation from the
panel’s target. The frame cannot choose a conversation or obtain its credential.

`WaitUiRequest` is admitted to an extension that may post window requests, for
its own requests only. **No grant reads a conversation's messages, a command's
output, a file or a terminal, changes a setting, starts arbitrary commands,
approves anything or sees a credential** — there is no grant to ask for.

**A panel may ask Lazybox to show its approval sheet, and Lazybox decides**
(`lazybox.access.review()`, no grant). The sheet opens only while the extension
asks for something the person has not allowed, and once for that ask while the
panel stays open: after the person closes it, the same request leaves a notice
with a **Review access** button in its place (`reviewRequest`,
`extension-grants.ts`). Opening the panel again starts over. With nothing to
decide the call does nothing. It approves nothing: the sheet opens with the
focus on **Not now**, and allowing stays the person's click.

`switch:claude` and `switch:codex` are not bridge grants: they admit no RPC to
a panel. They are what an [account policy](#account-policy) may do, and the
Runner acts on them itself.

`models:<https address>` is not a bridge grant either: it is the address of a
[model catalog](#model-catalog), which the Runner downloads itself.

The Runner also implements optional workflows. Know Me (the `clone-me`
extension; its id, grant and state file keep their old names so installs and
approvals keep working) uses `answer:preferences` to hold the person's coding
preferences, learn them from conversations and, while *Answer routine
questions for me* is on, answer routine questions with them, logging each
answer. **Lessons** (subtitle *Compound Engineering*; its id stays
`compound-engineering`) uses `review:archives` to review closed work and
propose lessons: closing a workspace or conversation asks whether to review it
for lessons first, in a conversation the person takes part in, and an archive
the person did not review that way is reviewed silently. Each review publishes
a typed `lessons.v1` report, one proposal per lesson; **Settings → Learning**
gathers them from every workspace into one inbox, where the person accepts (as
a pull request, or into their Know Me profile), edits or rejects each. Their
assistants use the configured provider account. These grants expose
no history or files to extension JavaScript. See the [catalog and workflow
reference](docs/reference/extensions.md#catalog-listings-and-background-workflows).

**Lesson learned** marks a verified discovery about missing or unclear repository guidance. A highlight alone starts no review and changes no instructions. With the extension enabled, **Review lessons** in Conversation highlights opens the existing review flow for the conversation. Both interactive and archive reviews check suggestions in the available excerpts against supporting evidence and the nearest `AGENTS.md`. Reviews can also find unmarked lessons. The usual acceptance and rejection controls still apply.

**Learning in the conversation: "Remember?"** While Lessons or Know Me is on,
a lasting rule the person states in a message they type, or a correction of
an agent that states one, gets a small chip under that message: *Remember:
"<the rule, in their words>" → This repository / Just me / Dismiss*. *This
repository* files it as a pending `lessons.v1` proposal in the Learning inbox,
for the nearest AGENTS.md of the repository the conversation works in, with
the message as its evidence; *Just me* adds it to Know Me as an item learned
from that conversation. A decided chip says where the rule went and links
there; Dismiss hides it and the rule is not offered again. The check never
delays a send: it runs after the message is accepted, at most once per
message and 30 times a day, and only for a line that reads like a rule. One
classifier pass on the conversation's own account picks at most one rule; it
is offered only as a whole line the person wrote (never a cut-down part of a
qualified rule), never when it looks like a secret or an identifier, and not
when Know Me already keeps it or the person dismissed or rejected it. Chips
are kept in the Runner's state with the conversation, so every window shows
them and they outlive a reload and a restart. See the
[reference](docs/reference/extensions.md#remember-chips).

## Installing, updating, removing

In the Extensions panel or Settings, select **Needs attention** to find
extensions awaiting approval, requesting more access, failing to load, or
offering an update to an edited copy. The count opens that list and clears
other filters. If a refresh fails, the last catalog stays visible with a
warning and a Retry button.

Windows polling with a catalog token share the Runner’s once-per-second
folder scan. A request without a token scans immediately. Grant checks
and changes still run through the Runner for each panel.
The transport benchmark `BenchmarkExtensionCatalog` measures an unchanged
token poll and an explicit refresh against the same installed examples.
It excludes the network, background watcher and panel rendering.

- **Nothing runs until approved.** A new folder shows as *Needs your approval*
  in Settings → Extensions and in the Extensions panel. *Review* opens the
  approval sheet: each grant as a sentence with its icon, the network hosts
  (or "it cannot use the network"), a warning when it can both read and reach a
  host ("what it can see, it could send to these sites"), what no extension can
  ever do, and the folder. The focus starts on *Not now*.
- **Approving is of exactly what the sheet showed**: `ApproveExtension` carries
  the grants and hosts, and the Runner refuses it when the manifest asks for
  anything else now. A manifest that changes while the sheet is open is
  announced in the sheet, never swapped silently.
- **Approvals are the Runner's**, owner-only, in its state
  (`<state>/extensions.json`, `0600`) — not in the extension's folder, so a
  manifest cannot approve itself. Dev and Working approve separately.
- **An update that asks for more re-asks.** It shows as *Asks for more*; its
  panels keep running with what was approved (approved ∩ asked) until the
  person reviews it, and the sheet marks what is new. Turning it back on after
  turning it off is refused until then. An update that asks for less needs no
  approval.
- **Off, and removal.** The switch in Settings turns one off (its panels show
  *Off*); *Remove* deletes its folder and its approval after a confirmation.
- **Examples.** Installing a catalog entry copies it into the extensions folder and opens its approval sheet. Existing installed folders keep their saved approvals.

### When Lazybox stops shipping an extension

An example that leaves the catalog does not stay installed. At start the
Runner looks at every installed folder named after an example it no longer
ships (`internal/power/retired.go`), before anything can open it:

- **A copy as Lazybox shipped it** (every file is byte for byte one some
  version of that example had) is removed as *Remove* does: its folder and
  its approval go, its open panels close, and the commands its grants ran
  stop.
- **A copy you edited** is removed the same way, but its folder is moved to
  `.retired/<id>-<date>` in the extensions folder, never deleted. A copy older
  than the repository's history (it matches no shipped file but names
  `author: Lazybox`) counts as edited.
- **Your own extension under the same name** (none of its files is one Lazybox
  shipped, other than what `lazybox extension new` writes, and it does not
  name Lazybox as its author) is left alone.

Each one is logged, and recorded in the Runner's state
(`extensions-retired.json`); Settings → Extensions says *Lazybox retired N
extensions it no longer ships* with the list and where an edited one was
kept, until you dismiss it. Starting again retires nothing more.

Dev and Working share one extensions folder (`~/.config/lazybox/extensions`),
so whichever Runner starts first on the new version retires them for both;
the other's leftover approvals name no folder and are ignored.

### When Lazybox updates a bundled extension

A new Lazybox that changes an example it still ships (its name, description,
caption, version or any file) brings the change to copies already installed.
At start, right after retiring, the Runner compares every installed folder
named after a shipped example with every version Lazybox shipped of it
(`internal/power/refresh.go`):

- **The version Lazybox ships now** is left alone.
- **Exactly an older version** (unedited: its visible files, hidden ones
  aside, are exactly the files of one shipped version, byte for byte, none
  more and none fewer) is replaced with the current files: they are written
  beside it in a hidden folder, swapped in, and the old copy is then deleted.
  Its approval is kept as it was. When the new version asks for nothing new,
  it stays on; when it asks for more grants or hosts, it shows as *Asks for
  more* and runs with what was approved until you review it (see above), so
  nothing new is ever granted by an update. Its open panels close, as when an
  approval changes, and the commands its grants ran stop once no grant holds
  them.
- **A copy with hidden files of yours** (a `.git`, notes, an `.env`;
  `.DS_Store` aside) is never refreshed, since replacing the folder would
  delete them: it is offered the shipped version as an edited copy is.
- **A copy you edited** (matches no version) is never touched. Its page says
  *Update available: you edited this extension*, with **Show the
  difference**: the files that differ, yours against the shipped one, and
  **Replace with the shipped version**, which moves your copy to
  `.retired/<id>-<date>` in the extensions folder first (as retiring does)
  and keeps the approval the same way. Its card in the catalog says *Update
  available*. Your own extension under an example's name (none of its files
  is one Lazybox shipped, other than the starter's, and it does not name
  Lazybox as its author) is not marked.

Each update is logged and recorded in the Runner's state
(`extensions-updated.json`); Settings → Extensions says *Lazybox updated N
extensions* in the same notice as retired ones, each as old → new name and
version and whether it needs your approval, until you dismiss it. Starting
again updates nothing more.

Dev and Working may share the folder: the first Runner to start on the new
version updates it, holding the folder's lock (`.lazybox-refresh.lock`) while
it compares and swaps; the other waits for the lock, then finds every copy
current and does nothing. Each keeps its own approval, so each says *Asks for
more* on its own when the new version asks for more; only the Runner that
updated the copy lists it in its notice. A Runner stopped in the middle of a
swap leaves a hidden `.staging-*` or `.replaced-*` folder, which the next
start removes or puts back.

### What Lazybox shipped

`internal/power/shipped_extensions.json` is every version of every example
Lazybox ever bundled, still shipped or retired, by the SHA-256 of each file:
the example's folder at each commit of main or this build's HEAD ancestry
that touched it (including source-installed branch versions), plus the folder
as this checkout has it (the files a build embeds are always a shipped
version). Both passes read it. Regenerate it whenever an example changes, is
added or leaves the catalog, after rebasing on main, and commit it:

```bash
node scripts/shipped-extensions.mjs
```

`TestShippedCatalogIsCurrent` (`internal/power`) fails, naming the command,
when an example's files are not one of its listed versions.

## Bundled workflow plugins

Choose **Extensions** in the main navigation or search for “plugins” in the
command palette to manage installed extensions and add examples. After enabling,
use **Open <panel name>** on its detail page. Every runnable extension panel also
appears by name in **Panels**, the tab **+** menu and command search. Reopening a
named panel focuses its existing container; it does not replace a different
extension’s panel. Disabled, broken and unapproved panels are not offered;
extensions awaiting review remain usable with their previously approved access.
A panel removed from a manifest shows an unavailable notice instead of silently
opening a different panel. New Extensions panels and Settings show the same alphabetical catalog of installed and available extensions. Search by purpose, filter by category or installation status, and expand **Requested access** on an installed extension to inspect its permissions and folder. Each plugin shows the name of the workspace or Runner
it acts on.

Open **Inbox** to answer a blocked conversation, investigate failed pull request checks, or review a deployment approval. Enable GitHub deployments in the repository connection settings.

| Category | Extension | What you can do |
| --- | --- | --- |
| Mission & Orchestration | Mission Planning | Define an outcome, acceptance checks and dependencies before submitting a plan for approval. |
| Mission & Orchestration | Agent board | Inspect task ownership and dependencies while a mission runs. |
| Improve Agent Work | Know Me | Tell agents who you are and how you work, and see every routine question it answered for you. |
| Improve Agent Work | Lessons (Compound Engineering) | Review closed work for lessons, then accept each proposed instruction edit as a pull request from Settings → Learning. |
| Subscription Management | Subscription Management | Manage the accounts that can take over when a provider reaches a subscription limit. |

## Catch Me Up

Install **Catch Me Up** and approve `recap:conversation` to enable the
[spoken recap](docs/guides/voice.md#catch-me-up) in a conversation. The
host displays the controls. The grant gives sandboxed panels no new methods.

The owner-only `RecapConversation` operation uses the selected session’s
opening request, recent conversation excerpts, current status, pending
requests and bounded text from its checklist and up to four other
artifacts. It skips retired and HTML documents and revisions attributed
to another conversation. A separate read-only assistant uses the conversation’s
profile and gateway. The Runner retains assistant context in history.
The host sends `duration_seconds` of 10, 30 or 60. The assistant writes only
that length. The Runner validates and returns just the corresponding
`short`, `medium` or `long` field. The open chat keeps one revision and
script per duration. On replay the Runner checks approval and the digest
of the prompt and evidence before allowing reuse. A matching revision
returns no text. Omitting the duration or sending zero preserves the
three-script response for older clients. With an older Runner the host
can reuse all three scripts under their shared revision.

The optional `attitude` field supplies up to 1,200 characters of quoted
tone guidance (240 on older Runners). A change affects the revision.
The narrator reacts to a detail in the recap and can use a fictional
comparison when it fits. An empty attitude keeps the neutral prompt.
The conversation subscription receives this guidance
and the Runner may retain it in assistant history.

## Workspace instructions

Install **Workspace instructions** from Extensions and approve
`workspace:instructions`. On its card, link an existing Markdown file by
absolute path on the Runner. The desktop app offers **Choose file** for a
local Runner. Choose **Write in Lazybox** to edit a single
`AGENTS.md` in Runner state. Save to apply the source to every ready workspace
on that Runner and to workspaces created later.

Each workspace root gets an `AGENTS.md` symlink through the plugin's shared
source pointer. Changing the selected source retargets the pointer. Editing the
file updates every linked workspace. The card shows the selected path, the link
count and a status for each workspace. **Refresh status** checks the links again.
A pre-existing root file or link is left in place. A source that becomes unreadable is reported on the card.

The Runner includes shared instructions in new coding conversations and sends
edits with the next turn of an existing conversation. Instructions in member
repositories still apply. Turning the extension off or removing it removes
the links it manages and preserves both the original source and any text you
wrote in Lazybox.

## Account policy

The core keeps several signed-in accounts per provider (a personal and a work
one), chosen **explicitly** per conversation, and never moves a conversation to
another account by itself: at a limit, the limit card offers **Switch to
*another account*** and the person chooses. Switching by itself at a limit is an
extension's **account policy** ([CLAUDE_COMPLIANCE.md](CLAUDE_COMPLIANCE.md):
for Claude it may break Anthropic's terms, so it is nobody's default).

```yaml
lazybox: 1
name: Subscription Management
grants: [switch:codex, switch:claude]
accountPolicy:
  switchOnLimit: true
  accounts: []      # profile ids to try, in order; empty: every other signed-in account, sorted
```

- **The grants say which providers.** A policy needs at least one
  `switch:<provider>` grant, and a switch grant needs a policy (either alone is
  an error by line). So approving the sheet is approving the policy, a manifest
  that adds a provider is *Asks for more* until reviewed, and one that drops a
  provider stops switching it at once (approved ∩ asked).
- **The Runner interprets it** (`internal/runner/account_policy.go`): a new
  conversation's pool is the policy's accounts (or every other signed-in
  account of the provider), minus Settings → Subscriptions → *Automatic
  switching* exclusions, and an explicit per-conversation opt-out still wins.
  The supervisor skips subscriptions with a reported account limit or full
  usage window still in effect. It tries subscriptions reported available
  before accounts with unknown capacity or an elapsed reset, preserving pool
  order among accounts with the same standing.
  The rotation supervisor asks again at **every** limit whether a policy
  covers the provider (`rotation.Adapter.Switching`): turning the extension
  off, removing it, or removing a grant stops switching for running
  conversations too, and a pool saved with a conversation switches nothing
  without one. `SetSessionRotation` and `SwitchSubscription(enable_rotation)`
  are refused (`FailedPrecondition`) without a policy;
  `RunnerSettings.automatic_switching_providers` tells clients which providers
  one covers, so the UI shows *Always switch automatically* only then.
- **First party, off by default.** *Subscription Management*
  (`internal/power/extensions/examples/subscription-rotation/`) is bundled as
  an example: neither installed nor approved until the person adds it in
  Settings → Extensions. Approving it for Claude shows a plain warning with a
  link to Anthropic's terms, in the sheet and on its card.
- **Migration: existing setups keep working.** A Runner state from before
  this change where switching was in effect (a signed-in account, not
  excluded, beside another account of its provider, or a configured
  `defaults.rotationProfiles`) gets *Subscription Management* installed and
  approved, exactly what its manifest asks, as the person would; the same
  exclusions and pools apply, so it switches as before, Codex and Claude. One
  notice (`RunnerSettings.notices`, "automatic-switching-moved") says so; it is
  dismissed for good by a save that leaves it out, and a save never adds one.
  This is the one approval Lazybox makes on the person's behalf, once per
  state; a copy the person turned off is left off, and fresh state gets
  nothing.
- **Continuing in another agent (`continueIn`).** A policy may also name
  agents (`claude`, `codex`, `acp:<id>`), in order, to continue a
  conversation in once **no** account of its own agent can take work:

  ```yaml
  grants: [switch:claude, continue:codex]
  accountPolicy:
    switchOnLimit: true
    continueIn: [codex]
  ```

  Each agent needs its `continue:<agent>` grant, and each such grant must be
  listed (either alone is an error by line), so allowing the grant is
  allowing the move, and an edit that adds one is *Asks for more* until
  reviewed: until then it continues nothing there. It applies to the
  providers of its approved `switch:<provider>` grants
  (`ExtensionInfo.ContinuesFor`), never to the conversation's own agent, and
  needs no `switchOnLimit`. Only top-level coding conversations move: not an
  assistant, a reviewer, an artifact companion or an agent an orchestrator
  started. The account checked is the one the conversation runs on now
  (after a switch), not the one it opened on. When a turn ends with the conversation stopped by
  `exhausted`, `auth_required` or `billing_error` (a rate limit, `throttled`,
  waits instead) and every other account of its agent is limited (or, when it
  stopped at one model's limit, out of that model), the Runner
  opens a new conversation in the same workspace on the first ready account of
  the first agent listed, and delivers a brief it writes from the journal plus
  where the work stands (`internal/runner/continuation.go`). Once per
  conversation, never one the person already continued; both conversations
  keep the link (`Session.continued_from_session_id` /
  `continued_in_session_id`). The approval sheet names the agents. The bundled
  *Subscription Management* leaves it as a commented example: nobody's
  conversations leave their agent by default.

**Why declarative, not code.** An extension's code runs in a sandboxed panel
with an opaque origin and a credential that admits only read and show RPCs.
A policy written as code would need one of: running extension code in the
Runner (a new, unsandboxed execution environment with the person's accounts in
reach), or a new RPC that lets a panel move conversations between accounts
(a panel that is closed, frozen or not loaded would then decide nothing, and a
compromised one could move every conversation). The decision is small and
fixed (whether, and to which account, in which order), so it fits in data the
person reads in the sheet before allowing it, that `lazybox extension validate`
checks by line, and that the Runner applies even with no window open. If a
later policy needs more than an ordered list and a flag, it gets more
declarative fields, each a sentence in the sheet.

## Model catalog

The models Lazybox names and prices are data, not code:
`services/runner/code/internal/runner/modelcatalog/models.json`. It is built
into each release as the fallback. **Sync models** checks an enabled feed
immediately. With none enabled it makes a one-time request for that file on
GitHub's raw content host on `main`. The response is checked and saved for
offline use separately from extension approval. Only an allowed extension
enables automatic catalog requests every six hours.

Running agents supply models per profile. Every half hour the Runner asks
each active direct Codex and Claude profile once for a fresh list without a
prompt, and open windows reread availability every half hour. Sync checks
the selected profile immediately. ACP agents report choices in their
session events. Account results stay in memory for six hours. Provider
reasoning levels are bounded tokens, so a new level needs no Lazybox build
when the installed agent can use it.

```yaml
grants: [models:https://example.com/team/models.json]
network: [https://example.com]
```

What each part of a model depends on:

| | Where it comes from | A new model needs |
| --- | --- | --- |
| Codex's list | the installed Codex (`model/list`) | a Codex update, if Codex needs one |
| Claude's list in a conversation | the catalog, then what the running Claude Code lists | the catalog |
| Names such as "Opus 5.5" in `/model` and `--model` | the catalog, then the built-in one | the catalog |
| Prices | the catalog | the catalog |
| An exact model ID (`/model claude-…`) | passed to the provider as typed, even when a listed model is named like it | nothing |
| A conversation's model once chosen | saved as its ID, and never looked up again | nothing |

A later catalog never renames a saved conversation's model: resuming,
forking or continuing it starts the same ID, even if the new catalog lists a
model whose ID differs only by its punctuation (`claude-opus-9.1` and
`claude-opus-9-1`). Only text someone types is looked up by name.

A catalog cannot make an agent support a model: the provider, the account and
the installed agent still decide. Claude Code is the build the pinned Agent SDK
ships, so a model that needs a newer Claude Code waits for a Lazybox release.

- **The grant is the exact address**, in plain ASCII with no `.` or `..` step, so
  what the sheet shows is what is asked for. Its origin must be in `network`, so the
  sheet shows both. A manifest that names another file, even on the same host,
  is *Asks for more* and is not downloaded until reviewed. One catalog per
  extension; with several extensions, the first by id is used.
- **The Runner fetches it** (`runner/model_catalog.go`, `modelcatalog/feed.go`):
  https only, no redirects, at most 256 KiB, ten seconds, no credentials or
  cookies, and nothing about the person. Only an enabled extension triggers scheduled web catalog requests.
- **A catalog is checked whole** (`modelcatalog.Parse`). One mistake (an unknown
  schema, provider or malformed effort level, a duplicate, text with control characters, a
  price out of range, a name that is also another model's name or ID, or an alias
  such as `opus`) refuses all of it. Fields it does not know are ignored.
- **The last good one stays.** When the feed fails, the Runner keeps the
  catalog it has, asks again after 15 minutes, and logs the first failure of
  an outage. The last good one is saved in `<state>/model-catalog.json` with its
  address, and is in use before conversations are recovered after a restart.
  A release with another built-in catalog ignores what an older one saved until
  the feed answers.
- **It goes over the built-in catalog.** A provider the feed lists models for is
  listed as the feed lists it, so a retired model can go; another provider
  keeps the built-in list. A price the feed leaves out keeps the built-in one.
  `meterPrices` goes over both, and **Settings → Pricing** overrides go over
  everything. Recorded prices are never rewritten.
- **An ID is never renamed.** Only text written as a name (several words, a
  Claude shorthand such as `opus-5.5`, a GPT name in capitals) is looked up. An
  exact ID, an alias or another backend's ID goes to the provider as it is, so a
  saved conversation keeps its model when it resumes. A name this build knows
  still resolves when a feed drops it; one only a feed knew stops resolving
  with that feed.
- **Turning it off** ends a download under way, which is neither used nor saved,
  and takes the Runner back to the built-in catalog within seconds. A window
  already open shows the change when it next reads the Runner's report.

**What a hostile or mistaken catalog can do:** give a model a misleading name,
so choosing "Opus" by name runs another model, hide models from the list, or
make cost estimates, and any budget that reads them, wrong. It cannot start an agent, run code, read anything,
or change the model an existing conversation is saved with. Only allow a catalog
you trust. The address may be on your own network (a team's catalog can be), and
the Runner's proxy settings apply.

To add a model, add a line to `models.json`: the exact ID, a `name` to list it
(one without a name is only priced), and a `price` in nanodollars per token (USD
per million tokens × 1000) with a `version` naming its source and date. A change
older Runners would misread needs a new `schema` number **and** a new feed
address, because Runners refuse a schema they do not know.

**Why an address, not code.** An extension's code runs only in an open,
sandboxed panel. The Runner needs the catalog with no window open, to resolve a
model's name and to price usage. A downloaded data file covers that without
running extension code in the Runner, as with account policies.

## Where an extension runs

```
app window (Lazybox origin)
└─ <iframe sandbox="allow-scripts">  shell.html   ← Lazybox's own page, extension content origin
   └─ <iframe sandbox="allow-scripts">  index.html ← the extension, same origin, same session base
```

- **A content origin of its own.** The Runner serves extension pages from a
  loopback HTTP server bound for the purpose (`127.0.0.1:<OS port>`,
  `internal/power/extension_content.go`), never from the Runner's API port or
  the app's origin. Every file is under a session's unguessable base,
  `/x/<token>/`, and only while the session lives (`410` after). Only `GET`,
  only the `Host` it was bound to (DNS rebinding), only the extension's own
  files by name (`os.Root`, no `..`, no hidden files, no `extension.yaml`, a
  fixed list of file types), `nosniff`, `no-store`, `no-referrer`.
- **Sandboxed twice, opaque.** Both frames are `sandbox="allow-scripts"` and
  their responses carry `sandbox allow-scripts` in their policy too: an opaque
  origin with no storage, cookies, same-origin access, popups, forms, top
  navigation, modals, downloads or pointer lock.
- **The shell's policy keeps the extension on its own pages.**
  `frame-src <base>`: an extension that navigates itself
  (`location = 'https://evil?data=…'`, a meta refresh) is stopped before the
  request leaves, and the shell tells the app ("*Mischief tried to leave its
  panel for …*", with *Reload*). This closes the exfiltration path that a
  connect-src alone leaves open.
- **The extension's policy** (`extensions/runtime/policy.json`, served by the
  Runner and the browser fixture alike):
  `default-src 'none'; script-src <base>; style-src <base>; img-src <base> data: blob:; font-src <base>; media-src <base>; connect-src <approved hosts>|'none'; frame-src 'none'; child-src 'none'; worker-src 'none'; manifest-src 'none'; object-src 'none'; base-uri 'none'; form-action 'none'; sandbox allow-scripts`.
  No inline script or style, no `eval`, scripts and styles only from its own
  files (and Lazybox's `_lazybox/lazybox.js` and `lazybox.css`, under the same
  base), network only to the hosts approved.
- **Talking to Lazybox only by message.** The extension posts to its parent
  (the shell); the shell wraps everything it relays as `{from: "extension"}`
  (so an extension cannot pass for the shell) and forwards the app's answers
  to the inner frame only. The app accepts messages only from its own frame's
  window (`event.source`), so a message an extension posts straight to the top
  window is ignored.
- **The bridge** (`packages/surfaces/src/extension-bridge.ts`, protocol 1):
  each request is parsed (an id, a known method, an object of params, at most
  64 KiB), checked against the grants, rate-limited (20 at once, 5 a second)
  and answered; a handler's failure becomes an error reply. The handlers call
  the Runner with the **panel's own extension credential**, never the owner's
  bearer, and project the answers to plain JSON that leaves out what no grant
  names (messages, paths, accounts).
- **The extension credential** (`lbx-ext.` + 32 random bytes, issued by
  `OpenExtensionPanel`, one per open panel, at most 16 per extension) is
  checked by the Runner again (`transport/extension_auth.go`): it admits the
  table above and nothing else, including any RPC added later, and no stream.
  Turning the extension off, removing it, approving different grants, or an
  update that changes what it may hold revokes every session; a Runner restart
  ends them all (the app opens a new one).
- **Host capabilities** are optional protocol 1 fields on `hello`.
  `supportedMethods` is derived from the bridge registry and `supportedEvents`
  includes `theme`, `visibility` and `attention.changed`. Only panels with
  `read:attention` receive the last event when the window observes a change
  in inbox state, request IDs, titles or unread flags. It contains no data.
  The panel queries `attention.list` with its own credential. Support grants no access. The host reports
  whether the frame is in view at handshake and when its intersection changes.
  The SDK also checks document visibility before running `every` callbacks.
- **The theme** goes to the extension as tokens (`hello` and a `theme` event on
  every change): colours already validated as colours, font names already
  validated as font lists; `lazybox.js` sets them as custom properties, so
  `var(--surface)` and friends follow the person's theme without the extension
  reading anything of Lazybox's.

## How an extension's command runs

An extension never takes over the window.

- **Opening one shows it beside the person's work.** Only the person maximizes
  a panel. If another panel is maximized, opening an extension restores the
  layout, so both are visible.
- **A command runs in the extension's own panel** (`ExtensionRunCard`): its
  name, state, elapsed time, **Stop**, and how it ended. It never opens or
  rearranges another panel, and never takes the keyboard focus: its terminal
  has it only once the person clicks there or asks to see it. Output is folded
  unless the command needs the keyboard or failed.
- **A destructive command that asks nothing itself is confirmed in a dialog
  first**, which says what it removes, what it keeps, and what it can break.
- **The Runner owns it** (`internal/runner/extension_runs.go`). A client names a
  command (`OpenTerminalRequest.run`); the Runner fixes its program and
  arguments, requires an enabled extension with the grant it belongs to, and
  starts it without a shell, so its exit code is the run's. One runs at a time
  for each panel: asking for the one running joins it, and another is refused.
  Turning the last such extension off, removing it or taking its grant away
  stops the command within seconds, also
  when its files change on disk or it happened while no Runner ran. Deleting a
  workspace does not: a command belongs to the Runner. Agents and extension frames cannot open a terminal, so only Lazybox's own
  buttons start one, and no grant allows it.
- **Every window agrees, and none loses it.** Windows read its state from the
  Runner's terminals (`extension-runs.ts`, `TerminalStatus.run`). Closing the
  panel, changing workspace or reloading leaves it running. The window that
  started it says when it finishes or fails, unless it was reloaded meanwhile,
  and the panel shows it again. Starting another command clears one that ended.
- **Stop presses Ctrl-C and waits for the command to end.** A hang-up would
  leave what it started in other sessions running, as dev-cleaner does with
  `go clean`. One that has not ended after 8 seconds is still shown as running,
  never as stopped. Processes can force it to end, but what it started may go
  on.
- **No Terminal panel, in any window, lists it or switches to it**
  (`revealed-terminals.ts`) until the person chooses **Open in Terminal**, in
  that window only. It then shows in one place at a time. **Show here**, or
  closing that Terminal panel, brings it back.

An older Runner does not know `run`: the app closes what it opened instead and
says to update the Runner. An older app does not know it either, and lists the
command as an ordinary terminal.

## Errors never break Lazybox

- The panel is wrapped in an error boundary; a bug in it shows *This panel
  stopped* with *Try again*, never an error elsewhere.
- What the extension sends is parsed defensively and answered or ignored; a
  flood is rate-limited and said once.
- A refusal (`not-granted`) is said once a minute in the panel, quietly, with
  *Review access*; a blocked host, a blocked script and a script error are
  quiet notices too (an inline style a browser tool injects is not reported).
- A hot reload (a saved file changes the folder's digest) opens a new session
  and reloads the frame; a file that breaks the manifest shows *Does not load*
  with the line.
- **A frozen window.** Desktop WebKit runs a cross-origin frame on the app's
  own thread, so an extension stuck in an endless loop can freeze the window.
  Lazybox records each extension load until it says hello: if the window was
  killed meanwhile, the panel opens next time on *did not finish loading last
  time* with *Load it* / *Show something else* instead of loading it again.

## Threat model

| Threat | Stopped by |
|---|---|
| Read Lazybox's DOM, storage, cookies or the owner's bearer | Opaque origin (sandbox without `allow-same-origin`) on a separate origin; the bearer is never sent to the frame |
| Call the Runner as the owner | No credential in the frame at all; the app calls with the panel's extension credential, which admits only its grants |
| A bug in the app's bridge exceeding a grant | The Runner checks the credential's grants again, per RPC and per request (`TestExtensionCredentialReachesOnlyItsGrants` walks every RPC) |
| Send data out: `fetch`, XHR, WebSocket, `EventSource`, beacon | `connect-src` = approved hosts only |
| Send data out: image, font, media, script, style, module import, prefetch | `default-src 'none'` with every fetch directive scoped to the session's base |
| Send data out: navigate its frame, meta refresh, a form | The shell's `frame-src <base>`; `form-action 'none'` and no `allow-forms` |
| Navigate or replace the window; open a popup or a dialog | No `allow-top-navigation`, `allow-popups`, `allow-modals` |
| Pass for the shell, or post to the app directly | The shell wraps relayed messages; the app takes only its own frame's messages |
| Load another extension's files, or keep a page after being turned off | A session's base is its extension's alone; sessions are revoked with the approval |
| Raise Lazybox's approval sheet over the person's work, at will or again after they closed it | `lazybox.access.review()` opens it only for an ask that is pending, once while the panel stays open; afterwards it leaves a notice (`reviewRequest`) |
| Approve itself, or widen its grants with an update | Approvals live in the Runner's state, of exactly what the sheet showed; a wider manifest runs with the old grants until reviewed |
| A crafted host that widens the policy (`https://a; script-src *`) | Hosts are parsed and normalized to `scheme://host[:port]`; anything else is an error by line |
| Reach the content server from a web page (DNS rebinding) | `Host` must be the bound address; paths are capability URLs |
| Desktop: reach Tauri's IPC from the frame | The frame is on `http://127.0.0.1:<port>`, not the app's origin, so Tauri's capabilities (local origin only) do not apply to it; the app's CSP frames only a content server's session path, `frame-src http://127.0.0.1:*/x/`; no new Tauri capability exists for extension content |

**What remains, said plainly.**

- An approved extension can send what it may read to the hosts the person
  approved — that is what approving a host and a read grant together means, and
  the sheet says so.
- WebRTC is not governed by CSP in every engine. Both policies carry
  `webrtc 'block'` (CSP Level 3), which an engine that implements it enforces
  (no `RTCPeerConnection` reaches a STUN/TURN server or a peer) and one that
  does not ignores. Desktop WebKit (WKWebView, through Tauri and wry) offers
  no public setting to turn WebRTC off, per origin or per web view — only
  private SPI (`WKPreferences._peerConnectionEnabled`), which Lazybox does not
  use: it would be a hack, and it would turn WebRTC off for the whole window.
  So on an engine without the directive, an approved extension could still
  open a peer connection to a host it chose. DNS prefetching of a name is not
  fully preventable either: a determined extension could signal a few bits to
  a resolver it controls. Neither carries a bearer; both need the extension to
  be installed and approved. **Not verified:** which shipping engines enforce
  `webrtc 'block'` (the UI suite runs Chromium and checks the header, not the
  block).
- A busy loop can freeze the desktop window (above); it cannot read anything
  more by doing so.
- An agent runs as the person's OS user and can write an extension folder (or
  the Runner's state). Approval protects the person from an extension, not from
  their own account ([resource ownership](RESOURCE_OWNERSHIP.md#agent-credentials)).
- `frame-ancestors` is set to the app's origin when the app is served over
  http(s); a desktop window (`tauri://`) gets none rather than a wrong one.
  Framing the shell elsewhere gives nothing: the frame holds no credential.

## Where it lives

| Where | What |
|---|---|
| `internal/power/extensions.go` | Manifest parser (with `accountPolicy`), folder scan and limits, approvals, sessions and credentials, examples and the starter, the schema |
| `internal/runner/account_policy.go`, `internal/accounts/policy.go` | Account policies from enabled extensions, the pool they give, the one-time notices |
| `internal/runner/modelcatalog/`, `internal/runner/model_catalog.go` | The built-in model catalog and its checks, the feed and its last good copy, which extension names it |
| `internal/power/extensions/examples/subscription-rotation/` | The first-party Subscription Management policy |
| `internal/power/extension_content.go` | The content origin and its two policies |
| `internal/power/extensions/runtime/` | `shell.html/js/css`, `lazybox.js` (the bridge client), `lazybox.css`, `lazybox.d.ts`, `policy.json` |
| `internal/power/extensions/examples/` | Bundled catalog |
| `internal/power/retired.go`, `shipped_extensions.json`, `scripts/shipped-extensions.mjs` | Retiring installed copies of examples no longer shipped; every version of every example Lazybox shipped, and the script that writes it |
| `internal/power/refresh.go` | Updating unedited copies of older versions of shipped examples, marking edited ones, the difference and *Replace with the shipped version* |
| `ShippedDiffDialog.tsx`, `retired-extensions.ts` | The difference dialog; the updated and retired notice |
| `internal/transport/extension_auth.go`, `extensions.go` | The credential's allowlist; the owner-only RPCs |
| `cmd/lazybox/extension.go` | `lazybox extension new\|validate\|list\|path` |
| `packages/surfaces/src/extension-bridge.ts`, `extension-data.ts`, `extension-grants.ts` | The bridge host, the projections, the grants in words |
| `ExtensionPanel.tsx`, `ExtensionApprovalSheet.tsx`, `ExtensionsSettings.tsx`, `useExtensions.ts`, `extensions.css` | The panel kind (`extension`, PanelRegistry), the sheet, Settings → Extensions |

## Verification

- Retiring what Lazybox no longer ships: `internal/power`
  (`TestRetireUnshippedExtensions`: an unedited copy removed with its approval
  and open panel, an edited one and one older than the history kept in
  `.retired/`, a person's own under a retired name, a still-shipped example
  and an unrelated one kept, a second start retiring nothing;
  `TestShippedCatalogIsCurrent`), `internal/transport`
  (`TestExtensionsCarryWhatWasRetired`), `scripts/retired-extensions.test.ts`
  (the notice once per Runner, until dismissed) and `test:extensions` (the
  notice in the catalog, dismissed for every window).
- Updating what Lazybox still ships: `internal/power`
  (`TestRefreshShippedExtensions`: an unedited older copy updated with its
  approval kept and its open panel closed, one whose new version asks for a
  grant more updated and waiting for approval of that grant only, an edited
  copy untouched and marked, the current version, a person's own and a
  person's own under an example's name untouched, a second start updating
  nothing; `TestRefreshShippedTwoRunnersOneFolder`: the second Runner waits
  for the folder's lock and finds nothing to do;
  `TestRefreshShippedRecoversAnInterruptedSwap`;
  `TestReplaceEditedWithShipped`; `TestShippedCatalogIsCurrent`: the catalog
  lists the files this build embeds), `internal/runner`
  (`TestRunnerStartUpdatesAnOlderBundledExtension`: Mission Planning 1.0.0 as
  shipped is updated at start), `internal/transport`
  (`TestExtensionsCarryWhatWasUpdated`,
  `TestReplaceAnEditedExtensionWithTheShippedVersion`),
  `scripts/retired-extensions.test.ts` (old → new, one Dismiss for both) and
  `test:extensions` (the notice; the edited copy's difference and *Replace
  with the shipped version*, the edit kept in `.retired/`).
- Model catalog: `internal/power` (`TestModelCatalogGrantIsTheExactAddress`),
  `internal/runner/modelcatalog` (a mistake refuses the whole catalog, what a
  feed leaves out, the last good copy, upgrades, redirects, size, approval
  withdrawn during a download), `internal/runner/availability`
  (`TestACatalogNeverRedirectsAnID`, `TestANameTheFeedDropsStillResolves`).
  `test:extensions` checks the sheet shows the whole address.
- Account policy: `internal/power` (`TestAccountPolicyIsWhatThePersonApproved`:
  policy and grants agree, a panel-less policy loads, nothing switches before
  approval or once off, a narrowed manifest stops a provider at once),
  `internal/runner/rotation` (`TestNoAccountPolicyNeverSwitchesByItself`),
  `internal/transport` (`TestAutomaticSwitchingIsAnAccountPolicy`: no pool
  and no switch without a policy, the person's switch still works, the policy
  switching at a limit, turning it off stopping a running conversation; and
  the `TestMigration…` tests: existing switching kept through the extension,
  fresh state left alone), and the UI suite
  `npm run test:claude-compliance` (adding and allowing Subscription Management
  with its Claude warning) and `npm run test:subscription-switch`.
- Go: `internal/power` — the manifest by line (unknown grants and keys with
  suggestions, unsafe actions, hosts that would widen the policy, entries that
  leave the folder), the approval lifecycle (nothing before approval, exactly
  what was shown, widening runs with the old grants and re-asks, narrowing,
  sessions revoked, approvals surviving a restart, removal), broken folders
  (symlinks, missing entry), the examples and starter loading cleanly; the
  content server's policies, its own files only (traversal, hidden files, the
  manifest, raw paths, another Host, writes, revoked sessions).
  `internal/transport` — the extension credential walked over every RPC and
  stream, each grant's request scoping, forged and revoked credentials,
  approval of exactly what was shown. `cmd/lazybox` — `extension new`,
  `validate` by file:line, `list`.
- Client: `scripts/extension-bridge.test.ts` (in `test:client`) — parsing,
  grants, error mapping, rate limit, projections leaving out messages and
  paths, the client, its types and the Runner's grants and icons in step, the
  policies never loosening.
- UI: `npm run test:extensions` (WebKit, fake Runner with a real content
  origin): adding the Agent board through the sheet, rendering with the
  theme's tokens in dark and light, reading the task graph and opening an
  assigned conversation through the bridge, a refused call said in
  the panel, the Runner refusing the credential past its grants, hot reload,
  and a malicious extension blocked from the app's document, storage, cookies,
  top navigation, popups, forms, inline code, unapproved fetch/image/module,
  navigating its frame, and forging messages — with a leak server that must
  receive nothing — while its approved host works; Settings turning it off.
  Screenshots `.cache/extensions-*.png`.
- Local visual review uses the web app, WebKit and the fixture Runner. With the
  workspace npm dependencies and Playwright WebKit installed, run
  `npm run review:extensions` to capture every bundled surface in
  `.cache/extension-review/`. Append `-- agent-board` to select one or `-- --light` for light-mode captures.
  `npm run inspect:extensions -- agent-board` opens a visible browser and
  pauses for interaction. Resume in Playwright Inspector to continue. These
  modes leave the catalog thumbnails alone. Fixture terminals record commands;
  live filesystem effects, provider writes and agent jobs need separate tests.
- Agent Theater's Footsteps map: where clusters go is a function with no page
  (`examples/agent-theater/geometry.js`), and `scripts/theater-geometry.test.mjs`
  holds what it promises, in `npm run test:client`: no two clusters overlap, no
  two can be labelled alike, each lies on the map, and folders that do not fit
  are folded into their parent. To look at the map with the paths of a real
  conversation, which invented paths do not stand in for, run
  `node --import tsx scripts/conversation-touches.mjs <conversation> > .cache/touches.json`,
  then `npm run review:extensions -- agent-theater --touches .cache/touches.json`:
  the real panel draws them and saves `agent-theater-footsteps.png`.
- The Cost dashboard: `npm run test:cost-dashboard` (WebKit, the fake Runner
  answering six weeks of hourly usage): added and allowed through the sheet;
  the total, the delta against the period before, the tiles, the chart and the
  ranked lists match the usage for each period, switched by click and by
  keyboard; the chart's tooltip by pointer and by keyboard; a workspace's row
  narrowing the dashboard; a conversation's row showing it; docked, 1360, 680
  and 320 pixels wide without horizontal scroll; the empty state; no policy
  violation or error. Screenshots `.cache/cost-dashboard-*.png`. The Runner's
  hourly series: `internal/runner/telemetry` (`TestSeriesCountsRecordsByHourAsTheGroupsDo`).
  A bucket is an hour in UTC; the dashboard puts each in the person's local
  day, so in a zone offset by a half hour an hour's spend lands in the day its
  start falls in.

**Not verified:** a desktop build (WKWebView framing `http://127.0.0.1` from
`tauri://localhost`, and Tauri's IPC refusing the frame — reasoned from
Tauri's origin checks, not run); Chromium (the suite runs WebKit; the
prototype of the frame and policy design was run in both); a real Runner
driven from a browser (the Go tests cover the Runner, the browser test its
fake); the frozen-window recovery (unit-level only).

## Disk Cleanup

For an existing Disk Cleanup installation, approve `scan:disk`.
With **dev-cleaner-ts** on the Runner PATH, the approved **disk-cleanup** main panel
opens a host-owned dashboard. Install the [TypeScript cleaner](https://github.com/AntoineToussaint/dev-clean)
with its Lazybox installer option and make Node 24.2 or newer available to the Runner.
The existing dev-cleaner command can stay installed.

- **Caches** ranks measured targets by size. Check the rebuild notes and paths,
  select rows and confirm **Review…**. A review expires after 30 minutes or
  another scan. Changing a cache root invalidates the selection. Scan again to retry.
- **Explore** reads sizes under Home on demand. Click a folder to descend.
  Only the largest 200 immediate subdirectories are shown. The home scan can
  take several minutes. Inaccessible data can make totals incomplete.
  These rows cannot be selected for deletion.
- **Growth** compares up to 30 measurements saved in private Runner state.
  Missing values stay unknown. Scans after cleanup also count.
- **Autopilot** is off by default. Choose a free-space threshold and individual
  caches, then confirm. The daily scan checks space and clears approved,
  measured caches largest first until the threshold is met or the list runs out.
  A scheduled scan waits for any manual storage task to finish. The threshold
  can raise a low-space warning, but it never suppresses a volume warning.
  Active builds may fail. Manual scans are always read-only. Disable Autopilot
  to keep scanning or turn off Disk Cleanup to cancel work and forget its policy
  and chart history. No action guarantees a minimum amount of free space.

The owner-only ManageDiskStorage RPC validates the grant and selection. No
extension frame receives a new command, path deletion capability or credential.
If the Runner lacks the TypeScript companion, the original panel remains available.

### Original panel

Disk Cleanup's native adapter (`internal/extensions/diskcleanup` in the Runner module) owns the cleaner invocation and report decoding. It currently uses the installed `dev-cleaner` executable on the Runner PATH.
While any enabled extension holds this grant, the Runner runs
`dev-cleaner --dry-run --sizes --json` when due, at most once per 24 hours. Startup gives agents five minutes to restore before a scan. The installed cleaner determines which caches it scans. Closing the panel
leaves scans running. Turning off the last approved extension cancels scanning.
Open Disk Cleanup to see free space and
candidate paths ordered by size. The live reading and the last scan are separate. Filter by text, large targets or unknown sizes to see the measured subtotal for matching rows. Unknown sizes are counted separately. Expand scan warnings to see coverage gaps. Each row shows its size relative to the largest measured candidate and any rebuild notes or measurement errors the cleaner reported. The last attempt and latest report are saved in private Runner state. A tight or critical result shows a notice in the main workspace window until a healthy scan or disablement.
**Clean Go caches…** asks in a dialog, then removes the Go build,
golangci-lint, gopls, goimports and staticcheck caches; downloaded modules stay. The dialog says that builds,
tests and linters running now can fail. **Review all targets…** opens
dev-cleaner's interactive review in the panel. It scans current candidates,
excludes process termination, and removes the items the person selects and
confirms. Its choices are dev-cleaner's own: on a nearly full disk they can
include dependency caches. Both run as described in
[How an extension's command runs](#how-an-extensions-command-runs), and the
report rereads free space after a run ends, however it ended. The candidate list is still the
last scheduled scan. Opening the panel from the low-disk alert hides the alert
in that window until the disk's state changes. Lazybox owns the buttons, outside
the sandboxed frame. The scan grant exposes no shell
input or deletion method to an extension.

## 1Password

A login-fill extension requests `fill:login`. The host handles the fill during browser takeover. It uses the selected item’s ID and verifies the saved website before sending one field to the browser worker. The grant has no extension-frame method. See [the browser workflow](BROWSER.md#fill-a-login-with-1password).

## Edit messages

Editing delivered messages is a built-in owner control. Choose **Edit** on an
eligible Claude or Codex prompt and submit the inline editor to continue the
same conversation from the revised message. The Runner enforces owner-only
access to RewindSession. The legacy `edit:messages` manifest grant remains
accepted for compatibility and is no longer required to display or use Edit.
