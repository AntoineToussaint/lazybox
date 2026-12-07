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
	"google.golang.org/protobuf/proto"
)

// knowMe is a conversation in a workspace with Know Me approved, and the
// fake adapter that opens it and every assistant Know Me consults.
type knowMe struct {
	t       *testing.T
	ctx     context.Context
	s       *Service
	ws      *pb.Collection
	opened  archiveAdapter
	e       *runner.Execution
	session *agenttest.Session
}

func newKnowMe(t *testing.T, style string) *knowMe {
	t.Helper()
	s, _ := collectionService(t)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	t.Cleanup(cancel)
	k := &knowMe{t: t, ctx: ctx, s: s, ws: createTestCollection(t, s), opened: archiveAdapter{make(chan *agenttest.Session, 4)}}
	approveWorkflow(t, s, "clone-me", power.GrantClone)
	if style != "" {
		if _, err := s.SaveCloneProfile(ctx, &pb.SaveCloneProfileRequest{Profile: &pb.CloneProfile{Style: style}}); err != nil {
			t.Fatal(err)
		}
	}
	s.Bench.Adapters["claude"] = k.opened
	opened, err := s.OpenSession(ctx, &pb.OpenSessionRequest{ProfileId: "claude-default", CollectionId: k.ws.Id})
	if err != nil {
		t.Fatal(err)
	}
	k.session = k.next()
	k.e, _ = s.Bench.Get(opened.Session.Id)
	s.Bench.ObserveHookEvents()
	return k
}

// next is the next session the adapter opened: the conversation, then each
// assistant Know Me consults.
func (k *knowMe) next() *agenttest.Session {
	k.t.Helper()
	select {
	case s := <-k.opened.opened:
		return s
	case <-k.ctx.Done():
		k.t.Fatal("no session opened")
		return nil
	}
}

// ask has the agent ask a single-choice question and waits until the Runner
// holds it, then lets Know Me see it.
func (k *knowMe) ask(id, question string, options ...string) {
	k.t.Helper()
	var opts []string
	for _, o := range options {
		opts = append(opts, `{"label":"`+o+`"}`)
	}
	k.session.Events <- agent.Event{Type: "question", RequestID: id, Data: []byte(`{"questions":[{"id":"q","question":"` + question + `","options":[` + strings.Join(opts, ",") + `]}]}`)}
	for k.pending(id) == "" {
		if k.ctx.Err() != nil {
			k.t.Fatal("the question never waited")
		}
		time.Sleep(time.Millisecond)
	}
	k.s.Bench.ObserveHookEvents()
}

func (k *knowMe) pending(native string) string {
	for id := range k.e.Engine.Snapshot().Pending {
		if strings.HasSuffix(id, ":"+native) || id == native {
			return id
		}
	}
	return ""
}

// reply is a consulted assistant's answer.
func reply(assistant *agenttest.Session, text string) {
	<-assistant.Applied
	assistant.Events <- agent.Event{Type: "message_delta", Text: text}
	assistant.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
}

// activity waits for the answer log to hold n entries.
func (k *knowMe) activity(n int) []*pb.CloneAnswerActivity {
	k.t.Helper()
	for {
		p, err := k.s.GetCloneProfile(k.ctx, &pb.GetCloneProfileRequest{})
		if err != nil {
			k.t.Fatal(err)
		}
		if len(p.Activity) >= n {
			return p.Activity
		}
		if k.ctx.Err() != nil {
			k.t.Fatalf("the log has %d entries, want %d", len(p.Activity), n)
		}
		time.Sleep(time.Millisecond)
	}
}

