package transport

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/artifacts"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

func TestCritiqueRepairsArtifactVersion(t *testing.T) {
	f := newReviewFixture(t)
	doc, err := f.bench.Artifacts.Put(f.mine.Id, artifacts.Put{Title: "Parser contract", Content: "## Requirements\nParse input"})
	if err != nil {
		t.Fatal(err)
	}
	scope := "artifact:" + doc.ID + "@1"
	started, err := f.client.StartReview(f.owner, &pb.StartReviewRequest{Scope: scope, CollectionId: f.mine.Id, SourceSessionId: f.conversation.ID, Provider: "codex"})
	if err != nil {
		t.Fatal(err)
	}
	applied(t, f.codex, "Parse input")
	reviewer := bearer(timeout(t), agentToken(t, f.codex.Session.Open.Env))
	filed, err := f.client.AddReviewFinding(reviewer, &pb.AddReviewFindingRequest{SessionId: started.Session.Id, ArtifactAnchor: "criterion:reject-invalid", Severity: "blocker", Title: "Missing rejection criterion"})
	if err != nil || filed.Finding.ArtifactRef != scope || filed.Finding.StartLine != 0 {
		t.Fatal(filed, err)
	}
	f.codex.Session.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
	applied(t, f.claude, "criterion:reject-invalid")
	runUntil(t, f, func(r *pb.ReviewRun) bool { return r.Phase == "fixing" })
	_, err = f.bench.Artifacts.Put(f.mine.Id, artifacts.Put{ID: doc.ID, Title: doc.Title, Content: "## Requirements\nParse input\nReject invalid input"})
	if err != nil {
		t.Fatal(err)
	}
	f.claude.Session.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
	r := applied(t, f.codex, "+ Reject invalid input")
	if !strings.Contains(r.Text, doc.ID+"@2") {
		t.Fatal(r.Text)
	}
	_, err = f.client.SetReviewFindingState(reviewer, &pb.SetReviewFindingStateRequest{SessionId: started.Session.Id, FindingId: filed.Finding.Id, State: "resolved", Note: "Version 2 covers invalid input"})
	if err != nil {
		t.Fatal(err)
	}
	f.codex.Session.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
	done := runUntil(t, f, func(r *pb.ReviewRun) bool { return r.StopReason != "" })
	if done.StopReason != "clean" || done.Round != 2 {
		t.Fatal(done)
	}
}

func TestArtifactCompanionReceivesDisplayedSource(t *testing.T) {
	f := newReviewFixture(t)
	doc, err := f.bench.Artifacts.Put(f.mine.Id, artifacts.Put{Title: "Report", Content: "Original finding"})
	if err != nil {
		t.Fatal(err)
	}
	req := &pb.OpenAssistantRequest{ProfileId: "codex-default", Purpose: agent.Artifact, CollectionId: f.mine.Id, ArtifactId: doc.ID, ArtifactVersion: 1}
	started, err := f.service.OpenAssistant(f.owner, req)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(f.codex.Session.Open.Context, "Original finding") {
		t.Fatal("document became privileged instructions")
	}
	if _, err := f.bench.Artifacts.Put(f.mine.Id, artifacts.Put{ID: doc.ID, Title: "Report", ExpectedVersion: 1, Content: "Later finding"}); err != nil {
		t.Fatal(err)
	}
	op := turn(t, f.service, f.codex, started.Session.Id, "explain", nil)
	if op.Text != "Do explain" || !strings.Contains(op.Context, "Original finding") || strings.Contains(op.Context, "Later finding") {
		t.Fatal("first question lost the displayed revision")
	}
	waitTurns(t, f.service, started.Session.Id, 1)
	if next := turn(t, f.service, f.codex, started.Session.Id, "followup", nil); strings.Contains(next.Context, "Original finding") {
		t.Fatal("follow-up repeated the source")
	}
	for _, version := range []uint32{0, 3} {
		req.ArtifactVersion = version
		if _, err := f.service.OpenAssistant(f.owner, req); err == nil {
			t.Fatal("accepted missing revision", version)
		}
	}
	req.ArtifactVersion = 1
	req.CollectionId = f.createWorkspace(t, "Other").Collection.Id
	if _, err := f.service.OpenAssistant(f.owner, req); err == nil {
		t.Fatal("accepted a document from a different workspace")
	}
}

func TestArtifactCompanionLargeSource(t *testing.T) {
	f := newReviewFixture(t)
	doc, err := f.bench.Artifacts.Put(f.mine.Id, artifacts.Put{Title: "Long", Content: strings.Repeat("a", (64<<10)-1) + "界end"})
	if err != nil {
		t.Fatal(err)
	}
	started, err := f.service.OpenAssistant(f.owner, &pb.OpenAssistantRequest{ProfileId: "codex-default", Purpose: agent.Artifact, CollectionId: f.mine.Id, ArtifactId: doc.ID, ArtifactVersion: 1})
	if err != nil {
		t.Fatal(err)
	}
	op := turn(t, f.service, f.codex, started.Session.Id, "explain", nil)
	if !utf8.ValidString(op.Context) || !strings.Contains(op.Context, "truncated") || !strings.Contains(op.Context, "lazybox artifact get "+doc.ID+" --version 1") || strings.Contains(op.Context, "界end") {
		t.Fatal("expected a labeled, bounded excerpt with a pinned read command")
	}
}
