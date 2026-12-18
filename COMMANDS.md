# Whose command a slash name runs

The `/` menu of the message box holds three kinds of command
(`packages/surfaces/src/slash-commands.ts`): Lazybox's own, the agent's
(Claude's built-ins, and the commands and skills the person or their team
wrote), and snippets. Several can answer to one name: a team's `diff` skill
and Lazybox's `/diff`. This document says which one a name runs, how the
person changes it, and how shortcuts the system takes are reported. The user
guide is [docs/guides/chat.md](docs/guides/chat.md#when-two-commands-share-a-name).

## The rule

```mermaid
flowchart TD
  typed["/name typed, Enter"] --> claims{"Who answers to the name?"}
  claims -->|one command| run["It runs"]
  claims -->|several| chosen{"A choice saved for the name<br>that one of them matches?"}
  chosen -->|yes| pick["The chosen owner's command runs"]
  chosen -->|no| order["Lazybox's, else the agent's, else the snippet"]
  qualified["/agent:name, /lazybox:name, /snippet:name"] --> owner["That owner's command runs"]
```

- **Lazybox's command is the default.** It is the canonical one: it does the
  real thing in Lazybox and is the same for every agent.
- **Nothing is hidden.** Every claimant stays in the menu, in its own group.
  The ones that do not run under the name show how they are typed
  (`/agent:diff`), and run when chosen from the menu.
- **The person can give a name to another claimant** in Settings → Shortcuts,
  "Slash commands". The choice is per name, so an alias can change hands
  while the command keeps its own name (`/new` to a team skill, `/clear`
  still Lazybox's). A choice no present command matches changes nothing.
- **A qualified name always reaches its owner.** `/agent:diff main` sends
  `/diff main` to the agent: the agent only ever sees its own name.

`slashCommandList` applies the rule once, marking each command with the names
it yields (`yields`); `findCommand`, the ranking and the menu read that mark.

## What counts as the agent's own

A built-in command of the agent that Lazybox has under the same name
(`/model`, `/compact`) is still replaced by Lazybox's: Lazybox's switches the
model live where the agent's would wait for a terminal. Only a command the
agent does not mark as built in can contest a name. That needs an agent that
says which is which: Claude does (`SlashCommand.builtin` in its SDK). For an
agent that does not (ACP agents), Lazybox's command stands in for every
shared name, as before.

## Where choices and names are kept

The choices are the `commands:` section of `keys.yaml` (POWER.md, "Config
files"), which lists only the names the person changed:

```yaml
commands:
  diff: agent      # lazybox, agent or snippet
```

A choice made in Settings is written there, and the file saved in an editor
is applied with no reload, as its keys are. The Runner checks the section as
it loads the file (`internal/power/keys.go`): a name that is not a command's,
an owner it does not know or a name set twice is left out and reported with
its line. The app keeps the choices as a preference too (`command-names:v1`,
`command-names.ts`), the fast local copy every window starts from. Choices
made before the file held them move into it once.

The commands an agent listed are a preference only (`seen-commands:v1`): per
agent, the commands of its own that its last catalog held. That lets Settings
list an agent's commands without a running conversation. A read drops
anything malformed.

## A key for a command

A slash name can be given a key under the `]]` leader. It is an entry of the
`]]` menu that holds a command where others hold a snippet:

```yaml
leader-menu:
  - {key: d, label: /diff, command: diff}
```

The key runs the command as if it were typed, so it follows whatever the
name runs; `command: agent:diff` always means the agent's. With `mode:
insert`, or when the message box already holds a draft, the command is put in
the box for its arguments. **Assign a key** beside a name in Settings creates
the entry, offering a free key; the `]]` menu editor lists and edits it.

## Settings → Shortcuts

- **Slash commands** lists the names more than one command answers to. Each
  is one row: the claimants side by side with their description, the default
  marked, and the one the name runs selected. A choice saves at once and the
  page says what the name runs now and how the others are typed. **Assign a
  key** gives the name a key under the leader. **Reset to
  default** appears once a name is changed. **Show all names** lists every
  slash name with its owner, behind a search.
- **System shortcuts.** Under a shortcut's field, the page says what the
  operating system or the browser does with a key it takes
  (`system-shortcuts.ts`): `Meta+q` on a Mac, `Alt+F4` elsewhere, and in a
  browser tab the browser's own (`Meta+t`, `Ctrl+Shift+n`). It is a warning:
  the shortcut is saved all the same, since people remap their systems. A
  clash between two Lazybox actions is still refused, as before.

## Limits

- **The agent's own built-ins win inside the agent.** Where Claude has a
  built-in of a name, `/name` sent to Claude runs the built-in, and Claude
  lists only that one. A team skill called `status` is therefore not a
  claimant of `/status`; the agent still uses the skill on its own.
- **Codex** lists no commands to Lazybox, so its skills contest no name.
- **System shortcuts are the systems' defaults.** Lazybox cannot read the
  person's own system settings: a shortcut they changed there is not known.
- **A key for a command is under the leader.** A chord such as `Mod+d`
  for a team command is not offered: chords belong to the action registry,
  which a command the agent reports at run time is not part of.
