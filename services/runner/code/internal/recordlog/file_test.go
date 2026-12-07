package recordlog

import (
	"os"
	"path/filepath"
	"testing"
)

// When a failed append cannot be cut back off, the bytes it left may hold
// whole lines nobody acknowledged: the log must refuse every later append
// rather than write after them.
func TestLogRefusesWritesAfterAFailedWriteCannotBeUndone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.jsonl")
	l, _, err := Open[int](path, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	event := 1
	if err = l.Append(event); err != nil {
		t.Fatal(err)
	}
	writable := l.f
	// A read-only handle fails both the write and the truncate that would
	// undo it.
	readOnly, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	l.f = readOnly
	event = 2
	if err = l.Append(event); err == nil {
		t.Fatal("append through a read-only handle succeeded")
	}
	_ = readOnly.Close()
	l.f = writable
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	event = 3
	if err = l.Append(event); err == nil {
		t.Fatal("a log that could not be repaired accepted another append")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(before) {
		t.Fatalf("log changed after it was marked broken: %q, %v", after, err)
	}
	// A rewrite replaces every byte, so the log is usable again.
	if err = l.Rewrite([]int{event}); err != nil {
		t.Fatal(err)
	}
	event = 4
	if err = l.Append(event); err != nil {
		t.Fatal(err)
	}
}

// A decision and its intent occupy a single line even when the payload is
// multiline. Every possible torn prefix must replay only the previous decision.
func TestReplayDropsWholeTornDecision(t *testing.T) {
	type decision struct {
		Slot   int    `json:"slot"`
		Intent string `json:"intent"`
	}
	path := filepath.Join(t.TempDir(), "decisions.jsonl")
	first := decision{1, "hold"}
	next := decision{2, "wake\nwith a report"}
	log, _, err := Open[decision](path, 1024)
	if err != nil {
		t.Fatal(err)
	}
	if err := log.Append(first); err != nil {
		t.Fatal(err)
	}
	start := log.Size()
	if err := log.Append(next); err != nil {
		t.Fatal(err)
	}
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for end := start; end <= int64(len(data)); end++ {
		if err := os.WriteFile(path, data[:end], 0600); err != nil {
			t.Fatal(err)
		}
		reopened, got, err := Open[decision](path, 1024)
		if err != nil {
			t.Fatal(err)
		}
		size := reopened.Size()
		if err := reopened.Close(); err != nil {
			t.Fatal(err)
		}
		if end == int64(len(data)) {
			if len(got) != 2 || got[0] != first || got[1] != next || size != end {
				t.Fatalf("complete decisions: %+v, size %d", got, size)
			}
		} else if len(got) != 1 || got[0] != first || size != start {
			t.Fatalf("torn at %d: %+v, size %d", end, got, size)
		}
	}
}

func TestFirstAppendWaitsForDurableFileName(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "records")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	log, _, err := Open[string](filepath.Join(dir, "new.jsonl"), 1024)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = log.Close() })
	// The open descriptor remains writable, but its parent cannot be synced.
	moved := filepath.Join(root, "moved")
	if err := os.Rename(dir, moved); err != nil {
		t.Fatal(err)
	}
	if err := log.Append("start"); err == nil || log.Size() != 0 {
		t.Fatalf("append before directory sync: size %d, error %v", log.Size(), err)
	}
	if err := os.Rename(moved, dir); err != nil {
		t.Fatal(err)
	}
	if err := log.Append("start"); err != nil {
		t.Fatal(err)
	}
}
