package rotation

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

// Switching by itself keeps the conversation's claude.ai connectors when a
// subscription has them all, before the pool's order; when none has, the
// switch names what the conversation lost.
func TestAutomaticSwitchPrefersASubscriptionWithTheSameConnectors(t *testing.T) {
	state, err := accounts.OpenState(filepath.Join(t.TempDir(), "availability.json"))
	if err != nil {
		t.Fatal(err)
	}
	connectors := map[string][]string{"a": {"Gmail", "Slack"}, "b": {"Gmail"}, "c": {"Gmail", "Slack"}, "d": {}}
	missing := func(from, to string) []string {
		var out []string
		for _, n := range connectors[from] {
			if !slices.Contains(connectors[to], n) {
				out = append(out, n)
			}
		}
		return out
	}
	native := nativeAdapter{opened: make(chan *nativeSession, 8)}
	adapter := Adapter{Native: native, Profiles: []accounts.Profile{{ID: "a", Provider: "claude", Isolation: "environment"}, {ID: "b", Provider: "claude", Isolation: "environment"}, {ID: "c", Provider: "claude", Isolation: "environment"}, {ID: "d", Provider: "claude", Isolation: "environment"}},
		Eligible: []string{"a", "b", "c", "d"}, State: state, Switching: always, Missing: missing,
		Resolve: func(p accounts.Profile, o agent.Open) (agent.Open, error) { return o, nil }}
	s, err := adapter.Open(context.Background(), agent.Open{ID: "stable", Profile: "a", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	first := <-native.opened
	first.Events <- agent.Event{Type: "failure", Account: &agent.AccountObservation{State: "exhausted"}}
	changed := receive(t, s, "profile_changed")
	if changed.Text != "c" {
		t.Fatalf("switched to %q, want c, which has every connector of a", changed.Text)
	}
	var data map[string]any
	if json.Unmarshal(changed.Data, &data) != nil || data["missingConnectors"] != nil {
		t.Fatalf("a switch that lost nothing says %s", changed.Data)
	}
	// From c, b and d both lose Slack; b goes first in the pool and loses less.
	second := <-native.opened
	second.Events <- agent.Event{Type: "failure", Account: &agent.AccountObservation{State: "exhausted"}}
	changed = receive(t, s, "profile_changed")
	if changed.Text != "b" || json.Unmarshal(changed.Data, &data) != nil {
		t.Fatalf("switched to %q (%s)", changed.Text, changed.Data)
	}
	if lost, _ := data["missingConnectors"].([]any); len(lost) != 1 || lost[0] != "Slack" || data["from"] != "c" {
		t.Fatalf("the switch says %s", changed.Data)
	}
}
