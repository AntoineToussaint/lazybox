# Releasing Lazybox

A release is an installable macOS app (Apple Silicon): `Lazybox.app` with the
Runner, the `lazybox` CLI, the Claude worker and a pinned Node inside, shipped
as a disk image and a Homebrew cask, and updating itself from a signed feed.
It also carries the Runner and the CLI for Linux (x64 and arm64), as
checksummed tarballs, for a Runner on another machine
([REMOTE_RUNNERS.md](REMOTE_RUNNERS.md)); there is no Linux desktop app.
What people do with it is in [docs/install.md](docs/install.md).

| | |
| --- | --- |
| Tag | `v2-v<x.y.z>` (the prefix keeps these tags apart from the retired terminal app's `v0.1.x` tags and their releases) |
| Workflow | [`.github/workflows/release.yml`](.github/workflows/release.yml) |
| Local equivalent | `make release VERSION=x.y.z` → `dist/<x.y.z>/` beside the Makefile |
| Notes | [`CHANGELOG.md`](CHANGELOG.md), also the app's What's new |
| Update feed | `latest.json` on the rolling `v2-updates` GitHub release |
| Apple Silicon cask | `lazybox` in `AntoineToussaint/homebrew-lazybox` |
| Linux formula | `lazybox-runner` in the same tap (x64 and ARM64) |

## Cut a release

1. **Notes.** Add the section at the top of [CHANGELOG.md](CHANGELOG.md):
   `## [0.2.0] - 2026-12-01 · What this release is about`, one
   `- **What** what a person can now do` line per change. Then regenerate the
   app's copy and commit both:

   ```sh
   make release-notes              # writes packages/surfaces/src/release-notes.ts
   ```

   A build refuses a changelog and an app copy that disagree, and a version
   with no section.
2. **Optional dry run** on your Mac (nothing is published):

   ```sh
   make release VERSION=0.2.0                  # add GATES=1 to run the gate catalog first
   ```
3. **Tag and push** from the commit on `main`:

   ```sh
   git tag v2-v0.2.0 && git push origin v2-v0.2.0
   ```

The workflow then runs the gates (the same jobs as CI), builds and signs on
macOS, smoke-tests the built Runner and CLI, and publishes: a GitHub release
for the tag (never marked *Latest*), `latest.json` on `v2-updates` (installed
apps pick it up within six hours), and the cask. A tag with a prerelease
suffix (`v2-v0.2.0-rc.1`) gets a prerelease and changes neither the feed nor
the cask. **Actions → Release → Run workflow** with an existing tag
rebuilds it as a dry run: gates, build, signing, notarization, smoke test,
artifacts on the run, nothing published.

Before the first tag, run a candidate from the current main branch:

```sh
gh workflow run release.yml --ref main -f version=0.1.0-rc.1
```

Supply either a candidate version or an existing tag. Candidate builds use a
temporary updater key and exercise the Homebrew installation matrix even if
an independent test gate fails. Any failed gate still fails the run. Tagged
builds require the production updater key. Only a tag push publishes.

## What a build produces

`dist/<version>/`, beside the Makefile:

| File | What |
| --- | --- |
| `Lazybox_<v>_aarch64.dmg` | The disk image: drag to Applications (background, arrow, volume icon) |
| `Lazybox_<v>_aarch64.app.tar.gz` and `.sig` | The updater's archive and its minisign signature |
| `latest.json` | The feed entry: version, notes, date, archive URL and signature, plus the changelog's sections (below) |
| `lazybox.rb` | The cask for this version (the workflow pushes it to the tap) |
| `lazybox-runner.rb` | The Linux formula with checksums for both Runner bundles |
| `RELEASE_NOTES.md` | The GitHub release body, from the changelog |
| `THIRD_PARTY_NOTICES.txt` | Every bundled component's licence (below); also in the app and on the disk image |
| `lazybox-runner-<v>-linux-{x64,arm64}.tar.gz` and `.sha256` | The Runner for a Linux machine: the app's `runtime/` tree without the app (static Runner and CLI, the pinned Node's official Linux build, the Claude worker without Claude Code, the agent browser service, the phone app, the docs, the notices), with a `SHA256SUMS` of every file inside, all at the top level: the bundle `lazybox remote add --bundle` uploads. `node scripts/release/build.mjs --linux-only --version <v>` builds just these, on any OS |
| `lazybox-cli-<v>-linux-{x64,arm64}.tar.gz` and `.sha256` | The CLI alone |
| `SHA256SUMS` | Checksums of everything above |
| `release.json` | How it was built: signing, notarization, updater key, Node, each runtime binary's signer |

