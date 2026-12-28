# Extension reference

An extension is a folder `extensions/<id>/` in your config folder
(`lazybox extension path`). Guide: [Extensions](../guides/extensions.md).
Design and threat model: [EXTENSIONS.md](../../EXTENSIONS.md).

## `extension.yaml`

Schema: `extensions/extension.schema.json`, written beside your extensions;
the header `lazybox extension new` writes names it, for your editor's
completion.

| Field | Meaning |
| --- | --- |
| `lazybox` | The bridge protocol: `1`. |
| `name` | What Settings and the panel show (48 characters). Required. |
| `version`, `description`, `author` | Shown in Settings and the approval sheet. |
| `category`, `keywords`, `caption` | Catalog classification, search terms and preview description. See the listing reference below. |
| `homepage` | An `https://` address. |
| `panels` | 1–8 panels: `id` (lowercase, digits, dashes), `title`, `entry` (an `.html` page of the folder, default `index.html`), `icon`, `description`. Optional with an `accountPolicy`, a `models:` grant or a Runner-managed workflow grant. |
| `grants` | What it asks for (below), up to 40. `switch:claude` and `switch:codex` are an account policy's: the providers it may switch; `continue:<agent>` (`continue:codex`, `continue:acp:gemini`) the agents its `continueIn` may move a conversation to. |
| `grants: [models:<address>]` | A [model catalog](../../EXTENSIONS.md#model-catalog): the Runner downloads the JSON file at this exact `https://` address (no query) and names and prices models from it. Its origin must be in `network`. Needs no panel. |
| `accountPolicy` | What the Runner does at a subscription limit: `switchOnLimit` (`true` moves the conversation to another signed-in account of its provider) and `accounts` (ids to try, in order; empty is every other one) and `continueIn` (agents — `claude`, `codex`, `acp:<id>` — to continue a conversation in, as a new conversation in the same workspace, once no account of its own agent can take work; each needs a `continue:<agent>` grant; empty never leaves its agent). Needs a `switch:<provider>` grant. See [account policies](../guides/extensions.md#account-policies). |
| `network` | Origins it may fetch from, up to 16: `https://host[:port]`, `https://*.example.com`, or `http://localhost[:port]` / `http://127.0.0.1[:port]`. No paths. |

Icons: `puzzle` (default), `chart`, `columns`, `activity`, `target`, `sliders`,
`globe`, `bell`, `inbox`, `checklist`, `report`, `notes`, `card`, `tag`,
`sparkle`, `shield`, `agent`, `eye`, `history`, `file`, `folder`, `chat`,
`terminal`, `branch`, `cloud`, `review`, `layout`.

Any error leaves the whole extension off (*Does not load*, with the line);
unknown keys are warnings. The folder name is the id; a symbolic link in it,
more than 400 files or 8 MiB (4 MiB a file) make it not load.

## The bridge: `lazybox`

`_lazybox/lazybox.js` defines `window.lazybox`; types are in `lazybox.d.ts`.
Every call returns a promise; a refusal rejects with a `LazyboxError` whose
`code` is `not-granted` (with `grant`), `bad-request`, `unknown-method`,
`unsupported-protocol`, `rate-limited`, `too-large`, `refused`, `failed`,
`unavailable` or `timeout`. Requests are limited to 64 KiB and to about five a
second (twenty at once).

| Call | Grant | Returns |
| --- | --- | --- |
| `lazybox.ready` | — | `{protocol, extension: {id, name, version}, panel: {id, title}, grants, hosts, theme}` |
| `lazybox.workspaces.list()` | `read:workspaces` | `{workspaces: [{id, name, repositories}]}` |
| `lazybox.sessions.list({workspaceId?, limit?})` | `read:sessions` | `{conversations: [{sessionId, conversationId, title, workspaceId, workspaceName, provider, model, status, busy, closed, createdAt, updatedAt}]}` |
| `lazybox.reminders.create(text, due)` | `manage:reminders` | ID of the saved reminder. Supply up to 240 characters and a future Unix timestamp in milliseconds. |
| `lazybox.reminders.list()` | `manage:reminders` | This extension’s reminders for this Runner on this device, ordered by due time. Each has an ID, text and due time. |
| `lazybox.reminders.remove(id)` | `manage:reminders` | Cancels or dismisses the extension’s reminder. |
| `lazybox.attention.list({offset?})` | `read:attention` | `{items: [{sessionId, conversationId, title, workspaceId, workspaceName, state, reason, line, at, unread}], counts, hasMore}` — `state` is `needs-input`, `failed`, `review`, `working` or `idle`. When `hasMore` is true, advance the offset by 100 to read the next history page. |
| `lazybox.subagents.focused()` | `read:subagents` | `{sessionId, mainStatus, truncated, backgroundCommands, touches, agents: [{id, parentId, name, agentType, phase, tool, brief, detail, outcome, tokens, toolUses, status, startedAt, endedAt}]}` for the panel’s conversation. The session ID is empty when the panel has no conversation. With `read:operations` the result also includes `workspaceId` and `operations: [{sequence, agentId, at, station, label, state, observation}]` (last 64 shell requests in memory, oldest first). A call is `requested`, `completed` or `failed`. The label describes one operation even in a longer script. The result applies to the entire call. These fields are empty without permission and absent on older hosts. Times are 0 when unknown. `agentType` is the type it was spawned as (Explore, a Codex role); `phase` and `tool` say what it reports doing inside a turn. `tokens` and `toolUses` are its reported cumulative totals, 0 where the provider reports none. `brief`, `detail` and `outcome` are bounded excerpts of the instructions it was given, its latest progress line and what it reported back; they are empty without `read:subagent-messages`. `name` separately requires `read:subagent-names`. The brief is the initial captured assignment; the report may come from an earlier run. `backgroundCommands` counts the background commands the bounded activity holds, running or ended; they are not agents and are never in `agents`. `touches` is `[{sequence, path, agentId, kind, at}]`, the latest files the agents read or changed, oldest first and bounded: a live view, empty without `read:subagent-files`; `path` is relative to the conversation’s working directory and is the name the agent used (a path not lexically inside the directory is left out; no symbolic link is followed), `agentId` is `root` for the main agent, `kind` is `read` or `edit` (a deletion or a move is an edit), and `sequence` only grows, also across a Runner restart, so every sequence above the last one handled is new. `backgroundCommands` and `touches` are absent in an app that does not have them yet: read them with a default. `truncated` means the bounded activity snapshot omitted entries, not that transcript coverage is complete when false. |
| `lazybox.subagents.open(id)` | `read:subagents`, `show:conversations` | Shows the conversation, then opens the requested subagent’s native viewer when its transcript is available in this window. Returns `{shown}` to indicate whether the subagent viewer opened. |
| `lazybox.git.focused()` | `read:git` | Local `{workspaceId, repositories: [{member, branch, head, upstream, ahead, behind, dirty, dirtyTruncated, unavailable}]}` for the focused workspace |
| `lazybox.releases.list(workspaceId?)` | `read:releases` | The Runner checks up to eight repositories across all workspaces. The bridge optionally filters those alerts by workspace and returns up to 100. Check `truncated` for partial coverage. |
| `lazybox.commands.list(sessionId)` | `read:commands` | `{commands: [{id, title, state, exitCode?, startedAt, workspace?, queued?, piped?}]}` — `running`, `succeeded`, `failed`, `stopped`. A queued run has not started yet. A piped run reports the capture process exit, not the producer’s. |
| `lazybox.missions.board(missionId, afterSequence?)` | `read:mission-board` | Up to 100 public board entries. Sequence and reply identifiers are decimal strings. Pass the last sequence to continue. |
| `lazybox.missions.list()` | `read:missions` | `{missions: [{id, title, canceled, accepted, unreadable, awaitingReview, tasks: [{id, title, status, reason, blockedBy, owner?}]}]}`, one entry per [planned mission](../../MISSIONS.md). Tasks come from the mission's pinned plan; `status` is the latest attempt's (`planned` before the first), `blockedBy` the task's dependencies, and `owner` that attempt's conversation (`canOpen` when it has one). `unreadable` marks a plan the client could not read. Legacy missions are [retired](../../MISSIONS.md#legacy-missions-retired) and not listed. Older clients list legacy missions in the same shape and may omit `accepted`, `unreadable`, `blockedBy` and `owner`; treat ownership as unknown when `blockedBy` is absent. |
| `lazybox.usage.read({workspaceId?, series?})` | `read:usage` | `{totalUsd, unpriced, groups: [{workspaceId, workspaceName, conversationId, model, provider, inputTokens, outputTokens, cacheReadTokens, cacheWriteTokens, usd, records}], series?}` — `inputTokens` is uncached input, the cache's reads and writes apart; `usd` is `null` when unpriced. With `series: true`, also `series: [{at, …the same fields, unpriced}]`: usage hour by hour (`at`, the hour's start in UTC), oldest first, counted as the groups are, so a period's spend is the sum of its hours. |
| `lazybox.access.review()` | none | Asks Lazybox to open its own sheet of what the extension may read and do, where the person approves or declines what it asks for. Lazybox decides: `{shown: true}` when the sheet opened, `{shown: false}` when the extension asks for nothing new or the person already closed the sheet on this request since the panel opened (a notice with **Review access** stands in its place). The panel reloads with its new grants when they change. Use it from a button the person presses, beside what the missing access would show, and say where the sheet is when it did not open. An app without this call rejects with `unknown-method`. |
| `lazybox.conversations.show(sessionId)` | `show:conversations` | `{shown: true}` once the window shows it |
| `lazybox.messages.send(sessionId, text)` | `send:messages` | `{sent: true}` (text up to 32 000 characters) |
| `lazybox.run(action, argument?)` | `do:<action>` | `{done: true, detail}` once the window ran it |
| `lazybox.every(ms, fn)` | — | Runs `fn` now and every `ms` (at least 1 s; slower while hidden); returns `stop()`. |
| `lazybox.on('theme', fn)` | — | Called with the theme when the person changes it (already applied). |
| `lazybox.call(method, params)` | the method's | The raw call. |

Times are Unix milliseconds. `do:` actions are those `lazybox do --list` marks
safe (show, focus or arrange): `inbox.open`, `attention.next`,
`layout.maximize`, `changes.show`, …

## The theme

`lazybox.js` sets every theme token as a CSS custom property on `<html>`
(`--bg`, `--surface`, `--surface-raised`, `--line`, `--text`, `--text-muted`,
`--accent`, `--accent-solid`, `--ok`, `--warn`, `--danger`, `--chart-1` …
`--chart-7`, and the rest of the [token catalogue](../../APPEARANCE.md)), plus
`--font-ui`, `--font-mono` and `--text-scale`, and `data-scheme="dark|light"`.
`_lazybox/lazybox.css` styles the page, buttons (`button.primary`) and
`.card` with them.

## What the page may load

| | Allowed |
| --- | --- |
| Scripts, styles, fonts, media | The extension's own files and `_lazybox/` |
| Images | Its own files, `data:` and `blob:` |
| `fetch`, XHR, WebSocket | The `network:` hosts you approved |
| Frames, workers, plugins, forms, popups, top navigation | Nothing |
| Inline scripts and styles, `eval` | Nothing |
| Navigating its own frame | Its own pages only |

## `lazybox extension`

| Command | What it does |
| --- | --- |
| `lazybox extension new <id> [--name N] [--example ID]` | A starting extension (or a copy of an example) in the extensions folder; never replaces one. |
| `lazybox extension validate [<id>\|PATH…]` | Each extension as the Runner reads it: problems as `file:line`, exit 2 when one does not load. |
| `lazybox extension list` | Each extension and whether it is on, needs approval, asks for more or does not load. |
| `lazybox extension path` | The extensions folder. |

Each installed extension has a **Details** page in Settings → Extensions and in the Extensions panel. The page shows its description, panels, access and available settings. Review and approve access in the app.

## Catalog listings and background workflows

The bundled catalog uses Mission & Orchestration, Improve Agent Work, and Subscription Management. Choose the matching `category` for a new extension, up to twelve `keywords` for search, and
`caption` for the preview description. Include a JPEG named `preview.jpg` in
the extension folder, at most 32 KiB and 1280 pixels on either axis. Settings
and the Extensions panel show it before approval. Older manifests are listed
under Other. The bundled screenshots use fixture data and can be refreshed
with `node scripts/capture-extension-previews.mjs`.

Archive reviews and Know Me's learning read bounded excerpts. When recent tool output fills the journal excerpt, the Runner retrieves the initiating user message from its turn index so the review still has the request and its citation.

**Know Me** is the `clone-me` extension: its id, its `answer:preferences` grant and its state file (`<state>/clone-preferences.json`) keep their old names, so an installation and its approval made as *Clone Me* keep working. Its page is the extension's page in Settings → Extensions.

- **About you** is the one profile Settings → Agents & workspaces → About you edits ([ABOUT_YOU.md](../../ABOUT_YOU.md)). The page saves it with the settings (`SaveRunnerSettings`), and an entry an agent proposes joins the same profile when you add it. There is no second copy.
- **Style, Verification and Ask me about** are lists of items (`CloneProfile.preferences`), one line each, each with where it came from: *written* (you wrote it) or *learned*, with the conversation it was learned from when known. The Runner dates each item. Coding agents are told them in the `about-you` section of their briefing, a label and then the section's items, one per line: the same text the free-text profile gave, so the migration changes no running conversation's briefing. A profile saved before items is read as items, every non-blank line one item of its section, in order, and written as items on its next save; the text fields (`style`, `testing`, `ask_when`) stay, a line per item, for an older client, whose save keeps each line's item and where it came from.
- **Learn from my conversations** asks a read-only assistant on your most recent coding account for preferences, each a complete line you wrote, filed under `style`, `testing` or `ask_when`; a line not in a message you sent is dropped. Each proposal names the conversation of yours it quotes. Questions it asks carry the section their answer belongs in. The same review proposes entries for About you, each with the quote it rests on. Nothing is saved until you add it; a proposal you dismiss is not proposed again.
- **Remembered answers**: an owner can mark a non-secret answer for reuse in the same workspace (*Let Know Me reuse this answer*). Each can be forgotten. Older answers saved without a workspace are ignored.
- **Answer routine questions for me** (`CloneProfile.auto_answer`): on once the extension is approved, off by the person's choice. While it is on, for a new single-choice question whose options one of your Style or Verification items names, or one with a remembered answer, the assistant checks that the preference applies, your *Ask me about* items, and that the question is not about authorization, disclosure, deployment, spending or destructive changes; it answers, or returns `ASK` with a reason. Off, no question is consulted on. A save that does not carry the switch keeps it. Needs-input hooks fire immediately, including while the assistant is checking.
- **Answer activity** (`CloneProfile.activity`, `<state>/clone-activity.json`, the newest 200): each answer Know Me gave, with when, the workspace, the conversation, the question, the answer and why (the item that named it, or the remembered answer it reused), and each question it left to the person with the assistant's reason. Its id is the answer's operation id, so the conversation's *Answered by Know Me* line links to its entry (**Why?**).
- **No Undo.** An answer is delivered to the agent as soon as it is applied, and the engine refuses a second answer to a resolved request, so an answer cannot be withdrawn before the agent acts. The log offers **Don't answer this kind of question again** instead, which deletes the item the answer rested on, or forgets the remembered answer it reused.

**Lessons** (subtitle *Compound Engineering*) uses `review:archives`. Its
id stays `compound-engineering` and its grant `review:archives`, so an install
and its approval made under the old name keep working. It reviews work for
lessons in two ways, and never reviews the same work twice. Both publish a
typed report (below), and **Settings → Learning** gathers every proposal.

**With the person, when closing work.** While it is on, the **Archive
workspace**, **Delete workspace** and **Archive conversation** dialogs offer
**Review lessons first (Compound Engineering)**. This checkbox starts off
every time. **Check all** leaves it off. Selecting it changes the main action
to **Start review**. Starting a review opens a separate **Lessons** panel.
Closing the panel keeps the review and the work open. Return to it through
**Compound Engineering Session**. A workspace with a live or saved workspace
review skips the checkbox on both Archive and Delete. Conversation reviews
are tracked separately for each conversation, including resumed attempts.
If review history is unavailable, use the menu to open Lessons.
Approvals and failures still reach the Inbox. The agent can read the
workspace repositories. It runs on the reviewed work's
subscription, model, gateway and permission, so it can write its report
without asking at every step; a read-only work's review gets the Runner's
default permission instead, since a review that cannot write cannot publish.
For a workspace review, Lessons uses the newest coding conversation in the
evidence, skipping earlier Lessons sessions. Reviewers and artifact companions
still contribute evidence. If there is no coding conversation, the first
conversation in the evidence supplies the settings. A newer coding conversation
set to Ask takes precedence over an older one with Full access.
Its first message, from Lazybox, carries the evidence the silent review reads:
recent conversation excerpts, and each repository's `AGENTS.md` and the nested
ones the work names. It asks the agent to summarise what happened, propose
concrete lessons each with its evidence, and wait for the person's approval;
the agent never edits the instruction files itself. The approved proposals are
published as a `lessons.v1` document (`lazybox artifact template lessons`
prints the format) with `lazybox artifact put FILE --id archive-…` to the
review's report, which exists from the start (**Review in progress**). The
Runner refuses a version that does not validate and names the reason, so the
agent fixes it and puts it again. A review with no lesson publishes outcome
`no-lessons`. The brief lists the lessons the person rejected, so they are not
proposed again. A
bar above the review conversation, **Session done? Finish closing …**, opens
the close's own dialog (**Archive workspace…**, **Delete workspace…** or
**Archive conversation…**), without offering the review again. Archiving the
workspace from it ends the review conversation first, as archiving waits for
the workspace's agents. **Compound Engineering Session**, in a workspace's and a
conversation's menus and in the command palette, starts the same review at
any time. Asking again for the same work opens the review already started.
The Runner refuses `StartLessonReview` while the extension or its grant is
off. A deleted workspace whose artifacts are kept keeps the review's report:
choose it, marked *(deleted workspace)*, on the extension's page.

**Silently, when work is archived.** Declining the review archives as before,
and the archive still starts the silent review: a read-only summary assistant
with recent conversation excerpts and the source account. It is skipped when
the person started a review of that work with them (the two share one claim per
workspace or conversation). Deleting never starts it. Workspace reviews reserve evidence space across recent conversations and preserve the latest user corrections alongside agent responses. The assistant answers with a `lessons.v1` document, or `NO_CHANGE`; the report, **Lessons · <workspace or conversation>**, is that document, or, for `NO_CHANGE`, a `no-lessons` record, so "reviewed, nothing new" is visible and never looks like "never ran". A reply that does not validate is published as **Review failed** with the reason.
For a standalone conversation, the review stays in History as **Lessons · <conversation>**.

**The `lessons.v1` report.** A JSON report (kind `report`, schema
`lessons.v1`) with an `outcome` (`proposals`, `no-lessons` or
`in-progress`), a `summary`, and `proposals`. Each proposal has an `id`, a
one-line `title`, a `scope` (`repository`, with `target.path`, a workspace
path such as `api/AGENTS.md` to a Markdown file, and `target.new` for a file
the edit creates; or `personal`, with a `section`: `style`, `verification` or
`ask`), the exact `edit` (`text`, and `find` for the text it replaces, which
must appear once; without `find` the text is added at the end), an optional
`rationale`, and 1 to 8 pieces of `evidence` (a verbatim `quote`, its
`conversation` and the `turn` of its excerpt). Older prose reports stay
Markdown and are listed as *Older report*.

**The Learning inbox.** Settings → Learning, under the **Learning** heading
with Know Me (linked to its own page), lists every pending lesson of every
workspace, deleted ones whose artifacts are kept included, newest first, with
its quoted evidence and **Open conversation**; the pending count badges the
Learning section. Reviews without a proposal are listed as **Reviewed: no new
lessons**, **Review in progress**, **Review failed** or **Older report**.
The person's decisions are kept apart from the reports, in
`lessons-inbox.json` in the Runner's state folder:

- **Accept** on a repository lesson applies it as a pull request. Several
  lessons of one repository can be selected and applied as one. The commit is
  never made in the person's checkout or a worktree with their changes: the
  Runner creates a fresh workspace, **Lessons · <date>**, on a new
  `lessons/<date>` branch (`-2`, `-3`… when taken here or on origin) from the repository's
  default branch, refreshed from origin first; makes the exact edits through
  the workspace's confined file access; commits them (`docs(agents): …`);
  pushes with the GitHub connection's credential; and opens the pull request,
  whose body quotes each lesson's evidence and names its review, workspace,
  conversation and turn; a quoted line that may hold a secret (the pattern
  the Remember chips use) is withheld, since the repository may be public. Lazybox tracks it like any pull request a workspace
  delivers, and the lessons become **Applied** with its link. A retry after a
  failure resumes the same workspace and branch. Without a GitHub connection
  the inbox says so, the lesson stays **Accepted**, and **Copy edit** copies
  the file and the exact change.
- **Add to Know Me** on a lesson about the person files it in their profile
  (an item of Know Me's Style, Verification or Ask me about, learned from
  the conversation its evidence quotes; Know Me must be on) and marks it
  applied.
- **Edit** replaces the exact edit, validated as the report is.
- A decision holds for the proposal it was made on: when the review
  publishes again with other content under the same id, that is a new
  lesson, pending, and the earlier decision (and edit) no longer applies.
- **Reject** is remembered by the lesson's fingerprint (its scope, its file
  within the repository or profile section, and its text, ignoring case and
  spacing): the same lesson proposed by any later review is not pending again
  (*You rejected this lesson in another review*), and both reviews are told
  what the person rejected.

