# Agent browser

Status: built, 2026-11-16. Agents in a coding conversation can open a
browser, read pages, click, type and take screenshots, while the person
watches every step live beside the chat and can take the browser over or stop
it at any moment. Driving other Mac apps is designed, not built
([computer control](COMPUTER_CONTROL.md)).

Until now agents had only the provider's own WebFetch/WebSearch: they could
read a URL's text, never use a site (sign in to a staging app, click through a
flow, check what a page actually renders). The agent browser closes that gap
without handing an agent the person's browser, cookies or network.

## What the person sees

- **A badge in the chat header** — *Claude is browsing* (with a live dot),
  *You're browsing* after Take over, *Waiting for you* while a request
  waits, *Browser stopped* after Stop.
  Clicking it shows the browser.
- **The Agent browser panel**, docked beside the chat (Settings → Browser →
  *Show the agent browser beside the chat* opens it automatically the first
  time an agent opens its browser; it is an ordinary panel: closable, movable,
  resizable). It shows the page live, a cursor that moves to the element the
  agent acts on and a highlight around it, the page's origin and title (a lock
  for https), and an **action log** strip underneath: *Opened docs.example ·
  Read the page · Clicked button "Sign in" · Typed into "Search" · Took a
  screenshot*, each with its time and outcome (running, done, failed, blocked).
  Clicking an entry flashes where it happened.
- **Take over (T) / Give back (G).** Take over pauses the agent: its next
  browser call waits. The person browses with their own mouse and keyboard in
  the panel, with an address bar and back/forward/reload. Give back resumes
  the agent, which is told the person used the browser and to read the page
  again before using element refs.
- **Stop.** Closes the page and refuses the agent's browser calls ("the
  person stopped your browser; do not use it again unless they ask") until the
  person chooses *Let Claude browse again*. Stop also refuses every request
  still waiting.
- **Request cards** in the conversation, like approvals, and in the Inbox:
  - *Claude wants to open docs.example* — the URL, the agent's reason, and
    **Allow once** (y) / **Allow for this conversation** (c) / **Always allow
    in this workspace** (a) / **Deny…** (n, with a reason the agent is told).
    In full access (YOLO) the card says that full access still asks before a
    new site.
  - *Claude wants to download report.pdf* — **Allow this download** / **Deny…**.
  - *Claude wants to sign in on example.com* — before the agent submits a
    form holding a filled password field — **Allow this sign-in** / **Deny…**.
- **Browse freely in this conversation** (panel menu): no site asks for the
  rest of the conversation. Hard blocks still hold.
