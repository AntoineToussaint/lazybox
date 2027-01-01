# Lazybox for iPhone and iPad (in progress)

The native iOS app uses Expo SDK 58 and React Native 0.88 in the V2 npm
workspaces. It pairs with a Runner like the phone web app does
([REMOTE.md](../../REMOTE.md)), and reaches it through the same device gateway,
with the same grants and the same allowlist. The direction and its spikes are in
[MOBILE_CLOUD_HUB.md](../../MOBILE_CLOUD_HUB.md#2-iphone-client).

**First vertical slice:** pair (scan the QR code or paste its link), the Inbox
(what needs you, across workspaces, with Allow, Deny and answers on the rows,
pull to refresh), a conversation (its latest turns, then live; the pending
request with Allow, Deny or the answer form), and the composer with **Send**,
**Queue** behind a running turn, **Send now** and **Stop**. Haptics on actions;
one connection state, said once.

The Inbox keeps completed conversations behind **Show completed**, with pinned
conversations and work that needs attention still visible. The composer uses
a compact layout by default. While a turn is active,
**Send now** sits above the draft and the send button queues the message.
Tap the microphone to dictate and tap again to finish. iOS asks for microphone
and speech recognition permission on first use. The recognized text is appended
to the editable draft. Tap Send or Queue when it is ready. iOS may process
speech through Apple's recognition service. The Runner receives the text when
you send it.

## Review a change while replying

Tap **Review commands and changes** in a conversation. On a wide iPad the
conversation stays beside the review. In a narrow window or at larger text
sizes, review uses the whole width. Closing review restores the conversation.
Resize or rotate during review to keep the selected item and the draft.
The iPad supports portrait and landscape. The iPhone stays in portrait.

Commands shows only this conversation's runs. Tap a run for a snapshot of up
to the last 8 KiB. Workspace changes includes other work in the same workspace
and distinguishes staged, working tree and committed versions of a file.
The patch view marks partial results and caps text at 24,000 UTF-16 code units.
Refresh to check for newer results before deciding. Neither view can launch
a command or mutate a file. Existing device grants still govern replies.

For the simulator flow, provide a disposable booted iPad through
`LAZYBOX_SIMULATOR` and use `--flow main --review-layout wide` at standard text
size on an iPad with at least 820 points of width. Use `--review-layout compact`
(the default) on a phone. The flow checks whether the approval remains
visible alongside review and verifies the selected command and patch reads.
Wide screenshots go under `.cache/mobile/wide/` to preserve both runs.
Inspect the review screenshot at both widths. On hardware, also check keyboard
avoidance, resizing with an unsent draft, large text, and background recovery.

## How it is built

| Where | What |
| --- | --- |
| `app/` | Screens (expo-router): `index` (Inbox, or the welcome before pairing), `pair`, `conversation/[id]`, `settings`. |
| `src/models/` | View-models, pure and tested (`scripts/mobile-models.test.ts`): Inbox rows and sections, transcript rows, the request card and its answer, the composer, the connection state, Markdown blocks, the pairing deep link. |
| `src/runner/` | The connection: the pairing in the Keychain (`store.ts`), the P-256 device key (`p256.ts`), sign-in and credential renewal, `RunnerLink` over `expo/fetch`, polling only in the foreground (`RunnerProvider.tsx`), request actions with Undo (`actions.ts`). |
| `src/ui/` | Native components: theme (the computer's Dark and Light tokens), buttons, SF Symbols, rows, the transcript, the request card, the composer. |
| `e2e/` | Maestro flows run by `scripts/test-mobile-simulator.mjs`. |

What it shares, rather than reimplements:

- `@lazybox/client-core`: `RunnerLink`, `follow`, pairing and sign-in
  (`device.ts`, now with a pluggable `KeyProvider`).
- `@lazybox/surfaces/models`: the DOM-free half of the surfaces. Attention
  (what needs you), row plans, the request model, the transcript fold and
  `ConversationReader` (tail first, then live from the cursor), the phone's
  sections, the themes' tokens. `scripts/surfaces-models.test.ts` keeps that
  entry free of React, the DOM and CSS.
- `@lazybox/protocol`: the generated Runner service.

The app never imports a React DOM component. Why: MOBILE_CLOUD_HUB.md, spike S4.

## Run it on the iOS Simulator

You need Xcode with an iOS simulator runtime (`xcodebuild -downloadPlatform iOS`
if `xcrun simctl list runtimes` shows none), CocoaPods (`brew install cocoapods`)
and Node 24+. Everything below runs from the repository root; the simulator runs headless (no
Simulator.app window).

```bash
npm install                                   # the workspaces, Expo included
(cd apps/mobile && npx expo prebuild -p ios)  # writes apps/mobile/ios (not committed)
(cd apps/mobile/ios && pod install)

# A simulator, booted headless:
xcrun simctl list devices available | grep iPhone
xcrun simctl boot <udid>

# Build and install. Release carries its JavaScript; Debug loads it from Metro.
xcodebuild -workspace apps/mobile/ios/Lazybox.xcworkspace -scheme Lazybox \
  -configuration Release -sdk iphonesimulator -destination id=<udid> \
  -derivedDataPath /tmp/lazybox-mobile-build build
xcrun simctl install <udid> /tmp/lazybox-mobile-build/Build/Products/Release-iphonesimulator/Lazybox.app
xcrun simctl launch <udid> ai.lazybox.mobile
```

For development, build `-configuration Debug` instead and serve the JavaScript
with Metro: `CI=1 npm start -w @lazybox/mobile`. `CI=1` keeps Metro
non-interactive. Restart it to pick up changes, and never open its debugger
window from a script.

### Against the fixture Runner

`npm run mobile:fixture` starts the fake Runner of the UI tests with a phone
story in it: three requests waiting, a conversation an agent is writing in, a
failure, pins. It prints a pairing link. Hand it to the app:

```bash
xcrun simctl openurl <udid> "lazybox://pair?link=<the link, URL-encoded>"
```

Or copy it and use **Paste link**. The fixture plays the agent's side: an
allowed command runs, a reply is answered, and **Send now** stops the turn for
your message.

### Against a real Runner

The app talks to the device gateway the Runner serves for phones: Settings →
Devices → Access from your phone, then **Pair a phone**. On the simulator, scan
is not available (no camera): copy the pairing link and paste it. Only pair with a
Runner you mean to: a test should use an isolated one, never your daily Dev or
Working Runner.

### Tests

```bash
npm run typecheck                       # the workspace, then apps/mobile
npm run test:client                     # includes mobile-models and surfaces-models
MAESTRO=/path/to/maestro npm run test:mobile-simulator   # needs the Release app installed
```

`test:mobile-simulator` drives the app with [Maestro](https://maestro.dev)
(Java 17+). It pairs, opens the Inbox, allows a request, replies, and uses Send
now behind a running turn. It then checks what the fixture Runner received:
device credentials only, allowlisted RPCs only, the approval and the messages.
The lifecycle flow keeps a stream idle for three minutes, then sends the app
to the background and back. Screenshots, dark and light, go to
`.cache/mobile/`. Maestro installs as a release zip from GitHub if Homebrew
cannot install it.

## Run it on your iPhone

The phone must reach your Runner: today that is your tailnet (Tailscale on the
iPhone, signed in to the same tailnet; [REMOTE.md](../../REMOTE.md)). Pair by
scanning the QR code in the app.

**Without an Apple Developer account** (free provisioning):

1. In Xcode, open `apps/mobile/ios/Lazybox.xcworkspace`, select the Lazybox
   target → Signing & Capabilities, choose your Apple ID's **Personal Team**,
   and change the bundle identifier to one of your own (for example
   `com.<you>.lazybox`). Free teams cannot use `ai.lazybox.mobile`.
2. Turn on **Developer Mode** on the iPhone (Settings → Privacy & Security),
   connect it, choose it as the run destination, and choose the **Release**
   build configuration (Product → Scheme → Edit Scheme → Run), so the app
   carries its JavaScript and needs no Metro.
3. Run. The first time, trust the developer on the phone (Settings → General →
   VPN & Device Management).

A free profile **expires after 7 days**. The app then stops opening until you
build it again. A free team can have three such apps on a device. Push
notifications, TestFlight and App Store distribution are not available.

**With the Apple Developer Program** ($99 a year): a profile lasts a year,
the bundle id can be the project's, and builds can go to TestFlight. Push
needs it (APNs keys belong to a team).

## Native alerts (opt-in, pending hardware qualification)

The default build has no APNs entitlement or gateway. The iOS 17+ integration
uses the existing paired connection and the Runner notification preferences.
The separate [gateway](../../services/runner/code/cmd/push-gateway/README.md)
owns the Apple identity. An authorized build sets all of the following before
Expo prebuild and bundling.

- `LAZYBOX_MOBILE_PUSH_GATEWAY` is the approved HTTPS origin, without a trailing slash.
- `LAZYBOX_MOBILE_PUSH_KEYCHAIN_GROUP` is the provisioned App Identifier Prefix
  followed by `.ai.lazybox.mobile.alerts`. Only the push key and routing identity
  are shared with LazyboxAlerts. The device signing key stays app-only.
- `LAZYBOX_MOBILE_APNS_ENVIRONMENT` is `development` or `production`, matching
  the app profile and gateway.

The Expo plugin adds the service extension. The workspace override keeps its
prebuild tooling on Expo SDK 58, matching the app and TypeScript toolchain.
Both targets need provisioning on the same team. Check that the extension's
bundle ID ends in `.notification-service`. In This phone, enable alerts and
send a test. Record iOS and app builds, foreground, background, cold and
locked launch, permission denial and retry, token rotation, stale decisions,
offline behavior and revocation before enabling distribution. No signed or
live delivery is established by the simulator build.

On macOS 14 or later, this offline check passes a fresh encrypted Runner
fixture to the extension decoder. It exercises signature rejection too.

```sh
mkdir -p .cache
xcrun swiftc -target "$(uname -m)-apple-macos14.0" apps/mobile/targets/alerts/NotificationService.swift apps/mobile/e2e/AlertInterop.swift -o .cache/alert-interop
export LAZYBOX_TEST_ALERT_DECODER="$PWD/.cache/alert-interop"
(cd services/runner/code && node ../../../scripts/go-test-guard.mjs -count=1 ./internal/nativepush)
```

## Next

Not in this slice, in rough order:

- **The Secure Enclave key** (spike S2): the device key moves from the Keychain
  into the Secure Enclave through a small Swift module, as another `KeyProvider`.
- **Live Activities** for a running turn, **App Intents** (Shortcuts and Siri:
  "What needs me?"), **TestFlight**.
- The offline cache (last Inbox and tails in SQLite, read marks), swipe
  actions on rows, several Runners, spoken replies, diff review, PR status.

Pairing links use HTTPS. Local simulator fixtures can also use HTTP on
localhost, 127.0.0.1, or ::1. If forgetting a pairing fails, unlock the phone
and retry. Tap the conversation header for its full title and workspace.
Backgrounding the app while dictating keeps the latest recognized words in
the draft.
