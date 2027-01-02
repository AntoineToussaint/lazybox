# Lazybox changelog

What changed for people using Lazybox, newest first. This file is the one
source for the release notes: the GitHub release of a version shows its
section (and the dated sections below it, up to the previous version), and
the app's **What's new** shows every section a person has not seen yet
(`packages/surfaces/src/release-notes.ts` is generated from it by
`node scripts/release/changelog.mjs --write`; `make release` refuses
a changelog and app notes that disagree).

Each section is `## [id] - date · title`, where id is a released version
(`0.1.0`) or, for notes shipped to Dev and Working between releases, the date
and a counter (`2026-11-16.3`). An id never changes once shipped. Each item is
one line `- **What** body`, saying what a person can now do; a long item may
continue on lines indented by two spaces. A big section groups its items under
`### Group` lines (every item then belongs to one); the release notes and
What's new show the groups as headings.

Dated sections keep landing at the top after a version's section is written.
The next version's release collects them: its notes run from its own section
down to the previous version. To release a version whose section is already
written, fold the dated sections above it into it first: `make release`
refuses a version with dated sections above its own, which its notes would
leave out.

## [2027-01-01.3] - 2027-01-01 · Follow up on workspace issues

- **Find failures faster.** Workspace reviews show progress and list failures and interrupted conversations first. The trace keeps earlier review signals visible even after a burst of internal events.
- **Keep navigating** with the arrow keys after deleting a workspace’s last conversation.
- **Read long script names** in the Run menu at larger text sizes. Dev and Working updates now explain how to register a missing home checkout.

## [2027-01-01.2] - 2027-01-01 · Keyboard cleanup and Developer Mode

- **Delete conversations from the keyboard.** Press Backspace, then Enter to confirm or Esc to cancel. Focus moves to a neighboring conversation in the same workspace so you can repeat the shortcut. Undo stays available for one minute.
- **Review conversations before archiving.** In Developer Mode, choose a workspace to see failures, interruptions, approval requests and questions. Inspect a conversation’s trace without publishing a report.
- **Find the right script faster.** Long Run menus group updates and previews, keep running and failed actions visible, and tuck less common scripts under Other scripts.

## [2027-01-01.1] - 2027-01-01 · Test Lazybox with an agent

- **Reproduce feedback** in a disposable copy of the web UI with simulated accounts. In Developer Mode, use Help → Send feedback → Draft UI test in a Lazybox checkout. Review the draft before sending and watch the agent in Agent browser.
- **Share one live screenshot** or approve one navigation request from your selected conversation. Turn this on separately in Developer Mode. You can preview the image and decline every request.

## [2026-12-31.3] - 2026-12-31 · Pick up interrupted work

- **Review with capacity** Review skips full usage windows and prefers confirmed capacity within an agent. New workspaces and conversations also check the selected model’s quota.
- **Recover a chat** Choose a working account and review saved messages as an unsent draft, or send context to a new chat.
- **Check the recipient** The limit card names the account before a handoff and rechecks it when you click. The picker keeps your choice in view as you scroll.
- **Use the keyboard** Tab to Add an agent from the open agent picker. Escape returns to the form.
- **Keep attachments** Returning a detached chat waits for the latest draft file edits to finish saving.
- **Read PR activity** The live bar distinguishes viewing a PR from checking its status after a merge request.

## [2026-12-31.2] - 2026-12-31 · Workspace deletion confirmations

- **Check all** The shortcut appears again when deleting a workspace with artifacts and one required confirmation. It leaves the optional artifact deletion choice unchanged.

## [2026-12-31.1] - 2026-12-31 · Pull request activity in chat

- **See which PR is active** The live bar distinguishes watching for GitHub changes from merging a PR. It shows what the watcher is waiting for and which action you can stop.

## [2026-12-30.6] - 2026-12-30 · Recover a saved chat

- **Agent startup** Retry the connection or open saved workspace messages as a draft in a fresh chat. You can review the text before sending anything.

## [2026-12-30.5] - 2026-12-30 · A new first run

- **Set up at your own pace** Choose Next to move between setup screens and Finish to close setup. Try the optional guided tour from Review or Help → Guided tour. It uses a simulation and creates no task.
- **Connections & folders** Connect GitHub or add local folders in a separate dialog while choosing repositories. Your selection stays in place.
- **Add subscription** Start signing in to another account directly from All subscriptions, Switch subscription or Continue in another agent.
- **Approvals at a glance** Each request says what the agent wants in one line, with Allow once and Deny side by side. Lasting permissions sit below them.
- **See what you share** When an agent asks to view an image you attached, the card shows the picture and says it came from you.

## [2026-12-30.4] - 2026-12-30 · Draft attachments stay attached

- **Drawings and files in a draft** Restart the desktop app and unsent attachments come back with your text, in Lazybox Dev too. You no longer need to attach them again.

## [2026-12-30.3] - 2026-12-30 · Reach your terminal from chat

- **Show terminal** Open the latest interactive terminal above the message box without scrolling back. Finished commands are labeled so you can check their output without expecting a live prompt.

## [2026-12-30.2] - 2026-12-30 · Slash command suggestions

- **Commands in replies** Click a recognized command like `/review` to open its choices in the message box. Escape restores your draft.
- **Short searches** Common commands and ones you use often can appear ahead of closer matches. Exact names and aliases keep their meaning.

## [2026-12-30.1] - 2026-12-30 · Workspace choices and conversation recovery

- **Choose your first agent** Pick an agent and account when creating or cloning a workspace. Remove individual repositories or clear the whole selection.
- **Account availability** New tasks and conversations skip accounts with known limits, sign-in failures or billing problems.
- **Recover saved work** Conversations can resume after switching to a newly added account. If your account settings changed, choose Continue with context to send a brief to a new conversation in the same workspace.

## [2026-12-23.4] - 2026-12-23 · Recaps on demand

- **Reply actions** Open ⋯ on a reply to copy it or track it as an artifact. Right-click opens the same menu.
- **Catch Me Up** Choose a length to generate only that recap. Replay it in the same chat without another summary request while the context and settings match.
- **In character** Edit up to 1,200 characters with a live counter. Narrators can draw on their world when it fits your work.

## [2026-12-23.3] - 2026-12-23 · Recaps in character

- **Compact controls** The voice picker shrinks to keep Preview and Stop beside the recap lengths in narrower chats.
- **Catch Me Up** Turn on In character to hear the whole recap from the perspective of GLaDOS, HAL 9000 or Darth Vader. Each voice has an editable personality. Preview reads the voice name.

## [2026-12-23.2] - 2026-12-23 · Follow an agent at work

- **Agent Theater** Follow an agent from a file request to a test, a Git command or a Devbox check. Switch between Activity constellation and Footsteps to see the same operations, with a caption that stays readable when you pause motion.

## [2026-12-23.1] - 2026-12-23 · Local recap voices

- **HAL 9000** Install the optional pack on an Apple Silicon Mac to hear HAL alongside GLaDOS and Darth Vader. Catch Me Up keeps all three packs visible and the menu at six choices or fewer.
- **Darth Vader** Recaps use a lower, steadier pitch and leave a short pause between sentences. Both the original game voice and the optional film voice work with the same menu choice.

## [2026-12-22.2] - 2026-12-22 · Spoken conversation recaps

- **Catch Me Up** Install this extension to hear a 10-second, 30-second or one-minute recap of your goal, what the agent just did and what needs your attention. Preview a voice just for recaps, choose a length in the chat and press **Stop** at any time.
- **Local voices** On Apple Silicon, installed GLaDOS and Darth Vader packs appear in the short voice menu. Preview and play them on your Mac. New summaries still use your conversation subscription.

## [2026-12-22.1] - 2026-12-22 · Agent Theater operations and file reads

- **Follow agent requests** See which agent ran a shell command, inspect Git and managed runs, open local previews and logs, and check pull requests, deployment alerts and reported Devbox readiness. Choose **Review access** in Agent Theater to enable the new view.
- **Follow reads in a script** When Codex groups a whole script like `pwd; cat README.md` under one unknown action, Footsteps can now show the files named in simple read commands. A dot shows what the agent asked to read, even if the command later fails.

## [0.1.0-pre.2] - 2026-12-21 · Follow a pull request and take over a terminal

- **Find a waiting terminal** The conversation shows the first prompt and a shortcut back to it when you scroll away. Choose **Show terminal** to type. Your agent can keep working and check the result without seeing private terminal output.
- **Keep the keyboard** For commands without secrets, choose **Run with read-only access** to let the agent follow output while you type. This includes echoed input. Use **Run privately** for passwords.
- **Act when a PR changes** Expand the progress bar and choose **Add trigger** to get a notification, fix a failing check, handle review feedback or merge once checks pass. Each action applies to the selected commit.
- **Watch a PR immediately** Start a check watch as soon as you link a PR. A timeout refreshing another branch no longer stops the watch.

