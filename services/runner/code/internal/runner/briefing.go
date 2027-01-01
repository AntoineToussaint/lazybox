package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/preferences"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/sessionstore"
)

// A coding agent's briefing is a list of sections, each with an ID and a
// version (COMMAND_OUTPUT.md, "The briefing"). A conversation is told
// its briefing when it opens, and lives for days, across Runner restarts:
// Lazybox gains capabilities meanwhile. So the Runner records, per
// conversation, the version of each section it was given
// (sessionstore.Record.Briefing), and when one is behind, the conversation's
// next message carries one compact note of what changed: for a built-in
// section, a line per change it missed; for the person's own instructions and
// the conversation's browser, the section as it now reads. Never the whole
// briefing again, never twice for one change, and never into a running turn
// (BriefingForMessage). The person sees the note as one quiet event of the
// conversation (briefing_updated), opened to exactly what the agent received.

// briefingChange is one version of a built-in section.
type briefingChange struct {
	version int
	// since is a phrase this version brought into the section's text. A
	// conversation from before versions were recorded is at the highest
	// version whose phrase what it was told holds.
	since string
	// note says the change in one line, for a conversation behind it.
	note string
	// restates: the note says all that earlier notes did, so a conversation
	// further behind hears only it.
	restates bool
}

// builtinBriefing is a section of the Runner's own text.
type builtinBriefing struct {
	id, text string
	// changes, oldest first: the last is the current version. A change to
	// text adds one (briefing_test.go pins each text to its version).
	changes []briefingChange
}

const supervisionUpdate = "Continue independent, authorized work without routine check-ins. In Definition of done, use dependsOn (row IDs), blockedBy (wait reason), evidence (result) and head (full PR SHA). Run plain CI watches with lazybox run --background -- lazybox items wait NUMBER --head FULL_SHA. Respect approvals and ask for consequential decisions."

const delegationBriefing = "Give sub-agents a short task title and purpose. Ask them to report progress and blockers. Summarize each result and next step in the parent chat."

const closeOthersBriefing = "When asked to close the other conversations here, write “Review closing other conversations” alone on a line without quotes or punctuation. Lazybox offers a preview for the person to end and archive the selected chats while keeping this one. Only the person can confirm. Never claim they closed from the offer alone."