// Every answer Know Me gives is logged with what it rested on, and so is a
// question it left to the person, with the reason. The conversation says
// Know Me answered, under the operation the log names.
func TestKnowMeLogsWhatItAnswersAndWhatItLeavesToThePerson(t *testing.T) {
	k := newKnowMe(t, "Use snake_case for variable names.")
	profile, err := k.s.GetCloneProfile(k.ctx, &pb.GetCloneProfileRequest{})
	if err != nil || len(profile.Preferences) != 1 {
		t.Fatal(profile, err)
	}
	preference := profile.Preferences[0]

	k.ask("naming", "Which variable naming convention?", "snake_case", "camelCase")
	reply(k.next(), "snake_case")
	var answered agent.Operation
	select {
	case answered = <-k.session.Applied:
	case <-k.ctx.Done():
		t.Fatal("Know Me did not answer")
	}
	if answered.Kind != agent.Answer || answered.Origin == nil || answered.Origin.From != "Know Me" || answered.Answers["q"][0] != "snake_case" {
		t.Fatalf("answered as %+v", answered)
	}
	log := k.activity(1)
	got := log[0]
	if got.Id != answered.ID || got.Declined || got.Answer != "snake_case" || got.Question != "Which variable naming convention?" || got.PreferenceId != preference.Id ||
		!strings.Contains(got.Reason, "Use snake_case for variable names.") || got.CollectionId != k.ws.Id || got.Workspace != k.ws.Name || got.SessionId != k.e.ID || got.AtUnixMillis == 0 {
		t.Fatalf("logged answer: %+v (preference %s, operation %s)", got, preference.Id, answered.ID)
	}

	k.ask("constants", "Which case for constants?", "snake_case", "SCREAMING_CASE")
	reply(k.next(), "ASK: it is about deployment")
	log = k.activity(2)
	if declined := log[0]; !declined.Declined || declined.Answer != "" || declined.Reason != "it is about deployment" || declined.Question != "Which case for constants?" || declined.SessionId != k.e.ID {
		t.Fatalf("logged decline: %+v", declined)
	}
	if k.pending("constants") == "" {
		t.Fatal("a declined question no longer waits for the person")
	}
}

// "Answer routine questions for me" is on once Know Me is approved; off, a
// question it could answer is never consulted on, and a save that does not
// know the switch keeps it.
func TestAnswerRoutineQuestionsForMeOffLeavesEveryQuestionToThePerson(t *testing.T) {
	k := newKnowMe(t, "Use snake_case everywhere.")
	profile, err := k.s.GetCloneProfile(k.ctx, &pb.GetCloneProfileRequest{})
	if err != nil || !profile.GetAutoAnswer() {
		t.Fatalf("the switch is on once approved: %v %v", profile.AutoAnswer, err)
	}
	profile.AutoAnswer = proto.Bool(false)
	if profile, err = k.s.SaveCloneProfile(k.ctx, &pb.SaveCloneProfileRequest{Profile: profile, Items: true}); err != nil || profile.GetAutoAnswer() {
		t.Fatal(profile, err)
	}
	// An older client saves its text, without the switch: it stays off.
	if profile, err = k.s.SaveCloneProfile(k.ctx, &pb.SaveCloneProfileRequest{Profile: &pb.CloneProfile{Style: profile.Style, Revision: profile.Revision}}); err != nil || profile.AutoAnswer == nil || profile.GetAutoAnswer() {
		t.Fatalf("a save without the switch turned it on: %v %v", profile.AutoAnswer, err)
	}
	k.ask("off", "Which naming convention for variables?", "snake_case", "camelCase")

	profile.AutoAnswer = proto.Bool(true)
	if _, err = k.s.SaveCloneProfile(k.ctx, &pb.SaveCloneProfileRequest{Profile: profile, Items: true}); err != nil {
		t.Fatal(err)
	}
	k.ask("on", "Which naming convention for files?", "snake_case", "camelCase")
	// The only consultation is the one asked while the switch was on.
	assistant := k.next()
	if strings.Contains(assistant.Open.Context, "Which naming convention for variables?") || !strings.Contains(assistant.Open.Context, "Which naming convention for files?") {
		t.Fatal("Know Me consulted on a question asked while it was off")
	}
	reply(assistant, "snake_case")
	if op := <-k.session.Applied; !strings.HasSuffix(op.RequestID, "on") {
		t.Fatalf("answered %+v", op)
	}
	if log := k.activity(1); len(log) != 1 || log[0].Question != "Which naming convention for files?" {
		t.Fatalf("log: %+v", log)
	}
	if k.pending("off") == "" {
		t.Fatal("the question asked while off was answered")
	}
}

