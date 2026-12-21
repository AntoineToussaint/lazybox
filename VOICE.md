# Voice

Dictation into the message box, spoken commands for the app, and read-aloud.
On-device and private by default. User guide:
[docs/guides/voice.md](docs/guides/voice.md); every setting:
[docs/reference/voice-settings.md](docs/reference/voice-settings.md).

## Local correction preview

With **Suggest corrections in chat** enabled, the composer checks its draft
after 300 ms of inactivity. It uses the workspace and conversation names
and up to 12 recent transcript entries. Only user prompts and agent text
supply conversational vocabulary. The check is local, ignores drafts over
2,000 characters and shows one suggestion at a time. It runs on text from
any input method, including silent dictation after insertion. Applying a
change is a separate user action and never sends a turn.

## Experimental silent dictation

The magic wand works in any supported agent composer. Install the local
research recognizer with its adjacent visual speech bundle on the
Runner machine. The Runner searches its PATH and probes
`lazybox-visual-speech --visual-speech-check` for `visual-speech-v1`. The wand appears
after a successful check and the next Info refresh. Ordinary ACP chat and
microphone dictation work independently. Use only with permission from
everyone in view and within the installed model's research license.

After **Start camera**, the client opens `StreamSilent` with the last 500
characters of the draft as optional context. The Runner starts one
`lazybox-visual-speech --visual-speech` process and returns an ephemeral upload ID.
The client requests 1920 by 1080 video when available. The bundled
[Pico detector](packages/surfaces/src/voice/pico/README.md) runs locally.
Automatic streaming requires three detections of the same subject and
a usable crop for at least half a second. Motion matching can bridge
missed detections during framing. After a pause the crop must stay
stable for at least 160 ms before uploads resume. The dialog allows 25 seconds to frame.
Both modes show a three-second local countdown before encoding and uploading.
Automatic framing zooms to a square 1.3 times the detected face size during the countdown.
The red Recording banner and eight-second clock begin with the first captured crop.
Sustained tracking loss during the countdown returns to framing.
**Frame manually** switches to a fixed center crop spanning 80% of the
shorter camera dimension. This mode skips local detection and waits for
**Start recording** before transmitting the square shown in the preview.
The client crops the original camera image before resizing.
Up to 16 cropped squares wait in memory for JPEG encoding, so a delayed callback
does not block sampling. If the browser misses more than two frame intervals,
sampling resumes from the live camera and the dialog flags the gap. Ordered, non-replayed
`PushSilent` batches contain up to ten 384 by 384 JPEGs (128 KiB each).
When the detector misses a frame, the client looks near the last position
for the same upper-face pattern at nearby scales. The reference comes from
the most recent confirmed detection and lives only in memory during capture.
During fast motion the crop follows position more quickly and holds its zoom
through small scale fluctuations. A much weaker, closely overlapping detection
of similar size can be treated as a duplicate after tracking locks.
Tracking cannot verify identity. Brief gaps reuse
at most two previous frames. Longer detection gaps pause uploads while the
client shows a live local guide for up to four seconds. The eight-second
limit still applies. On sustained loss the client finishes the available
sample if it already has 20 frames. It never sends the full camera view.
The [frame upload queue](packages/surfaces/src/frame-upload.ts) handles ordering,
backpressure, cancellation and draining independently of the source or codec.
The silent dictation client samples at 25 fps for up to eight seconds, without audio.
The Runner may be on another machine. Video and draft context go to the
Runner and the local recognition process, never to the selected chat agent.

The **Magic wand** dialog shows replaceable previews as the recognizer returns
them, then a final result. Use **Finish** to end capture early. Only **Insert into
draft** changes the message. Sending remains a separate action. Cancel
closes the stream, releases the camera and ends recognition. Neither side
saves the frames. The Runner allows one recording at a time with a
45-second deadline. The old operator command list and clip launcher have
been removed. The previous `RecognizeSilent` RPC returns Unimplemented.
Update client and Runner together to use the new capability.