## [2026-12-21.1] - 2026-12-21 · Follow running agents across workspaces

- **See what’s running** Look for the larger ring and tinted conversation row in the sidebar. Choose **Running** in Agents to follow active conversations across workspaces, including those with a running sub-agent. Lazybox remembers your choice.
- **Stop the right command** Running commands stay in order as their status refreshes. New commands appear at the bottom, keeping Stop buttons in place.
- **Keep full screen on Mac** Open a chat or panel in a new window from full screen to give it its own full-screen Space on the same display.
- **Navigate from the sidebar** With a conversation row focused, use the arrow keys to move between conversations and workspaces. Backspace asks before deleting a conversation.
- **Switch subscriptions** Use private sign-in from Settings to choose another account when your browser is already signed in.
- **Spot blockers** A Blocker highlight tells you what stopped an agent and what it needs to continue.

## [2026-12-17.1] - 2026-12-17 · Codex sub-agents have names, and stay finished

- **Codex sub-agents are named** A sub-agent of a current Codex shows the task name its parent gave it (`notes_reader`) where it used to be an unnamed agent with an id, in Agent Theater for one. Codex reports no assignment for these, so there is still none to read.
- **Finished stays finished** A Codex sub-agent that finished no longer turns into **Not reported** a moment later, when Codex lets go of its thread. An agent that is lost while it works is still shown as not reported. Conversations already showing it are not repaired.
- **A sub-agent's sub-agent stays under it** Agent Theater's Delegation view and constellation keep it under the agent that started it, where it used to move under the main agent at its next event (Codex and Claude).

## [2026-12-14.5] - 2026-12-14 · Watch the agents walk the code

- **Footsteps** Agent Theater maps where in the code the agents are working, from the folder tree of the files they touch: each folder with a touched file is a labelled cluster, joined by lines to the folders it shares with others. Reads are cool, edits warm; a comet follows each agent from file to file, and a ring names where each one is standing. Earlier work shows as quiet embers, never as replayed motion. It follows Claude, Codex and ACP agents alike, and when more folders are touched than fit, the deepest are drawn inside their parent and the map says so. Until you allow it, the section shows one sentence and an **Allow file paths…** button; it shows paths inside the workspace, never contents.

## [2026-12-14.4] - 2026-12-14 · No phantom sub-agents

- **"Sub-agents working" counts only real ones** A command Claude ran in the foreground that outlasted its timeout and moved to the background no longer also shows as a sub-agent that never finishes. Conversations already showing such phantoms clear them the next time Lazybox restarts.

## [2026-12-14.3] - 2026-12-14 · The pinned prompt, after you come back

- **The prompt pinned above a conversation follows the view again** Coming back to a workspace could leave the pinned prompt on the conversation's first prompt, whatever you scrolled to, until the next message arrived. It now shows the prompt for the part in view as soon as the conversation is back.

## [2026-12-14.2] - 2026-12-14 · Sync models

- **Discover new models without updating Lazybox** Choose Sync models in a conversation or when starting one. Lazybox checks your Codex or Claude profile and the web catalog. ACP agents share their choices through conversations. Your selected model stays the same.

## [2026-12-14.1] - 2026-12-14 · Where the time and tokens go

- **Tokens, live** Agent Theater counts each subagent’s reported token use: a Tokens column in the task list, token and tool-call figures with the selected task, and a header ticker with the conversation’s total and its rise per minute. Figures are the providers’ own cumulative reports (Codex sub-threads report none), not a billing statement.
- **A Timeline of the swarm** A third view draws one lane per agent from its reported start to its end — or to the “now” line while it works — with ticks for the phase changes the panel observed while open. Select a lane to read that agent’s assignment and report; the window covers the last 30 minutes.

## [2026-12-11.3] - 2026-12-11 · See what each agent is doing

- **Pulsing agents and short activity labels** Working robots in Agent Theater now have a clearer expanding pulse. Optional short task and phase/tool labels update beside them, prioritizing selected and working agents without overlapping. Pausing, reduced motion, waiting and completion stop the working pulse.

## [2026-12-11.2] - 2026-12-11 · An activity constellation

- **See delegated work move** Agent Theater adds a collapsible network of selectable little agents above the task list. Comets reveal newly observed delegation links; progress and report changes ripple around their agent. Pause animation or use reduced motion; earlier activity is never replayed as live traffic.

## [2026-12-11.1] - 2026-12-11 · Supervise delegated work

- **Agent Theater for busy conversations** Scan a compact task list, filter agents needing attention, search assignments and replies, and read captured excerpts beside the list. Refreshes keep rows and selection stable. Switch to Delegation to follow parent relationships, or open the recorded transcript for available messages. Message excerpts now require a separate approval; existing task-name access stays limited to names.
- **Update source-installed extensions** Unedited bundled extensions installed from a branch are recognized when a later build updates them, preserving existing approvals and requesting any additional access explicitly.

- **A finished home run reads as Lazybox's news, not your words** When a command you ran from a Run in … home button ends, Claude is told by Lazybox: the conversation shows one line, such as "`git pull` finished in api home · exit 0" (marked when it failed), instead of a message in your name. While Claude is busy it waits in the queue as that line, which you can send now or delete but not edit.

## [2026-12-10.3] - 2026-12-10 · The theater quotes the conversation

- **Read what each subagent was told and answered** Agent Theater now quotes, for every subagent, the brief it was given, its type, what it is doing right now (the running tool, its latest progress line and a live duration) and the outcome it reported back — click a quote to read all of it. The header tallies working, done and failed. Message excerpts require separate approval in newer builds.

## [2026-12-10.2] - 2026-12-10 · Watch subagents work

- **Agent Theater** Install the extension to watch a conversation’s subagents start, delegate and finish. Select **Inspect** to open a subagent’s captured instructions and available results in the native viewer.
- **Open your extensions from the workspace** Enabled extension panels appear by name in **Panels**, the tab **+** menu and **⌘K** search. Opening one again brings its existing panel forward, keeping other extensions in place. After installation, a named **Open** button leads straight to the panel.

## [2026-12-10.1] - 2026-12-10 · Edits as they are written

- **Watch edits being written** While Claude writes a file, the conversation shows the change growing line by line under *Writing api/owner.go*, a caret on the line being written, instead of nothing until the call ends. It then settles into the edit's usual line; the file name opens the file. Codex's changes are revealed line by line as they land. Reduced motion turns the animation off.

## [2026-12-09.1] - 2026-12-09 · The agent browser in the installed app

- **Agent browser, installed** The installed Lazybox now includes the agent browser, which used to need a developer build. Its Chromium is one click away: Settings → Browser → **Install Chromium** downloads it once, and agents use it without a restart. A conversation started before the update gets it with **Give Claude the browser**.
- **Install without admin rights** On a Mac where you cannot write to `/Applications`, `make install` uses `~/Applications` by itself.

## [2026-12-08.8] - 2026-12-08 · Use workspace clones without repair

- **Clones work directly** A valid clone of the workspace's repository no longer blocks conversations because it is not a linked worktree. Lazybox recognizes it automatically and keeps its branch, files, index and stashes where they are. Terminals can stay open; no conversion or repair command is needed.
- **Checkpoints stay useful** Checkpoint forks retain their own Git source and publishing remote. Deleting a clone still asks before discarding its history and refuses to strand dependent checkouts.

## [2026-12-08.7] - 2026-12-08 · Task lists that read as sentences

- **A task with inline code stays one sentence** In an artifact, a checklist item that names code no longer breaks into narrow columns, one per code span: its text wraps as one paragraph beside its checkbox.

## [2026-12-08.6] - 2026-12-08 · Workspace repository warnings you can trust

- **Deleting a separate clone says when it is the only copy** When a clone took a repository's place in a workspace and the folder it was cloned from is gone, the delete dialog no longer says everything is on its remote: it says every commit exists only in that clone.
- **No false "does not work" warnings** A repository is no longer marked broken because its check ran out of time, or because Git recorded its checkout by a relative path. At startup every workspace gets its own check, so a slow one no longer leaves the others unchecked.
- **The warning names what is there** A separate clone in a repository's place is called that even when the original copy is gone too.

## [2026-12-08.5] - 2026-12-08 · Keep message editing reachable

- **Edit messages with attachments** Edit stays available on messages with pasted text, supported images or PDFs. Their retained contents are loaded before editing changes the conversation and sent with the revised prompt. An unavailable attachment leaves the original history intact.
- **Short messages keep a full-width box** Every message box fills the conversation column, so short text does not shrink the space for Edit, restart and copy. Actions wrap when the conversation pane itself is narrow.
- **Sent messages keep their line breaks** Newlines inside your paragraphs stay visible instead of being collapsed into spaces by Markdown styling.

## [2026-12-08.4] - 2026-12-08 · Reviews and scrolling without loose ends

