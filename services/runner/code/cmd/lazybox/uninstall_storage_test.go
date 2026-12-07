package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/installation"
)

// Worktrees storage.json keeps outside the data folder are removed with the
// data, on their own line: before, the plan said they were deleted with the
// data folder and left them behind.
func TestUninstallRemovesWorktreesKeptOutsideTheData(t *testing.T) {
	home := t.TempDir()
	config := filepath.Join(home, ".config", "lazybox")
	data, scratch := filepath.Join(home, "data"), filepath.Join(home, "scratch")
	for _, dir := range []string{config, filepath.Join(data, "state"), filepath.Join(scratch, "lazybox", "feature")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(config, installation.StorageFile), []byte(`{"version":1,"app":"`+data+`","workspaces":"`+scratch+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	paths, err := installation.PathsFor("darwin", func(name string) string { return map[string]string{"HOME": home}[name] })
	if err != nil {
		t.Fatal(err)
	}
	plan := uninstallPlan(installation.Installer{Paths: paths, Manager: installation.Launchd{}}, true)
	var removed []string
	for _, r := range plan {
		removed = append(removed, r.Path)
		if r.Path == data && strings.Contains(r.Detail, "workspace folder") {
			t.Fatalf("the data folder claims the worktrees it does not hold: %+v", r)
		}
		if r.Path == filepath.Join(scratch, "lazybox") && (!r.Data || !strings.Contains(r.Detail, "1 workspace folder")) {
			t.Fatalf("worktrees: %+v", r)
		}
	}
	got := strings.Join(removed, "\n")
	if !strings.Contains(got, data) || !strings.Contains(got, filepath.Join(scratch, "lazybox")) || strings.Contains(got, scratch+"\n") {
		t.Fatalf("removed:\n%s", got)
	}
}