To test a branch before merging, run `make run` and `make web VIEW=wand` in
separate terminals in the same checkout. Open the full **Magic wand** link
from the second terminal in the browser on the computer with the camera.
On macOS use `make web VIEW=wand OPEN=1` to open it directly in your
default browser. Keep that link private. A new tab needs the full launch link because the
address bar no longer contains sign-in details after the page loads.
For the regular `make web` launcher, select **Magic wand** on the launch
screen. This development-only
page uses the regular capture dialog without starting an agent. **Keep result**
shows text on the page until you reload. Allow camera access for both the
site and the browser in system settings.

For a local Runner integration check, put the bundle directory containing
`lazybox-visual-speech` on PATH, set `LAZYBOX_TEST_SILENT_FRAMES` to a directory of
sorted 25 fps JPEGs and `LAZYBOX_TEST_SILENT_EXCERPT` to a known phrase.
From `services/runner/code`, run
`node ../../../scripts/go-test-guard.mjs -count=1 -run '^TestSilent' ./internal/transport`.
Without the frame directory the sample test skips and fixture tests still run.
For a tightly cropped square sample of 20 to 200 frames, run
`node scripts/check-face-crop.mjs` at the repository root with the same settings.
Set `TEST_CHROMIUM=1` for Chromium instead of WebKit.
It places the speaker and a brief second face in a simulated HD scene, runs
the real local detector and sends temporary crops through the Runner test.
Set `TEST_FACE_PAN=1` to move the speaker across 570 pixels and check the
same expected phrase on the moving footage. A tracking pass alone does
not verify recognition.

### Optional text correction

The wand checks recent chat vocabulary on the device. The separate
**Use Vertex suggestions** checkbox defaults off. With it enabled, the
owner-only, non-replayed `CorrectDraft` RPC carries one to four hypotheses
and up to five excerpts of 500 characters each. These include recent prose
and the draft or standalone topic. Exclude tool messages and commands.
Text may be sensitive and calls may incur charges. Video stays on the
existing recognition path.

Install a trusted `lazybox-draft-correction` executable on the Runner PATH.
The Runner invokes it with `--correct-draft` and sends one JSON object with
`candidates` and `context` arrays over stdin. The program owns Vertex credentials
and returns a JSON object with one `suggestion` string, empty to abstain.
The Runner times out after eight seconds. New hypotheses cancel obsolete
requests. The original stays selectable throughout review. No suggestion
submits a message. From `services/runner/code`, run
`LAZYBOX_TEST_VERTEX_CORRECTION=1 node ../../../scripts/go-test-guard.mjs -count=1 -run TestCorrectDraftVertex ./internal/transport`
for a billable synthetic test.

## Wispr Flow

Select the Wispr Flow engine to start and stop dictation with the composer
microphone. The client records up to 60 seconds, releases the microphone at
stop, and sends mono 16 kHz PCM WAV to the Runner. The Runner calls the official
Voice Interface API with its `LAZYBOX_WISPR_API_KEY`. The key stays on the
Runner and the recording is discarded after processing. Cancel aborts capture
or transcription. The transcript follows the same draft insertion path as the
built-in engines.

Desktop Talk uses a separate streaming path. The Runner exchanges its Wispr key
for a short-lived client token. The desktop sends equal-length 16 kHz PCM packets
to Wispr over WebSocket and submits the final result after commit. Ordinary
composer dictation uses the recording path above.

Workspace reply voices can use installed speech or optional OpenAI synthesis.
Only the Runner holds the OpenAI key. The client requests bounded MP3 segments
as it plays the reply and aborts outstanding work when playback stops.

## Shape

