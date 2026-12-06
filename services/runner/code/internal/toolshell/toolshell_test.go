package toolshell

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// claudeShell runs command the way Claude Code runs a Bash tool command: a
// detached shell (a session of its own) whose command line is the prefix,
// when there is one, and the command, each quoted as one word.
func claudeShell(t *testing.T, prefix, command string) (stdout, stderr string, status int) {
	t.Helper()
	line := command
	if prefix != "" {
		line = shellQuote(prefix) + " " + HelperArgument + " " + shellQuote(command)
	}
	cmd := exec.Command("/bin/sh", "-c", line)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		status = exit.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return out.String(), errs.String(), status
}

// leftRunning is a command that starts two busy loops in the background and
// returns, as the agent's load test did, recording their PIDs. Every loop
// is killed when the test ends, whatever it asserts.
func leftRunning(t *testing.T) (command string, pids func() []int) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "pids")
	// The loops do not hold the command's output open: waiting for it must end.
	loop := "( while :; do :; done ) >/dev/null 2>&1 & echo $! >> " + shellQuote(file) + "; "
	command = loop + loop + "echo started"
	read := func() []int {
		data, _ := os.ReadFile(file)
		var out []int
		for _, field := range strings.Fields(string(data)) {
			if pid, err := strconv.Atoi(field); err == nil {
				out = append(out, pid)
			}
		}
		return out
	}
	t.Cleanup(func() {
		for _, pid := range read() {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	})
	return command, read
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

// Without the prefix, what a command starts in the background outlives it:
// the incident. With it, the processes the command left are stopped when its
// shell ends, the command's output and status are its own, and the agent is
// told what was stopped.
func TestBackgroundJobsAToolCommandLeavesStopWithItsShell(t *testing.T) {
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Run("without the prefix they outlive it", func(t *testing.T) {
		command, pids := leftRunning(t)
		if out, _, _ := claudeShell(t, "", command); !strings.Contains(out, "started") {
			t.Fatalf("the command did not run: %q", out)
		}
		left := pids()
		if len(left) != 2 || !alive(left[0]) || !alive(left[1]) {
			t.Fatalf("expected the loops to escape a bare detached shell: %v", left)
		}
	})
	t.Run("with the prefix they stop with it", func(t *testing.T) {
		command, pids := leftRunning(t)
		out, errs, status := claudeShell(t, binary, command)
		if status != 0 || !strings.Contains(out, "started") {
			t.Fatalf("status %d, output %q, errors %q", status, out, errs)
		}
		left := pids()
		if len(left) != 2 {
			t.Fatalf("the loops never started: %v", left)
		}
		for _, pid := range left {
			if alive(pid) {
				t.Fatalf("process %d the command left running was not stopped", pid)
			}
		}
		if !strings.Contains(errs, "Lazybox stopped 2 processes") {
			t.Fatalf("the agent is not told what was stopped: %q", errs)
		}
	})
	t.Run("a command's own status and output", func(t *testing.T) {
		out, errs, status := claudeShell(t, binary, "echo hello; echo oops >&2; exit 3")
		if status != 3 || out != "hello\n" || errs != "oops\n" {
			t.Fatalf("status %d, output %q, errors %q", status, out, errs)
		}
	})
	t.Run("a command that runs until it ends", func(t *testing.T) {
		start := time.Now()
		out, _, status := claudeShell(t, binary, "sleep 0.3 && echo finished")
		if status != 0 || out != "finished\n" || time.Since(start) < 300*time.Millisecond {
			t.Fatalf("a foreground command was cut short: %q (%d)", out, status)
		}
	})
}

// The launcher names the current binary, and with none still runs the
// command, as Claude Code would have without a prefix.
func TestLauncherRunsTheHelperOrTheCommand(t *testing.T) {
	state := t.TempDir()
	launcher, err := Install(state)
	if err != nil {
		t.Fatal(err)
	}
	command, pids := leftRunning(t)
	cmd := exec.Command("/bin/sh", "-c", shellQuote(launcher)+" "+shellQuote(command))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if out, err := cmd.Output(); err != nil || !strings.Contains(string(out), "started") {
		t.Fatalf("%q %v", out, err)
	}
	for _, pid := range pids() {
		if alive(pid) {
			t.Fatalf("the launcher did not run the helper: %d still runs", pid)
		}
	}
	// The binary it named is gone (an update removed it): the command runs.
	data, err := os.ReadFile(launcher)
	if err != nil {
		t.Fatal(err)
	}
	binary, _ := os.Executable()
	binary, _ = filepath.EvalSymlinks(binary)
	gone := strings.ReplaceAll(string(data), shellQuote(binary), shellQuote(filepath.Join(state, "removed")))
	if err = os.WriteFile(launcher, []byte(gone), 0o700); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("/bin/sh", "-c", shellQuote(launcher)+" 'echo still runs'").Output()
	if err != nil || string(out) != "still runs\n" {
		t.Fatalf("without its helper the launcher must still run the command: %q %v", out, err)
	}
	if env := Contain([]string{"PATH=/bin"}, launcher); env[len(env)-1] != PrefixVariable+"="+launcher {
		t.Fatalf("the prefix was not set: %v", env)
	}
	if env := Contain([]string{PrefixVariable + "=/mine"}, launcher); len(env) != 1 || env[0] != PrefixVariable+"=/mine" {
		t.Fatalf("the person's own prefix was replaced: %v", env)
	}
	// A Runner started by an agent of another Lazybox inherits its prefix.
	if env := Contain([]string{PrefixVariable + "=/other/state/bin/lazybox-tool-shell"}, launcher); len(env) != 1 || env[0] != PrefixVariable+"="+launcher {
		t.Fatalf("another Lazybox's prefix was kept: %v", env)
	}
}
