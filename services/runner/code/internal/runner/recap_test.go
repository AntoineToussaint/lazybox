package runner

import (
	"context"
	"errors"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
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

// A settings change already holding the activity lock must finish before
// the summary copies the model and effort. Run with -race as well.
func TestRecapWaitsForModelChange(t *testing.T) {
	b, e, _ := openTimelineBench(t)
	fake := &agenttest.Adapter{Fail: errors.New("stop at provider open")}
	b.Adapters["codex"] = fake
	started, done := make(chan struct{}), make(chan error, 1)
	e.activity.Lock()
	go func() {
		close(started)
		_, _, err := b.workflowAnalysis(context.Background(), e, "Goal", "Recap")
		done <- err
	}()
	<-started
	e.Options.Model, e.Options.Effort = "updated-model", "high"
	e.activity.Unlock()
	err := <-done
	if err == nil || fake.Refused.Model != "updated-model" || fake.Refused.Effort != "high" {
		t.Fatalf("summary used %q with effort %q, open error %v", fake.Refused.Model, fake.Refused.Effort, err)
	}
}