```
 key / mic button / palette mic                        Settings → Voice
          │                                                   │ voice:v1 preference
          ▼                                                   ▼
  VoiceLayer (one per window, in CommandCenter)       voice-session.ts
  Right ⌥ / ⌥Space / ⌥⇧Space, Esc, the pill      ──▶  one dictation per window
          │                                            engines · targets · read-aloud
          ▼                                                   │
  DictationTarget: Composer (useComposerDictation)            ▼
                   CommandPalette (voice query)        SpeechRecognizerHost (platform)
                                                        ├─ desktop: macOS Speech, on-device
                                                        │   (apps/desktop/src-tauri/src/voice.rs)
                                                        ├─ browser: Web Speech (web-speech.ts)
                                                        └─ Wispr Flow: recording → Runner → Wispr API
```

- **`packages/surfaces/src/voice/voice-model.ts`** — the pure part, unit-tested
  in `scripts/voice.test.ts`: preferences, spoken commands (EN/FR, trailing
  only, negation-aware), spoken punctuation, how recognizer results (one
  *segment* per stretch of speech, kept in order, so a later one never
  replaces an earlier one; a final settles one, and its trailing command
  counts only when nothing was said after it) become text, how that
  text joins the draft at the caret, the spoken palette ranking and what voice
  may run, and the speakable form of a reply.
