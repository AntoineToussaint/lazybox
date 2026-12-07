package ownerlock

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestOneOwnerAtATimeAndReleaseIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.lock")
	first, err := Acquire(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Acquire(path); !errors.Is(err, ErrHeld) {
		t.Fatalf("a second owner: %v", err)
	}
	if err = first.Release(); err != nil {
		t.Fatal(err)
	}
	if err = first.Release(); err != nil {
		t.Fatalf("a second release: %v", err)
	}
	again, err := Acquire(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = again.Release()
}

// A forked child holds a duplicate of the descriptor until it executes;
// released ownership must not wait for it.
func TestReleaseEndsOwnershipDespiteADuplicatedDescriptor(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.lock")
	first, err := Acquire(path)
	if err != nil {
		t.Fatal(err)
	}
	dup, err := syscall.Dup(int(first.File().Fd()))
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(dup)
	if err = first.Release(); err != nil {
		t.Fatal(err)
	}
	next, err := Acquire(path)
	if err != nil {
		t.Fatalf("released ownership still held through a duplicate: %v", err)
	}
	_ = next.Release()
}

func TestAcquireExistingNeverCreates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "absent.lock")
	if _, err := AcquireExisting(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("absent lock: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("AcquireExisting created the lock file")
	}
}