// builtinBriefings are the Runner's sections, in the order an agent reads them.
var builtinBriefings = []builtinBriefing{
	{id: "workspace", text: workspaceBriefing, changes: []briefingChange{
		{version: 1, since: "## Your Lazybox workspace", note: "You work inside a Lazybox workspace: one git worktree per repository, on this workspace's branch. Do not read or edit repositories elsewhere on disk."},
		{version: 2, since: "lazybox workspace request-repo", note: "`lazybox workspace repos` lists this workspace's repositories. For one it lacks, run `lazybox workspace request-repo <name|owner/repo|path> --reason \"…\"`: the person adds it in one click."},
		{version: 3, since: "means Lazybox's own CLI", note: "If `lazybox --version` does not name Lazybox V2, another lazybox comes first on your PATH: run Lazybox's CLI by its full path, `\"" + cliPlaceholder + "\"`."},
		{version: 4, since: "Lazybox tracks the pull requests you open", note: "Lazybox tracks the pull requests you open and shows the person their checks and reviews. For one opened some other way, run `lazybox link <URL>`; `lazybox items` lists them."},
		{version: 5, since: "it has no TTY", note: "A repository may have a home checkout, the person's own clone (`lazybox repo home <name>`): read-only for you. Run a repository's own tools at latest main there; for logins and other commands that need a terminal, ask the person, written as: run in the home checkout of <repository>: `<command>`."},
		{version: 6, since: "takes over its terminal", note: "If your managed command tool offers the interactive action, use it with the command argv for a workspace login. The person reviews the command and enters credentials in its terminal. The tool returns the exit status."},
		{version: 7, since: "Repeat the destination before every command", note: "For terminal buttons, repeat the destination in each paragraph: run in the home checkout of <repository>: `<command>`, or run in your home folder: `<command>`. Put prerequisites and ordering on separate lines. If confirmation is needed, offer one command at a time. For destructive commands, direct the person to Paste in terminal so they can review before pressing Return."},
		{version: 8, since: "lazybox workspace rename", note: "When the person asks to rename this workspace, use `lazybox workspace rename \"DISPLAY NAME\"` to update its sidebar name."},
		{version: 9, since: "ask once using a blocking question tool", note: "When progress requires the person's decision, ask once using a blocking question tool if available, then wait for their answer. If a goal hook continues the turn while the same decision is pending, leave the action pending and work only on independent steps. Silence is not authorization."},
		{version: 10, since: "with agentInput enabled", note: "Use interactive with agentInput enabled for ordinary prompts. After approval, use interactive_read to see the prompt and interactive_write to answer. Keep sign-in handoffs private."},
		{version: 11, since: "In Full Access the command starts immediately", note: "Interactive commands start immediately in Full Access. Keep sign-in handoffs private so the person enters credentials in the terminal."},
		{version: 12, since: "lazybox profile propose", note: "When the person tells you something lasting about themselves, you may propose it for their profile: `lazybox profile propose --field background|expertise|strengths|growing|communication --text \"…\" [--level new|working|expert] --quote \"their own words\"`. They add or dismiss it on a card in this conversation; you never write it."},
		{version: 13, since: "lazybox pr-evidence", note: "When writing a PR, explain impact, decisions, verification and reusable lessons. Include the work record from lazybox pr-evidence. During authorized updates refresh its block with lazybox pr-evidence --update-body and preserve human prose."},
		{version: 14, since: "or a local folder the person names", note: "Ask for a local folder the person names as a project to work on the same way as for a repository, by its absolute path, instead of reading it elsewhere on disk. One that is not a Git repository yet is offered too; adding it makes it one."},
		{version: 15, since: "For file delivery", note: fileDeliveryBriefing},
		{version: 16, since: "Highlight consequential changes", note: highlightBriefing},
		{version: 17, since: "Before stopping, check every requested outcome", note: followThroughBriefing},
		{version: 18, since: "Use **Lesson learned**", note: lessonHighlightBriefing},
		{version: 19, since: "Use **Blocker**", note: blockerHighlightBriefing},
		{version: 20, since: "agentRead", note: interactiveBriefing},
		{version: 21, since: "Full Access adds a clear repository match", note: repositoryAccessBriefing},
		{version: 22, since: "items ready", note: readinessBriefing},
	}},
	{id: "run", text: runBriefing, changes: []briefingChange{
		{version: 1, since: "## Running commands in Lazybox", note: "Run tests, builds and other noisy commands as `lazybox run -- <command>`: the person sees the full output; you get a compact view that keeps the failures."},
		{version: 2, since: `"start_action"`, note: "If the workspace defines actions, start its dev server with the command tool's \"start_action\": it gets the workspace's own port, and the person sees it in Run and Preview."},
		{version: 3, since: "never with & or nohup", note: "Start servers and watchers with `lazybox run -- <command>` too, never with & or nohup: one still running after 20s moves to the background (`lazybox ls` lists your commands, `lazybox stop ID` stops one)."},
		{version: 4, since: "lazybox run --check <criterion>", note: "When your Mission task's approved spec or a spec you bound (`lazybox delivery bind <spec-id>@<version>`) names criteria, run each check as `lazybox run --check <criterion> -- <command>`, and a step it depends on with `--needs <criterion>`."},
		{version: 5, since: "uncommitted changes included", note: "A check's result counts for the exact files it ran on, uncommitted changes included: run the checks again after you commit."},
		{version: 6, since: "lazybox delivery status", note: "Before you report work done, `lazybox delivery status` shows the delivery verdict and which criteria are still open."},
		{version: 7, since: "lazybox review test --member", note: "When reviewing in read-only mode, your shell is read-only: run tests, builds and gates with `lazybox review test --member <repository> -- <command>`. The Runner runs it in a disposable, writable checkout of the reviewed files and records the result in the review."},
		{version: 8, since: "When reviewing in read-only mode", note: "Reviews start read-only. The person can change permissions in this conversation. Follow their selected mode when running commands or editing files."},
		{version: 9, since: "lazybox wait ID", note: "A test run, a check or a build is waited for even when it opens a port. For a command that was moved to the background, never poll with a sleep loop: `lazybox wait ID` blocks until it ends, prints its result and exits with its status; if you do not wait, Lazybox sends you its result when it ends."},
		{version: 10, since: "Start long PR and CI watches", note: "Start long PR watches with `lazybox run --background -- gh pr checks NUMBER --watch`. Let the Runner deliver completion so the conversation stays available."},
		{version: 11, since: "lazybox items wait NUMBER", note: "Wait for a pull request's CI with `lazybox run --background -- lazybox items wait NUMBER` instead of `gh pr checks --watch`: it waits for the checks of the commit you pushed (this checkout's HEAD, or `--head SHA`), never the previous head's, and exits 0 when they pass, 1 with the failing checks listed, 5 on timeout."},
		{version: 12, since: "lazybox items notify NUMBER", note: notificationBriefing},
		{version: 13, since: "For long non-interactive commands", note: "Use `lazybox run --background -- <command>` for long non-interactive jobs unless blocking is required. After any background handoff, continue independent work or end the turn. Do not immediately wait or poll. Check the result Lazybox sends here before dependent work."},
	}},
	{id: "documents", text: documentsBriefing, changes: []briefingChange{
		{version: 1, since: "lazybox artifact put", note: "Publish plans, specs and reports you write for the person as Lazybox artifacts: `lazybox artifact put <file|-> --title \"…\" --kind plan|spec|report|notes|other`, and each revision as a new version with `--id ID`."},
		{version: 2, since: "## Documents you write for the person", note: "Keep those documents in Lazybox, in GitHub-flavoured Markdown: never in an external document tool or connector unless the person names it."},
		{version: 3, since: "--supersedes", note: "Keep one artifact per topic: merge overlapping ones with `lazybox artifact put <file|-> --title \"…\" --supersedes ID,ID`, or retire one with `lazybox artifact retire ID`; do not leave pointer stubs."},
		{version: 4, since: "Prefer Mermaid for workflows", note: "Prefer Mermaid for workflows, state transitions and service interactions. Show entry points, decisions and relevant failure paths. Use tables for comparisons and checklists for procedures; link to the source and document assumptions and unverified work."},
		{version: 5, since: "lazybox artifact template KIND", note: "For structured artifacts start with lazybox artifact template KIND and publish with --kind KIND --format json. Each supported kind has a versioned schema."},
		{version: 6, since: "Publish typed work records by default", note: "Publish typed work records by default. Start with lazybox artifact template KIND and publish with --kind KIND --format json. Use todo-list for actionable work and the native review workflow for selectable findings. Declare Markdown or HTML explicitly when importing a document."},
		{version: 7, since: "Artifacts of the person's other workspaces are yours to read", note: "Artifacts of the person's other workspaces are yours to read: `lazybox artifact get ID` reads one by its ID wherever it is, and `lazybox artifact list --collection WORKSPACE` lists another workspace's. You publish and retire only in your own workspace."},
		{version: 8, since: "Publish a set of requirements as records", note: "Publish a set of requirements as records, not prose: start with `lazybox artifact template requirements` (schema requirements.v1, kind spec). Each requirement has a stable id, a group, a level (must, should or may), a statement and verifiedBy; groups and requirements nest with \"parent\"."},
		{version: 9, since: "Definition of done", note: doneBriefing},
		{version: 10, since: "In report.v1, put the most important result", note: reportBriefing},
		{version: 11, since: "Lead substantial documents with a short executive summary", note: summaryBriefing},
		{version: 12, since: "Keep going while a ready step remains", note: supervisionUpdate},
		{version: 13, since: "For long documents, lead with the recommendation", note: readingBriefing},
		{version: 14, since: "Use visual emphasis sparingly", note: visualBriefing},
		{version: 15, since: "Give each Mermaid figure", note: diagramBriefing},
	}},
	{id: "conversations", text: conversationBriefing, changes: []briefingChange{
		{version: 1, since: "lazybox conversation new", note: "To start another conversation when the person asks, run `lazybox conversation new --title \"…\" --brief \"…\"` (or `--brief-artifact ID`): the person approves it in one click."},
		{version: 2, since: "Your own sub-agent tool only starts copies of yourself", restates: true, note: "Start with any agent (Claude, Codex, …): `lazybox conversation new --provider P --title T --brief-artifact ID` (or `--brief \"…\"`). Your own sub-agent tool only starts copies of yourself, and switching this conversation's subscription never changes its provider."},
		{version: 3, since: "pass --repo OWNER/NAME", note: "--workspace new inherits repos unless given --repo OWNER/NAME."},
		{version: 4, since: "Give peers scope", note: "Give peers scope, files and done criteria. Use handoff notes."},
		{version: 5, since: "Full access starts a peer directly", note: "Full access starts a peer directly here. Other starts need approval."},
		{version: 6, since: "lazybox conversation peers", note: "lazybox conversation peers lists IDs. lazybox conversation ask START_ID MESSAGE returns replies here."},
		{version: 7, since: "For a review peer here", note: reviewPeerBriefing},
		{version: 8, since: "Full access sends follow-ups directly", note: directFollowUpBriefing},
	}},
	{id: "delegation", text: "## Delegating to sub-agents\n" + delegationBriefing, changes: []briefingChange{
		{version: 1, since: "Give sub-agents a short task title", note: delegationBriefing},
	}},
	{id: "close-others", text: "## Closing other conversations\n" + closeOthersBriefing, changes: []briefingChange{
		{version: 1, since: "Review closing other conversations", note: closeOthersBriefing},
	}},
}

