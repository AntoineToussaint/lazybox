package transport

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/power"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

// A pull request's failed checks and a person's acceptance fire hooks in the
// attempt's workspace, once each.
func TestHooksFollowPullRequestChecks(t *testing.T) {
	out := filepath.Join(t.TempDir(), "hook.log")
	t.Setenv("HOOK_OUT", out)
	f := newTerminalFixture(t)
	b := f.bench
	actions := "hooks:\n  - id: record\n    on: [pr.checks-failed]\n    shell: 'printf \"%s|%s|%s\\n\" \"$LAZYBOX_EVENT\" \"$LAZYBOX_EVENT_WORKSPACE_NAME\" \"$LAZYBOX_EVENT_REASON\" >> \"$HOOK_OUT\"'\n"
	if err := os.WriteFile(b.Actions().Path(), []byte(actions), 0o600); err != nil {
		t.Fatal(err)
	}
	if snap, _ := b.Actions().Reload(); len(snap.File.Hooks) != 1 {
		t.Fatalf("actions: %+v", snap)
	}
	b.ObserveHookEvents() // the baseline
	failing := &pb.PullRequestStatus{Found: true, GithubRepository: "team/api", Number: 7, HeadSha: "abc", State: "open", ChecksState: "failure", Checks: []*pb.PullRequestCheck{{Name: "lint", Status: "completed", Conclusion: "failure"}}}
	f.service.observePullRequest(f.mine.Id, "api", failing)
	pf := &powerFixture{client: f.client}
	runs := pf.runs(t, settled(1))
	f.service.observePullRequest(f.mine.Id, "api", failing) // the same head: no second run
	for _, r := range runs {
		if r.State != power.RunSucceeded || r.CollectionId != f.mine.Id {
			t.Fatalf("run: %+v", r)
		}
	}
	log, _ := os.ReadFile(out)
	if want := "pr.checks-failed|Parser|checks failed: lint (1 of 1)\n"; string(log) != want {
		t.Fatalf("hooks saw:\n%s\nwant:\n%s", log, want)
	}
}
