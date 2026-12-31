# Extensions: panels you add

An extension is a panel you write in HTML, JavaScript and CSS — a board of
your agents, a cost dashboard, a view of your own service — and keep in a
folder. It can also be an [account policy](#account-policies) with no panel at
all, such as *Subscription Management*. A panel runs in a sandbox, apart from Lazybox, and can read and do **only
what you allow** it, which Lazybox shows you in words before it runs. It cannot
read your files, terminals or messages, run commands, change a setting, see a
credential, or reach any site you did not allow.

Know Me and Lessons (Compound Engineering) are background workflows run by the Runner; **Settings → Learning** groups them.
Open **Extensions** in the main navigation to browse installed and available extensions together. Select an extension’s name to open its page, even before installation. The Extensions tab restores the open page when you reload. Use **Back to extensions** to return to the catalog. Search by name or purpose, filter by category or installation status, and select a thumbnail to enlarge its preview. After approval, open the **Know Me** page to say how you work. Lessons checks applicable repository instructions and proposes lessons, each with its exact edit and a quote from the conversation it rests on. Choose **Compound Engineering Session** to start a review at any time. Decide on its proposals in **Settings → Learning**.

### Closing a workspace

Choose **Archive workspace…** to keep files, artifacts and conversation history.
If sessions are open, check the list and choose **End sessions and archive**.
That single action stops those sessions and their commands, then archives the
workspace. If the list changes before confirmation, check the refreshed list.
If a stop fails, some sessions may already have ended. The workspace stays open.

When Lessons is enabled, **Review lessons first (Compound Engineering)** is
optional and starts unchecked. Select it and choose **Start review** to keep
the workspace open for discussion in a separate Lessons panel. Dismiss the
panel to return to your work. The panel stays connected to the Runner
that owns the review, even when you open it from another Runner’s Agents list.
**Compound Engineering Session** reopens it.
Archive and Delete skip the checkbox once a workspace review exists. A
conversation has its own review when you archive it.
Deleting files always requires its own confirmation.

The **Know Me** page holds, in one place:

- **About you**, the same profile as Settings → Agents & workspaces → About you, saved with the settings.
- **Style**, **Verification** and **Ask me about**: lists of short items, each saying where it came from (*You wrote this*, or *Learned from* the conversation, which opens). Each has **Edit** and **Delete**; add your own under each list.
- **Learn from my conversations**: proposals, each a line you wrote, filed under the section the model chose. Change the section if you like, then **Add** or **Dismiss** (a dismissed one is not proposed again). Questions it asks become an item when you answer them.
- **Remembered answers**, each with **Forget**. Tick *Let Know Me reuse this answer* on a question to add one.
- **Answer routine questions for me**: on once Know Me is approved. Off, every question waits for you.
- **Answer activity**: every question Know Me answered (when, where, the answer, and the preference or remembered answer it rested on) and every one it left to you, with its reason. An answer reaches the agent at once, so it cannot be taken back: **Don’t answer this kind of question again** deletes what it rested on instead. A conversation shows *Answered by Know Me* on such an answer; **Why?** opens its entry.

When you state a lasting rule in a message ("Always run make check-release before you push."), a **Remember?** chip under your message offers to keep it: **This repository** proposes it for the repository's AGENTS.md in Settings → Learning, **Just me** adds it to Know Me, and **Dismiss** hides it for good. It needs Lessons or Know Me on and never slows a send.

**Settings → Learning** lists every pending lesson across your workspaces: **Accept** opens a pull request for a repository lesson, **Add to Know Me** files a lesson about you as an item of your Know Me profile, **Edit** changes the exact edit first, and **Reject** is remembered so the lesson is not proposed again. On the **Lessons** page, choose a workspace to read each of its reviews.


## Install from a public GitHub repository

1. Open **Extensions → Install from GitHub**. Enter a public GitHub URL or `owner/repo`.
2. If `extension.yaml` is in a subfolder, enter its path from the repository root. The repository must already contain the panel files. Lazybox does not run build scripts.
3. For a reproducible snapshot, enter the full 40-character commit SHA. Leave it blank to download the default branch once.
4. Choose **Install snapshot**. Check the source and requested permissions before choosing **Allow and turn on**. **Not now** leaves the extension disabled.

The Runner downloads anonymously. A private repository, a branch URL or a link to a file will not work. Each install is a local copy. To change versions, keep a copy of any local edits before removing the extension and installing another snapshot. Removal deletes the installed files and approval.

## Try one

1. Open **Extensions** in the main navigation, or **Panels → New Extensions panel** to browse the same catalog beside your conversation.
2. Find *Agent board* or *Mission Planning* and choose **Install**.
3. Read the sheet: what it can see, what it can do, where it can connect.
   **Allow and turn on** — or **Not now**.
4. Choose **Open <panel name>** to use it. Installed, enabled panels also appear by name in the workspace’s **Panels** menu, the tab **+** menu and **⌘K** command search. You can close and reopen them there without returning to extension settings.

Open **Inbox** to answer a blocked conversation, investigate failed pull request checks, or review a deployment approval. Enable GitHub deployments in the repository connection settings.

| Category | Extension | What you can do |
| --- | --- | --- |
| Mission & Orchestration | Mission Planning | Define an outcome, acceptance checks and dependencies before submitting a plan for approval. |
| Mission & Orchestration | Agent Theater | Watch a conversation delegate work and see the subagents finish. |
| Mission & Orchestration | Agent board | Inspect task ownership and dependencies while a mission runs. Clicking Refresh during an update queues one more read. |
| Improve Agent Work | Know Me | Tell agents who you are and how you work, and see every routine question it answered for you. |
| Improve Agent Work | Lessons (Compound Engineering) | Accept, edit or reject lessons from closed work, and apply them as pull requests. |
| Subscription Management | Subscription Management | Manage the accounts that can take over when a provider reaches a subscription limit. |

The panel's bar switches between your extensions (*All extensions…* lists
them, and what waits for your approval), shows what the one in front may do
(the shield) and reloads it.