func (s builtinBriefing) version() int { return s.changes[len(s.changes)-1].version }

// briefingSection is one section as a conversation opened now is told it.
type briefingSection struct {
	id, text, version string
	// heading introduces the whole text in an update, for a section without its own.
	heading string
	// changes: a built-in section's history; nil for the person's text and the browser.
	changes []briefingChange
}

// contentVersion versions a section that is not the Runner's text: the
// person's instructions, the conversation's browser.
func contentVersion(text string) string {
	sum := sha256.Sum256([]byte(text))
	return "h" + hex.EncodeToString(sum[:6])
}

// briefingSections is the briefing a coding agent of provider opened now in
// workspace is told, section by section; browser says whether it gets the
// browser tools. The Settings → Agents text and its provider-specific part
// come first, the built-in sections after, the browser last.
func (b *Bench) briefingSections(provider, purpose, workspace string, browser bool) []briefingSection {
	prefs := b.Preferences.Snapshot()
	var out []briefingSection
	dynamic := func(s briefingSection) {
		if s.text = strings.TrimSpace(s.text); s.text != "" {
			s.version = contentVersion(s.text)
			out = append(out, s)
		}
	}
	dynamic(briefingSection{id: "settings", text: prefs.Context, heading: "## Your instructions from the person (Settings → Agents), as they now read"})
	own, name := prefs.ClaudeContext, "Claude"
	if provider == "codex" {
		own, name = prefs.CodexContext, "Codex"
	}
	if accounts.ACPProvider(provider) {
		own = ""
	}
	dynamic(briefingSection{id: "provider", text: own, heading: "## Your instructions for " + name + " (Settings → Agents), as they now read"})
	// The person: their profile and, for a coding agent, the coding
	// preferences they confirmed. The section carries its own heading, so an
	// update restates it as is.
	var coding []string
	if !agent.IsAssistant(purpose) {
		coding = b.cloneCoding()
	}
	dynamic(briefingSection{id: "about-you", text: aboutBriefing(prefs.About, coding, time.Now())})
	if b.Config.CLIDir != "" && !agent.IsAssistant(purpose) {
		for _, s := range builtinBriefings {
			out = append(out, briefingSection{id: s.id, text: b.cliText(s.text), version: strconv.Itoa(s.version()), changes: s.changes})
		}
	} else {
		dynamic(briefingSection{id: "document-style", heading: "## How to present workflows and decisions", text: documentStyle})
	}
	if !agent.IsAssistant(purpose) {
		if prefs.Developer.Enabled(preferences.LiveUI) {
			dynamic(briefingSection{id: "live-ui", text: "## Testing Lazybox itself\nFor UI feedback, prefer the test-lazybox-ui workspace action and agent browser with simulated accounts. Only when the person asks to test their live desktop, you may request lazybox shot window|PANEL --out FILE or lazybox do with palette.open, shortcuts.open, settings.open or inbox.open. Each request needs the person to select this conversation and approve once. Respect denial or expiry."})
		}
		if prefs.Developer.Enabled(preferences.ArtifactStyle) {
			dynamic(briefingSection{id: "artifact-design", text: "## Suggested artifact design (explicit requests and repository styles take priority)\nFor HTML and rich artifacts use consistent spacing and readable contrast. Pair foreground and background colors, including headings, emphasis and code. Avoid remote resources. " + prefs.Developer.Style})
		}
		dynamic(briefingSection{id: "workspace-instructions", text: b.workspaceInstructionsBriefing(workspace)})
	}
	dynamic(briefingSection{id: "browser", text: b.browserBriefing(provider, purpose, workspace, browser)})
	if !agent.IsAssistant(purpose) {
		// Its broken repositories (workspace_health.go): an agent never
		// works blind in a checkout Git cannot open.
		dynamic(briefingSection{id: "workspace-health", text: b.workspaceHealthBriefing(workspace)})
	}
	return out
}

