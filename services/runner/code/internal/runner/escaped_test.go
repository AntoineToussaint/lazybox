package runner

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The test binary stands in for what an agent's command left running: a
// system program would not do, macOS hides a protected binary's environment.
func init() {
	if os.Getenv("LAZYBOX_ESCAPE_FIXTURE") == "1" {
		time.Sleep(60 * time.Second)
		os.Exit(0)
	}
}

// orphan starts the test binary in the background of a detached shell that
// then exits, as a command's background job outlives its shell: it is
// re-parented to init. It is killed when the test ends.
func orphan(t *testing.T, env ...string) int {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("/bin/sh", "-c", `"$FIXTURE" >/dev/null 2>&1 & echo $!`)
	cmd.Env = append(append(unmarked(), "FIXTURE="+self, "LAZYBOX_ESCAPE_FIXTURE=1"), env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	return pid
}

// unmarked is this environment without Lazybox's marks: the test may itself
// run under a Lazybox agent.
func unmarked() []string {
	var env []string
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "LAZYBOX_") && !strings.HasPrefix(entry, "CLAUDE_CODE_SHELL_PREFIX=") {
			env = append(env, entry)
		}
	}
	return env
}

func escapedOf(t *testing.T, b *Bench, pid int) *HostedProcess {
	t.Helper()
	inventory, _ := b.Processes(context.Background())
	for _, p := range inventory.Processes {
		if p.Kind == "escaped" && p.ProgramPID == pid {
			return &p
		}
	}
	return nil
}

// What an agent started and left running with no owner is listed, with its
// usage and the conversation that started it, and Stop ends it. Nothing
// unmarked, and nothing still under a live parent, is.
func TestEscapedProcessesAreListedAndStopped(t *testing.T) {
	state := t.TempDir()
	b, err := New(Config{State: state})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	marked := orphan(t, "LAZYBOX_V2_ENDPOINT="+filepath.Join(state, "agents", "fixture.json"), "LAZYBOX_V2_SESSION_ID=fixture-session")
	unmarked := orphan(t)
	var found *HostedProcess
	for deadline := time.Now().Add(10 * time.Second); found == nil; time.Sleep(50 * time.Millisecond) {
		// Until the fixture has exec'd and the shell has exited.
		if found = escapedOf(t, b, marked); found == nil && time.Now().After(deadline) {
			t.Fatal("an escaped process of this Runner is not listed")
		}
	}
	if found.ExecutionID != "fixture-session" || found.WorkspaceID != "" || found.Usage == nil || found.Usage.Processes != 1 || !strings.Contains(found.Label, filepath.Base(os.Args[0])) {
		t.Fatalf("escaped process described as %+v", found)
	}
	if escapedOf(t, b, unmarked) != nil {
		t.Fatal("a process Lazybox never marked is listed as escaped")
	}
	if inventory, _ := b.Processes(context.Background()); inventory.Machine == nil || inventory.Machine.Cores <= 0 {
		t.Fatalf("no machine load: %+v", inventory.Machine)
	}
	if err = b.StopProcess(context.Background(), found.ID); err != nil {
		t.Fatal(err)
	}
	if syscall.Kill(marked, 0) == nil {
		t.Fatal("Stop left the escaped process running")
	}
	if syscall.Kill(unmarked, 0) != nil {
		t.Fatal("Stop reached a process that was not escaped")
	}
	if err = b.StopProcess(context.Background(), found.ID); err != ErrProcessNotFound {
		t.Fatalf("stopping it again: %v", err)
	}
}

// A marked process whose parent still runs is that parent's, not escaped.
func TestAProcessUnderALiveParentIsNotEscaped(t *testing.T) {
	state := t.TempDir()
	b, err := New(Config{State: state})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	self, _ := os.Executable()
	child := exec.Command(self)
	child.Env = append(unmarked(), "LAZYBOX_ESCAPE_FIXTURE=1", "LAZYBOX_V2_ENDPOINT="+filepath.Join(state, "agents", "fixture.json"))
	child.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err = child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = child.Process.Kill(); _ = child.Wait() })
	if escapedOf(t, b, child.Process.Pid) != nil {
		t.Fatal("a process under a live parent is listed as escaped")
	}
}
