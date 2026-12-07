package transport

import (
	"strings"
	"testing"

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