- **`voice-session.ts`** — the live part: the configured engines
  (`configureVoice`, given by the desktop host; the browser's otherwise), the
  dictation targets (palette when open, else the focused or last-focused
  message box), the dictation state machine (starting → listening → stopping →
  idle, or error), the settle timer (`SETTLE_MS`: a command at the end of words
  that did not change for 0.9 s applies — macOS may report one growing stretch
  and no final until it stops), the stop grace (`STOP_GRACE_MS`),
  `finishAndSend` (a send while listening waits for the last words), and
  read-aloud.
- **`VoiceLayer.tsx`** — the voice actions in the registry (`voice.dictate`,
  `voice.command`, `voice.read-latest`, `voice.repeat`, `voice.open-announcement`,
  `voice.stop-reading`), the held keys and `Esc` (window
  capture, before the chord and sequence dispatchers, which skip `hold`
  actions), and the pill. A press shorter than `TAP_MS` (350 ms) turns a hold
  into a toggle. A right-hand modifier alone (`AltRight`, `MetaRight`; the
  default is `AltRight or Alt+Space`) talks once held `LONE_HOLD_MS` (180 ms)
  with no other key; two taps within `DOUBLE_TAP_MS` keep listening and a tap
  while listening stops. Any other key or a click while it is down cancels it
  silently and goes through untouched (`⌥e`, `⌥←`); one within
  `LONE_GRACE_MS` of a start, before any word, drops that dictation (a slow
  `⌥` chord). Until the key has started a dictation in this browser profile
  (`voiceKeyUsed`), a dictation started otherwise shows one line in the pill
  saying another app may own the key: a global shortcut that swallows it never
  reaches the window, so nothing can detect it.
- **`ComposerDictation.tsx`** — the message box as a target; the live words are
  drawn by an overlay (a transparent copy of the textarea's text with the live
  span tinted and underlined), so the textarea itself stays a plain controlled
  input. Previews are not saved; the draft is saved when the dictation ends.
  A dictation that ends having shown no words leaves the caret alone (putting
  it back later would undo the key that ended it, such as ⌥→ in a slow ⌥ chord).
  Typing takes over; sending (Enter, the immediate-send shortcut, or the Send button) while listening stops, lets the
  recognizer settle, then submits the same form.
- **`CommandPalette.tsx`** — a spoken query ranks by words (`spokenScore`), not
  letters in order. `spokenDecision` runs a clear winner (≥ 70 and 12 ahead of
  the next), asks about one that needs a yes (`voiceConfirms`: the person's own
  actions, and any registry action marked `destructive`), and otherwise leaves
  the list to pick from.
- **`useReadAloudReplies.ts`** — reads a reply when its `turn_ended` arrives
  after the conversation came up (and, where the Runner stamps `capturedAt`,
  within 10 s), once across windows (`claimReading`).

## Engines

### macOS: the Speech framework through objc2

`src-tauri/src/voice.rs` drives `SFSpeechRecognizer` with
`requiresOnDeviceRecognition` (when the language supports it),
`SFSpeechAudioBufferRecognitionRequest` fed from an `AVAudioEngine` input tap,
`addsPunctuation` on macOS 13+ (checked with `respondsToSelector`), and
`AVSpeechSynthesizer` for read-aloud. Every Objective-C object lives on the
main thread (thread-locals; commands hop there with `run_on_main_thread`).
Results go only to the webview that started the recognition (`voice-event`,
`EventTarget::webview`). One recognition for the whole app: starting one in a
window cancels another window's.

**Pauses.** After a pause the recognizer starts a new utterance, and on
current macOS `bestTranscription` then holds only the new words; it may also
end its task (a final result, or error 1110 "no speech"). `Segmenter` turns
the results into numbered segments: the end of an utterance
(`speechRecognitionMetadata`, non-nil on its last result) or a result that is
not a continuation of the previous one (`starts_over`: fewer words and not how
the previous began, or two words fewer) emits the open segment as final and
starts the next number. A recognizer that repeats what it closed at the start
of later results has that prefix removed. When a task ends and the page has
not stopped, `after_task` starts a new task on a fresh request that the same
tap feeds (`listen_again`; the engine and tap keep running, so the pill never
blinks), with the next segment number; superseded tasks' callbacks are
ignored by generation. Listening ends by itself after `QUIET_LIMIT_MS` (60 s)
with nothing heard or `QUIET_TASKS` tasks in a row that heard nothing.
"Nothing was heard" is reported only when nothing was heard since the start.

**Why objc2 and not a Swift helper.** The app already binds AppKit and WebKit
with objc2 (`capture.rs`), at the same crate versions; `objc2-speech`,
`objc2-avf-audio` and `objc2-av-foundation` are the same generated bindings, so
voice adds no toolchain (no `swiftc` in `build.rs`, no Swift runtime to bundle,
no second build system for CI), no process boundary, and no IPC protocol to
version. A helper executable would also be a second TCC identity: macOS
attributes microphone access to the *responsible* process, which for a helper
depends on how it is launched — a trap the in-process code avoids. The cost is
`unsafe` calls against Objective-C APIs; they are confined to `mod native`,
and everything with logic in it (permission mapping, language tags, events,
levels, rates, the privacy-pane URLs) is pure Rust with unit tests.

**Privacy model.** A language without on-device support is refused unless
`allowServer` (Settings: *Use Apple's server when needed*, off by default).
`Status.onDevice` is the recognizer's own `supportsOnDeviceRecognition`; the
UI claims "on-device" only from it. No audio buffer is kept: the tap appends
to the request and returns.

**Permissions.** `Info.plist` (merged into the bundle and embedded in a dev
binary by `tauri-codegen`) carries `NSMicrophoneUsageDescription` and
`NSSpeechRecognitionUsageDescription`; without them macOS kills the app on
the first request. `voice_request_permission` asks for speech recognition,
then the microphone; the first dictation calls it when either was never asked,
so nobody has to find Settings first. A release is signed with the hardened runtime
(`packaging/release.tauri.json`), which denies the microphone unless the app
declares `com.apple.security.device.audio-input`: `src-tauri/Entitlements.plist`,
named by that overlay and checked by `scripts/release/release.test.mjs`.

**Web panels** are child webviews labelled `viewer-…`: they hold no capability
(`host::APP_WEBVIEWS`), so they cannot call `voice_*`, and `viewer.rs` denies
them device permissions. Voice changes neither.

### Browser: Web Speech

`web-speech.ts`: `SpeechRecognition` / `webkitSpeechRecognition`, continuous
with interim results; `processLocally` where the browser offers it
(`SpeechRecognition.available`), and only then `onDevice`. No level: the pill
pulses on `speechstart`/`speechend` (opening a second `getUserMedia` stream
for a meter breaks Safari's recognizer and would prompt twice). Read-aloud is
`speechSynthesis`. A browser ends a continuous recognition on its own after a
pause; until the person stops, a new one starts and its results continue the
segment numbers (what the old one still had in progress is sent as final
first), with the same quiet limits as the Mac. An empty interim update leaves
the last words visible, and an empty final result settles those words. The
phone web app uses the same code; where the browser has
no recognizer (Firefox, iOS Safari without Siri) the button is hidden and the
keyboard's own dictation works in the text field.

### Optional: local Whisper (design, not shipped)

For higher accuracy on technical vocabulary (identifiers, file names), and for
languages macOS does not offer on-device.

- **Engine.** `whisper.cpp` (MIT) compiled into the desktop host as a static
  library through the `whisper-rs` crate, Metal on Apple silicon, CPU
  otherwise. A third `SpeechRecognizerHost` (`id: 'whisper'`) behind
  Settings → Voice → Engine.
- **Model.** Not bundled. Settings offers *Download model* with the choice and
  its size: `base.en` (142 MB, English), `small` (466 MB, multilingual,
  recommended), `large-v3-turbo` (1.6 GB). Downloaded from the pinned
  Hugging Face revision of `ggerganov/whisper.cpp` into the app's data folder,
  verified against a SHA-256 kept in the source, resumable, cancellable, with
  progress in Settings; deletable there. The only network use, and only on
  that click.
- **Streaming.** Whisper is not streaming. The tap fills a ring buffer at
  16 kHz mono; every 700 ms the last 10–15 s are decoded with the previous
  text as the prompt and emitted as the live segment; a VAD silence of 600 ms
  (or the stop) finalizes the segment — the same `result` events as today, so
  the TypeScript side does not change. Punctuation comes from the model.
- **Vocabulary.** The current workspace's file and symbol names (top N by
  recency) go into the initial prompt, which is where Whisper beats the system
  recognizer for code talk.
- **Privacy.** Always on-device (`onDevice: true`).
- **Cost.** About 1 GB of memory for `small` while dictating, released after a
  minute idle; first decode ~1 s on an M1.
- **Toggle.** `engine: 'whisper'` appears only once a model is installed.

## Tests

- `scripts/voice.test.ts` (in `test:client`): spoken commands EN/FR,
  punctuation, segment folding and settling, joining the draft, palette
  ranking and decisions, read-aloud text, preferences, keymap migration and
  validation of held keys.
- `scripts/test-voice.mjs` (`test:voice`, release gate `voice`): Playwright
  against the fake Runner with a fake speech engine injected into the page
  (a `SpeechRecognition` whose partial and final results the test says, and a
  recording `speechSynthesis`). Live transcript and its marking, editing, hold
  and tap, `Esc`, the pill's buttons, typing over, "new line", "send" with and
  without sending by voice, "annule", Vim normal mode, French, palette voice
  commands with a confirmation, read-aloud of a reply (and not of history, and
  not while dictating), Settings → Voice (privacy note, key recorder with
  Right ⌥ alone and a left modifier refused, language), a pause that ends the
  browser's recognition (both stretches kept), `⌘↵` while listening, Right ⌥
  held, with another key, and tapped twice, the "another app may use the key"
  line, and a browser without speech recognition. WebKit by default,
  `TEST_CHROMIUM=1` for Chromium.
- `src-tauri/src/voice.rs` unit tests (`make check-desktop`): permission
  states of both frameworks, BCP 47 parsing, the language list, the event
  wire format, levels, privacy-pane URLs, read-aloud bounds, utterance
  boundaries and segment numbering (`Segmenter`), and when a pause keeps
  listening (`after_task`).

## Manual checklist: the real macOS engine

CI cannot exercise the microphone or the Speech framework. Before a release
that touches voice, on a Mac (Apple silicon and, if possible, Intel), with a
bundled build (`make build-desktop`, then open the `.app`; a dev binary run
from a terminal is attributed to the terminal by TCC):

1. **Fresh permissions.** (The bundle id is `ai.lazybox.v2.desktop` for a dev bundle, `ai.lazybox.app` for a release.) `tccutil reset Microphone ai.lazybox.v2.desktop` and
   `tccutil reset SpeechRecognition ai.lazybox.v2.desktop`. Settings → Voice
   shows both *Not asked yet*; **Allow…** shows the two macOS prompts with the
   Info.plist sentences; both become *Allowed*. Reset again and press `⌥Space`
   in a conversation instead: the same prompts appear, then *Voice is ready*
   (the held key came up while the prompt had the keyboard).
2. **Denied.** Deny the microphone in System Settings. Settings → Voice shows
   *Blocked*; the button opens Privacy & Security → Microphone; allow it,
   switch back: the state refreshes. `⌥Space` while blocked shows the pill's
   error with **Voice settings**.
3. **Hold to talk, English.** Hold `⌥Space`, say "fix the login bug comma then
   run the tests period", release. The pill shows the red light, a moving
   level, the time and *On-device*; words appear live, underlined; the result
   is "Fix the login bug, then run the tests." Nothing is sent.
4. **Tap, French.** Language *Français (France)*. Tap `⌥Space`, say « corrige
   le test à la ligne puis relance », pause, say « arrête ». Two lines; the
   light goes off.
4b. **Pauses.** Tap `Right ⌥` twice. Say "look at the logs", wait 3 s, say
   "and fix them", wait 10 s, say "then run the tests", tap `Right ⌥` once.
   All three stay, in order; the pill never blinks; no "Nothing was heard".
   Hold `Right ⌥` with a 3 s pause in the middle of a sentence: both halves
   stay.
4c. **Right ⌥.** `⌥e` then `e` types an accent and never shows the pill; `⌥←`
   moves by word; a single quick tap does nothing; releasing it inserts
   nothing. With the ChatGPT app's launcher on `⌥Space`, start from the mic:
   the pill says another app may use the key.
4d. **⌘↵.** While listening, say "ship it" and press `⌘↵`: "Ship it" is sent
   once with its last word. A capable agent receives the words inside its current turn.
5. **Send.** Turn on *Send when I say "send"*; dictate "ship it send": the
   message "Ship it" is sent once. Turn it off; "send" only stops, with the
   *Press ↵ to send* note.
6. **Cancel.** Dictate, press `Esc`: the draft is as before. Say « annule »:
   same.
7. **On-device only.** Pick a language marked *needs Apple's server* with the
   switch off: dictation refuses with the System Settings hint; with Wi-Fi off
   and an on-device language, dictation still works.
8. **Palette.** Hold `⌥⇧Space`, say "next agent that needs me": the
   conversation opens. Say "tell the agent to continue" (an action of yours):
   it asks; "yes" runs it.
9. **Two windows.** Start dictation in a detached chat, then press `⌥Space` in
   the main window: the first stops (one microphone). Close a window while
   dictating: the menu-bar microphone indicator turns off.
10. **Read aloud.** Replies: *First paragraph*, a voice and 1.3×; **Play a
    sample**; let an agent finish a turn: its first paragraph is read once,
    even with the conversation open in two windows; `Esc` stops it. Start
    dictating while it reads: reading stops.
11. **The indicator.** At no point is the macOS microphone indicator (orange
    dot in the menu bar) on without the pill's red light, and vice versa.
12. **Web panel.** Open a site that asks for the microphone in a Web panel: it
    is refused, and no prompt appears.

## Shared desktop audio

All same-origin Lazybox windows use the Web Locks API for exclusive audio
ownership. Replies queue in arrival order on a reply lock, then read whole
under the audio lock, which microphone capture also takes. The current speaker
is shared across windows; workspace identities, rather than display names,
scope voice preferences. There is no per-workspace voice focus and no spoken
quick questions: every workspace is heard, and requests are answered in the
conversation or the inbox.