The app bundle itself is at `.cache/release/target/release/bundle/macos/Lazybox.app`.
Its `Info.plist` has the release version as `CFBundleShortVersionString` and a
digits-only `CFBundleVersion` derived from it (`bundleVersion` in
`scripts/release/build.mjs`): macOS wants one to three integers that grow with
every build, and `0.1.0-pre.1` (or `0.1.0.1`, four of them) is not that. A
version `x.y.z-<label>.<n>` gets `x.y.(z×1000+n)` and `x.y.z` gets
`x.y.(z×1000+999)`, above all its prereleases: `0.1.0-pre.1` → `0.1.1`,
`0.1.0` → `0.1.999`, `0.1.1-rc.1` → `0.1.1001`. Number one version's
prereleases in one series (`pre.1`, `pre.2`, …, not `pre.2` then `rc.1`).

Inside the app, `Contents/Resources/runtime/`:

| Path | |
| --- | --- |
| `VERSION` | The release version; the CLI and Runner are built with the same one |
| `bin/lazybox`, `bin/lazybox-runner` | Go, `GOARCH=arm64`, `-trimpath`, version stamped (`internal/version`) |
| `node/bin/node` | Node pinned in [`scripts/release/node.json`](scripts/release/node.json), checksum-verified |
| `worker/` | The compiled Claude worker and exactly the production packages the lockfile resolved for it, including the Claude Code the SDK ships unless the build says `--without-claude-code` (below) |
| `browser/` | The compiled agent browser service and the `playwright-core` it runs, which also installs its Chromium from Settings → Browser ([BROWSER.md](BROWSER.md)). Chromium itself is not in the app |
| `web/` | The phone app the device gateway serves |

`Contents/Resources/THIRD_PARTY_NOTICES.txt` (and the same file on the disk
image, under the two icons) lists every component the app ships that Lazybox
did not write, with its licence, and prints each distinct licence text once
([`scripts/release/notices.mjs`](scripts/release/notices.mjs), run by every
build): the npm packages of the desktop app, the phone app and the worker,
the Go modules linked into the CLI and Runner (and Go itself), the Rust crates
the desktop app links, Node.js, the Pico face detector, and the Inter, JetBrains Mono and Newsreader
fonts with their SIL Open Font License. A component whose licence is not an
open-source one is listed at the top of the file, in the build's output and in
`release.json` (`notices.attention`); today that is the Claude Agent SDK and
the Claude Code binary it ships ("© Anthropic PBC. All rights reserved. Use is
subject to the Legal Agreements…") and the `codefly-dev` Go modules
(proprietary). Whether the release may redistribute them is the publisher's
decision, not the build's.

The worker's packages are resolved from each `package.json`'s dependencies
through `node_modules` on disk (`scripts/release/packages.mjs`), not from
`npm ls --parseable`, whose output hides a UUID-looking path segment (a
worktree, a CI checkout) as `***`.

### Built from source (`make install`)

`make install` (`scripts/release/install.mjs`) builds the same app with
`build.mjs --from-source`: ad-hoc signed whatever `APPLE_*` secrets are set,
**no updater** (no feed, no key, no updater archive, so the app never offers
an update it could not install), no disk image, cask or checksums, and a
`runtime/SOURCE.json` naming the commit and checkout, which Settings →
Updates and About show with *update with make update*. The version is the
newest one `CHANGELOG.md` names. It then copies `Lazybox.app` to `PREFIX`,
runs the bundled `lazybox service install` and `lazybox link` (what the
first launch does) and opens the app. Measured on an M-series Mac with four
build jobs: about 5 minutes from a fresh clone (Rust 3½ of them); the clone
then holds about 4.4 GB (`node_modules` 1 GB, `.cache/release` 3.4 GB) and the
app is 600 MB.

To qualify it without touching a real installation, run it with a scratch
`HOME` (and `CFFIXED_USER_HOME`), `LAZYBOX_SERVICE_LABEL=<a test label>`,
`SHELL=/bin/bash` (zsh completions go to Homebrew's shared
`site-functions`, outside `HOME`), `PREFIX=<scratch>`, `LINK_DIR=<scratch>`
and `OPEN=0`, keeping `RUSTUP_HOME`, `CARGO_HOME` and `GOPATH` pointed at the
real toolchains. The app keeps the release identity (`ai.lazybox.app`), whose
single-instance socket is shared with an installed copy, so look at its
window from a build whose `identifier` you changed.

### Why Node is bundled

The worker needs Node 24 or later. A launchd job starts with
`PATH=/usr/bin:/bin:/usr/sbin:/sbin`, so a Node installed with Homebrew, nvm
or mise is not found, and a person's Node version changes under the worker
whenever they switch projects. Requiring one would make "it starts at login"
depend on the shell setup of each machine. The bundled Node (about 110 MB,
the official build, keeping the Node.js Foundation's own Developer ID
signature) lives in its own directory, never on an agent's PATH: agents keep
the person's `node`. A build that includes Claude Code (from source, or a
local `make release`) takes the binary the pinned SDK resolves (Anthropic's
signature kept), so the worker and the CLI it drives are the versions the
gates ran; a published release does not include it (below).

