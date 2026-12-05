package engine

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

// Saving the snapshot (a database write synced to disk) never holds the
// conversation's lock: reading its state (Snapshot, which Info and every
// view call) answers while a save is stuck, and the save lands afterwards.
func TestASlowSnapshotSaveDoesNotBlockReadingTheState(t *testing.T) {
	e, native, st, _ := durableEngine(t)
	release := make(chan struct{})
	entered := make(chan struct{}, 16)
	e.mu.Lock()
	capture := e.capture
	e.capture = func(s Snapshot, settings json.RawMessage) error {
		entered <- struct{}{}
		<-release
		return capture(s, settings)
	}
	e.mu.Unlock()
	native.Events <- agent.Event{Type: "turn_started", Cursor: 1}
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the snapshot was never saved after the event")
	}
	read := make(chan Snapshot, 1)
	go func() { read <- e.Snapshot() }()
	select {
	case s := <-read:
		if !s.Busy {
			t.Fatalf("the state read during the save: %+v", s)
		}
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("reading the state waited for the snapshot to reach the disk")
	}
	close(release)
	if saved := persisted(e, st); !saved.Busy {
		t.Fatalf("the snapshot was not saved after the slow write: %+v", saved)
	}
}
