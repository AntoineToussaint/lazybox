# Several Runners in one window

> **Preview.** One window can show more than this Mac's Runner: the Runners
> of your other computers, added over SSH (see
> [Runners on your other computers](remote-computers.md)), and any other
> Runner on this Mac.

A *Runner* is the service that runs your agents. Each has its own workspaces,
conversations and settings, and nothing is shared between two of them.

**A window shows its own Runner**: the one the installed app runs on this
Mac. A computer you added, and a Runner you added by its file, show without
asking. Another Lazybox installation's Runner on this Mac shows only once you
choose to show it; the first time one is found running, a hint says so once
(*… is also running on this Mac. Show it here?*). Once a window shows more
than one Runner, it shows them side by side, and the page shows one of them
at a time.

## Where the other Runners come from

- **Your other computers.** **Settings → Runners → Add a computer…** adds a
  computer you reach with `ssh`
  ([Runners on your other computers](remote-computers.md)).
- **Registered Runners.** Each Lazybox installation on this Mac registers
  where its Runner runs in `~/.config/lazybox/runners/`, which
  `lazybox runners` lists. The window finds them by itself, running or not,
  and lists them in **Settings → Runners**; turn on **Show in this window**
  to see one here. With only the installed app, the one registered Runner is
  this window's own.
- **Runners you add.** **Settings → Runners → Add a Runner on this computer**
  takes the file a Runner is found through: a locator from
  `~/.config/lazybox/runners/`, or the `endpoint.json` a Runner writes in its
  state directory (a standalone Runner, say). Lazybox accepts it
  only for a Runner on this machine (loopback) whose file only you can read.
  **Forget** removes one you added.

## What you see

![Workspaces with one section per Runner: the Runner the page shows, in full; a second Runner, one line per workspace with what waits there; a third that is not running. In Agents, both running Runners' conversations together, each with its Runner's badge](../images/several-runners.webp)

- **Workspaces** has one section per Runner. Its header gives the name, the
  channel, the version, whether it is connected, and how many conversations
  wait for you there. The Runner the page shows lists its workspaces in full
  and says *Showing*; another Runner's are one line each with what waits there.
  Choose one (or **Show** on the header) and the page shows that Runner, with
  its own saved layout. Click a header to fold it.
- **+ on a Runner's header** (*New workspace on build-box*) opens New task on
  that Runner, whichever Runner the page shows; the page moves to it once the
  task starts. A Runner with no workspaces says *No workspaces on build-box yet.
  Create one*, which does the same. The **+** at the top of Workspaces starts
  on the Runner the page shows, and its tooltip names it.
- **Agents and the Inbox** list the conversations of every Runner together,
  most urgent first, each with a badge naming its Runner. **Runner** in the
  Agents panel groups them by Runner instead. Pin, mark read, rename, peek
  (Space), stop and delete act on the conversation's own Runner. Opening a
  conversation of another Runner shows that Runner's page, on it.
- **The header** says which Runner the page shows: *build-box · Connected*.
- **Notifications** come from every Runner shown; the text names the Runner
  (*build-box · Docs site*) and a click opens the conversation on its Runner.
  The dock badge counts them all.
- **⌘K** finds conversations and workspaces on every Runner, and **Show
  build-box** switches the page. **⌘J** (next that needs you) moves across
  Runners.
- **⌘N** starts the task on the Runner the page shows, and the sheet's title
  says which: *New task on build-box ▾*. Choose **on build-box** (or ↓ on it) to start on
  another Runner, with that Runner's repositories and agents; your message is
  kept.

## When a Runner goes away

When the page's Runner misses a response deadline, the header says *Slow to
respond* and Lazybox keeps checking. While it does not answer, the header
says *Reconnecting…* in amber: nothing turns red and nothing open is lost.
Only after two minutes in a row without a Runner does the window show a red
*Runner unreachable* banner. A successful poll clears both.
Conversation history also retries a single timeout and keeps the entries it
already loaded.

A Runner that stops answering says *Not reachable* on its header, its
conversations leave the Inbox (nothing it last said is offered as if you could
still act on it), and the Agents panel says so once. Nothing is shown as an
error, and it all comes back when the Runner answers again. Its agents keep
running meanwhile. If the page was showing a Runner that stopped, it goes back
to the window's own Runner.

A registered Runner that is not running says *Not running* and how to start it.

## Settings → Runners

Every Runner with its health, version and the file it was found through:

- Select a visible Runner’s name to see its status, restart it or choose how
  it hosts new processes. This leaves the current workspace open. With one
  Runner its controls appear immediately.
- **Show** switches the page to it.
- **Make primary**: the window opens on this Runner when it is running.
- **Show in this window**: on for the window's own Runner (always), a
  computer or a Runner you added; off until you turn it on for another
  installation's Runner on this Mac. A Runner that is not shown is not
  contacted at all.

Subscriptions, Repositories and other settings follow the Runner the workspace shows.

## Good to know

- Each Runner is reached with its own credentials, read by the app from that
  Runner's private file; nothing of one Runner is ever sent to another.
- Chats, consoles and workspaces open in windows of their own only for the
  window's own Runner. `lazybox open` and `lazybox shot` drive the window while
  it shows its own Runner.
- In a browser tab the page shows its one Runner; the desktop app finds the
  others.

### Filter the Agents panel

Select a status count to show only conversations waiting for input, failed,
ready for review, active, or idle (including completed work). Select it again
to show everything. Search narrows all five counts, including pinned rows.
Escape clears both filters. The panel shows workspace ownership and repository
warnings alongside affected conversations. Hover over a warning for details.

The highlight follows the selected filter. The Active icon stops spinning
when the count reaches zero. Turn on reduced motion in Settings → Appearance
or your system settings to skip the transitions.
