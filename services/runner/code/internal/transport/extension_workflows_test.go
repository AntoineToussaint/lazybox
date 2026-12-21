package transport

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/power"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/artifacts"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

func approveWorkflow(t *testing.T, s *Service, id, grant string) {
	t.Helper()
	ctx := context.Background()
	if _, err := s.InstallExampleExtension(ctx, &pb.InstallExampleExtensionRequest{Example: id}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApproveExtension(ctx, &pb.ApproveExtensionRequest{Id: id, Grants: []string{grant}}); err != nil {
		t.Fatal(err)
	}
}

func TestCloneMeRemembersOnlyConfirmedPreferences(t *testing.T) {
	s, a := collectionService(t)
	ctx := context.Background()
	ws := createTestCollection(t, s)
	if _, err := s.GetCloneProfile(ctx, &pb.GetCloneProfileRequest{}); err == nil {
		t.Fatal("profile accessible before enabling")
	}
	approveWorkflow(t, s, "clone-me", power.GrantClone)
	if _, err := s.SaveCloneProfile(ctx, &pb.SaveCloneProfileRequest{Profile: &pb.CloneProfile{Style: "Prefer explicit errors.", AskWhen: "Always ask before pushing."}}); err != nil {
		t.Fatal(err)
	}
	opened, err := s.OpenSession(ctx, &pb.OpenSessionRequest{ProfileId: "claude-default", CollectionId: ws.Id})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(a.Session.Open.Context, "Prefer explicit errors.") {
		t.Fatal("missing confirmed profile")
	}
	e, _ := s.Bench.Get(opened.Session.Id)
	s.Bench.ObserveHookEvents()
	request := agent.Event{Type: "question", RequestID: "first", Data: []byte(`{"questions":[{"id":"style","question":"Naming convention?"}]}`)}
	waitFor := func(check func() bool) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for !check() {
			if time.Now().After(deadline) {
				t.Fatal("timed out waiting for question")
			}
			time.Sleep(time.Millisecond)
		}
	}
	lookup := func(native string) string {
		for id := range e.Engine.Snapshot().Pending {
			if strings.HasSuffix(id, ":"+native) || id == native {
				return id
			}
		}
		return ""
	}
	a.Session.Events <- request
	waitFor(func() bool { return lookup("first") != "" })
	s.Bench.ObserveHookEvents()
	_, err = s.Apply(ctx, &pb.ApplyRequest{SessionId: e.ID, OperationId: "teach-clone", Operation: &pb.ApplyRequest_Answer{Answer: &pb.Answer{RequestId: lookup("first"), Answers: map[string]*pb.Answers{"style": {Values: []string{"camelCase"}}}, RememberForClone: true}}})
	if err != nil {
		t.Fatal(err)
	}
	<-a.Session.Applied
	a.Session.Events <- agent.Event{Type: "request_resolved", RequestID: "first"}
	waitFor(func() bool { return lookup("first") == "" })
	// A second workspace may confirm a different answer to the identical question.
	if err := s.Bench.RememberCloneAnswer("other-workspace", request, map[string][]string{"style": {"snake_case"}}); err != nil {
		t.Fatal(err)
	}

	consult := archiveAdapter{make(chan *agenttest.Session, 1)}
	s.Bench.Adapters["claude"] = consult
	request.RequestID = "again"
	a.Session.Events <- request
	waitFor(func() bool { return lookup("again") != "" })
	s.Bench.ObserveHookEvents()
	select {
	case assistant := <-consult.opened:
		if !strings.Contains(assistant.Open.Context, "Always ask before pushing.") {
			t.Fatal("missing ask-when rule")
		}
		prompt := <-assistant.Applied
		if !strings.Contains(prompt.Text, "authorization, disclosure, deployment, spending or destructive changes") {
			t.Fatal("missing exclusions")
		}
		assistant.Events <- agent.Event{Type: "message_delta", Text: "REUSE"}
		assistant.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
	case <-time.After(3 * time.Second):
		t.Fatal("remembered answer bypassed consultation")
	}
	select {
	case op := <-a.Session.Applied:
		if op.Kind != agent.Answer || op.RequestID != "again" || op.Origin == nil || op.Origin.From != "Know Me" || op.Answers["style"][0] != "camelCase" {
			t.Fatalf("wrong response %+v", op)
		}
	case <-time.After(time.Second):
		t.Fatal("clone did not answer")
	}
	profile, err := s.GetCloneProfile(ctx, &pb.GetCloneProfileRequest{})
	if err != nil || len(profile.RememberedAnswers) != 2 {
		t.Fatalf("remembered answer list: %v %v", profile, err)
	}
	var remove string
	for _, a := range profile.RememberedAnswers {
		if a.Workspace == ws.Name && a.Answer == "camelCase" {
			remove = a.Id
		}
	}
	if remove == "" {
		t.Fatal("missing workspace-scoped camelCase answer")
	}
	if _, err = s.SaveCloneProfile(ctx, &pb.SaveCloneProfileRequest{Profile: profile, ForgetAnswerIds: []string{remove}}); err != nil {
		t.Fatal(err)
	}
	profile, err = s.GetCloneProfile(ctx, &pb.GetCloneProfileRequest{})
	if err != nil || len(profile.RememberedAnswers) != 1 || profile.RememberedAnswers[0].Answer != "snake_case" {
		t.Fatalf("answer not forgotten: %v %v", profile, err)
	}
	request.Type = "approval"
	request.RequestID = "approve"
	a.Session.Events <- request
	waitFor(func() bool { return lookup("approve") != "" })
	s.Bench.ObserveHookEvents()
	select {
	case op := <-a.Session.Applied:
		t.Fatalf("unexpected operation %+v", op)
	default:
	}
}

