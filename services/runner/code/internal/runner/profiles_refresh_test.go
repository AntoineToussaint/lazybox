package runner

import (
	"os"
	"path/filepath"
	"testing"
)

// Info refreshes the profiles on every poll: an unchanged profiles file is
// not read again (one stat), and a changed one is.
func TestRefreshProfilesReadsOnlyAChangedFile(t *testing.T) {
	state := t.TempDir()
	b, err := New(Config{State: state, OutputFallbackRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close() })
	path := b.profilesPath()
	if err = os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	has := func(id string) bool {
		for _, p := range b.Profiles() {
			if p.ID == id {
				return true
			}
		}
		return false
	}
	write(`[{"id":"codex-one","provider":"codex","label":"One","isolation":"environment"}]`)
	if err = b.RefreshProfiles(); err != nil || !has("codex-one") {
		t.Fatalf("a new profiles file was not read: %v", err)
	}
	// Unreadable but unchanged: a refresh does not read it again.
	if err = os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	if err = b.RefreshProfiles(); err != nil {
		t.Fatalf("an unchanged profiles file was read again: %v", err)
	}
	if err = os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	write(`[{"id":"codex-one","provider":"codex","label":"One","isolation":"environment"},{"id":"codex-two","provider":"codex","label":"Two","isolation":"environment"}]`)
	if err = b.RefreshProfiles(); err != nil || !has("codex-two") {
		t.Fatalf("a changed profiles file was not read: %v", err)
	}
}
