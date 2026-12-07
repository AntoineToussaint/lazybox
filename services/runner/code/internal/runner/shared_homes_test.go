package runner

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
)

// A Claude agent on a subscription Lazybox keeps is pointed at the memory
// every such subscription shares, and its subscription's own skills are
// shared before it starts. The person's own sign-in and Codex keep their
// memory where it is.
func TestSubscriptionAgentsShareMemoryAndSkills(t *testing.T) {
	state := t.TempDir()
	b := &Bench{Config: Config{SubscriptionState: state}}
	cwd := t.TempDir()
	saved := accounts.Profile{ID: "claude-a", Provider: "claude", Isolation: "environment", Home: filepath.Join(state, "accounts", "claude-a", "claude")}
	want := filepath.Join(accounts.SharedStore(state), "claude", "projects")
	if got := b.memoryDirectory(saved, cwd); filepath.Dir(filepath.Dir(got)) != want {
		t.Fatalf("memory directory %q, want one under %q", got, want)
	}
	for _, p := range []accounts.Profile{{ID: "claude-default", Provider: "claude"}, {ID: "codex-a", Provider: "codex", Isolation: "environment", Home: filepath.Join(state, "codex")}} {
		if got := b.memoryDirectory(p, cwd); got != "" {
			t.Fatalf("%s: %q", p.ID, got)
		}
	}
	if err := os.MkdirAll(filepath.Join(saved.Home, "skills", "deploy"), 0700); err != nil {
		t.Fatal(err)
	}
	b.shareSubscription(saved)
	if target, err := os.Readlink(filepath.Join(saved.Home, "skills", "deploy")); err != nil || target != filepath.Join(accounts.SharedStore(state), "skills", "deploy") {
		t.Fatalf("skill not shared: %q %v", target, err)
	}
	if got := (&Bench{}).memoryDirectory(saved, cwd); got != "" {
		t.Fatalf("no subscription state: %q", got)
	}
}
