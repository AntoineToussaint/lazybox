package transport

import (
	"strings"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/artifacts"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

// The seam between Lessons and Know Me (lessons_know_me.go): a personal
// lesson becomes an item of Know Me's profile, in the section its own
// section maps to, learned from the conversation its evidence quotes; the
// same words are not added twice, and the briefing's text says it.
func TestPersonalLessonIsAKnowMeItemLearnedFromItsConversation(t *testing.T) {
	k := newKnowMe(t, "Prefer explicit errors.")
	if _, err := k.s.RenameConversation(k.ctx, &pb.RenameConversationRequest{SessionId: k.e.ID, Title: "Fix the parser"}); err != nil {
		t.Fatal(err)
	}
	evidence := []artifacts.LessonEvidence{{Quote: "Always run the race tests before you say done.", Conversation: k.e.ID, Turn: 4}}
	for _, l := range []runner.PersonalLesson{
		{Section: "verification", Text: "Always run the race tests before you say done.", Evidence: evidence, Source: k.ws.Id + "/remember/rc-1"},
		{Section: "ask", Text: "Ask me before adding a dependency.", Evidence: evidence, Source: k.ws.Id + "/archive-x/deps"},
		// The same words again, spaced and cased otherwise: not a second item.
		{Section: "verification", Text: "always run the race tests  before you say done.", Evidence: evidence, Source: k.ws.Id + "/remember/rc-2"},
	} {
		if err := k.s.Bench.AddPersonalLesson(k.ctx, l); err != nil {
			t.Fatal(err)
		}
	}
	if err := k.s.Bench.AddPersonalLesson(k.ctx, runner.PersonalLesson{Section: "testing", Text: "x"}); err == nil {
		t.Fatal("a lesson outside style, verification and ask was filed")
	}
	p, err := k.s.GetCloneProfile(k.ctx, &pb.GetCloneProfileRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Preferences) != 3 {
		t.Fatalf("Know Me's items: %v", p.Preferences)
	}
	written, race, ask := p.Preferences[0], p.Preferences[1], p.Preferences[2]
	if written.Source != "written" || written.Text != "Prefer explicit errors." {
		t.Fatalf("the person's own item changed: %v", written)
	}
	if race.Section != "testing" || race.Text != "Always run the race tests before you say done." || race.Source != "learned" || race.ConversationId != k.e.ID || race.SessionId != k.e.ID || race.CollectionId != k.ws.Id || race.ConversationTitle != "Fix the parser" || race.AddedAtUnixMillis == 0 || race.Id == "" {
		t.Fatalf("the verification lesson's item: %v", race)
	}
	if ask.Section != "ask_when" || ask.Source != "learned" || ask.CollectionId != k.ws.Id {
		t.Fatalf("the ask lesson's item: %v", ask)
	}
	if p.Testing != "Always run the race tests before you say done." || p.AskWhen != "Ask me before adding a dependency." {
		t.Fatalf("the sections' text: %q %q", p.Testing, p.AskWhen)
	}

	if _, err := k.s.SetExtensionEnabled(k.ctx, &pb.SetExtensionEnabledRequest{Id: "clone-me", Enabled: false}); err != nil {
		t.Fatal(err)
	}
	if err := k.s.Bench.AddPersonalLesson(k.ctx, runner.PersonalLesson{Section: "style", Text: "Prefer tabs."}); err == nil || !strings.Contains(err.Error(), "turn on Know Me first") {
		t.Fatalf("filed while Know Me is off: %v", err)
	}
}
