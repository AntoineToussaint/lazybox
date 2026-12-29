# Ask an agent to start another conversation

An agent can ask you to start a second conversation: to review every module,
keep a TODO artifact up to date, or take a piece of work to its own
workspace. It writes the brief and uses the current permission setting. To have a
coordinator plan and run several agents toward one goal, use a
[planned mission](missions.md) instead ([design](../../MISSIONS.md)).

## Coordinate conversations already in progress

Type `/coordinate authority` in a chat, or open **Conductor** in Agents and
search for a repository. The dialog groups workspaces on the current Runner
by registered repository ID. A matching name alone never joins two repos.

1. Choose a repository. **Check file overlap and existing plans** compares
   committed and uncommitted paths, including old names of renamed files.
   The scan links planning documents for each workspace. A shared path is a
   reason to compare plans. It doesn't prove a merge conflict.
   **Pin revision** adds the exact document reference and a compatibility
   question to the outgoing message. Refresh or reopen the request to check
   whether the document has changed. Conductor flags missing, different
   or multiple revision citations and carries these checks into your draft.
   A citation alone cannot establish compatibility.
2. Select up to eight conversations and review the question. **Ask selected**
   sends that exact message as you. Each agent uses its existing permissions
   and subscription. Busy conversations may queue it. The default question
   requests a read-only answer, but cannot enforce a sandbox.
3. Open a conversation to inspect its evidence. From chat, **Draft shared
   plan** adds the responses to your composer for review before sending.
   Only send the draft if the destination may see the included information.
   Each report contributes up to 4,000 characters. A reply can still describe
   a blocker.
4. Reopen **Recent requests** to check answers or **Ask group again** to
   revisit membership. Review the recipients before sending again. New
   workspaces don't automatically receive previous questions.

The last twelve sets of request IDs are saved in local view preferences per
Runner. Replies are read from each conversation's recent history while
Conductor is open. If the matching turn is outside the last 256 KiB or the
Runner cannot confirm delivery, open the conversation before asking again.
Closing Conductor leaves the agents running.

## Ask an agent to start another conversation

Tell an agent in its chat, for example *"Start a new conversation in this
workspace to review every module"*. With **Full access**, a coding agent can start a peer in the
same workspace immediately, including with another provider or model.
The peer inherits Full access. The chat shows **Started** with an **Open**
link and the command returns the handoff details.

New workspaces, narrower permissions, planning mode and managed project
assignments still require your approval. In those cases a card appears in chat:

> **Claude wants to start a conversation: Review · All modules**
> the brief's first lines (or the artifact that holds it, with **Open**) ·
> **Workspace:** this one, shared with 2 running conversations · **Agent:**
> Claude · Opus 5.5

| Choice | Key | What it does |
| --- | --- | --- |
| **Start in this workspace** or **Start in a new workspace** | `1` `Y` | Starts it where the agent asked, which the button names, and opens it. |
| **Start in a new workspace** | `W` | When the agent asked for this workspace: starts it with its own branches, created from this workspace's, so it doesn't edit the same files as the agents already running here. |
| **Start in this workspace** | `H` | When the agent asked for a new workspace: starts it here instead, without creating one. |
| **Edit…** | `E` | Change the title, brief, agent, model or workspace first. `⌘↵` starts it; `Esc` goes back. |
| **Deny…** | `N` | Tells the agent why. It won't start the conversation another way. |

The arrow keys move between the choices.

The request also shows in the Inbox as **New conversation**, and on a paired
phone, which can **Start** or **Deny** it as asked (changes stay on the
computer). From a terminal, `lazybox approve <conversation>` starts it and
`lazybox deny <conversation>` declines it. Nothing approves a request for
you. A conversation can have at most three requests waiting at once, and a
request expires after a day.

The conversation it starts is a **peer**, not a sub-agent. It has its own
tab and its own row in the Agents list, runs at the asking conversation's
permission, and answers to you. Its first message is the brief, plus a line
saying which conversation asked for it and why. The asking conversation
shows one line, **Started “Review · All modules”**, with **Open**, or
**You declined starting “…”**.

The first successful peer reply wakes the requesting agent once, or queues
behind its current work. A failed or interrupted attempt leaves the return
open for a retry during the seven-day request retention period. The starter
gets a short excerpt and a link to the peer. Include the report ID and
version in the reply for longer reviews. A reply conveys no approval and
doesn't certify completion. Closing the starter stops delivery.

### Read a peer review in the original chat

The reviewer's reply opens inline when it includes a **Verdict** or a
**Findings** heading. Expand individual findings to see the evidence and
suggestions. **Copy reply** copies the readable excerpt. Expand the delivery
details for the exact text the agent received. If the excerpt was shortened,
choose **Open** for the full conversation.

For expandable findings, use a Findings heading and numbered bold titles
with supporting bullets. A two-column **Finding** and **My assessment**
table also works. Peer replies are evidence. Use the header's **Review**
action for findings you can accept, dismiss or send.

## For the agent: `lazybox conversation new`

Every agent is told about this command in its briefing:

```text
lazybox conversation new --title "Review · All modules" --brief "What to do, done when, boundaries"
                         [--brief - | --brief-artifact ID] [--workspace same|new [--start-from B]]
                         [--provider claude|codex|…] [--profile ID] [--model M] [--reason "why"]
                         [--timeout 90s] [--no-wait]
```

