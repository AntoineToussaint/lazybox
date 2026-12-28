# Voice: dictate, say commands, hear replies

Talk to your agents instead of typing: hold a key, speak, let go. The words
appear in the message box as you say them, you fix what you want, and you send.
You can also say a command ("next agent that needs me", "open changes") and have
replies read to you.

The automatic engine on macOS recognizes speech on your Mac. Lazybox does not save dictation recordings.

## Dictate silently with the camera

When the Runner detects a compatible visual speech recognizer, the
composer shows a **Magic wand** beside the microphone in any supported chat.
The camera belongs to the device running the client. For a web test, open
the Agent window link in a local browser with camera access. The Agent
browser panel does not forward your webcam.

Select the wand, choose **Start camera** and allow camera access. Center your
face in the guide in good light. Wait for the square preview and streaming
indicator, then mouth a short phrase. If tracking stops, try again.

Your device tracks your face locally. The Runner receives the square crop
without audio and up to the last 500 characters of your draft for context.
The crop can include nearby people or objects. Keep private material out of view. The preview can change as more frames arrive.
**Cancel** or Esc stops the stream and leaves the draft unchanged. Frames
already sent may have been processed.

Choose **Stop and transcribe**, or let streaming stop after eight seconds.
Choose a match and click **Insert into draft**. Review the words and edit
them before sending. Even the word “send” stays in the draft. Canceling
during recognition or review leaves the draft unchanged.

## Review contextual corrections

Turn on **Settings → Voice → Draft corrections → Suggest corrections in chat**.
After a brief pause in typing or dictation, the composer can show a word
to replace, its suggested spelling and the source of the suggestion. For
example, after discussing “run tests”, you might see **desks → tests** in
a draft that says “run desks”. Silent dictation is checked after insertion.

Choose **Apply** to change the draft, **Undo** to revert that change before
editing further, or **Dismiss** to leave it alone. While the microphone is
listening, stop dictation before applying. Sending uses the words in the
message box and never accepts an outstanding suggestion.

Suggestions use local spelling and phrase matches from the workspace name,
conversation title and recent chat. They make no extra network requests.
The tool skips long drafts, slash commands and inline code. It can miss
errors or suggest a valid word in the wrong place.

## Dictate a message

