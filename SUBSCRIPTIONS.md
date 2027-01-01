# Multiple subscriptions and work continuation

V2 must support several configured provider account/subscription profiles and continue work when the current profile has no usable capacity. Switching can use verified native resume or an explicit checkpoint handoff. Account availability and work identity are separate concerns.

This requirement applies from the first agent contract. Provider-specific account isolation, login, and resume mechanisms must be verified before implementation advertises them as supported.

The implementation preserves inherited native settings and credentials by
default. On 2026-10-29 the user explicitly requested once-only enrollment and
rotation among saved subscriptions. On 2026-11-17 automatic rotation left the
core ([CLAUDE_COMPLIANCE.md](CLAUDE_COMPLIANCE.md)): the core keeps several
accounts per provider, chosen explicitly per conversation, and switching by
itself at a limit is an extension's **account policy**
([EXTENSIONS.md](EXTENSIONS.md#account-policy)), off until the person adds and
allows one (Lazybox bundles *Subscription Management*, not installed). Without a
policy (fresh state) a conversation's pool is empty, and a pool saved with a
conversation switches nothing: the rotation supervisor asks at every limit whether a policy
covers the provider. With one, a new conversation's pool is the policy's
ordered accounts, or every other signed-in subscription (enrolled, isolated
profile) of the same provider, sorted by ID and capped at 16. Two opt-outs
narrow it: **Settings → Subscriptions → Automatic switching** takes one account
out of every new conversation's pool (`RunnerSettings.rotation_excluded_profile_ids`),
and unchecking **Switch subscriptions automatically** when starting a
conversation keeps that one on its selected account (`RunnerOptions.no_rotation`,
saved with the conversation). An explicit `RunnerOptions.rotation_profile_ids`
or configured `defaults.rotationProfiles` still wins, and a configured empty
list disables the default. The pool is resolved when a conversation starts;
subscriptions added or excluded later apply to conversations started afterwards,
and a resumed conversation keeps its saved pool. An empty pool leaves account
selection unchanged. No implicit provider change, global logout/login, or
API-key fallback is used.

Claude is different ([CLAUDE_COMPLIANCE.md](CLAUDE_COMPLIANCE.md)). The
recommended credential is an Anthropic API key the person saves in Settings →
Agents & workspaces → Claude (`SetClaudeApiKey`, kept in
`<state>/secrets/anthropic-api-key`, `0600`): the `claude-default` account's
agents get it as `ANTHROPIC_API_KEY`, every other Claude credential and any
inherited endpoint (`ANTHROPIC_BASE_URL` and the like) removed.
Without one, `claude-default` runs on the person's own Claude Code sign-in.
Claude subscriptions saved through Lazybox's own sign-in start only with
`RunnerSettings.claude_subscription_sign_in` on (off by default), and Lazybox
imports no Claude subscription token.

## Implemented local Runner path

`internal/runner/rotation` supervises provider processes inside the same Engine
and execution ID. Account failures arrive as structured provider events. On
subscription exhaustion, throttling, or authentication failure it selects an
eligible isolated profile of the same provider, cancels the old attempt,
confirms native process exit, then continues the conversation on the new
account. Model, explicit permission selection, gateway, Collection lease,
command IDs, operation receipts, and queued messages stay with the execution.

When the provider adapter can carry the native conversation
(`agent.SessionCarrier`), the switch resumes it under the new account with its
whole history. Claude does: its conversation is
`CLAUDE_CONFIG_DIR/projects/<project>/<session>.jsonl` plus the `<session>/`
directory of its sub-agents' transcripts, which hold no credentials; once the
old process has exited the Claude adapter copies exactly those into the new
account's directory and the new process opens with `resume`. Verified on
2026-12-07 with Claude Code 2.1.333: a session written under one account
resumed under an account of another organization with its history, sub-agent
reports and signed thinking blocks intact. Nothing of either account's sign-in
is read or written. If carrying or the resumed start fails, the switch falls
back to a fresh native conversation with a bounded portable checkpoint. Codex
has no carrier yet and always uses the checkpoint. A resumed conversation
still gets a short checkpoint (what changed, the stopped sub-agents, Runner
evidence), without repeating the history.

The checkpoint contains public conversation text, retained command metadata,
and current Collection HEAD/status observations. Missing/truncated source
facts are explicit. The successor must inspect current work before acting;
completed edits and external actions are not replayed. Images are not copied
into the text checkpoint. Old native approvals and child IDs are scoped to
an attempt and cannot be reused by a replacement process.

Sub-agents (the provider's in-process children, such as Claude's Agent tool)
run inside the native process, so a switch stops them; no new account can
inherit a running one. The rotation layer keeps, from the events it relays,
the sub-agents still running (durable across a Runner restart). Every
switch's checkpoint has an `INTERRUPTED SUB-AGENTS` section: each one's id,
name and kind, last activity and step, the worktree or branch it reported (or
that it asked for its own worktree, whose path Claude reports only when a
sub-agent finishes), and a summary of its task, saying that it was stopped and
must be restarted deliberately if still needed. Automatic rotation proceeds
while sub-agents run (they share the exhausted account) and names them the
same way.

Account availability is retained under the configured Runner state directory.
Native reset times permit a later probe. A throttled account without a native
reset receives a 60-second probe delay; exhaustion with no known reset stays
unavailable until a subsequent provider observation. Unknown errors, context
limits, local turn/budget limits, billing problems, and retry-in-progress
notifications do not trigger rotation. If no account is eligible, the
conversation stops at the limit and says so; the Runner itself runs no timer to
resume it when capacity returns.

### Switching on request

The owner can move a running conversation at any time (`SwitchSubscription`,
owner only; agent and terminal credentials are refused). This explicit switch
is core and needs no account policy; `enable_rotation` does. It uses the same
attempt mechanism as automatic rotation, in the same execution: the old native
process is closed before the new one starts, credentials are resolved first so
a profile that cannot start never costs the running agent, and the new account
starts from the same portable checkpoint. An interrupted request (the
conversation stopped at a limit, or a turn is running) is continued at once; an
idle conversation starts no turn, and the checkpoint travels with the next
message instead (durable across a Runner restart). Choosing the conversation's
current subscription after its reset continues the same native conversation in
place. The person may pick a subscription whose last observation is a limit:
a refusal comes back as a limit again.

A switch to another subscription while sub-agents run is refused
(`FAILED_PRECONDITION`, naming them) unless the request sets
`stop_subagents`, the person's choice to stop them. The client asks first:
"2 sub-agents are running", with **Switch when they finish** (it switches,
once, when the last one ends, while the conversation is open) or **Switch now
and stop them**. Retrying on the current subscription keeps them running.

At an account limit (exhausted, throttled, sign-in or billing) a conversation
still accepts messages: they are journaled once, wait in the queue and are
delivered after the switch or the retry, after the interrupted request. No
operation is replayed. Other faults still refuse messages until reconciled.

A message held because a model change failed (`model_required`) was never
sent, so a switch interrupts nothing: the new subscription starts on the
chosen model and the held message goes to it first, once, with the checkpoint.
The current subscription cannot be chosen; that takes another model. Claude
reports why a model change failed only as text, so such a failure, even a 429,
records no limit and starts no automatic switch. Automatic switching asked for
with a switch is saved only once the switch succeeds.

`SetSessionRotation` (refused without an account policy when turning it on)
turns automatic switching on or off for a running conversation (its pool is resolved as for a new conversation on its current
subscription, honouring Settings exclusions, and saved with it). With
`all_sessions` it applies to every running conversation of the provider that
did not opt out when it started, and turning it on takes the provider's
subscriptions back into automatic switching in Settings.

In the conversation, an automatic switch is one quiet line ("Switched to Work ·
Personal is back at 6:00 PM"). Without one, a single card names the limit and
when the subscription is back ("back at 6:00 PM (in 2h 10m)"), offers **Switch
to** the best other subscription first (a picker when there are several, with
each one's state and reset) and **Wait for reset**. Only while an account
policy covers the provider does it also offer **Always switch automatically**
(the first time, one question offers it for every conversation). Waiting continues the request on the same subscription
at the reset while the conversation is open in a window, or the next time it is
opened; this is the client's timer, not the Runner's. The session ⋯ menu, the
subscription in the conversation's header and `/subscription` open **Switch
subscription…** at any time. Provider tokens are never shown.

Every list of subscriptions has one order (`subscription-groups.ts`, with
`orderSubscriptions` in `subscription-model.ts`): grouped by provider (Claude,
Codex, then each ACP agent by name) under a small header with its icon, and
within a group the current one first, then the available ones, then those not
known to be limited, then the limited ones, by name within each. One group
shows no header. That is Settings → Subscriptions, the switch dialog and the
limit card (the conversation's own provider only: a conversation cannot move
across providers), and the account pickers of New conversation, New task, a
start request and Missions (`<optgroup>`s when they mix providers); a limited
one says when it is back.

Every surface says when a limited subscription can be used again the same way
(`backAt`/`comeback` in `subscription-model.ts`): the conversation card and
header, the switch picker, the Inbox line, and **Settings → Subscriptions**. A
subscription limit lasts until every account-wide window at 100% has reset, so a card is back at the
latest of those resets ("Back at 6:00 PM (in 2h 10m)"), updated each half
minute. Once that time has passed the report is stale: the card says "Should be
available again — checking…", refreshes that subscription's usage once by
itself, and shows what the provider reports now. A window whose reset has passed
shows "Reset" instead of a stale percentage. With no reported reset time the
card says so. An available card names only its next reset, of its most-used
window. Claude model and OAuth-app windows stay visible. Filling one leaves
the subscription eligible for other work.

Opening **Settings → Subscriptions** refreshes usage for each managed
subscription with a private sign-in. The page shows the last report while
the provider is contacted, and an individual card can still be refreshed.
The conversation’s limit card also has **Refresh** to check the current
provider’s managed subscriptions and update the available choices; the
**Switch subscription…** dialog has the same check as a refresh icon in its
header.

**Mark available** (`ClearSubscriptionLimit`) is the owner's override of a
recorded limit, offered on limited rows of **Switch subscription…**: at once
when the reset has passed and only the report is stale, after a confirmation
while the report still says limited. The Runner records the account as
available and clears full account-wide windows. It retains scoped windows. The next provider
report replaces that either way. It works on a CLI sign-in too, since it asks
the provider nothing. Sign-in and billing problems are not limits: the Runner
refuses them (`FAILED_PRECONDITION`), as it does an account with no limit.

Use **Settings → Subscriptions → Add subscription** in the main workspace,
or enroll a Codex account on the Runner host using `lazybox account-login` as
described in [Running](RUNNING.md#enroll-subscriptions-once). Codex uses its
native login with an isolated `CODEX_HOME` and an explicitly selected file auth
store. Claude, only with Claude sign-in in Lazybox on, runs its native
`auth login --claudeai` command with a private `CLAUDE_CONFIG_DIR`. Lazybox opens the native browser URL; Claude owns the local
callback, code exchange and credential persistence. A fresh `auth status`
process must confirm `claude.ai`, a saved login and the expected config directory
before the account is registered. The native login is reused when switching.
Only permission and sandbox preferences are seeded from existing user settings;
auth and account metadata are not copied and the source settings are never written.
The setup-token import is refused for Claude (Lazybox may not store a Claude.ai
credential). An account imported that way earlier keeps working while Claude
sign-in in Lazybox is on, marked *Imported token; not recommended* with
**Remove** in Settings. A Runner state that already had Claude subscriptions
saved, or automatic switching on, keeps them working: the migration carries
Claude sign-in in Lazybox over on and installs and approves Subscription
rotation ([CLAUDE_COMPLIANCE.md](CLAUDE_COMPLIANCE.md#existing-setups-keep-working)).
Settings reloads the registry live; no Runner restart is required. Existing
profiles are never overwritten. Credentials stay out of profile metadata,
journals, RPC responses and checkpoints.

### Finishing a Claude sign-in in a terminal

Claude may email a sign-in link. Opened in another browser than the one the
sign-in started in (a mail app's default browser, a private window), Claude's
page says *Use verification code to continue* and shows a code for "where you
first tried to sign in": Claude's local callback never comes, and the sign-in
waits until it times out.

So the Runner runs Claude's `auth login`, unmodified, in a terminal of its own
from the start (place `subscription-sign-in`, owner `lazybox-runner`: no
workspace lists, closes or credentials it, and none is needed to add a
subscription). Lazybox's `BROWSER` hook still hands the sign-in page to the
browser as before. The enrollment names the terminal (`terminal_id`), so any
window finds it by its id. **Finish in a terminal** shows it in the dialog: it
is the same sign-in attempt, so the link Claude prints there opens that
attempt's page in any browser, and the code it shows (**Copy code**), pasted at
Claude's prompt, completes it. The 6-digit number from Claude's email is not
that code: it goes into the Claude page where the email was typed. When Claude
exits signed in, the enrollment confirms the account exactly as after the
browser (`auth status`, the expected folder, and for **Sign in again** the
expected address). The terminal goes with the sign-in: cancelled, failed or
done, it is hung up. Each sign-in starts its own terminal, with no request key
a client could reuse. Lazybox never reads the code
([CLAUDE_COMPLIANCE.md](CLAUDE_COMPLIANCE.md#what-changed)).

### Signing in again

A card whose sign-in is gone (**Sign-in required**) has **Sign in again**, which
starts the provider's sign-in for that subscription and names the address to
use (`AddSubscriptionRequest.profile_id`, enrollment `sign_in_again`).
For renewals and additional managed accounts with the same provider, Settings
waits for a browser choice. On Mac, **Open Chrome Incognito** asks Google
Chrome to open the validated provider URL in Incognito. If launching fails,
Settings leaves the choice to the person. **Open sign-in page** uses the
default browser. **Copy link** supports other private windows and profiles
for browser sign-in. A device code still goes on the provider's device page.
Lazybox cannot see which account a browser will authorize in advance. The
provider signs in inside the subscription's own private folder, so its ID,
name, settings and the conversations on it stay. Cancelling, failing
or timing out never removes the subscription or its folder. The Runner:

- refuses a subscription it has not seen signed out (`auth_required`), CLI
  sign-ins, and imported tokens;
- reads the subscription's usage first, since another Runner sharing it (Dev
  and Working) may have signed in meanwhile: a login that works is kept and
  nothing opens. When the provider cannot be asked, the sign-in goes on; when
  this Runner did not ask (it is closing, or already checking four
  subscriptions), the sign-in stops and asks to try again;
- refuses a subscription another Runner sharing the account store has
  removed: it re-reads the saved list once it holds the folder, since this
  Runner's own list only learns of additions;
- asks for the same Claude gate as adding one
  ([CLAUDE_COMPLIANCE.md](CLAUDE_COMPLIANCE.md)); with it off the card has no
  button;
- runs one sign-in per subscription at a time, across every Runner sharing it
  (`accounts.LockSignIn`, a file lock beside the folder), and refuses **Remove**
  meanwhile. One started right after a cancelled one (another sign-in method)
  waits for that one's process to close;
- passes the known address to Claude (`auth login --email`, a hint), and
  afterwards compares the address the provider reports (Claude `auth status`,
  Codex `account/read`) with the first one this Runner saw. Another account is
  signed out again (`auth logout`, `account/logout`) and the sign-in fails with
  `wrong_account`, naming both; so is one the provider does not name. A sign-in
  that was cancelled, timed out or could not be confirmed is checked too, since
  the provider may have saved it. With no known address nothing is compared.
  Each question to the provider has its own time limit and is still asked while
  the Runner shuts down. Signed out means Claude reports no login left, however
  `auth logout` exits (it can remove the login and fail to confirm the
  revocation). A login that cannot be undone is recorded as `wrong_account`,
  and marked beside the folder (`accounts.MarkUnconfirmed`,
  `<id>.unconfirmed`) so every Runner sharing it starts no agent on it. A
  sign-in confirmed as the subscription's address, a sign-out, or a usage
  report naming that address or no login lifts the mark.

The first address seen for a subscription stays its address
(`accounts.State.Observe`). A report naming another one, from any source, is
not recorded as this subscription's: the card keeps its address and usage and
reads **Sign-in required** (`wrong_account`) until a report names the right
address or the provider reports no login at all. Until then no new agent process
starts on it (a new conversation, a resume or a switch); one already running
goes on. Addresses are compared, not organizations: one address in two
organizations is not told apart. An account whose address changes at the provider is added as a new
subscription.

On success the account reads available at once, then its usage is refreshed.

Managed enrollment can live outside execution state through `subscriptionState`.
Working and Dev can [select one existing account store](ENVIRONMENTS.md#share-saved-subscriptions-between-working-and-dev),
preserving provider home paths and saved native logins without copying tokens.
New registrations are visible to both Runners and survive either Runner's
restart. Session history and quota observations remain per Runner; refreshing
usage queries the same saved provider account from each environment.

Tokens can expire or be revoked; ordinary account rotation does not re-login,
but invalid credentials still require a human to renew them. The default/shared Claude Keychain login is never selected for a managed
account. Native cross-account resume remains unverified and is not used. Two paid subscriptions and their
live reset/rotation behavior have not been tested in this environment.

Codex handoff carries the original native model and approval/sandbox settings.
Custom named permission profiles cannot be reconstructed from the legacy
sandbox response alone. Their automatic handoff is refused rather than
substituting another account's default policy.

## Settings and provider usage

The main workspace Settings page starts with a Subscriptions tab. It lists
named profiles, native availability, provider plan when supplied, usage windows
and reset times. Only Runner-enrolled accounts appear here as subscription
cards. Under them, ACP agents that share one account are grouped
(`SharedCredentials.tsx`). Today that is **Google**: Gemini CLI and
Antigravity. Antigravity uses Gemini CLI's `GEMINI_API_KEY` when it has none
of its own ([ACP.md](ACP.md#providers-and-profiles)). For each agent the group
shows where its key comes from, by name only, plus the command that signs it
in on the Runner. It shows no usage, because neither agent reports any. Existing local
CLI sign-ins remain read-only references for session startup; Settings cannot
refresh or enroll into their stores. Viewing Settings does not start or stop
coding sessions. Refresh state is per subscription: one pending refresh disables
only its own button. Other accounts remain independently refreshable; errors
and previous observations remain scoped to the account requested.

Codex signs in through public app-server RPCs in the profile's own
`CODEX_HOME` with the file credential store, in one of two ways
(`AddSubscriptionRequest.sign_in_method`, echoed on `SubscriptionEnrollment`):

- **Browser** (the default): `account/login/start {"type":"chatgpt"}` returns
  `{loginId, authUrl}` and no code. The client opens `authUrl` through the
  host's sign-in opener; ChatGPT redirects to Codex's own loopback listener
  (`127.0.0.1:1455`, or Codex's fallback port when that one is held), and
  Codex writes the credentials into the profile. It therefore works only from
  a browser on the Runner's computer. Cancel sends `account/login/cancel
  {loginId}` before the app-server is closed, freeing the port.
- **Device** (`"device"`): `account/login/start {"type":"chatgptDeviceCode"}`
  returns a verification URL and a one-time code to enter on any device.

Both complete with the same `account/login/completed` notification, matched by
`loginId`; other notifications (such as `remoteControl/status/changed`, which
can precede a response) are skipped. Verified against codex-cli 0.169.0
(`TestRealCodexBrowserSignInStartsAndCancels` starts and cancels a browser
sign-in in a scratch `CODEX_HOME`). The client starts with the browser when
its page is served from loopback or the desktop app's origin (the owner's
windows, on the Runner's computer) and with a code otherwise; either way the
person can switch, which cancels the waiting sign-in and starts the other for
the same account. Claude has only the browser and refuses `"device"`.
Successful sign-in commits the profile into the live registry and closes the
dialog; cancellation registers nothing.
Refresh uses `account/read` and `account/rateLimits/read` without starting a
thread or model turn. Separate native quota buckets remain separate.

Claude enrollment opens its provider-owned browser flow directly from Settings.
There is no terminal instruction or token field. The native callback currently
requires the browser and Runner on the same machine; remote enrollment needs
its own supported callback transport. Quota windows arrive from structured SDK
`rate_limit_event` reports during activity and from **Refresh usage**. Refresh
uses the SDK's (0.3.311 to 0.3.330, response type unchanged) experimental
`usage_EXPERIMENTAL_MAY_CHANGE_DO_NOT_RELY_ON_THIS_API_YET` method with
`skipBehaviors: true`, no prompt, no tools/hooks and no persisted conversation.
This version-pinned adapter keeps 0–100 usage percentages separate from event
fractions. Missing windows stay unavailable; failed refreshes retain prior
observations. A refresh of an account whose Claude login is gone (signed out
or revoked: no plan limits, and Claude Code's `accountInfo` reports
`tokenSource: "none"` with no email, API key or third-party backend) records
`auth_required` (reason `not_signed_in`), so the card says **Sign-in
required** instead of "Available" with a failed refresh; its windows are kept.
An unknown identity is never read as signed out. Primary allowance exhaustion
marks the profile exhausted unless the provider reports extra usage enabled;
model-specific limits remain separate.

Claude reports Fable's weekly limit under two names: `model:Fable` in a usage
query and `seven_day_overage_included` in a live event (Claude Code labels it
"Fable limit"). The Runner keeps it once, as `model:Fable`, in new reports and
in those already saved, so a refresh updates it and its usage never counts as the
whole account's.

A request Claude rejects at one model's limit (Fable, Opus, Sonnet, or any
`model:<name>` limit; the event names it) fills that limit and leaves the account available to other
models. Any limit or billing problem the whole account already had stands.
The conversation still stops as `exhausted`. The Runner gives that limit and
its reset to the vaguer errors that follow (sub-agents' too) until a request
gets through or the turn ends, and the conversation keeps them until it
switches or another model is chosen. For it, automatic
switching, `continueIn` and the limit card count that limit like the whole
account's (`AccountObservation.ModelLimit`, `modelLimit`). Automatic switching never uses a subscription out of the same model, so two
of them never switch back and forth. Switch subscription marks such a
subscription and still lets the person choose it.

Choosing another model continues the conversation at once when the model
does not draw on that limit (`agent.LimitLiftedFor`): Fable's allowance used
up, `/model claude-opus-5-5` lifts the stop on the same subscription and
delivers the messages that waited. Another model of the same family, a limit
of the whole account, or a limit named for that model keeps the conversation
waiting, and so does a `model:` limit that names no model. When the
refusal's name is no longer known (a conversation stopped before this rule),
the windows decide, and only if they show the account itself has room: an
account-wide window reported and none full, and every full window another
model's. An exhaustion no window shows (credits, say) never lifts. A model
change that lifts nothing still forgets the previous model's limit when the
new model does not draw on it. Where the model can change mid-conversation,
the limit card says a model other than the limited one continues now.
The one-line summary ("61% used") is the most-used
account-wide window that has not reset since it was reported.
The experimental method may change on an SDK upgrade and must be revalidated.
Live queries on two isolated saved accounts returned weekly quota successfully.
The earlier `/usage` slash-command probe reported session costs, but did not
establish that the SDK lacked an independent quota method.

Codex device sign-in requires the ChatGPT Security setting that allows device
codes; in a Business or Enterprise workspace only an admin can enable it. A
provider rejection naming that setting fails the enrollment with
`error_code: "device_sign_in_disabled"` and one line saying so; the client
offers **Sign in with the browser instead**. When Codex cannot bind its
callback port, the browser enrollment fails with
`error_code: "sign_in_in_progress"`, and the client offers a code instead.
Before that, Codex itself sends `GET /cancel` to whatever holds 1455 (meant
to stop a `codex login` waiting there) and then falls back to 1457; it
fails ("failed to start login server: Port 127.0.0.1:1457 is already in
use") only when both are held. Both behaviours were observed with codex-cli
0.169.0 and a scratch `CODEX_HOME`.
**Copy code** copies the exact one-time code through the native desktop clipboard
and confirms success; codes remain absent from persisted view state.

Enrollment is idempotent. Clients retain only a non-secret request reference
to recover lost acknowledgements. Tokens, one-time codes and sign-in URLs are
absent from saved client view state and ordinary Info metadata. Registered
profiles survive Runner restart; incomplete login processes do not. A sign-in
still waiting after 10 minutes is stopped and reads `expired` ("The sign-in
took too long and was stopped"), as does one a restarted Runner no longer
has; one whose account was saved reads `added`. Completed
requests can be reconciled from saved metadata without replaying a token.
Credential renewal/removal UI and distributed Hub account management remain
subsequent work.

## Core records and ownership

An account profile identifies a configured provider account/subscription context. Record its provider, visible label, credential reference, demonstrated capabilities, availability observations, and selection policy. Several credentials may represent the same subscription; profile count must not be treated as independent capacity without account identity evidence.

A participant is a human or agent. An account profile is the execution credential context. Preserve who requested work and who owns it when the account profile changes. Do not impersonate another participant by switching subscriptions.

Each execution attempt is pinned to a profile and records which profile was actually used. In a future distributed deployment the Hub owns shared eligibility and availability. The current local Runner owns the explicit pool and resolves the selected profile's credentials, starts the provider context, and reports execution facts. Credential material stays out of ordinary work events, logs, checkpoints, and UI state.

`internal/accounts` owns the profile and selection vocabulary. Runner adapters implement verified provider isolation and continuation; `internal/runner/checkpoints` owns explicit handoff records. Generic policy, queueing, and history remain outside individual provider adapters.

## Detecting unavailable capacity

Distinguish subscription exhaustion, a temporary rate limit, invalid or expired authentication, a model restriction, a transient provider failure, and unknown failure. Preserve the provider evidence and confidence of the classification. An arbitrary failure must not trigger a fleet-wide account rotation.

Policy can select another eligible profile, wait for capacity to return, or request a human decision. A work item waiting for subscription capacity remains visible and retains its assignment and evidence. Account availability observations include their time and any known retry/reset time.

Selection respects configured eligible profiles, provider/model capabilities, available concurrency, and the authorizing participant's scope. The UI shows waiting, switching, resumed, transferred, and failed states separately.

## Continuation order

1. Record why the current profile cannot continue and reconcile the current turn and pending operations.
2. Select an eligible replacement profile through policy or an explicit human choice.
3. Establish that the predecessor is stopped or otherwise fenced from conflicting writes and integration. A timeout does not prove that a process stopped.
4. Attempt native continuation only when the provider integration has demonstrated resume under the replacement credential context.
5. If native continuation is unsupported or fails, prepare an explicit checkpoint and start a successor session with that checkpoint and access to retained artifacts and output.
6. Record the successor account/session/attempt and whether the continuation was native resume or a handoff. Keep the same shared work identity.

Changing a provider login may leave its native conversation resumable; it is a provider-specific behavior to test. Native session IDs may be scoped to an account, local profile directory, machine, or provider version. Do not assume portability merely because a session file exists.

## Credential isolation

Enrollment creates new directories under the configured Runner state root.
Codex pins `cli_auth_credentials_store="file"` for login, quota reads and agent
execution, avoiding a shared system credential store. Claude uses a private native subscription login (or an explicitly imported
token). Login/logout commands are disabled in coding processes; only the
separate enrollment subprocess enables login. Native `BROWSER` integration
hands the provider-generated URL to the client through a temporary private
file, which is removed after reading and on cancellation. Raw CLI auth output
is discarded. Inherited auth environment variables are
removed only from those child environments. The Runner does not set global
environment variables, rewrite shell configuration, or run global login/logout.
Local auth directory aliases, including symlinks, are rejected.

Claude documents separate config directories for claude.ai accounts, but
[Console keyless sign-ins are an exception](https://code.claude.com/docs/en/authentication#log-in-with-multiple-accounts).
This integration uses subscription tokens; it does not enroll Console keyless
accounts. Tests verify unchanged canary auth/config files and modes, explicit
private native-login writes, and refusal to refresh inherited local accounts.
Actual macOS Keychain mutation monitoring and live multi-account login remain
unverified.

Pin a session to its own verified credential/configuration context. Switching one execution must not silently log out, redirect, or invalidate sibling executions using another profile. A global logout/login is not a concurrency-safe implementation unless the integration proves isolation or explicitly serializes affected use.

Record support per adapter: isolated concurrent profiles, serialized switching, or unsupported. Report limitations to scheduling and UI. Test switching one profile while another execution remains active.

## What subscriptions share

A subscription decides which account pays; what is the person's is the same
on every one. Credential isolation keeps each subscription in its own
configuration directory, and the provider also keeps the person's own things
there, so without sharing each subscription would learn and keep its own
memory, skills and instructions. Before an agent starts on a subscription
Lazybox keeps, the Runner shares them through one store beside the
subscriptions (`SubscriptionState/shared`, `accounts.Share`):

| What | Claude | Codex |
| --- | --- | --- |
| Skills (`skills/*`, not `skills/synced`, the account's own) | linked to the store, the person's Codex skills included | linked to the store, the person's Claude Code skills included |
| Skills chosen from a skill source ([SKILLS.md](SKILLS.md)) | linked to the store | linked to the store |
| User instructions | `CLAUDE.md` linked | `AGENTS.md` linked |
| Sub-agents, slash commands, output styles | `agents/*`, `commands/*`, `output-styles/*` linked | — |
| Settings: hooks, permissions, model and other preferences | `settings.json` linked to the person's, without account keys | not shared (`config.toml` mixes providers and credentials) |
| Auto-memory | the session's `autoMemoryDirectory` is the project's shared memory | — |
| MCP servers | the Runner's list and the person's own ([MCP.md](MCP.md)) | same |

**The person's own configuration is the first layer** (`accounts.Personal`,
located as the tools locate it: `CLAUDE_CONFIG_DIR` or `~/.claude`,
`CODEX_HOME` or `~/.codex`). Its instructions, skills, sub-agents, commands
and output styles are linked into the store wherever the store has none of
that name, so a subscription that never had them reads them, and a change
the person makes reaches every subscription. Its `settings.json` is copied
to the store at each agent start without the keys that belong to an account
or carry a credential (`env`, `apiKeyHelper`, `forceLoginMethod`,
`forceLoginOrgUUID`, `awsAuthRefresh`, `awsCredentialExport`,
`otelHeadersHelper`, `primaryApiKey`), nor Lazybox's own connectors setting
or plugins (`enabledPlugins`, `extraKnownMarketplaces`: plugins are not
shared). A subscription's own `settings.json` is moved to `shared/backups/`
and replaced by a link to that copy. If the person removes their
`settings.json`, the store's copy goes too, and each subscription gets its
own back (the newest kept aside) at its next agent start, before the agent
runs; one that had none is left with none, never a dangling link. The person's directory is read, never
written. Where the store already holds a subscriptions' version of an entry,
that version stays the shared one and the difference is logged. Lazybox's own
session settings (permission mode, connectors) still apply on top, and a
reviewer reads no settings at all.

- **Memory.** Claude Code refuses to read memory through a link, so the
  session is pointed at the store with its `autoMemoryDirectory` setting,
  keyed by the project's repository root (every worktree of a repository
  shares one memory): the root's path made readable plus 12 hex digits of
  its SHA-256, so two repositories never share a memory even where Claude
  Code's own name for them is the same (`/src/foo-bar`, `/src/foo/bar`).
  Memory a subscription wrote before is merged in: files by name,
  `MEMORY.md` indexes line by line. It was kept under Claude Code's lossy
  name, so the first repository to start claims that name
  (`.claimed-by`), and memory under a name another repository claimed is
  never merged automatically (the Runner logs it).
- **Conflicts.** When two subscriptions hold different versions of one
  entry, the newer is kept and the other moved under `shared/backups/`;
  nothing is deleted.
- **Stays per subscription:** credentials, `.claude.json` and `auth.json`,
  transcripts, caches and databases, the account's synced skills, and
  settings when the person has no `settings.json` of their own. A setting a
  session changes in its subscription's `settings.json` lands in the store's
  copy, which the person's own replaces at the next agent start: change
  settings in the person's own configuration. The person's own CLI sign-in keeps its own directory and memory:
  it is theirs, and Lazybox does not move it.
- claude.ai connectors belong to the account and cannot be shared; Lazybox
  lists them per subscription and warns when a switch loses one
  ([MCP.md](MCP.md), "claude.ai connectors by subscription").

New workspace, New task and New conversation check the chosen model’s own
quota as well as account-wide usage. A full model window blocks that model
until reset. The account can still be used with other models.

## Checkpoint contents

**Continue in another agent…** (the conversation's ⋯ menu and header context
menu, also for an ended conversation, and the limit card) opens a new
conversation in the same workspace on any other subscription of any agent
(Claude, Codex, ACP agents) and sends it a text handoff
(`continuation-prompt.ts`): why the work moved (the subscription's limit,
sign-in or billing problem, or the person's choice), the previous conversation
ID, working directory and each repository's branch, prior requests, agent
progress, tool results, queued follow-ups and the draft, and an instruction to
read the shared tree (`git status`, `git diff`, `git log`) before resuming. For
long conversations, it keeps the opening request and prioritizes recent
context. When no other account of the conversation's agent is ready, the
limit card also offers it in one click (**Continue in a new <agent>
conversation**). The card names the account and rechecks its sign-in before
sending. A blocked account stays visible with its reason in **All subscriptions**.
The picker keeps an explicit selection through refresh and requires another
choice if that account becomes unavailable. The original chat stays intact. A busy one is
flagged so two agents do not edit the same files.

The Runner does the handoff (`ContinueElsewhere`,
`internal/runner/continuation.go`): it opens the conversation, names it after
the source, adds where the work stands (`executionEvidence`: commands, the
directory, each repository's revisions and working-tree state) to the client's
brief, and delivers it as a Lazybox `continuation` message linked to the
source. That evidence is a bounded summary (`internal/runner/evidence.go`),
since it travels inside one message: the commands still running, then the most
recent ones up to 48 KiB, each argument cut at 512 bytes, with the number left
out; and 48 KiB of working-tree state shared between the repositories. A
subscription switch sends the same summary. Both conversations keep the link on the Runner
(`Session.continued_from_session_id` / `continued_in_session_id`, persisted
with each attempt and its successors), so **Open continued conversation** and
the source's "Continued in a new conversation with …" line show on every
device. The source keeps its limit card beside that link: it can still
switch subscription, wait for its reset, go on by itself, or be continued in
another conversation again, so a continuation that did not work out (its
brief refused, its agent out of capacity too, or deleted) is not a dead end.
A retry with the same request key returns the same conversation; a brief
that was not delivered comes back as `SessionResponse.warning` and waits in
the new conversation's message box. An account policy with `continueIn`
(EXTENSIONS.md) does the same by itself, with a brief the Runner writes from
the journal, once no account of the conversation's agent can take work.

Capture the objective and criteria, accepted decisions, outstanding questions, completed results, source/base revisions, working-tree state, relevant staged/unstaged/untracked changes, retained command/output references, and running service references. Prefer stable references over copying large transcripts.

On the same Runner, preserve the existing working directory and inspect changes already made. Moving to another Runner additionally requires a verified transfer/reconstruction of required files and artifacts. Replaying the original prompt must not repeat edits or external side effects already performed.

A summary is a handoff, not an exact snapshot of private model state. Record provenance and any omitted or unavailable context. Pending approvals refer to particular provider requests; a successor cannot blindly replay an old approval. Reconcile command and provider-operation outcomes before retrying an uncertain action.

## Validation

The shared conformance suite simulates subscription exhaustion, temporary throttling, expired authentication, failed resume, interrupted switch, and competing profile selection. Verify one active writer, stable work identity, correct profile attribution, and accessible evidence after handoff.

Real-provider verification requires two usable configured profiles for a provider. Exercise both native resume where supported and checkpoint fallback, while a sibling session keeps its original profile. Record exact provider/adapter versions and actual capabilities. Missing profiles mean that path remains unverified; simulated capacity events do not establish that provider account switching works.

For a native Codex package with a sibling `codex-code-mode-host`, a new
hosted session keeps the resolved executable, that helper and
`codex-exec-server` (when present) in its private host directory. This lets
Codex launch helpers on demand even after a package manager removes the
old version. The files survive Runner detach and reconnect. Host cleanup
removes them. New sessions pick up the currently installed package.

This takes effect at launch. If an older process has already lost its
helpers, start a fresh Codex execution. Reconnecting to the same process
cannot restore missing files.

### Agent version updates

Lazybox checks official stable Claude Code and Codex releases on the Runner
when the workspace opens and about every six hours while it is open.
**Settings → Agents & workspaces → Agent updates** shows installed and
latest versions and links to update instructions. Bundled Claude Code is
updated through Lazybox. Version checks send no account details and do not
install updates or restart agents.

In Settings → Subscriptions, filter cards by their reported status. Sort within each provider by availability, account name, or earliest limit reset. Accounts without a reported limit reset follow timed resets.

### Recovery after account changes

When switching to a subscription enrolled after launch, the Runner records its
identity before starting the replacement process. Existing bindings stay pinned.
A saved coding conversation still needs its original account binding to resume.
**Continue with context…** opens an account picker, including the current
configuration of the original account. Confirming starts a separate conversation
in the same workspace and shares the conversation brief, queued messages and
draft text. The original thread stays available. Cancelling shares nothing.

New workspace, New task and New conversation combine the Runner’s reported
usage with its provider program and sign-in checks when available. Older
Runners can fall back to usage alone. They skip accounts at an active limit or needing sign-in
or billing attention. Within the chosen agent a usable remembered account
wins, then confirmed capacity, then accounts with unknown usage. An elapsed
reset can be tried again. Quick start requires the remembered account to
remain usable. Choose another agent explicitly when none of its accounts can
take work.
