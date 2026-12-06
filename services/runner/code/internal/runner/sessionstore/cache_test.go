package sessionstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/engine"
)

// Every window asks for every conversation's record each few seconds: a
// record nothing wrote since is served without a query, and every write that
// shapes it (its state, its title, a mark, a successor, a deletion) is seen
// by the next read. A write to another conversation keeps it cached.
func TestRecordsAreServedFromCacheUntilSomethingShapingThemIsWritten(t *testing.T) {
	ctx := context.Background()
	s, err := OpenSQLite(filepath.Join(t.TempDir(), "sessions.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	for _, r := range []Record{{ID: "a1", ConversationID: "a1"}, {ID: "b1", ConversationID: "b1"}} {
		if err := s.Create(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	queries := func() uint64 { s.records.mu.Lock(); defer s.records.mu.Unlock(); return s.records.queries }
	get := func(want string) Record {
		t.Helper()
		r, err := s.Get(ctx, "a1")
		if err != nil {
			t.Fatal(err)
		}
		if want != "" && r.DisplayTitle != want {
			t.Fatalf("title %q, want %q", r.DisplayTitle, want)
		}
		return r
	}
	cached := func(step string, read func()) {
		t.Helper()
		before := queries()
		read()
		if queries() != before {
			t.Fatalf("%s: read the database for a record nothing wrote", step)
		}
	}
	fresh := func(step string, read func()) {
		t.Helper()
		before := queries()
		read()
		if queries() == before {
			t.Fatalf("%s: served a record a write had changed", step)
		}
	}

	get("")
	cached("a second read", func() { get("") })
	// A copy each time: one reader's change is never another's.
	r := get("")
	r.Cwd = "changed by a reader"
	if get("").Cwd == "changed by a reader" {
		t.Fatal("readers share the cached record")
	}

	if err := s.SaveState(ctx, "b1", engine.Snapshot{Title: "other"}, nil); err != nil {
		t.Fatal(err)
	}
	cached("another conversation's state", func() { get("") })

	if err := s.SaveState(ctx, "a1", engine.Snapshot{Title: "Fix the parser"}, nil); err != nil {
		t.Fatal(err)
	}
	fresh("its own state", func() { get("Fix the parser") })
	if err := s.Rename(ctx, "a1", "Parser"); err != nil {
		t.Fatal(err)
	}
	fresh("a rename", func() { get("Parser") })
	if err := s.Pin(ctx, "a1", true); err != nil {
		t.Fatal(err)
	}
	fresh("a pin", func() {
		if get("").PinnedAt == 0 {
			t.Fatal("the pin is not read")
		}
	})
	if err := s.Amend(ctx, "a1", func(r *Record) { r.Cwd = "/work" }); err != nil {
		t.Fatal(err)
	}
	fresh("an amendment", func() {
		if get("").Cwd != "/work" {
			t.Fatal("the amendment is not read")
		}
	})

	// No successor yet: that answer is cached too, until one is created.
	if _, err := s.Successor(ctx, "a1"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	cached("no successor", func() { _, _ = s.Successor(ctx, "a1") })
	if err := s.Create(ctx, Record{ID: "a2", ConversationID: "a1", Previous: "a1"}); err != nil {
		t.Fatal(err)
	}
	fresh("a new successor", func() {
		if next, err := s.Successor(ctx, "a1"); err != nil || next.ID != "a2" {
			t.Fatalf("successor: %+v %v", next, err)
		}
	})

	if _, err := s.Delete(ctx, "a1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, "a1"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a deleted record is still served: %v", err)
	}
}
