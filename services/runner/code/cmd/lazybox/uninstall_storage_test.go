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
	for _, dir := range []string{config, filepath.Join(data, "Lazybox", "state"), filepath.Join(scratch, "lazybox", "feature"), filepath.Join(scratch, "lazybox", ".lazybox-collections")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(config, installation.StorageFile), []byte(`{"version":1,"app":"`+data+`","workspaces":"`+scratch+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// The folders named hold other things too: only Lazybox's own child goes.
	for _, other := range []string{filepath.Join(data, "notes.txt"), filepath.Join(scratch, "photos.zip")} {
		if err := os.WriteFile(other, []byte("not Lazybox's"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	paths, err := installation.PathsFor("darwin", func(name string) string { return map[string]string{"HOME": home}[name] })
	if err != nil {
		t.Fatal(err)
	}
	plan := uninstallPlan(installation.Installer{Paths: paths, Manager: installation.Launchd{}}, true)
	var removed []string
	for _, r := range plan {
		removed = append(removed, r.Path)
		if r.Path == filepath.Join(data, "Lazybox") && strings.Contains(r.Detail, "workspace folder") {
			t.Fatalf("the data folder claims the worktrees it does not hold: %+v", r)
		}
		if r.Path == data || r.Path == scratch || r.Path == home {
			t.Fatalf("a folder the person named would be deleted with everything in it: %+v", r)
		}
		if r.Path == filepath.Join(scratch, "lazybox") && (!r.Data || !strings.Contains(r.Detail, "1 workspace folder")) {
			t.Fatalf("worktrees: %+v", r)
		}
	}
	got := strings.Join(removed, "\n")
	if !strings.Contains(got, filepath.Join(data, "Lazybox")) || !strings.Contains(got, filepath.Join(scratch, "lazybox")) {
		t.Fatalf("removed:\n%s", got)
	}
}

// A data folder that holds nothing Lazybox put there is not deleted, even
// when storage.json names a folder in which one by that name already exists.
func TestUninstallDeletesOnlyAFolderThatHoldsLazyboxsData(t *testing.T) {
	home := t.TempDir()
	config, data := filepath.Join(home, ".config", "lazybox"), filepath.Join(home, "Documents")
	for _, dir := range []string{config, filepath.Join(data, "Lazybox", "drafts")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(config, installation.StorageFile), []byte(`{"version":1,"app":"`+data+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	paths, err := installation.PathsFor("darwin", func(name string) string { return map[string]string{"HOME": home}[name] })
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range uninstallPlan(installation.Installer{Paths: paths, Manager: installation.Launchd{}}, true) {
		if r.Data && (r.Path == data || within(r.Path, filepath.Join(data, "Lazybox", "drafts"))) {
			t.Fatalf("would delete a folder Lazybox did not make: %+v", r)
		}
	}
}
