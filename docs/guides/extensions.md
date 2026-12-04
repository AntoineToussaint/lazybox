# Extensions: panels you add

An extension is a panel you write in HTML, JavaScript and CSS — a board of
your agents, a cost dashboard, a view of your own service — and keep in a
folder. It can also be an [account policy](#account-policies) with no panel at
all, such as *Subscription rotation*. A panel runs in a sandbox, apart from Lazybox, and can read and do **only
what you allow** it, which Lazybox shows you in words before it runs. It cannot
read your files, terminals or messages, run commands, change a setting, see a
credential, or reach any site you did not allow.

Clone Me and Compound Engineering are background workflows run by the Runner.
Open **Extensions** in the main navigation to browse installed and available extensions together. Search by name or purpose, filter by category or installation status, and select a thumbnail to enlarge its preview. After approval, choose
**Teach Clone Me** to assign interview answers to code style, verification, or decisions that need your input. Compound Engineering checks applicable repository instructions and publishes proposed edits with citations to the archived conversation in workspace Artifacts. Use **Archive workspace…** in the workspace menu or **Archive conversation** to trigger a review.

## Try one

1. Open **Extensions** in the main navigation, or **Panels → New Extensions panel** to browse the same catalog beside your conversation.
2. Find *Agent board* or *Cost dashboard* and choose **Install**.
3. Read the sheet: what it can see, what it can do, where it can connect.
   **Allow and turn on** — or **Not now**.

| Extension | What you can do |
| --- | --- |
| Agent board | Search conversations or combine **Unread only** and **Needs attention only**. Open a card to answer the agent. Use **Older conversations** to browse earlier history. |
| Clone Me | Choose **Teach Clone Me** to describe yourself (background, expertise per area, how to talk to you) and assign suggestions to style, verification or decisions. **Learn from recent conversations** proposes entries with the quote each rests on; add the ones you accept, then save for your agents. |
| Compound Engineering | Archive a conversation or workspace, then review the proposed documentation edits in Artifacts. Long instruction files are excerpted and marked for verification. |
| Cost dashboard | Filter spend by period, workspace, or model. Search the conversation breakdown by title or workspace. **Inspect peak spend** ranks conversations in the most expensive interval. |
| Disk Cleanup | Review the saved scan, then choose which build directories and caches to clean. |
| Model catalog | Keep model names and prices up to date between Lazybox releases. It has no panel: the Runner downloads the file the sheet names. |
| Subscription rotation | Choose **Manage rotation accounts** to select which signed-in accounts may take over at a limit. |
| Mailbox | Select a repository or use **Needs you** to find review requests, assignments and mentions. Open the item on GitHub. |
| Release Watch | Switch between approvals, failures and all release activity. Open the deployment or failing check. |
| Runner Radar | Filter blocked conversations by failure or pending input, sort oldest or newest first, and open one. |
| Preview Desk | Find a running preview, inspect a failed service’s log directly, or open the repository setup that needs approval. Choose **Show in Actions** to manage a stopped service. |
| Workspace Bootstrap | Find failed or stopped setup, missing files or pending approvals and open the relevant setup or logs. Include idle services to open one in Actions. |
| Handoff Brief | Pick the pull requests and artifacts to include, write the next step, then review the draft before publishing. If a source is unavailable or capped at 100 entries, the panel identifies it. If a refresh fails, it keeps the last loaded sources for that workspace and labels them. |
| Reminders | Schedule a follow-up at a local time, tomorrow morning or next Monday morning. Cancel it from the scheduled list or snooze a due notice for 15 minutes. |

The panel's bar switches between your extensions (*All extensions…* lists
them, and what waits for your approval), shows what the one in front may do
(the shield) and reloads it.

Opening an extension shows it beside your work and never hides it: only you maximize a panel. Commands you start from one, such as **Clean Go caches…**, run in that panel with their progress and result. They keep running if you close it, and a notification says when they end. Choose **Open in Terminal** to see one in the Terminal panel.

A low-disk-space alert has an **Open Disk Cleanup** button. Refresh space reads the current free space on the Runner home volume. The panel compares current free space with the last scan. Other processes can contribute to that change. The candidate list uses the saved scan. Search by cache name or path, or select **At least 1 GiB** to narrow the list to measured targets. The bundled panel opens the saved report with free space and cleanup candidates, largest measured items first. The original bundled link-only page also opens the report directly. Choose **Clean Go caches…** to remove rebuildable Go caches after a confirmation that lists them, or **Review all targets…** to start a fresh scan in the panel. Click in its terminal, select items in dev-cleaner and confirm to remove them, or quit to keep them. Its output reports cleaned, skipped or failed items. The panel shows the time of its last scheduled scan. **Dismiss**, or opening Disk Cleanup from the alert, hides the current warning in this window, including after reload. A change in pressure can show a new warning.

