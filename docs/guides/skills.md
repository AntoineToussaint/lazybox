# Skills from a shared folder

[Agent Skills](https://agentskills.io) are procedures an agent can follow: how
your team opens a pull request, addresses review comments, draws an
architecture diagram. Many teams keep theirs in one repository. Open
**Settings → Skills** to give agents the ones you want from it, on every
Claude and Codex subscription.

Your own skills (`~/.claude/skills`, `~/.codex/skills`) need nothing: every
subscription of both agents gets them already.

## Add a folder

1. Clone the repository of skills, or update your clone.
2. In **Settings → Skills**, enter its path under **Add a folder**, for
   example `~/dev/team-skills`, and choose **Add folder**.
3. Turn on the skills you want. Nothing is chosen for you.

Lazybox looks for skills in the folder's `skills` folder, or in the folder
itself: each skill is a folder holding a `SKILL.md`. It reads the folder and
never writes to it.

Conversations you start afterwards get the chosen skills. A running
conversation keeps the ones it started with.

## Keep them up to date

Agents read each skill from your clone, so pulling the repository updates the
skill for the next conversation. Lazybox does not pull it for you. A skill the
repository adds later appears in the list, turned off.

## When a skill has the name of one of yours

Your own skill wins: agents get yours, and the page says so beside the
folder's skill. Rename or remove yours to get the folder's.

## Choose skills that fit Lazybox

A skill written for a plain terminal may tell the agent to do something
Lazybox already does another way, such as watching a pull request's checks.
Lazybox does not edit skills. Leave such a skill off, or change it in its
repository.

## What does not get them

- A conversation on your own CLI sign-in, rather than a subscription added in
  Lazybox: install the skill there with the repository's own installer.
- [ACP agents](other-agents.md).

If the folder moves or cannot be read, the page says why and no agent gets
its skills until it can be read again; your choices are kept.