The inbox's RPCs (`ListLessons`, `DecideLesson`, `ApplyLessons`,
`AddLessonToKnowMe`) are owner only and refused while Lessons is off.

<a id="remember-chips"></a>**"Remember?" chips.** Learning also happens where
the person says what they want (`runner/remember_chips.go`). After the Runner
accepts a message the person typed (not a snippet, a quick reply or anything
Lazybox sent), and only while Lessons or Know Me is on:

- **Detection.** Lines of up to 240 bytes that read like a rule (*always*,
  *never*, *don't*, *prefer*, *from now on*, *make sure*…) and hold nothing
  like a secret or an identifier (*token*, *password*, an email address, a
  long key) are candidates; a message without one is not checked at all.
  Otherwise one classifier pass runs in the background, through the same
  read-only assistant as Know Me's learning, on the conversation's own
  account and model: it is asked for at most one explicit, lasting rule, never
  a one-off instruction for the task at hand. Its answer counts only if it is
  a whole line the person wrote (the guard Know Me's learning uses, so "never
  push unless the tests pass" is never offered as "never push"). It is not
  offered when Know Me already keeps it or the person dismissed it there,
  when it was dismissed on a chip, or when the person rejected it in the
  Learning inbox (its lesson fingerprint), nor twice in one conversation.
- **Budget.** Each message is checked at most once, and at most 30 checks run
  in any 24 hours; both are counted in the Runner's state, so a restart does
  not reset them.
- **Storage and wire.** Chips live in `remember-chips.json` in the Runner's
  state with the conversation and the message (its operation) they are under.
  `Session.remember_chips` lists a conversation's chips, offered and decided
  (dismissed ones are not listed), with what the person can choose now, so
  every window shows them with the session it already reads.
- **Choices** (`DecideRememberChip`, owner only; a chip is decided once):
  *This repository* (Lessons on) publishes a `lessons.v1` report with one
  repository proposal: `- <the rule>` added at the end of the nearest
  AGENTS.md, from the conversation's directory up to its repository's root
  (at a workspace's root, the repository the message names, or the first),
  or the root's as a new file; its evidence is the quote, the conversation and
  the message's turn. It waits in the inbox, pending, for Accept → pull
  request like any lesson. *Just me* (Know Me on) files the rule through the
  `AddPersonalLesson` seam: an item of Style, Verification or Ask me about,
  learned from the conversation. *Dismiss* hides the chip and remembers the
  rule. Closing a tab leaves the conversation running. Programs in actions.yaml can
also subscribe to `workspace.archived` and `conversation.archived`.
