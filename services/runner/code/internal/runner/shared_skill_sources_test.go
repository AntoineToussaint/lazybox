package runner

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/preferences"
)

// Dev and Working keep independent preferences, but both launch agents from
// the same subscription homes. Personal skills must win even if the Runner
// that installed the team skill has not started another agent yet.
func TestSharedSkillPersonalOverrideAcrossRunners(t *testing.T) {
	root := t.TempDir()
	bench := func() *Bench {
		state := t.TempDir()
		prefs, err := preferences.Open(filepath.Join(state, "runner-settings.json"), nil)
		if err != nil {
			t.Fatal(err)
		}
		return &Bench{Config: Config{State: state, SubscriptionState: root, MCPEnvironment: func(key string) string {
			if key == "HOME" {
				return root
			}
			return ""
		}}, Preferences: prefs}
	}
	dev, working := bench(), bench()
	write := func(dir, body string) {
		dir = filepath.Join(dir, "skills", "plan")
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	team := t.TempDir()
	write(team, "team")
	settings := dev.Preferences.Snapshot()
	settings.SkillSources = []preferences.SkillSource{{Path: team, Skills: []string{"plan"}}}
	if err := dev.Preferences.Save(settings); err != nil {
		t.Fatal(err)
	}
	start := func(b *Bench, provider, want string) {
		t.Helper()
		p := accounts.Profile{ID: provider + "-a", Provider: provider, Isolation: "environment", Home: filepath.Join(root, "accounts", provider)}
		b.shareSubscription(p)
		data, err := os.ReadFile(filepath.Join(p.Home, "skills", "plan", "SKILL.md"))
		if err != nil || string(data) != want {
			t.Fatalf("%s got %q (%v), want %q", provider, data, err, want)
		}
	}
	start(dev, "claude", "team")
	start(working, "codex", "team")
	write(filepath.Join(root, ".claude"), "mine")
	start(working, "codex", "mine")
	start(dev, "claude", "mine")
}