### Building without Claude Code

Anthropic's terms say that preinstalling Claude Code in a product needs their
Commercial Terms, and its licence grants no redistribution
([CLAUDE_COMPLIANCE.md](CLAUDE_COMPLIANCE.md), R4). **Published releases
leave it out**: the release workflow passes `--without-claude-code` for every
build, candidates included. A local build chooses:

```sh
make release VERSION=0.2.0 RELEASE_FLAGS=--without-claude-code
# or: LAZYBOX_RELEASE_CLAUDE_CODE=omit make release VERSION=0.2.0
```

That build skips the SDK's per-platform packages (`@anthropic-ai/claude-agent-sdk-<platform>`)
in `worker/node_modules` and in the notices. The Runner then runs the `claude`
on its PATH (`claudeProgram`), Settings → Agents & workspaces → Claude says
where it found one, and **Install Claude Code** runs Anthropic's installer in
the shell panel when there is none.

Apple Silicon only for now. A universal build needs the x64 Node and SDK
packages next to the arm64 ones (`lipo` cannot merge them), doubling the
largest files, and an Intel test machine nobody has.

## Signing

Signing follows the secrets that exist. It is never a flag, and an unsigned
build always says so: in `release.json`, at the top of the release notes, and
in the release title (*Lazybox 0.2.0 (unsigned)*).

