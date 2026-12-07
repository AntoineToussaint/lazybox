package runner

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
)

// Each Claude subscription's claude.ai connectors are listed by its own
// Claude Code and kept; a subscription that cannot be listed keeps its last
// list with the reason. A switch names what it loses only while connectors
// are on in Lazybox.
func TestConnectorsAreListedPerSubscriptionAndCompared(t *testing.T) {
	state := t.TempDir()
	b, err := New(Config{State: state})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	b.profileMu.Lock()
	b.profiles = append(b.profiles,
		accounts.Profile{ID: "claude-work", Label: "Work", Provider: "claude", Isolation: "environment"},
		accounts.Profile{ID: "claude-home", Provider: "claude", Isolation: "environment"})
	b.profileMu.Unlock()
	fail := false
	b.connectors.list = func(_ context.Context, _ *Bench, p accounts.Profile) ([]string, error) {
		switch p.ID {
		case "claude-work":
			if fail {
				return nil, errors.New("offline")
			}
			return []string{"Slack", "Gmail"}, nil
		case "claude-home":
			return []string{"Gmail"}, nil
		}
		return nil, nil
	}
	if err = b.RefreshMCPConnectors(context.Background()); err != nil {
		t.Fatal(err)
	}
	byID := map[string]ConnectorAccount{}
	for _, a := range b.MCPConnectorAccounts() {
		byID[a.ProfileID] = a
	}
	if w := byID["claude-work"]; w.Label != "Work" || !slices.Equal(w.Connectors, []string{"Gmail", "Slack"}) || w.ListedAt.IsZero() {
		t.Fatalf("work %+v", w)
	}
	if h := byID["claude-home"]; h.Label != "claude-home" || !slices.Equal(h.Connectors, []string{"Gmail"}) {
		t.Fatalf("home %+v", h)
	}
	if _, ok := byID["codex-default"]; ok {
		t.Fatal("a Codex subscription is listed")
	}
	if got := b.MissingConnectors("claude-work", "claude-home"); got != nil {
		t.Fatalf("with connectors off, a switch loses %v", got)
	}
	prefs := b.Preferences.Snapshot()
	prefs.ClaudeAIConnectors = true
	if err = b.Preferences.Save(prefs); err != nil {
		t.Fatal(err)
	}
	if got := b.MissingConnectors("claude-work", "claude-home"); !slices.Equal(got, []string{"Slack"}) {
		t.Fatalf("work → home loses %v", got)
	}
	if got := b.MissingConnectors("claude-home", "claude-work"); len(got) != 0 {
		t.Fatalf("home → work loses %v", got)
	}
	if got := b.MissingConnectors("claude-work", "claude-never"); got != nil {
		t.Fatalf("a subscription never listed is assumed to lose %v", got)
	}
	// Kept across a restart; a failed listing keeps the last one.
	fail = true
	if err = b.RefreshMCPConnectors(context.Background()); err != nil {
		t.Fatal(err)
	}
	reopened := openConnectorListings(b.connectors.path)
	w := reopened.byID["claude-work"]
	if !slices.Equal(w.Connectors, []string{"Gmail", "Slack"}) || !strings.Contains(w.Error, "offline") {
		t.Fatalf("after a failed listing %+v", w)
	}
}
