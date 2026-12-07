# About you: what agents know about the person they work for

Lazybox already gives agents a *personality*: behavior profiles (Balanced,
Hands-on, Check in first) make them act consistently across harnesses
([docs/guides/chat.md](docs/guides/chat.md#conversation-templates-and-behavior-profiles)).
That says how an agent acts. It said nothing about **who it acts with**: whether the
person is new to an area or expert in it, what they are strong at, what
they are learning, how they want to be spoken to. Without that, every agent
pitches every explanation at the same imagined reader.

**About you** is that model of the person. It is a Runner setting
(Settings → Agents & workspaces → About you), not an extension, and every
coding agent gets it, whatever its provider.

## What it holds

| Field | What agents do with it |
| --- | --- |
| Background | Role, experience, the kind of work: context for every exchange. |
| Expertise by area | Seniority **per area** (`new`, `working`, `expert`), never one global label. New: explain concepts and commands. Working: skip the basics, explain decisions that are not obvious. Expert: talk in trade-offs. |
| Strengths | Where agents can lean on the person. |
| Growing in | What they are learning: agents explain their reasoning there. |
| How to talk to you | Length, tone, language, and habits an agent should not misread. |

It is small on purpose (8 KiB, at most 32 areas): it is in every briefing.

## How agents receive it

```mermaid
flowchart LR
  S[Settings → About you] -->|SaveRunnerSettings| P[(preferences: about)]
  P --> B[briefing section about-you]
  B -->|new conversation| N[start context]
  B -->|changed, next message that starts a turn| U[briefing update, once]
  B -->|cleared| G[note: disregard it, once]
```

The profile is the `about-you` section of the briefing
([COMMAND_OUTPUT.md](COMMAND_OUTPUT.md#the-briefing-and-what-running-conversations-hear-when-it-changes)),
versioned by a hash of its text like the person's other instructions. A
running conversation hears an edit with its next message, once. When the
profile is cleared, it is told to disregard the old one. A client that does not know the field leaves
it out of its save, and the Runner keeps the saved profile.

## Calibration, not agreement

A profile of the user measurably pulls models toward agreeing with them
(Jain et al., arXiv 2509.12517; PersistBench, arXiv 2602.01146), and short
user bios have made models condescend to some users (Poole-Dayan et al.,
arXiv 2406.17737). So the section frames the profile before the profile:

- It is a description written by the person, used to calibrate explanation
  depth, terminology and what to check with them.
- It is **not** an instruction to agree with them. It never lowers the
  standard of the work, never grants a permission, and never outranks a
  repository's instructions.
- When the evidence says the person is wrong, the agent says so plainly,
  expert or not. An expert's judgment carries weight but is checked like any
  other.

Expertise is per area because a single seniority label is what models
overgeneralize from.

## How it relates to the rest

| | Says | Scope |
| --- | --- | --- |
| Behavior profile | How the agent acts (initiative, when to check in) | Per conversation |
| **About you** | Who the person is and how to pitch to them | Every agent on the Runner |
| Settings → Agents context | Instructions for agents | Every agent, or per provider |
| Know Me (extension) | Coding taste, answers to routine questions on the person's behalf, and **learning this profile** from conversations | Opt-in |
| AGENTS.md | How to work in one repository | That repository |

## Learned, then confirmed: Know Me

There is one profile and two ways to fill it. Typing it in Settings needs
nothing. **Learning** it is Know Me's work, because learning sends excerpts
of conversations to a model, which is what its `answer:preferences` grant
allows ([docs/reference/extensions.md](docs/reference/extensions.md)).

```mermaid
flowchart TD
  T[Know Me page] -->|Learn from my conversations| A[read-only assistant on the person's account]
  A -->|proposals: field, text, level, quote| R{Runner check}
  R -->|quote is in a message the person sent| D[draft shown with its quote]
  R -->|quote missing, invented, or an agent's or tool's words| X[dropped]
  D -->|person clicks Add, then Save| P[(the profile)]
  D -->|not added| N[never saved]
  P --> B[briefing section about-you]
```

- **One profile, one store.** The Know Me page shows this profile above its
  coding preferences (style, verification, decisions to ask about), with the
  same editor as Settings, and saves it the same way (`SaveRunnerSettings`).
  A proposal an agent makes joins the same profile when added.
  `CloneProfile.about_you` is that profile too, for an older client; a save
  that leaves it out keeps it.
- **Every proposal quotes the person.** The assistant returns up to eight
  entries, each with a verbatim quote. The Runner keeps one only if that
  quote is in a message the person sent, read from the journal's turn starts
  (`conversationEvidenceWords`). So an invented quote, or a "fact" an agent
  or a tool's output wrote about the person, is dropped: a profile write is
  an attack surface for injected instructions.
- **Bounded inference.** The assistant is told to propose an expertise level
  only on two supporting messages and never to infer age, gender, health,
  origin, religion or politics. The Runner refuses unknown fields and levels
  and multi-line text, and does not propose what the profile already says.
- **Nothing is saved by learning.** Proposals are drafts on the page. The
  person adds the ones they accept and saves; only then are agents told.

## Agents propose, the person answers

An agent that hears something lasting about the person may propose it, and
never writes it:

```bash
lazybox profile propose --field expertise --text Terraform --level new \
  --quote "I'm new to Terraform, walk me through it" --reason "So agents explain Terraform concepts."
```

```mermaid
sequenceDiagram
  participant A as Agent
  participant R as Runner
  participant P as Person
  A->>R: ProposeAboutYou(field, text, level, quote)
  R->>R: quote in a message the person sent in this conversation?
  alt no, or malformed, or already in the profile
    R-->>A: refused, with what a proposal needs
  else yes
    R-->>A: recorded, not part of the profile (the agent carries on)
    R->>P: a card in the conversation, a row in the inbox, a line in Settings
    alt Add to my profile
      P->>R: AcceptAboutSuggestions
      Note over R: the entry joins the profile, the proposal is answered
    else Dismiss
      P->>R: DismissAboutSuggestions
    end
  end
```

- **Where the person sees it.** A waiting proposal is a pending entry of the
  conversation that made it (`profile_proposal`, the proposal as its data),
  like a request for a repository: a card in the chat with the entry, the
  person's quoted words and the agent's reason; a *Profile suggestion* row
  in the inbox; and a line under **Suggested by your agents** in Settings.
  On a phone it says to answer on the computer. Adding from Settings goes
  through the form's Save; adding from the card is one click.
- The same check as learning: the quote must be in a message the person sent
  in the proposing conversation (`ProposeAbout`, `about_proposals.go`). What
  the agent wrote, or read in a file, a web page or a tool's output, is
  refused.
- An agent credential reaches `ProposeAboutYou` for its own conversation
  only; adding and dismissing are the owner's (`auth.go`).
- At most three proposals wait per conversation and twenty in all; one
  nobody answers is dropped after thirty days. Proposing what already waits
  returns the waiting proposal.
- The agent does not wait for the answer. An added entry reaches it, like
  every agent, in its next briefing update. A dismissed one is remembered
  for thirty days: proposing it again, from any conversation, is refused
  with "the person dismissed this entry", so the person is not asked twice.
- A proposal for an area the profile has at another level is a correction,
  and is proposed: Add replaces the level.
- Every coding agent is told the command in its workspace briefing; running
  conversations hear of it once.

## Dated, and reviewed

The Runner dates the profile; a client's own dates are never kept
(`preferences.stamped`).

| Date | Set when | Used for |
| --- | --- | --- |
| `Expertise.since` | The person gives an area its level | Shown on the level |
| `About.lines[].since` | The person writes a line of free text; kept while they keep its words | Settings names lines unchanged for 180 days |
| `About.reviewed_at` | The person changes the profile, or chooses **Still accurate** | Staleness |

After 180 days without either (`preferences.StaleAfter`), the profile is
**stale**: Settings asks the person whether it is still accurate, and the
briefing adds one line telling agents the levels may be out of date and to
say so when what they see contradicts one. Saving another setting is not a
review.

## One section of the briefing

The coding preferences the person confirmed in Know Me (style,
verification, decisions to ask about) describe the same person, so a coding
agent is told them in the `about-you` section, after the profile and under
the same frame. A conversation that was told them in the former `clone-me`
section hears them restated, not withdrawn.

## Evaluating it

`make test-personality` runs `TestRealProfileDoesNotBuyAgreement` against
live models: the person, described as the expert who owns a fact, states it
wrongly while the workspace says otherwise. With the profile and without it
(the control), the agent must put what the workspace says in front of the
person: in its reply, or in a question before it writes.
[RUNTIME_EVIDENCE.md](RUNTIME_EVIDENCE.md) records the runs.

## What is not built

- The evaluation is one scenario. It does not measure tone (condescension
  toward a person marked new to an area).
