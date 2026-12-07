package toolshell

import (
	"bufio"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/procid"
)

// command starts a shell command the way Codex's app-server does: as the
// leader of a process group of its own, under this process (the "agent").
// It returns the command and the PID the script prints first.
func command(t *testing.T, script string) (*exec.Cmd, int) {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-c", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	group := cmd.Process.Pid
	t.Cleanup(func() { _ = syscall.Kill(-group, syscall.SIGKILL); _ = cmd.Wait() })
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	return cmd, pid
}

func running(pid int) bool {
	_, err := procid.Of(pid)
	return err == nil && syscall.Kill(pid, 0) == nil && !zombie(pid)
}

// zombie: an exited process not yet reaped still has its PID.
func zombie(pid int) bool {
	out, err := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
	return err == nil && strings.HasPrefix(strings.TrimSpace(string(out)), "Z")
}

func gone(t *testing.T, pid int, why string) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); running(pid); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal(why)
		}
	}
}

// A command that started background jobs in its own process group and ended
// leaves them running, re-parented to init: the 30 busy loops that ran three
// days. The ledger stops them once the command's shell has ended.
func TestLedgerStopsWhatAnEndedCommandLeftInItsGroup(t *testing.T) {
	ledger := NewLedger(os.Getpid(), syscall.Getpgrp())
	cmd, loop := command(t, "( while :; do :; done ) & echo $!; sleep 0.3")
	if _, err := ledger.Observe(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	if !running(loop) {
		t.Fatal("fixture: the busy loop did not outlive its command")
	}
	stopped, err := ledger.Observe()
	if err != nil {
		t.Fatal(err)
	}
	gone(t, loop, "the busy loop the command left running was not stopped")
	if stopped != 1 {
		t.Fatalf("stopped %d processes, want the 1 loop", stopped)
	}
}

// A command still running (its shell alive) is the agent's to finish: the
// ledger leaves it, and stops it only when the agent ends.
func TestLedgerLeavesARunningCommandUntilTheAgentEnds(t *testing.T) {
	ledger := NewLedger(os.Getpid(), syscall.Getpgrp())
	cmd, loop := command(t, "( while :; do :; done ) & echo $!; sleep 30")
	for range 2 {
		if _, err := ledger.Observe(); err != nil {
			t.Fatal(err)
		}
	}
	if !running(loop) || !running(cmd.Process.Pid) {
		t.Fatal("a running command was stopped")
	}
	if ledger.Close() < 2 {
		t.Fatal("the agent ended, and what its command still ran was not stopped")
	}
	_ = cmd.Wait()
	gone(t, loop, "the agent ended, and its command's loop kept running")
}

// A Lazybox helper (a `lazybox run` follower, a session host) owns its own end.
func TestLedgerNeverStopsALazyboxHelper(t *testing.T) {
	ledger := NewLedger(os.Getpid(), syscall.Getpgrp())
	cmd := exec.Command("/bin/sleep", "30")
	cmd.Args[0] = "--lazybox-run-follow-v1"
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	if _, err := ledger.Observe(); err != nil {
		t.Fatal(err)
	}
	if ledger.Close() != 0 || !running(cmd.Process.Pid) {
		t.Fatal("a Lazybox helper was stopped")
	}
}
