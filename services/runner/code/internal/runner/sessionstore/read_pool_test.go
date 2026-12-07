package sessionstore

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

// Reading a record never queues behind a write: a write transaction under
// way (a snapshot being saved, synced to disk) leaves records and the
// conversation list readable, and a committed write is read at once.
func TestReadsDoNotQueueBehindAWrite(t *testing.T) {
	s, err := OpenSQLite(filepath.Join(t.TempDir(), "sessions.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()
	if err = s.Create(ctx, Record{ID: "attempt", ConversationID: "conversation", Provider: "codex"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Get(ctx, "attempt"); err != nil {
		t.Fatalf("a committed write is not read at once: %v", err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback() })
	if _, err = tx.ExecContext(ctx, `UPDATE metadata SET value=value WHERE key='runner_id'`); err != nil {
		t.Fatal(err)
	}
	read, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if _, err = s.Get(read, "attempt"); err != nil {
		t.Fatalf("a record read waited for a write under way: %v", err)
	}
	if listed, err := s.List(read, 10, 0); err != nil || len(listed) != 1 {
		t.Fatalf("the list waited for a write under way: %v %v", listed, err)
	}
}