// goneNotes: what an update says of a section the conversation was given
// that is now empty: only the person's own text is ever removed.
var goneNotes = []struct{ id, note string }{
	{"live-ui", "Live Lazybox desktop requests are disabled. Use the isolated UI lab for testing."},
	{"artifact-design", "Disregard the earlier personal artifact design suggestions."},
	{"workspace-instructions", "The shared workspace instructions are no longer available for this workspace. Disregard the earlier shared instructions."},
	{"about-you", "The person cleared what they told you about themselves and their coding preferences (Settings → Agents, Know Me): disregard them."},
	// A conversation from before the coding preferences joined about-you.
	{"clone-me", "The Know Me profile was cleared or turned off. Disregard its earlier preferences."},
	{"settings", "The person removed their instructions in Settings → Agents: disregard them."},
	{"provider", "The person removed their provider-specific instructions in Settings → Agents: disregard them."},
	{"workspace-health", "The workspace's repositories that did not work are working again: you may use them."},
}

// sectionText is the text of section id, "" when the briefing has none.
func sectionText(sections []briefingSection, id string) string {
	for _, s := range sections {
		if s.id == id {
			return s.text
		}
	}
	return ""
}

// briefingVersions is what a conversation told sections has, by section.
func briefingVersions(sections []briefingSection) map[string]string {
	versions := make(map[string]string, len(sections))
	for _, s := range sections {
		versions[s.id] = s.version
	}
	return versions
}

