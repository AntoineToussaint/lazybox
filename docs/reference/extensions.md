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
| `lazybox.commands.list(sessionId)` | `read:commands` | `{commands: [{id, title, state, exitCode?, startedAt}]}` — `running`, `succeeded`, `failed`, `stopped` |
| `lazybox.missions.board(missionId, afterSequence?)` | `read:mission-board` | Up to 100 public board entries. Sequence and reply identifiers are decimal strings. Pass the last sequence to continue. |
| `lazybox.missions.list()` | `read:missions` | `{missions: [{id, title, canceled, accepted, unreadable, awaitingReview, tasks: [{id, title, status, reason, blockedBy, owner?}]}]}`, one entry per [planned mission](../../MISSIONS.md). Tasks come from the mission's pinned plan; `status` is the latest attempt's (`planned` before the first), `blockedBy` the task's dependencies, and `owner` that attempt's conversation (`canOpen` when it has one). `unreadable` marks a plan the client could not read. Legacy missions are [retired](../../MISSIONS.md#legacy-missions-retired) and not listed. Older clients list legacy missions in the same shape and may omit `accepted`, `unreadable`, `blockedBy` and `owner`; treat ownership as unknown when `blockedBy` is absent. |
| `lazybox.usage.read({workspaceId?, series?})` | `read:usage` | `{totalUsd, unpriced, groups: [{workspaceId, workspaceName, conversationId, model, provider, inputTokens, outputTokens, cacheReadTokens, cacheWriteTokens, usd, records}], series?}` — `inputTokens` is uncached input, the cache's reads and writes apart; `usd` is `null` when unpriced. With `series: true`, also `series: [{at, …the same fields, unpriced}]`: usage hour by hour (`at`, the hour's start in UTC), oldest first, counted as the groups are, so a period's spend is the sum of its hours. |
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

Archive reviews and coding-style interviews read bounded excerpts. When recent tool output fills the journal excerpt, the Runner retrieves the initiating user message from its turn index so the review still has the request and its citation.

Clone Me uses the Runner-managed `answer:preferences` grant. Open **Teach Clone Me** on the Clone Me details page in Settings → Extensions to describe coding style, testing expectations and decisions you want to make. The interview suggests explicit preferences found in retained messages. **Learn from recent conversations** asks a read-only assistant on your most recent coding account to find explicit preferences and tailor follow-up questions from bounded conversation excerpts. Each suggested coding preference quotes a complete line you wrote, including its conditions. Inferred preferences can be explored in the interview. The same review proposes entries for **About you** (your background, your expertise per area, your strengths, what you are growing in, how to talk to you), each with the quote from your own messages it rests on; a proposal whose quote is not in a message you sent is dropped. Choose **Add** on the ones you accept. Saving shares the confirmed profile with coding agents. Saving only coding preferences keeps any About you edits made in Settings while the interview was open. If both editors change About you, the Runner asks you to reopen a stale interview before saving its changes. About you is the profile in Settings → Agents & workspaces ([ABOUT_YOU.md](../../ABOUT_YOU.md)). The interview lists saved answers by workspace and lets you forget individual answers. An owner can mark a non-secret answer for reuse in the same workspace. Before reusing it, the assistant checks the question, the saved answer and your current “ask me when” preferences. Authorization, disclosure, deployment, spending and destructive decisions stay with you. Older answers saved without a workspace are ignored. For new single-choice questions, the assistant considers choices named in your confirmed profile. Needs-input hooks fire immediately, including while the assistant is checking. A successful Clone Me answer resolves the pending question in the conversation.

Compound Engineering uses `review:archives`. Archiving a workspace or
conversation starts a read-only summary assistant with recent conversation
excerpts and the source account. Workspace reviews reserve evidence space across recent conversations and preserve the latest user corrections alongside agent responses. New reusable lessons appear in workspace Artifacts with proposed edits and verification steps. A review that finds no new lesson finishes without publishing a proposal.
For a standalone conversation, the proposal stays in History as **Compound Engineering · documentation review**. Closing a tab leaves the conversation running. Programs in actions.yaml can
also subscribe to `workspace.archived` and `conversation.archived`.
