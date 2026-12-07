package transport

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/commands"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/reviews"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

func TestVerificationInterruptedPreparationResumesCandidate(t *testing.T) {
	f := newReviewFixture(t)
	started, err := f.client.StartReview(f.owner, &pb.StartReviewRequest{CollectionId: f.mine.Id, SourceSessionId: f.conversation.ID, TemplateId: reviews.VerificationTemplate})
	if err != nil {
		t.Fatal(err)
	}
	<-f.codex.Session.Applied
	base, err := f.bench.Commands.Start(commands.Spec{SessionID: started.Session.Id, Kind: "verification", Action: started.Run.Id + "/1/check/base", Cwd: t.TempDir(), Argv: []string{"true"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = base.Wait(timeout(t)); err != nil {
		t.Fatal(err)
	}
	_, err = f.bench.Reviews.UpdateRun(f.mine.Id, started.Run.Id, func(r *reviews.Run) error {
		r.Verification = []reviews.VerificationCheck{{Name: "check", Member: "api", Expected: "passes", Argv: []string{"true"}, Runs: []reviews.VerificationExecution{{IsolationVersion: 1, Round: 1, Base: r.Input[0].Base, Candidate: r.Input[0].Commit, State: "running", BaseCommand: base.Status().ID}}}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	reviewer := bearer(timeout(t), agentToken(t, f.codex.Session.Open.Env))
	for i := 0; i < 2; i++ {
		c, err := f.client.RunReviewVerification(reviewer, &pb.RunReviewVerificationRequest{SessionId: started.Session.Id, Name: "check", Member: "api", Expected: "passes", Argv: []string{"true"}})
		if err != nil {
			t.Fatal(err)
		}
		if c.Runs[0].CandidateCommandId == "" {
			t.Fatalf("unexpected repair: %+v", c)
		}
	}
	t.Log("missing candidate resumed")
}

func TestVerificationRejectsPausedUncapturedRound(t *testing.T) {
	f := newReviewFixture(t)
	started, err := f.client.StartReview(f.owner, &pb.StartReviewRequest{CollectionId: f.mine.Id, SourceSessionId: f.conversation.ID, TemplateId: reviews.VerificationTemplate})
	if err != nil {
		t.Fatal(err)
	}
	<-f.codex.Session.Applied
	previousCandidate := ""
	// This is the state AuthorTurnEnded creates while a verification loop is paused:
	// round 2 is reviewing, its Input has not been captured, and Run.Input is still round 1.
	_, err = f.bench.Reviews.UpdateRun(f.mine.Id, started.Run.Id, func(r *reviews.Run) error {
		previousCandidate = r.Input[0].Commit
		r.Phase = reviews.PhaseFixing
		r.Paused = true
		r.FixingSince = 1
		rv := reviews.Review{Runs: []reviews.Run{*r}}
		_, err := reviews.AuthorTurnEnded(&rv, r.ID, 2, 2, 1, 3)
		*r = rv.Runs[0]
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(f.mine.Members[0].Path, "broken.txt"), []byte("regression"), 0600); err != nil {
		t.Fatal(err)
	}
	reviewer := bearer(timeout(t), agentToken(t, f.codex.Session.Open.Env))
	_, err = f.client.RunReviewVerification(reviewer, &pb.RunReviewVerificationRequest{SessionId: started.Session.Id, Name: "no regression", Member: "api", Expected: "no broken.txt", Argv: []string{"sh", "-c", "test ! -e broken.txt"}})
	if err == nil {
		t.Fatal("accepted a check against the previous capture while paused")
	}
	if _, err = f.bench.ControlReview(f.mine.Id, started.Run.Id, reviews.ControlResume, "", 0); err != nil {
		t.Fatal(err)
	}
	// Either preparation is still refused, or the watcher has captured the new
	// revision. Never allow the previous capture to acquire a round-2 receipt.
	check, err := f.client.RunReviewVerification(reviewer, &pb.RunReviewVerificationRequest{SessionId: started.Session.Id, Name: "no regression", Member: "api", Expected: "no broken.txt", Argv: []string{"true"}})
	if err == nil && check.Runs[0].Candidate == previousCandidate {
		t.Fatal("accepted previous capture for new round")
	}
}

func TestVerificationRetriesTransientCheckoutFailure(t *testing.T) {
	f := newReviewFixture(t)
	started, err := f.client.StartReview(f.owner, &pb.StartReviewRequest{CollectionId: f.mine.Id, SourceSessionId: f.conversation.ID, TemplateId: reviews.VerificationTemplate})
	if err != nil {
		t.Fatal(err)
	}
	<-f.codex.Session.Applied
	reviewer := bearer(timeout(t), agentToken(t, f.codex.Session.Open.Env))
	req := &pb.RunReviewVerificationRequest{SessionId: started.Session.Id, Name: "retry", Member: "api", Expected: "command runs", Argv: []string{"true"}}
	path := os.Getenv("PATH")
	t.Setenv("PATH", t.TempDir())
	failed, err := f.client.RunReviewVerification(reviewer, req)
	if err != nil || failed.Runs[0].BaseCommandId != "" {
		t.Fatalf("did not interrupt preparation: %+v %v", failed, err)
	}
	t.Setenv("PATH", path)
	recovered, err := f.client.RunReviewVerification(reviewer, req)
	if err != nil || recovered.Runs[0].BaseCommandId == "" || recovered.Runs[0].CandidateCommandId == "" {
		t.Fatalf("retry failed: %+v %v", recovered, err)
	}
	again, err := f.client.RunReviewVerification(reviewer, req)
	if err != nil || again.Runs[0].BaseCommandId != recovered.Runs[0].BaseCommandId || again.Runs[0].CandidateCommandId != recovered.Runs[0].CandidateCommandId {
		t.Fatal("retry duplicated commands", err)
	}
}