Mailbox, Release Watch, Preview Desk, Runner Radar, Workspace Bootstrap and Handoff Brief support filtering their current list and refreshing it on demand. Row actions open the corresponding conversation, preview, log or GitHub item where available.

## What an extension may do

When you allow an extension, you allow exactly the grants its sheet lists:

| In the sheet | Grant |
| --- | --- |
| See your workspaces | `read:workspaces` |
| See your conversations (titles, status — not messages) | `read:sessions` |
| See what needs you | `read:attention` |
| See a conversation's commands (not their output) | `read:commands` |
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

**Updates.** Installing a bundled extension copies its files into your extensions folder. App updates preserve those copies, including your edits. To get a newer bundled panel, save any local edits you want to keep, then remove the installed copy and install it again from the catalog. Review its access when enabling it.

If an extension's files change to ask for more, it keeps running
with what you allowed and shows **Asks for more** in Settings and in its panel
bar; the sheet marks what is new. Asking for less needs nothing from you.

Open **Settings → Extensions → Details** for any installed extension, including ones that work in the background. The page shows what it adds, whether it’s enabled, and what access it requests. From there you can turn it on or off, review access, use any extension-specific settings, open its panels, or remove it. Installation takes you to this page. Use **Extension details** in a running extension panel to return to its details.

For manifest settings, use **Copy folder path** under **Extension files** and edit `extension.yaml` in that folder on the Runner.

## Account policies

**Manage rotation accounts** opens Subscriptions, where you can include or exclude individual accounts from automatic switching.

An account policy says what Lazybox does when a conversation reaches its
subscription's limit. It is a few lines of the manifest that the Runner reads
itself; no code of the extension runs, and no panel is needed:

```yaml
# extensions/subscription-rotation/extension.yaml (bundled; Settings → Extensions → Available to install)
lazybox: 1
name: Subscription rotation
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

That writes `extension.yaml`, `index.html`, `app.js`, `style.css` and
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
lazybox.every(5000, async () => {
  const { items } = await lazybox.attention.list();
  render(items.filter(i => i.state === 'needs-input'));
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

Handoff Brief can include all sources or clear the selection before drafting. Preview Desk shows setup approvals, missing-file counts and interrupted setup beside the affected service, with a link to its repository setup.

### PR Create / Explain and Mission Planning

Install either panel from the Extensions catalog. Select a workspace and a conversation with a provider account. **Explain as artifact** asks that conversation to inspect a tracked PR or the current changes and publish the explanation in workspace Artifacts. **Create draft PR** explicitly requests GitHub publication for the current branch. Read the artifact for examples, interface changes, implementation evidence and verification gaps. Rerunning the explanation requests a new version of the same report.

**Mission Planning** lists workspace conversations in Plan mode. Enter an outcome and choose **Plan for approval** on the Mission orchestrator's conversation. The planner traces the baseline, investigates disproportionate implementation scope, proposes estimates and turns acceptance examples into a versioned delivery spec. Unresolved criteria stay in planning. Configure the Mission grant to require plan approval. Review the spec revision, task boundaries and estimates in the native approval sheet before dispatch. A conversation without a Mission grant can prepare artifacts but cannot submit the Mission proposal.

### 1Password

Install **1Password** from Extensions and approve its login-fill permission. On the Runner’s Mac, enable **Settings → Developer → Integrate with 1Password CLI** in 1Password and install the `op` CLI. During **Take over**, focus the username or password field on the HTTPS page. Open **Fill with 1Password**, paste the Login item’s private link or ID, choose the field, then click **Fill field**. Review the item, field, and destination in the approval card and choose **Allow this fill once**. Every fill requires your approval before Lazybox reads the item. Use a Login item with that exact site saved in its website field.

### Edit messages

Install **Edit messages** and approve its permission to enable editing delivered
Claude and Codex prompts. Choose **Edit** on a message, revise it, then press Enter.
The current execution stops and the conversation continues from the revised
prompt with the current workspace files. If you have not changed the text,
nothing is sent. Turn the extension off to hide these
controls and prevent new edits. Earlier edits remain part of the conversation.
