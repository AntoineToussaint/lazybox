# FAQ

### Is Lazybox a terminal?

**No.** Lazybox does not try to be a terminal emulator, and terminal splits or
agents running in terminal panes are out of scope. Lazybox owns the
*conversation* — so it can show approvals as cards, fold tool calls, review
diffs, checkpoint turns and record evidence — which a terminal pane cannot.

Keep using your terminal (Ghostty, iTerm, …) for your own commands, and send
their output to Lazybox when it matters:

```sh
go test ./... 2>&1 | lazybox log --title "go test ./..."
```

That works with no flag in a Lazybox workspace terminal — a deliberately
minimal shell on the Runner, there as an escape hatch — and from your own
terminal when the current directory is in a workspace (its folder or one of
its worktrees). Anywhere else, name the workspace with `--collection`; see
[Run your app](guides/run-your-app.md#send-your-terminals-output-to-lazybox).

### Which agents does it support?

Claude (through the Claude Agent SDK) and Codex (through `codex app-server`).
You can mix them, even in one workspace.

### What happens to my agents when I close the window or restart?

Nothing. Agents, the commands they started, your actions and your terminals run
on the Runner, each in its own host process. Close the window, reload, restart
the Runner or install a new build: they keep running and Lazybox picks them up
again. Only **End session**, **Stop**, or deleting the conversation stops one.

### Does it touch my checkouts?

No. Every workspace works in its own git worktrees. Checkpoints use private refs
and never move your branch, index or stash. Lazybox commits and pushes only
when you click (or ask) it to, never force-pushes, and never merges a pull
request that GitHub does not report green.

### Can an agent approve its own requests or run my repository's scripts?

No. An agent runs with a credential scoped to its own console and its
workspace's artifacts; approving, answering, changing settings, approving
workspace scripts and the PR loop are yours alone. (An agent does run as your
OS user, so this is a guard against mistakes, not a sandbox.)

### Where is my data?

On your Mac, in `~/Library/Application Support/Lazybox`: conversations and
subscriptions in `state`, each workspace's git worktrees in `workspaces`. The
Runner's log is in `~/Library/Logs/Lazybox`, and your actions and hooks in
`~/.config/lazybox`. On a Linux Runner it is
`~/.local/share/lazybox`. `~/.config/lazybox/storage.json` can put it, or
only the worktrees, elsewhere; `lazybox doctor` shows where it is. See
[Install](install.md#first-run).

### Does it work on Linux or Windows?

Not as a desktop app: that is for Apple Silicon Macs. The Runner does run on
Linux ([Runner on a Linux machine](install.md#runner-on-a-linux-machine)), and
the app on your Mac can [connect to it](guides/remote-computers.md). Your phone
can [pair](guides/phone.md) over Tailscale.

### Is there a light theme?

Yes: Settings → Appearance offers System, Light or Dark, twelve built-in themes,
and your own theme files. See [Appearance](guides/appearance.md).

### How do I find a key?

`⌘K` and type what you want; `?` lists every shortcut with your keys. All
defaults: [Keyboard shortcuts](reference/keyboard-shortcuts.md).

### Where is the documentation in the app?

**Help → Documentation** opens these pages inside Lazybox, offline, with
search; they are bundled with the app, so they match the version you have.
