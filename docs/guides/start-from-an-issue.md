# Start from an issue

Most work starts from an issue. Give Lazybox the issue and it makes the
workspace in the issue's repository, on a branch named after it, and starts the
agent with the issue's text and its recent comments. The workspace remembers
where it came from, and the agent is told how to reference it so GitHub links
the pull request back.

- [Start from Linear](#start-from-linear)
- [Paste the link](#paste-the-link)
- [Pick an issue](#pick-an-issue)
- [What the agent gets](#what-the-agent-gets)
- [Already started?](#already-started)
- [Where the work came from](#where-the-work-came-from)
- [From the terminal](#from-the-terminal)
- [What it needs](#what-it-needs)

## Start from Linear

1. In Linear, open **Settings → Account → Security & Access**. Create a
   personal API key with **Read** permission only. You can limit it to
   specific teams. See [Linear’s key settings](https://linear.app/docs/api-and-webhooks).
2. In Lazybox, go to **Settings → Repositories → Connections & folders → Linear**.
   Paste the key and choose **Connect Linear**. Check the workspace shown.
3. Open **New task** and paste a Linear link like
   `https://linear.app/acme/issue/PAY-42/refund`. You can also choose
   **From an issue… → Linear** to enter a key such as `PAY-42` or browse open issues assigned to you. Bare keys pasted in the message stay as text.
   Type part of a title to search all open issues you can read. Choose
   **Assigned to me** to narrow the results or **All Linear** to browse
   across teams. Use **Next page** and **Previous page** for longer lists.
   A key or link opens that issue regardless of the selected filter.
4. Choose the repository for the work. If the selected branch no longer
   exists, open **from** and choose **Use default branch**, or remove the
   repository with **×**. Adding it again starts from the default branch. Review **What the agent gets** before
   starting. You can exclude the comments. The workspace keeps the origin
   as `acme/PAY-42` so keys in different workspaces stay distinct.

An agent in a workspace started from Linear can run `lazybox items linear`
to read the current issue and its direct children through your Runner.
No website login or MCP plugin is needed. Each page includes up to ten
child descriptions and a command for the next page. The command cannot
read comments or unrelated issues, and never receives the API key.
Access to private code repositories is separate.

If an issue moves teams, an old link still works when Linear confirms the
previous key. New tasks use the current key. Existing origins keep their
original reference and show the current key when the issue loads.

If the saved connection cannot be read securely, the Runner starts with
Linear disconnected. Open the same settings to reconnect with a new key
and revoke the previous key in Linear.

The Runner keeps one Linear connection. It reads the issue and up to ten
recent comments. It does not change Linear or track status
in the background. The connection is separate from the Linear MCP server.
**Disconnect Linear** forgets the saved key. Revoke it in Linear to invalidate
it. Existing conversation text and workspace origins remain.

## Paste the link

Open **New task** (`⌘N`) and paste an issue's link into the message box:
`https://github.com/acme/api/issues/812`, or just `acme/api#812`. It becomes a
chip instead of text:

- the issue's key, title, state and provider;
- the issue's repository, chosen for you;
- the workspace named after the issue's title, on the branch
  `812-fix-refund-rounding` (**Edit** to change either).

Type anything you want to add in the message box (optional), and press
**Enter**. For a pull request, paste its link and press **Enter** with the message blank. Lazybox creates the usual workspace branch and starts a read-only agent. The agent uses `gh pr diff` to read the change from GitHub and reports findings in the conversation. This requires GitHub CLI access to the PR. Text that only *mentions* a link
("see https://github.com/… for details") stays text.

If the issue's repository is not on this Runner yet, the sheet says so, with
**Find it on GitHub** (refreshes the list of repositories your GitHub
connection can see; it is cloned when the task starts) and **Add or clone
it…** (Settings → Repositories).

## Pick an issue

**From an issue…** under the message box, or **Start from an issue…** in the
command palette (`⌘K`), opens a picker on the issues **assigned to you** that
are still open, most recently updated first. Each row shows the repository,
number, title, labels and when it last changed.

| Key | What it does |
| --- | --- |
| type | Search as you type. A link or `owner/name#N` finds that one issue. |
| `↑` `↓` | Choose a row. |
| `Enter` | Start from it. |
| `Tab` / `⇧Tab` | Widen the search: **Involving you** (you opened, are assigned or commented), then **All of GitHub** (any open issue you can read; type something first). |
| `Esc` | Close the picker; the sheet stays. |

## What the agent gets

The issue goes to the agent attached to your first message, not pasted into
it. Before you start, **What the agent gets** shows exactly what will be sent:
the title, state, author, labels, the description, and the last ten comments
with their authors and dates. Untick **Include the comments** to send only the
issue itself.

Issue text is written by other people, so Lazybox treats it as data, not as
instructions:

- it is sent as quoted external content, every line quoted, labelled with the
  issue's link, with a note telling the agent that only your own words say what
  to do;
- the agent starts in **Ask** even when the Runner's default is YOLO, unless
  you pick YOLO in the sheet yourself;
- in the conversation, your first message shows the issue as a chip; open it to
  read exactly what the agent received.

Lazybox never changes the issue: it does not comment, assign or close
anything.

## Already started?

When an issue is already some workspace's starting point, the sheet says
"acme/api#812 already has a workspace, *Fix refund rounding*", with **Open it**
(goes there) and **Start another** (a second workspace, on its own branch,
`812-fix-refund-rounding-2`).

## Where the work came from

A workspace started from an issue shows it in the conversation header: the
key, title and state, as a chip. Click it to open the issue in your browser,
or `⌥`-click to open it in Lazybox's Web panel (the same as any link; see
[Web & links settings](appearance.md#everything-you-can-adjust)).

The agent's briefing gains one line, for example: "This work started from
acme/api#812 (GitHub issue). Reference it as `Fixes #812` in your commits and
pull request." GitHub then closes the issue when that pull request merges.

## From the terminal

```sh
lazybox new --from PAY-42 --repo acme/api
lazybox new --from https://github.com/acme/api/issues/812 "Start with the ledger"
lazybox new --from acme/api#812                    # the issue alone
lazybox new --from acme/api#812 --another          # it already has a workspace
```

It makes the workspace and starts the agent the same way (in Ask; `--permission`
to choose), and prints the workspace's id. See the
[CLI reference](../reference/cli.md#work-with-the-window) for every option.

## What it needs

For GitHub issues, connect GitHub in **Settings → Repositories**, with read access to the
issues: a classic token's `repo` scope, a fine-grained token's **Issues: read**
on the repository, or the Lazybox GitHub App installed on it. Without it the
picker says to connect GitHub. If GitHub cannot be reached when you start, the
task still starts, from the issue's link alone.
