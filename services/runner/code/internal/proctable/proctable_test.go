package proctable

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"
)

// The test binary waits as a child the test can read: a system program would
// not do, macOS hides a protected binary's environment.
func init() {
	if os.Getenv("PROCTABLE_FIXTURE") == "marker" {
		time.Sleep(30 * time.Second)
		os.Exit(0)
	}
}

func TestReadsThisUsersProcesses(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(self)
	cmd.Env = append(os.Environ(), "PROCTABLE_FIXTURE=marker")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	pid := cmd.Process.Pid
	if members, err := Group(pid); err != nil || !slices.Contains(members, pid) {
		t.Fatalf("group %d: %v %v", pid, members, err)
	}
	if parent, err := Parent(pid); err != nil || parent != os.Getpid() {
		t.Fatalf("parent %d: %v", parent, err)
	}
	if path, err := Executable(pid); err != nil || filepath.Base(path) != filepath.Base(self) {
		t.Fatalf("executable %q: %v", path, err)
	}
	// Read once the child has exec'd: before, it still has this one's.
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		env, err := Environ(pid)
		if err == nil && slices.Contains(env, "PROCTABLE_FIXTURE=marker") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("environment (%d entries): %v", len(env), err)
		}
	}
	if load, err := Load(); err != nil || load[0] < 0 || load[2] < 0 {
		t.Fatalf("load %v: %v", load, err)
	}
}
