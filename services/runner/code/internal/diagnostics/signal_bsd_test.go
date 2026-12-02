//go:build darwin || freebsd || netbsd || openbsd || dragonfly

package diagnostics

import (
	"os"
	"syscall"
	"testing"
	"time"
)

func TestAStatusRequestWritesADumpAndTheProcessKeepsRunning(t *testing.T) {
	dir := t.TempDir()
	Watch(t.Context(), dir)
	if err := syscall.Kill(os.Getpid(), syscall.SIGINFO); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if entries, _ := os.ReadDir(dir); len(entries) == 1 {
			return
		}
	}
	t.Fatal("no dump was written for the status request")
}
