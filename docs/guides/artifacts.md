# Artifacts

Agents write plans, reviews and specs — in a chat message, or in a file such as
`docs/PLAN.md`. Track one as an **artifact** and it becomes a versioned page of
the workspace: compare versions, export it, and hand it back to an agent.
The Runner verifies each revision against its saved SHA-256 digest when you open it. If a file is damaged, that revision reports an error. Other intact revisions remain readable.

![The Artifacts panel with an artifact page open](../images/artifacts.webp)

## Track something

| From | How |
| --- | --- |
| **An agent's message** | Click **⋯** on the reply or right-click it, then choose **Track as artifact…**. The title and kind (plan, report, spec, notes) are suggested, with a preview. When the message links a Markdown file, the dialog offers **Track `docs/PLAN.md`** (stays in sync with the file) first, chosen already for a short message that mostly names it. Later messages of the same conversation offer **Update "Title" from this message…**, which shows the diff before saving. |
| **A Markdown file** | In Files, right-click the file (or the editor tab, or the file's link in a message) → **Track as artifact**. Lazybox follows the file: each settled change becomes a new version, and the page says *Synced with `api/docs/PLAN.md`*. **Stop syncing with file** keeps every version. |
| **The agent itself** | Agents publish with `lazybox artifact put plan.json --title "Migration plan" --kind plan`; their briefing tells them to. |

## One artifact per topic

Agents revise as they go, and three overlapping documents are worse than one.
An agent keeps one artifact per topic: it publishes a new version of the same
artifact, or merges overlapping ones into one with
`lazybox artifact put STATUS.md --title "Status" --supersedes ID1,ID2,ID3`,
which **retires** the old ones. It can also retire one alone with
`lazybox artifact retire ID --superseded-by ID`.

Retiring is safe and reversible:

- A retired artifact keeps every version. Nothing is deleted; only you
  delete (⋯ → **Delete…**).
- An agent can retire only artifacts agents published. Yours, one you edited,
  and files you track stay put unless you retire them.
- The conversation says what happened: **Merged 3 artifacts into “Status”**,
  with **Undo** to bring them all back.
- The Artifacts panel hides retired artifacts. **Show retired (N)** under
  the list shows them.
- A retired artifact's page says **Retired: superseded by Status**: click the
  title to open the replacement, or **Restore** to bring it back.
- You can **Retire** or **Restore** any artifact yourself from its ⋯ menu,
  or by right-clicking its row.

## Read and compare

Open **Source → Edit source** to edit the latest Markdown, JSON or HTML directly. **Save version** (⌘S or Ctrl+S) publishes a revision. The editor keeps the draft in this window while you switch tabs or review a newer version. If someone publishes first, your draft stays attached to its original version. Copy your changes before discarding it and editing the latest source. Edit a tracked file in its workspace to publish a revision.

An artifact lives in its workspace, and you reach it from wherever you are:

| From | How |
| --- | --- |
| **The conversation** | When the agent publishes or updates one, a card shows under its steps: the title, "Plan · v3", **Open**, and **Compare with v2** for an update. A message you tracked gets the same card. |
| **The chat header** | **3 artifacts** counts what this conversation made (or the workspace's, when it made none). Click it for the Artifacts panel showing just those; the pill's **×** shows the whole workspace. It is not there when there are none. |
| **⌘K** | Lists the artifacts of every workspace, with the workspace's name. Type `*` to search only artifacts. One from another workspace switches there and opens it. |
| **The Artifacts panel** | `]] a`, or the **Panels** menu in the workspace bar → Artifacts. **All workspaces** at the top lists every workspace's artifacts, grouped by workspace. |

The list shows each artifact's kind, latest version, who made it and when. On the
page:

- **Document** keeps prose in a centered reading layout. Tables, diagrams and
  code have extra room. **On this page** highlights your section and lets you
  jump to another one. In narrow windows, open it beside the version details.
- **Changes** — the diff between the shown version and any earlier one.
- **History** — every version with its origin (*you*, *the agent*, *file
  changed on disk*) and time.

The page follows new versions by itself. Rename by double-clicking the title.

## Use it

- **Agent companion** opens a chat beside the artifact, or below it in a narrow panel. When you start a new companion, the Runner includes the displayed saved revision with your first question. For documents over 64 KiB, it sends a labeled excerpt and a command to read that exact revision in full. An existing conversation gets a draft with the version reference and any selected excerpt. You choose when to send. The companion opens the artifact’s source conversation when available. You can choose another conversation in the artifact’s workspace or start a new one. This also works when browsing **All workspaces**. A retained artifact from a deleted workspace offers **Copy artifact reference**.
- **Review update** compares a new revision with the version you started discussing and keeps the companion beside the diff. **Read latest** returns to the updated document.
- **Open in its own window** moves reading and discussion to a second screen. Use the same button again to bring that window forward.
- That window lists every artifact of the workspace on its left: click one to read it there. **⌘B** (or the list's button) hides and shows the list; drag its edge to resize it. On a narrow window the list covers the page until you choose an artifact or press Esc.
- In a chat you moved to its own window, an artifact opens **beside the chat,
  in that window**. Drag its edge to resize it; × or Esc closes it, and **Open
  in main window** shows it in the workspace.
- **Export → Version and date at bottom** adds a footer to the document in
  this window, Markdown copies and downloads, standalone HTML and print or PDF.
  It starts off. The date belongs to the selected saved version. Conversation
  turns do not count as revisions. The saved source, JSON, handoff files and
  authored HTML stay unchanged.
- **Export:** Copy as Markdown, Download .md, Download .html for a standalone
  copy of the selected version with offline styling and an outline for longer documents,
  Print or save as PDF, **Save to
  repository…** (written but never committed — review it in Changes), or
  **Create GitHub issue…** in a workspace repository. The desktop app opens
  the system Save dialog for Markdown, HTML, and JSON exports.

Workspace deletion keeps artifacts and their version history by default. Find them under **Artifacts → All workspaces**. The deletion preview counts artifacts, including retired ones, and hides the artifact option when there are none. **Check all** covers only the required confirmations. Select **Permanently delete workspace artifacts and all their versions** separately to remove them when the undo period ends. Deleting a conversation keeps its artifacts.

## Read an HTML artifact

Publish a self-contained page with
`lazybox artifact put preview.html --title "Deploy walkthrough" --format html`.
Update it with `lazybox artifact put preview.html --id ID`. The format is fixed
at creation and independent of the kind. Select a version to read or
download its original HTML. **Changes** shows a source diff.

An HTML artifact reads like a Markdown one: the same column, title block,
reading time and **On this page** outline (from its headings), set in the
reader's typeface and colours, light or dark. It has no box or scrollbar of its
own: the page is as tall as its content and scrolls with the reader. A leading
heading that only repeats the title is not shown twice. The page's own styles
apply on top, so a designed page keeps its look; inline styles, embedded
raster images, and native HTML controls such as expandable details work. It
runs isolated, with scripts and external resources blocked. A page sized to
the window (slides at full height) scrolls in place instead. Repository file
tracking uses Markdown.

For artifacts managed
directly in Lazybox, select an older revision and choose **Republish vN** to
make that content current while preserving the intervening history.

Select text in the Markdown reader or HTML source before opening **Agent companion**. The draft includes the excerpt and a command to read the exact
revision you had open.

## Publish a TODO list

New CLI records created with an explicit kind default to its validated JSON schema. To import an existing document, specify `--format markdown` or `--format html`. Updates preserve the original format.

The progress ring shows the share of tasks checked in the displayed revision. **Remaining only** hides completed items without changing their numbering or the saved list. Open tasks starting with `You:` are highlighted. When every box is checked, the full list returns. For live pull request verification, check the conversation status. On the current version, use the remaining-tasks action to prepare a chat draft or copy a brief referencing that revision. You can review the draft before sending.

Publish a JSON file with `lazybox artifact put tasks.json --title "Release tasks" --kind todo-list`.
Each entry has a unique stable ID, text, and a status of `todo` or `done`. Array order is display order.

```json
{"schema":"todo-list.v1","items":[{"id":"verify","text":"Verify on phone","status":"todo"}]}
```

Checking an item saves a revision. Earlier revisions can be viewed and exported as Markdown checklists.

## Read a typed document

Open **Document** on a JSON spec to read the problem, requirements, and acceptance criteria. A plan presents its steps in execution order and groups its completion checks. A roadmap groups milestones by phase and shows each milestone’s owner, status, dependencies, definition of done and recorded evidence. Select a dependency to jump to its milestone. A checklist records each check or uncheck as a revision.

## Build a structured artifact

Run `lazybox artifact template plan > plan.json`, edit the example, then run
`lazybox artifact put plan.json --kind plan --format json --title "Release plan"`.
Publishing a version 1 template also infers its kind and JSON format when both flags are omitted. The template command accepts every artifact kind. Publish revisions with the same ID.
The reader renders sections and ordered content, compares revisions and exports Markdown.

| Kind | Fields in version 1 |
| --- | --- |
| Plan | Goal, steps, completion checks |
| Spec | Problem, requirements, acceptance criteria |
| Report | Scope, findings, evidence, verification gaps |
| Notes | Topic, entries |
| Other | Summary, sections |
| TODO list | Ordered items with stable ID, text and status |

### Structure a long document

Start with the decision or result. Give each section a heading that makes
sense in **On this page**. For example, “Roll back if imports lose rows”
tells the reader more than “Considerations”. Use a second-level heading for
each main section and a third-level heading for a topic within it.

Keep one idea per paragraph. Put the main point in its first sentence.
Move supporting evidence into a separate section when it interrupts the
argument. Use tables for comparisons and numbered lists for ordered steps.

### Help readers scan a report

The outline tracks reading progress. The reader numbers main Markdown
sections automatically when there are several and the author has not
numbered them. Use **bold** for a few key phrases. Put the recommendation
and any material limitations in the main text.

For a short callout, put a label at the start of a Markdown blockquote.
Each label has a distinct meaning. The author supplies the claim and its
evidence. Lazybox does not independently verify it.

| Label | When to use it |
| --- | --- |
| `[!FINDING]` | State the most important observation. |
| `[!RECOMMENDATION]` | Suggest a specific action. |
| `[!VERIFIED]` | Name a check that passed and what it established. |
| `[!RISK]` or `[!LIMITATION]` | Identify a possible failure or a limit on the evidence. |
| `[!BLOCKER]` | Explain what prevents progress. |
| `[!PRINCIPLE]` | Set a short principle apart as a pull quote. |
| `[!EVIDENCE]` | Fold optional supporting details. Printed and exported copies open them. |

For a row of metrics or a comparison, start each quoted bullet with a bold
value or option. The panels stack when space is limited.

```markdown
> [!METRICS]
> - **42** checks run
> - **3 min** rollback time

> [!COMPARISON]
> - **Before** Inspect the logs by hand.
> - **After** Replay the failing import.

> [!RECOMMENDATION] Run the replay before expanding the pilot.

> [!EVIDENCE] The test covered two releases and three input formats.
```

In a structured report, the Evidence section starts expanded. Collapse it
to skim the findings, or select Evidence in the overview to reopen it.

### Executive summaries

Start a substantial document with two to four sentences. Give the main result or proposal, why it matters and any decision, blocker or uncertainty. Update the summary with the rest of the revision.

Standard reports, plans, specs and notes (`report.v1`, `plan.v1`, `spec.v1`, `notes.v1`) accept an optional `executiveSummary` string. The reader places it first regardless of field order. Short documents can omit it. Use the existing `summary` in `other.v1`. Specialized schemas such as delivery outcomes and roadmaps retain their own fields. In Markdown or HTML, put an **Executive summary** or **TL;DR** heading near the top. The reader highlights the heading and opening text.

For an existing document, select a version and choose **Artifact actions → Draft TL;DR in chat…**. Review the prompt before sending it. If there is no connected chat, **Copy TL;DR request** copies a prompt with the same pinned revision. The prompt asks for a summary in chat and leaves the saved document unchanged.

### Group related points in a note

In a `notes.v1` document, put a short title (up to 160 characters) and a numbered or bulleted Markdown list in the same entry. The reader groups them in a panel. The title sits beside the list in wide views and above it in narrow views. A numbered prefix such as `01 DESIGN /` gives the panel a separate label.

```json
{
  "schema": "notes.v1",
  "topic": "Pilot outcomes",
  "entries": [
    "01 DESIGN / Agree on the release criteria\n\n1. Choose a pilot team.\n2. Define success together.",
    "Follow up on Friday."
  ]
}
```

Plain entries remain bullets. Existing notes use this layout automatically.

### Writing a report for review

Use the report template for decisions or measurements. Lead with the most important result and why it matters. Give each finding a short opening sentence. Keep sample sizes, units and source revisions in evidence. Put outstanding limits in verification gaps. Scope describes what you examined.

The reader opens a structured report with numbered findings. Select a count to jump to the findings, verification gaps or evidence. **Scan findings** keeps the opening sentences of supported findings on screen. It leaves gaps and evidence visible. **Show full findings** restores the details. These controls change only the view. Existing Markdown and HTML retain their original presentation and source.

### Handing a revision to another person or agent

Use **History** to choose the revision. **Copy reference** beside the version picker copies a command for the displayed revision, even after a newer one is published. For another agent on this Runner, **Copy artifact reference** gives it the exact version. For a portable file choose **Export → Download handoff**. The app verifies the saved revision's byte count and SHA-256 digest and writes a local JSON file. Unsaved draft changes stay out of the file. Inspect the source before sharing. The file contains the full original content, including any sensitive data inside it.

The local `artifact-handoff.v1` format supports Markdown, structured JSON and HTML. A future Hub receiver can use the following fields.

| Field | Meaning |
| --- | --- |
| `origin` | Runner ID, collection ID, artifact ID and version identify the revision together. |
| `parent` | Previous version number and SHA-256 digest, or null for version one. |
| `revision` | Original format, media type, optional schema, author kind, creation time, byte count and SHA-256 digest. |
| `content` | Exact source string. Hash its UTF-8 bytes before parsing or rendering. Treat HTML as untrusted. |
| `currentMetadata` | Title and kind at export time. These can change after a revision is written. |

For reconciliation, a receiver should verify the sender and workspace permissions separately. A matching origin and digest identifies a replay. A different digest for that origin is a conflict. A missing parent requires fetching history before accepting the child. A digest alone cannot authenticate the author. Exporting does not publish, upload, import or grant access. Hub transport, authorization and reconciliation remain separate work.
