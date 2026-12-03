package transport

import (
	"strings"
	"testing"

	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestPullRequestEvidenceScope(t *testing.T) {
	f := newAuthorityFixture(t)
	e, _, token := f.open(t)
	ctx := bearer(timeout(t), token)
	out, err := f.client.GetPullRequestEvidence(ctx, &pb.SessionRequest{SessionId: e.ID})
	if err != nil || !strings.Contains(out.GetMarkdown(), "Source conversation: codex") || !strings.Contains(out.GetMarkdown(), "cost unavailable") {
		t.Fatalf("evidence: %v %v", out, err)
	}
	if _, err = f.client.GetPullRequestEvidence(ctx, &pb.SessionRequest{SessionId: "another"}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("foreign session: %v", err)
	}
}

func TestEvidenceOverlappingTurnsAndPartialPricing(t *testing.T) {
	var e evidenceStats
	e.addTurns(&pb.TurnCheckpoints{Turns: []*pb.TurnCheckpoint{{StartedAtUnixMillis: 1000, EndedAtUnixMillis: 5000}, {StartedAtUnixMillis: 2000, EndedAtUnixMillis: 3000}, {StartedAtUnixMillis: 6000}}}, 9000)
	if got := e.timing(); !strings.Contains(got, "3 recorded turns; 7s across active turn windows; 8s first to last") {
		t.Fatal(got)
	}
	n := int64(1e9)
	got := usageSummary(&pb.TelemetryReport{Groups: []*pb.UsageGroup{{Nanos: &n, Model: "model-a"}, {Unpriced: 2, Incomplete: 1}}})
	if got != "estimated USD 1.0000 (2 unpriced, 1 incomplete records); metered models: model-a" {
		t.Fatal(got)
	}
}