- **Settings → Browser**: when agents cannot browse, why and the fix in one
  click — *Chromium isn't installed* with **Install Chromium** (what a fresh
  installation shows: the install runs as a Runner command whose output shows
  there; once it is in, agents' browsers open without a restart), *The agent browser is
  off* with **Turn on**, or why this Runner has no browser at all. Then the
  default permission (*Ask before each new site*, recommended; *Allow any
  site*; *Off* — agents get no browser), sites any agent may open without
  asking (`example.com`, `*.example.com`), downloads (*Ask* / *Block*), the
  panel preference, and per workspace (every workspace is listed) a
  **Browser** switch (off: its agents get no browser), its always-allowed
  sites (removable) and **Clear browser data…** (sign-ins, cookies, storage,
  cache; closes that workspace's agent browsers).
- **Give Claude the browser** (the conversation's ⋯ menu and header menu,
  `/browser`, ⌘K) when its agent has no browser: it started before the
  service was there, or while the browser was off for its workspace. It turns
  the browser back on for that workspace and, for an agent started without
  the tools, restarts it between turns, the provider conversation resumed
  (as a model change that cannot apply live does). `Session.browser_access`
  says which: `has`, `can_give`, `off`, or empty where it does not apply.
- **Preview :port** in the live bar and a command's console, for a server a
  `lazybox run` listens on: its page in a Web panel, no workspace action
  needed.

Everything an agent does in the browser is in the transcript as tool calls
(*Opened docs.example*, *Clicked “Sign in”*, *Took a screenshot* with the
image the agent received), in the action log, and — for asks — as cards with
the person's answer.

## What agents get

Fourteen tools, the same for Claude (`mcp__lazybox_browser__browser_*` on the
worker's in-process MCP server, `workers/claude-sdk/src/browser.ts`) and Codex
(dynamic tools, `internal/runner/adapters/codex/tools.go`); the canonical list
is `agent.BrowserTools` (`internal/agent/browser_tools.go`):

| Tool | Does |
| --- | --- |
| `browser_open(url?, reason?)` | Opens the browser, optionally at a URL; reopens the last page after the browser closed underneath the agent. |
| `browser_navigate(url, reason?)` | Goes to a URL. The first visit to a site asks the person, with the reason. |
| `browser_snapshot(maxChars?)` | The page as a compact accessibility tree with element refs (`[ref=e12]`), capped at 8000 characters by default. |
| `browser_click(ref, element?)` | Clicks an element; `element` names it for the person ("Sign in button"). |
| `browser_type(ref, text, submit?, element?)` | Fills a field; `submit` presses Enter. Never into a password field. |
| `browser_select(ref, values, element?)` | Chooses options. |
| `browser_press(key)` | Presses a key. |
| `browser_scroll(direction?, amount?, ref?)` | Scrolls, or scrolls an element into view. |
| `browser_screenshot(fullPage?)` | A JPEG, attached to the agent's context as an image. |
| `browser_back()`, `browser_forward()` | History. |
| `browser_wait_for(text?, textGone?, ref?, timeoutSeconds?)` | Waits up to 60s. |
| `browser_import_cookies(url?, reason?)` | Copies the cookies the person's own browser holds for one site into the agent's, after they approve it on a card (see *Sign-ins from your browser*). |
| `browser_close()` | Closes the browser. |

Results are compact like `lazybox run`: a line saying what happened, the
page's title and URL, and after anything that changes the page a capped
snapshot — never raw HTML. Things that happened besides the step (a download
saved, a request refused, a popup folded into the page) are added as *Also:*.

The tools need no per-call approval in any permission mode (Claude: an allow
rule for `mcp__lazybox_browser`; Codex: no approval title): the browser asks
the person per site, download and sign-in itself, and a prompt per click on
top would teach them to click through. In a **read-only** or Plan
conversation the agent may open, read, scroll and screenshot pages, never
click, type, select or press keys.

**Who gets it.** Every new Claude or Codex coding conversation, whenever the
Runner has the service, unless Settings → Browser is *Off* or the browser is
off for the conversation's workspace (ACP agents bring their own tools;
assistants get none). A missing Chromium does not withhold the tools:
installing it makes them work without restarting anyone, and until then the
agent is told to ask the person to install it from Settings rather than
install it itself. Switching the browser off later refuses the tools of agents
already running. The tools are fixed when the agent starts (the Claude
worker's MCP servers and permission rule are options of its query; Codex's
dynamic tools are given at `thread/start`), and an agent outlives Runner
restarts (session hosts), so one started before the service was available
keeps having none: the Runner records what each agent was started with
(`Record.BrowserTools`; for an older record, the last tool list the agent
reported), and offers **Give Claude the browser** for it.

**The briefing** has a browser section of its own, per conversation
(`browser_briefing.go`): *You have a browser* — the `browser_*` tools, use
them rather than a headless browser of your own, the person watches in the
Agent browser panel — or why it has none (it started before the browser was
available, or the browser is off for the workspace or everywhere) and how the
person gives it one. When that changes, the agent hears the section as it now
reads with its next message, like any change of its briefing
([COMMAND_OUTPUT.md](COMMAND_OUTPUT.md#the-briefing-and-what-running-conversations-hear-when-it-changes)).

## The engine, and why

The browser is **Playwright's Chromium (headless shell), driven by a small
Node service under the Runner** (`workers/browser`), streamed to the panel as
screencast frames drawn on a canvas.

- **Fidelity.** It is a real Chromium: the sites agents need (staging apps,
  dashboards, docs behind sign-in) behave as they do for the person, with
  JavaScript, cookies and modern layout. Playwright's accessibility snapshot in
  "ai" mode gives element refs an agent can act on (`page.getByRef`), which is
  far cheaper in tokens than screenshots and more robust than CSS selectors.
- **Isolation.** It is never the person's Chrome and never their profile. Each
  workspace has its own persistent profile under
  `<state>/browser/profiles/<workspace>`, so a sign-in made in a workspace stays
  there and nowhere else (*Clear browser data* deletes it). Downloads go to
  `<state>/browser/downloads/<conversation>` and are deleted with the
  conversation. The service's environment carries no credentials (PATH, HOME
  and Playwright's own variables only).
- **Tauri's limits.** The Web panel's native child webviews (`viewer.rs`) are
  for the person: WKWebView exposes no accessibility tree with refs, no
  network interception, no download control and no headless mode, and it lives
  in the desktop app, so an agent could not browse while the window is closed,
  from a phone, or on a remote Runner. The Runner-side browser works the same
  in all of them; the panel only draws frames, so the phone or a browser tab can
  show it too.
- **CI testability.** Headless Chromium runs on any CI host. The service has
  its own tests against local fixture sites
  (`node --import tsx --test workers/browser/src/*.test.ts`), the Runner's
  policy is tested against a fake service, and one Go test drives the real
  service end to end.

**The service ships in every Lazybox; Chromium is installed on demand.** A
release's runtime holds the built service and the `playwright-core` it runs
(`runtime/browser`, [RELEASING.md](RELEASING.md)), and `lazybox-runner serve`
runs it by default, as Dev and Working run the checkout's. Chromium itself
(about 100 MB to download, 200 MB on disk, and not signed for
redistribution in a notarized app) is not bundled: **Install Chromium** in
Settings → Browser runs that `playwright-core`'s own installer, which puts
the build matched to it into Playwright's cache in the person's home and
downloads nothing once it is there. So a fresh installation reaches a working
browser in one click, with no clone and no terminal, and an update that
changes the pinned `playwright-core` asks for the one click again.

In a checkout, `make browser` (`npm run install:browser`) does the same
install. Without Chromium, opening the browser fails with the instruction to
install it from Settings, in the panel, to the agent and in the service's
tests. `make check` runs `make browser` before those tests; CI's typescript
job runs the script.

## Testing Lazybox itself

Run **test-lazybox-ui** from a Lazybox checkout with dependencies installed.
The workspace action serves the current branch on the workspace's loopback
port. The web client talks to the same disposable Runner fixture as the UI
gates. Accounts, conversations and command results are simulated. Use this
for UI tests. Real provider behavior and native desktop integrations need
separate verification.

From **Help → Send feedback** in Developer Mode, choose **Draft UI test**.
The draft includes reproduction instructions, the previewed report and any
selected screenshot. Review personal information before sending. An agent
with browser access starts the action and opens the returned URL. Watch,
interrupt or take over through Agent browser as usual.

Open **UI lab · Simulated** for viewport dimensions, console errors and
recent simulated RPC names and HTTP statuses. **Alt+Shift+L** hides and
restores the badge for screenshots. Stop the action in Run to discard
Runner data. Browser storage can persist across reloads.

## Lifetime and ownership

The service is a child of the Runner (`internal/runner/browser`), started on
the first browser an agent opens, under the same process guard as any
Runner-owned process; Chromium is its descendant. One profile is one
persistent browser context; one conversation's browser is one page in its
workspace's context.

**The agent browser does not outlive the Runner.** Agents, their commands and
terminals do ([session hosts](SESSION_HOSTS.md)); a browser is a tool the
agent uses, and its state that matters survives anyway: the profile (sign-ins)
is on disk, the Runner keeps each conversation's last URL, grants and
*browse freely* in `<state>/browser/conversations.json`, and the agent's next
browser call after a restart reopens the page where it was. A call in flight
when the Runner stops gets an explicit outcome-unknown answer (reading tools
are simply run again). Hosting the service in a session host is possible
(it speaks JSON lines) but would push every frame through the host's durable
buffer; it is not worth it until browsing sessions need to survive restarts
mid-form.

## Safety

**Who decides.** The Runner owns policy; the service owns Chromium and the
hard network rules. An agent reaches only its own conversation's browser: the
Runner derives the conversation from the calling execution, never from the
tool's arguments. Every browser RPC (`WatchBrowser`, `ControlBrowser`,
`SendBrowserInput`, `DecideBrowserRequest`, the settings and Clear browser
data) is the owner's; agent and terminal credentials are refused them
(`auth.go`, walked exhaustively by
`TestAgentCredentialIsDeniedEveryRPCOffTheAllowlist`, and explicitly by
`TestBrowserRPCsAreTheOwnersAndAnAgentDrivesOnlyItsOwnConversation`). A paired
phone sees the badge and the waiting request through `GetSession`, but cannot
yet answer it, take over or stop (not on the device allowlist; see below).

**New sites ask.** The first main-frame navigation to an origin
(scheme://host:port) the agent has not been allowed asks the person — whether
the agent typed the URL or clicked a link, and **in full access (YOLO) too**,
unless the site is on the allow-list, always allowed in the workspace, allowed
for the conversation, or the person chose *browse freely* (or *Allow any
site*). *Allow once* covers that visit: same-origin pages are not asked again,
and coming back after visiting another site asks again. A redirect is a
navigation too: a document's redirect to another origin is held at its
response (CDP Fetch), before the browser follows it, so the other site gets no
request until the person allows it; refused, the page stays where it was. An
origin becomes the agent's only once allowed, never while the question is
open. `browser_open` with no URL after the browser closed goes back to the
last page through the same check, asking if its site is no longer allowed.

Sites the person goes to during Take over count as their choice — the address
they type, back, forward, reload, and a navigation a press of theirs in the
page started (it carries their user activation, `hasUserGesture`). A page that
moves itself while they hold the browser (a timer, a meta refresh) is no
choice of theirs: when the agent next acts on that page — reads it, clicks,
types — the person is asked first, and if they say no the browser leaves it
for a blank page. The service reports the
origin it accepts (`PageState.origin`), and that is what the Runner grants
when the person gives the browser back, not the page's address. The service
reads the page's title from its history, never by running script, so its own
calls give the page no user activation to borrow. A navigation the service
asks about while the person holds the browser (the page moved before their
first input) is asked like the agent's. A request no one answers is refused
after 10 minutes; at most 8 wait per conversation.

**What a page may never reach**, whoever drives it and whatever the person
answered: anything but http(s)/ws(s) (and data:/blob: inside a page) — so no
`file:`, no `chrome:`; this computer (loopback) except the ports of the
workspace's running previews (the workspace runtime's actions) and of the
servers its running commands listen on (a `lazybox run` of its agents, or a
run from its terminals); the Runner's
own address and the other host:port pairs it lists; private, link-local,
CGNAT (Tailscale) and unique-local addresses, including names that resolve to
them. The service enforces this in a loopback proxy every connection goes
through, which vets the resolved address and connects to that address, so a
redirect, a WebSocket, a service worker or DNS rebinding cannot get around it;
request interception only attributes and explains refusals in the log. The
Runner checks the same rules before asking, so a blocked URL is refused
without a card. Both read a host as a browser does: a trailing dot
(`localhost.`), the numeric IPv4 forms (`2130706433`, `0x7f000001`, `127.1`,
`0177.0.0.1`) and an IPv4 address inside IPv6 (`[::127.0.0.1]`,
`[64:ff9b::a9fe:a9fe]`) are the address they name, and a host whose last label
is a number but no IPv4 address is refused, as a browser refuses it.

**Private-network hosts.** One of those rules is the person's to waive, host
by host: a host *name* that resolves to a private-network address (a company
site behind a VPN; behind Zscaler, a public name answered with a synthetic
`100.64.0.0/10` address). The Runner resolves the name before an agent's
navigation and before a link or redirect the service asks about; if it points
at a private address and is not approved, a card asks, naming the host and the
address (*Allow this host* / *Deny*). An approval is kept in Settings → Browser
→ *Private-network hosts* (`privateHosts` in the Runner's browser settings),
for every workspace, until the person removes it there; they can also add a
host there by hand. The gate proxy remains the guard: on every connection of a
name to a private address it asks the Runner (`private_host`) whether that
exact name is approved, so a removed approval ends with the next connection.
What an approval never covers:

- anything but the exact name: no wildcard, no port, and no literal address
  (`http://10.0.0.5/` stays refused; approve the name);
- other private hosts the approved one redirects to, links to or loads from:
  each is vetted by its own name, and a main-frame navigation to one asks;
- loopback, the unspecified address, link-local (`169.254.0.0/16`, cloud
  metadata) and multicast, whatever the name resolves to;
- one of this computer's own interface addresses;
- the Runner's own host:port entries.

> **Decision** `100.64.0.0/10` gets no blanket exemption. Zscaler's synthetic
> addresses cannot be told from a tailnet's by the address (Tailscale uses the
> same range for real devices, the Runner's own gateway among them), so
> opening the range would expose those. It is treated like RFC 1918: blocked,
> approvable per host name. `198.18.0.0/15` (fake-IP proxies) and IPv6
> unique-local are approvable the same way. An approval is not pinned to the
> address it was given for: synthetic addresses change between sessions. It
> therefore trusts whoever answers DNS for that name to point it anywhere on
> the private network, short of the exclusions above.

During Take over the person's own navigation to an unapproved private host is
refused with a message pointing at the setting, rather than waiting on a card.

**Sign-ins from your browser.** The agent browser never reads the person's
browser on its own. `browser_import_cookies` asks for one site: the Runner
looks in the person's Chromium-family browsers on macOS (Chrome, Edge, Brave,
Chromium; every profile) for unexpired cookies of that host and its parent
domains, without decrypting anything. If one holds some, a card asks (*Import
this site's cookies*, *Allow for this conversation*, *Deny*), naming the site
and the browser. Only after approval does the Runner read that browser's
cookie secret from the keychain (macOS asks the person itself the first time),
decrypt those cookies from a private copy of the store, and hand them to the
service (`add_cookies`), which sets them in the workspace's profile. The agent
is told how many were imported, never a value; a read-only conversation cannot
ask. *For this conversation* is not kept across a Runner restart. The agent
can then act as the person on that site, which is the point and the risk: the
card says so. Safari and Firefox are not read; nor is any browser on Linux or
Windows.

**Credentials.** A password field is an `<input type=password>`, one whose
`autocomplete` says it holds a password, or one that was a password field
before the page showed it as text (a "show password" toggle: the init script
below marks an input whose `type` leaves `password`). The agent
may not type into one: it is told to ask the person to Take over and type it.
It never reads one either: a filled password field shows in its snapshot as
`"(password hidden)"`, and its screenshots mask such fields in every frame.
Submitting a form that holds a filled password field (filled by the person, or
by the profile) asks first (*sign in*), however the agent's action submits it:
a submit button or Enter (asked before acting), or anything else — Space on the
button, NumpadEnter, a plain button or a link whose script calls
`form.submit()` or `requestSubmit()`. For those, an init script in every frame
holds the submission (a capture-phase `submit` listener and
`HTMLFormElement.prototype.submit`) until the person answers; refused, the form
is not sent and the action fails saying so. It is armed from the agent's action
until the person's next input or action — so a script that submits after the
action returned (once a slow check answers) is held and asked about too — and
in documents the page loads meanwhile. A login
that never submits a form (a script posting the password itself) is not seen
by this guard. What the person types during Take over goes to the page only;
the agent sees the page afterwards like any page, never the keystrokes.

**Downloads** ask (or are blocked, per Settings); an allowed file is saved
under the conversation's downloads folder and its path given to the agent.
**Popups** are folded into the conversation's page, through the same gate;
**dialogs** (alert, confirm, prompt) are dismissed and logged.

**Limits.** One page per conversation; navigation times out after 30s, an
action after 2 minutes, `wait_for` after 60s; screenshots are JPEG and a full
page is capped in height; snapshots are capped (40 000 characters at most);
the action log keeps the last 300 entries; frames flow only while a panel
watches and a slow watcher gets the latest frame, never a backlog.

## Protocol and code

- `workers/browser/src/protocol.ts` — the Runner ⇄ service protocol (JSON
  lines over stdio, the Claude worker's framing): `open`, `act`, `input`,
  `screencast`, `close`, `close_profile`; the service asks `site`, `download`,
  `sign_in`, and emits `frame`, `state`, `log`, `closed`.
- `internal/runner/browser` — policy, requests, Take over, Stop, the log and
  watchers; `internal/runner/browser.go` connects it to executions and
  workspace previews; `internal/transport/browser.go` the RPCs.
- Proto: `WatchBrowser`, `ControlBrowser`, `SendBrowserInput`,
  `DecideBrowserRequest`, `Get/SaveBrowserSettings`, `ClearBrowserData`;
  `Session.browser`; a waiting request is a `Session.pending` entry of type
  `browser_request` whose provider data is a `BrowserRequest`.
- UI: `packages/surfaces/src/BrowserPanel.tsx`, `BrowserRequestCard.tsx`,
  `BrowserSettingsPanel.tsx`, `browser-model.ts`, `useBrowser.ts`.
- Launch: `LAZYBOX_V2_BROWSER_WORKER` names the built service. Every
  launcher sets it: an installed release defaults to the one in its runtime
  (`standalone.go`, `installation.Layout.BrowserWorker`), Dev and Working to
  the checkout's (`scripts/runner-command.mjs`), as do `make run` and `make
  test`; `make build-worker` builds it with the Claude worker and
  `scripts/release/build.mjs` copies it into the runtime (`bundleBrowser`).
  Only a Runner started by hand without it has no browser, and Settings →
  Browser says why.
- Availability (`internal/runner/browser/availability.go`): the service's
  `playwright-core` (found beside it, as Node resolves it) pins a headless
  shell revision; it is installed when Playwright's cache
  (`PLAYWRIGHT_BROWSERS_PATH`, else the platform cache) holds
  `chromium_headless_shell-<revision>/INSTALLATION_COMPLETE`. Without a
  `playwright-core` beside the service the Runner does not guess.
  `InstallBrowser` runs `node <playwright-core>/cli.js install --only-shell
  --no-remove chromium` (what `make browser` runs, without its `npm ci`) as a
  `runner` command, with the service's environment. An installed release
  runs it with its bundled Node and `runtime/browser/node_modules/playwright-core`.
- Proto: `GiveBrowser`, `InstallBrowser`; `Session.browser_access`;
  `BrowserSettings.availability`, `installable`, `install_command_id`;
  `BrowserWorkspaceSites.off`.

## Tests

- Service (`npm run test:browser-service`): navigate, snapshot refs, click,
  type and submit, select, press, back/forward, wait_for, screenshots; the site
  gate for typed URLs and clicked links; blocked schemes, loopback ports,
  private addresses, the Runner's address, a redirect and a page's fetch to a
  refused port; a private-network host loading once approved while another
  one, a redirect to it and a fetch of it stay refused, as do link-local,
  loopback and this computer's own addresses behind an approved name; cookies
  the Runner hands over reaching the site; a redirect to another site asked about before that site gets a
  request; only the person's own navigations becoming the agent's site;
  downloads denied and allowed; password typing refused; passwords hidden from
  snapshots and masked in screenshots; sign-in asks for a click, Enter,
  NumpadEnter, Space and a script-submitted form; popups, dialogs, screencast
  frames, Take over input; the stdio protocol (a line that is no JSON object is
  answered with an error, not a crash).
- Runner (`go test ./internal/runner/browser`): asks and answers (once,
  conversation, workspace, deny with a reason), grants across a restart, YOLO
  still asking, allow-list and browse freely, blocked URLs without a card,
  navigation the service asks about, a private-network host asking once with
  its address and being kept (`private_test.go`), cookie import asking per site
  and copying only that site's unexpired cookies from an encrypted store
  (`cookies_test.go`), read-only, Take over pausing and Give
  back resuming, a page that moved itself during Take over granting nothing,
  reopening asking for a site no longer allowed, hosts read as a browser reads
  them, Stop and Resume, watchers' history, frames and boxes,
  screenshots, downloads, Off, settings validation, Clear browser data; and
  `TestRealServiceNavigatesReadsClicksAndShowsFrames` with the real service.
- Transport: the RPCs are the owner's; an agent's request lands on its own
  conversation; Stop is per conversation; settings round trip.
- Adapters: Codex offers the tools without approval and returns screenshots
  as images; the Claude worker exposes and routes all fourteen tools, returns
  screenshots as images and allows them without a prompt.
- Availability and access (`availability_test.go`,
  `internal/runner/browser_access_test.go`, `transport/browser_test.go`):
  ready, Chromium missing (with its install command), off, no service; off
  for one workspace; a new conversation gets the tools and the briefing says
  so; Give the browser restarts an agent started without it (not mid-turn) and
  the restarted agent hears it has it; a re-attached agent keeps what it
  reported; Install Chromium runs as a Runner command; the RPCs are the
  owner's.
- Release (`TestRelease*` in `cmd/lazybox`, run against every built app):
  the runtime ships the service and its `playwright-core`, both load under
  the bundled Node, and the release's Runner, started with no flag, reports
  the browser as installable in an empty home. A build without the browser
  fails the smoke test; `serve` defaulting to the shipped service is
  `TestServeDefaultsToTheInstalledLayout`.
- UI (`npm run test:agent-browser`) also: *Give Claude the browser* in the ⋯
  menu; **Preview :5173** in the live bar opening the Web panel, and in the
  console; Settings → Browser with Chromium missing (Install Chromium, its
  output), off (Turn on) and one workspace off.
- UI (`npm run test:agent-browser`, fake Runner): badge, auto-show, live
  frames, action log, cursor and highlight, request cards and their keys,
  Take over input and Give back, Stop and Let Claude browse again, Settings →
  Browser, a narrow window.

## Not built, not verified

- **Not verified:** a real Claude or Codex agent browsing end to end (the
  adapters are tested at their boundaries); Codex's handling of an
  `inputImage` content item in a dynamic tool reply; public HTTPS sites and
  real DNS (the tests are loopback only); IME during Take over.
- A phone cannot yet answer a browser request, take over or stop the browser
  (it shows that the agent is browsing and that a request waits). Adding
  `DecideBrowserRequest` (minus *Always in this workspace*) and Stop to the
  device grants is the next step.
- The browser does not outlive the Runner (above).
- Giving a running agent the browser restarts it. The Claude SDK could add
  an MCP server live (`setMcpServers`), but the browser's permission rule is
  an option of the query too, Codex has no live equivalent, and the agents
  that lack the tools are exactly those whose worker predates them; a
  restart between turns, conversation kept, covers all of them.
- **Not verified:** Install Chromium on a Linux Runner. Playwright's
  download works there, but Chromium also needs system libraries that
  `playwright install-deps` installs with `sudo`; the Runner does not run
  that, and what the person sees when they are missing is the service's own
  launch error. A Mac whose network blocks Playwright's download host cannot
  install Chromium from Settings either.
- Chromium is not bundled with the app (above): the first browse on a fresh
  installation needs the one click and a download.
- Computer control: [COMPUTER_CONTROL.md](COMPUTER_CONTROL.md).

### Fill a login with 1Password

With a login-fill extension installed, approve **Fill a login during browser takeover**. Install 1Password CLI on the Runner and enable desktop app integration in 1Password settings. During **Take over**, focus a username or masked password field on an HTTPS page. Expand **Fill with 1Password**, paste the Login item’s private link or enter its ID, choose the field and click **Fill field**. Approve the item, field, and destination in the Lazybox request card before the Runner reads the item. Each fill needs a fresh approval, including repeat uses of the same item. Approve the CLI request in 1Password if prompted. Submit the form yourself. Each field requires an explicit fill.

The Runner checks the Login’s saved website against the exact HTTPS origin, including the port. The browser checks the destination again before filling. Cross-origin frames require their own top-level login page. The extension enables an owner control and receives no vault data.
