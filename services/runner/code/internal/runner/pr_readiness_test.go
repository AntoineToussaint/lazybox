package runner

import (
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/reviews"
	"testing"
)

func TestReadinessNativeScope(t *testing.T) {
	rv := reviews.Review{Comments: []reviews.Comment{{Member: "api", Head: "new"}, {Member: "web", Head: "new"}, {Member: "api", Head: "old"}}}
	if nativeReadiness(rv, "api", "new").Passed {
		t.Fatal("open finding missed")
	}
	rv.Comments[0].Disposition = reviews.Resolved
	if !nativeReadiness(rv, "api", "new").Passed {
		t.Fatal("unrelated finding blocked")
	}
	rv.Runs = []reviews.Run{{ID: "r", Input: []reviews.ReviewInput{{Member: "api", Head: "new"}}, State: reviews.RunRunning}}
	if nativeReadiness(rv, "api", "new").Passed {
		t.Fatal("active review missed")
	}
	rv.Runs[0].State = reviews.RunDone
	rv.Runs[0].Verification = []reviews.VerificationCheck{{Member: "api", Name: "regression"}}
	if nativeReadiness(rv, "api", "new").Passed {
		t.Fatal("missing acceptance evidence")
	}
}