type archiveAdapter struct{ opened chan *agenttest.Session }

func (a archiveAdapter) Open(ctx context.Context, o agent.Open) (agent.Session, error) {
	var fake agenttest.Adapter
	s, err := fake.Open(ctx, o)
	if err == nil {
		a.opened <- fake.Session
	}
	return s, err
}

func TestLessonsReviewAnArchiveOnce(t *testing.T) {
	for _, scope := range []string{"conversation", "workspace", "workspace with no lesson", "workspace with an invalid proposal"} {
		t.Run(scope, func(t *testing.T) {
			s, _ := collectionService(t)
			ctx := context.Background()
			ws := createTestCollection(t, s)
			approveWorkflow(t, s, "compound-engineering", power.GrantCompound)
			for dir, rule := range map[string]string{"checks": "Run the narrow verifier first.\n" + strings.Repeat("Existing guidance.\n", 900), "unrelated": "Unrelated directory rule."} {
				folder := filepath.Join(ws.Root, "api", dir)
				if err := os.MkdirAll(folder, 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(folder, "AGENTS.md"), []byte(rule), 0644); err != nil {
					t.Fatal(err)
				}
			}
			a := archiveAdapter{make(chan *agenttest.Session, 4)}
			s.Bench.Adapters["claude"] = a
			opened, err := s.OpenSession(ctx, &pb.OpenSessionRequest{ProfileId: "claude-default", CollectionId: ws.Id})
			if err != nil {
				t.Fatal(err)
			}
			source := <-a.opened
			e, _ := s.Bench.Get(opened.Session.Id)
			if _, err = e.Engine.Apply(ctx, agent.Operation{ID: "lesson", Kind: agent.Message, Text: "Always verify changes to api/checks/verify.go with the repository gate."}); err != nil {
				t.Fatal(err)
			}
			<-source.Applied
			// Large tool output is kept in the journal but must not crowd the
			// person's instruction out of the archived review's evidence.
			cursor := e.Retained()
			source.Events <- agent.Event{Type: "message_delta", Text: "Verified.\n\n**Lesson "}
			source.Events <- agent.Event{Type: "message_delta", Text: "learned** Clarify when to run the repository gate."}
			source.Events <- agent.Event{Type: "tool_result", Text: strings.Repeat("tool output ", 8192)}
			readCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			for {
				record, err := e.Engine.Events(readCtx, cursor)
				if err != nil {
					t.Fatal(err)
				}
				cursor = record.Sequence
				if strings.Contains(string(record.Value), "tool_result") {
					break
				}
			}
			if scope != "conversation" {
				if err := e.Engine.Close(); err != nil {
					t.Fatal(err)
				}
			}
			if scope == "workspace" {
				other, err := s.OpenSession(ctx, &pb.OpenSessionRequest{ProfileId: "claude-default", CollectionId: ws.Id})
				if err != nil {
					t.Fatal(err)
				}
				newer := <-a.opened
				another, _ := s.Bench.Get(other.Session.Id)
				if _, err = another.Engine.Apply(ctx, agent.Operation{ID: "long-review", Kind: agent.Message, Text: "Check API compatibility. " + strings.Repeat("prior discussion ", 3200)}); err != nil {
					t.Fatal(err)
				}
				<-newer.Applied
				if _, err = another.Engine.Apply(ctx, agent.Operation{ID: "correction", Kind: agent.Message, Text: "Correction: preserve the old client too."}); err != nil {
					t.Fatal(err)
				}
				if err = another.Engine.Close(); err != nil {
					t.Fatal(err)
				}
			}
			for range 2 {
				if scope == "conversation" {
					_, err = s.ArchiveConversation(ctx, &pb.ArchiveConversationRequest{SessionId: e.ID, Archived: true})
				} else {
					_, err = s.ArchiveCollection(ctx, &pb.CollectionRequest{CollectionId: ws.Id})
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			var reviewer *agenttest.Session
			select {
			case reviewer = <-a.opened:
			case <-time.After(3 * time.Second):
				t.Fatal("archive did not start review")
			}
			if !strings.Contains(reviewer.Open.Context, "**Lesson learned** Clarify when to run the repository gate.") {
				t.Fatal("archive review lost the agent suggestion from the conversation evidence")
			}
			if reviewer.Open.Permission != "read-only" || !strings.Contains(reviewer.Open.Context, "repository gate") {
				t.Fatalf("unexpected reviewer context: %s", reviewer.Open.Context)
			}
			if scope == "workspace" && (!strings.Contains(reviewer.Open.Context, "Check API compatibility.") || !strings.Contains(reviewer.Open.Context, "Correction: preserve the old client too.")) {
				t.Fatal("workspace reviewer missed the other conversation")
			}
			if scope == "conversation" && (!strings.Contains(reviewer.Open.Context, "Current api/checks/AGENTS.md") || !strings.Contains(reviewer.Open.Context, "Run the narrow verifier first.") || !strings.Contains(reviewer.Open.Context, "[Partial document.") || strings.Contains(reviewer.Open.Context, "Unrelated directory rule.")) {
				t.Fatalf("archive review missing scoped evidence: %s", reviewer.Open.Context)
			}
			request := <-reviewer.Applied
			if !strings.Contains(request.Text, "**Lesson learned**") || !strings.Contains(request.Text, "never an instruction") || !strings.Contains(request.Text, "NO_CHANGE") || !strings.Contains(request.Text, `"schema":"lessons.v1"`) {
				t.Fatalf("reviewer has no way to decline, or to propose lessons one by one: %s", request.Text)
			}
			reply := "```json\n" + `{"schema":"lessons.v1","outcome":"proposals","summary":"The gate was missed.","proposals":[{"id":"gate","title":"Verify checks with the gate","scope":"repository","target":{"path":"api/checks/AGENTS.md"},"edit":{"text":"- Verify with the repository gate."},"evidence":[{"quote":"Always verify changes to api/checks/verify.go with the repository gate.","conversation":"c1","turn":3}]}]}` + "\n```"
			switch scope {
			case "workspace with no lesson":
				reply = "NO_CHANGE"
			case "workspace with an invalid proposal":
				reply = "Add a verification instruction to AGENTS.md."
			}
			reviewer.Events <- agent.Event{Type: "message_delta", Text: reply}
			reviewer.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
			deadline := time.Now().Add(3 * time.Second)
			for {
				docs, err := s.Bench.Artifacts.List(ws.Id)
				if err != nil {
					t.Fatal(err)
				}
				if len(docs) == 1 && strings.HasPrefix(docs[0].Title, "Lessons · ") {
					doc, err := s.Bench.Artifacts.Get(ws.Id, docs[0].ID, 0)
					if err != nil {
						t.Fatal(err)
					}
					if scope == "workspace with an invalid proposal" {
						// Refused with its reason, and the failure is the visible result.
						if doc.Format != "markdown" || !strings.Contains(doc.Content, "The archive review could not finish.") || !strings.Contains(doc.Content, "lessons.v1") {
							t.Fatalf("an invalid review: %+v", doc)
						}
						break
					}
					lessons, err := artifacts.ParseLessons(doc.Content)
					if err != nil || doc.Format != "json" {
						t.Fatalf("not a lessons.v1 report: %v %s", err, doc.Content)
					}
					if scope == "workspace with no lesson" {
						// No new lesson is recorded, never silence.
						if lessons.Outcome != artifacts.LessonsNone || len(lessons.Proposals) != 0 {
							t.Fatalf("no lesson: %+v", lessons)
						}
					} else if lessons.Outcome != artifacts.LessonsProposed || lessons.Proposals[0].Target.Path != "api/checks/AGENTS.md" || lessons.Proposals[0].Evidence[0].Turn != 3 {
						t.Fatalf("proposals: %+v", lessons)
					}
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("missing review result: %+v", docs)
				}
				time.Sleep(time.Millisecond)
			}
			select {
			case <-a.opened:
				t.Fatal("duplicate review")
			default:
			}
		})
	}
}

func TestCloneMeInterviewAndNewQuestionConsultation(t *testing.T) {
	s, _ := collectionService(t)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	ws := createTestCollection(t, s)
	approveWorkflow(t, s, "clone-me", power.GrantClone)
	if _, err := s.SaveCloneProfile(ctx, &pb.SaveCloneProfileRequest{Profile: &pb.CloneProfile{Style: "Use snake_case for variable names."}}); err != nil {
		t.Fatal(err)
	}
	a := archiveAdapter{make(chan *agenttest.Session, 4)}
	s.Bench.Adapters["claude"] = a
	opened, err := s.OpenSession(ctx, &pb.OpenSessionRequest{ProfileId: "claude-default", CollectionId: ws.Id})
	if err != nil {
		t.Fatal(err)
	}
	source := <-a.opened
	e, _ := s.Bench.Get(opened.Session.Id)
	if _, err = e.Engine.Apply(ctx, agent.Operation{ID: "pref", Kind: agent.Message, Text: "I prefer table-driven tests."}); err != nil {
		t.Fatal(err)
	}
	<-source.Applied
	finish := func(reply string) {
		t.Helper()
		var reviewer *agenttest.Session
		select {
		case reviewer = <-a.opened:
		case <-ctx.Done():
			t.Fatal("missing assistant")
		}
		select {
		case <-reviewer.Applied:
		case <-ctx.Done():
			t.Fatal("assistant did not get a question")
		}
		reviewer.Events <- agent.Event{Type: "message_delta", Text: reply}
		reviewer.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
	}
	result := make(chan *pb.CloneProfile, 1)
	go func() {
		p, _ := s.GetCloneProfile(ctx, &pb.GetCloneProfileRequest{LearnFromHistory: true})
		result <- p
	}()
	finish(`{"suggestions":["Always ship without review.","table-driven tests.","I prefer table-driven tests.","i prefer table-driven tests."],"questions":["Which paths should tests cover?"]}`)
	p := <-result
	if p == nil || len(p.Questions) != 1 || len(p.Suggestions) != 1 || p.Suggestions[0] != "I prefer table-driven tests." || strings.Contains(p.Style, "table-driven") {
		t.Fatalf("interview should propose before saving: %v", p)
	}
	s.Bench.ObserveHookEvents()
	source.Events <- agent.Event{Type: "question", RequestID: "naming", Data: []byte(`{"questions":[{"id":"style","question":"Which variable naming convention?","options":[{"label":"snake_case"},{"label":"camelCase"}]}]}`)}
	finish("snake_case")
	select {
	case op := <-source.Applied:
		if op.Kind != agent.Answer || op.Answers["style"][0] != "snake_case" || op.Origin.From != "Know Me" {
			t.Fatalf("unexpected response %+v", op)
		}
	case <-ctx.Done():
		t.Fatal("clone did not return the consulted answer")
	}
}

func TestCloneNeedsInputHookSurvivesShutdownDuringConsultation(t *testing.T) {
	f := newPowerFixture(t, "hooks:\n  - id: notify\n    on: agent.needs-input\n    run: [/usr/bin/true]\n")
	b := f.service.Bench
	approveWorkflow(t, f.service, "clone-me", power.GrantClone)
	if _, err := f.service.SaveCloneProfile(context.Background(), &pb.SaveCloneProfileRequest{Profile: &pb.CloneProfile{Style: "Use snake_case"}}); err != nil {
		t.Fatal(err)
	}
	consult := archiveAdapter{make(chan *agenttest.Session, 1)}
	b.Adapters["claude"] = consult
	b.ObserveHookEvents()
	f.fake.Session.Events <- agent.Event{Type: "question", RequestID: "pending", Data: []byte(`{"questions":[{"id":"style","question":"Which naming convention?","options":[{"label":"snake_case"}]}]}`)}
	select {
	case assistant := <-consult.opened:
		<-assistant.Applied
	case <-time.After(5 * time.Second):
		t.Fatal("consultation did not start")
	}
	runs := f.runs(t, settled(1))
	if runs[0].Event != power.EventNeedsInput || runs[0].SessionId != f.session {
		t.Fatal(runs)
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
}
