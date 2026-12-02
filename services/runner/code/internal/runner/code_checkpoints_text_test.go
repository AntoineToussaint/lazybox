package runner

import (
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/codecheckpoints"
)

func TestARevertWithProblemsNeverSaysEveryFileIsBack(t *testing.T) {
	problems := []string{"api: notes.txt: left as it is", "web: git checkout-index timed out"}
	for _, c := range []struct {
		revert codecheckpoints.Revert
		want   string
	}{
		{codecheckpoints.Revert{Kind: "revert", Turn: 2}, "Files reverted to before turn 2."},
		{codecheckpoints.Revert{Kind: "undo", Turn: 2}, "Revert to before turn 2 undone; files are back as they were."},
		{codecheckpoints.Revert{Kind: "revert", Turn: 2, Problems: problems}, "Files reverted to before turn 2, but not all of them (problems: 2)."},
		{codecheckpoints.Revert{Kind: "undo", Turn: 2, Problems: problems}, "Revert to before turn 2 undone, but not all files are back as they were (problems: 2)."},
	} {
		if got := revertText(c.revert); got != c.want {
			t.Errorf("revertText(%+v) = %q, want %q", c.revert, got, c.want)
		}
	}
}
