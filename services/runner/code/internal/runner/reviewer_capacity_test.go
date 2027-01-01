package runner

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

func TestReviewerPrefersConfirmedCapacity(t *testing.T) {
	state, err := accounts.OpenState(filepath.Join(t.TempDir(), "accounts.json"))
	if err != nil {
		t.Fatal(err)
	}
	b := &Bench{Accounts: state, profiles: []accounts.Profile{
		{ID: "saved", Provider: "codex", Managed: true},
		{ID: "ready", Provider: "codex"},
	}}
	observe := func(id string, used float64, reset int64) {
		t.Helper()
		if err := state.Observe(id, agent.AccountObservation{State: "available", Windows: []agent.UsageWindow{{Name: "codex:primary", UsedPercent: used, ResetAt: reset}}}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want string) {
		t.Helper()
		got, ok := b.reviewerReady("codex", "")
		if got.ID != want || ok != (want != "") {
			t.Fatalf("picked %q, want %q", got.ID, want)
		}
	}
	now := time.Now().Unix()
	observe("ready", 0, now+3600)
	check("ready")
	observe("saved", 100, now-60)
	check("ready")
	observe("saved", 100, now+3600)
	check("ready")
	observe("ready", 100, now+3600)
	check("")
}