- **Scrolling up a long conversation keeps its pace** On a slow machine, wheeling up through history no longer jumps a few hundred pixels further than you scrolled when Lazybox refines its estimate of the messages' heights, and no wheel step is lost when earlier messages load in on the way.
- **A reviewer on a model at its limit gives way** A reviewer fixed to one model (Claude on Fable, say) is no longer started when that model's own weekly limit is full: the default gives way to an agent that can review and says *Claude reached its limit for the model you chose*, the lists show it greyed until the limit resets, and the same subscription still reviews on any other model.

## [2026-12-08.3] - 2026-12-08 · Edit earlier messages again

- **Edit earlier messages directly** Click Edit on an eligible delivered Claude or Codex prompt to revise it and continue the same conversation from that point. Editing is built in and needs no extension installation.

## [2026-12-08.2] - 2026-12-08 · Send times on sticky prompts

- **See when you sent a prompt** The preview at the top of the chat shows its send time on the right and stays visible in short windows.
- **Step back through your prompts** Clicking the preview lands just above that message and shows the preceding prompt in the preview. Long answers keep the correct prompt as their jump target.

## [2026-12-08.1] - 2026-12-08 · A snippet that finishes the workspace

- **Finish** The new `finish` snippet asks the agent to take the workspace all the way: everything committed, pushed, reviewed, green on the pushed commit and merged, then proves it against the default branch. It keeps going through CI failures and conflicts, never discards work to look clean, and stops only for a decision that is yours, such as merging without your word.

## [2026-12-07.4] - 2026-12-07 · Switching subscription keeps sub-agents' work in view

- **Switching subscription asks before stopping sub-agents** When sub-agents are still running, Switch subscription says so and offers *Switch when they finish* or *Switch now and stop them*, instead of stopping them silently.
- **The new subscription knows what was stopped** After any switch, automatic ones included, the agent is told which sub-agents were stopped, what they were doing and where they worked, so it can restart one deliberately.
- **Claude keeps its whole conversation across a switch** A Claude conversation moved to another subscription resumes with its full history instead of a summary.

## [2026-12-07.3] - 2026-12-07 · Learning: Know Me and Lessons

- **Clone Me is now Know Me** One page replaces the old dialog: who you are (the same About you as Settings), your style, verification and what to ask you about as short items that show where each came from, with Edit and Delete. *Answer routine questions for me* is a switch, and a log shows each question it answered for you, why, and those it left to you.
- **Compound Engineering is now Lessons** Settings → Learning gathers every proposed lesson from every workspace in one inbox, with its evidence. Accept turns repository lessons into a pull request editing AGENTS.md, from a fresh workspace, never your checkout; Reject is remembered; a review that finds nothing says so.
- **Review work for lessons when you close it** Archiving or deleting a workspace, or archiving a conversation, asks whether to review it first. Yes opens a conversation that summarizes the work and proposes instruction edits for you to approve; *Review for lessons* in the menus starts one any time.
- **Remember a rule when you say it** When you state a lasting rule in a conversation, a chip under your message offers to remember it for this repository (a lesson to approve) or just for you (Know Me).

## [2026-12-07.2] - 2026-12-07 · Bundled extensions stay current

- **Bundled extensions update themselves** An extension Lazybox ships that you installed and never changed now moves to the version Lazybox ships, keeping what you allowed it; anything new it asks for waits for your approval. Settings → Extensions says *Lazybox updated N extensions*, each from old to new name and version.
- **Your edits are kept** An extension you changed is never updated for you: its page says *Update available: you edited this extension*. **Show the difference** compares your copy with the shipped one, and **Replace with the shipped version** keeps your copy in the extensions folder's `.retired` folder.

## [2026-12-07.1] - 2026-12-07 · Shared workspace instructions

- **One instructions file across workspaces** Install Workspace instructions to link an existing AGENTS.md or maintain one in Lazybox. Existing and new workspaces share symlinks to the source; a file picker and per-workspace status show what is linked, skipped or unavailable.
- **A scrollbar for the whole conversation** The conversation's scrollbar now covers all of its history, not only the messages loaded around you: the thumb keeps its size and place as you scroll, and dragging it anywhere shows the messages there. Dragging it to the bottom follows the latest reply again.
- **Reviews skip an agent that is out of capacity** Review with Codex (or any agent) no longer opens a reviewer whose subscriptions have all reached their limit: the default gives way to an agent that can review and says why, and the reviewer list shows the one at its limit greyed, with when it is back.
- **A continued conversation is not a dead end** After continuing in a new conversation, the original keeps its limit card next to **Open continued conversation**: you can still switch subscription, wait for the reset, or continue in another agent again if the new conversation did not work out.
- **Continue a long conversation with another agent** Continuing in a new conversation no longer fails with “message exceeds limits” after a conversation that ran many commands or long scripts: the brief now names the running commands and the most recent ones instead of every command in full.

## [2026-12-05.1] - 2026-12-05 · Finish a Claude sign-in in a terminal, and a tidier header

- **Finish a Claude sign-in in a terminal** When Claude's email link opens in another browser and the sign-in never completes, choose **Finish in a terminal** in the sign-in dialog, with or without a workspace open. It shows Claude's own sign-in, the same attempt: open the link it prints in the browser where you are signed in, copy the code that page shows, and paste it at Claude's prompt. The 6-digit number from Claude's email goes into the Claude page where you typed your email.
- **Steer and Stop right after sending** Steering a queued message, or stopping, just after a message was sent no longer fails with *Could not steer: … has not reported an active turn yet*: it waits for the agent's turn and reaches it as soon as it starts, with Claude, Codex and ACP agents alike.
- **Every page tab, whole** Work, Missions, Extensions and Settings are never cut off, whatever the window's width: the other controls give up room first.
- **The workspace's tools beside its name** Pull requests, Files, Run, Terminal, New conversation, Panels and Layout moved to the bar under the header, next to the workspace they act on. The header keeps what is the same for every workspace, and names the workspace only once.

## [2026-12-03.1] - 2026-12-03 · Deliver an issue through a mission

- **Start a mission from an issue** Run `lazybox mission start --from owner/repo#123` to get a reviewed plan for your approval. Follow the work, checks, and pull request on the mission board, then accept delivery once CI passes on the reviewed head.
- **See when a review needs you** Claude can run an isolated review test directly. When a reviewer needs your approval, open the request from the review card in your conversation.

## [0.1.0-pre.1] - 2026-11-17 · The first prerelease

### Install and updates

- **Retry now keeps your window** When the Runner is slow or restarting, Retry now asks it again without reloading the window, and × hides the banner until the Runner is back.
- **Editor themes** Choose from seven editor-inspired presets, including Dracula. Saved selections for retired palettes move to a supported preset.
- **Select text in a panel** Select All stays inside the active panel when copying text.

- **Open source under Apache 2.0** Lazybox's code is licensed under the Apache License 2.0; versions published since 2026-09-02 are relicensed under it too.
- **Dictation keeps the start of your sentence** If the browser sends an empty speech result during a pause, the message box keeps the words already heard.
- **Track never covers the message** The Track button is an icon in a gutter the message keeps free, so hovering a message no longer hides its text.
- **A Mac app you drag to Applications** Download the disk image, open it and drag Lazybox to Applications. It brings its Runner, the Claude worker and Node, and runs the Claude Code and Codex already on your Mac; when Claude Code is missing, it offers to install it.
- **Install from a clone** make install checks what the build needs and names the command for anything missing, builds Lazybox on your Mac with no keys or secrets, installs it in Applications and sets up its Runner and the lazybox command. make update pulls and reinstalls, keeping your data; make uninstall removes it. A build from source never checks for updates. Settings → About & updates shows the source checkout and the update command.
- **Agents keep working when the window is closed** The first launch sets up the Runner, a background service that starts when you log in. Quit Lazybox and your agents keep going.
- **A Runner on a Linux machine** The release includes the Runner and the lazybox command for Linux (x64 and arm64), checksummed. Unpack it on a server or VM and run lazybox service install: it runs as a systemd user service, and its agents keep running when it restarts or updates. lazybox doctor checks it. The desktop app on your Mac connects to it over SSH (Settings → Runners → Add a computer, a preview).
- **The lazybox command** Setup links lazybox into your PATH with completions, no password needed. If an older Lazybox installed by Homebrew comes first on your PATH, setup says so and offers to remove it, showing you brew uninstall --formula lazybox first. lazybox doctor checks the service, versions, agents' sign-in and your PATH, and names the fix.
- **Updates you choose** The header says when a version is out and what changed. Install and restart moves the app and its Runner together without stopping agents; skip a version or be reminded later.
- **A Codex account in your browser** Settings → Subscriptions → Add subscription → Codex signs in on ChatGPT's page and continues by itself; a one-time code is there for another device.
- **Help, in the app** Help → Documentation opens the guides offline, with search; a first-run welcome shows the five keys that matter. Help → Send feedback writes a report you read first, and uploads nothing.
- **Codex, tested** Lazybox is tested with Codex 0.164 to 0.169; another version says so in one line at the start of a conversation instead of failing silently.
- **ACP agents are a preview** Gemini CLI, Goose and the other ACP agents are marked Preview in New conversation and Settings, and Settings → Agents says when an installed agent does not take the flag Lazybox starts it with. An agent's own commands, such as /compact, are in the / menu.
- **Google Antigravity and Hermes Agent** Both are ACP agents in New conversation and Settings → Agents, started with agy acp and hermes acp. Install either with the command Settings shows. Like every ACP agent, both are Preview.
- **One Gemini key for Gemini CLI and Antigravity** When Antigravity has no API key of its own, it starts with the GEMINI_API_KEY set on Gemini CLI. A key set on Antigravity wins. Settings → Subscriptions groups the two under Google and shows where each key comes from and how each signs in, never the key itself.

