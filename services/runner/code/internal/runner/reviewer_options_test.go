package runner

import (
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/reviews"
)

func TestRestrictedReviewerOptions(t *testing.T) {
	source := &Execution{Options: accounts.Options{Permission: "yolo", BehaviorProfile: accounts.CheckInFirst}}
	if got := new(Bench).reviewerOptions(source, ReviewRequest{Scope: reviews.ScopeChanges}, "test"); got.Permission != "read-only" {
		t.Errorf("check in first: got %+v", got)
	}
	for _, tc := range []struct {
		name                    string
		req                     ReviewRequest
		mode, workflow, purpose string
	}{
		{"automatic", ReviewRequest{Scope: reviews.ScopeTurn, Auto: true}, "yolo", "", ""},
		{"template", ReviewRequest{Scope: reviews.ScopeChanges, TemplateID: reviews.ReviewPRCITemplate}, "yolo", "", ""},
		{"artifact", ReviewRequest{Scope: "artifact:id:1"}, "yolo", "", ""},
		{"ask", ReviewRequest{Scope: reviews.ScopePR}, "ask", "", ""},
		{"read-only", ReviewRequest{Scope: reviews.ScopeChanges}, "read-only", "", ""},
		{"plan", ReviewRequest{Scope: reviews.ScopeChanges}, "yolo", "plan", ""},
		{"companion", ReviewRequest{Scope: reviews.ScopeChanges}, "yolo", "", agent.Artifact},
	} {
		source := &Execution{Purpose: tc.purpose, Options: accounts.Options{Permission: tc.mode, Workflow: tc.workflow}}
		if got := new(Bench).reviewerOptions(source, tc.req, "test"); got.Permission != "read-only" || got.Model != "test" {
			t.Errorf("%s: got %+v", tc.name, got)
		}
	}
}
