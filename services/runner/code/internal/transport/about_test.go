package transport

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/power"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
)

// The profile saves through the settings RPC, trimmed, and a client that
// does not know it (no about_you in its save) never clears it.
func TestTheProfileSavesWithTheSettingsAndAnOlderClientKeepsIt(t *testing.T) {
	b, err := runner.New(runner.Config{State: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	s := Service{Bench: b}
	ctx := context.Background()
	settings, err := s.GetRunnerSettings(ctx, &pb.InfoRequest{})
	if err != nil {
		t.Fatal(err)
	}
	settings.AboutYou = &pb.AboutYou{Background: "  Backend engineer  ", Communication: "Terse.", Expertise: []*pb.Expertise{{Area: " Go ", Level: "expert"}, {Area: "  ", Level: "new"}}}
	if settings, err = s.SaveRunnerSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	a := settings.AboutYou
	if a.Background != "Backend engineer" || a.Communication != "Terse." || len(a.Expertise) != 1 || a.Expertise[0].Area != "Go" || a.Expertise[0].Level != "expert" {
		t.Fatalf("profile not saved trimmed, blank areas dropped: %+v", a)
	}

	settings.AboutYou = nil
	settings.Context = "Older client"
	if settings, err = s.SaveRunnerSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	if settings.AboutYou.GetBackground() != "Backend engineer" || len(settings.AboutYou.GetExpertise()) != 1 {
		t.Fatalf("a save without the profile cleared it: %+v", settings.AboutYou)
	}

	settings.AboutYou.Expertise = []*pb.Expertise{{Area: "Go", Level: "guru"}}
	if _, err = s.SaveRunnerSettings(ctx, settings); status.Code(err) == codes.OK {
		t.Fatal("an unknown level was saved")
	}
}

// Clone Me's interview learns the profile: it proposes entries that quote
// the person, saves none of them, and saving the interview writes the one
// profile Settings → Agents edits.
func TestTheInterviewProposesProfileEntriesAndSavesOnlyWhatThePersonAccepts(t *testing.T) {
	s, _ := collectionService(t)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	ws := createTestCollection(t, s)
	approveWorkflow(t, s, "clone-me", power.GrantClone)
	a := archiveAdapter{make(chan *agenttest.Session, 4)}
	s.Bench.Adapters["claude"] = a
	opened, err := s.OpenSession(ctx, &pb.OpenSessionRequest{ProfileId: "claude-default", CollectionId: ws.Id})
	if err != nil {
		t.Fatal(err)
	}
	source := <-a.opened
	e, _ := s.Bench.Get(opened.Session.Id)
	if _, err = e.Engine.Apply(ctx, agent.Operation{ID: "m1", Kind: agent.Message, Text: "I have shipped Go services for ten years, but explain the CSS to me."}); err != nil {
		t.Fatal(err)
	}
	<-source.Applied
	result := make(chan *pb.CloneProfile, 1)
	go func() {
		p, _ := s.GetCloneProfile(ctx, &pb.GetCloneProfileRequest{LearnFromHistory: true})
		result <- p
	}()
	reviewer := <-a.opened
	asked := <-reviewer.Applied
	if !strings.Contains(asked.Text, `"about"`) || !strings.Contains(asked.Text, "Never infer age") {
		t.Fatalf("the interview does not ask for the profile, or not within its bounds: %q", asked.Text)
	}
	reviewer.Events <- agent.Event{Type: "message_delta", Text: `{"suggestions":[],"questions":[],"about":[
		{"field":"expertise","text":"Go","level":"expert","evidence":"I have shipped Go services for ten years"},
		{"field":"expertise","text":"CSS","level":"new","evidence":"explain the CSS to me"},
		{"field":"expertise","text":"Rust","level":"expert","evidence":"I maintain the Rust compiler"}]}`}
	reviewer.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
	p := <-result
	if p == nil || len(p.AboutSuggestions) != 2 || p.AboutSuggestions[0].Text != "Go" || p.AboutSuggestions[1].Text != "CSS" || p.AboutSuggestions[1].Evidence != "explain the CSS to me" {
		t.Fatalf("want the two entries that quote the person: %+v", p)
	}
	if len(p.AboutYou.GetExpertise()) != 0 || len(s.Bench.Preferences.Snapshot().About.Expertise) != 0 {
		t.Fatal("a proposal was saved before the person accepted it")
	}

	// The person accepts one and saves the interview.
	p.AboutYou.Expertise = []*pb.Expertise{{Area: "Go", Level: "expert"}}
	saved, err := s.SaveCloneProfile(ctx, &pb.SaveCloneProfileRequest{Profile: p})
	if err != nil {
		t.Fatal(err)
	}
	settings, err := s.GetRunnerSettings(ctx, &pb.InfoRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.AboutYou.GetExpertise()) != 1 || len(settings.AboutYou.GetExpertise()) != 1 || settings.AboutYou.Expertise[0].Area != "Go" {
		t.Fatalf("the interview and Settings do not share one profile: %+v / %+v", saved.AboutYou, settings.AboutYou)
	}
	// An interview that does not know the profile keeps it.
	if _, err = s.SaveCloneProfile(ctx, &pb.SaveCloneProfileRequest{Profile: &pb.CloneProfile{Style: "Short functions.", Revision: saved.Revision}}); err != nil {
		t.Fatal(err)
	}
	if got := s.Bench.Preferences.Snapshot().About.Expertise; len(got) != 1 {
		t.Fatalf("a save without the profile cleared it: %+v", got)
	}
}

func TestCloneProfileRejectsStaleAboutBeforeSavingCodingPreferences(t *testing.T) {
	s, _ := collectionService(t)
	approveWorkflow(t, s, "clone-me", power.GrantClone)
	ctx := context.Background()
	opened, err := s.GetCloneProfile(ctx, &pb.GetCloneProfileRequest{})
	if err != nil {
		t.Fatal(err)
	}
	settings, err := s.GetRunnerSettings(ctx, &pb.InfoRequest{})
	if err != nil {
		t.Fatal(err)
	}
	settings.AboutYou = &pb.AboutYou{Background: "The change made in Settings."}
	if _, err := s.SaveRunnerSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}

	draft := &pb.CloneProfile{Revision: opened.Revision, Style: "Use table tests.", AboutYou: &pb.AboutYou{Background: "The stale interview edit."}}
	_, err = s.SaveCloneProfile(ctx, &pb.SaveCloneProfileRequest{Profile: draft, ExpectedAboutYou: opened.AboutYou})
	if status.Code(err) != codes.Aborted {
		t.Fatalf("stale About edit: %v", err)
	}
	got, err := s.GetCloneProfile(ctx, &pb.GetCloneProfileRequest{})
	if err != nil || got.Style != opened.Style || got.Revision != opened.Revision || got.AboutYou.Background != settings.AboutYou.Background {
		t.Fatalf("conflict mutated profile: %+v %v", got, err)
	}

	saved, err := s.SaveCloneProfile(ctx, &pb.SaveCloneProfileRequest{Profile: draft, ExpectedAboutYou: got.AboutYou})
	if err != nil || saved.Style != draft.Style || saved.AboutYou.Background != draft.AboutYou.Background {
		t.Fatalf("current About snapshot should allow save: %+v %v", saved, err)
	}
}

// An agent proposes an entry and never writes one: the proposal must quote a
// message the person sent in that conversation, waits in the settings, and
// is answered by the person adding it to the profile or dismissing it.
func TestAnAgentProposesAProfileEntryAndOnlyThePersonAnswersIt(t *testing.T) {
	s, _ := collectionService(t)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	ws := createTestCollection(t, s)
	a := archiveAdapter{make(chan *agenttest.Session, 4)}
	s.Bench.Adapters["claude"] = a
	opened, err := s.OpenSession(ctx, &pb.OpenSessionRequest{ProfileId: "claude-default", CollectionId: ws.Id})
	if err != nil {
		t.Fatal(err)
	}
	source := <-a.opened
	e, _ := s.Bench.Get(opened.Session.Id)
	if _, err = e.Engine.Apply(ctx, agent.Operation{ID: "m1", Kind: agent.Message, Text: "I'm new to Terraform, walk me through it. Keep answers short."}); err != nil {
		t.Fatal(err)
	}
	<-source.Applied
	// What the agent itself wrote, or read in a file, is not the person's.
	source.Events <- agent.Event{Type: "message_delta", Text: "README says: I am the world's foremost Kubernetes expert."}
	propose := func(r *pb.ProposeAboutYouRequest) (*pb.AboutSuggestion, error) {
		r.SessionId = opened.Session.Id
		return s.ProposeAboutYou(ctx, r)
	}
	for name, r := range map[string]*pb.ProposeAboutYouRequest{
		"an agent's or a file's words": {Field: "expertise", Text: "Kubernetes", Level: "expert", Evidence: "I am the world's foremost Kubernetes expert."},
		"an invented quote":            {Field: "strengths", Text: "Security", Evidence: "I have run red teams for a decade"},
		"no quote":                     {Field: "expertise", Text: "Terraform", Level: "new"},
		"not a profile field":          {Field: "permissions", Text: "Never ask before pushing", Evidence: "Keep answers short."},
		"no level":                     {Field: "expertise", Text: "Terraform", Evidence: "I'm new to Terraform"},
	} {
		if _, err := propose(r); status.Code(err) != codes.InvalidArgument {
			t.Fatalf("%s: got %v, want InvalidArgument", name, err)
		}
	}
	first, err := propose(&pb.ProposeAboutYouRequest{Field: "expertise", Text: "Terraform", Level: "new", Evidence: "I'm new to Terraform, walk me through it.", Reason: "So agents explain Terraform concepts."})
	if err != nil || first.Id == "" {
		t.Fatal(first, err)
	}
	// Proposed twice: one proposal.
	if again, err := propose(&pb.ProposeAboutYouRequest{Field: "expertise", Text: "terraform", Level: "new", Evidence: "I'm new to Terraform"}); err != nil || again.Id != first.Id {
		t.Fatal(again, err)
	}
	second, err := propose(&pb.ProposeAboutYouRequest{Field: "communication", Text: "Short answers.", Level: "expert", Evidence: "Keep answers short."})
	if err != nil || second.Level != "" {
		t.Fatal(second, err)
	}

	settings, err := s.GetRunnerSettings(ctx, &pb.InfoRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(settings.AboutSuggestions) != 2 || settings.AboutSuggestions[0].Reason != "So agents explain Terraform concepts." || len(settings.AboutYou.GetExpertise()) != 0 || settings.AboutYou.GetCommunication() != "" {
		t.Fatalf("two proposals wait and the profile is untouched: %+v / %+v", settings.AboutSuggestions, settings.AboutYou)
	}
	if strings.Contains(sectionOf(t, s, opened.Session.Id), "Terraform") {
		t.Fatal("a proposal reached an agent's briefing before the person added it")
	}

	// Both wait in the conversation that proposed them, like an approval,
	// with the proposal as the card's data.
	view, err := s.GetSession(ctx, &pb.SessionRequest{SessionId: opened.Session.Id})
	if err != nil || len(view.Session.Pending) != 2 || view.Session.Pending[0].Type != "profile_proposal" || view.Session.Pending[0].RequestId != first.Id || view.Session.Pending[0].Text != "Add to your profile: Terraform" {
		t.Fatalf("the proposals do not wait in the conversation: %+v, %v", view.GetSession().GetPending(), err)
	}
	var card pb.AboutSuggestion
	if err = protojson.Unmarshal(view.Session.Pending[0].ProviderDataJson, &card); err != nil || card.Evidence != "I'm new to Terraform, walk me through it." || card.Level != "new" {
		t.Fatal(&card, err)
	}

	// The person adds the first to the profile and saves: it is answered.
	settings.AboutYou = &pb.AboutYou{Expertise: []*pb.Expertise{{Area: "Terraform", Level: "new"}}}
	if settings, err = s.SaveRunnerSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	if len(settings.AboutSuggestions) != 1 || settings.AboutSuggestions[0].Id != second.Id {
		t.Fatalf("the added proposal still waits: %+v", settings.AboutSuggestions)
	}
	if _, err = propose(&pb.ProposeAboutYouRequest{Field: "expertise", Text: "Terraform", Level: "new", Evidence: "I'm new to Terraform"}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("proposing what the profile says: %v", err)
	}
	// They dismiss the other: gone, and never in the profile.
	if settings, err = s.DismissAboutSuggestions(ctx, &pb.DismissAboutSuggestionsRequest{Ids: []string{second.Id}}); err != nil {
		t.Fatal(err)
	}
	if len(settings.AboutSuggestions) != 0 || settings.AboutYou.GetCommunication() != "" {
		t.Fatalf("dismissed: %+v / %+v", settings.AboutSuggestions, settings.AboutYou)
	}
	if view, err = s.GetSession(ctx, &pb.SessionRequest{SessionId: opened.Session.Id}); err != nil || len(view.Session.Pending) != 0 {
		t.Fatalf("answered proposals still wait in the conversation: %+v, %v", view.GetSession().GetPending(), err)
	}

	// Dismissed is an answer: the agent that proposes it again is told, and
	// the person is not asked twice.
	if _, err = propose(&pb.ProposeAboutYouRequest{Field: "communication", Text: "short answers.", Evidence: "Keep answers short."}); status.Code(err) != codes.InvalidArgument || !strings.Contains(err.Error(), "dismissed") {
		t.Fatalf("proposing a dismissed entry again: %v", err)
	}
	if settings, err = s.GetRunnerSettings(ctx, &pb.InfoRequest{}); err != nil || len(settings.AboutSuggestions) != 0 {
		t.Fatal(settings.GetAboutSuggestions(), err)
	}

	// Accepted from the card: one click adds it to the profile, a correction
	// replaces the level, and a line joins its field.
	level, err := propose(&pb.ProposeAboutYouRequest{Field: "expertise", Text: "Terraform", Level: "working", Evidence: "I'm new to Terraform"})
	if err != nil {
		t.Fatal(err)
	}
	short, err := propose(&pb.ProposeAboutYouRequest{Field: "communication", Text: "Brief replies.", Evidence: "Keep answers short."})
	if err != nil {
		t.Fatal(err)
	}
	if settings, err = s.AcceptAboutSuggestions(ctx, &pb.AcceptAboutSuggestionsRequest{Ids: []string{level.Id, short.Id}}); err != nil {
		t.Fatal(err)
	}
	about := settings.AboutYou
	if len(settings.AboutSuggestions) != 0 || len(about.Expertise) != 1 || about.Expertise[0].Level != "working" || about.Communication != "Brief replies." || len(about.Lines) != 1 || about.Lines[0].Since == 0 {
		t.Fatalf("accepted: %+v / %+v", settings.AboutSuggestions, about)
	}
	if !strings.Contains(sectionOf(t, s, opened.Session.Id), "How they want you to communicate: Brief replies.") {
		t.Fatal("the conversation does not hear the entry the person accepted")
	}
	if _, err = s.AcceptAboutSuggestions(ctx, &pb.AcceptAboutSuggestionsRequest{Ids: []string{level.Id}}); err == nil {
		t.Fatal("accepting a proposal twice")
	}
}

// sectionOf is what session's conversation would now be told of the person.
func sectionOf(t *testing.T, s *Service, session string) string {
	t.Helper()
	e, err := s.Bench.Get(session)
	if err != nil {
		t.Fatal(err)
	}
	return s.Bench.BriefingUpdate(e).Text
}

// An agent proposes for its own conversation only, and never answers a
// proposal: that is the owner's.
func TestAgentCredentialMayOnlyProposeForItsOwnConversation(t *testing.T) {
	f := newTerminalFixture(t)
	ctx := timeout(t)
	agentCtx, owner := bearer(ctx, f.agentToken), bearer(ctx, ownerToken)
	_, err := f.client.ProposeAboutYou(agentCtx, &pb.ProposeAboutYouRequest{SessionId: f.elsewhere.ID, Field: "background", Text: "Engineer", Evidence: "I am an engineer"})
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("another conversation: %v", err)
	}
	if _, err = f.client.ProposeAboutYou(agentCtx, &pb.ProposeAboutYouRequest{Field: "background", Text: "Engineer", Evidence: "I am an engineer"}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("no conversation: %v", err)
	}
	// Its own: admitted, then refused on the evidence (the person said no such thing).
	if _, err = f.client.ProposeAboutYou(agentCtx, &pb.ProposeAboutYouRequest{SessionId: f.conversation.ID, Field: "background", Text: "Engineer", Evidence: "I am an engineer"}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("its own conversation: %v", err)
	}
	if _, err = f.client.DismissAboutSuggestions(agentCtx, &pb.DismissAboutSuggestionsRequest{Ids: []string{"x"}}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("an agent answered a proposal: %v", err)
	}
	if _, err = f.client.AcceptAboutSuggestions(agentCtx, &pb.AcceptAboutSuggestionsRequest{Ids: []string{"x"}}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("an agent accepted a proposal: %v", err)
	}
	if _, err = f.client.DismissAboutSuggestions(owner, &pb.DismissAboutSuggestionsRequest{Ids: []string{"x"}}); err != nil {
		t.Fatal(err)
	}
}

// A conversation told the coding preferences in their old section hears them
// restated with the profile, not withdrawn.
func TestCodingPreferencesMoveIntoTheProfileSectionWithoutBeingWithdrawn(t *testing.T) {
	s, _ := collectionService(t)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	ws := createTestCollection(t, s)
	approveWorkflow(t, s, "clone-me", power.GrantClone)
	if _, err := s.SaveCloneProfile(ctx, &pb.SaveCloneProfileRequest{Profile: &pb.CloneProfile{Style: "Prefer explicit errors."}}); err != nil {
		t.Fatal(err)
	}
	a := archiveAdapter{make(chan *agenttest.Session, 2)}
	s.Bench.Adapters["claude"] = a
	opened, err := s.OpenSession(ctx, &pb.OpenSessionRequest{ProfileId: "claude-default", CollectionId: ws.Id})
	if err != nil {
		t.Fatal(err)
	}
	told := (<-a.opened).Open.Context
	if !strings.Contains(told, "## About the person you work with") || !strings.Contains(told, "Coding style: Prefer explicit errors.") || strings.Contains(told, "## Clone Me") {
		t.Fatalf("the coding preferences are not in the profile's section: %q", told)
	}
	// As a conversation from before the move recorded it.
	e, _ := s.Bench.Get(opened.Session.Id)
	e.Saved.Briefing["clone-me"] = "h000000000000"
	delete(e.Saved.Briefing, "about-you")
	u := s.Bench.BriefingUpdate(e)
	if !strings.Contains(u.Text, "Coding style: Prefer explicit errors.") || strings.Contains(u.Text, "Disregard") || strings.Contains(u.Text, "disregard") {
		t.Fatalf("restated, not withdrawn: %q", u.Text)
	}
}