### Claude and your accounts

- **A model switch that finds you signed out says so** When Claude refuses a model change because its sign-in expired, Lazybox marks the account as needing a sign-in and tells you to sign in again or switch accounts.
- **Sign in again** A subscription the provider signed out has **Sign in again** on its card in Settings → Subscriptions: it names the address to sign in with, and opens the provider's page (or copies its link, for a private window) when you ask. The subscription keeps its name, settings and conversations. Another account's sign-in is undone, a refresh never moves a subscription to another account, and no new agent starts on a sign-in that is not the subscription's own. A sign-in that still works, or that another Lazybox sharing your subscriptions has open, is left alone. A wrong sign-in Lazybox could not undo stops new agents in every Lazybox sharing the subscription, and a subscription removed in one is not signed in to from the other. Claude subscriptions need Claude sign-in in Lazybox on.
- **Usage you can trust** A Claude subscription shows its Fable limit once, no longer also as a second Weekly limit. The usage in Switch subscription no longer counts the Fable limit, or a limit that has since reset. In Settings → Subscriptions, every card is one height, with the buttons lined up.
- **Switch when a model is refused** When a model change fails and your message is held, you can switch to another subscription. It starts on the model you chose and sends the held message once. A switch that fails no longer turns on automatic switching.
- **A used-up model no longer blocks the subscription** When Claude refuses a request at its Fable, Opus or Sonnet limit, the subscription stays available for other models. The limit card names the model. It, automatic switching and moving to another agent skip subscriptions out of that model.
- **A locked Keychain is not a sign-out** When the macOS Keychain refuses Claude's renewed sign-in, the conversation asks you to unlock the Keychain and send your message again. Your sign-in is still there, so the subscription is no longer marked as needing a sign-in, switched away from, or left out of reviews.
- **Renaming a subscription keeps its conversations** Conversations on a renamed subscription resume again. They had stopped with "saved account configuration changed; reconcile before resuming".
- **Continue in Codex when Claude hits its limit** The limit card offers available accounts and can open a fresh Codex conversation in the same workspace with a draft to review.
- **An Anthropic API key for Claude** Settings → Agents & workspaces → Claude takes an Anthropic API key, the way Anthropic documents for apps built on its Agent SDK. Lazybox keeps it on your Mac and only ever shows its last four characters; the section also says what Claude agents sign in with now.
- **Switching accounts is an extension** At a limit, the card offers Switch to another of your accounts, or waiting for the reset. Switching by itself is the Subscription rotation extension in Settings → Extensions; for Claude it says plainly that Anthropic's terms may not allow it. If you had automatic switching on, Lazybox turned the extension on for you, with your settings. An account you sign in to while a conversation runs can be chosen there too.
- **Claude sign-in follows Anthropic's terms** On a new install, Lazybox offers no Claude sign-in until you turn Claude sign-in in Lazybox on, at your own risk. Claude accounts you already saved keep working, and Lazybox says so once. It no longer imports Claude subscription tokens; one imported earlier is marked not recommended, with Remove.
- **Install Claude Code** When Claude Code is missing from your Mac, Settings → Agents & workspaces → Claude runs Anthropic's installer in a shell panel you watch.
- **Subscriptions grouped by provider** Settings → Subscriptions, the switch dialog, the limit card and the account pickers list your subscriptions under Claude, Codex and each ACP agent, the current one first, then the available ones, then by name; a limited one says when it is back. The limit card offers only the conversation's own provider, and the subscription in a conversation's header opens Switch subscription.

### Workspaces and tabs

