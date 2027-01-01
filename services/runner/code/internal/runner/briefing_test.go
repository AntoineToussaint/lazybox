package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/sessionstore"
)

// Each built-in section's text is pinned to its version. Changing the text
// fails here until the change is a version of its own: add a briefingChange
// (the next version, a phrase it brings, its one-line note) to
// builtinBriefings, then update the pin. That note is how every running
// conversation hears of the change.
func TestEachBuiltinSectionTextIsPinnedToItsVersion(t *testing.T) {
	pins := map[string]struct {
		version int
		sum     string
	}{
		"workspace":     {22, "a1985f0f0e849422"},
		"run":           {13, "5d78b5aa6b75dc9c"},
		"documents":     {15, "183ca308039fca6f"},
		"conversations": {8, "2ac11ebd4c28731a"},
		"delegation":    {1, "f957d0da2e410d5e"},
		"close-others":  {1, "129c932c51f46f1c"},
	}
	if len(pins) != len(builtinBriefings) {
		t.Fatalf("%d sections, %d pins", len(builtinBriefings), len(pins))
	}
	for _, s := range builtinBriefings {
		sum := sha256.Sum256([]byte(s.text))
		got, pin := hex.EncodeToString(sum[:8]), pins[s.id]
		if got != pin.sum || s.version() != pin.version {
			t.Errorf("%s: text %s at version %d, pinned %s at %d: a changed section needs a new version with its note", s.id, got, s.version(), pin.sum, pin.version)
		}
		for i, c := range s.changes {
			if c.version != i+1 || c.note == "" || !strings.Contains(s.text, c.since) {
				t.Errorf("%s v%d: versions count from 1, each with a note and a phrase still in the text (%q)", s.id, c.version, c.since)
			}
			if len(c.note) > 400 {
				t.Errorf("%s v%d: a note is one short line (%d bytes)", s.id, c.version, len(c.note))
			}
		}
	}
}

