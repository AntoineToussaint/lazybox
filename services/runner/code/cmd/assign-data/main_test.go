package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/ownerlock"
)

func TestLiveRunnerPreventsBothDirections(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"dev", "working"} {
		state := filepath.Join(root, name, "state")
		if err := os.MkdirAll(state, 0o700); err != nil {
			t.Fatal(err)
		}
		lock, err := ownerlock.Acquire(filepath.Join(state, "runner.lock"))
		if err != nil {
			t.Fatal(err)
		}
		for _, action := range []string{"swap-data", "restore-data"} {
			if err := commit(root, action, os.Getpid()); !errors.Is(err, ownerlock.ErrHeld) {
				t.Fatal(err)
			}
		}
		if err := lock.Release(); err != nil {
			t.Fatal(err)
		}
	}
	if err := commit(root, "swap-data", os.Getpid()); err == nil {
		t.Fatal("missing launcher locks accepted")
	}
	if _, err := os.Stat(filepath.Join(root, "data-assignment")); !os.IsNotExist(err) {
		t.Fatal("assignment changed while locked")
	}
}