For direct Wispr Flow dictation, configure `LAZYBOX_WISPR_API_KEY` in the
Runner environment with an approved [Wispr Voice Interface API key](https://api-docs.wisprflow.ai/quickstart).
Select **Wispr Flow** under **Settings → Voice → Engine**, then click the
composer microphone. Click **Stop dictation** to close the microphone and
insert the transcript into your draft. Press Esc to discard a recording.
The finished recording goes through this Runner to Wispr Flow.

1. Click into a conversation's message box (or just have one on screen).
2. **Hold `Right ⌥`** — the Option key on the right of the space bar, on its
   own — and speak. A small pill shows a red recording light, the microphone
   level and the time; your words appear in the message box, underlined while
   they are still being recognized.
3. **Release it.** The words settle into ordinary text. Edit them, then press
   `↵` (or `⌘↵`) to send. While the agent works, `↵` queues the message
   and `⌘↵` steers a capable agent or uses Send now.

Tap `⌥Space` to start listening and tap it again to keep the draft. Hold and release
`⌥Space` to keep the text for editing. Pausing to think is fine: what
you said before the pause stays, and the words after it follow.
When a browser yields an empty speech result during a pause, Lazybox keeps
the words it already heard.

`Right ⌥` with any other key is still an ordinary `⌥`: `⌥e` for an accent or
`⌥←` to move by word starts nothing, and a quick tap does nothing either.

Dictated words go where the cursor was, with spaces and capitals as if you had
typed them: "Look at" + *the logs* gives "Look at the logs"; after a full stop
the next word gets a capital.

| To… | Do this |
| --- | --- |
| Keep listening without holding the key | **Tap `Right ⌥` twice** (or tap `⌥Space` once); tap `Right ⌥` or `⌥Space` to stop, or click ■ in the pill to keep the draft |
| Send what you said | `⌘↵` (or `↵`) while listening or after: the last words settle, then the message goes (while the agent works, `⌘↵` steers when supported and `↵` queues) |
| Use the mouse | Click the **microphone button** next to Snippets to start. Click the same button again to keep the draft, or click ■ in the pill to keep the text for editing. |
| Throw away what you just said | `Esc`, the **×** in the pill, or say "cancel" / "annule" |
| Take over with the keyboard | Just type: the words stay and listening stops |
| Move the pill | Drag it; it stays where you put it |

Send explicitly with the keyboard, the Send button, or an enabled spoken send command. With Vim editing on, it works in
any mode: in normal mode the words go after the cursor, as with `a`, and `Esc`
cancels the dictation without changing your mode. After stopping or canceling,
you can immediately select and edit the text in the composer.

### When the key does nothing

Another app's global shortcut takes a key before Lazybox sees it: `⌥Space` is
the launcher of the ChatGPT app, and a common choice for Raycast and Alfred
(`⌘Space` is Spotlight, `⌃Space` switches the input source). Lazybox cannot
tell, so until the key has worked once the pill says so when you start from
the microphone button. Use `Right ⌥`, or pick another key in **Settings →
Voice → Keys**.

### Spoken commands

Say one of these at the **end** of what you dictate (after it, pause for a
moment or release the key):

| Say | English | Français | What happens |
| --- | --- | --- | --- |
| Send | "send", "send it" | « envoie », « envoyer », « envoie-le » | Sends the message — only if **Send when I say "send"** is on (off by default). Otherwise listening stops and you press `↵`. |
| New line | "new line" | « nouvelle ligne », « à la ligne » | Starts a new line and keeps listening |
| Cancel | "cancel" | « annule », « annuler » | Drops what you dictated and stops |
| Stop | "stop", "stop listening" | « arrête », « arrête la dictée » | Stops and keeps the text |

A command only counts at the end: "send the logs to the agent" stays text, and
so does "don't send". Change the words, or turn commands off, in
**Settings → Voice**.

### Punctuation

On macOS 13 and later the Mac punctuates as you speak. You can also **say**
punctuation: "comma", "period", "question mark", "colon", "new paragraph" —
or « virgule », « point », « point d'interrogation », « deux points »,
« nouveau paragraphe ». (French gets its space before `?` `!` `:` `;`.)

## Say a command

**Hold `⌥⇧Space`**, say what you want, release. The command palette opens and
fills in as you speak:

- "next agent that needs me" → *Next conversation that needs you*
- "open changes" → the Changes panel
- "switch to Beta" → the *Beta release* workspace
- « ouvre les réglages » → Settings

A clear match runs at once, and a small note says what you said and what ran.
When several things match, they stay in the palette: pick one with `↑` `↓` and
`↵`, or say it again. Your own actions (from `actions.yaml`) and anything that
cannot be undone **always ask first**: say "yes" / « oui » (hold the key again)
or press `↵`.

The microphone button in the palette's search field does the same with a click.
With the palette already open, `⌥Space` talks to the palette too.

## Read aloud

**Settings → Voice → Read aloud** can read to you:

- **Agent replies** — the first paragraph or the whole reply, when a turn ends in
  a conversation you have open. Code blocks are named ("code block"), not read;
  links are read as their text.
- **Conversations that need you** — fresh questions, pending approvals, and failures that need attention. Short
  choices can be read with the question. If you are dictating, Lazybox waits
  until you finish and skips requests that have already been resolved.

Use **Read latest reply**, **Repeat last announcement**, or **Open that
announcement** in the command palette when you want to follow up. Say “open
that” with the voice command shortcut to jump to the conversation that was
announced. On a paired phone, tap the speaker in a conversation header to
read its latest reply.

Pick a voice and a speed, and **Play a sample**. `Esc` (or ■ in the pill, or
*Stop reading aloud* in the command palette) stops reading. Nothing is read
while you dictate.

## Where it works

| | Dictation | On-device | Read aloud |
| --- | --- | --- | --- |
| **Desktop app (macOS)** | macOS speech recognition | **Yes** for every language your Mac has for dictation | macOS voices and installed local packs on Apple Silicon |
| **Browser** (Chrome, Edge, Safari) | The browser's speech recognition | Only where the browser says so — Chrome usually sends audio to Google, Safari to Apple | The browser's voices |
| **Phone** (paired web app) | The phone browser's speech recognition: tap the microphone to start, then tap it again to keep the draft | As in the browser | Read the latest reply on demand |
| **Firefox**, or iOS Safari without Siri | No speech recognition: the microphone button is hidden | — | Firefox reads aloud |

On a phone without the button, use the **microphone on the keyboard**: iOS and
Android dictate into the message box like any text field.

## Privacy

- The microphone is on **only while the recording light shows** in the pill —
  from the moment you start until you release, stop or cancel.
- **No audio is ever saved**, by the app or the Runner. Only the text you keep
  reaches the conversation, and only when you send it.
- On the Mac, recognition is **on-device by default**. A language your Mac
  cannot recognize itself does not dictate unless you turn on **Use Apple's
  server when needed**; Settings → Voice then says the audio goes to Apple.
- **Settings → Voice** says plainly where audio goes for the engine and
  language in use. It says "on-device" only when the engine confirms it.
- Web pages you open in a **Web panel** never get the microphone.

## First time on the Mac

The first dictation asks macOS for two permissions: **Speech Recognition** and
the **Microphone**. Say yes to both. If you said no, **Settings → Voice** shows
which one is blocked with a button that opens the right page of System
Settings → Privacy & Security; switch Lazybox on there and come back — Settings
checks again by itself.

To dictate in a language on-device, it must be installed for dictation:
**System Settings → Keyboard → Dictation → Languages**.

## Settings → Voice

Every option, with its default, is in the [Voice settings
reference](../reference/voice-settings.md). The keys can be changed there (or in
**Settings → Shortcuts**): one key held with `⌥`, `⌃` or `⌘`, a function key,
or `Right ⌥` or `Right ⌘` alone (`AltRight`, `MetaRight` in `keys.yaml`). A
left modifier alone is refused: it is pressed with other keys all the time.

## When something is wrong

| You see | Do this |
| --- | --- |
| "Allow speech recognition for Lazybox…" or "…the microphone…" | Settings → Voice → the button next to the blocked permission |
| "This Mac cannot recognize that language on-device" | Add it in System Settings → Keyboard → Dictation, pick another language, or allow Apple's server |
| "Nothing was heard" | Check the input device in System Settings → Sound, then hold the key and speak |
| The dictation key does nothing | Another app has it (see [When the key does nothing](#when-the-key-does-nothing)): use `Right ⌥` or pick another key |
| "This browser has no speech recognition" | Use Chrome, Edge or Safari, the desktop app, or the keyboard's microphone |
| Words go to the wrong conversation | Click into the message box you want first: dictation goes to the one with the focus, else the one you used last |

## Catch Me Up

Open **Extensions**, install **Catch Me Up**, then choose **Allow and turn on**.
In a desktop chat, choose **10s** for the goal and current result, **30s** for
recent progress and anything waiting for you, or **1 min** for decisions,
verification and next steps. Lengths are approximate. **Stop** cancels
preparation or playback. Dismiss the text with the close button. Changing
the narrator or tone also clears the previous text.

Each new summary uses your conversation’s subscription. Lazybox sends
excerpts of the conversation and related artifacts to a separate read-only
assistant and keeps that context in Runner history. Your working agent
receives no message. Choosing **10s** generates only the short recap.
The first play of each other length uses a separate request. Replaying
a length in the same open chat reuses its text while the conversation
evidence, word budget and attitude match. Speech starts once the requested
text is ready.

Choose a **Recap voice** beside the length buttons. In a narrow chat, the
voice name and durations stay visible while the Voice label and play icons
make room for **Preview** and **Stop**. **Preview** reads the voice name
without summarizing the conversation. Your choice applies only to
recaps in this workspace. The menu has at most six choices. **Workspace**
shows and follows your usual voice. Local packs appear first, followed by
recommended system voices. If all three packs are installed, one of the two
paid OpenAI suggestions can give way to your saved voice or a Premium
voice in your language.
Find all system voices in **Settings → Voice**. Talk’s **Workspace voice**
menu also lists all supported OpenAI voices.

With no voice chosen, Catch Me Up prefers an installed Premium voice in
your device language. On a Mac, download one in **System Settings →
Accessibility → Read & Speak → System voice**. Choosing an OpenAI voice
sends the voice name or spoken recap to OpenAI and uses the configured API account.

Turn on **In character** and choose a length. The assistant writes the
entire recap in the narrator’s voice using the current conversation and
its related artifacts. The personality shapes the wording from the
first sentence. Each narrator reacts to a specific detail in the recap.
When a detail fits the narrator’s world, the response can draw on it.
Use the pencil to edit the personality for this voice in this workspace.
The counter shows how much room remains out of 1,200 characters. If you
go over, shorten your draft before saving. An older Runner may still
prepare all lengths together and limit edits to 240 characters.
Choose **Reset** and then **Save** to restore the default. Switching off
**In character** keeps your edits.

The recap assistant receives your prompt through the conversation
subscription and the Runner may retain it in history. Keep secrets out.
The prompt affects recap wording only. It does not change agent behavior.

### Local English voices on Apple Silicon

If you have the packs installed, choose **HAL 9000 · Local**, **Darth Vader · Local** or **GLaDOS · Local**
beside **Voice**. Try **Preview** before playing a recap. The first words can
take a few seconds, especially for Darth Vader. **Stop** also works during
startup. Speech runs on the Mac. New summaries still use your subscription.

These optional community models and their runtime are installed separately.
The [desktop setup](../../VOICE.md#optional-local-speech-packs) lists the files.
After installing or removing a pack, switch back to Lazybox. If the selected
voice says **Voice unavailable**, choose **Workspace** or a different voice.
Talk and Settings have their own voice choices.

## Talk in a desktop conversation

With an empty draft, click **Talk**. Speak your message and pause for about a
second and a half to send it to the current agent. Lazybox waits for the reply,
then listens again. Talk uses the recognition engine selected in Voice settings.
With Wispr Flow selected, Talk streams microphone audio directly to Wispr. The Runner issues a two-minute client token. A pause commits the turn, and Lazybox sends the final transcript.

**Talk back** initially follows Settings → Voice → Agent replies. Changing the
switch saves your choice for future Talk sessions.
The microphone pauses during playback. Turn Talk back off to stop playback and
read replies in the compact view. **Show history** reveals the transcript.
**End Talk** brings back the composer. A pending agent request pauses listening and reveals the request for review.
With Talk back on, you also hear the request summary. Talk resumes automatically
when the request is resolved and the agent is ready.

With **Talk back** on, choose **Workspace voice** to give this workspace its own
voice. Lazybox remembers the selection across conversations in that workspace.
Choose **Use default voice** to follow Settings → Voice again.


For optional AI-generated replies, configure `LAZYBOX_OPENAI_TTS_API_KEY` on
the Runner, then choose an **OpenAI** workspace voice. Lazybox sends reply text
to OpenAI through the Runner when reading in that voice. Provider usage is
billed to the configured API account. Choose an installed voice to use local
speech again. Wispr input and the workspace reply voice are independent.

## Several workspaces

Every workspace can speak; none is muted for another. Two settings in
Settings → Voice decide what is read:

- **Agent replies** (Off, First paragraph, Whole reply) reads a reply when a
  turn ends in a conversation you have open. A reply that ends while you are
  dictating is not read; use **Read latest reply** to hear it.
- **Conversations that need you** reads fresh questions, pending approvals and
  blocking failures. Those that arrive while you dictate wait until you stop.
  When several are waiting or arrive together, only the newest is read, after
  a count (“3 items need you.”); the others are not read one by one and stay
  in the inbox.

Desktop windows share the microphone and speaker, so one thing is read at a
time: what starts while another window is reading waits its turn. When the
speaker changes, you hear the workspace name in its chosen voice. To change a
spoken name, use **Rename workspace** in the workspace row menu. Its voice
follows the workspace identity across renames. Answer questions and approvals
in the conversation or the inbox.
