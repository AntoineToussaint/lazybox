# Work in the chat

The chat replaces the agent's own terminal interface, so everything you would
do there — answer, approve, steer, stop — is here, plus a clearer view of what
it did.

If session details repeatedly time out, **Retrying…** appears in the header.
Lazybox keeps the last known details and refreshes them automatically.
An incoming approval or question triggers an immediate refresh, even while
retries are spaced out. In a standalone window, **Commands & output** reports
its own delays so you can still answer requests. A failed send still shows
its own error.

While a new conversation starts, choose **Start in background** to keep
working in this window. When the agent is ready, choose **Open conversation**
in the notification. Your current view stays in place until you open it.

If a saved tab points to a conversation removed while the window was closed,
Lazybox closes the empty tab and selects its neighbor once the Runner confirms
the conversation and its history are missing. A slow connection alone leaves
the tab open.

- [Are we done?](#are-we-done)
- [Send, steer and stop](#send-steer-and-stop)
- [Hand off to another conversation](#hand-off-to-another-conversation)
- [Have another agent review the work](#have-another-agent-review-the-work)
- [Answer questions and approvals](#answer-questions-and-approvals)
- [Follow what it does](#follow-what-it-does)
- [Sub-agents and background commands](#sub-agents-and-background-commands)
- [What it costs](#what-it-costs)
- [Reuse your prompts and snippets](#reuse-your-prompts-and-snippets)
- [Peek without leaving the page](#peek-without-leaving-the-page)

## Are we done?

The coding chat header shows the status and completed step count. When some steps are complete, expand the checklist and select **Remaining only** to focus on open steps. Wide panels also show the next action. Open the status to see the next action and the **Definition of done** in any panel. For example, **Needs you · 1/4 · Rebuild Codefly** means one outcome is complete and you have a manual step. A finished turn or successful command alone cannot complete the checklist.

Running conversations have a tinted row and a ring with a solid center in the sidebar. In **Agents**, choose **Running** to see only conversations doing work across workspaces, including those with a running sub-agent. The list updates as agents start and finish. Agents starts in **All** so you can see running conversations alongside requests and results. It remembers your choice of **Inbox**, **Running**, or **All** across reloads. Opening Inbox from the header is temporary. Folded groups still count toward the review total. Choose **Running** again to turn it off, or press Escape in **Agents** to clear all filters.

In **Agents**, choose **Unfinished** to find conversations where a turn ended with open checklist steps. Reading a reply clears its unread dot and keeps the open count visible. **3 open · 1 for you** means one of those three is yours. The Runner counts ordinary steps across conversation resumes. Open the chat for tracked pull requests, which require current GitHub evidence. An older Runner omits this filter.

When the agent is idle and its current checklist still has work for it, choose **Continue** beside the count (the play icon in narrow chats), or open the status and choose **Continue remaining work**. The expanded view shows one segment per step for lists up to 12 steps. Green marks completed steps and amber marks blockers or your part. This sends a follow-up asking the agent to finish authorized steps and verify the results. It leaves your decisions and permissions unchanged. The action stays hidden while a draft, approval request or running command needs attention.

Lazybox asks the agent to maintain a versioned **Definition of done** TODO list for this conversation. Ordinary checkmarks are reported by the agent or edited by you. A step starting with `You:` calls out your part. Exact rows such as `Merge org/cli#1473` and `Checks pass on org/cli#1473` follow the workspace’s tracked GitHub status. Ready to merge still leaves the merge open. A checks goal stays **Waiting** during CI, **Blocked** on failure and **Unconfirmed** without results, even if the PR has merged. These steps grant no permissions.

**Continue until done** starts enabled for new Full Access coding tasks. The task form remembers when you turn it off. Plan mode and Check in first keep their checkpoints. After each completed turn the Runner checks the Definition of done. If it is missing or predates your latest request, the Runner asks the agent to create or refresh it. These reminders count toward the same limit as other automatic turns. Open the status to turn continuation on or off for one conversation. Closing the window leaves it running. **Stop automatic continuation** prevents more checklist turns. Interrupt the agent to stop current work too.

The Runner asks the agent to finish independent work first. When only reported blockers remain, it asks the agent to investigate them again and update the checklist. Waiting on an agent-reported blocker requires a newer checklist with evidence of what the agent tried. The Runner can check that evidence was recorded. It cannot prove that every alternative was exhausted.

Each request can use up to six extra turns on your account. Two attempts without another completed outcome or new evidence pause it. A first failure and a later pass on a registered check count. Repeating that failure or editing the wording earns no extra turns. **Resume until done** starts a new allowance. The setting and pause reason survive Runner restarts.

Choose **Supervise workspace** from the workspace menu to include future coding conversations, even with approvals. Existing permissions still apply. You can include the sole eligible conversation in the dialog or enable individual conversations from their status. Old chats stay dormant. Use **Agents → supervised** to see waits and next actions. The Runner rotates through eligible conversations, allowing one automatic writer per workspace and two concurrent automatic turns across the Runner. Supervised workspaces share a rolling allowance of 24 checklist turns per hour. Work resumes as capacity returns. **Pause supervision** blocks new checklist turns across the workspace. Removing supervision leaves separately enabled continuation in place.

**Archive when finished** is optional. The Runner waits for completed checklists and closed sessions. Stopped or unfinished work prevents automatic archive. It never ends a session or authorizes a merge.

Questions, queued messages, typical commands and subagents hold continuation. A plain background `lazybox items wait NUMBER --head FULL_SHA` lets independent work proceed. The Runner can verify its result without a chat message when tracking and the checklist agree. Shell scripts and merge commands retain ordinary completion messages.

Ordinary checkmarks are self-reported. For tracked outcomes, the Runner checks the named repository and PR against the workspace branch and commit. Merged PRs retain their final revision when the checkout moves. An explicit checklist head can track another branch without authorizing repairs here. It can restore missing tracking. Pending or unavailable results leave the step open while independent work continues. When only missing evidence blocks progress, the Runner retries after one, two and four minutes, then pauses. Check GitHub access, the PR number and the pushed revision before choosing **Resume until done**. Running checks continue to be watched without using these retries. Failed checks on an open PR can prompt authorized repairs. A merge step never grants permission to merge. A merged PR alone cannot prove checks passed.

**Done** requires completed steps, no pending input or active work and a passing verdict on current files if a delivery contract applies. Until a checklist exists, the strip uses available conversation and delivery information. **Unconfirmed** means Lazybox lacks evidence. If you send a follow-up after all seven tasks are complete, for example, the count stays **7/7**. The strip shows **Unconfirmed** once work stops until the agent updates the checklist for your latest request.

## Send, steer and stop

A highlighted border shows when the composer has focus. Once you send,
you can type the next draft immediately. The sent prompt becomes available
for recall when the Runner confirms delivery. The activity bar above the
composer shows the current turn. When the turn ends, delayed tool replies
cannot restart its timer. A running sub-agent or background command still
appears separately. Reduce motion in Settings → Appearance
or your system settings to skip the transitions.
On narrow screens, the waveform button starts **Talk**. The microphone
beside it dictates text into your draft.

- By default, `Enter` sends and `Shift+Enter` starts a new line. To send with
  `Shift+Enter`, assign it to **Send message** in **Settings → Shortcuts**. A message sent
  while the agent works is **queued** and delivered when the turn ends. Queued messages wait
  above the message box (*Queued — Claude is busy (Running a command · 5m)*),
  each with **Send now**, which stops the agent's current step and sends yours
  next in one click (its tooltip names the step it stops), and, for
  Claude and Codex, **Steer**, which hands it to the running turn without
  stopping it: the agent reads it after the step it is on, as when you type
  into its own terminal mid-turn. After the Runner reconnects, Steer uses the
  active turn recorded in the conversation journal. Steer or Stop right after a
  message is sent, before the agent has started its turn, waits for that turn
  and reaches it as soon as it starts; if the turn ends first, a steered message
  is sent as the next one. **Request delegation** asks the running agent to
  delegate that queued message and continue its current task. It appears for
  your messages when the agent supports both steering and sub-agents. An agent that cannot take a message
  mid-turn (an ACP agent, or a Claude agent an older Lazybox started) has no
  Steer, and the strip says so. After Send
  now the conversation shows one quiet line, *Stopped to send your message*,
  and your message goes as soon as the step stops, the other queued messages
  in order after it.
  **Edit**, in the message's row of buttons right before Send now, pauses
  delivery before the editor opens below the message. The message keeps its place
  and attachments, even if the current turn ends. **Save** releases the
  revised message. **Cancel edit** releases the original. Edit also works
  while a Send now waits for the step to stop: the edit takes over, and the
  message waits until you save or cancel. If you reload the
  tab while editing, choose **Resume edit** to continue.

  A queued message is in one place at a time: above the message box while it
  waits, then in the conversation where the agent got it, starting its own
  turn after the one it waited for (and after *Stopped to send your
  message*), or, steered, inside the running turn, marked *You · steered*.
- **Background command results** can wait in the Runner queue while the agent is busy. The composer hides these automatic notices and excludes them from its queue count.
- **Steer from the keyboard:** `⌘↵` (`Ctrl+Enter` on Windows and Linux) adds your draft to the running turn when the agent supports steering. With an empty composer it steers the oldest queued message. For agents without steering, the shortcut uses **Send now**. You can explicitly interrupt a capable agent using the queued message’s **Send now** button. While idle, the shortcut sends the draft.
- **Dictate** instead of typing: hold `Right ⌥` (or `⌥Space`) and speak, or click the
  microphone in the message box — see [Voice](voice.md).
- **Attach** files with the paperclip, by dropping them on the chat, or by
  pasting a screenshot. Up to four files, 20 MiB per message. Each file is a
  box above the message: an image as its thumbnail, a PDF with its first page
  and page count, any other file by name and size. A PDF's page is drawn in
  the Lazybox window; one that is damaged, needs a password or takes too long
  keeps its icon, and is still sent. Sent PDFs show their first page and
  page count too, except on a paired phone. Hover a box (or Tab to it) to
  preview it; click it, or press Enter, to open it. Delete or Backspace
  removes the focused box, ⌥← and ⌥→ (or a drag) reorder them, and × removes
  one too. On a phone, tap a box to open it. A file over a limit stays out as
  a red box that says why (*Too large: 25 MiB of 20*); dismiss it with × or
  Delete.
- **Paste a big chunk of text** — more than 800 characters, or more than 12
  lines — and it becomes a box instead of filling the message: *Pasted text ·
  142 lines*, its first line as the title (*Pasted Python* when it is clearly
  code). Hover it to scroll through a syntax-highlighted preview. Supported
  shell heredocs also highlight the interpreter code inside them, such as
  Python. Move the pointer into the preview to scroll through long code, or
  press Esc to dismiss it. Click the box to read or edit it. ⌘Z right
  after the paste, or the box's ⋯ → **Insert inline**, puts the text in the
  message instead. A pasted box counts as one of the four files, and it is
  kept with your draft if the window reloads. Large pasted boxes use the local
  attachment store and can still be edited after reloading.
- **Undo a draft action** with ⌘Z (Ctrl+Z on Windows or Linux). Adding,
  removing, editing or moving attachments shares the same order as typing.
  If you paste a picture and type a caption, undo once for the caption and
  again for the picture. Redo with ⌘⇧Z or Ctrl+Shift+Z. Ctrl+Y also works.
  Attachment history stays in this window and clears on send or reload.
- **Paste a copied terminal prompt** and its theme's icons (Powerline
  separators, Nerd Font folder and git icons, which other fonts draw as empty
  boxes) are left out: `▯ alex ▯ ~/projects ▯ make test` pastes as
  `alex ~/projects make test`. Only icons that stand alone between spaces go;
  one inside quotes or brackets, as a prompt's configuration writes them,
  stays, and so do indentation and every other character.
- **Paste a link** to a public web page and it gets a card above the message;
  the link itself stays in the text. GitHub cards show the repository name
  and, for a pull request or issue, its number. Lazybox reads these details
  from the URL without contacting GitHub. Choose **Show preview** for the page's
  title and its own sharing image, or the site's icon when it has none. Lazybox
  contacts the site only when you choose it, not when you paste, because
  opening some links (a one-time sign-in or invitation) uses them up. The
  preview is loaded by your Runner, without your browser's cookies and without
  running the page's scripts, so a page you must sign in to may only show its
  sign-in page. Addresses on your computer or a private network have no
  preview. × removes the card and keeps the link. Cards are not attachments:
  they don't count toward the four files and aren't sent. The last three pasted
  links are shown. Each conversation keeps its own while you visit another;
  reloading the window clears the cards.
- Attached files, including screenshots, are saved with the draft on this device.
  The composer remembers their names immediately. Binary files and large pasted
  boxes finish saving in the background. Reconnecting or returning a detached
  chat waits for queued attachment changes and draft metadata to finish saving. Closing or reloading the window before
  that write finishes can leave a name without its contents. The composer lists
  each missing file so you can reattach or remove it before sending.

- **Every agent gets your attachments**, Claude, Codex and ACP agents alike,
  after your text and in the order of the boxes: an image as an image (when
  the agent sees images), text (a pasted box, a source file, up to 256 KiB)
  as its text, and anything else (a PDF, an archive, longer text) as a file
  the agent opens itself. The sent message shows the same boxes; hover one
  to see how the agent got it.
- **Interrupt** (in the live bar at the bottom) stops the running turn and asks the provider to stop its active sub-agents, including nested ones. Lazybox reports any child it could not stop. An
  interrupt is never treated as an error: send your next message and the agent
  carries on.
- **Permission** can change mid-conversation from the session menu (⋯):
  Ask for approval, Read only or YOLO.
- **Model** too: the session menu and `/model` list the provider's models by
  name, the id after it, with the current one marked — Claude's current models
  and whatever else Claude Code lists, or the models Codex lists for your
  subscription — and the model name in the chat header opens the same picker.
  Choosing the current model does nothing. The switch is live and applies from
  the next turn: the current turn can finish on its original model. To use the new model immediately, choose
  **Stop and retry** when offered. This resends the running prompt and its attachments
  before queued messages. If the provider refuses a deferred model or reasoning effort,
  your prompt stays queued. Select a working model or effort in the composer to send it.
  Work already performed by the interrupted turn stays in place. An agent that an
  older Lazybox started cannot switch live: one card asks to restart it, and the
  conversation continues (**Restart now**, or **Restart after this turn**).
- **End session** stops the agent but keeps the conversation; sending a new
  message resumes it. **Delete conversation…** removes it.

If the agent couldn’t start, open **Show details** for setup guidance.
**Retry connection** uses the saved account and permissions when the provider
can resume. A failed retry shows the Runner’s error. Older attempts may have
only a generic startup failure on record.

If the saved account needs attention, **Continue with context…** lets you
choose a working account. Confirming sends the conversation, tool results,
queued messages and your draft to a new chat in the same workspace.

In a workspace coding chat, **Recover as draft…** lets you choose an account
and open a new chat with **Ask for approval**. Nothing is sent automatically. Review the draft and add
your next instruction before sending it. It keeps the opening question and
recent exchanges when history is long. Attachments, tool records, queued
messages and unsent edits stay behind. The original chat stays available.
Resolve any process ownership warning first.

Recognized GPT model IDs use the same hyphenated name in conversation lists,
the header, the composer, switch confirmations, and the model picker. The header and composer show
the configured reasoning effort when it is known. During a pending switch, the header shows the
running model and the composer shows the selection for the next turn.
The composer shows the model picker before the first message and shows the
context percentage when the provider reports it. **Dictate** sits beside
**Send**. Double-click a tool row or live command output to expand or collapse it. A tool call
with no result when its turn ends shows that its result was never reported.
A result that arrives later updates the same row.

Agent replies show a timestamp on hover or keyboard focus. On touch, tap the
timestamp to see the exact date and time. Date dividers stay visible, and
**Settings → Chat → Always show timestamps** keeps reply times in view.
Command history shows when each run started. Select a run to inspect its exact
time in the output toolbar.

## Try structured memory

Enable **Structured memory** in **Settings → Developer Mode** and save.
Turning off Developer Mode pauses matching and resets the index. Your choice
of memory mode is saved for when you turn it back on.

In **Settings → Agents & workspaces → Conversations**, choose **Structured
memory (experimental)** and save. It starts **Off**. Changes apply to the next message
sent to Claude or Codex in open and new coding conversations. Switching
**Off** stops matching and starts a fresh index when you turn it back on.
It cannot retract excerpts already sent or remove earlier chat entries.

- **Preview only** shows a local match in the chat without adding it to the
  provider request.
- **Recall** also gives the agent the matching task’s first request, latest
  request and an excerpt from the last answer. Expand the line above your
  message to check exactly what matched.
- **Task sessions** keeps one chat and lets you switch between native
  histories on the same Claude or Codex account. See the example below.
- **Automatic task sessions** also infers names for short instructions.
  This experimental choice applies to all eligible chats on the Runner.

For Preview only and Recall, try asking about “runner restart”, then “sidebar colors”, then “back to runner
restart”. Let each answer finish. The Runner compares words and paths locally.
Ties, weak matches and the most recent task add nothing. A match can be wrong
or stale. Check the current files before acting on an old result.

Preview and Recall skip requests beginning with “Compare” or “Please compare”
so a comparison does not replace the answer for a task it mentions.
Acknowledgments such as “Yes, continue” do not consume a slot.

The Preview and Recall index holds up to 32 tasks in one live execution. It skips requests over
1,024 bytes, slash commands, attachments and suspected secrets. The answer
excerpt uses the last 512 bytes at most. Filtering cannot detect every
secret. A restart or new execution starts a fresh index. Matched excerpts in
either mode remain in the conversation history and are visible to anyone
who can read it, including authorized remote clients. This does not share
memory across conversations or change provider history, access or approvals.

### Switch between task sessions

Choose **Task sessions** and save. Send each example as a separate message.
Wait for the answer before moving on.

```text
Task: runner restart
Find where we recover the journal.
```

```text
Task: sidebar colors
Which styles control selection?
```

```text
Back to runner restart, what did you find?
```

The first name labels the current native session, including its existing
history. A different name starts a new one. Reuse the exact first line to
resume that task. Names ignore case and are limited to 96 bytes. Pick
descriptive names without sensitive data. The name and your message go to
the provider. The chat shows when a session starts or resumes.

Use “Back to” followed by the exact name, ignoring case. Separate any
instructions with a comma, colon, semicolon or newline. An unknown name
stays in the current task. For names containing punctuation, repeat the
**Task:** line. New and resumed sessions load the current shared briefing
and workflow. A conversation created before Lazybox recorded the briefing
boundary needs a fresh conversation to switch tasks.
Other messages stay with the current task. This mode adds no recall packet.
Switches reopen provider processes and can take longer than a normal turn.
Finish running commands and subagents before switching. If a switch fails,
check the chat before retrying.

The tasks share files, conversation permissions, provider configuration
and any provider-managed project memory. Treat previous test results as
historical. This is a context experiment, not an access boundary. One
execution can name up to 32 sessions. The private list of parked sessions survives a
Runner restart when the Runner reattaches to the same live host, execution
and account. Switching between session modes, turning Off, changing accounts
or starting a new execution clears access to parked sessions. Earlier chat
entries remain visible. The provider must still have the history to resume.

### Try automatic task sessions

Start a fresh coding chat and send these messages one at a time, waiting for
each answer. Try **Investigate runner restart**, **Update sidebar colors**,
then **Inspect runner restart**. The first two name separate histories. The
third resumes the first. “Yes, continue” stays in the current history.

The local rule recognizes inspect, investigate, debug, fix, update, implement,
review, refactor and explain followed by two to five distinct keywords.
It ignores an initial “please” and “the” before the subject. An exact subject
returns to a task. Short questions such as “Which tests cover parser migration?”
and instructions like “Inspect colors in the sidebar” can return to an existing
task. Those forms never create tasks. A new subject with no shared keywords
starts a task. Partial
overlap, attachments, multiline requests, suspected secrets and messages with
extra Runner context skip inference. Short unrelated phrases can still split
one task, and paraphrases can miss. Use **Task:** to make a choice explicit.

After the first choice, use the menu above the composer to put a recent task
name into your draft. Review it before sending. Names come from chat history,
so a name shown after a reset can start fresh. Expand the switch count to
inspect automatic choices and the latest provider-reported context usage.
The time in milliseconds measures the last successful switch, including
provider startup and closing the old session. It excludes model response time.
The count starts over when a new first task is named.

### Evaluate task routing

Open **Memory dashboard** above the composer after naming a task. It shows
up to 64 recent visits. Each row covers the time from naming, starting or
resuming a task until the next switch. Mean switch time excludes the initial
name and visits without timing data. Context is the last reported token
count for that visit. The bars compare snapshots, so they cannot tell you
how many tokens a different mode would have used or billed.

Rate automatic choices **Correct** or **Wrong task** to tally mistakes in
the current view. Ratings disappear when the picker unmounts or the page
reloads. A message that stayed put produces no new visit, so count missed
switches separately. Use explicit names for work with overlapping terms.

The **test-memory-offline** log compares all five modes on two cohorts of 30 coding
tasks in mixed and oldest-first order. Each run has 180 synthetic messages
and includes returns after 58 intervening messages. The labelled control
adds explicit task names. Compare mixed histories, missed returns, opens,
wrong matches and simulated transcript bytes together. The replay exercises
the local rules and excludes model answers beyond fixed stand-ins, tools,
billing and network latency.

### Share a task across workspace chats

In a workspace coding chat using either task session mode, name a task.
Choose **Task memory** above the composer. Write a short note with the goal,
decisions, evidence and next step. You can start from the latest reply.
Review the title and text before choosing **Publish to workspace**. Up to
4,000 characters go into a versioned Markdown note under **Artifacts**.
People and agents with artifact access can read the note and earlier versions.
Remove secrets first. Switching Off leaves published notes in Artifacts.

Open another coding chat in that workspace on the same Runner, including
from an authorized remote desktop client. Choose **Task memory**, select
the note and read the revision. **Add saved version to draft** appends
that revision as historical context. Check the draft before sending.
No native provider session or permission travels with it. A reader keeps
the revision they opened even after someone publishes an update. A stale
edit cannot overwrite a newer revision. Close and reopen to reload.
Use **Artifacts** to compare versions or retire a note.

### Run and check the experiment from a Lazybox checkout

In the feature workspace, review and approve the changed workspace scripts.
In **Actions**, start **start-test-runner**. Once the test Runner is listening,
start **open-test-desktop**. These use the current checkout and the test bench
described in [Running](../../RUNNING.md). Dev and Working keep their own state.
Use a disposable workspace and a read-only profile for checks. Stop both
actions when finished. The bench retains local history between runs.

- **test-memory-offline** runs the offline checks for routing, settings, reattachment
  and two-client sharing. It uses stand-in providers and browser fixtures.
- For the live test, use the repository target `make test-real-task-sessions`.
  It uses existing provider logins and can incur charges for six short turns
  per provider. Set `LAZYBOX_V2_REAL_PROVIDER` to `codex` or `claude` for one.
  The test runs the same marker prompts with Off and Task sessions, detaching
  and reattaching a disposable Runner before the third message. Off
  should remember both markers. In Task sessions the second task should
  see no first marker, and returning should recover only the first marker.
  Compare the recorded per-turn times separately from initial startup.
- To check persistence manually, switch A → B, restart the test Runner
  between turns and return to A after reattachment. Default bench shutdown
  can end owned processes, so use the live QA target for a controlled detach.
  Check the marker.
  Repeat after switching Off and back on. The old parked task must no
  longer resume. For collaboration, publish a disposable note and check
  that another workspace chat can preview it without sending a message.

## Restart from an earlier prompt

To try a prompt again another way, in a Claude or Codex conversation:

- Press `Esc` twice in the empty message box. **Restart from a prompt** lists
  your prompts, newest first; type to filter and choose one.
- Or click **Restart from here…** under one of your earlier prompts.

**Edit and restart here** shows the prompt for you to revise, and asks which
files the restart works on:

- **New workspace from this turn** (the default in a workspace) restores each
  repository as it was at that prompt into worktrees of a separate workspace,
  and starts the revised prompt there. The original conversation keeps
  working. Ignored files are not copied.
- **Use current workspace files** stops what followed the prompt and sends
  your revised prompt in the same workspace. What it replaces stays in
  History.

**Restart with revised prompt** starts it. A prompt you sent while the agent
was working, one with attachments, or an older one Lazybox has no identifier
for cannot be restarted from, and the list says why.

## Navigate conversations from the keyboard

With the workspace sidebar visible, click a sidebar row or the selected
conversation’s transcript. Press **↑** or **↓** to open the previous or next
visible entry. Clicking the page background leaves these shortcuts inactive.
Fold a workspace to skip its conversations. The arrows stop
at the ends of the list. Use **Page Up** and **Page Down** to scroll the
transcript. When the sidebar is hidden, the arrows also scroll the transcript.
The message box keeps its usual editing keys.

**Backspace** asks to delete the selected conversation. Selecting a review
under **Reviews** targets only that review and leaves its author’s conversation
in place. Check the name and press **Enter** to delete or **Esc** to cancel.
The next visible conversation in the same workspace takes focus, or the
previous one if you deleted the last row. Repeat **Backspace**, **Enter**
to keep going. When no conversations remain, focus stays on the empty
workspace so you can move with the arrow keys. A bulk deletion still starts on **Cancel**. Confirmed rows disappear
immediately while the Runner schedules deletion. You can keep working.
If scheduling fails, the row returns and a notification explains why.
While the deletion notification is visible, press **⌘Z** (**Ctrl+Z** on Windows
and Linux) or click **Undo**. This restores the latest deletion, including a
group of conversations or a workspace. Text fields keep their own undo.
After the notification disappears, use **Recently deleted** before the deadline.
Backspace never deletes a workspace or chooses a
conversation hidden inside a folded workspace.

**Delete workspace** skips the file warning for a clean checkout. Repositories with only Git-ignored files appear in a blue notice, even when another repository has changes. Older Runners may skip the Git history check for these repositories. Check for local files such as `.env` before confirming because Git cannot restore them. Uncommitted work, files outside repositories and Git history at risk still trigger a red warning.

The time beside a conversation shows its last activity. It stays visible beside the **⋯** menu when you hover, select a row or move through the list with the keyboard.

**Select several conversations** in the Workspaces sidebar with **Shift-click**
for a range or **Shift+Space** to start with one focused row. Use **Shift+↑/↓**
to extend the range across visible conversations, click to toggle individual
rows, or press **Esc** in the selection to clear it. A workspace with a single
conversation counts as one row. Folding a group drops its hidden rows.
The selection bar appears in the center of the window. If it would cover a native
Browser or Preview page, it moves to the top of the window. You can keep changing
the selection in the sidebar while the bar is open. Shift-clicking a workspace
heading with multiple conversations leaves the range and open chat unchanged.

- **Archive** hides the selected chats from Workspaces and Agents. Find them
  in History and choose **Unarchive** to bring them back. Running conversations
  and chats waiting for your input stay visible.
- **Backspace** on a checked row or **Delete** in the selection bar opens one
  confirmation. Check the names and workspaces. **Undo** restores the group.
- **Send** opens a separate message box with the recipients listed. Remove any
  you want to skip, then confirm the count. Send a message, a saved snippet,
  an agent slash command, **/compact** or **/stop**. Each agent interprets its
  own commands. Commands that open a Lazybox view need an individual chat.
  Closed chats need to be resumed first. If some sends fail, **Retry** targets
  only those without a confirmed delivery.

**End** stops the agent and leaves the conversation visible as Saved.
To tidy a workspace, open its **…** menu and choose **Archive ended conversations…**.
Review the names, remove any you want to keep visible, then confirm. The list
includes ended chats inside a folded workspace. Lazybox checks again before
archiving and skips chats that have resumed.

**Close the other conversations** by asking the agent in the live coding chat you want
to keep. Its latest reply can offer **Close other conversations…**. Open the preview
and use **Keep open** to exclude additional chats. Closing ends selected
agents and stops their background commands, then archives the chats in
History. Saved chats only need archiving. The current conversation, other
workspaces, managed sessions and chats needing process recovery stay out
of the list. Only you can confirm this action. Cancel to leave everything
as it was.

## Hand off to another conversation

The workspace sidebar and chat tabs show an agent icon next to each conversation.
Hover over the sidebar icon for the agent name.

Right-click a message or a selection in a workspace chat and choose **Send to
conversation…**. Choose another conversation in the same workspace and add an
optional note. **Add to draft** opens that conversation and appends the quote,
note, and source link to any existing draft. Review the draft and send it when
ready. The source link in the sent message returns to the quoted message.

If the destination is in its own window, put it back in the workspace first.
[Artifacts](artifacts.md) keep longer-lived context in a versioned document associated with
its workspace.

## Have another agent review the work

**Review** in the conversation's header starts a second agent on the
workspace's changes — committed, uncommitted and untracked, the same review as
**Changes → Review with Codex** — without leaving the chat. So do `/review` in
the message box and `] ] ⇧R` (⌘K *Review this workspace's changes*).

- **Who reviews:** by default the other agent — Codex reviews Claude's work,
  Claude reviews Codex's. The button's tooltip names it (*Review with Codex*).
  Its chevron picks another agent or subscription for this run;
  **Settings → Agents & workspaces → Default reviewer** sets the default:
  the other agent, the same agent in a fresh conversation, or always one agent
  (on a model you choose). When the other agent is not installed or signed in,
  a fresh conversation of the author's agent reviews, and the review says so.
- **A focus:** `/review the retry loop in handler.go` adds what to look at to
  the brief; `/review claude races` names the reviewer too.
- **Watch it:** the review opens as a tab beside the conversation, in the
  same group, without taking you away from your message box. Its tab is
  *Review · Codex*, with a live dot while it works, then *3 findings* (or
  *done*). The conversation shows the review's card, and its findings land in
  the [Review tray](review-agent-work.md#let-another-agent-review-it). The
  review card’s **Open conversation** button brings its tab to the front.
- In a slim panel the button folds into the conversation's ⋯ menu.

## Slash commands

Type `/` at the start of the message box for a menu of what you can run, in
three groups. It filters as you type; `↑`/`↓` choose, `Tab` completes, `Enter`
runs and `Esc` closes it and leaves your text. It works in Vim insert mode too.

Click a command such as `/review` in an agent reply to put it in the message
box. Choose the reviewer or open the review tray. Escape brings your draft
back. Clicking the suggestion alone sends nothing. To review a specific pull
request, use **Review the PR** on its card.

The menu recognizes abbreviations and small typos, including swapped letters.
Moving the pointer selects a suggestion. A stationary pointer leaves the keyboard selection in place.

Type `/revw` and press `Tab` to complete `/review`. Pressing `Enter` on an
unselected typo sends the text as typed. Short searches favor common commands and ones
you use often. For example, `/rei` highlights `/review` even if a rarely used
command starts with those three letters. Likewise, `/rev` can highlight a frequently used
`/review` ahead of a `/rev` snippet. Exact command names and aliases still
follow your choices in Settings → Shortcuts.

- **Lazybox** commands do the real thing and send nothing: `/model <name>`,
  `/permissions ask|read-only|yolo`, `/subscription`, `/compact` (the agent
  summarizes its context; the conversation shows "Compacted context: 156k → 61k
  tokens"), `/clear` (Codex and Claude start with empty context in the same coding
  conversation, removing prior messages from the active timeline and leaving files
  unchanged), `/clean` (an alias when no agent command or snippet uses it),
  `/new` (a separate conversation in this workspace, keeping this one),
  `/cost` and `/context` (the usage popover), `/mcp` (a card with the
  [MCP servers](mcp-servers.md) of a running Claude or Codex conversation:
  their state, tools, reconnect, on/off and sign-in; elsewhere it opens
  Settings → MCP servers), `/review [codex|claude] [focus…]`
  (another agent reviews the workspace's changes; `/review tray` opens the tray),
  `/artifact` (track the agent's last message), `/mission`, `/run` (the last
  command block), `/stop`, `/detail quiet|verbose`, `/rename <title>` and
  `/help`. A command that takes a choice lists it (models, modes) with the
  current one marked. The unfiltered `/model` list puts the current model first
  and the provider default next when available, then sorts the rest by name and version number. Each model appears once. Use `/effort` to choose a supported reasoning level for the current model, or type both in one command, such as `/model luna high`. An unavailable suggestion says why and lets Tab move
  focus away. Enter returns to the normal send flow, which asks before sending
  an unsupported command as text. They are in the command
  palette (`⌘K`) as well, where they leave your draft alone; there `/review`
  is *Open the review tray*. The model name in the chat header and under the
  message box opens the same `/model` choices (`Tab` to it, `Enter`). A
  switch that restarts the agent asks in a card that has the keyboard:
  `Enter` restarts (or restarts after this turn), `Esc` cancels, and the
  message box has the keyboard back. If the provider rejects the model but
  the agent is still running, choose another model before retrying your message.
  Lazybox resolves known model names such as `Fable 5.2` to their provider IDs.
  For a model outside the list, use the full ID from your provider. Runners with
  an approved model-catalog feed also receive names and prices between releases.

  Choose **Sync models** under **Model & context**, in New task, or in a
  conversation’s model menu. Lazybox asks the selected Codex or Claude
  profile for models and reasoning levels without sending a prompt. ACP agents
  supply choices through running conversations. Sync also checks the approved
  HTTPS catalog or, if none is enabled, the [public Lazybox catalog](https://raw.githubusercontent.com/AntoineToussaint/lazybox/main/services/runner/code/internal/runner/modelcatalog/models.json)
  once. Account credentials stay with the agent. A catalog entry alone does
  not grant access. Sync leaves the model you chose unchanged.
- **The agent's own** commands — Claude's built-ins and your project's or your
  own `.claude/commands` — with their descriptions and argument hints. Choosing
  one completes `/name ` for its arguments; `Enter` sends it as the prompt and
  the agent runs it. (Codex's app-server does not list custom prompts.) Where
  Lazybox's command of the same name does nothing for the agent — `/compact`
  for an ACP agent — the agent's own is listed instead.
- **Snippets** by name: choosing one inserts it; those the last one sent chains
  to (`next:`) come first.

A switch of model or permissions, or a compaction, leaves one quiet line in the
conversation rather than a message. Codex compacts its context on its own; its
line says so, with the size before (*Context compacted automatically from 156k
tokens*: Codex does not report the size after). A message that merely starts with a slash
(`/usr/local/bin is missing`) is sent as written; an unknown `/word` asks
"Not a command — send as text?" first, and `Enter` again sends it.

### When two commands share a name

Your team's skill can have the name of a Lazybox command: a `diff` skill and
Lazybox's `/diff`. Both are in the menu. The name runs Lazybox's, and the
other shows how to type it, such as `/agent:diff`; choosing it from the menu
runs it too. Its arguments go to the agent as usual: `/agent:diff main` sends
`/diff main`.

To have the name run your skill instead, open **Settings → Shortcuts** and
find it under **Slash commands**. Each contested name lists who claims it;
pick one, and the page says what the name runs now. Lazybox's stays one
qualifier away (`/lazybox:diff`), and **Reset to default** puts it back.
**Show all names** lists every slash name and its owner. **Assign a key**
beside a name gives it a key after `]]`; the key runs whatever the name runs.
Your choices are kept in `keys.yaml`, under `commands:`.

Where your agent has a built-in command of the name (Claude's `/status`), the
agent runs its built-in, and Lazybox cannot change that: the page lists such
skills under **Names your agent keeps for its own commands**, and you ask for
the skill in words ("use the status skill"). Your own skills and the ones
chosen in Settings → Skills are listed at once; an agent's other commands
appear once a conversation with it has listed them.

In the same section, a shortcut your operating system or browser takes (such
as `Meta+q`, or `Meta+t` in a browser tab) is said under its field. You can
still save it.

## Answer questions and approvals

![An agent's question as numbered option cards, with Other… and Send answer](../images/chat-decisions.webp)

When the agent needs you, the conversation shows a card, the inbox counts it,
and it moves to the top of the **Agents** list under Workspaces. Right-click
any conversation, in any list, for Open beside, Peek, Rename, Pin, Mark as
read, Stop, Archive and Delete.

**Questions** show their options as cards: click, or press `1`–`9`; `↑` `↓`,
`Space` and `Enter` work too. *Other…* lets you answer in your own words.
Several questions are answered together and sent with `⌘↵`. Double-click a
choice of a single-choice question to pick it and send, once every question
is answered.

**Approvals** show exactly what will run: the command (highlighted) and its
folder, or the diff of a file edit, with risk hints such as a recursive
delete, a download piped to a shell, network access, or a path outside the
workspace. For an MCP request, the card names the tool even when the server supplies a description.
Full access and lasting permissions show their effects below the buttons
when the provider supplies those details.

| Answer | Key | What happens |
| --- | --- | --- |
| **Allow once** | `y` | Runs this call only. |
| **Always allow …** | `a` | Allows this kind of call for this conversation or this workspace, at a scope the provider supports. |
| **Deny** | `n` | Optionally tell the agent what to do instead; it receives your reason. |

When Codex asks for **more access** than its sandbox gives (the network, a
folder to read or write), the card names exactly what: **Allow once** grants
it for this turn, **Always allow** for the rest of the conversation, and
nothing beyond what it asked.

When the agent marks a request as one to refuse unless you are sure (Claude's
*default to no*), no single key allows it: its allow rows have no key and show
none, and only `n` (deny) works. Allow it with a click, or `↓` to the row and
`Enter`.

Keys work while the chat has focus, never while you are typing. A card that
appears takes the focus itself, not one of its buttons, so a `Space` or
`Enter` meant for the conversation (to page down, say) never answers it. With
two conversations side by side, a key pressed on the page answers the one you
last clicked or typed in, never both.

What you always allow for a Claude conversation stays with the conversation:
Claude does not ask again after its agent restarts, after Lazybox restarts, or
when you resume the conversation later. The session menu (⋯) lists them under
**Always allowed**; × removes one, and Claude asks again for it from its next
request. What you allow for the whole workspace is saved in the workspace's
`.claude/settings.local.json` instead, where Claude itself keeps it.

With **Ask for approval**, a Claude conversation asks before every command it
runs: Bash, Monitor and PowerShell commands and Lazybox's own command tool,
even one a saved rule or Claude's read-only judgement would let through.
For a command, **Always allow** offers that exact command, or the commands
starting with its first words (never for PowerShell), but never every
request of the tool. An older "every Monitor request" Claude no longer
honours leaves **Always allowed**. If Claude reports that it did not apply
Lazybox's own approval settings, a conversation in Ask stops and says what did
not load rather than run commands without asking; resume it once that is
fixed. When Claude rejected only your own settings files (or the conversation
is not in Ask), its warning shows in the conversation, naming the file, and
the agent goes on.

## Spot important changes

In **Agents → Inbox**, scan pending questions and approvals across connected runners, oldest first, then unread failures, highlighted changes and other unread replies. Choose **Running** to monitor progress or **All** to find earlier work. The header Inbox temporarily leaves your search or Running view. Press Escape to return. Search narrows the list and **Mark visible updates as read** only affects displayed results. You have ten seconds to undo a bulk read. Conversations you open during that time stay read, even if you open them in another window. Use the eye button to preview unread updates without opening chats. **Daily brief** shows today’s unread updates in local time, plus outstanding requests and unread failures from earlier days. Inside Catch up, select **Needs you**, **Failed**, **Highlights** or **Replies** to focus on one group. **All** restores the full queue. Use **J/K** or the arrow keys to preview, **Enter** to open a conversation and **Esc** to return. Previewing leaves the conversation unread. To revisit earlier changes, open the completion status in a coding chat. **Conversation highlights** lists flagged replies in the loaded history, newest first. Select one to jump to its source. **M** marks one result read. Pending questions and approvals stay until resolved.

An agent can end its reply with a short highlighted paragraph. For example, **API added** GET /orders lists open orders. Other labels are **API changed**, **Breaking change**, **Migration required**, **Risk** and **Decision needed**.

Use **Blocker** when work has stopped and the agent has exhausted the steps it can take. The highlight states what prevented progress and what would let it resume. Use **Decision needed** for a choice and **Risk** for a problem that could happen. A running check is an ordinary wait.

> **Blocker** Publishing failed because the registry rejected the release account. Restore its publish permission to retry.

Use **Lesson learned** for a discovery the next agent could reuse when the nearest `AGENTS.md` leaves a step out or explains it poorly. Give the situation, the action and the reason. For example:

> **Lesson learned** When testing sidebar refreshes, count hover requests separately because they fetch line counts for just one workspace.

A blocker, urgent risk or decision takes priority over a lesson. The highlight works even when Lessons is off. With Compound Engineering enabled, open the completion status in the workspace chat and choose **Review lessons** below **Conversation highlights**. This opens the conversation’s Lessons review. Selecting the highlighted reply itself jumps to the original message.

The conversation list shows the label and Agents shows the impact beside it while the line is in the latest message preview. Select the highlight count in Agents to see just those conversations across workspaces. Press Escape to clear the filters. The phone inbox shows highlights for completed replies. Open the conversation for context. The highlight stays in the transcript when a newer message replaces the preview. These are agent reports. They do not verify the change, affect unread status or grant approval.

## Follow what it does

Scroll up to read an earlier turn while the agent works. Scroll down to read later turns in order. The scrollbar covers the whole conversation: its thumb shows where you are in all of it, and dragging it anywhere shows the messages there, however long the conversation is. Lazybox keeps only the messages around you on screen, and sizes the rest from the ones it has shown, so in history you have not visited yet the thumb can shift slightly as messages appear. While you scroll, the messages ahead load a few at a time, and a larger batch follows once the gesture settles. Scroll or drag to the bottom, press End, or click **Jump to latest** to return to the newest reply and follow it. While you hold the mouse button down in the conversation, to select text say, the reply it follows stops scrolling under the pointer; when you let go it catches up.

Long conversations show their latest turns first while earlier history loads in pages.
If an earlier page fails, you can still read incoming replies. Use **Retry** to rebuild
the conversation from the Runner’s journal. Returning to a large conversation may
reload its history to restore the message you were reading.

- **The header** names the conversation and says how it is going. The title
  is a few words the agent gives it when its first turn ends (turn this off in
  Settings → Agents & workspaces → *Name conversations after their first
  turn*), and until then a cut of your first message that never stops inside a
  word. **Double-click** the title (or press `F2` on it, or ⋯ → **Rename…**) to
  name it yourself: your name always wins and is what the sidebar, the Agents
  list, the inbox, tabs, peek and the palette show. A click shows the first
  message whole. The line under it has the status, the branch, the agent and
  model (click to switch), the subscription when you have more than one, then
  the numbers — prompts, background work, context and cost, tool calls — with
  their words in the tooltips. In a narrow panel what does not fit moves, whole,
  into **⋯**.
- **Tool calls are one line each** — *Read src/a.ts*, *Ran npm test*, *Edited
  3 files +12 −4* — expandable in place to the command, its output, or the diff.
  How much you see is your choice: [Activity detail](activity-detail.md).
- **Edits** show their first changed lines without a click.
- **The plan** (Claude's to-do list, Codex's plan) is a live checklist in the
  conversation; older plans fold to one line.
- **Thinking** is one quiet line: *Thinking…*, then *Thought for 4s*.
- **The live bar** at the bottom of a running conversation says what is
  happening now, in words, with the command and the folder it runs in, the last
  lines of its output, and the right stop button (**Stop command** for a
  command Lazybox runs, otherwise **Interrupt**). During a turn, the bar
  reserves space for the latest three lines so automatic updates keep the
  conversation steady. Scroll inside the bar for additional activity, or
  choose **More output** for a larger view. The bar keeps your chosen size
  between commands. Choose **Less output** or **Compact** to shrink it.
  A server or watcher the agent
  started with `lazybox run` in the foreground (it listens on a port, looks
  like a server, or has been quiet for 20 seconds) offers **Move to
  background**: the agent's turn goes on and the command keeps running, in
  Command output and Processes. Once offered, the action stays available for that foreground command as output resumes. Agents' `lazybox run` does this by itself after
  20 seconds by default. A bare `--wait` keeps the command in the foreground until it exits.
  The live bar shows the inner command and keeps the full
  invocation in its tooltip. For GitHub PRs, the bar names the action and PR
  number. A merge can show its method, expected commit and follow-up status
  check. A title lookup appears as **then view PR**. For a longer shell
  sequence, inspect the command directly. The bar describes the request
  without claiming the merge succeeded.
  A background PR watcher shows the repository and which changes it awaits.
  **Stop watching** ends that listener and leaves the PR alone. **Interrupt
  turn** stops the agent’s current turn and cannot undo an accepted merge.
  Select the summary to inspect output. It suggests `lazybox run` for recognizable foreground
  servers and watchers. Long builds and tests can continue quietly.
  Outside a tool call, two minutes without a new report changes the live bar
  to **No recent activity** and shows the age of the last update. The Runner
  still considers the turn active. You can steer or interrupt it as usual.
- **What Lazybox tells the agent** is an event, never a message from you: one
  line with an icon — *Added authority to this workspace* `feature/revenge`
  (its path on hover and behind the copy button), *Codex review · 3 findings
  sent*, *Codex asked Claude: …*, *Task assigned · …* — that opens to exactly
  the text the agent received. Events that follow each other read as one
  block. Lazybox's messages are not among the prompts `↑` recalls or `⌥↑`
  jumps to.
- **What Lazybox gained since the conversation started.** A conversation
  lives for days; when Lazybox learns something new for agents meanwhile (a
  new command, a changed rule) or you change Settings → Agents, the composer
  shows *Instructions updated*, and your next message that starts a turn
  carries only what changed, never mid-turn. It shows as one quiet line before
  your message, *Lazybox told Claude about new features*, that opens to
  exactly what the agent received. Each change is told once.
- **Runner restarts** that interrupted nothing leave only a small mark (its
  count and last time on hover), one until you next send a message. A restart
  that left something uncertain — a message it could not confirm, a command
  whose outcome is unknown — is one quiet line saying what to do.
- **Each finished turn** ends with a quiet marker: *Turn 2 · 3 files changed*,
  with **Show changes in this turn** and **Revert to before this turn…** in its
  menu. See [checkpoints](review-agent-work.md#undo-a-turn-checkpoints).
- **Activity** in the chat header opens the full, searchable history of every
  tool call, with Running and Failed filters.
- **Command output** (`]] o`) is the console of the commands the agent ran —
  every byte, while the agent itself received a compact view. It stays on the
  run you read: a new run takes it over only when that run keeps going, the
  one shown has finished, and you have not used the console for 30 seconds.
  Newer runs are offered in its header (**2 newer · npm test ↵ Show**); turn
  off **Follow new runs** in its ⋯ menu to keep it from ever switching by itself.

Links in the agent's answer work: a `path:line` opens the file in the Editor
(`⌥`-click opens a quick look instead), and `⌥`-click on a web link opens it in
a [Web panel](run-your-app.md#browse-beside-your-work-the-web-panel). A path
finds its file anywhere in the workspace's folder, including a checkout or
folder the agent made there itself (with `git worktree add`, say). HTML
quick look has **Open in Lazybox** and **Open in browser**. Both render a
static preview with embedded styles and images.

## Run the commands it gives you

A shell block in the agent's answer (`bash`, `sh`, `zsh`, `console`…) has
**Run** beside **Copy**:

- **Run** runs it in a shell of the workspace's Terminal panel, in the
  conversation's folder: the shell already open there if it is idle at its
  prompt, otherwise a new one, once the shell is ready. It is a real
  terminal, so a login can ask for a password or open a browser sign-in, and
  its sign-in link is clickable. A script of several lines, or a command with
  something to fill in (`<your-project>`), is typed at the prompt instead:
  read it, edit it, and press Return. **Paste in terminal (don't run)**, in
  the ▾ menu, does that for any command. Nothing goes to the agent. When the
  command ends, the block says
  *Finished · exit 0* and offers **Tell Claude it's done**: Lazybox tells
  Claude how it ended, so the agent can go on. The conversation shows that as
  a line from Lazybox (*`make seed` finished in the workspace · exit 0*), not
  as a message from you; if Claude is busy it waits in the queue as that
  same line, which you can send now or delete but not edit.
- The **▾** next to Run (or the block's right-click menu) also runs it in a
  repository's [home checkout](home-checkouts.md) or your home folder, opens
  **your own terminal app** at the folder with the command copied, or copies
  it. Last, marked *no terminal*: **Ask Claude to run it** (the block goes as
  its own message, queued behind a running turn; the block then says *Sent to
  Claude · ran ✓* or *failed ✗*) and **Run as command output…** (the exact
  script, editable, and the folder; `Enter` runs it in
  [Command output](#follow-what-it-does), *✓ exit 0* or *✗ exit 2* on the
  block, and after a failure **Ask Claude to fix** adds the script and the end
  of its output to your message; a placeholder such as `<your-token>` must be
  filled in first).
- **A command that needs a terminal** (a login, `auth`, a sign-in,
  `--no-launch-browser`) is marked *needs a terminal*: it is only opened in
  the Terminal panel or your own terminal, or copied. An agent's commands have
  no terminal, so it is never sent to the agent or run as command output.
- **A server or watcher** (`npm run dev`, `docker compose up`, `--watch`…)
  runs in the Terminal panel like anything else (Ctrl+C stops it). Asking
  Claude starts it in the background and tells you when it is ready; Run as
  command output starts it in the background too, with *Running · port 3000*,
  **Open preview** and **Stop**, or the workspace action that runs the same
  command, on the workspace's own port.

Focus a block (`Tab`) and press `Enter` to open it in the terminal, `⌥Enter`
to run it as command output. `]] r` opens the latest block of the conversation
in the terminal. Commands an agent writes inline, such as `make lint`, offer
the same in their right-click menu. In a read-only or Plan conversation, your
own runs still work — they run as you — and the command-output card says so
first.

When an agent starts an interactive command in the background, its tab
appears in the Terminal panel without switching away from your current tab.
Choose **Show terminal** on the command card to switch to it. When the card
is out of view, a shortcut above the message box opens the latest interactive
terminal without moving the conversation. A waiting prompt or approval takes
priority. **Show terminal · finished** opens retained output once from the
shortcut. It cannot restart an expired sign-in. The original card remains
available while the terminal is kept.

## Sub-agents and background commands

When a managed command watches checks, chat shows **Waiting on CI** with
the pull request number when available. Expand the line to see each command,
open its output or stop it individually. The time on the collapsed line is
the longest wait. Grouping leaves the processes independent. A watch can
include a later merge step, so stopping it also cancels any steps it has
yet to run. The label describes the command, not GitHub’s current verdict.
Builds and queued commands keep their own rows.

![Sub-agent cards with their task, live step, time and tokens](../images/subagents.webp)

Expand a conversation in **Agents** to see its active sub-agents and up to
five recent outcomes. The count includes all retained children. When more than
five have finished, the expanded list shows how many outcomes are visible.
A row shows the current tool first, followed by reported progress. While a
child writes without a progress report, the row shows its latest words.
Select the row to open that child’s instructions, messages, expandable tool
calls and answer. **Back to parent** returns to the agent that delegated the
work. **Ask for update** opens an editable question in the main conversation.
Review it and send it when ready.

When two or more children appear in a conversation, expand **Sub-agents**
below the chat header to compare progress, blockers and results. Lazybox
asks the parent to explain each assignment and summarize results and next
steps. The timing and detail of updates depend on the agent. Codex answers
reported only at completion also appear in the child panel.

If a command host is missing after a Codex upgrade, the failed child’s card
shows the provider message. Check for partial changes before retrying the
failed work in a fresh Codex session. A returned explanation alone does not
verify that a command ran.

A sub-agent’s card appears where its parent started it. It shows the assigned task
and, when available, the agent’s name and role. When Claude asks permission
to fetch a page, the same card shows the wait. The request adds no extra
agent to the running count, even when reopening older chats. The collapsed card previews the
assignment, and **Instructions** in the expanded card shows the full brief. The
card also shows the live state, the step it is on (*Reading platform/bin/devbox*), elapsed time, tool count and
tokens; once it ends, its outcome and the result it handed back. Open a card to
follow its own messages and tool calls in a panel docked beside the chat, or
floating. **■ Stop** on a running sub-agent's card, its chip or its row in
Background work (or `Delete` / `⌫` there) stops that one sub-agent (Claude or Codex);
the main agent continues. It reads *Stopping…* until the provider reports the end,
then *Stopped by you*. A skill Claude runs in a sub-agent of its own (a forked
`/code-review`) has no stop of its own: interrupt the turn to end it. A
sub-agent the turn waited on cannot outlive the turn: if its end was never
reported, its card says *Ended without a report*, its clock stopped at its
last step. Background work ends with the agent that ran it: when the agent
exits, or Lazybox restarts and finds it gone, its background sub-agents and
commands read *Status unknown*, their clocks stopped at their last step, and
they stay ended when the conversation resumes. A step Claude did not run because you interrupted reads
*Stopped*, and one you declined *Denied*; Claude's own words are in its
details.

**Show full result** shows what a sub-agent handed back. When the result is a
JSON document (alone, or alone inside a ```` ```json ```` fence) whose shape
Lazybox has a view for, that view shows it; any other result reads as it was
written. Views go by the shape of the data, never by which agent or skill
produced it. Findings are the first: a list of objects that each name a
`file` and say what is wrong (`summary`, `title` or `description`), with an
optional `line`, `severity`, `failure_scenario`, `category` and `verdict`,
as `{"findings": [...]}` or as a bare list. In a bare list every entry must
also carry a `severity`, a `failure_scenario` or a `verdict`, so a list of
files and what they do is not taken for findings. A list that mixes in
anything else is not findings. A `file` read as `path:155` or `path#L155`
links to that line; one that names no file (a URL) shows as written. The card's one-line outcome counts them (*3 findings · 2
important*), and the full result lists one row per finding: its severity,
`file:line` as a link that opens the file the way a file named in chat does,
and the summary, with **Failure scenario** opening beneath it. **Fix** puts
the finding in the message box, asking the agent to verify it against the
current workspace and address it; you send it. **Copy** copies the finding as
text, and **Raw JSON** shows the document as it came.

Beside the message box, one chip per running sub-agent or background command
takes you to it; **All**, and the background-work button in the chat header,
list active sub-agents and background commands. Starting, running and
waiting sub-agents count as active. Finished sub-agents remain in the
conversation. Older finished commands fold behind **Show earlier**.
**Clear finished** hides finished commands from the list for this
conversation, with an option to undo. A failure you looked at stays
dismissed. A conversation keeps its latest 256 sub-agents and commands: past that, the oldest finished
ones leave, and the list says so. A background command (Claude's
`run_in_background`) is not a sub-agent: it reads as what the agent said it
does (*Generate the protobuf code*), whole, with what runs beneath it, and
opens a panel with its script and the output the agent last read.

## Continue in Claude Code or Codex

When you need something of the provider's own CLI that Lazybox does not map
(a plugin, its own plan mode), **Continue in Claude Code…** (or
**Continue in Codex…**) in the conversation's ⋯ menu and its right-click menu
copies its resume command, in its folder — `cd <folder> && claude --resume
<id>` or `codex resume <id>` — to paste in your terminal. Let the agent finish
its turn here first. A conversation on a subscription Lazybox keeps apart from
your own CLI sign-in says so instead: its history is in that subscription's
private folder.

## Claude Code and Codex capabilities

Both native adapters support attachments, approvals, resuming, subagents,
and switching models and permissions where the running provider supports it.
Codex offers structured questions in Plan mode. Claude Code also offers them
in Execute mode. Stopping an individual subagent is available when the
Claude worker advertises it. The chat uses the session's capabilities to
decide which controls to offer.

## What it costs

The left of the message box's controls shows who answers, the agent and model
(*Claude · Opus 5.5*), and how full its context is: a small meter and a
percentage, amber from 60% and red from 85%, the same reading as the chat
header's. If the agent reports the number of tokens used before it reports
the window capacity, both show the token count. Click the agent
to switch model. Click either meter, or type `/cost`, for the usage popover:
the context window once the agent has reported usage (`/context` opens it
before that) and the conversation's **token cost**: input, cache read, cache write and output,
each with its tokens and what it cost, then the total and how much of the
input the prompt cache served. The cost is an API-equivalent estimate, not a
bill. Usage without a price says which model and why — a model with no price
yet (add one in Settings → Pricing), a provider that reports only a running
total for the session (Codex without the metered gateway), a fee Lazybox does
not price — and how many tokens that leaves out.

Expand a context row for its details. Claude estimates categories such as
system tools, skills and messages. Codex reports the latest request. Expand
**Input** for cached and uncached tokens or **Output** for reasoning and
other output. Both views show tokens and the percentage of the window.

Expand **Token cost** to see a snapshot of recorded conversation turns.
Only turns with both timestamps contribute to timing. Turn time counts
overlapping windows once and includes waits inside a turn. Elapsed time
also includes the gaps between turns. A usage record can cover several
requests. Its count does not tell you how many turns ran. An asterisk
marks a partial price. A dash means the count was unavailable.

For Codex, **Loaded transcript** shows how much of the recorded text comes
from tool calls and messages since the last observed compaction. These
percentages use bytes of loaded text. Only the provider knows which text
remains in context. Expand a row to inspect tools, calls and messages.
Previews can be shortened. Run `/mcp` to include the latest available MCP
tool names grouped by server, including tools you haven’t used.

Select text in a workspace shell beside your chat and click **Send to agent** to append the selection to the conversation draft. You can add a question before sending it.

## Reuse your prompts and snippets

- **Recall:** `↑` in an empty message box brings back what you sent, newest
  first — this conversation's, then every other's — like a shell; `↓` walks back.
- **Jump to a prompt:** the top of the transcript shows a one-line preview of
  the prompt you’re reading, with its send time on the right. Hover over the
  time to see the full date and time. Click the preview to jump to your full
  message, with a little space above it. The preview then shows the preceding
  prompt, so another click steps back again. Long answers keep their prompt
  available even when it has scrolled out of the rendered history.
  In short windows, the preview hides while a question needs an answer so
  you can see and select a choice.
  The marker rail and `⌥↑` / `⌥↓` also move between your messages.
- **Edit your last message** from an empty message box with `⌘⇧E` on Mac or
  `Ctrl+Shift+E` on Windows and Linux. You can rebind it in Settings → Shortcuts.
  The shortcut opens your last Claude or Codex prompt, even during a reply.
  Escape returns you to where you were reading. If a message is queued, use
  **Edit** on its queue row. The shortcut never skips over a command, a steering
  message or a previously queued prompt to edit an older message.
  If scrolling away closes the editor, choose **Edit** on that prompt to resume
  your draft while the conversation stays open.
  You can also click **Edit** on a delivered prompt. Press Escape to cancel or
  Enter to send the revision. The current execution stops and the same conversation
  continues from your revised message. Later messages leave the active timeline.
  Retained text, supported images and PDFs are carried forward. Other binary
  attachments cannot currently be reloaded for editing. If an attachment cannot be loaded,
  the editor reports the error before changing the conversation.
  Message boxes fill the conversation column even for short text. Their actions
  wrap onto another line when the chat pane is narrow.
  Line breaks within your sent paragraphs stay visible in the bubble.
- **Copy a reply** from **⋯** or by right-clicking it. Choose **Copy message** for readable text or **Copy as Markdown** to keep formatting, links and code fences. The same menu offers **Track as artifact…**.
- **Copy a prompt:** click **Copy message** on any of your sent message bubbles.
- **Snippets** (`]] s`, or the snippet icon in the message box): a searchable
  picker over Lazybox's snippet catalog. Choose **Preview snippet text** to read
  the body. In the composer, click × to remove one snippet, press Backspace just
  after it, or Delete just before it. Arrow keys move past a chip. Click its name
  to preview it or choose **Edit prompt** to edit its text.
  `Enter` sends it, `Shift+Enter` inserts it into your draft. Recent and
  favourite snippets come first. Sending the **review** or **deepreview** snippet on
  its own starts a structured code review with its instructions. Open **Review**
  on the resulting chat card, select the findings you want, and choose the
  current conversation or **Fix in new conversation**. Both prepare a draft
  containing the selected findings for you to send.
- **Review, PR and CI:** Select the **review-pr-ci** snippet (or type `/review-pr-ci`, select it, and send). Your configured default reviewer inspects the changes. When its report is ready, the Runner gives the original conversation the report and instructions to fix confirmed findings, update the branch’s PR or create one, and monitor checks on its latest commit. The author investigates failed checks, pushes repairs, and reports green CI or a specific blocker. A clean review also proceeds to the PR. The workflow leaves the PR open.
- **Your own leader keys:** Settings → Shortcuts can add `]]` menu entries that
  send or insert a snippet with one key.

## Peek without leaving the page

`⌥`-click a row — a conversation, an inbox item, a process, a command, a file —
or focus it and press `Space`, and it opens live in an overlay over the page:
a conversation's latest messages with a message box, a command's output, a
file's content. `←` / `→` step through the neighbouring rows, `⌘↵` opens it for
real, `Space` or `Esc` closes it.

## Conversation templates and behavior profiles

In a workspace tab bar, open **+ → Conversation templates** to start **Code
review** or **Security review** beside the workspace conversation. Both open a
fresh read-only Claude or Codex reviewer and capture a Git snapshot of the workspace changes
before sending the brief. The snapshot includes committed and untracked files
and uses the working-tree version where it differs from the staging area.
Security review asks for defensive inspection of
trust boundaries, authorization, data exposure, input handling and secrets.
Review findings stay in the Review tray. The finished review card links to a
versioned findings report with the captured revisions, coverage and structured
findings. If the reviewer omits its coverage line, the card reports the missing
result and the tray keeps the findings already filed.

In the Review tray, accept the findings you want to address, then choose
**Address selected findings in a new conversation**. Lazybox opens a sibling
with a draft that references the findings artifact and the selected IDs.
Review and send the draft. **Review again** on the template's card captures
the updated workspace for another read-only pass.

Choose a behavior profile when starting a coding conversation. Lazybox
remembers the launch choice when you change models or switch between
supported harnesses. The session menu shows the selected profile.

- **Balanced** starts clear, reversible work after inspecting the workspace
  and asks about decisions that materially change the outcome.
- **Hands-on** makes reversible decisions and carries requested steps through
  verification, including recovery from routine failures.
- **Autonomous** follows through on the authorized objective without asking
  for another “go”. For example, if you approve applying a plan only if it
  still matches, the agent checks it and proceeds on a match. A material
  difference pauses that step while independent work continues. This setting
  never answers an approval, overrides plan mode or grants more access.
- **Check in first** starts Claude or Codex with read-only access. The agent
  inspects the workspace and proposes a plan. Approve the plan when the
  harness presents it. If the conversation is still read-only afterward,
  change permissions from the session menu.

**Delegation** is a separate, remembered choice. **Provider default** leaves
delegation to the provider. **Parallel** requests sub-agents for independent
investigation, testing, review or edits when that can save time or improve
correctness. Combine it with any personality. For example, **Check in first**
still starts read-only and waits for approval before edits.

Lazybox includes the request in the briefing. For Codex it also sends a
separate, labeled request alongside each user message, leaving your saved
text unchanged. Providers can decline delegation. Parallel work may use
more tokens. The lead reviews the results and verifies the combined change.

A behavior profile sets how an agent acts. **About you** (Settings → Agents &
workspaces) tells every agent who it works with: your background, your
expertise **per area** (new to it, working knowledge, expert), your strengths,
what you are growing in, and how you want it to talk to you. Agents explain
more where you are new and get to the point where you are expert. They are
told it is no reason to agree with you: it never lowers the standard of their
work or grants a permission. Running conversations hear a change with their
next message. The Know Me extension shows the same profile and can propose entries from your
conversations, and an agent can propose one while you work: a
card in the conversation, also listed in Settings under **Suggested by your
agents**. Each shows the message of yours it quotes;
none is saved until you add it. After six months without a change, Settings
asks whether the profile is still accurate. [ABOUT_YOU.md](../../ABOUT_YOU.md) has the design.

Runner administrators can set `defaults.behaviorProfile` to `balanced-v2`,
`hands-on-v2`, `autonomous-v1`, or `check-in-first-v1`. Existing conversations keep the
guidance they started with. Profiles guide the model's judgment and tool
permissions enforce the read-only start.

### Snippet suggestions

Open **Send feedback → Snippet suggestions** from a workspace conversation. The
Runner examines retained human prompts across that workspace's conversations.
Repeated requests become editable proposals in Artifacts. Repeated repository
conventions suggest AGENTS.md additions. Repeated corrections immediately after
a snippet can suggest a revision. Use **Give feedback on this snippet** in the picker or select a snippet in Feedback to give explicit feedback
after a single use. Retire a proposal to dismiss it. Edit a proposal in Artifacts, then use **Send to agent** to apply the reviewed
change to its destination. A revision identifies the snippet version it used.

To run the same review hourly with the clients closed, enable **Find suggestions hourly**
in the same dialog. The review runs
locally on startup and hourly, uses the retained prompt log, and recognizes
repeated wording across two or more conversations.

In **Help → Ask Lazybox**, describe the snippet you want. Review the YAML in the reply and click **Save snippet**. It becomes available by slash command and in the snippet picker across workspaces on that Runner. Use a new key for a new snippet. The built-in **/wrap-up** checks all touched repositories for work that still needs to land on remote main.

A Runner can load declarative snippet packs through its `snippetPacks` array
of absolute YAML file paths. Each pack contains a list, for example:

```yaml
- key: release-check
  category: Release
  description: Review release readiness
  body: Check the release diff and summarize outstanding verification.
```

Pack keys must be unique across the combined catalog. Each entry shows its
pack filename as its origin.

### Agent and command permissions

Use the shield beside the model picker to change the conversation’s permissions.
**Full access** applies to the agent’s own tools and ordinary Lazybox-managed
commands. In Codex, this includes command requests from sub-agents spawned
within the conversation, even when you switch to Full access mid-turn.
Lazybox accepts each command once without saving a command rule.
Interactive terminal handoffs and changes to Lazybox settings still
need your review. Choosing Full access, from the shield or with **Allow and
enable Full access** on an approval card, also allows every request already
waiting that Full access covers, so you do not have to allow the other cards
one by one. **CLI settings** inherits the agent’s native settings while
Lazybox’s command approvals stay in effect. Hover over the shield to see the
agent’s last report. The existing `/permissions yolo` shortcut selects Full
access.

When you return to a conversation, its open sub-agent panel reappears in the same docked or floating mode. Closing the panel keeps it closed when you return.

In the sub-agent panel, the timer shows elapsed run time. After a minute without a reported event, **Last update** shows how long it has been since Lazybox heard from that sub-agent. Hover over it for the timestamp.

If the provider stops responding during a turn, the chat reports any background work still running. With an empty composer, choose **Continue from here** to ask the agent to check existing commands and results before finishing the task. Once the Runner accepts the continuation, the button shows a delivery confirmation while the chat waits for updated turn status. You can also send your own follow-up.

## Explore diagrams and tables

In a Markdown conversation, review, preview or artifact, choose **Open full
screen** on a Mermaid diagram. Drag or use the arrow keys to move, pinch or
press **+** and **−** to zoom. Choose **Width** for the horizontal span,
**0** for the whole diagram or **1** for actual size. Click the minimap to
move around a large drawing. **Esc** returns to the document.

Hover over a flowchart node to trace its immediate connections where Mermaid
provides the geometry. Wide horizontal flowcharts offer **Vertical layout**
in full screen. This redraws the view only. **Copy source** keeps the original
Mermaid text. Copy the current rendering as SVG or a PNG image.

Use **Expand table** for a larger view with sticky column headers. **Copy table**
copies tab-separated cells for a spreadsheet. **Export CSV** saves the rows
to a file. Formula-like cells are prefixed with an apostrophe for safety.

In artifacts, choose **Compact**, **Comfortable** or **Wide** near the title.
The setting applies to existing documents in the same window.

## Draw and annotate

<video controls playsinline preload="none" aria-label="Demo: annotate an upload diagram and attach it to an agent draft" src="/demos/annotate-diagram.mp4" poster="/demos/annotate-diagram.webp" style="width:100%;height:auto"></video>

The 11-second demo shows how to circle the upload step, undo and redo the stroke, and attach the result. The message asks the agent to add a retry if that step fails.

| Start here | What to do |
| --- | --- |
| Blank canvas | Choose **Draw** beside the attachment button. Sketch, then choose **Attach drawing** to add a PNG to your draft. |
| Attached picture | Choose **Edit** on the thumbnail. Choose **Attach drawing** to replace the draft attachment with one PNG containing the picture and your marks (up to 4096 px on its longest edge). You can reopen the drawing to adjust its strokes. |
| Mermaid diagram | Choose **Annotate** in an artifact with an agent companion. The draft includes the marked diagram, its Mermaid source and its version reference. |

Before sending, open the annotated attachment and check that both the original and your marks are visible. Add a sentence describing the change you want.

### Image generation and edit masks

For image generation, attach the sketch as a reference and describe the
picture you want to an agent with an image-generation tool. For a localized
edit, open an attached picture, brush over the region, and open **Image generation options**. Choose **Attach
marks as edit mask**. The draft contains the original and a same-size PNG
whose transparent pixels identify the area to regenerate.

### Drawing shortcuts

The canvas opens with the pen selected. Press **P** for pen, **V** for
selection, **R** for rectangle, **O** for ellipse, **A** for arrow, **T** for
text, or **E** for eraser. Delete or Backspace removes the selection.
**Ctrl+Z** undoes a canvas edit. **Ctrl+Shift+Z** or **Ctrl+Y** redoes it.
On Mac, **⌘Z** and **⌘⇧Z** also work. Undo and Redo are available in the
canvas toolbar. Open the editor menu’s help for the full shortcut list.

### Find a model

In **Model & context**, focus **Model** to see the account’s models. Type part of a name or ID, use the arrow keys and Enter to pick a result, or type an unlisted ID directly. The checkmark shows the selected ID. Choose **Provider default** to clear the override.

### Get a second opinion

Select a passage and open its context menu, then choose **Second opinion…**. You can also use the sparkle button beside Prompt history or press `]` `]` `Shift+O` outside the text field. From the composer, a selection takes priority over the draft.

Check the account, model and excerpt before choosing **Ask**. Lazybox suggests the other provider when available and prefers a listed Mini or Haiku model. Choose another model or enter a custom ID. **Challenge**, **Simplify** and **Explain** fill in an editable question. The excerpt is limited to 2,000 characters and the question to 1,000.

The selected account receives the question and excerpt with instructions for a brief answer. The Runner creates no workspace conversation and passes no chat history, attachments or workspace tools. Each request starts fresh. **Ask again** sends the current fields without the previous answer. Reported usage counts toward the original conversation. Provider retention policies still apply.

**Stop** cancels the request. **Copy** copies the answer and **Add to draft** appends it for you to edit before sending. Dismissing the dialog discards the result. For a conversation that needs history, use **Ask a side question…** on a supported turn.
