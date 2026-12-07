package sessionstore

import (
	"path/filepath"
	"syscall"
	"testing"
)

// A child process forked while a Runner owns its state holds a duplicate of
// every descriptor until it executes (and some never do). Closing the
// owner's descriptor alone leaves the lock on the shared file description,
// so the next Runner on the same state was refused: "session state already
// owned by another Runner". Releasing must free the state whatever else
// holds a duplicate.
func TestReleasedOwnershipSurvivesADuplicatedDescriptor(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.db")
	first, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	dup, err := syscall.Dup(first.lockFD())
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(dup)
	if err = first.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := OpenSQLite(path)
	if err != nil {
		t.Fatalf("a duplicated descriptor kept the released state owned: %v", err)
	}
	_ = second.Close()
}

func (s *SQLite) lockFD() int { return int(s.lock.File().Fd()) }