// givenVersion is the version of s a conversation has: as recorded, or, for
// one from before versions were recorded, read from what it was told.
func givenVersion(saved sessionstore.Record, s briefingSection) string {
	if saved.Briefing != nil {
		return saved.Briefing[s.id]
	}
	told := saved.Context + "\n" + saved.Instructions
	if strings.Contains(told, s.text) {
		return s.version
	}
	given := ""
	for _, c := range s.changes {
		if strings.Contains(told, c.since) {
			given = strconv.Itoa(c.version)
		}
	}
	return given
}

// notesSince are the notes of the changes after version given, from the last
// one that restates the section.
func notesSince(changes []briefingChange, given string) []string {
	from, _ := strconv.Atoi(given)
	var notes []string
	for _, c := range changes {
		if c.version <= from {
			continue
		}
		if c.restates {
			notes = notes[:0]
		}
		notes = append(notes, c.note)
	}
	return notes
}

// briefingPreamble opens every update: it adds to what the agent was told.
const briefingPreamble = "[Lazybox] Since this conversation started, Lazybox added or changed the following; everything else you were told still holds."

// BriefingUpdate is what a conversation behind on its briefing is sent.
type BriefingUpdate struct {
	// Text is exactly what the agent receives; "" when it is up to date.
	Text string
	// Sections are the IDs of the sections it covers, in briefing order.
	Sections []string
	// Versions is every section's version once it has the update.
	Versions map[string]string
	// Features: a built-in section changed (Lazybox gained something), not
	// only the person's instructions or the browser.
	Features bool
}

