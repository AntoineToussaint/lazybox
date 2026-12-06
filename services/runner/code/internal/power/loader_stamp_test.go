package power

import (
	"os"
	"path/filepath"
	"testing"
)

// The Runner rereads its settings files every second: an unchanged file is
// not read or hashed again (a stat), while one written or replaced (an
// editor's rename) is.
func TestALoaderReadsOnlyAChangedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.yaml")
	reads := 0
	l := newLoader(path, func(data []byte) (string, []Issue, error) { reads++; return string(data), nil, nil })
	if err := os.WriteFile(path, []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !l.reload() || reads != 1 {
		t.Fatal("the first read was not loaded")
	}
	for range 5 {
		if l.reload() {
			t.Fatal("an unchanged file reloaded")
		}
	}
	// Unreadable but unchanged: it is not read again.
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	if l.reload() || l.state.Err != "" {
		t.Fatalf("an unchanged file was read again: %q", l.state.Err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	// Replaced the way editors save: a new file renamed over it.
	next := path + ".tmp"
	if err := os.WriteFile(next, []byte("two"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(next, path); err != nil {
		t.Fatal(err)
	}
	if !l.reload() || l.state.Value != "two" {
		t.Fatalf("a replaced file was not read: %+v", l.state)
	}
	if err := os.WriteFile(path, []byte("three, longer"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !l.reload() || l.state.Value != "three, longer" {
		t.Fatalf("a written file was not read: %+v", l.state)
	}
}