func TestDocumentStyleIsAvailableToAssistantsAndCodingAgents(t *testing.T) {
	b, err := New(Config{State: t.TempDir(), CLIDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	for _, purpose := range []string{"coding", "planning"} {
		sections := b.briefingSections("codex", purpose, "", false)
		if text := sectionText(sections, "documents") + sectionText(sections, "document-style"); !strings.Contains(text, "Prefer Mermaid") {
			t.Fatalf("%s agent did not get writing guidance", purpose)
		}
	}
}

// briefed is a Runner with its CLI, so coding agents get the built-in sections.
func briefed(t *testing.T) (*Bench, *agenttest.Adapter, *Execution) {
	t.Helper()
	b, err := New(Config{State: t.TempDir(), CLIDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	fake := &agenttest.Adapter{}
	b.Adapters["codex"] = fake
	e, err := b.OpenEmptyWorkspace("codex-default", accounts.Options{}, "direct")
	if err != nil {
		t.Fatal(err)
	}
	return b, fake, e
}

// asIfStartedBefore makes e a conversation from before versions were
// recorded, told context.
func asIfStartedBefore(t *testing.T, b *Bench, e *Execution, context string, briefing map[string]string) {
	t.Helper()
	amend := func(r *sessionstore.Record) { r.Context, r.Briefing, r.Instructions = context, briefing, "" }
	if err := b.History.Amend(t.Context(), e.ID, amend); err != nil {
		t.Fatal(err)
	}
	amend(&e.Saved)
}

// send is a message as the transport sends it: with what is due, then recorded.
func send(t *testing.T, b *Bench, e *Execution, fake *agenttest.Adapter, id string) agent.Operation {
	t.Helper()
	u := b.BriefingForMessage(e)
	if _, err := e.Engine.Apply(context.Background(), agent.Operation{ID: id, Kind: agent.Message, Text: "go on", Context: u.Text}); err != nil {
		t.Fatal(err)
	}
	if err := b.BriefingDelivered(context.Background(), e, u, id); err != nil {
		t.Fatal(err)
	}
	return applied(t, fake.Session)
}

func finishTurn(t *testing.T, e *Execution, fake *agenttest.Adapter) {
	t.Helper()
	fake.Session.Events <- agent.Event{Type: "turn_started", TurnID: "t"}
	fake.Session.Events <- agent.Event{Type: "turn_ended", TurnID: "t", Status: "completed"}
	waitHistory(t, func() bool { return !e.Engine.Snapshot().Busy })
}

func TestANewConversationIsUpToDateAndRecordsItsVersions(t *testing.T) {
	b, _, e := briefed(t)
	if u := b.BriefingUpdate(e); u.Text != "" {
		t.Fatalf("a new conversation already has its briefing: %q", u.Text)
	}
	saved, err := b.History.Get(t.Context(), e.ID)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Briefing["conversations"] != "8" || saved.Briefing["workspace"] != "22" {
		t.Fatalf("versions not recorded at the start: %v", saved.Briefing)
	}
	if !strings.Contains(saved.Context, "--provider codex") || !strings.Contains(saved.Context, "never changes its provider") || !strings.Contains(saved.Context, "only starts copies of yourself") {
		t.Fatalf("the briefing must name providers:\n%s", saved.Context)
	}
	// A conversation from before versions were recorded that was told all of it is up to date too.
	asIfStartedBefore(t, b, e, saved.Context, nil)
	if u := b.BriefingUpdate(e); u.Text != "" {
		t.Fatalf("a conversation told the current briefing hears nothing: %q", u.Text)
	}
}

// The case that started this: a conversation from before `lazybox conversation
// new` hears of it, with providers, once, with its next message, and nothing
// it already knew.
func TestAnOldConversationHearsWhatLazyboxAddedOnceWithItsNextMessage(t *testing.T) {
	b, fake, e := briefed(t)
	conversations := b.cliText(conversationBriefing)
	old := strings.Replace(e.Saved.Context, conversations, "", 1)
	if old == e.Saved.Context {
		t.Fatal("fixture: the conversation section is not in the context")
	}
	asIfStartedBefore(t, b, e, old, nil)

	u := b.BriefingUpdate(e)
	if !slices.Equal(u.Sections, []string{"conversations"}) || !u.Features {
		t.Fatalf("only the changed section: %+v", u)
	}
	for _, want := range []string{briefingPreamble, "with any agent (Claude, Codex, …)", "lazybox conversation new --provider P --title T --brief-artifact ID", "Full access starts a peer directly", "Your own sub-agent tool only starts copies of yourself", "switching this conversation's subscription never changes its provider", "Give peers scope", "lazybox conversation peers", "lazybox conversation ask START_ID MESSAGE", reviewPeerBriefing, directFollowUpBriefing} {
		if !strings.Contains(u.Text, want) {
			t.Fatalf("the update lacks %q:\n%s", want, u.Text)
		}
	}
	if strings.Count(u.Text, "\n- ") != 7 || strings.Contains(u.Text, "##") || strings.Contains(u.Text, "lazybox run") || len(u.Text) > 1050 {
		t.Fatalf("the delta stays within the seven-line briefing budget:\n%s", u.Text)
	}

	got := send(t, b, e, fake, "m1")
	if got.Context != u.Text || got.Text != "go on" {
		t.Fatalf("the agent gets the update beside the message: %+v", got)
	}
	journaled(t, e, `"briefing_updated"`, `"operationId":"m1"`, `"status":"features"`, `"conversations":"8"`, `with any agent`)
	saved, err := b.History.Get(t.Context(), e.ID)
	if err != nil || saved.Briefing["conversations"] != "8" || saved.Briefing["workspace"] != "22" {
		t.Fatalf("the versions it now has are durable: %v %v", err, saved.Briefing)
	}

	finishTurn(t, e, fake)
	if again := send(t, b, e, fake, "m2"); again.Context != "" {
		t.Fatalf("an update is sent once: %q", again.Context)
	}
}

func TestAConversationBehindHearsOnlyTheChangesItMissed(t *testing.T) {
	b, _, e := briefed(t)
	current := briefingVersions(b.briefingSections("codex", "", "", false))
	// Told the first conversation line, and the workspace up to version 2.
	behind := map[string]string{}
	for id, v := range current {
		behind[id] = v
	}
	behind["conversations"], behind["workspace"] = "1", "2"
	asIfStartedBefore(t, b, e, e.Saved.Context, behind)
	u := b.BriefingUpdate(e)
	if !slices.Equal(u.Sections, []string{"workspace", "conversations"}) {
		t.Fatalf("sections %v", u.Sections)
	}
	lines := strings.Split(strings.TrimPrefix(u.Text, briefingPreamble+"\n"), "\n")
	// Conversation updates follow the workspace notes, whose count grows with each version.
	if len(lines) != 27 || !strings.Contains(lines[18], repositoryAccessBriefing) || !strings.Contains(lines[19], "items ready") || lines[26] != "- "+directFollowUpBriefing || lines[25] != "- "+reviewPeerBriefing || !strings.Contains(lines[17], "agentRead") || !strings.Contains(lines[24], "conversation ask") || !strings.Contains(lines[16], "**Blocker**") || !strings.Contains(lines[15], "**Lesson learned**") || !strings.Contains(lines[23], "Full access starts a peer directly") || !strings.Contains(lines[13], "**API added**") || !strings.Contains(lines[12], "file delivery") || !strings.Contains(lines[11], "a local folder the person names") || !strings.Contains(lines[10], "lazybox pr-evidence") || !strings.Contains(lines[9], "lazybox profile propose") || !strings.Contains(lines[8], "Full Access") || !strings.Contains(lines[7], "agentInput") || !strings.Contains(lines[6], "blocking question tool") || !strings.Contains(lines[3], "interactive action") || !strings.Contains(lines[4], "repeat the destination") {
		t.Fatalf("workspace versions 3 to 22 and the conversation line, one line each:\n%s", u.Text)
	}
	if want := "`\"" + filepath.Join(b.Config.CLIDir, "lazybox") + "\"`"; !strings.Contains(lines[0], want) {
		t.Fatalf("a note names this Runner's CLI: %q", lines[0])
	}
	if strings.Contains(u.Text, "request-repo") {
		t.Fatalf("version 2 was given already:\n%s", u.Text)
	}

	// Placed from what it was told: the first conversation line, nothing more.
	v1 := "## Starting another conversation\nTo start another conversation (e.g. the person asks you to), run `lazybox conversation new --title \"…\" --brief \"…\"`; the person approves it in one click."
	asIfStartedBefore(t, b, e, strings.Replace(e.Saved.Context, b.cliText(conversationBriefing), v1, 1), nil)
	if u := b.BriefingUpdate(e); !slices.Equal(u.Sections, []string{"conversations"}) || strings.Count(u.Text, "\n- ") != 7 {
		t.Fatalf("a conversation at version 1 hears versions 2 through 8: %+v", u)
	}
}

func TestReviewPeerBriefingReachesExistingConversations(t *testing.T) {
	b, _, e := briefed(t)
	versions := briefingVersions(b.briefingSections("codex", "", "", false))
	versions["conversations"] = "6"
	asIfStartedBefore(t, b, e, e.Saved.Context, versions)
	if got := b.BriefingUpdate(e).Text; got != briefingPreamble+"\n- "+reviewPeerBriefing+"\n- "+directFollowUpBriefing {
		t.Fatalf("expected the review and follow-up guidance, got %q", got)
	}
}

func TestDecisionWaitUpdateReachesExistingConversations(t *testing.T) {
	b, _, e := briefed(t)
	versions := briefingVersions(b.briefingSections("codex", "", "", false))
	versions["workspace"] = "8"
	asIfStartedBefore(t, b, e, e.Saved.Context, versions)
	update := b.BriefingUpdate(e)
	if !slices.Equal(update.Sections, []string{"workspace"}) || strings.Count(update.Text, "\n- ") != 14 || !strings.Contains(update.Text, repositoryAccessBriefing) || !strings.Contains(update.Text, readinessBriefing) || !strings.Contains(update.Text, blockerHighlightBriefing) || !strings.Contains(update.Text, "lazybox profile propose") || !strings.Contains(update.Text, "Full Access") || !strings.Contains(update.Text, "interactive_write") ||
		!strings.Contains(update.Text, "ask once using a blocking question tool") || !strings.Contains(update.Text, "Silence is not authorization") {
		t.Fatalf("expected decision-wait and terminal input guidance, got %q", update.Text)
	}
}

func TestTheUpdateNeverEntersATurnInProgress(t *testing.T) {
	b, fake, e := briefed(t)
	asIfStartedBefore(t, b, e, strings.Replace(e.Saved.Context, b.cliText(conversationBriefing), "", 1), nil)
	fake.Session.Events <- agent.Event{Type: "turn_started", TurnID: "t"}
	waitHistory(t, func() bool { return e.Engine.Snapshot().Busy })
	if u := b.BriefingForMessage(e); u.Text != "" {
		t.Fatalf("a message sent during a turn waits for it, without the update: %q", u.Text)
	}
	if b.BriefingUpdate(e).Text == "" {
		t.Fatal("the update is still due (the conversation shows it pending)")
	}
	// Queued behind the turn: still nothing.
	if _, err := e.Engine.Apply(context.Background(), agent.Operation{ID: "queued", Kind: agent.Message, Text: "after this"}); err != nil {
		t.Fatal(err)
	}
	if u := b.BriefingForMessage(e); u.Text != "" {
		t.Fatalf("not while a message waits: %q", u.Text)
	}
	fake.Session.Events <- agent.Event{Type: "turn_ended", TurnID: "t", Status: "completed"}
	if got := applied(t, fake.Session); got.ID != "queued" || got.Context != "" {
		t.Fatalf("the queued message goes as it was sent: %+v", got)
	}
	finishTurn(t, e, fake)
	if got := send(t, b, e, fake, "next"); !strings.Contains(got.Context, "only starts copies of yourself") {
		t.Fatalf("the next message that starts a turn carries it: %q", got.Context)
	}
}

func TestChangedSettingsReachRunningSessionsOnceWithTheNextMessage(t *testing.T) {
	b, err := New(Config{State: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	fake := &agenttest.Adapter{}
	b.Adapters["codex"] = fake
	e, err := b.OpenEmptyWorkspace("codex-default", accounts.Options{}, "direct")
	if err != nil {
		t.Fatal(err)
	}
	if u := b.BriefingUpdate(e); u.Text != "" {
		t.Fatalf("a new session already has the current instructions: %q", u.Text)
	}
	d := b.Preferences.Snapshot()
	d.Context = "Always run the linter."
	if err = b.Preferences.Save(d); err != nil {
		t.Fatal(err)
	}
	u := b.BriefingUpdate(e)
	if !strings.HasPrefix(u.Text, briefingPreamble) || !strings.Contains(u.Text, "Settings → Agents), as they now read\nAlways run the linter.") || u.Features || !slices.Equal(u.Sections, []string{"settings"}) {
		t.Fatalf("stale session not given the new instructions: %+v", u)
	}
	got := send(t, b, e, fake, "message-1")
	if got.Context != u.Text {
		t.Fatalf("provider did not get the update beside the text: %+v", got)
	}
	if b.BriefingUpdate(e).Text != "" {
		t.Fatal("an update is delivered once")
	}
	journaled(t, e, `"briefing_updated"`, `"status":"instructions"`)
	// Retrying the same message must not be refused because the update now differs.
	if _, err = e.Engine.Apply(context.Background(), agent.Operation{ID: "message-1", Kind: agent.Message, Text: "go on"}); err != nil {
		t.Fatalf("retry refused: %v", err)
	}
	// Removed: the agent is told to disregard them, once.
	d = b.Preferences.Snapshot()
	d.Context = ""
	if err = b.Preferences.Save(d); err != nil {
		t.Fatal(err)
	}
	finishTurn(t, e, fake)
	if got := send(t, b, e, fake, "message-2"); !strings.Contains(got.Context, "removed their instructions") {
		t.Fatalf("removal not said: %q", got.Context)
	}
	if b.BriefingUpdate(e).Text != "" {
		t.Fatal("a removal is said once")
	}
}

func TestAssistantsAreNotSentBriefingUpdates(t *testing.T) {
	b, err := New(Config{State: t.TempDir(), CLIDir: "/opt/lazybox/bin"})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	e := &Execution{Purpose: "help"}
	e.Saved.ID = "assistant"
	if b.BriefingUpdate(e).Text != "" {
		t.Fatal("assistants are answer-only and get no command briefing")
	}
}

func TestFileDeliveryReachesNewAndExistingConversations(t *testing.T) {
	b, _, e := briefed(t)
	versions := briefingVersions(b.briefingSections("codex", "", "", false))
	versions["workspace"] = "14"
	fresh := e.Saved.Context
	asIfStartedBefore(t, b, e, "or a local folder the person names", versions)
	update := b.BriefingUpdate(e)
	if !slices.Equal(update.Sections, []string{"workspace"}) || strings.Count(update.Text, "\n- ") != 8 || !strings.Contains(update.Text, repositoryAccessBriefing) || !strings.Contains(update.Text, readinessBriefing) || !strings.Contains(update.Text, blockerHighlightBriefing) {
		t.Fatalf("expected file delivery and highlight guidance: %q", update.Text)
	}
	for _, text := range []string{fresh, update.Text} {
		for _, want := range []string{"file delivery", "Desktop", "shell", "approval", "verify", "never add", "home checkouts"} {
			if !strings.Contains(text, want) {
				t.Errorf("missing %q in file delivery guidance", want)
			}
		}
	}
}

func TestHighlightBriefingReachesNewAndExistingConversations(t *testing.T) {
	b, _, e := briefed(t)
	versions := briefingVersions(b.briefingSections("codex", "", "", false))
	versions["workspace"] = "15"
	fresh := e.Saved.Context
	asIfStartedBefore(t, b, e, fresh, versions)
	update := b.BriefingUpdate(e)
	if !strings.Contains(fresh, highlightBriefing) || update.Text != briefingPreamble+"\n- "+highlightBriefing+"\n- "+followThroughBriefing+"\n- "+lessonHighlightBriefing+"\n- "+blockerHighlightBriefing+"\n- "+interactiveBriefing+"\n- "+repositoryAccessBriefing+"\n- "+readinessBriefing {
		t.Fatalf("expected only the highlight guidance, got %q", update.Text)
	}
}

func TestDefinitionOfDoneReachesNewAndExistingConversations(t *testing.T) {
	b, _, e := briefed(t)
	versions := briefingVersions(b.briefingSections("codex", "", "", false))
	versions["documents"] = "8"
	fresh := e.Saved.Context
	asIfStartedBefore(t, b, e, fresh, versions)
	for _, guidance := range []string{doneBriefing, reportBriefing, summaryBriefing, supervisionBriefing, readingBriefing, visualBriefing, diagramBriefing} {
		if !strings.Contains(fresh, guidance) {
			t.Errorf("new conversation missing guidance: %q", guidance)
		}
	}
	want := strings.Join([]string{briefingPreamble, doneBriefing, reportBriefing, summaryBriefing, supervisionUpdate, readingBriefing, visualBriefing, diagramBriefing}, "\n- ")
	if got := b.BriefingUpdate(e).Text; got != want {
		t.Fatalf("existing conversation guidance: got %q, want %q", got, want)
	}
}

func TestFollowThroughReachesNewAndExistingConversations(t *testing.T) {
	b, _, e := briefed(t)
	versions := briefingVersions(b.briefingSections("codex", "", "", false))
	versions["workspace"] = "16"
	fresh := e.Saved.Context
	asIfStartedBefore(t, b, e, fresh, versions)
	if update := b.BriefingUpdate(e); !strings.Contains(fresh, followThroughBriefing) || update.Text != briefingPreamble+"\n- "+followThroughBriefing+"\n- "+lessonHighlightBriefing+"\n- "+blockerHighlightBriefing+"\n- "+interactiveBriefing+"\n- "+repositoryAccessBriefing+"\n- "+readinessBriefing {
		t.Fatalf("missing independent follow-through: %q", update.Text)
	}
}

func TestLessonHighlightBriefingReachesNewAndExistingConversations(t *testing.T) {
	b, _, e := briefed(t)
	versions := briefingVersions(b.briefingSections("codex", "", "", false))
	versions["workspace"] = "17"
	fresh := e.Saved.Context
	if !strings.Contains(fresh, lessonHighlightBriefing) {
		t.Fatal("missing lesson guidance in new conversations")
	}
	asIfStartedBefore(t, b, e, strings.Replace(fresh, lessonHighlightBriefing, "", 1), versions)
	if got := b.BriefingUpdate(e).Text; got != briefingPreamble+"\n- "+lessonHighlightBriefing+"\n- "+blockerHighlightBriefing+"\n- "+interactiveBriefing+"\n- "+repositoryAccessBriefing+"\n- "+readinessBriefing {
		t.Fatalf("expected the lesson and blocker guidance, got %q", got)
	}
}

func TestBlockerBriefingReachesNewAndExistingConversations(t *testing.T) {
	b, _, e := briefed(t)
	versions := briefingVersions(b.briefingSections("codex", "", "", false))
	versions["workspace"] = "18"
	fresh := e.Saved.Context
	if !strings.Contains(fresh, blockerHighlightBriefing) {
		t.Fatal("missing blocker guidance in new conversations")
	}
	asIfStartedBefore(t, b, e, strings.Replace(fresh, blockerHighlightBriefing, "", 1), versions)
	if got := b.BriefingUpdate(e).Text; got != briefingPreamble+"\n- "+blockerHighlightBriefing+"\n- "+interactiveBriefing+"\n- "+repositoryAccessBriefing+"\n- "+readinessBriefing {
		t.Fatalf("expected only blocker guidance, got %q", got)
	}
}

func TestDelegationHasItsOwnBriefingAndUpdate(t *testing.T) {
	b, _, e := briefed(t)
	if strings.Contains(conversationBriefing, delegationBriefing) || !strings.Contains(e.Saved.Context, "## Delegating to sub-agents\n"+delegationBriefing) {
		t.Fatal("delegation needs its own heading outside the peer instructions")
	}
	versions := briefingVersions(b.briefingSections("codex", "", "", false))
	delete(versions, "delegation")
	asIfStartedBefore(t, b, e, e.Saved.Context, versions)
	update := b.BriefingUpdate(e)
	if !slices.Equal(update.Sections, []string{"delegation"}) || update.Text != briefingPreamble+"\n- "+delegationBriefing {
		t.Fatalf("expected only delegation guidance: %+v", update)
	}
}

func TestCloseOthersBriefingReachesNewAndExistingConversations(t *testing.T) {
	b, _, e := briefed(t)
	if !strings.Contains(e.Saved.Context, closeOthersBriefing) {
		t.Fatal("missing close-others handoff")
	}
	versions := briefingVersions(b.briefingSections("codex", "", "", false))
	delete(versions, "close-others")
	asIfStartedBefore(t, b, e, e.Saved.Context, versions)
	if update := b.BriefingUpdate(e); update.Text != briefingPreamble+"\n- "+closeOthersBriefing {
		t.Fatalf("expected only the close-others handoff: %+v", update)
	}
}

func TestDeveloperDesignBriefing(t *testing.T) {
	b, _, e := briefed(t)
	d := b.Preferences.Snapshot()
	d.Developer.Mode = "on"
	d.Developer.Choices = map[string]bool{"artifact-style": true}
	d.Developer.Style = "Use editorial typography"
	if err := b.Preferences.Save(d); err != nil {
		t.Fatal(err)
	}
	initial := sharedBriefing(b.briefingSections("codex", e.Purpose, e.CollectionID, false), accounts.Options{}, true)
	if !strings.Contains(initial, "repository styles take priority") || !strings.Contains(initial, d.Developer.Style) {
		t.Fatal("missing initial design guidance")
	}
	update := b.BriefingUpdate(e)
	if !strings.Contains(update.Text, d.Developer.Style) || !strings.Contains(update.Text, "repository styles take priority") {
		t.Fatal(update.Text)
	}
	asIfStartedBefore(t, b, e, d.Context, update.Versions)
	d = b.Preferences.Snapshot()
	d.Developer.Mode = "off"
	if err := b.Preferences.Save(d); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.BriefingUpdate(e).Text, "Disregard the earlier personal artifact design") {
		t.Fatal("missing withdrawal")
	}
}

func TestLiveUIBriefing(t *testing.T) {
	b, _, e := briefed(t)
	d := b.Preferences.Snapshot()
	d.Developer.Mode = "on"
	d.Developer.Choices = map[string]bool{"live-ui": true}
	if err := b.Preferences.Save(d); err != nil {
		t.Fatal(err)
	}
	update := b.BriefingUpdate(e)
	if !strings.Contains(update.Text, "test-lazybox-ui") || !strings.Contains(update.Text, "approve once") {
		t.Fatal(update.Text)
	}
	asIfStartedBefore(t, b, e, d.Context, update.Versions)
	d = b.Preferences.Snapshot()
	d.Developer.Mode = "off"
	if err := b.Preferences.Save(d); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.BriefingUpdate(e).Text, "Live Lazybox desktop requests are disabled") {
		t.Fatal("missing withdrawal")
	}
}