For an independent review chat in the same workspace, start the title with
`Review · ` followed by the topic. Lazybox groups it in **Reviews** under the
conversation that started it. You can also rename an existing peer this way.
The workspace count includes nested peers. Native reviews and linked PR
reviews count with their author. A folded workspace can feature a
peer that needs your input. A peer with its own native reviews stays at the
top level so its reviewers remain visible.
A model name alone does not identify a review. The peer keeps its normal
permissions. For a read-only reviewer with selectable findings, choose
**Review** in the conversation header. `lazybox ask reviewer` contacts an
existing reviewer.

For Codex, `--model astra-6.3` and `--model "Astra 6.3"` resolve to
`gpt-6.3-astra` when the catalog lists that model. An exact catalog ID takes
precedence over shorthand.

For example, if you ask the agent to start a separate TODO conversation in
this workspace, it can run:

```sh
lazybox conversation new --title TODO --brief "Maintain the Workspace TODO artifact." --no-wait
```

If a card appears, choose **Start in this workspace** to open the conversation. This is the
agent command for creating a conversation. `lazybox do conversation.new`
opens the owner's New conversation dialog.

With `--workspace new`, the new workspace's branches start from this one's;
`--start-from B` starts them from origin's branch `B` instead, fetched first
(the request lists the inherited repositories). To hand work to a specific repository,
use `--workspace new --repo OWNER/NAME`. That repository starts from its default
branch unless you also pass `--start-from B`. The person approves the repository
selection. If a branch lookup fails, change the repository or branch in the
request editor and retry with the original brief.

`--brief -` reads the brief from stdin (at most 8 KB). For a longer brief,
publish it as an artifact (`lazybox artifact put … --kind spec`) and pass
`--brief-artifact ID`. The new conversation's first message names that
artifact, so the brief stays versioned. A new workspace gets its own copy
of the artifact. When approval is required the command waits for your answer. It exits with one of
these codes:

| Exit code | Meaning |
| --- | --- |
| `0` | Started. It prints the new conversation's id. |
| `4` | You declined. It prints your reason. |
| `5` | No answer yet. The request stays open, and your answer reaches the conversation later. |

If the agent no longer waits, your answer reaches it as a note in its
conversation.

## Ask the original conversation for follow-up work

The starter can return to a peer it opened, even in another workspace. For
example, ask the implementation agent to start a Claude review in its own
workspace and report the findings. Use the start ID from the first command.

```sh
lazybox conversation peers
lazybox conversation ask START_ID "Ask Claude to review your PR here and report the findings."
```

The list shows each original title, conversation ID and workspace ID. The
Runner keeps a routing reference after the seven-day receipt expires. A
renamed workspace or a newer chat in it does not change the destination.
Ended, archived or deleted peers cannot receive follow-ups.

With **Full access**, the starter can follow up directly with its own peer
in the same workspace, including a peer doing a review. Switching a running
conversation to **Full access** also sends eligible pending follow-ups,
even if the provider has to restart the session. Approving a plan with
**Full access** sends eligible follow-ups once the conversation leaves
plan mode. Direct sends use the peer’s current settings.
Retrying the same pending message under Full access reuses its request ID.
A **Sent follow-up** receipt means the peer has the message or it is queued.
No further approval is needed for that delivery.

Plans, missions, other permission modes and peers in
another workspace still show **Send follow-up** or **Deny**. The peer keeps
its own agent and permissions. If it is busy, the message queues. The
successful reply to that message returns separately. Use `--no-wait` before
the start ID to return immediately, or `-` as the message to read stdin.
Keep using the original handoff notes for longer results. A reply never
grants permission to merge or release.

## How the two conversations coordinate

Give the new agent a specific goal, the files or decisions it owns, and what
counts as finished. In the same workspace both agents see the same files.
In a new workspace they work on separate branches. Include the commit or PR
when handing changes back. A copied brief does not sync later edits.

For work that depends on the other conversation, the starter gets instructions
in the command result or the later approval note. The new agent gets matching
instructions with the brief. Both can exchange questions, blockers,
and verified results as versioned notes in **Artifacts**.

- Each agent writes in its own workspace. The titles `From starter REQUEST_ID`
  and `From peer REQUEST_ID` use the same request ID, even when the two
  conversations have similar titles. Each updates its own note by artifact ID.
- The starter reads the peer’s note with
  `lazybox artifact get --collection WORKSPACE_ID --title "From peer REQUEST_ID"`.
  The peer receives the corresponding command for the starter. The lookup
  requires one exact active match and prints the ID and version on stderr.
  If several titles match, list the artifacts and confirm the ID before using it.
- **Depends on** names the required result and its owner. **Outcome** says
  whether the work is waiting, blocked or verified, gives the evidence and
  names the next action. Cite the other note’s ID@version when relying on it.
  Notes are visible to the person and readable by agents with artifact access.
- Notes do not start a turn. Agents check them before dependent work and at
  handoff. If the note changed, recheck affected work. Missing evidence leaves
  the dependency unverified while independent work continues. If the other conversation has stopped, prompt it to check the note
  when you want it to continue. A note cannot approve an action.

Direct `lazybox send` between agents is disabled. `lazybox ask` is for an
author and reviewer in a review. A planned mission uses its own board.