- **Pinning keeps your place** When a conversation in the Agents list moves to another group, because you pinned it or its state changed, the keyboard focus moves with it, or to the next conversation if that group is folded.
- **Escape closes the window in front** With a workspace's details card open, the first Escape after you open New task, or another window, closes that window instead of the card behind it.
- **A panel never takes the keyboard back** When a panel you just opened is slow to appear and you have already pressed, chosen or typed something, Lazybox leaves the focus where you put it.
- **The header fits narrow windows** With a Run control, a window 761 to 1200 px wide no longer scrolls sideways. Tools become icons a little sooner, and below 940 px Run shows its icon; every button keeps its name in its tooltip.
- **Double-click to choose** Double-click a subscription, a file to track, a snippet or a single-choice answer to use it at once. A snippet is inserted, never sent, and an answer is sent once every question has one.
- **One menu for each thing** The Mac menu bar shows File first and each menu once. Zoom In, Zoom Out and Actual Size are in View.
- **⌘W closes a panel, ⇧⌘W a window** File lists Close Panel (⌘W) and Close Window (⇧⌘W). ⌘W never closes a workspace window, and still closes a chat's or other detached window. ⇧⌘T is Reopen Closed Tab, also in File; Surfaces can reopen a window.
- **⌘[ goes back** ⌘[ always means Back, as in Safari and Finder. Change conversations with ⇧⌘[ and ⇧⌘]. Shortcuts you chose stay, and ⌘[ and ⌘] indent in the file editor again.
- **Drawing shortcuts keep working after Undo and Redo** Pick a tool with its key right after you click Undo or Redo, without clicking the canvas first.
- **Nothing you type is lost on a busy computer** In New task, choosing a branch no longer takes the focus back from the message you have started typing. Text you select right after completing a slash command stays selected.
- **Room for titles and Send** Letting a conversation run agents moved from its header to its ⋯ menu, so titles keep their space. On a phone, Draw is an icon and Send stays on the same row.
- **Go back** Return to the preceding conversation, workspace, or Settings tab from the header. Alt+Left and Command+[ also step back through Documentation.

- **Follow the latest reply** Sending a message or choosing Jump to latest keeps the last line visible as replies arrive.
- **Open the intended panel** The panel you select stays in front when a crowded layout combines tabs.
- **Review terminal requests** Interactive commands appear in the approval inbox. Expired requests collapse the command and explain how to request it again.
- **Read command activity** Late command updates no longer appear as extra sub-agent cards in live or reopened conversations.
- **Detach browser panels** The desktop opens Web and Agent browser panels in their own windows.
- **Send now** Delivery progress stays visible between the interrupted turn ending and the next message reaching the agent.

- **Check all in the delete dialog** Check all selects artifact deletion, stopping active sessions and discarding workspace files together. Review your selections, then choose Delete workspace.
- **Deleting a workspace keeps commits on no branch** A repository with commits only a detached HEAD reaches, or a rebase, merge, cherry-pick or bisect stopped part-way, counts as changed: deleting the workspace asks you to discard first instead of losing them.
- **Reverting files keeps what the checkpoint could not save** A file the safety checkpoint skipped (ignored, too large, past the untracked limit, in a nested repository) is left as it is and named, instead of being overwritten where undo could not bring it back. Ignored files in a folder the revert would replace with a file stay too.
- **A cut-off revert or undo no longer stops half-way** If the request ends before any file changes, nothing changes and you can try again. After that, it carries on. If some files could not be restored, the conversation and the agent's note say so, and one cut short by the Runner stopping can still be undone.
- **A deleted workspace stays deleted** Retrying an add-repositories request no longer brings back a workspace that is being deleted or was deleted.
- **Re-adding a removed repository from another clone** The new clone gets an entry of its own, so workspaces made from the removed clone can still be deleted.
- **A missing repository folder does not stop the Runner** A registered repository whose folder was moved, deleted or unmounted is marked unavailable; every workspace still loads, and creating a workspace from that repository says why it cannot.
- **Saved state survives a power cut** Linked items, reviews, artifacts, code checkpoints, the repository catalog and workspace settings finish every save on disk, and a failed save no longer shows a change that was never written. An unreadable items file is kept aside under its own name, never over an earlier one.
- **Verification checkouts are cleaned up** Each acceptance check's checkout is removed once its command finishes, so verification no longer fills the disk with full clones.
- **Open here from a peek goes to the right place** Open here (⌘↵) on a peeked mission task opens its conversation, not the Missions page; a peeked file or conversation keeps the title it read.
- **A chat window that cannot open stays in its workspace** When the browser refuses a chat's own window after you switched workspace, the chat goes back to the workspace it came from, and the one you switched to keeps its page. Likewise the shell of Install Claude Code waits in its workspace when you have moved on, and shows when you go back.
- **Typing while a link is checked is kept** Pasting a link into New task that turns out not to be an issue puts it where you pasted it, and keeps what you typed while Lazybox asked.
- **Rename keeps your place** Esc, Cancel or saving a workspace's F2 rename puts the keyboard back on its row.
- **The agent browser follows a slow page** A click that sends the page elsewhere is waited for even when the page is slow to leave, so the agent learns where it landed instead of reading the page it left.
- **A Web panel opens in its own window** In the desktop app, Open in new window (or a drag into a panel window already open) takes the page with it, history, scroll and forms intact. Put it back or close that window and the page comes back the same way.
- **The Dock shows the Inbox count** The badge on the app icon is the Inbox button's number, pull requests and tasks included, not only conversations waiting for an answer.
- **Notifications that reach you, or say why not** On macOS, Lazybox asks permission once and posts through macOS's current notification system; Settings → Notifications shows what macOS decided and why a notification was refused, instead of reporting success for notifications macOS dropped.
- **Focus stays where you put it** A conversation that opens a moment after you start a task (on another Runner, say) no longer takes the keyboard back if you have already moved on.
- **Delete a damaged workspace** A workspace whose Git link or registration is missing (its .git was removed, Git pruned it, or the .git names a deleted worktree) can be deleted once you agree to discard its files. This also works when the workspace folder is inside another Git repository. Branches are kept, and a .git that points anywhere else still blocks deletion.
- **Mission progress** The board counts canceled and blocked tasks, links to the next task needing attention, and shows acceptance criteria from approved plans.

- **Mission evidence after a handoff** Each assignment tracks its own delivered PRs. The board and inbox show each PR’s checks separately, and the timeline links conversations you can still open.
- **Pull requests belong to the task that delivered them** Mission tasks receive PR checks after the assigned conversation links or creates the pull request. Sharing a workspace no longer attaches its PR checks to other tasks.
- **Readable mission timelines** Narrow windows show who acted above each event, with conversation names you can open directly.
- **Missions in the main navigation** Open an outcome across workspaces or detach it into its own window. Task assignments and orchestrator grants ask you to choose a destination. Mission budgets count usage during the grant.

- **No separate title bar** On a Mac every window's own header is its title bar, as in VS Code or Slack: the close, minimize and zoom buttons sit at its left, its empty parts move the window, and a double-click there does what System Settings says. Full screen gives the room back.
- **Runners on your other computers (preview)** Settings → Runners → Add a computer lists your ~/.ssh/config hosts, installs and starts Lazybox's Runner there over your own ssh, and adds this Mac as its owner with a key of its own. Its workspaces then open here as the whole page, the sidebar groups Runners by computer with the round trip and Reconnecting…, and its agents keep working while your laptop sleeps. From a terminal: lazybox remote add, ls and rm.
- **Each window shows its own Runner** A window lists only its own Runner's workspaces and agents by default. A hint says once when another Lazybox runs on this Mac, and Settings → Runners → Show in this window brings it in. A computer you added still shows.
- **New workspace on any Runner** When the window shows several Runners, each one's header in Workspaces has its own +, and a Runner with no workspaces offers Create one: both open New task on that Runner, not the one the page shows. New task names its Runner in its title, and choosing it picks another; the + at the top says which Runner it starts on.
- **Conversations are tabs** A workspace opens with its conversations as tabs, most recent first. A click brings one forward, ⌘-click opens one behind, and a tab you close stays closed. Prefer one preview tab? Settings → Chat.
- **Split, move, put back** Drag a tab to split, or right-click for Open beside, below or in a new window. Put back in main window (⇧⌘D) returns a panel exactly where it was.
- **Panels from the keyboard** ⌥⌘ and an arrow moves between panels, ⌃1 to ⌃9 pick a tab, ⌘T opens a conversation in the group you are in, and ⌃⌥⇧Esc puts back the default layout and shortcuts.
- **Sides you can resize** Drag the divider inside Changes, Artifacts, Settings and Documentation, or Tab to it and use the arrows; drag a list all the way in to fold it away. Dragging any divider, edge, tab, header or dialog no longer selects the text it passes over, and Esc in the middle of a drag puts the divider inside a panel back.
- **Git state at a glance** Workspace rows show the branch, ahead and behind, uncommitted changes and the pull request's checks. Alt-click or Space peeks at a conversation, command or file.
- **A workspace at a glance** Rest the pointer on a workspace, or press ⌥↓ on it, for a card beside it: the task it started from and its age, each repository's branch, ahead and behind main and lines changed, its pull requests with checks and review, its agents and what they are doing, what serves on which port, and what it has cost. "2 waiting for you" opens the Inbox, and Open, New conversation, Terminal, Finder and Copy path are one click away.
- **Workspaces in your order** Drag a workspace in the sidebar to where you want it, or press ⌥⇧↑ / ⌥⇧↓ on it; Esc puts a dragged one back. The order is kept by the Runner, so it survives a restart and your phone lists them the same way; a new workspace comes in at the top.
- **Side-by-side diff** Changes shows a split diff with word-level highlights; n and p jump between hunks, and review comments work in both views.
- **Steadier panels and dialogs** A workspace whose saved pages cannot be read still opens, on the default layout, with a notice. Menus close on a click outside or Esc without closing what is under them, dialogs give the focus back, and red buttons read right in light mode.
- **Keys go where you look** With two conversations side by side, y, a or n answers the one you last used; ⌘\ and ⌥⌘←/→ belong to the editor only while you type in it. In the Inbox, a click outside keeps the note you are writing, and j and k stop on tasks and plans waiting for you.
- **New work starts from today's main** Adding a repository to a workspace (New task, Add repository, Start from an issue, lazybox new) first fetches its default branch from origin and starts the workspace's branch there, never from a stale copy or another branch; your checkout is not touched. Offline, it starts from the last main Lazybox knows and says so. A branch you chose to continue starts where you said.
- **Start from another branch** Each repository in New task shows where its branch starts, from main ▾. Click it or press ⌥B to pick another branch of origin from a searchable list (recent and most active first); Lazybox fetches it first and remembers the choice per repository, so the next task starts there too. Add repository and lazybox new --start-from take the same choice.
- **A repository whose history changed on GitHub** When a repository was force-pushed with a new history, or a new repository took its name, New task says so plainly instead of "repository identity changed", and Replace Lazybox's copy shows what it changes, copies it afresh and starts again. Workspaces made from the old copy keep their worktrees. Settings → Repositories offers Replace copy… too.
- **New task in the header** The header's main button is New task ⌘N: repositories, an agent and what to do, in one sheet. The chat icon beside it starts a conversation in the workspace you are in (⇧⌘N), and the welcome's second step is Start a task.
- **Tabs behind stay out of the way** A conversation in a tab behind another no longer holds a live connection; it catches up the moment you bring it forward. In a browser window with many tabs, a review's card and the window's other reads no longer wait behind them.
- **Tidier agent rows** A conversation whose sub-agents are listed under it no longer repeats their count on its own line, and a sub-agent panel says Ended without a report once.
- **A clearer Missions board** The mission picker is a menu with each mission's progress, a working task leads with Open conversation, and the process reads One agent per task.

### Home checkouts and your terminal

- **Interactive terminal control** See who has the keyboard, take over from the agent, or return control. Choose Run privately for a sign-in.
- **Take control keeps your first letter** When you take over a terminal from the agent, what you type arrives from the moment it says you control the keyboard. The first letter could be lost, and an older list of terminals could briefly give the keyboard back to the agent.

- **Review interactive commands** Read the command with shell quoting and expand its working directory to inspect the full path.
- **Terminals stay through a Runner restart** An open terminal keeps its tab, its screen and its scrollback when the Runner restarts on a new port or with a new credential, and goes on where it was.
- **Take over an interactive command** When Codex or Claude needs you to sign in, review the command in chat and run it in the workspace terminal. The agent resumes when it exits.

- **Your own clone of each repository** A repository can have a home checkout: a regular clone outside every workspace, at ~/lazybox/repos/owner/name or a folder you already have, for logins, dev servers you keep running and trying a module by hand. Create one or pick a folder in Settings → Repositories or a workspace's repositories. Lazybox never deletes it and no agent changes it; its branch is yours. Update to latest main fetches, then moves main forward only when it is clean, and otherwise says why. On a phone, Settings → Repositories fits the screen: a long path keeps its last folders and the buttons wrap.
- **Run runs it in a terminal** Run on a command the agent wrote runs it, exactly as written, in a shell of the Terminal panel: the one already open there when it is idle, otherwise a new one, once its prompt is ready, so the command shows once. It is a real terminal, so logins and browser sign-ins work. A script of several lines, or a command with something to fill in, is typed at the prompt for you to review and run with Return; Paste in terminal (don't run), in the ▾, does that for any command. Nothing is sent to the agent; asking the agent to run it is still in the ▾, marked no terminal, and never offered for a login. The shell takes the keyboard once, as it opens: go straight back to the chat and what you type stays there.
- **Links in the terminal open with a click** A web address the terminal prints is underlined when you point at it and opens in your browser with a click (⌥-click: the Web panel), even a sign-in link that wraps over several lines; right-click it to open it in Lazybox or copy it. Selecting text across a link never opens it.
- **Run what the agent hands back** When an agent finishes with something only you can run, its last message gets a button per command: Run in api home, or Run in your home folder for a login. The ⌄ beside it opens your own terminal app with the command copied, or copies it. When it ends, Tell Claude it's done sends how it went.
- **Agents know where it is** Agents are told each repository's home, that it is yours, to use it rather than a temporary clone, and to hand logins back to you in so many words. lazybox repos and lazybox repo home api print the paths.

### Chat and Send now

- **Agents stop polling for their test runs** A test run, a check or a build is no longer taken for a server because it opens a port, so the agent gets its result directly. When a command an agent left in the background ends, Lazybox sends the agent the result (shown in the conversation as *Background command ended*), and `lazybox wait <command>` blocks until it ends. Agents no longer loop on `sleep` to find out.
- **Tell your agents who you are** Settings → Agents & workspaces → About you holds your background, your expertise per area (new to it, working knowledge, expert), your strengths, what you are growing in and how you want to be answered. Every agent pitches its explanations to it, and is told it is no reason to agree with you. Clone Me's interview can learn entries from your conversations, and agents can propose one on a card in the conversation: each quotes a message you sent, and nothing is saved until you add it. After six months you are asked whether it is still accurate.
- **Responsive character-by-character input** Desktop draft saves run in the background and combine pending versions during rapid typing. Enabling Edit Messages no longer makes every character re-render the conversation list.

- **Switch models mid-turn** Let the current reply finish or stop and resend its original prompt and attachments on the newly selected model.

- **Follow the newest reply** Scrolling to the bottom resumes following when new turns arrived while you were reading earlier messages.

- **Finished sub-agents stop showing as running** In a conversation used all day, with hundreds of sub-agents and background commands, the ones started later show as done when they finish, instead of running with a clock that never stops, and they can still be stopped while they run.
- **Edit sits with a queued message's actions** A queued message's Edit is in its row of buttons, right before Send now, instead of alone on a line below it; Tab reaches the buttons in the order you see them, and in a narrow chat or on a phone the row wraps under the message. Editing a message you just sent with Send now no longer says, 20 seconds later, that the current step has not stopped.
- **Edit messages extension.** Install and approve Edit messages in Extensions, then click Edit on one of your messages in a Claude or Codex conversation, change it where it stands and press Enter. The agent stops, what came after the message leaves the conversation, and the same conversation continues from your revised message. Files are not changed. Older Claude turns can now be restarted from too.
- **Restart in a separate workspace.** Press Esc twice in an empty Claude or Codex composer, or click Restart from here on a previous prompt. Review the prompt and restore the captured files from each repository into separate worktrees. The original conversation can keep working. Ignored files are excluded. Older Claude turns can lack the message identifier needed for restart.
- **No approval by a stray key** A question or approval that appears takes the focus itself, not its Allow button, so a Space or Enter meant for the conversation answers nothing. A request Claude marks default to no cannot be allowed with one key: only N works, and its allow rows show no key. Back from Deny's reason returns to Deny.
- **Sent means sent** When your message reached the agent but marking the review comments it carried as sent failed, Lazybox says just that and clears the message box, instead of offering to send it again.
- **Seen only when you look** A conversation that loads in a window you have left for another app stays unread until you come back to it.
- **Draft attachments survive a reload** Reopen a conversation to pick up its unsent files and pasted text. If a file could not be saved, the composer identifies it before sending.

- **Send now** While the agent works, ↵ queues your message and ⌘↵ sends it now: the current step stops and your message is the next turn. A queued message shows once, above the message box.
- **Who answers, and how full the context is** Under your message: the agent and model, and a context meter that turns amber at 60% and red at 85%. /model lists the models you can switch to.
- **Context follows active agents** The main agent appears first. Each subagent drops out when its work ends, while its token cost remains in the conversation total.
- **The context popover stays open** Opening context and cost as a conversation loads no longer closes it a moment later or empties it: its figures and what you unfolded stay until the conversation's own come in. Folding a group of its transcript sizes keeps the breakdown, and a window that opens another conversation never shows the usage of the one it left.
- **The ⋯ menu shows what is current** A conversation's permission mode and model are shown selected, like Activity detail: YOLO no longer looks unavailable when it is the mode in use, and only a mode the agent cannot take (YOLO in plan mode) is greyed, with why. A conversation on its agent's default model shows Default as current, a Codex conversation names its model from the start, and a long list of models shows the first few, then More.
- **Preview a pasted link** Paste a link to a public web page and choose Show preview to see its title and picture above your message. The site is contacted only when you ask, and × keeps the link. Markdown links and links written against each other each get their own card, and each conversation keeps its cards.
- **See a PDF's first page** PDFs show their first page and page count in the message box and in sent messages; hover to see it larger. It is drawn on your device, and a paired phone keeps the icon.
- **Attachments are boxes** Files, images, PDFs and big pastes sit above the message as boxes you preview, reorder and remove. Claude, Codex and ACP agents all receive them.
- **A quieter conversation** What Lazybox tells an agent is one event line, a restart is a small mark, background work is counted, and the usage popover breaks down what tokens cost.
- **Long conversations open at once** The latest turns show first; earlier ones load behind them.
- **Command output stays on what you read** A new run never takes over the one you are reading; newer runs are offered in the panel's header.
- **Servers go to the background** A dev server an agent starts moves to the background once it is up, with its port and Stop in Command output and Processes.
- **Preview a dev server in one click** When a server an agent started with lazybox run listens on a port, Preview :5173 in the live bar and in its Command output opens the page in a Web panel, no workspace action needed. A workspace action still gives a one-click Run and Preview; Run your app shows the four lines.
- **Agents know about their browser** The installed app does not include the agent browser yet: Settings → Browser says so, and an agent asked to browse says it cannot. In a developer build, every new Claude or Codex conversation gets the agent browser unless you turned it off, and its agent is told so, instead of scripting a browser you cannot see. One started before the browser was there gets it with Give Claude the browser in the ⋯ menu, /browser or ⌘K: the agent restarts between turns and the conversation continues. Settings → Browser says why agents cannot browse, with Install Chromium or Turn on, and turns the browser off per workspace.
- **Diagrams that render, or say why** A Mermaid diagram that cannot be drawn names the reason, and one that failed for a passing reason renders again by itself.
- **An agent that runs agents** /orchestrate lets one conversation start and drive agents for a mission: a plan you approve, a budget, and limits you set. The missions board shows their work as it happens.
- **Ask an agent to start a conversation** Tell an agent in its chat to start another conversation and it asks you in a card: Start opens it as a tab, Edit… changes the title, brief, agent or workspace first, Deny says why. The card says when it would share the workspace with other running agents and offers a new workspace in one click; the Inbox and your phone show it too.
- **Older conversations learn what's new** A conversation that started before Lazybox gained something (handing work to Codex with lazybox conversation new --provider, say) hears only what changed with your next message, once and never mid-turn, shown as one quiet line you can open: Lazybox told Claude about new features.
- **Steer Claude mid-turn** A queued message has Steer for Claude, as for Codex: the agent reads it after the step it is on, without stopping. ⌘↵ still stops and sends.
- **Keyboard all the way** ⌘K commands keep your draft, the model under the message box opens /model from the keyboard, a restart asks in a card Enter confirms, and the Enter that confirms Japanese, Chinese or Korean input no longer sends.
- **A steadier conversation** No false Reconnecting when nothing is happening; text added while a message sends is kept; past 256 sub-agents the oldest finished ones make room; dismissed failures stay dismissed; typing in a long conversation no longer rescans it; what you do right after inserting a snippet (select all, then Delete) is no longer undone.
- **Compactions shown, errors in words** Codex's context compaction is one quiet line, as Claude's is, and a failure says what happened instead of raw connection errors.
- **Fewer debug details** The ⋯ menu names the subscription only when Lazybox knows it and a gateway only when it is not the direct one; New conversation shows Gateway only when the Runner has another; a question card shows the raw request only when Lazybox could not read the question.

### Review

- **Findings reach the author without you, as intended** If you saved your agent settings before sending findings automatically became the default, Lazybox kept asking you to send them. They now go to the author on their own, and a notice says so. To send them yourself, choose Ask me under Settings → Agents & workspaces → Between rounds.
- **Review from the chat** Review in the conversation's header, /review or ⌘K: another agent reviews the workspace's changes, read-only, in a tab beside the conversation.
- **The other agent reviews** Codex reviews Claude's work and Claude reviews Codex's, or choose a reviewer in Settings → Agents & workspaces.
- **Clean means clean** A review with majors still open says so, and Send findings puts them in the author's message box for you to send.
- **One review at a time** Review in the header and /review start through one launcher, so a double start never runs two reviews of the same work.
- **Reviewers run the tests** A reviewer's own shell is read-only, so a test that wrote a cache or a build used to fail there with "read-only filesystem". Every reviewer now runs tests, builds and UI gates with lazybox review test: the Runner runs the command in a disposable, writable checkout of the reviewed changes, never in the author's worktree, with loopback network for the servers a gate starts; the result is recorded in the review: the conversation hears how they went, the Review tray lists each with its output, and the report keeps them. Go programs start inside the macOS sandbox again.
- **Cancel a review** Cancel review on its card (or Esc on it, the reviewer's ⋯ menu, ⌘K, lazybox review cancel) stops the reviewer now and starts no further round; its conversation and findings stay, and Review again starts it over. Ending the reviewer's conversation yourself stops the review too, so a card never stays reviewing.

### Pull requests and issues

- **Green means every check passed** A pull request with more than 100 checks or commit statuses is read to the last one, so a failure on a later page shows as failing. Past 1000, Lazybox says it could not read them all and does not offer Merge or report the checks as passed.
- **The latest review decides** A reviewer's newest review sets the review decision, however many reviews came before it, and a pull request is found from its branch however many older ones the branch had.
- **Newest review comments first** Address the review sends the newest comments. On a pull request with more than 1000, a note tells you and the agent that the older ones stay on GitHub.
- **A rate limit is not a bad token** When GitHub rate limits Lazybox, the message says your connection still works and when to try again, instead of asking you to check the token's permissions.
- **Push again after a failed push** When Commit & push commits but the push fails, the dialog says the commit was made and offers Push again, instead of a commit that can only fail.
- **Update a pull request that is behind** When a repository requires branches to be up to date and a pull request is behind its base, the Inbox, the Pull requests panel and the workspace's pull request card offer Update branch instead of a Merge GitHub would refuse. It asks first, updates only the head you saw, and the checks run again. A refused merge now shows why.
- **Review feedback on GitHub** When there is nothing eligible to send to the agent, the Inbox points you to the review on GitHub.
- **Every pull request tracked** The pull requests your agents open, push or link are tracked, with a pill in the header and one badge per sidebar row: checks failed, changes requested or ready to merge.
- **A Pull requests panel** Needs you, Waiting on others, Merged this week. Send the failing checks or the review comments to the agent in one click, always after your confirmation.
- **Start from an issue** Paste an issue's link into New task, or pick from your issues: the workspace is named after it, and you can read exactly what the agent gets.
- **Light on GitHub** Open pull requests are checked about every minute while Lazybox has your focus; an unchanged one costs nothing against GitHub's rate limit.
- **Keys act on the row you are on** A pull request action that finishes after you moved to another row leaves you there, so m or Enter on that row never acts on the previous one.

### Artifacts

- **Requirements as records** A spec can hold its requirements as records instead of lines of text: each has an ID, a group, a level (must, should or may) and the acceptance criteria that verify it, and groups and requirements nest. The reader shows a table per group and counts what no criterion verifies yet. Start one with `lazybox artifact template requirements`; its criteria work with `lazybox delivery bind`.
- **Agents read artifacts across workspaces** An agent reads any of your artifacts by its ID, wherever it lives, and can list another workspace's; it still publishes only in its own workspace, and a version of another workspace's artifact is refused with where it lives. A missing artifact says "no artifact" instead of "file does not exist".
- **Start an artifact companion** The companion receives the pinned version and selection at startup. Its message box opens empty, and you can return to it from the artifact.
- **Work beside an artifact** Open Agent companion from the reader, inspect structured documents by type, or edit the latest source and save a new version.

- **Versioned artifacts** Track a plan or a report from a message, a file or an agent; each update is a version you can compare with the last.
- **Found from anywhere** A card in the conversation, a count in the chat header, ⌘K across every workspace, and All workspaces in the Artifacts panel.
- **Track the file an agent names** Right-click a Markdown file named in a message and choose Track as artifact: it stays in sync with the file.
- **Beside a chat in its own window** In a chat moved to its own window, an artifact's Open or Compare shows it beside the chat in that window; Esc closes it, Open in main window moves it.
- **One artifact per topic** An agent merges overlapping artifacts into one and retires the old ones, instead of leaving pointer stubs; the chat says "Merged 3 artifacts into Status" with Undo. Retired artifacts keep every version, hide behind Show retired, and say what replaced them, with Restore. An agent retires only what agents published; deleting stays yours.
- **Artifacts use the room** One title, the kind named once in the toolbar, a smaller header with author, date, version and reading time on one line, and a text column that takes the room there is. The outline shows from 900 px of reader, else On this page; nothing scrolls sideways down to 360 px.

### Voice

- **Hold Right ⌥ to talk** Hold it and speak, tap it twice to keep listening, once to stop. Pick another key in Settings → Voice.
- **Pauses are fine** What you said before a pause stays in the message box, and ⌘↵ waits for your last words before sending.

### Phone

- **A notification opens the right conversation** Tapping a notification while another conversation is open replaces it at once, and a reply goes to the conversation on screen.
- **Notification settings stay as you set them** The phone hands its notification subscription to your computer once when it opens, not at every sign-in renewal, and never restates your kinds or quiet hours.
- **Sheets start on Cancel** An action or confirmation sheet opens with Cancel focused, not its first action, and closing it returns the keyboard to what opened it.
- **Your conversations on your phone** Pair a phone by QR code over Tailscale to follow and answer your conversations, and follow a command's output live.
- **Notifications** Your phone tells you when an agent asks a question, waits for approval or fails, even with Lazybox closed. Choose the kinds and quiet hours.
- **Answer from the Inbox** Allow, deny or answer a question from its row, with a few seconds to undo; swipe for more.
- **An iPhone app, in progress** A native app pairs like the phone page and shows the same Inbox, live conversations, Allow, Deny and answers, and Send now. It is not on the App Store yet: you can build it onto your own iPhone from source (apps/mobile).
- **Pairing offers what the phone can do** Pairing no longer offers Start conversations, which the phone has no screen for yet; a phone already paired with it keeps it.

### Extensions

- **An unchanged message is never sent** Editing a delivered message removes what came after it. If the text has not changed, Lazybox sends nothing and says so. The Enter that accepts Japanese, Chinese or Korean text as you type no longer sends the edit.
- **New models without an update** The Model catalog extension keeps model names and prices current between Lazybox releases. It shows the exact address it downloads, and your own prices always win.
- **A conversation keeps the model it started on** When the model catalog changes, resuming or continuing a conversation starts the same model, never one the new catalog names alike. In `/model`, a full model ID you type is used as typed, even if a listed model has that name.
- **Find work beyond the first page** Agent board and Runner Radar can browse older conversations. Cost dashboard includes workspaces beyond the first twenty, Mailbox shows the notifications returned by the Runner, and Release Watch can open individual failed checks. Preview Desk can open the Actions controls for an idle service.
- **Extensions stay beside your work** Opening an extension no longer hides your other panels. Commands you start from one run in its own panel with their progress and result, never take over your terminal, and keep running if you close the panel.
- **Safer Go cache cleanup** Disk Cleanup asks in a dialog that warns about running builds and tests. Opening it from the low-disk alert hides the alert.
- **Clean selected disk items** Disk Cleanup can open a fresh interactive scan on the Runner. Select the items to remove, confirm, and see what the cleaner actually removed.
- **Keep workflow evidence and sources visible** Archive reviews and Clone Me can recover the initiating prompt after large tool output. Handoff Brief identifies unavailable or incomplete sources, and Workspace Bootstrap lists stopped setup scripts under Needs attention.

- **Browse every extension in one catalog** Open Extensions to see installed and available plugins, preview their interfaces, review access, and open an enabled panel.

- **Panels you add** An extension is a panel you write in HTML, JavaScript and CSS. It runs in a sandbox and does only what you allow, which Lazybox shows you in words first; the Agent board and the Cost dashboard are examples.
- **Hooks for pull requests** pr.opened, pr.checks-passed, pr.approved and pr.merged join the events your hooks can react to.
- **A cost dashboard you read at a glance** The Cost dashboard example shows a period's spend against the one before, tokens and the cache hit rate, a chart per day stacked by model, and where it went by model, workspace and conversation. Extensions read hourly usage with lazybox.usage.read({series: true}).

### Runner reliability

- **A dropped connection no longer stops a command** The Runner asks a command's host again before stopping it. A command whose host died meanwhile says its outcome is unknown, not that its cleanup is unconfirmed.
- **No red flashes while the Runner is busy** A conversation's refresh that is slow or cancelled while reconnecting no longer flashes a red error; only refreshes that keep failing for 15 seconds say so, in words. The Runner's own "context deadline exceeded" and "context canceled" are never shown raw.
- **A restart no longer reports a running command as cancelled** If the Runner restarts while an agent waits for a command, the agent is never told the command was cancelled because of the restart.
- **A command adopted by another Runner stays there** When a second Runner takes over a command, the first is always told before its connection ends, instead of sometimes reconnecting and taking the command back. Session hosts started by an earlier release keep the old behaviour until they are next started.
- **A command stays with the Runner that took it over** When a new Runner takes over a running command or agent, the previous one is always told and lets go, instead of sometimes taking it for lost and taking it back.
- **Gentler reconnecting** While the Runner is away, live conversations and command output try again after about a second, then less often, up to every 30 seconds, so windows do not all knock at once; once it answers, the next drop starts again at a second.
- **Slow Runners have their own status** Lazybox retries a late Runner response or history refresh and reconnects automatically.
- **Agents outlive the Runner** Restarting or updating the Runner leaves agents, commands and terminals running; the new Runner picks them back up within seconds, and an approval that was waiting stays waiting.
- **Back after your Mac restarts** A conversation whose agent was running keeps its checkpoints, commands and queued messages, and resumes the agent's own session with your next message.
- **Said plainly when something is off** No network, a Runner on another version than the app, an update that did not finish: one sentence each, with the fix.
- **Owner uncertain, settled** A workspace or conversation a previous Lazybox left with agents or commands it can't confirm stopped no longer blocks new conversations and deleting with no way out. Lazybox checks each recorded process by its ID and start time and clears what is gone by itself, which after your Mac restarts is everything. Otherwise Delete, New conversation, the workspace's page and the conversation show which agent or command, its PID and command line, and whether it runs, with Stop them and continue, or They're already stopped, continue.
- **A stray line no longer cuts an agent off** An agent that prints a line that is not a message keeps working, Resume and restarts re-attach it, and closing it stops it; the line is kept with the agent's diagnostics.
- **Commands keep running when their connection drops** A command whose connection to the Runner breaks is picked back up with its output, instead of being marked done while it runs and stopped at the next restart.
- **How a command ended is always recorded** A command whose output fills its log still records its exit, and the next Runner still finds it.
- **Stop reaches a lazybox run across a restart** Stop or Move to background asked just before the Runner restarts still reaches the run.
- **A stopped command never lingers** A command stopped while nothing read its output ends, and its host goes away.
- **Slow hooks no longer block every hook** Four slow hooks used to make every later hook be skipped until the Runner restarted; each now frees its slot when it finishes.
- **One terminal per open** Opening a terminal twice at once starts one shell, and once that shell exits the same request opens a new one.
- **Reconnecting keeps the conversation live** When Resume reconnects to an agent the Runner lost track of, an open conversation follows it from where it was, where it used to stop updating as if the conversation had ended.
- **Long conversations keep taking messages** A conversation no longer stops accepting messages, stops and approvals after 4,096 of them, and a full message queue no longer holds up an approval or a stop.
- **Approvals that no one waits on clear** An approval a Codex sub-agent or an ACP agent stopped waiting on when its turn ended disappears instead of staying forever, and does not come back after the Runner restarts. An approval you answered before a restart is not offered again, and clears.
- **An answer that did not reach the agent can be given again** If your answer to an approval could not be sent, the approval stays open and you can answer it again.
- **A refused message is not a dead end** When the agent refuses a message outright, the conversation shows the error and your next message continues it; only a message whose delivery is unknown asks you to check first.
- **No more stuck "working" after a crash** A Runner that stopped just as a turn ended, or just after sending an ACP agent your message, no longer leaves the conversation working forever.

- **A revoke command that works for every key** When lazybox remote rm cannot revoke this computer's key on the other one, the command it gives (`lazybox link owners revoke -- KEY`) works for a key that begins with a dash too.
- **A Runner in Kubernetes** `lazybox remote add-kubernetes` reaches a Runner deployed in a cluster through `kubectl exec`, with the same owner handshake and pinned key as SSH; the desktop finds it like any remote Runner.

### Security

- **Text after -- stays text** In every lazybox command, each word after `--` is an argument even when it looks like an option: `lazybox send review -- try -runner=x` sends that text and never switches the Runner, and `lazybox review verify … -- go test -run X` keeps the command's own options.
- **Ask asks for every command** With Ask, Claude asks before each Monitor and PowerShell command too, not only Bash, so a saved rule or Claude's own read-only judgement cannot run one unasked, and neither offers "every request" as an always-allow.
- **Ask never runs without its rules** If Claude did not apply Lazybox's own approval settings, a conversation in Ask stops and says what did not load instead of running commands unasked. When Claude rejected only your own settings files, or in other modes, its warning shows in the conversation, naming the file, and the agent goes on.
- **Always allowed lists what still applies** An earlier "every Monitor request" that Claude no longer honours leaves the session menu instead of showing as allowed.
- **No credential in the address bar** The browser build takes the Runner's credential out of the address bar and history as soon as it reads it.
- **On this Mac only** The Runner answers only on loopback, to a credential in a file only you can read.
- **Updates are signed** An update installs only when it matches the key built into your copy of Lazybox; anything else is refused before anything changes.
- **GitHub text is information** An issue's text reaches the agent quoted as content from GitHub, not as instructions to follow.
- **An orchestrator never answers for you** It never approves, passes a gate or accepts a task, and its agents never get more permission than it has.
- **Feedback without secrets** A feedback report removes tokens, keys, passwords and e-mail addresses, and shows your home folder as ~.
- **The agent's browser never shows it your password** A password you type during Take over is hidden from the agent's page snapshots and masked in its screenshots, including one a "show password" button turned into text.
- **A redirect asks before it leaves** When a page the agent opened redirects to another site, you are asked before that site receives anything; decline and the page stays where it was.
- **Every way of signing in asks** Submitting a sign-in form you filled asks you first however the agent would send it: a button, Enter, Space, the keypad's Enter, or a script on the page, even one that sends it a moment later.
- **Only the sites you choose become the agent's** While you hold the browser, a page that moves itself to another site does not let the agent use it without asking, and reopening the browser asks again for a site no longer allowed.
- **Disguised local addresses are refused** Addresses such as localhost., 2130706433, 0x7f000001, 127.1 or an IPv4 address written as IPv6 are judged as the address they name, so the agent's browser cannot reach this computer or the cloud metadata service through them.
- **Allow exactly what is asked** When Codex asks for the network or a folder outside its sandbox, the card names it and Allow grants just that, for the turn or the conversation. What you always allow in a Claude conversation outlives its agent; the session menu lists it, and × removes it.
- **A phone starts conversations your way** A phone allowed to start conversations picks only the model and its effort: it cannot leave plan-by-default, change the behavior profile or rotate onto other accounts.
- **Your API key goes only to Anthropic** With an API key saved, an ANTHROPIC_BASE_URL or similar endpoint inherited by the Runner no longer receives it.
- **Nobody on your tailnet can block pairing** Pairing attempts are limited per pairing code and sign-in challenges per phone, no longer shared by everyone, and the phone gateway answers only on this computer and its tailnet name.
- **Notifications go only to push services** The notification sender also refuses benchmarking and "this network" addresses, and IPv6 addresses that carry an IPv4 one.
- **What agents can and cannot reach** SECURITY.md now says plainly that an agent's narrower credential prevents accidents, not an agent that misbehaves on purpose, and describes the fix.
- **Your terminal command, allowed by you** A custom "Open in Terminal" command is kept by the app, not the page: Save in Settings → Agents & workspaces shows the exact line in a macOS confirmation, and only a line you allowed ever runs. A command saved by an earlier version waits in Settings for you to save it once more.
- **Each window asks only for its own** Links and media open only from Lazybox's own windows; setting up the service and removing an older Lazybox only from the setup window; feedback and linking the command only from Settings.
- **Web pages cannot reach this Mac through their icons** A Web panel's icon is never fetched from this Mac or your local network, whatever its address resolves or redirects to, IPv6 included.
- **A tighter page policy** Lazybox's windows frame only extension panels, and no link base or form can send a page elsewhere.
- **A large attachment no longer stops Claude** The Claude worker takes the largest message Lazybox accepts, images included; anything larger fails that one message with the reason, and an unreadable line is set aside instead of ending the conversation's agent.
- **No leftovers from sounds and terminals** Notification sounds and terminals that keep running are waited for, so none lingers as a zombie, and a terminal can keep writing its messages after Lazybox stops watching them.
- **Add a computer finishes** Adding a computer no longer hangs when the lazybox command writes a long diagnostic.
