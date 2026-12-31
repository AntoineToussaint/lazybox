# Subscriptions and limits

Lazybox runs Claude and Codex on your own accounts. Use one, or several (a
personal and a work account, say), and choose which one each conversation
runs on. When one hits its limit, you can continue the same conversation on
another.

![Settings → Subscriptions: accounts with their usage windows and reset times](../images/subscriptions.webp)

## Claude: an API key, or your own Claude Code sign-in

Anthropic asks apps built on its Agent SDK, which Lazybox is, to use an
**Anthropic API key**, and does not allow them to offer a claude.ai sign-in
without its approval. So for Claude:

- **Use an Anthropic API key** (recommended). Settings → Agents & workspaces
  → **Claude** → paste a key from the [Claude Console](https://platform.claude.com/)
  and **Save key**. New Claude conversations run on it, billed to your Console
  account. Lazybox keeps it on this computer, in the Runner's private folder,
  and only ever shows its last four characters. **Forget key** removes it.
- **Amazon Bedrock, Google Cloud Vertex AI or Microsoft Foundry.** Set the
  provider's variables (for example `CLAUDE_CODE_USE_BEDROCK=1` and your AWS
  credentials) in the Runner's environment; the Claude section says which one
  is in effect.
- **Your own Claude Code sign-in.** Without a key, Claude agents run on what
  you signed in to Claude Code with yourself (`claude`, then `/login`). Lazybox
  never shows a sign-in for it. Anthropic has not confirmed that apps built on
  its Agent SDK may use it, and the Claude section says so.

