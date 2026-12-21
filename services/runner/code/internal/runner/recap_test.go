package runner

import (
	"context"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
)

func TestRecapOpeningTracksVisibleGoal(t *testing.T) {
	ctx := context.Background()
	b, _, first, say := rewindBench(t)
	start := say(first, "Original goal", "first-turn")
	if err := first.Engine.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := b.Open("claude-default", first.Cwd, "", accounts.Options{}, "direct", first.WorkID, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	say(second, "Keep going", "next-turn")
	check := func(e *Execution, want string) {
		t.Helper()
		if got, err := b.recapOpening(ctx, e.ID); err != nil || got != want {
			t.Errorf("opening = %q, want %q, error %v", got, want, err)
		}
	}
	check(second, "Original goal")
	revised, err := b.RewindConversation(ctx, second.ID, start)
	if err != nil {
		t.Fatal(err)
	}
	check(revised, "")
	say(revised, "Revised goal", "revised-turn")
	check(revised, "Revised goal")
}
