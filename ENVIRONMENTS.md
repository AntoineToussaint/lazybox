# Working and development installations

Use separate native apps and separate Runners when dogfooding. A working build
must not execute from the source tree currently being edited.

This page is about developing Lazybox. The **installed release** people use
(a disk image or Homebrew cask, its Runner a launchd service, updates from a
signed feed) is a third, separate installation: see [INSTALL.md](INSTALL.md)
and [RELEASING.md](RELEASING.md). It has its own app identity
(`ai.lazybox.app`), state (`~/Library/Application Support/Lazybox`) and
launchd job (`ai.lazybox.runner`), runs its Runner without Codefly
(`lazybox-runner serve`), and never touches Dev or Working.

## Daily launches on macOS

| Run menu | From a terminal in your clone | What opens |
| --- | --- | --- |
| **developer** | `make developer` | Dev from latest main, with your Dev sessions. Developer Mode defaults to on. |
| **production** | `make production` | Working from latest main, with its own sessions. Developer Mode defaults to off. |
| **fake-setup** | `make fake-setup` | A fresh first run from this checkout with simulated accounts. |

The first two actions fetch main and replace the selected app after validation.
Production updates the local Working installation. It does not publish a release.
A saved Developer Mode preference takes precedence in either app.
Fake setup is the safe default for Run. The separate **test-lazybox-ui** action
serves the agent browser for feedback and screenshots.

## Hot reload while editing

From the repository root on macOS:

```sh
make dev
```

This builds **Lazybox Dev**, starts its own Codefly Runner on allocated ports,
and opens the native app. Its sessions, GitHub connection, workspaces and native
window preferences are independent of Working. Managed subscriptions can use
one explicitly selected shared store, as described below.
Keep the launcher running: closing the window leaves its Runner alive; Ctrl+C
in the launcher stops that Runner and its development watchers.

Dev reloads automatically: Vite/React refreshes UI edits inside Tauri; `tauri dev`
rebuilds and relaunches the native shell when Rust changes; Codefly's go-grpc
`hot-reload` watcher rebuilds and restarts the Runner when Go sources change.
The launcher rebuilds the `lazybox` CLI agents run (`<dev>/bin/lazybox`) from
the same change: it polls `services/runner/code` (Go files other than tests,
`go.mod`, `go.sum`), waits for edits to settle, builds beside the binary and
renames it over, so an agent never runs a half-written CLI nor one older than
its Runner. A failed build keeps the previous CLI and says so; it never stops
Dev. The desktop rereads its selected private endpoint file and adopts the new bearer
on the same resolved origin. No credential is put in the Vite URL or public assets.
Vite binds a loopback port assigned by the OS and serves only UI source/dependencies.
The launcher gives Vite and Tauri the same per-launch script nonce so React's
development startup script can run under the Dev content security policy.
Tauri sends its policy only with pages it serves itself, and Dev's pages come
from Vite, so the Vite server sends the Dev policy with every response: Dev
enforces what a packaged build enforces, plus the Vite origin, its reload
socket and the script nonce.

