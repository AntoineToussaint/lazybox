package journal

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// write makes a journal of the values at a new path and returns the path.
func write(t *testing.T, values ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "events")
	j, err := Open(path, 8<<20)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range values {
		if _, err = j.Append(value); err != nil {
			t.Fatal(err)
		}
	}
	if err = j.Dispose(); err != nil {
		t.Fatal(err)
	}
	return path
}

func text(t *testing.T, r Record) string {
	t.Helper()
	var s string
	if err := json.Unmarshal(r.Value, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

// The ends of a journal are read without what lies between them: the cost of
// learning how a large journal ended does not grow with it.
func TestEndsReadsTheFirstAndLastRecordsButNotTheMiddle(t *testing.T) {
	big := strings.Repeat("x", 64<<10)
	path := write(t, "first", big, big, big, "before-last", "last")
	_, before := Usage()
	var seen []string
	first, ok, err := Ends(path, 1<<20, func(r Record) bool {
		seen = append(seen, text(t, r))
		return len(seen) < 2
	})
	if err != nil || !ok {
		t.Fatalf("ends not read: %v %v", ok, err)
	}
	if text(t, first) != "first" || first.Sequence != 1 || strings.Join(seen, ",") != "last,before-last" {
		t.Fatalf("first %q, last backwards %v", first.Value, seen)
	}
	if _, after := Usage(); after-before > 2*endsChunk {
		t.Fatalf("read %d bytes of a journal of three 64 KiB records for its ends", after-before)
	}
}

func TestEndsOfAShortJournalReachTheFirstRecordFromTheEnd(t *testing.T) {
	path := write(t, "only")
	visited := 0
	first, ok, err := Ends(path, 1<<20, func(r Record) bool { visited++; return true })
	if err != nil || !ok || visited != 1 || text(t, first) != "only" {
		t.Fatalf("%q %v %v after %d", first.Value, ok, err, visited)
	}
	path = write(t, "a", "b", "c")
	var seen []string
	first, ok, err = Ends(path, 1<<20, func(r Record) bool { seen = append(seen, text(t, r)); return true })
	if err != nil || !ok || text(t, first) != "a" || strings.Join(seen, "") != "cba" {
		t.Fatalf("%q %v %v %v", first.Value, seen, ok, err)
	}
}

// A last record larger than the first read is read by reading further back,
// up to the bound the caller gave.
func TestEndsGrowsToALargeLastRecordWithinItsBound(t *testing.T) {
	large := strings.Repeat("y", 40<<10)
	path := write(t, "first", strings.Repeat("x", 64<<10), large)
	var last string
	first, ok, err := Ends(path, 1<<20, func(r Record) bool { last = text(t, r); return false })
	if err != nil || !ok || last != large || text(t, first) != "first" {
		t.Fatalf("large last record not read: %v %v", ok, err)
	}
	if _, ok, err = Ends(path, 8<<10, func(Record) bool { return false }); ok || err != nil {
		t.Fatalf("read past its bound: %v %v", ok, err)
	}
}

// Whatever Ends cannot vouch for it refuses, so its caller opens the journal
// and gets that answer instead.
func TestEndsRefusesAJournalWhoseEndsDoNotRead(t *testing.T) {
	never := func(Record) bool { return false }
	if _, _, err := Ends(filepath.Join(t.TempDir(), "missing"), 1<<20, never); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a missing journal:", err)
	}
	empty := filepath.Join(t.TempDir(), "empty")
	if err := os.WriteFile(empty, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := Ends(empty, 1<<20, never); ok || err != nil {
		t.Fatal("an empty journal has ends", ok, err)
	}
	rewrite := func(change func(string) string) string {
		path := write(t, "a", "b", "c")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, []byte(change(string(data))), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	for name, change := range map[string]func(string) string{
		"torn last record":      func(s string) string { return s[:len(s)-5] },
		"unreadable last":       func(s string) string { return s[:len(s)-3] + "]]\n" },
		"last out of sequence":  func(s string) string { return strings.Replace(s, `"sequence":2`, `"sequence":7`, 1) },
		"first out of sequence": func(s string) string { return strings.Replace(s, `"sequence":1`, `"sequence":4`, 1) },
		"unreadable first":      func(s string) string { return "{" + s },
	} {
		if _, ok, err := Ends(rewrite(change), 1<<20, func(Record) bool { return true }); ok || err != nil {
			t.Fatalf("%s: %v %v", name, ok, err)
		}
	}
}

// Each sees every record once as the journal opens, and its error fails the
// open without leaving the file open.
func TestEachSeesEveryRecordAsTheJournalOpens(t *testing.T) {
	path := write(t, "a", "b", "c")
	open, _ := Usage()
	var seen []string
	j, err := OpenExisting(path, 8<<20, Each(func(r Record) error { seen = append(seen, text(t, r)); return nil }))
	if err != nil || strings.Join(seen, "") != "abc" || j.Count() != 3 {
		t.Fatalf("%v %v", seen, err)
	}
	if now, _ := Usage(); now != open+1 {
		t.Fatalf("an open journal counts %d files, want %d", now, open+1)
	}
	if err = j.Dispose(); err != nil {
		t.Fatal(err)
	}
	_ = j.Dispose()
	if now, _ := Usage(); now != open {
		t.Fatalf("a disposed journal counts %d files, want %d", now, open)
	}
	refused := errors.New("refused")
	if _, err = OpenExisting(path, 8<<20, Each(func(r Record) error {
		if r.Sequence == 2 {
			return refused
		}
		return nil
	})); !errors.Is(err, refused) {
		t.Fatal("the visitor's error did not fail the open:", err)
	}
	if now, _ := Usage(); now != open {
		t.Fatalf("a refused open left %d files open, want %d", now, open)
	}
}
