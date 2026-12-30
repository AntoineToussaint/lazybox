package transport

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/reviews"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestPullRequestEvidenceScope(t *testing.T) {
	f := newAuthorityFixture(t)
	e, _, token := f.open(t)
	ctx := bearer(timeout(t), token)
	out, err := f.client.GetPullRequestEvidence(ctx, &pb.SessionRequest{SessionId: e.ID})
	if err != nil || !strings.Contains(out.GetMarkdown(), "| Author | codex |") || !strings.Contains(out.GetMarkdown(), `"usage":null`) {
		t.Fatalf("evidence: %v %v", out, err)
	}
	if _, err = f.client.GetPullRequestEvidence(ctx, &pb.SessionRequest{SessionId: "another"}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("foreign session: %v", err)
	}
}

func TestEvidenceOverlappingTurnsAndPartialPricing(t *testing.T) {
	var e evidenceStats
	e.addTurns(&pb.TurnCheckpoints{Turns: []*pb.TurnCheckpoint{{StartedAtUnixMillis: 1000, EndedAtUnixMillis: 5000}, {StartedAtUnixMillis: 2000, EndedAtUnixMillis: 3000}, {StartedAtUnixMillis: 6000, EndedAtUnixMillis: 9000}}})
	if got := e.timing(); got == nil || *got.Active != 7000 || *got.Span != 8000 || got.Turns != 3 {
		t.Fatal(got)
	}
	n := int64(1e9)
	got := usageSummary(&pb.TelemetryReport{Groups: []*pb.UsageGroup{{Nanos: &n, Model: "model-a"}, {Unpriced: 2, Incomplete: 1}}})
	if got.price() != "$1.0000 (partial)" || got.Unpriced != 2 || got.Incomplete != 1 {
		t.Fatal(got)
	}
}

func TestEvidenceRevisionAndReceipts(t *testing.T) {
	run := reviews.Run{Input: []reviews.ReviewInput{{Member: "repo", Head: "old", Commit: "snapshot"}}}
	head := func(string) string { return "current" }
	view := &pb.ReviewRun{Verification: []*pb.ReviewVerificationCheck{
		{Name: "secret check", Mode: "test", Argv: []string{"hidden"}, Runs: []*pb.ReviewVerificationExecution{{State: "unverified", Candidate: "snapshot"}, {State: "failed", Candidate: "snapshot"}}},
	}}
	if reviewRecord(run, view, head).Revision != "other" {
		t.Fatal("stale review")
	}
	run.Input[0].Head = "current"
	if reviewRecord(run, view, head).Revision != "unbound" {
		t.Fatal("dirty snapshot")
	}
	run.Input[0].Commit = "current"
	v := reviewRecord(run, view, head)
	if v.Revision != "local-head" {
		t.Fatal(v)
	}
	v.Reviewer = 1
	md := workRecord{Schema: "lazybox.work-record.v1", Agents: []recordAgent{{Provider: "safe--name"}}, Reviews: []recordReview{v}}.markdown()
	_, tail, _ := strings.Cut(md, "<!-- lazybox-work-record:v1 ")
	raw, _, _ := strings.Cut(tail, " -->")
	var decoded workRecord
	if json.Unmarshal([]byte(raw), &decoded) != nil || strings.Contains(raw, "--") || len(decoded.Reviews) != 1 || len(decoded.Reviews[0].Checks) != 2 || decoded.Reviews[0].Checks[1].Attempt != 2 || !strings.Contains(md, "| N/A | snapshot | failed") || strings.Contains(md, "secret") || strings.Contains(md, "hidden") {
		t.Fatal(md)
	}
}

func TestEvidenceMissingTimesKeepTurnCount(t *testing.T) {
	var stats evidenceStats
	stats.addTurns(&pb.TurnCheckpoints{Turns: []*pb.TurnCheckpoint{{StartedAtUnixMillis: 1000}}})
	if got := stats.timing(); got == nil || got.Turns != 1 || !got.Partial || got.Active != nil || got.Span != nil {
		t.Fatalf("lost turn: %+v", got)
	}
}

func TestEvidenceTokenPartsAndPricePrecision(t *testing.T) {
	n := int64(1)
	u := usageSummary(&pb.TelemetryReport{Groups: []*pb.UsageGroup{
		{Records: 1, Nanos: &n, Tokens: &pb.TokenCounts{Input: &n, Output: &n, CacheRead: &n, CacheWrite5M: &n, CacheWrite1H: &n}},
		{Records: 1, Unpriced: 1},
	}})
	if *u.Tokens != 5 || *u.Write != 2 || !u.MissingTokens || u.price() != "&lt;$0.0001 (partial)" {
		t.Fatal(u)
	}
	md := workRecord{Agents: []recordAgent{{Usage: u, Activity: &recordActivity{Turns: 1, Partial: true}}}}.markdown()
	if !strings.Contains(md, "| Author | 1 | 0 | — | — | 5 (partial) |") {
		t.Fatal(md)
	}
	if usageSummary(&pb.TelemetryReport{Groups: []*pb.UsageGroup{{Records: 1}}}).Tokens != nil {
		t.Fatal("unknown tokens reported as zero")
	}
}
