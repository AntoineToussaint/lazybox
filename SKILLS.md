# Skill sources

A team keeps its [Agent Skills](https://agentskills.io) in a repository of its
own: review procedures, PR workflows, diagram helpers. A person who wants them
runs the repository's installer, which links skills into `~/.claude/skills`
and `~/.agents/skills`. Lazybox already carries what is there to every
subscription ([SUBSCRIPTIONS.md](SUBSCRIPTIONS.md), "What subscriptions
share"). A **skill source** is the other way to get them: the person names
the folder in Lazybox and chooses skills there, and nothing is installed into
their own configuration. The user guide is
[docs/guides/skills.md](docs/guides/skills.md).

## What it does

```mermaid
flowchart LR
  folder["Folder of skills<br>(a checkout, read only)"] --> choose["Settings → Skills<br>chosen skills"]
  choose --> start["An agent starts<br>accounts.Share"]
  own["The person's own skills"] --> start
  start --> store["SubscriptionState/shared/skills<br>one link per skill"]
  store --> claude["Every Claude subscription"]
  store --> codex["Every Codex subscription"]
```

- A source is a directory on the Runner's computer. Its skills are the
  directories holding a `SKILL.md` under its `skills` directory, or under the
  directory itself when it has none (`accounts.SkillsIn`). Names starting
  with a dot, and `synced` (Claude Code's copy of the account's skills), are
  never skills of a source.
- Nothing is chosen by default. The person chooses skills one by one, or all
  of a source at once; a skill the source adds later is not chosen.
- Before each agent starts on a subscription Lazybox keeps, `accounts.Share`
  links each chosen skill from the source into the shared store, and every
  Claude and Codex subscription links to the store. A link reads the source
  as it is, so updating the checkout updates the skill. Lazybox does not
  fetch or pull the source.
- The source is read, never written. The person's own configuration is not
  written either.
- A source is someone else's checkout, so reading it is bounded: at most
  2048 directory entries are looked at, a `SKILL.md` that is not a regular
  file (a link to a device or a pipe) is no skill, and only the first 64 KiB
  of each is read for its description. A source that cannot be read in full
  is a problem the page says, never a shorter list: its choices are kept.

## Whose name it is

Two skills of one name cannot both reach an agent. The order is:

1. the person's own skill, kept for either provider (`~/.claude/skills`,
   `~/.codex/skills`), whichever agent starts first;
2. a skill a subscription wrote itself;
3. a source's skill, the first source listed winning over a later one.

A source's skill gives the name back when the person adds their own later.
Settings → Skills marks a skill whose name the person's own configuration
already has.

## Runners that share subscriptions

Dev and Working can share one subscription state, and so one store, while
each keeps its own settings. Each Runner records the links it wants under its
own state directory, and a link stays while any of them wants it: a Runner
that chose nothing removes nothing. So a skill chosen in one of them reaches
the agents of the other, as a skill a subscription wrote does. The links of a
Runner whose state directory is gone are removed at the next agent start of
any Runner. A skill the person adds under a source's name takes it back at
the next start of any Runner, not only the one that chose the source's.

## Removal

The store records the links Share made (`shared/skill-sources.json`). A skill
no longer chosen, no longer offered, or of a source the person removed loses
its link at the next agent start, and each subscription's link to it goes
with it. A link that could not be removed stays recorded and is removed
at the next start. A link is recorded before it is made, and none is made
when the record cannot be saved, so a link is never there without the record
that lets a later start withdraw it. A link the person made themselves to a
source's skill is theirs: it is never recorded, so never removed. Only recorded links are removed: a skill the person or a
subscription wrote is never touched. A source that cannot be read (the
checkout moved, a disk not mounted) links nothing and keeps its choices; its
skills are linked again once it can be read.

## Settings and wire

`RunnerSettings.skill_sources` holds the sources, each with its path and
chosen skills, and reports what each offers now (`available`) or why it
cannot be read (`problem`). A save without the field keeps the saved sources,
so an older client never clears them. A save may give a path from the home
directory (`~/…`); the Runner stores it in full. A source added by a save is
refused unless it is a directory with skills, and a chosen name the source
does not offer is not kept. Saving is owner only, like every Runner setting:
a skill is instructions every agent may follow.

## Limits

- **Conversations started afterwards.** Share runs when an agent starts. A
  running agent keeps the skills it started with, apart from changes inside
  a skill's files, which it reads through the link.
- **The person's own sign-in.** A profile that uses the person's own
  `~/.claude` or `~/.codex` is not shared at all, so it gets no skill from a
  source: Lazybox never writes there. Install the skill with the source's
  own installer for that sign-in.
- **ACP agents** read no skills from Lazybox.
- **No update.** Lazybox does not pull a source. The person updates the
  checkout as they do now.
- **A source's skill can disagree with Lazybox.** A skill that tells the
  agent to watch a pull request with `gh pr checks --watch` competes with
  the Runner's own instruction to use `lazybox items wait`. Lazybox does not
  rewrite skills; choose the ones that fit, or fix the skill in its source.

## Not verified

- A live Claude and a live Codex session listing a source's skill. The tests
  cover the links in each subscription's directory and the settings; they do
  not start a provider.
