# Getting started

Start a conversation with or without a repository.

- [Install](#install)
- [First launch](#first-launch)
- [Your first workspace](#your-first-workspace)
- [Your first agent](#your-first-agent)
- [The keys that matter](#the-keys-that-matter)
- [Use the CLI from your terminal](#use-the-cli-from-your-terminal)
- [Next steps](#next-steps)

## Install

Lazybox is a Mac app for Apple Silicon (macOS 13.5 or later). Download
`Lazybox_<version>_aarch64.dmg` from the
[releases page](https://github.com/AntoineToussaint/lazybox/releases), open it, drag
**Lazybox** onto **Applications**, and open it from there. The releases so far
are prereleases; if macOS refuses to open one, it is not yet signed by Apple:
see [Unsigned builds](install.md#unsigned-builds). A downloaded release uses
the Claude Code and Codex already on your Mac, and offers to install Claude
Code if it is missing.

Or build and install it from a clone, with one command:

```sh
git clone https://github.com/AntoineToussaint/lazybox.git
cd lazybox
make install
```

It checks what the build needs (Xcode Command Line Tools, Go, Node.js, Rust)
and prints the command for anything missing, builds Lazybox (5 to 10
minutes the first time), installs it in `/Applications`, sets up its
background service, the **Runner**, puts the `lazybox` command on your PATH,
and opens the app. Lazybox brings its own Runner, Claude worker, Node and
Claude Code, which only needs you to sign in; you need `git`, and Codex if you
use it. `make update` gets a newer version, `make uninstall`
removes it. Everything else — the prerequisites, where things are,
uninstalling — is in [Install](install.md#install-from-source).

From the first stable release you can install with Homebrew too, and updates
arrive in the app
([Install a published release](install.md#install-a-published-release)). To
work on Lazybox itself, see
[CONTRIBUTING.md](../CONTRIBUTING.md).

## First launch

**The installed app sets up its Runner first.** The first time it opens, a
small *Welcome to Lazybox* window explains the Runner, the background service
your agents run in (it starts when you log in, so agents keep working when the
window is closed), and offers to add the `lazybox` command to your terminal.
Choose **Set up Lazybox**; when it says the Runner is running, choose **Open
Lazybox**. If another `lazybox` comes first on your PATH, the window says
what it is and how to fix it; for an older Lazybox installed by Homebrew, it
offers to remove it (`brew uninstall --formula lazybox`, shown before it runs). More in
[Install → First run](install.md#first-run). `make install` has already
done this, so the app opens straight to the welcome.

If setup finishes but the Runner is still unreachable, choose **Start the
Runner**. Use **Run diagnostics** if it keeps failing.

### Set up Lazybox

![The setup overview and Next button](images/welcome.webp)

Choose **Next** to move through setup and **Back** to revisit a choice.
You can leave connections for later. Checks run while you move between
screens, and you can jump directly to any step in the list.

1. **GitHub.** Choose **Create a token on GitHub**, paste the token and choose
   **Connect with token**. The output of `gh auth token` works too. Lazybox then
   says how many repositories it found; nothing is cloned until you use one. No
   GitHub? Choose **Add folders from this computer**, or choose **Next**.
2. **Agents.** Claude Code and Codex each have a card: ready, or what it needs.
   **Connect Claude** opens the Claude settings and **Connect Codex** opens
   Subscriptions; leave Settings to come back to this screen. For a missing
   tool, run the command shown on the Runner computer, then choose
   **Check again**. One agent is enough. If Lazybox is waiting for the
   Runner, the check starts when it connects. See
   [Subscriptions and limits](guides/subscriptions.md).
3. **Your style.** Preview how much detail you see. Open **Agent preferences**
   to change personality or delegation, or continue with the defaults.
4. **Review.** Check your GitHub and agent connections. If a subscription
   is at its limit or has a billing problem, choose **Review agents** to see
   your options and check again. Choose **Finish**
   to close setup, even if you plan to connect an account later. Or choose
   **Take the guided tour** to explore a simulation and return to Review.

### Explore Lazybox

Replay the simulated cart fix anytime from **Help → Guided tour**. Close the example
window and reopen it to see the change and test results. This uses no
credits and changes no files.

### Get your first reply

1. After setup, choose **New task** to write your own message. Once Lazybox
   confirms you have no workspaces, **Try a read-only example** appears in
   Agent chat if setup found a usable account, including an existing CLI
   sign-in. If the sign-in is unverified, you may need to reconnect.
2. **Review the first message.** The example asks for coding ideas without a
   repository and leaves your usual mode and repository choices unchanged.
   An unfinished draft takes priority.
3. **Choose Start** or press Return in the message box. The conversation opens
   and the reply appears there. Escape before sending cancels the sheet.
   Reopen **New task** to resume edits in this window.

You can reopen the welcome any time from **Help (?) → Welcome and getting
started**. After an update, a quiet card in the corner lists **What's new**.

## The fastest start: New task (`⌘N`)

![New task: the first message, a repository, the branch it suggests, the agent and its mode, in one sheet](images/new-task.webp)

`⌘N` (File → New Task…, **New task** in the header, or where the window is
empty) opens one
sheet: type what the agent should do, pick the repositories (recent ones
first; type to search), check the branch it suggests from your message (Edit
to change it or the workspace's name), the agent and how it works (Ask for
approval, Plan first, Read only, YOLO). **Enter** creates the workspace on its
branch and the conversation, and sends your message; **⌘Enter** does it in
the background so you can start the next one. The sheet remembers your last
repositories, agent and mode; Escape keeps an unsent message for next time.
Choose **Start without a repository** at the top of the repository list to create an empty workspace. Paste a GitHub issue's
link into the message, or choose **From an issue…**, to
[start from an issue](guides/start-from-an-issue.md). The steps below do the
same one at a time.

### Start from another branch

Each repository in the sheet shows where its new branch starts: **from
main ▾**, origin's default branch. When your work lives on another branch
(say a new version developed on `feat/v2` while `main` is the released one),
click the chip or press **⌥B** (`Alt+B`): a searchable list of origin's
branches opens, its default first, then the ones you chose lately, the most
active, then all of them. Type to filter (or a branch name it does not show
yet), `↑`/`↓` and `↵` to choose, `Esc` to close. Lazybox fetches that branch
first, so the workspace starts from it as it is on origin now.

Each new workspace selects the repository's default branch again. Earlier
choices remain in *Recent* for when you want to select them. Offline, Lazybox
uses the last known commit of the selected branch and says so. **Add
repositories…** and **New workspace** have the same chips. From the command
line, use `lazybox new <name> --repo R --start-from feat/v2`.

## Your first workspace

A **workspace** is a named place to work: one or several repositories, each
checked out as its own git worktree, plus every conversation about that work.

![New workspace: search repositories, select a few, create](images/new-workspace.webp)

1. Press `]] w` (or **New workspace** in the sidebar).
2. To start empty, select **Start without a repository** at the top, enter a name, and choose **Create workspace**. Otherwise, **find your repositories**. The picker searches everything Lazybox knows:
   - **A folder of checkouts:** *Connections & folders → Choose folders…*.
     Lazybox scans it once and remembers what it found. No GitHub needed.
     The dialog stays open during a scan or while Git starts tracking a
     folder so you can see the result and correct any errors.
   - **GitHub:** *Connections & folders*, if you skipped it during setup (it is also in
     *Settings → Integrations*). The form links to GitHub with the right scope (`repo`) already set; the output
     of `gh auth token` works too. Nothing is cloned until you create a workspace.
3. **Select** one or more repositories. **Selected repositories** above the search field shows every choice, even while filtering. Click a selected name to remove it, or its branch control to change the starting branch. Accept or edit the workspace name, then choose
   **Create workspace**. Progress streams while the Runner clones (once) and
   creates the worktrees. Double-clicking a repository creates the workspace at
   once.

Deleting a workspace keeps its Git branches. If you recreate it with the
default starting point, Lazybox can resume the deleted workspace’s branch
and its commits once cleanup finishes. Choose **Retry branch** if you tried
too early. If another checkout still uses the branch, choose **Create on**
with the suggested alternative or edit the branch yourself. The workspace
name stays the same. A different branch won’t automatically include the old
branch’s commits.

Your original checkouts are never changed. Add more repositories later with
the workspace's **Add repositories…** action.

If a repository has a committed [`.lazybox/workspace.yaml`](reference/configuration.md#lazyboxworkspaceyaml-setup-and-actions),
Lazybox asks you to **review its scripts** before running its setup — see
[Run your app](guides/run-your-app.md).

## Your first agent

![A workspace: Workspaces above the Agents list on the left, a conversation with the agent's work folded into one line each, its plan, a turn marker, and the plan it published as an artifact](images/hero.webp)

1. Press `⌘⇧N` or `]] c` (or the **+** beside the workspace name).
2. Choose the **agent** (Claude or Codex), the **account**, and the
   **permissions**:
   - **Ask for approval** — the agent asks before running commands or editing.
     The best place to start.
   - **Read only** — it can look, not change.
   - **YOLO** — full access, no prompts. Use it in workspaces you can throw away.

   *Model & context* holds the rest: a specific model, a *Plan* workflow,
   extra instructions, and a **Gateway** (such as **Metered · track workspace
   cost**) when the Runner has one besides the direct connection.
3. **Start**, then type what you want and press `Enter` (`Shift+Enter` for a
   new line). Drop files or paste a screenshot to attach them.

While it works, the bottom of the conversation shows one live line: the step
in words, the command it runs, and **Interrupt**. When it needs you — a question
or an approval — the conversation says so, the inbox counts it, and you get a
notification if Lazybox is in the background.

Close the window whenever you like: **the agent keeps running**, on the Runner.
Reopen Lazybox and it is exactly where it was.

Next: [work in the chat](guides/chat.md) and [review what it did](guides/review-agent-work.md).

## The keys that matter

| Key | What it does |
| --- | --- |
| `⌘K` | **Command palette.** Every action, conversation, workspace, file, setting and panel, by name. Start here when you don't know a key. |
| `⌘J` | **Next conversation that needs you**, across all workspaces (`⇧⌘J` goes back). |
| `⌘1` … `⌘9` | Jump to the Nth workspace in the sidebar. |
| `]]` | **The leader.** From the message box, leaves typing and opens a menu of every next key: `]] c` new conversation, `]] d` changes, `]] f` go to file, `]] i` inbox, `]] s` snippets… |
| `?` | **All shortcuts**, with your current keys, filterable (`⌘/` works while typing). |

![The command palette: actions with their keys, panels and conversations](images/command-palette.webp)

Prefer a tmux-style `Ctrl+b` prefix or plain arrows? Settings → Shortcuts has
both presets, and every key can be changed. The full list is in
[Keyboard shortcuts](reference/keyboard-shortcuts.md).

## Use the CLI from your terminal

Everything you do in the window is scriptable with the `lazybox` command. The
installed app (and `make install`) already put it on your `PATH`; open a
new terminal:

```sh
lazybox doctor                           # is everything set up, and the fix if not
lazybox ls                               # workspaces, conversations, live state
lazybox inbox                            # what needs you
```

If you also have an older Lazybox installed, mind which `lazybox` comes first
on your `PATH` (`brew uninstall --formula lazybox` removes one Homebrew installed).
Agents always get this one. See [the CLI reference](reference/cli.md).

## Next steps

- [Concepts](concepts.md) — the model in one page.
- [Review an agent's work](guides/review-agent-work.md) — Changes, comments,
  checkpoints, pull requests.
- [Run your app](guides/run-your-app.md) — a dev server per workspace, previewed
  beside the chat.