| Secrets present | Result |
| --- | --- |
| none | Ad-hoc signed. macOS asks people to confirm before the first launch ([docs/install.md](docs/install.md#unsigned-builds)). |
| `APPLE_CERTIFICATE`, `APPLE_CERTIFICATE_PASSWORD`, `APPLE_SIGNING_IDENTITY` | Developer ID with the hardened runtime: the CLI and Runner (`codesign --options runtime --timestamp`), the app by Tauri, the disk image. |
| + `APPLE_ID`, `APPLE_PASSWORD`, `APPLE_TEAM_ID` | Also notarized and stapled: the app (by Tauri), then the disk image (`notarytool`, `stapler`). The build fails unless `stapler validate` and `spctl --assess` accept them. |
| or + `APPLE_API_KEY`, `APPLE_API_ISSUER`, `APPLE_API_KEY_P8` | The same, with an App Store Connect API key instead of an Apple ID (`APPLE_API_KEY_P8` is the `.p8` file, base64). |

### Get the Apple secrets

Once, with an Apple Developer Program membership:

1. **Developer ID certificate.** In Keychain Access, Certificate Assistant →
   Request a Certificate From a Certificate Authority (saved to disk). On
   developer.apple.com → Certificates, create a **Developer ID Application**
   certificate from that request, download it and open it: it joins your
   login keychain with its private key.
2. **Export it.** In Keychain Access, export the certificate with its key as
   `cert.p12`, with a password.
3. **Identity and team.** `security find-identity -v -p codesigning` lists
   `Developer ID Application: <Name> (<TEAMID>)`: the quoted name is
   `APPLE_SIGNING_IDENTITY`, the ten characters in parentheses `APPLE_TEAM_ID`.
4. **Notarization credentials**, one of:
   - an app-specific password (appleid.apple.com → Sign-In and Security →
     App-Specific Passwords) for `APPLE_PASSWORD`, with your Apple ID as
     `APPLE_ID`;
   - an App Store Connect API key (Users and Access → Integrations → Keys,
     Developer role): its Key ID is `APPLE_API_KEY`, the Issuer ID
     `APPLE_API_ISSUER`, and the downloaded `.p8` `APPLE_API_KEY_P8`.
5. **Store them** (an account with admin rights on the repository):

   ```sh
   base64 -i cert.p12 | gh secret set APPLE_CERTIFICATE
   gh secret set APPLE_CERTIFICATE_PASSWORD
   gh secret set APPLE_SIGNING_IDENTITY --body "Developer ID Application: <Name> (<TEAMID>)"
   gh secret set APPLE_TEAM_ID --body "<TEAMID>"
   gh secret set APPLE_ID --body "<apple id>"
   gh secret set APPLE_PASSWORD                     # the app-specific password
   # or, with an API key instead of APPLE_ID/APPLE_PASSWORD:
   gh secret set APPLE_API_KEY --body "<key id>"
   gh secret set APPLE_API_ISSUER --body "<issuer id>"
   base64 -i AuthKey_<key id>.p8 | gh secret set APPLE_API_KEY_P8
   ```

Delete `cert.p12` and the `.p8` once they are stored somewhere safe. Locally,
`APPLE_APP_PASSWORD` is accepted for `APPLE_PASSWORD`, and an identity in
your login keychain needs no `APPLE_CERTIFICATE`.

Node and Claude Code keep their publishers' Developer ID signatures; the
build checks each one is valid and has the hardened runtime, and records the
signer in `release.json`. No binary in the runtime needs an entitlement.

## The update feed

Installed apps read `latest.json` on the rolling `v2-updates` release
(`packaging/release.tauri.json` names it). It is the Tauri updater's format
plus one field of Lazybox's own:

```json
{
  "version": "0.2.0",
  "notes": "Title\n• What: body",
  "pub_date": "2026-12-01T10:00:00Z",
  "platforms": { "darwin-aarch64": { "signature": "<minisign signature of the .app.tar.gz>", "url": "https://github.com/…/v2-v0.2.0/Lazybox_0.2.0_aarch64.app.tar.gz" } },
  "lazybox": { "releases": [ { "id": "0.2.0", "date": "2026-12-01", "title": "…", "items": [ { "title": "…", "body": "…" } ] } ] }
}
```

- `lazybox.releases` is CHANGELOG.md from this version down (at most 25
  sections, `updaterReleases` in `scripts/release/changelog.mjs`). The app
  shows the ones newer than its own version in the install dialog, before
  anything is downloaded. The updater ignores the field; it decides nothing.
- `signature` is what decides: the app downloads the archive, verifies it
  against the public key it was built with, and installs nothing that does
  not match (the person sees *not signed with Lazybox's key*). `tauri
  build` writes the version into the signature's trusted comment, and the
  release configuration sets `requireSignedVersion`, so a feed cannot pair a
  new version number with an older signed archive (a downgrade).
- Nothing installs on its own. The app checks when it opens and every six
  hours (Settings → About & updates → Check automatically, on by default, can be
  turned off), shows a quiet line in the header, and installs only on
  **Install and restart**. Skip this version and Remind me later are the
  person's to choose ([docs/install.md](docs/install.md#updates)).
- A check has a 20-second limit; a download has none (a few hundred
  megabytes on whatever network the person has). Failures reach the window
  as a kind (`offline`, `feed`, `signature`, `permission`, `install`;
  `updates::classify`), never as the updater's raw message alone.

### What an update does to running agents

`install_update` (`apps/desktop/src-tauri/src/updates.rs`):

1. Downloads and verifies the archive. Nothing has changed yet.
2. Replaces the app bundle: an atomic `renamex_np(RENAME_SWAP)` on APFS. The
   Runner, its session hosts and every agent keep running the executables
   they were started from (the old files stay alive until they exit). A
   session host never re-executes itself after it starts its program
   (`sessionhost/client.go`, `processguard`), and the Claude worker keeps
   one Claude Code process per conversation, so nothing mixes versions
   mid-turn.
3. Runs the new bundle's `lazybox service install`: `launchctl bootout` of
   the old Runner (SIGTERM; it detaches and leaves its hosts running, which
   live in sessions of their own) and `bootstrap` of the new one, which
   adopts every host (SESSION_HOSTS.md). If this step fails, the next launch
   does it (`release::prepare`).
4. Restarts the app, which reopens its windows.

The install dialog says this to the person, with the number of agents
running. A host speaking a wire protocol outside the new Runner's window
(`SESSION_HOSTS.md`, "Upgrades") cannot be adopted: it is stopped and its
conversation resumes natively. Keeping that window's lower bound at the
oldest supported release is what keeps updates agent-safe.

## Updater key

Every installed app verifies an update against the public key it was built
with. **The workflow refuses to build without the key**, since a release
signed with any other could never be installed as an update, and an app
built without a key (Dev, Working) has no updater at all
(`updates::configured`): signature verification cannot be turned off.

One-time setup:

```sh
node_modules/.bin/tauri signer generate -w ~/.tauri/lazybox-updater.key   # choose a password
cp ~/.tauri/lazybox-updater.key.pub packaging/updater.pub
git add packaging/updater.pub && git commit -m "chore(release): the updater's public key"
gh secret set TAURI_SIGNING_PRIVATE_KEY < ~/.tauri/lazybox-updater.key
gh secret set TAURI_SIGNING_PRIVATE_KEY_PASSWORD                        # the password you chose
```

Keep the private key file somewhere safe as well (a password manager): losing
it means installed apps can no longer update themselves. Never commit it.

Every build checks the archive's signature against `packaging/updater.pub`,
as an installed app will (`verifyUpdaterSignature` in
`scripts/release/build.mjs`): a secret that is not the pair of the committed
public key fails the build instead of shipping an app no release can update.

A local build without `TAURI_SIGNING_PRIVATE_KEY` generates a throwaway pair
in `.cache/release/updater-test.key` and says so; its app updates only
from builds signed with that throwaway key, which is what testing the updater
locally needs (`release.json` records `"updaterKey": "test"`).

### Rotate

- **Apple certificate or password**: replace the secrets. Already installed
  apps do not care which Developer ID signed an update (the updater checks
  its own key), and Gatekeeper accepts any valid Developer ID.
- **Updater key**, still in your hands: release once, signed with the old
  key but carrying the new public key. For that release, commit the old
  public key as `packaging/updater.previous.pub` and the new one as
  `packaging/updater.pub`, and keep the old `TAURI_SIGNING_PRIVATE_KEY`: the
  build then checks the signature against the previous key, the one
  installed apps trust. After it, delete `updater.previous.pub` and switch
  the secrets to the new key. The feed names only the newest release, so
  keep the rotation release the newest one long enough for installed apps to
  take it (they check every six hours): an app that never installed it
  refuses later releases, signed with a key it does not know, and has to be
  reinstalled from the disk image or Homebrew. The build also checks that
  `updater.pub` is a key, and another one than `updater.previous.pub`.
- **Updater key lost or leaked**: installed apps cannot be moved to a new key
  through the updater. Ship a release with the new key and ask people to
  reinstall it from the disk image or `brew reinstall --cask lazybox`.
- **`HOMEBREW_TAP_TOKEN`**: a fine-grained token with contents write on the
  tap repository only; replace the secret. A stable release refuses to build
  without it (a prerelease does not need it).

## First release checklist

1. Generate the updater key and commit `packaging/updater.pub` (above).
2. Set `TAURI_SIGNING_PRIVATE_KEY` and `TAURI_SIGNING_PRIVATE_KEY_PASSWORD`.
3. Optional, for a signed release: the `APPLE_*` secrets (above). Without
   them the first release ships unsigned and says so.
4. Set `HOMEBREW_TAP_TOKEN` and check it can push to
   `AntoineToussaint/homebrew-lazybox`. A stable release refuses to build
   without it; a prerelease does not need it.
5. Keep the repository **public** (it is): the disk image, the cask URL and
   the updater's `latest.json` are plain HTTPS downloads from GitHub
   releases, which a private repository does not serve to anyone signed out.
6. Allow release tags to deploy the site, once (an account with admin
   rights): Settings → Environments → `github-pages` → Deployment branches
   and tags → add the tag rule `v2-v*`. Until then only `main` may deploy and
   the Docs workflow's deploy job is rejected on a tag. Or:

   ```sh
   gh api -X POST repos/AntoineToussaint/lazybox/environments/github-pages/deployment-branch-policies \
     -f name='v2-v*' -f type=tag
   ```
7. Date the release's section of the changelog (`0.1.0-pre.1` for the first
   prerelease: one curated section, its items under `### Group` headings),
   fold into it any dated sections merged above it since (the build refuses
   a version with dated sections above its own), `make release-notes`,
   commit.
8. Say the release exists. Until a release is published the entry pages say
   there is none and that Lazybox is installed from source: `README.md`,
   `docs/README.md`, `docs-site/index.md`, `docs/getting-started.md`,
   `docs/install.md`, `docs/testers.md`, `docs/faq.md` and `site/index.html`.
   In the commit you tag, put the disk image first (marked as a prerelease,
   and unsigned if it is), then installing from source.
9. Dry run, with the version you are about to tag:
   `make release VERSION=0.1.0-pre.1 LAUNCHD=1` (the second smoke
   test installs a uniquely named test launchd job, updates it to a second
   copy of the build, checks a terminal survived, and removes it). The
   release workflow passes `LAUNCHD=1` too, so a tag is not published
   unless this test ran and passed on its runner.
10. Tag `v2-v0.1.0-pre.1` and push the tag: a GitHub prerelease only, no
    update feed and no Homebrew. The first stable release, `0.1.0`, needs its
    own section in the changelog (the build refuses a version without one),
    then the same steps and the tag `v2-v0.1.0`.
11. **The public site.** The tag also runs the **Docs** workflow
    (`.github/workflows/docs.yml`), which builds the homepage and the guides
    (`npm run site:build`, into `.cache/site`, checking links and anchors) and
    deploys them to `https://lazybox.ai/`, this repository's Pages site
    ([site/README.md](site/README.md)). It runs only on a `v2-v*` tag and by
    hand (Actions → Docs → **Run workflow**), never on a push to `main`, so
    the site describes the last release, not `main`. Check the run under
    Actions → Docs. For live documentation edits run `npm run docs:dev`.
12. On a clean Mac: install from the disk image, check the first run, `lazybox
    doctor`, then (a stable release only: a prerelease does not reach the
    tap) `brew install --cask AntoineToussaint/lazybox/lazybox` on
    another. Install the next stable release over it to see the update flow.

## Verification

| What | How |
| --- | --- |
| Plist, paths, install/update/uninstall, shell PATH | `go test ./internal/installation` (fake launchd; `plutil -lint` on the plist) |
| Standalone serve mode | `go test -run TestServe .` in `services/runner/code` |
| `service`, `doctor`, `link`, `uninstall --dry-run`, run/log resolution | `go test -run 'TestService\|TestDoctor\|TestLink\|TestRunAndLog' ./cmd/lazybox` |
| Built Runner serves, answers the CLI, stops on SIGTERM | `TestReleaseRunnerServesAndStops`, run by every `make release` |
| A service update keeps a terminal running | `TestReleaseServiceUpdateKeepsWhatRuns` (`LAUNCHD=1`; the release workflow sets it) |
| Feed, cask, signing plan, release config, changelog | `node --test scripts/release/release.test.mjs` (in `make test-environments`) |
| Updater configuration, error kinds, feed notes, launch plan, CLI reports, feedback files | `cargo test` in `apps/desktop/src-tauri` (`updates::`, `release::`, `feedback::`) |
| Version order, skip and remind, automatic checks, running-agents warning, redaction | `npm run test:client` (`update-model.test.ts`, `feedback-model.test.ts`) |
| Settings → About & updates and the install flow against a fake feed (offline, bad signature, skip, remind, install, post-update notice, version mismatch) | `npm run test:updates` |
| Help → Send feedback: preview equals what is saved, copied and put in the issue; redaction | `npm run test:feedback` |
| Resume after a reboot (Runner and every session host killed) | `make test-reboot` (SESSION_HOSTS.md, "After a reboot") |
| Workflows | `actionlint .github/workflows/release.yml .github/workflows/ci.yml .github/workflows/docs.yml` |

## Not done

- Intel and universal builds (above).
- Notarization has not run: no Apple credentials were available while this
  was built. The ad-hoc path, the DMG, the updater artifacts and the smoke
  tests ran locally (`make release VERSION=0.0.0-test`).
- An update installed through the updater from one published release to the
  next has not run end to end: it needs two signed releases on a reachable
  feed. What that run must show: the header line appears without a
  download; the dialog lists the notes since the installed version and the
  running agents; Install and restart replaces the app, `lazybox doctor`
  then reports one version for app, CLI and Runner, and an agent that was
  mid-turn finishes its turn in the same process. Also check a feed whose
  archive is signed with another key is refused with the signature message.
- No stable release has been published, so the `v2-updates` feed does not
  exist yet: GitHub answers it with 404 and installed apps say *No update
  information is published* until the first stable tag creates it.
  Prereleases never write it.

## Persistent Linux Runner image

Build the Linux release bundle, then use its release directory as the image
build context. For example, for an arm64 pilot:

```sh
release_version=0.1.0
node scripts/release/build.mjs --linux-only --version "$release_version"
release_dir="dist/$release_version"
bundle="lazybox-runner-$release_version-linux-arm64.tar.gz"
bundle_sha=$(cut -d ' ' -f 1 "$release_dir/$bundle.sha256")
docker build --platform linux/arm64 \
  -f packaging/runner/Dockerfile \
  --build-arg "LAZYBOX_VERSION=$release_version" \
  --build-arg "LAZYBOX_BUNDLE_SHA256=$bundle_sha" \
  -t "lazybox-runner:$release_version" "$release_dir"
sh packaging/runner/smoke.sh "lazybox-runner:$release_version"
```

For amd64, select the x64 bundle and use `--platform linux/amd64`. The build
checks both the archive digest and its file checksums.

Run one container per private volume mounted at `/var/lib/lazybox`. The
volume must be writable by UID and GID 10001. It holds the Runner state,
worktrees, owner keys and configuration. The container starts the Runner in the
foreground and uses the existing loopback listener. Use a container init to
reap orphaned subprocesses. The Linux bundle leaves provider CLI installation
and credentials to the operator.

An operator with container exec access can invoke the existing owner-link
endpoint on open stdin without a TTY. Resolve the endpoint from the same XDG
environment as the Runner:

```sh
docker exec -i "$runner_container" sh -c '
    exec lazybox --endpoint "$XDG_DATA_HOME/lazybox/state/endpoint.json" \
        link serve --stdio --route container
'
```

That command serves the enrolled client protocol. The smoke test exercises
local readiness, protocol availability and owner-link identity persistence
after replacing the container. Kubernetes delivery and a desktop transport
for Kubernetes exec are separate integration work. Replacing the container
restarts its processes.

## Homebrew qualification

Each release candidate is installed and removed on clean Apple Silicon macOS,
Linux x64 and Linux ARM64 runners before publication. The tests populate the
Homebrew download cache with the candidate release files. Homebrew evaluates
the actual tap definitions. The Linux formula installs the complete runtime
under libexec and links the CLI into bin.

A stable release publishes the Mac cask (`lazybox`) and Linux formula in one
tap commit, which also removes the tap's older `lazybox` formula (the retired
terminal app, whose downloads no longer exist) while it is still there.
The Linux package name is `AntoineToussaint/lazybox/lazybox-runner`. After
installation or upgrade, run `lazybox service install` and `lazybox doctor`
to register and verify the user service. Prereleases carry the rendered packages
as release assets and leave the stable tap alone.