// Learning files each proposal under the section the model chose, names the
// conversation the person wrote it in, and does not propose again what the
// person added or dismissed.
func TestKnowMeLearnsProposalsFiledUnderASectionWithTheirConversation(t *testing.T) {
	k := newKnowMe(t, "")
	if _, err := k.e.Engine.Apply(k.ctx, agent.Operation{ID: "prefs", Kind: agent.Message, Text: "I prefer table-driven tests.\nNever push without asking me."}); err != nil {
		t.Fatal(err)
	}
	<-k.session.Applied
	const learned = `{"suggestions":[{"text":"I prefer table-driven tests.","section":"testing"},{"text":"Never push without asking me.","section":"ask_when"},{"text":"An invented line.","section":"style"}],"questions":[{"question":"Which paths should tests cover?","section":"testing"}]}`
	learn := func() *pb.CloneProfile {
		t.Helper()
		result := make(chan *pb.CloneProfile, 1)
		go func() {
			p, _ := k.s.GetCloneProfile(k.ctx, &pb.GetCloneProfileRequest{LearnFromHistory: true})
			result <- p
		}()
		reply(k.next(), learned)
		return <-result
	}
	p := learn()
	if p == nil || len(p.Proposals) != 2 || len(p.Interview) != 1 || p.Interview[0].Section != "testing" {
		t.Fatalf("proposals: %+v", p)
	}
	for i, want := range []string{"testing", "ask_when"} {
		if got := p.Proposals[i]; got.Section != want || got.SessionId != k.e.ID || got.CollectionId != k.ws.Id || got.ConversationId == "" {
			t.Fatalf("proposal %d: %+v", i, got)
		}
	}
	// Add the first, as learned from its conversation; dismiss the second.
	add := p.Proposals[0]
	p.Preferences = []*pb.ClonePreference{{Section: add.Section, Text: add.Text, Source: "learned", CollectionId: add.CollectionId, SessionId: add.SessionId, ConversationId: add.ConversationId, ConversationTitle: add.ConversationTitle}}
	saved, err := k.s.SaveCloneProfile(k.ctx, &pb.SaveCloneProfileRequest{Profile: p, Items: true, DismissSuggestions: []string{p.Proposals[1].Text}})
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.Preferences) != 1 || saved.Preferences[0].Source != "learned" || saved.Preferences[0].SessionId != k.e.ID || saved.Preferences[0].AddedAtUnixMillis == 0 || saved.Testing != "I prefer table-driven tests." {
		t.Fatalf("saved: %+v", saved)
	}
	if again := learn(); len(again.Proposals) != 0 || len(again.Suggestions) != 0 {
		t.Fatalf("proposed again what was added or dismissed: %+v", again.Proposals)
	}
}

// About you is one profile: Settings, the Know Me page and the proposals
// agents make read and write the same one.
func TestAboutYouIsOneProfileForSettingsKnowMeAndAgentProposals(t *testing.T) {
	k := newKnowMe(t, "")
	settings, err := k.s.GetRunnerSettings(k.ctx, &pb.InfoRequest{})
	if err != nil {
		t.Fatal(err)
	}
	settings.AboutYou = &pb.AboutYou{Background: "Backend engineer"}
	if _, err = k.s.SaveRunnerSettings(k.ctx, settings); err != nil {
		t.Fatal(err)
	}
	p, err := k.s.GetCloneProfile(k.ctx, &pb.GetCloneProfileRequest{})
	if err != nil || p.AboutYou.GetBackground() != "Backend engineer" {
		t.Fatalf("Know Me does not read what Settings saved: %+v %v", p.AboutYou, err)
	}
	if _, err = k.e.Engine.Apply(k.ctx, agent.Operation{ID: "m1", Kind: agent.Message, Text: "I'm new to Terraform, walk me through it."}); err != nil {
		t.Fatal(err)
	}
	<-k.session.Applied
	proposal, err := k.s.ProposeAboutYou(k.ctx, &pb.ProposeAboutYouRequest{SessionId: k.e.ID, Field: "expertise", Text: "Terraform", Level: "new", Evidence: "I'm new to Terraform"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = k.s.AcceptAboutSuggestions(k.ctx, &pb.AcceptAboutSuggestionsRequest{Ids: []string{proposal.Id}}); err != nil {
		t.Fatal(err)
	}
	if p, err = k.s.GetCloneProfile(k.ctx, &pb.GetCloneProfileRequest{}); err != nil || len(p.AboutYou.GetExpertise()) != 1 || p.AboutYou.Expertise[0].Area != "Terraform" || p.AboutYou.Background != "Backend engineer" {
		t.Fatalf("Know Me does not read an accepted proposal: %+v %v", p.AboutYou, err)
	}
}
