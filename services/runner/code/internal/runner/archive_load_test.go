package runner

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/sessionstore"
)

// slowRecords is a history whose records take as long as the test says.
type slowRecords struct {
	sessionstore.Store
	release chan struct{}
	loads   atomic.Int32
}

func (s *slowRecords) Get(ctx context.Context, id string) (sessionstore.Record, error) {
	s.loads.Add(1)
	<-s.release
	return s.Store.Get(ctx, id)
}

// Reading an ended conversation's record and journal happens outside the
// Runner's lock: while one is slow to load, the Runner still lists its
// conversations (Info), and readers of the same one share a single load.
func TestASlowConversationLoadDoesNotHoldTheRunner(t *testing.T) {
	state := t.TempDir()
	records, err := sessionstore.OpenSQLite(filepath.Join(state, "sessions.db"))
	if err != nil {
		t.Fatal(err)
	}
	slow := &slowRecords{Store: records, release: make(chan struct{})}
	b, err := New(Config{State: state, OutputFallbackRoot: t.TempDir(), SessionStore: slow})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close() })
	done := make(chan error, 2)
	for range 2 {
		go func() { _, err := b.Get("ended-conversation"); done <- err }()
	}
	for end := time.Now().Add(5 * time.Second); slow.loads.Load() == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the load never began")
		}
	}
	// The second reader joins the load before it is released: otherwise it
	// could arrive after a failed load ended and start one of its own.
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		b.mu.Lock()
		load := b.loading["ended-conversation"]
		joined := load != nil && load.joined == 1
		b.mu.Unlock()
		if joined {
			break
		}
		if time.Now().After(end) {
			close(slow.release)
			t.Fatal("the second reader never joined the load")
		}
	}
	listed := make(chan struct{})
	go func() { b.List(); close(listed) }()
	select {
	case <-listed:
	case <-time.After(2 * time.Second):
		close(slow.release)
		t.Fatal("listing the conversations waited for a slow conversation load")
	}
	close(slow.release)
	for range 2 {
		<-done
	}
	if n := slow.loads.Load(); n != 1 {
		t.Fatalf("%d loads of one conversation read at once", n)
	}
}