// BriefingUpdate returns what e's conversation should hear with its next
// message, or a zero update when it has the current briefing.
func (b *Bench) BriefingUpdate(e *Execution) BriefingUpdate {
	if agent.IsAssistant(e.Purpose) || e.Saved.ID == "" {
		return BriefingUpdate{}
	}
	e.activity.Lock()
	saved := sessionstore.Record{Briefing: e.Saved.Briefing, Context: e.Saved.Context, Instructions: e.Saved.Instructions}
	e.activity.Unlock()
	sections := b.briefingSections(e.Profile.Provider, e.Purpose, e.CollectionID, e.browserTools)
	u := BriefingUpdate{Versions: briefingVersions(sections)}
	var notes, blocks []string
	for _, s := range sections {
		given := givenVersion(saved, s)
		if given == s.version {
			continue
		}
		u.Sections = append(u.Sections, s.id)
		if s.changes == nil {
			blocks = append(blocks, strings.TrimSpace(s.heading+"\n"+s.text))
			continue
		}
		u.Features = true
		for _, note := range notesSince(s.changes, given) {
			notes = append(notes, "- "+b.cliText(note))
		}
	}
	for _, gone := range goneNotes {
		// Its coding preferences are restated in about-you, not withdrawn.
		if gone.id == "clone-me" && u.Versions["about-you"] != "" {
			continue
		}
		if _, now := u.Versions[gone.id]; !now && saved.Briefing[gone.id] != "" {
			u.Sections = append(u.Sections, gone.id)
			notes = append(notes, "- "+gone.note)
		}
	}
	if len(u.Sections) == 0 {
		return BriefingUpdate{}
	}
	text := briefingPreamble
	if len(notes) > 0 {
		text += "\n" + strings.Join(notes, "\n")
	}
	if len(blocks) > 0 {
		text += "\n\n" + strings.Join(blocks, "\n\n")
	}
	u.Text = text
	return u
}

// BriefingForMessage is the update to send with a message to e now: none
// while a turn runs or messages wait for one. The note never enters a turn
// in progress; it goes with the next message that starts one.
func (b *Bench) BriefingForMessage(e *Execution) BriefingUpdate {
	if s := e.Engine.Snapshot(); s.Busy || s.Queued > 0 {
		return BriefingUpdate{}
	}
	return b.BriefingUpdate(e)
}

// BriefingDelivered records that e's conversation received u with the
// message operationID: durably, so it is never sent again, and in its
// journal, where the person sees it as one quiet event.
func (b *Bench) BriefingDelivered(ctx context.Context, e *Execution, u BriefingUpdate, operationID string) error {
	if u.Text == "" {
		return nil
	}
	if err := b.History.Amend(ctx, e.ID, func(r *sessionstore.Record) { r.Briefing = u.Versions }); err != nil {
		return err
	}
	e.activity.Lock()
	e.Saved.Briefing = u.Versions
	e.activity.Unlock()
	status := "instructions"
	if u.Features {
		status = "features"
	}
	data, _ := json.Marshal(map[string]any{"sections": u.Sections, "versions": u.Versions})
	return b.Record(e, agent.Event{Type: "briefing_updated", Text: u.Text, Status: status, OperationID: operationID, Data: data})
}