Existing installations and locally authored extensions remain in the Runner’s extensions folder with their saved grants.

## Check host support

`await lazybox.ready` returns the host’s `supportedMethods` and `supportedEvents`.
Older hosts may omit both fields. For optional features check support and
the corresponding approval separately. For example, a panel can offer a
reminder button when `info.supportedMethods?.includes('reminders.create')`
and `info.grants.includes('manage:reminders')` are both true.

Use `lazybox.every` for periodic updates. It pauses in hidden windows and
inactive dock tabs, then refreshes when the panel returns. A refresh that
is already running finishes before another starts. Call the returned stop
function when the panel no longer needs updates. An uncaught refresh error
or timeout appears once per repeating message. A successful refresh resets
that notice suppression. Permission refusals keep their own access notices.

## What an extension may do

When you allow an extension, you allow exactly the grants its sheet lists:

| In the sheet | Grant |
| --- | --- |
| See your workspaces | `read:workspaces` |
| See your conversations (titles, status — not messages) | `read:sessions` |
| See what needs you | `read:attention` |
| See subagent activity | `read:subagents` |
| See subagent task names (may include instruction excerpts) | `read:subagent-names` |
| Read captured assignment, progress and reply excerpts | `read:subagent-messages` |
| See which files the agents read or change (paths, not contents) | `read:subagent-files` |
| See who requested a shell operation, the result and Devbox health counts | `read:operations` with `read:subagents` |
| See workspace branch, commit ID and change counts | `read:git` |
| See conversation and shared workspace run titles and results (titles can include command text) | `read:commands` |
| See your missions | `read:missions` |
| See token use and cost | `read:usage` |
| Show a conversation | `show:conversations` |
| Run “Open the inbox” (one action that only shows, focuses or arranges) | `do:inbox.open` |
| Send messages as you | `send:messages` |
| Move Claude (or Codex) conversations to another of your accounts at a limit | `switch:claude`, `switch:codex` (an [account policy](#account-policies)) |

and the network hosts it lists, if any (“what it can see, it could send to
these sites”). Everything else is refused; the panel says so quietly
(“*Agent board asked to send messages as you; you have not allowed it*”, with
**Review access**).

**Updates.** On startup, Lazybox updates unedited copies of bundled extensions automatically. It keeps your approvals and asks before granting any additional access. If you edited your copy, open its details to compare it with the shipped version. **Replace with the shipped version** keeps your edited copy aside.

If an extension's files change to ask for more, it keeps running
with what you allowed and shows **Asks for more** in Settings and in its panel
bar; the sheet marks what is new. Asking for less needs nothing from you.

Open **Settings → Extensions → Details** for any installed extension, including ones that work in the background. The page shows what it adds, whether it’s enabled, and what access it requests. From there you can turn it on or off, review access, use any extension-specific settings, open its panels, or remove it. Installation opens this page unless you keep browsing. If you move on during installation, choose **Review access** in the completion notice when you’re ready. Use **Extension details** in a running extension panel to return to its details.

For manifest settings, use **Copy folder path** under **Extension files** and edit `extension.yaml` in that folder on the Runner.

## Account policies

The **Automatic switching** section lists each provider, included accounts and their latest reported status. If multiple approved policies cover a provider, the Runner uses the first by extension ID. The other policies name the active one. A disabled policy or a provider awaiting approval shows its state here. Choose **Manage subscriptions** to include or exclude accounts. Conversation-specific settings can change which accounts a running conversation can use.

An account policy says what Lazybox does when a conversation reaches its
subscription's limit. It is a few lines of the manifest that the Runner reads
itself; no code of the extension runs, and no panel is needed:

```yaml
# extensions/subscription-rotation/extension.yaml (bundled; Settings → Extensions → Available to install)
lazybox: 1
name: Subscription Management
grants: [switch:codex, switch:claude]    # the providers it may switch
accountPolicy:
  switchOnLimit: true
  accounts: []          # accounts to try, in order (ids); empty is every other signed-in one
```

Nothing switches until you allow it, for exactly the providers its grants name;
an edit that adds one is asked again. Turning it off stops switching at the
next limit, running conversations included. Settings → Subscriptions →
**Automatic switching** still leaves one account out. For Claude, the sheet and
Settings say plainly that Anthropic's terms may not allow moving between Claude
subscriptions to keep working past a usage limit, with a link to them.

A policy can also continue the work in **another agent** once none of the
conversation's own accounts can take work (limit reached, sign-in gone,
billing problem):

```yaml
grants: [switch:claude, continue:codex]   # continue:<agent> for each agent below
accountPolicy:
  switchOnLimit: true
  continueIn: [codex]   # agents to continue in, in order: claude, codex, acp:<id>
```

Lazybox then opens a new conversation in the same workspace on that agent,
once, and sends it the conversation so far and where the work stands; both
conversations link to each other. A short rate limit waits instead. The bundled
policy leaves `continueIn` commented out, so nothing leaves its agent unless
you add it with its `continue:<agent>` grant and allow the extension again (an
edit that adds the grant is asked again before it moves anything). Assistants,
reviewers and agents an orchestrator started stay where they are.

## Make your own

```sh
lazybox extension new my-panel          # ~/.config/lazybox/extensions/my-panel
lazybox extension validate my-panel     # every problem by file:line
```

To try the starter before enabling it, run `lazybox extension preview my-panel`.
Open the local URL and switch the sample inbox between Waiting, Mixed, Empty and
Denied. Mixed includes a question, an approval and a completed turn. The starter
shows only pending decisions with their workspace and request text. Denying the
read clears stale requests. To add an **Open conversation** button on a real host,
add `show:conversations` to the manifest grants and approve it. The panel cannot
answer requests for you. Preview supports `read:attention` with sample data only. Other bridge
calls are refused. Choose **Reload panel** after edits or restart preview
after manifest changes. Use `--panel ID` to select a different entry. Ctrl+C
stops the server.

To share a copy, run `lazybox extension pack my-panel --out my-panel.zip`.
Choose a new file outside the extension. Review the archive before sharing.
It includes supported assets throughout the folder, skips hidden files and
node_modules, and rejects links and unknown file types. Nothing is uploaded.
Unzip into the folder printed by `lazybox extension path` and review grants in
Settings → Extensions. Both commands also accept a folder path.

The starter contains `extension.yaml`, `index.html`, `app.js`, `style.css` and
`lazybox.d.ts` (the bridge's types, for your editor). Open a **New Extensions
panel**, review and allow it, and edit: **every save reloads the panel**.

```yaml
# extensions/my-panel/extension.yaml
lazybox: 1
name: My panel
panels:
  - {id: main, title: My panel, icon: puzzle, entry: index.html}
grants: [read:attention]
network: [https://api.example.com]     # or [] for none
```

```html
<!-- index.html: Lazybox serves _lazybox/ to every extension -->
<link rel="stylesheet" href="_lazybox/lazybox.css">
<script src="_lazybox/lazybox.js"></script>
<script src="app.js" defer></script>
```

```js
// app.js
lazybox.ready.then(info => {
  const interval = info.supportedEvents?.includes('attention.changed') ? 60000 : 5000;
  lazybox.every(interval, async () => {
    const { items } = await lazybox.attention.list();
    render(items.filter(i => i.state === 'needs-input'));
  }, 'attention.changed');
});
```

- **Use the theme.** `lazybox.css` and `lazybox.js` set the person's theme as
  CSS variables — `var(--surface)`, `var(--text)`, `var(--text-muted)`,
  `var(--accent)`, `var(--line)`, `var(--chart-1)`… — and update them when it
  changes. Use them and your panel matches dark, light and every theme.
- **Scripts and styles live in files.** The sandbox refuses inline `<script>`,
  `<style>`, `style="…"` and `eval`. Setting `element.style.width` from your
  script is fine.
- **No storage, no popups, no leaving the panel.** `localStorage` and cookies
  throw; links and forms do nothing outside the panel.
- **The network** is only the hosts in `network:`, over https (or a service on
  this computer, `http://localhost:PORT`).

Every call, its grant and what it returns: [the bridge
reference](../reference/extensions.md). How it is kept safe:
[EXTENSIONS.md](../../EXTENSIONS.md).

### Agent Theater

Install and enable **Agent Theater** once. Beside a conversation, choose **Panels → Agent Theater**, or press **⌘K**, search “Agent Theater” and choose **Open Agent Theater**. Its panel stays in your saved workspace layout until you close it; the same command brings it back.
It follows the panel’s conversation. Counts separate working agents, those needing input or approval, failures, finished tasks and other reported states. Choose **Needs attention** to focus on waiting and failed work, or search task names and captured excerpts. Rows remain in place as updates arrive; **Attention first** explicitly reorders them.

Select a task to read its initial assignment, latest captured progress and last captured report alongside the list. Run time describes the current or last reported run, not the agent’s lifetime. Excerpts can belong to an earlier run; missing reports are not treated as success. A provider does not always report every part: Codex’s current sub-agents come with the task name their parent gave them and no assignment. A finished task stays finished when its provider later lets go of it; **Not reported** is left for an agent whose provider lost track of it while it worked. **Open recorded transcript** opens the available instructions and replies in Lazybox’s existing subagent viewer. **Delegation** shows reported parent relationships with collapsible branches.

The **Tokens** column and the header ticker count the providers’ reported cumulative token use (Claude reports it per task; Codex sub-threads report none and show “—”). The ticker also shows the rise per minute over the last observed minute. **Timeline** draws one lane per agent from its reported start to its end, or to now while it works, with the “now” line at the right edge; ticks mark the phase changes this panel observed while open, so earlier work is not replayed. Lanes are capped at 40; the window covers the last 30 minutes, and selecting a lane selects its task. Figures are the providers’ own reports, not a billing statement.

**Live activity** shows the latest observed request or result above the map. Switch between **Activity constellation** and **Footsteps** to follow the same work. A dotted line leads from the agent (or its recent location on the file map) to the highlighted request’s destination. A robot travels the route when a new request or result arrives. During a burst the map groups requests by agent and destination and shows up to six trips per update, giving a new failure priority. On Footsteps the starting point shows where the agent was last seen, without implying a command used that file. When the agent has no visible location, the destination still lights up.

**Recent requests** lists up to 64 shell calls and 64 file requests, newest requests first. Results update the original request, so a new failure can appear partway down the list. **Inspect agent** selects the reporting subagent. **Local** flags setup approvals. Open **Delivery** to check for GitHub alerts. The same work can appear as an agent request and a managed run. The label describes the first recognized operation in a script. The result belongs to the whole shell call, so a completed script does not confirm every step ran. Unknown calls can appear as **Shell command**. Only calls reported while the Runner was listening appear here. This list starts over when the Runner restarts.

Select a category to see more. Workspace data can include work by people and other conversations.

- **Files** opens Footsteps and filters the list to read and edit requests.
- **Git** shows each repository’s local branch, commit ID, change count and last known upstream comparison. It does not fetch.
- **Tests & runs** shows the agent requests first, followed by up to 20 recent managed runs, including their titles and exit codes. Titles may contain command text.
- **Local** shows configured services, ports and setup approvals. Open a preview or logs when available.
- **Delivery** shows tracked pull requests, checks and deployment alerts from GitHub. It checks for alerts while this category is open.
- **Devbox** shows reported requests and observations from a direct `devbox status --json` or `devbox check --json` call with a recognized v1 result. Workload counts cover only the reported namespaces. A successful HTTPS check leaves sign-in untested.

On an older installation, choose **Review access** to see the additional permissions. The extension cannot run commands, deploy services or approve its own access.

**Activity constellation** shows the delegation network. Select a robot to select its task; highlighted curves show its reported parent and children. Small comets make a single trip along newly observed delegation links. Progress and report changes ripple around their agent; the activity API does not identify their recipient. These are snapshot changes, not message delivery or peer-to-peer communication. Opening the panel or reconnecting does not replay past activity. Pause motion at any time; system reduced-motion settings are respected. With more than 60 agents, the constellation shows a bounded subset including your selected task; the complete received list stays available below. Working agents have an expanding pulse that stops when they wait or finish. **Activity labels** toggles short task and reported phase/tool labels; the selected and working agents take priority where labels fit without overlapping. Labels update from the same activity snapshot, not inferred private thoughts or guessed command intent. The state legend explains node colors. Narrow panels can scroll sideways; selection stays centered on resize, and **Center selected** brings it back after panning.

**Footsteps** is a map of the code the agents are working in, drawn from the folder tree of the files they touch. The folders every touched file shares are the root at the centre; each folder that holds a touched file is a labelled cluster around the map, and lines join clusters under the folder they share. A cluster’s label is its path below the root, shortened in the middle when long. A wording that two folders would share is never used, so two `tests` folders never read alike; the number beside it counts its files. Reads are cool; edits are warm and stay warm; a file touched often is larger. A comet follows each agent from its last file to the next, and a ring names where each agent is standing. The map keeps one height. When agents touch more folders than fit, clusters first draw their files closer together; then the deepest folders are drawn inside their parent, whose label says so (`12 in 2 folders`), and a line under the map says how many. In a crowded map a name that finds no free place goes unsaid: hover a file for its path, and a screen reader is told how many files and folders the map shows and which agents are working there. Clusters move to make room for a new one. Hover a star for its path; select a star or a row of the list under the map to select that agent. Files touched before the panel opened show as quiet embers and are never replayed as motion; **Clear map** clears the file map and its recent requests, and an empty map says what will appear. It needs its own approval: until you give it, the section shows one sentence and an **Allow file paths…** button that opens the approval sheet. It shows paths and never contents, and no path outside the conversation’s working directory. A path is the name the agent used: a symbolic link in the folder is not followed. Each provider states the files of its own calls. Claude’s file tools (Read, Edit, Write, MultiEdit, NotebookEdit) leave touches; so do Codex file changes and the files Codex recognizes a command as reading, and an ACP agent’s reads, edits, deletions and moves. When Codex reports a whole script as one unknown action, Lazybox also recognizes literal input names in simple uses of `cat`, `head`, `tail`, `nl`, `less`, `more`, `bat`, `batcat` and `sed -n` with line ranges. It skips searches, shell expansions, unfamiliar options and relative paths after an uncertain directory change. It does not check whether a file exists. Claude’s shell commands leave no touches. A touch is what a call set out to do when it was announced: an edit you then decline, or one that fails, is still drawn. The map shows where agents are working, not a record of what changed. A conversation whose agent was started by an earlier version of Lazybox shows no touches until that agent is restarted.

Background commands (a test run, a build) stay out of the agent roster; the task count says how many the conversation’s bounded activity holds, and an empty theater beside a conversation that only ran commands says so and points to **Background work**.

Task names and message excerpts have separate approvals. An existing installation asks for permission to read assignment, progress and reply excerpts; until approved, states and timing still work. The panel explains missing access and partial snapshots. It preserves the last received snapshot during a connection failure and marks it disconnected. It does not reconstruct a chronological exchange from polls.

If the transcript is in a separate window, open the subagent from **Background work** there.

Closing a conversation or switching profiles preserves completed child outcomes
from this build onward, and Codex follow-up messages preserve the spawning parent.
Previously saved activity that already lost an outcome or parent is not reconstructed;
use the conversation’s recorded transcript to inspect that earlier work.

### Agent board

Select a planned mission to see the tasks of its pinned plan by state. An open owner button takes you to the conversation of the task's latest attempt. A failed refresh leaves the last loaded mission visible with a notice; **Refresh** reads it again.

### Mission Planning

**Mission Planning** lists workspace conversations in Plan mode. Enter the mission outcome, add one observable acceptance check per line, and record dependencies or constraints you already know. Choose **Plan for approval** on the conversation that should plan. The planner traces the baseline, investigates disproportionate implementation scope, proposes estimates and turns acceptance examples into a versioned delivery spec. Unresolved criteria stay in planning. To run the work, start a [planned mission](missions.md) and approve its plan revision there.
