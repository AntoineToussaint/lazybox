package diagnostics

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// The reason a slow Runner is slow is what its goroutines wait on: a dump
// names each one's wait and the code that holds it there.
func TestDumpNamesWhatAGoroutineWaitsOn(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "diagnostics")
	var held sync.Mutex
	held.Lock()
	started, done := make(chan struct{}), make(chan struct{})
	go func() {
		close(started)
		waitsForTheLock(&held)
		close(done)
	}()
	<-started
	var text string
	for range 200 { // The goroutine parks on the lock a moment after it starts.
		path, err := Dump(dir)
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if text = string(data); strings.Contains(text, "sync.Mutex.Lock") && strings.Contains(text, "waitsForTheLock") {
			break
		}
	}
	held.Unlock()
	<-done
	if !strings.Contains(text, "waitsForTheLock") || !strings.Contains(text, "sync.Mutex.Lock") {
		t.Fatalf("the dump does not show the goroutine waiting on its lock:\n%s", text)
	}
	info, err := os.Stat(dir)
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("diagnostics directory: %v %v", info, err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) == 0 || len(entries) > kept {
		t.Fatalf("%d dumps kept, want 1 to %d", len(entries), kept)
	}
	for _, e := range entries {
		if file, _ := e.Info(); file.Mode().Perm() != 0o600 {
			t.Fatalf("%s is readable by others: %v", e.Name(), file.Mode())
		}
	}
}

//go:noinline
func waitsForTheLock(m *sync.Mutex) {
	m.Lock()
	m.Unlock()
}