**Claude sign-in in Lazybox** (same section) is off on a new install. While it
is off, Settings → Subscriptions offers no Claude sign-in, and Claude
subscriptions saved there do not start (their card says *Not used*). Turning it
on brings both back, at your own risk with your own accounts;
[what Anthropic's terms say](https://code.claude.com/docs/en/legal-and-compliance).

If you already had Claude subscriptions saved in Lazybox, it stays **on** for
you, so they keep working, and Lazybox says so once. An account you imported
from a token earlier is marked *Imported token; not recommended*: it still
works, and **Remove** forgets it and deletes the token. Lazybox no longer
imports new ones.

Lazybox runs Anthropic's Claude Code program, unmodified. If it is not on this
computer, **Install Claude Code** in the Claude section types Anthropic's
installer (`curl -fsSL https://claude.ai/install.sh | bash`) into a shell panel
of your workspace, where you watch it run.

## Your accounts

- **Local CLI sign-in**: the account your `claude` or `codex` command already
  uses. It works with no setup.
- To change the name shown in Lazybox, select **Rename** on the account card in **Settings → Subscriptions**. Existing conversations continue on the same account.
- **Named subscriptions**: Settings → Subscriptions → **Add subscription**
  (also at the bottom of a conversation's **All subscriptions**, **Switch
  subscription** and **Continue in another agent** dialogs):
  choose Codex (or Claude, when Claude sign-in in Lazybox is on), name it
  ("Work Codex"), and choose **Continue in your browser**. Finish on the provider’s
  page and Lazybox continues automatically. When adding another account
  with the same provider or choosing **Sign in again**, choose where to sign
  in first. **Open Chrome Incognito** on Mac keeps your regular browser
  session separate. Existing Incognito windows share their sign-in. You can
  also use **Copy link** in a private window or **Open sign-in page** in
  your usual browser. On renewal, Lazybox checks the saved email against
  the provider’s reply when it knows the address. Each account is stored
  separately from your CLI login and from each other, and is kept for next
  time. Browser sign-in needs the browser on the same computer as the Runner.
- **What every subscription shares**: a subscription only decides which
  account pays. Your memory of each project, your skills, sub-agents, slash
  commands, personal instructions (`CLAUDE.md`, Codex's `AGENTS.md`), your
  Claude settings (hooks, permissions, model; never sign-in or key
  settings) and your MCP servers are the same on every named subscription,
  starting from your own `~/.claude` and `~/.codex`, so a conversation that
  moves to another one at a limit still knows what you taught it. Change
  settings in your own Claude Code; plugins and Codex's `config.toml` are not
  shared. The
  first time, Lazybox merges what each subscription had learned and keeps any
  older copy under `shared/backups`. Only claude.ai connectors stay with
  their account ([MCP servers](mcp-servers.md#your-claudeai-connectors-per-subscription)).

### Signing in to Codex with a code

For Codex, **Use a code instead (for another device)** shows a one-time code
to enter at ChatGPT on any device, such as your phone. Some ChatGPT accounts
do not allow codes: Lazybox then says that device-code sign-in is off for the
account (in a Business or Enterprise workspace, an admin turns it on) and
offers **Sign in with the browser instead**, which always works. When
ChatGPT's own page says so first ("Enable device code sign-in for Codex…"),
choose **Sign in with the browser instead** under the code in Lazybox.

Codex listens on your Mac for the browser to say you are signed in, so only
one Codex browser sign-in can wait at a time: starting one ends a `codex
login` still waiting in a terminal. If Codex cannot listen because other
sign-ins hold its ports, Lazybox says another Codex sign-in is in progress:
finish or close it and try again, or use a code instead.

Each card shows the plan, the usage windows the provider reports (for example
the five-hour and weekly windows) and when they reset. **Refresh** asks the
provider again without starting any work. A limited account reads *Back at
6:00 PM*.

## When a conversation hits a limit

The conversation stops on its account and one card offers the choices:

- **Switch to** an available account of the same provider: it
  stays the same conversation, and the interrupted request picks up where it
  stopped.
- **Continue in a new … conversation** appears when no account of the
  current provider is ready and another agent (Codex, Claude, an ACP agent)
  can start. It opens in the same workspace and sends that agent the
  conversation so far. The previous conversation and its queued messages stay
  where they are.
- **Continue in another agent…** lets you pick any other subscription of any
  agent for that new conversation.
- **Wait for reset**: it resumes by itself at the reset time while the window
  is open.

Messages you send while a conversation waits are kept and delivered once it can
continue. You can also switch at any time from the session menu (⋯) →
**Switch subscription…**, or move the work to another agent with ⋯ →
**Continue in another agent…**: it works at any time, also when the
conversation has ended because its subscription is dead, and the new agent
gets the requests, progress, queued messages, your draft, and where the work
ran (folder and branches), with an instruction to check the files first.
Both conversations link to each other on every device. The previous one keeps
its limit card with **Open continued conversation**: if the new conversation
did not work out, you can still switch subscription, wait for the reset, or
continue in another agent again from there. To have this happen by
itself when every account of an agent is used up, see the
[account policy's `continueIn`](extensions.md#account-policies).

Double-click a subscription that can take work in either dialog, or on the limit card, to use it
at once.

Switching restarts the agent on the other subscription, and sub-agents it is
still running stop with it. When some are running, Lazybox asks first: **Switch
when they finish** waits (while the conversation is open) and switches once the
last one ends; **Switch now and stop them** switches at once. Either way the
agent on the new subscription is told which sub-agents were stopped, what they
were doing and where they worked, so it can restart one deliberately. A Claude
conversation keeps its full history across the switch; others continue from a
summary of it.

In **Switch subscription…**, the refresh icon beside the close button asks the
provider for the usage of every subscription you signed in to in Lazybox, so a
row that reads *Reset elapsed · usage unconfirmed* turns into what the provider
reports now. A limited row also has **Mark available**: Lazybox stops treating
it as limited and offers it again until the provider reports a limit. It acts at
once on a row whose reset has passed; before the reset it asks you first. A
sign-in or billing problem has no **Mark available**: signing in again fixes it.

### Switching by itself: the Subscription Management extension

Lazybox does not move a conversation to another account by itself. If you want
it to, open **Settings → Extensions**. Find **Subscription Management** and choose
**Install**. Read its permissions and choose **Allow and turn on**. From then
on, a conversation that reaches a limit moves to another signed-in account of
the same provider with one quiet line in the chat (*Switched to Work Codex ·
Personal resets at 6:00 PM*), and the limit card, the session menu and new
conversations offer **Switch automatically**. Turning the extension off stops
it at the next limit, for running conversations too.

Lazybox rechecks capacity before stopping the current agent. If every
replacement has reached its limit during preparation, the conversation
stays on the current account and shows the limit. You can choose another
subscription or wait for the reset. If capacity disappears while the old
agent is already shutting down and no replacement starts, **Resume** opens
the same provider conversation in a new process. Check the results of
interrupted sub-agents before asking it to continue.

The extension asks for Codex and Claude. For Claude, its sheet says plainly
that Anthropic's terms may not allow moving between Claude subscriptions to
keep working past a usage limit; remove `switch:claude` from its
`extension.yaml` to keep it to Codex. How it works:
[Extensions → account policies](extensions.md#account-policies).

If automatic switching was on for you before it moved, it stays on: Lazybox
added and allowed Subscription Management for you, with your settings, and says
so once, with a button to Settings → Extensions.

## Control it

| To… | Do this |
| --- | --- |
| Run Claude on an API key | Settings → Agents & workspaces → Claude → **Use an Anthropic API key**. |
| Switch a conversation now | The limit card's **Switch to …**, or ⋯ → **Switch subscription…**. |
| Switch automatically at a limit | Add and allow **Subscription Management** in Settings → Extensions. |
| Keep one conversation on its account (with rotation on) | Untick **Switch subscriptions automatically** when you start it (CLI: `--no-rotate`). |
| Never switch onto an account (with rotation on) | Turn off **Automatic switching** on its card in Settings → Subscriptions. |
| Track cost per workspace | Choose **Metered · track workspace cost** as the Gateway under *Model & context* when starting a conversation (it shows when the Runner has the metered gateway); the Usage & cost panel and the chat's usage line then count it. Settings → Pricing holds the rates. |

More in [Troubleshooting → limits](../troubleshooting.md#an-account-hit-its-limit).