A launcher that waits for the desktop (managed Dev, Working activation) waits
for a receipt the app writes once a page has rendered with its theme applied
(`apps/desktop/src/ready.tsx`, the `desktop_page_ready` command), not when the
process starts. The report says a themed page rendered, not that the workspace
in it works. A Working app that opens a blank or unstyled window never
reports: the launch fails after five minutes and activation restores the
previous release. Dev's limit is thirty minutes, as it also compiles the app.
UI watchers share the explicit macOS compatibility policy in
[release validation](RELEASE_GATES.md#watcher-diagnostic). The desktop launcher
reports its backend; `LAZYBOX_V2_UI_WATCHER=default|native|polling` overrides it.
The Claude SDK worker recompiles in watch mode; existing worker processes keep
their loaded code until the next session startup.

A backend reload does not stop Dev agents. Each runs in a [session host](SESSION_HOSTS.md)
that outlives the Runner, and the reloaded Runner re-attaches to it. Managed
commands an agent started keep running the same way. History and managed subscriptions remain in
persistent storage. Changing the launcher or dependencies still needs a relaunch.

### Restart the Runner from the app

Settings → **Runner** (also reached by clicking the Runner status in the
workspace header) offers **Restart Runner** for a Dev or Working Runner started
by `make dev` or `make working`. After a confirmation, the Runner
records a restart request in `<environment>/restart-request.json`
(`LAZYBOX_V2_RESTART_REQUEST`, set by `scripts/runner-command.mjs` only for this
launcher) and stops through its ordinary shutdown, detaching agents, managed
commands and terminals exactly as any restart does. The launcher sees the exit,
finds the request, and runs Codefly again; the desktop and the Dev watchers keep
running, and the ownership lock stays held. Any other Runner exit still stops
the environment. A restarted Runner that does not become ready stops it too,
as a first launch would.

The new Runner usually gets a different port. The app follows it without
reloading: Restart Runner arms the desktop to adopt the next Runner its private
locator names (same Runner identity, loopback origin only), so drafts and
selection stay as they were. The workspace shows *Restarting…* rather than a
disconnection, then *Runner restarted*, or the reason a restart was refused.
`RestartRunner` is the owner's alone: an agent's scoped credential is denied,
and terminals hold no Runner credential.

Known Codefly limitation (CLI v0.1.212 / go-grpc v0.1.69): a Go edit that
does not compile exits the launcher instead of waiting for the corrected edit.
Fix the compile error and rerun `make dev`. Successful compilable edits
reload automatically. The agent reports “compile error, waiting for hot-reload”,
but CLI `pkg/orchestration/runner.go` treats the resulting `StartStatus_ERROR`
as fatal through the flow failure sink. Recovery belongs in Codefly's
runtime/flow lifecycle; Lazybox does not wrap it in a second backend watcher.
Reproduce with an idle Dev Runner: introduce a Go syntax error, observe the
launcher exit, then correct it and observe that no watcher remains. An upstream
fix must keep the flow alive for recoverable rebuild errors and successfully
restart after correction, while still reporting fatal startup failures.

## Freeze a candidate and promote it

```sh
make stage
make promote RELEASE=<candidate-id-printed-by-stage>
make working
```

Staging copies source into a new release directory, excluding `.git`, `.cache`, private
`runner.config.json`, `.env` files, dependencies and build output. It installs
locked npm dependencies once, builds the CLI, snippet helper, workers, web assets
and native app, and records checksums of the source, the app, the compiled
worker and the other built outputs (the `lazybox` command, the browser worker
and the phone app). Working
uses the frozen source with Codefly hot reload disabled.

Working candidates use metadata version 4. Promotion verifies the built files;
a pinned version-3 release, which did not record the other built outputs, still
launches.
Version-2 candidates still require their release gate receipts. A pinned
version-1 installation can still launch. Run `make check-release` separately
for release qualification. A failed Working build leaves the current pin intact.
Each stage first sweeps candidates earlier stages left without a `release.json` (failed, or
interrupted before their own cleanup) down to their `gates.json`; the pinned release and the one
before it are never touched.

**Working** runs the frozen source and its bundled native **Lazybox** app.
Codefly builds the Runner from that snapshot at launch; it still requires the
installed toolchain and provider CLIs. This is a local dogfooding workflow,
not yet a self-contained release installer. Source, npm and Go dependency locks
are pinned; installed external tools are not bundled. Fixture checks do not
certify live provider authorization or every resumability path.

Promotion changes only the release selected for the next Working launch. It
neither replaces a running app nor restarts its Runner, copies credentials,
or migrates its database. Restart Working explicitly to adopt a candidate. Stopping the terminal launcher also closes the desktop it started, so the next launch opens the selected release. The
restart keeps running agents. They stay on the binary that started their
session host until they end.
The pointer records the previous release; selecting an older binary is **not**
a database rollback. A backwards-compatible storage version or an explicit
backup/migration procedure is required before downgrading a used environment.

A release records the format of its `release.json`. A launcher that predates a
release's format says so, naming the format and the range it reads, instead of
reporting a damaged release: launch from the checkout that staged it, or update
the older checkout.

Working's app runs from one path, `working/app/Lazybox.app`, whatever release
is pinned: a launch puts the pinned release's app there (checked against the
release's digest, swapped in by renames) and starts it from there. macOS knows
an app by its path. Run from each release's own copy, an update left the old
release's app as a dead tile in the Dock, and a click on it started the old
release again. Only that one path is registered with macOS (`lsregister`);
`make promote`, a managed update, its rollback and every Working launch forget
each release's own copy.

A Dev launch first closes any Dev window still open on this environment's
endpoint from an earlier launch (one whose launcher was killed, or reopened by
hand). Left open, it made the new window hand over to it and exit, and the
launch failed with *Desktop did not finish starting*.

## Codefly-managed Working Runner

The independent service path has passed an isolated macOS native lifecycle
qualification with two start/stop cycles and independent HTTP readers. Actual
native-window lifecycle and live provider execution remain unqualified. It uses
Codefly's `service` API for OS supervision. It does not implement a second
launchd/systemd manager. The current frozen release format supports macOS.

Repeat the live lifecycle check against an existing fully validated release:

```sh
node scripts/qualify-runner-service.mjs <release-directory>
```

This deliberately installs a uniquely labelled test service in a separate
environment, verifies authenticated readiness and listener cleanup, and uninstalls
it in cleanup. Its private report and preserved test state live below
`.cache/service-qualification/`. It does not change the user's Working pointer
or start provider sessions. Inspect `qualification.json` if cleanup fails.

After staging and promoting a validated candidate, stop the terminal Working
launcher, then use:

```sh
make runner-service-plan             # inspect public config; no installation
make runner-service-install          # install definition; does not start
make runner-service-start            # explicitly start the selected release
make runner-service-status
make working-client                  # attach; closing this client leaves Runner alive
```

This requires a Codefly CLI with `service install/start/stop/status/uninstall`
and `--json`. The CLI executable is resolved from PATH, or from an absolute
`LAZYBOX_V2_CODEFLY` override. The service records only resolved public filesystem
locators and an allowlisted toolchain PATH/Go resource limit. Credentials remain
in their existing private stores. An installed definition is bound to the
selected release, compiled worker, executable and public configuration hashes.
Changing that contract requires explicit installation while stopped.
The Runner's arguments are part of it: after an update of Lazybox's source that
changes them (for example the directory of the `lazybox` command agents run),
`working-client` and `runner-service-start` refuse the installed service until
it is stopped, installed and started again.

`runner-service-status` reports supervisor process state; `readiness: not-probed`
is intentional. `working-client` checks the private endpoint's authenticated
Runner Info before opening the app. A process marked healthy by a supervisor
without a product probe is not evidence that the Runner is ready. During startup,
retry client attachment after Codefly finishes building/starting the service.

Restart Runner in the app is unavailable for the service, which nothing would
start again (`--restart never`); Settings → Runners says so. Restart it with
`make runner-service-stop` and then `make runner-service-start`;
agents keep running across that restart too.

Automatic restart and login start are disabled in this slice. They must not hide
the outstanding agent resource-ownership/crash-cleanup gate. (The installed
release's own launchd job, [INSTALL.md](INSTALL.md), does start at login and
keeps its Runner alive: agents outlive the Runner in session hosts, and a
restarted Runner adopts them.) This provides
client-independent lifetime, not crash-safe agent recovery. The service still
needs the installed Codefly/Go/Node/provider toolchain; it is not a standalone
remote installer or a mobile connection mechanism.

Promotion selects a future release; it does not change an installed service.
To adopt a promoted release, explicitly stop, install and start. To remove only
the supervisor definition:

```sh
make runner-service-stop
make runner-service-uninstall
```

Stop/uninstall do not require the release files to remain present. Uninstall
requires a stopped service and leaves product state, credentials and logs alone.
The terminal `working` launcher refuses a Codefly-managed environment, preventing
two launch owners. Uninstall first to return to the terminal launcher. Dev
continues to use its separate terminal/watch lifecycle.

The service label derives from the canonical environment root; use the same
`LAZYBOX_V2_ENVIRONMENTS` for every command. Keep the same public toolchain PATH
when installing, starting and attaching, or reinstall the changed configuration
while stopped. Use a separate test environment for native lifecycle qualification.

## Isolation

If a terminal launcher starts from inside a Lazybox agent, it strips the
parent agent's provider authentication overrides before spawning its Runner.
The Runner then selects accounts from its own subscription configuration.

The default environment root is `.cache/environments`. Choose another once in
`~/.config/lazybox/storage.json` ([Where Lazybox keeps its
data](#where-lazybox-keeps-its-data)); `LAZYBOX_V2_ENVIRONMENTS=/absolute/path`
still overrides it for one command. A custom root must be outside source or inside
an excluded state/build directory, so a snapshot cannot include itself.
`make environments` shows the selected releases and every resolved path, with
where it came from.

## Switch Dev and Working data

Use this once if you develop Lazybox in Working and do your regular work
in Dev. The assignment covers **every workspace** in each Runner, including
conversations, artifacts, settings, local subscriptions and repository
records. Nothing is copied or moved. Existing paths can therefore have
`working` in their name while open in Dev. Shared subscriptions, release
pins, app names, window preferences and the installed app stay in place.

1. Update both channels and the checkout you launch from to a version with
   this feature. Use the same environments root throughout. Check
   `make environments` against `lazybox runners` and note a workspace and
   conversation from each side. Set `LAZYBOX_V2_ENVIRONMENTS` explicitly
   if this checkout defaults to a different root.
2. Use a terminal outside both Runners. Close both desktops and stop both
   launchers. If Working uses the Codefly service, stop and uninstall that
   service first. Let managed builds finish. Session hosts can stay in place.
3. Run `make swap-data`. It checks both stores, workspace paths, registrations,
   launch and Runner locks, and service status. A single `data-assignment`
   marker selects both stores. Running the command again keeps the same
   assignment and refreshes both CLI registrations.
4. Launch Working and Dev again with the updated launchers (`make working`
   and `make dev` in separate terminals). Reinstall the service instead of
   using the Working terminal launcher if needed. Check both Runner names,
   the two conversations, workspace paths and live agent status before
   resuming. In **Settings → Developer Mode**, **Runner default** follows
   the build (Dev on, Working off). Explicit On or Off follows the data.

Subsequent **developer** and **production** builds keep the
assignment if the selected revision supports it. **Run `make restore-data`
before downgrading either channel or launching from an older checkout.**
Older launchers ignore the marker and can silently register the original
data under each app. Older Runners can drop Developer Mode preferences
on save. Record your design guidance and feedback destination first.

To roll back, repeat the shutdown, run `make restore-data` from the updated
checkout, then restart and verify both sides. This restores the original assignment and preserves
any new work. Neither command stops or starts an app.

## Where Lazybox keeps its data

One file says it for every checkout, launcher, the `lazybox` CLI and the
installed app: `${XDG_CONFIG_HOME:-~/.config}/lazybox/storage.json`, beside the
Runner locators. Every field is optional.

```json
{
  "version": 1,
  "environments": "/Volumes/Fast/lazybox",
  "app": "/Volumes/Fast",
  "workspaces": "/Volumes/Scratch/lazybox-workspaces"
}
```

| Field | Moves | Default |
| --- | --- | --- |
| `environments` | Dev and Working run from a checkout: `<root>/dev`, `<root>/working`, `<root>/releases` | `<checkout>/.cache/environments` |
| `app` | The folder the installed app keeps its data folder in: `<app>/Lazybox` (`<app>/lazybox` on Linux) | `~/Library/Application Support`, `$XDG_DATA_HOME` on Linux |
| `workspaces` | Workspaces' git worktrees: `<workspaces>/dev`, `/working`, `/lazybox` | inside each environment |

Worktrees are most of the bytes (a busy Dev holds tens of gigabytes) and can
be recreated from Git; the state (conversations, journals, subscriptions)
cannot. `workspaces` lets them live on another disk, or out of a backup, while
the state stays where it is.

The rules, the same in the launchers (`scripts/storage.mjs`) and the Go
installation package, and tested against one set of cases
(`services/runner/code/internal/installation/testdata/storage-cases.json`):

- `LAZYBOX_V2_ENVIRONMENTS` wins over `environments`, then the default.
- `workspaces` applies to Dev and Working only in the root `environments`
  names. Any other root (a test's isolated one, a second checkout's default)
  keeps its worktrees in `<root>/<channel>/collections`, so two Runners never
  share a worktree folder. Without `environments`, `workspaces` moves only the
  installed app's worktrees.
- `app` and `workspaces` name folders Lazybox keeps a folder of its own in;
  only that child is Lazybox's. `lazybox uninstall --remove-data` deletes the
  child, and only when it holds what Lazybox puts there (its state and
  settings, its workspace store), never the folder you named.
- A `storage.json` Lazybox cannot use (not JSON, no `"version": 1`, a relative
  path) stops every launcher and the CLI with the file named. Nothing falls
  back to the default: that would open an empty Lazybox beside your data.

Two guards keep a changed setting from hiding your data:

- **The Runner refuses another worktree folder** while the one it last used
  still holds workspaces or repositories (it records it in
  `state/worktree-root.json`; a Runner from before the record checks the
  folder it used by default, so setting `workspaces` before the first start
  of an upgrade does not hide them). The workspace records and the
  repository library live with the worktrees, so starting elsewhere would
  open with none of them. Set `workspaces` back, or write the new folder into
  that record to start empty on purpose. The installed app's existing
  worktrees move with `lazybox relocate --workspaces`, which also saves the
  setting ([Move the installed app's
  workspaces](#move-the-installed-apps-workspaces)); Dev's and Working's move
  only with their whole root (`make relocate`).
- **A launcher refuses to start an empty environment beside your data**: when
  the root is this checkout's default (nobody chose it), it holds no
  conversations for that environment, and the environment's locator
  (`~/.config/lazybox/runners/<channel>.json`, written by its last launch)
  names another root that does. That is a launch that forgot the root, or a
  second checkout. A root chosen in `storage.json` or `LAZYBOX_V2_ENVIRONMENTS`
  is never refused; set one to start a separate environment on purpose.

`make relocate` (below) moves the root and saves the new one as
`environments` in `storage.json`, so no later command needs the variable. It
also repairs worktrees `workspaces` keeps outside the root: they do not move,
but their records and Git files name the moved source copies.

`lazybox doctor` shows the installed app's data and worktree folders and where
each came from; `make environments` shows Dev's and Working's.

| Resource | Working | Dev |
| --- | --- | --- |
| Native identity | `ai.lazybox.v2.working` | `ai.lazybox.v2.dev` |
| Native name | Lazybox | Lazybox Dev |
| Runner state | `<root>/working/state` | `<root>/dev/state` |
| Runner config | `<root>/working/runner.config.json` | `<root>/dev/runner.config.json` |
| Worktrees | `<root>/working/collections` | `<root>/dev/collections` |
| Execution source | Checked release snapshot | Current V2 source |

Each launcher has an ownership lock; the Runner separately locks its state.
Codefly allocates independent ports. Tauri namespaces window preferences by
app identity and Runner authority. Credentials are never copied between channels.
Explicitly selected **inherited local CLI** profiles still use the same system
login; isolated environments do not imply separate subscriptions or quotas.

The earlier `make run` / `make desktop` prototype remains separate under its
existing identity and chosen state. These commands do not adopt, move or
modify its sessions or workspaces. Never copy a live state directory. To move
the environment root, see [Move the environments](#move-the-environments).

## Move the environments

The environment root is recorded by absolute path in many places: every
workspace record (its folder, each member's worktree, the source repository's
Git directory), Git itself on both sides of each worktree, the source copies'
ownership records, conversations, checkpoints and saved subscriptions. The
Runner also refuses a path that is reached through a symlink, by design. So a
root moved by hand, even with a symlink left at the old path, does not start:
the Runner stops with `invalid collection record; preserve it for inspection`.

Move it with:

```sh
make relocate FROM=/absolute/old/environments TO=/absolute/new/environments
```

Run it from a checkout that is not itself inside `FROM`. It runs `lazybox
relocate --from … --to …`, which does the move and the rewrite with the
Runner's own packages; no record is edited as text.

**It refuses, and changes nothing, while the root is in use**: a running
Dev or Working launcher (or a stage or managed build in progress), a running
Runner, or any session host that still runs under either environment. A
session host is an agent, a managed command or a terminal that outlived its
Runner ([SESSION_HOSTS.md](SESSION_HOSTS.md)); the refusal lists each one
with its environment, kind, id, label and process id, so you know what would
be left pointing at folders that moved. There is no option that stops them
for you: end them in the app or stop the environment, then run it again. It
also refuses when Working is a [Codefly-managed
service](#codefly-managed-working-runner) (the service is installed under a
label and with paths made from the root: uninstall it, relocate, install it
again with the new root).

**It refuses unsafe paths**: `TO` must not exist or must be an empty folder;
neither path may be a symlink or inside the other; `TO` must be a place a
root may be (outside the source tree, or under an excluded folder such as
`.cache`); and both must be on the same volume. The move is one atomic
`rename`, which exists only within a volume. Moving to another disk is not
supported: there is no verified copy, and a root is never copied while its
records name the old path.

What it does, in order:

1. Takes each Runner's lock and each environment's launcher lock, so nothing
   starts there meanwhile, and writes `relocation.json` in the root (`from`,
   `to`, and the steps finished).
2. Renames `FROM` to `TO`.
3. For Dev and for Working, rewrites the stores whose paths the Runner opens
   again, each through the package that owns it:
   - `runner.config.json`: only the settings that named a moved path; the
     rest of the file is kept as written.
   - `state/repositories/*/source.git/lazybox-source.json`: the source
     copies' ownership records.
   - `collections/.lazybox-collections`: the repository library and every
     workspace record. Then `git worktree repair` runs in each source
     repository for its worktrees (this fixes both sides, whether the
     repository moved with the root or lives outside it), the store is opened
     as a starting Runner opens it, and every worktree is checked as a
     session's start checks it.
   - `state/accounts/profiles.json`: the saved subscriptions' provider homes.
   - `state/sessions.db`: each conversation's working directory. Its last
     activity is not touched, so the conversation list keeps its order.
   - `state/code-checkpoints`: the worktree each checkpoint restores into.
   - `state/repository-requests.json` and `state/conversation-starts.json`.
4. Rewrites `subscriptions.json` when the [shared subscription
   store](#share-saved-subscriptions-between-working-and-dev) was inside the
   root. A store outside the root does not move and is left alone.
5. On macOS, forgets the apps registered at the old root and registers the
   pinned release at the new one.

It prints what it rewrote, anything that needs your attention, and what it
left alone. Afterwards use the new root for every command:
`LAZYBOX_V2_ENVIRONMENTS=/absolute/new/environments`, unless `TO` is the
checkout's default `.cache/environments`.

**If it fails after the rename**, the root is at `TO`, partly rewritten, with
`relocation.json` saying how far it got. Do not start an environment there.
Fix the cause and run the same command again: it sees that `FROM` is gone and
that `TO` holds the journal of this move, and continues from the step that
failed. Every step can be repeated. A failure before the rename leaves
everything as it was. Running the command again after it finished changes
nothing.

**Left as it was.** These record a path as history; the Runner shows it and
does not open it when it starts:

- Command journals and output (`commands/`, `command-output/`). A
  verification checkout that a finished command recorded under the old path
  is not removed automatically.
- Conversation journals (`sessions/*.jsonl`). A file attached to an earlier
  message is recorded under its old path, so its preview in that message is
  unavailable. Messages a stopped agent had queued with an attached file
  (`sessions/*.attach.json`, `*.carried.json`) name the old path too.
- Records of ended terminals (`terminals/`); the next Runner forgets them.
- Scan results (`repository-discovery/`, `repository-catalog.json`,
  `disk-scan.json`); the next scan replaces them.
- Missions and their evidence (`work/`).
- The branch remembered for a repository with no GitHub source whose own
  folder moved (`start-from.json`).
- `releases/` (a staged release holds no absolute path) and `build/` (caches
  are rebuilt as needed).

Two things a relocation cannot carry over. A provider that ties its sign-in
to the provider home's path asks you to sign in again when the saved
subscriptions were inside the root; a shared store outside the root avoids
this. And anything outside Lazybox that names the old path (a shell alias, an
editor's recent folders) is yours to update.

Workspace records still hold absolute paths. Deriving them from the root when
a record is loaded would make a later move need no rewrite, but a pinned
older release must keep reading the records a newer one writes, so that
format change is a separate decision and is not made here.

## Move the installed app's workspaces

The installed app keeps its workspaces' worktrees, with their records and
repository library (`.lazybox-collections`), in
`~/Library/Application Support/Lazybox/workspaces` (`~/.local/share/lazybox/workspaces`
on Linux), or in `<workspaces>/lazybox` when `storage.json` names
[`workspaces`](#where-lazybox-keeps-its-data). Changing the setting alone
does not move them: the Runner then refuses to start, so as not to open with
none of them. Move them, and the setting with them, with the installed app's
own `lazybox`:

```sh
# Quit Lazybox, then stop its Runner service (agents keep running: end them in the app first).
lazybox service stop
lazybox relocate --workspaces ~/.lazybox    # the worktrees go to ~/.lazybox/lazybox
```

Then open Lazybox. `FOLDER` is the new value of `workspaces`, absolute; the
worktrees go to `FOLDER/lazybox`, which must not exist or be an empty folder.
Do not edit `workspaces` in `storage.json` first: the command saves it, after
the move. It is a mode of `lazybox relocate`, not a verb of its own, because it
is the same operation on a smaller folder: one atomic rename, then each store
rewritten by the package that owns it, with the same refusals and journal.

**It refuses, and changes nothing, while the installed app is in use**: its
Runner service is loaded (launchd on macOS, systemd or Lazybox's supervisor on
Linux), its Runner holds `state/runner.lock`, a Runner owns the workspaces, or
any session host of the installed app (an agent, a managed command, a
terminal) still runs. The refusal lists each one, as `make relocate` does.
Nothing stops them for you. It also refuses unsafe folders (a symlink, a
folder inside the one that moves, a `FOLDER/lazybox` that holds something),
different volumes (the move is one `rename`; there is no copy), a
`storage.json` it cannot read, and a setting that would also move Dev's or
Working's worktrees away from workspaces they hold: `workspaces` applies to
them too in the root `environments` names, and this moves only the installed
app's.

It must be the `lazybox` of the installed app (on `PATH` after installing, or
`Lazybox.app/Contents/Resources/runtime/bin/lazybox`): it writes that release's
service definition again. A development build refuses.

What it does, in order:

1. Holds the installed Runner's lock, so no Runner starts meanwhile, and
   writes `workspaces-relocation.json` in the app's data folder (`from`, `to`,
   the setting, and the steps finished).
2. Renames the worktree folder (the one `state/worktree-root.json` names) to
   `FOLDER/lazybox`, creating `FOLDER` if needed.
3. Rewrites the installed Runner's stores, each through the package that
   owns it, exactly as [Move the environments](#move-the-environments) does
   for one environment: `runner.config.json`, the source copies' records, the
   workspace records and library (then `git worktree repair` from each
   repository, the person's own checkouts included, which fixes both
   `<repository>/.git/worktrees/*/gitdir` and each worktree's `.git` file;
   then every worktree is checked as a session's start checks it), saved
   subscriptions, each conversation's working directory, checkpoints and
   pending requests.
4. Records `FOLDER/lazybox` in `state/worktree-root.json`.
5. Saves `FOLDER` as `workspaces` in `storage.json`, keeping every other
   setting as written.
6. Writes the service definition again (`lazybox service install
   --no-start`), so the service starts the Runner with the new folder.

**If it stops after the rename**, the worktrees are in `FOLDER/lazybox` and
partly rewritten, with the journal saying how far it got. Do not open Lazybox.
Fix the cause and run the same command again: it continues from the step that
failed. A move to another folder is refused until this one is finished. A
failure before the rename leaves everything as it was. Running the command
again after it finished changes nothing.

It leaves alone the same history as a root's move (the list under [Move the
environments](#move-the-environments)): a file attached to an earlier message,
command journals, ended terminals and missions keep naming the old folder.
Anything outside Lazybox that names the old folder (an editor's recent
folders, a terminal's working directory) is yours to update.

## Share saved subscriptions between Working and Dev

An ordinary restart already reloads accounts from the same persistent store.
Switching to another environment previously showed an empty account library.
To reuse existing managed logins without signing in again, select their existing
Runner state directory once:

```sh
make share-subscriptions SUBSCRIPTION_STATE=/absolute/existing/runner-state
```

This saves only a store reference in `<environment-root>/subscriptions.json`.
The next Working and Dev launch supplies that store through
`LAZYBOX_V2_SUBSCRIPTION_STATE`; standalone Runners can configure
`subscriptionState` in their Runner config. Without an explicit selection the
existing per-Runner default remains compatible. Both channel builds must support
shared subscriptions; an older pinned release is rejected instead of silently
opening an empty account list. Stage and promote an updated Working release.

Account registration and private provider homes stay at their original paths.
This matters for native authentication that can bind credential storage to the
config directory. No tokens, provider settings, permissions or system CLI
credentials are copied or overwritten. New enrollments use this same store;
Settings reloads its registry so another Runner's completed enrollment appears
without restarting. Atomic writes and the existing cross-process enrollment lock
protect registration. Pending browser login flows remain on the Runner that
started them; quota observations remain per Runner and can be refreshed there.

Selection refuses to hide existing channel-local subscriptions or replace a
different shared-store selection. Merging multiple populated account libraries
is not implemented. Shared subscriptions share the provider's allowance too;
sessions, workspaces, GitHub connections and release selection remain separate.

Native windows, pages and drafts are now keyed by a persistent Runner ID stored
in the session database, not its temporary port or bearer. Native view data is
saved privately beside native window layouts; it survives a changed Dev Vite
origin. Separate Working/Dev identities and state retain separate personal views.
Old layout files remain intact; first adoption of the stable identity starts a
new scope instead of guessing which old authority's private drafts to import.
Individual view entries are limited to 256 KiB, with a 4 MiB total budget; failed
writes are visible. An unreadable view file is retained and reported. Attached files and large pasted boxes save asynchronously, beside the view data
in `draft-files-<scope>/` (one private file per draft, removed with it), so they
also survive a changed origin. Their names are in the view entry. If a file could
not be saved, or the window closes before the write finishes, the composer asks
you to reattach it. In a browser these files stay in the origin's IndexedDB.

The selected private locator is reread in both Dev and Working, and a different
Runner identity is rejected. Every Runner start publishes a new bearer: a Codefly
hot reload keeps the port, a launcher restart (Restart Runner, or any other) gets
a new one. Both are followed automatically for a Runner that reports its
identity, whether or not the restart was requested from this app: the host
validates the loopback URL and grants only that RPC origin to the HTTP client
first. A Runner without an identity on a new port still needs **Reconnect this
window**. Native storage and restoration logic are tested; physical display
restoration is still a manual validation gate.

Each window rereads the locator every three seconds (every second while a
restart it requested is under way), and at once when a request is refused as
unauthenticated or cannot reach the Runner. A refused request is retried once
against the Runner the locator names (it was rejected before anything ran); one
that could not complete is not repeated, since it may have run. All of a window's clients, including open
streams and cached conversation readers, send the current bearer, never an empty
one; streams reconnect from their own cursor. A bearer the Runner keeps refusing
shows as **Not authorized** in the header. The workspace list keeps the last list
the Runner gave while it is unreachable, with no banner over it (the header's
indicator says the window is reconnecting); a window
that has not heard from the Runner yet says so instead of showing no workspaces.
Dev polls Info with a bounded timeout every three seconds and retries automatically.
Info reads every conversation the Runner holds, so on a busy machine it can
arrive late while the Runner answers everything else. A late Info is therefore
not a lost Runner: the window then asks the Runner one thing it answers without
reading anything (`Version`), and an answer means **Slow to respond**, with
nothing called reconnecting. Only a Runner that answers neither, three times in
a row, or that refuses the connection, is unreachable (`runner-liveness.ts`).
A Runner that does not answer is not an alarm: the header's indicator says
**Reconnecting…** in amber while the window retries, which covers restarts,
a laptop waking and slow answers. Only after two minutes in a row without a
Runner (`RUNNER_DOWN_AFTER_MS`) does the indicator turn red and the workspace
show one slim red banner, *Runner unreachable* (or *The Runner refuses this
window* for refused credentials), with **Details**. **Retry now** asks the Runner again at once and never reloads the window: the
window already follows its Runner's locator, and a Runner that is only slow
answers at the same address. **×** hides the banner until the Runner answers;
the header's Runner indicator keeps saying how it is. A locator the window
cannot follow (a Runner with no identity that moved to a new address, for one)
shows its own banner with **Reconnect this window**, which reloads the window
with its saved target. Requests that mutate agents are never
replayed by connection retry.

Lazybox Dev (`ai.lazybox.v2.dev`) and Lazybox (Working, `ai.lazybox.v2.working`)
are separate applications with separate Runners and separate workspace stores
(`<environments>/dev/collections` and `<environments>/working/collections`): a
workspace created in one is never listed by the other.

Vite runs in middleware mode under a launcher-owned HTTP server shared with HMR through `server.ws.server`. Standalone
Vite's SIGTERM handler calls `process.exit()`, which previously cut off watcher
cleanup; middleware mode leaves shutdown with the embedding launcher. A real
browser CSS-update test verifies that HMR still works on the bound server.
The Codefly supervisor has its own process group, so its shutdown signals cannot
terminate the desktop launcher before cleanup. On shutdown, Dev terminates only
the desktop and worker process groups it
started, waits a bounded grace period, and force-stops watchers that ignore
termination. This prevents orphaned watchers from rebuilding a window against
an old Vite origin. Dependency changes still require a Dev relaunch; avoid
reinstalling dependencies underneath a running development environment.

### Latest main to Dev and to Working, from a conversation

Choose **developer** or **production** in Run. Approve the revised
workspace scripts when prompted. Both actions use the Runner’s environment
root and build an archive of the fetched `origin/main`. Without a registered
home they fetch from the workspace repository. They leave the workspace
branch, index and edits untouched. Terminal launches use the clone’s origin
and the same storage selection as `make dev`.

If a home checkout is registered, workspace actions still use it.
If the only local change is an unstaged Runner
manifest that already matches the fetched revision, the update proceeds and
leaves the home checkout and edit in place. Other local changes and local
commits in a registered home block the update.

Dev polls `workers/claude-sdk` and the shared `tsconfig.json` for edits,
then runs `tsc -p workers/claude-sdk` after changes settle. Generated output,
Go builds, test caches and other worktrees do not trigger a worker rebuild.

Latest to Dev builds a snapshot of the fetched revision, then starts its
packaged desktop and standalone Runner with temporary state. If either
fails to become ready, the current launcher and home checkout stay in place.
When replacing a running Dev, the candidate first opens a temporary desktop on
the current Dev endpoint. Its themed workspace must load Runner info and the
workspace catalog. If it cannot do so in ten seconds, the updater opens the
current desktop against its matching Runner and waits for its themed page.
If neither window is ready, Dev stays up. Once the updater requests shutdown it
waits for the old launcher to release its lock or exit. Shutdown wakes the
supervisor so cleanup can enforce the 20-second Runner deadline even if the
child never exits. After 60 seconds the updater warns every ten seconds with
the old launcher’s PID. Keep the update open so it can restart Dev when the
launcher exits. If an older launcher stalls, use the warning’s `lsof` command
to identify the process holding Dev’s Runner lock. In Activity Monitor, force
quit only the confirmed Dev Runner. If nothing holds the lock, verify the
reported PID still belongs to the stuck Dev launcher before ending it.
Agents keep running in their session hosts.
The temporary window stays open through the Runner restart
and replacement desktop startup. Runner
requests can briefly be unavailable while ownership of the existing state changes.
After validation, the action launches the same compiled artifacts with
Dev's persistent state. If that launch fails, the action attempts to restart
the previous Dev from its original source. It fast-forwards a clean home checkout
only after the live Runner answers and its desktop renders. A home sync error is reported alongside the running status.

For everyday use, run **developer** and choose **Settings →
Developer Mode → On → Save developer settings** to keep experiments available
regardless of the channel default. You can select each experiment separately.

Managed Dev runs the prepared snapshot. Use `make dev` from a checkout for
source watching and hot reload. The managed build reuses its Cargo targets
and a lockfile-keyed npm download cache. After a successful swap it prunes old snapshots under
`dev/builds`, retaining the live build and builds still named in process command lines.

Source-watching Dev uses the Codefly executable on PATH or the absolute
executable selected by `LAZYBOX_V2_CODEFLY`. The Runner service pins
go-grpc 0.1.78 for Codefly agent protocol 1. If the CLI expects protocol 2,
check `codefly version` and `which -a codefly` for a local build shadowing
a protocol 1 release such as v0.1.278.

If a launcher predates the managed shutdown receipt, close it yourself before
the first managed rebuild.

Latest to Working builds from a Git archive of origin's main while the
current installation serves. The home checkout stays in place so Dev's
watchers keep using the same files. The action compiles the candidate's
Runner and starts the Runner and desktop with temporary state. When Working
uses a Codefly-managed service, validation uses a separate service
installation. A failed validation leaves the live instance and release pin
in place.

After validation, the action stops the current installation, promotes the
candidate and opens Working against its persistent state. It reports the
candidate ID and revision after the live Runner answers and the desktop
renders. A failed activation attempts to restore the previous pin and running
installation. The command-line `make stage` builds a candidate for explicit
promotion.

An interrupted action can leave `managed-build.lock` in the environment root.
The next managed build sets it aside by itself (as
`managed-build.lock.stale-<pid>-<time>`, kept for inspection) once the build
that left it is over: its owner process is gone, or never recorded itself. The
lock of a build that is still running is never touched, and that build's
request is refused as before.

Managed Dev stop requests are durable files addressed to the launcher nonce in its control receipt. The launcher checks that exact file every 100 ms rather than relying on filesystem notification delivery; closing the control listener stops the checks. A request for another launcher generation has no effect.

### Desktop response lifetime

Desktop RPC streams remove their cancellation listener on completion, error or
cancellation, even when a window reuses one signal for many requests. The
regression in `scripts/runner-fetch.test.ts` counts listeners after repeated
requests. It does not measure total WebKit memory.

On macOS, if WebKit terminates the renderer, Lazybox discards outstanding
HTTP requests and unread streams owned by that view and reloads the affected
window. If the app has not bootstrapped within ten seconds it retries once.
Repeated terminations within a minute stop automatic recovery for that
window. Closing it clears the limit, even if the next window reuses the same
label. Use **Surfaces →
Reconnect This Window** for a manual retry. Neither path restarts the Runner
or resends an agent message.

## Developer Mode

**Settings → Developer Mode** controls experiments on the connected Runner.
Choose **Runner default**, **On** or **Off**, then **Save developer settings**.
The launcher sets `LAZYBOX_V2_CHANNEL`. Only `dev` defaults to on. Working,
installed releases and standalone Runners default to off. You can therefore
use experiments on your daily Working installation without switching apps,
moving workspaces or granting Full Access. Other clients of this Runner
share the setting. Reopen a panel in another window to refresh its controls.

- **Factory** permits new projects. Turning it off leaves existing projects
  available. **Structured memory** still requires a memory mode in Agents &
  workspaces. Disabling it resets the index but keeps the selected mode.
  If settings cannot load, use **Try again** in Factory or the issue task form.
  Both features are selected by default inside Developer Mode. On upgrade,
  Working and release users must opt in to resume using them. A notice
  points users upgrading from the previous settings version to this page.
  The notice hides while the page is open or Developer Mode is active.
  Reverting all edits disables Save again.
- **Artifact design preferences** adds optional guidance to coding agents
  at start and on the next message after a change. User requests and
  repository styles take priority. Existing documents are unchanged.
- **Test Lazybox with an agent** explains the [UI lab](BROWSER.md#testing-lazybox-itself).
  The draft option uses the active workspace or the configured Workspace
  feedback destination when that experiment is enabled. It appears when
  the destination has the `test-lazybox-ui` action. Select a conversation
  there and review the draft before sending. Screenshots require image support.
- **Let agents request a live UI test** is off by default even in Dev.
  Each request needs a separate desktop confirmation. Turn the switch off
  and save to revoke access. See [live UI requests](POWER.md#live-ui-requests).
- **Review workspace conversations** lets you check a workspace before archiving.
  Select a workspace and click **Review conversations**. The client looks at
  up to 20 recent entries, reading up to 128 KiB per visible conversation.
  It counts approval requests, questions, failures and interruptions. Use
  **Inspect trace** to investigate a specific chat. Failures and interrupted
  turns appear first. The review reads up to three histories concurrently,
  reports progress and marks missing or partial histories. Changing the
  workspace clears the previous trace. These are clues for UI
  improvements, not confirmed bugs. The review stays local to the client,
  displays conversation titles and excludes message text and commands from
  results. It does not publish an artifact or require automatic feedback.
- **Workspace feedback** requires a separate opt-in and an active destination
  workspace. After switching channels, verify the destination and opt in
  again. Choose a private workspace such as Lazybox Dev. If the list fails
  to load, **Retry workspace list** keeps unsaved settings in the form. Each future
  workspace archive adds a version of the Workspace feedback report there,
  once per archive transition. Archiving the destination or a single chat
  does not generate a report. This is independent of Lessons and never
  edits a repository. The Runner counts approval requests, questions,
  failures and interruptions locally, using up to 100 recent conversation
  entries and the latest 128 KiB per timeline. Counts can be incomplete.
  The report omits names, prompt text and commands. Anyone who can read
  the destination can see previous versions even after you switch it off.
  The report uses agent artifact permissions. Agents there can read or retire
  it. The source metadata carries a random archive receipt. Repeating the
  same archive request does not publish another version.
  Collection is best effort and requires the destination to remain active.
- **Diagnostics** lets you inspect configured Runner instructions and recent
  event metadata from a selected conversation. The trace includes the latest
  100 visible events and older review signals in the latest 128 KiB. It uses existing owner
  access and hides message text and tool payloads. It does not show the
  complete provider prompt.

Register new experiments in `internal/runner/preferences/developer.go`
under `services/runner/code`. Include a default, description and graduation
criteria. Enforce the choice at the Runner operation and in the client.
Keep authorization checks independent of feature availability.
