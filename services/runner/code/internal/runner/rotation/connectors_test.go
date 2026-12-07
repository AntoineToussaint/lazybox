package rotation

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

// connectorFixture opens a conversation on a whose subscriptions have the
// claude.ai connectors listed (an absent key: never listed).
func connectorFixture(t *testing.T, listed map[string][]string) (agent.Session, nativeAdapter) {
	t.Helper()
	state, err := accounts.OpenState(filepath.Join(t.TempDir(), "availability.json"))
	if err != nil {
		t.Fatal(err)
	}
	missing := func(from, to string) ([]string, bool) {
		next, ok := listed[to]
		if !ok {
			return nil, false
		}
		var out []string
		for _, n := range listed[from] {
			if !slices.Contains(next, n) {
				out = append(out, n)
			}
		}
		return out, true
	}
	native := nativeAdapter{opened: make(chan *nativeSession, 8)}
	adapter := Adapter{Native: native, Profiles: []accounts.Profile{{ID: "a", Provider: "claude", Isolation: "environment"}, {ID: "b", Label: "Personal", Provider: "claude", Isolation: "environment"}, {ID: "c", Provider: "claude", Isolation: "environment"}, {ID: "d", Provider: "claude", Isolation: "environment"}},
		Eligible: []string{"a", "b", "c", "d"}, State: state, Switching: always, Missing: missing,
		Resolve: func(p accounts.Profile, o agent.Open) (agent.Open, error) { return o, nil }}
	s, err := adapter.Open(context.Background(), agent.Open{ID: "stable", Profile: "a", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, native
}

// Switching by itself goes only to a subscription known to keep every
// connector: before one that loses some and before one never listed, even
// when they come first in the pool.
func TestAutomaticSwitchGoesOnlyToAKnownMatch(t *testing.T) {
	s, native := connectorFixture(t, map[string][]string{"a": {"Gmail", "Slack"}, "b": {"Gmail"}, "d": {"Gmail", "Slack"}})
	first := <-native.opened
	first.Events <- agent.Event{Type: "failure", Account: &agent.AccountObservation{State: "exhausted"}}
	changed := receive(t, s, "profile_changed")
	var data map[string]any
	if changed.Text != "d" || json.Unmarshal(changed.Data, &data) != nil || data["missingConnectors"] != nil || data["connectorsUnknown"] != nil {
		t.Fatalf("switched to %q (%s), want d, the one known to keep Slack", changed.Text, changed.Data)
	}
}

// When no subscription with capacity is known to keep the connectors, the
// conversation does not switch by itself: the running attempt stays, and
// the failure says what each would lose, before anything stopped.
func TestNoKnownMatchHoldsTheSwitchAndSaysWhy(t *testing.T) {
	s, native := connectorFixture(t, map[string][]string{"a": {"Gmail", "Slack"}, "b": {"Gmail"}})
	first := <-native.opened
	first.Events <- agent.Event{Type: "failure", Account: &agent.AccountObservation{State: "exhausted"}}
	failure := receive(t, s, "failure")
	for failure.Text == "" {
		failure = receive(t, s, "failure")
	}
	if !strings.Contains(failure.Text, "Personal lacks Slack") || !strings.Contains(failure.Text, "c has not listed") || !strings.Contains(failure.Text, "did not switch by itself") {
		t.Fatalf("the hold says %q", failure.Text)
	}
	if first.closed.Load() {
		t.Fatal("the running attempt was stopped before the switch was decided")
	}
	select {
	case p := <-native.opened:
		t.Fatalf("started %s anyway", p.Open.Profile)
	default:
	}
}

// A switch the person asks for goes where they chose, and says what it lost.
func TestARequestedSwitchNamesWhatItLost(t *testing.T) {
	s, native := connectorFixture(t, map[string][]string{"a": {"Gmail", "Slack"}, "b": {"Gmail"}})
	<-native.opened
	switcher := s.(agent.ProfileSwitcher)
	if err := switcher.SwitchProfile("b", false, false); err != nil {
		t.Fatal(err)
	}
	changed := receive(t, s, "profile_changed")
	var data map[string]any
	if changed.Text != "b" || json.Unmarshal(changed.Data, &data) != nil {
		t.Fatalf("switched to %q (%s)", changed.Text, changed.Data)
	}
	if lost, _ := data["missingConnectors"].([]any); len(lost) != 1 || lost[0] != "Slack" {
		t.Fatalf("the switch says %s", changed.Data)
	}
	if err := switcher.SwitchProfile("c", false, false); err != nil {
		t.Fatal(err)
	}
	if changed = receive(t, s, "profile_changed"); json.Unmarshal(changed.Data, &data) != nil || data["connectorsUnknown"] != true {
		t.Fatalf("a switch to a subscription never listed says %s", changed.Data)
	}
}
