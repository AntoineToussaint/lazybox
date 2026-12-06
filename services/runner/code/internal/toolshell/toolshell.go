// Package toolshell contains what an agent's shell command leaves running.
//
// Claude Code runs each Bash tool command in a session of its own (its shell
// is spawned detached: setsid), outside the process group the session host
// stops when the agent ends. A command that starts background jobs and
// returns leaves them running, re-parented to init, with no owner: an agent's
// load test left 30 busy loops running for three days, starving every Runner
// on the machine.
//
// Claude Code passes every command through CLAUDE_CODE_SHELL_PREFIX: its
// detached shell runs `'<prefix>' '<command>'`. Lazybox sets the prefix to a
// launcher (Install) that runs this package's helper: the helper runs the
// command in the same shell, in the same process group, and when that shell
// exits it stops every process the command left in the group. A command with
// run_in_background keeps its shell until it ends, so it runs to its end. A
// process that leaves the group on purpose (setsid, setpgid) is not stopped
// here: the Runner's inventory lists it as escaped, with Stop.
package toolshell

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/procid"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/proctable"
)

// HelperArgument selects the helper mode of the binary that imports this package.
const HelperArgument = "--lazybox-tool-shell-v1"

// PrefixVariable is Claude Code's setting for the prefix.
const PrefixVariable = "CLAUDE_CODE_SHELL_PREFIX"

// Re-exec'd as `<binary> --lazybox-tool-shell-v1 '<command>'` (by the
// launcher); also in Go test binaries.
func init() {
	if len(os.Args) == 3 && os.Args[1] == HelperArgument {
		os.Exit(run(os.Args[2]))
	}
}

// sweepFor bounds how long the helper keeps stopping a group whose members
// keep forking.
var sweepFor = 3 * time.Second

// Install writes the launcher Claude Code's prefix names, under state, and
// returns its path. The launcher outlives this binary: agents outlive the
// Runner, and an update can remove the binary an agent was started with. So
// each Runner start points it at its own binary, and with none it runs the
// command as it would have run without the prefix.
func Install(state string) (string, error) {
	binary, err := os.Executable()
	if err == nil {
		binary, err = filepath.EvalSymlinks(binary)
	}
	if err != nil {
		return "", err
	}
	dir := filepath.Join(state, "bin")
	path := filepath.Join(dir, launcherName)
	// Claude Code splits its prefix at the last " -" into program and options.
	if strings.Contains(path, " -") {
		return "", fmt.Errorf("%s cannot be Claude Code's shell prefix: it contains \" -\"", path)
	}
	if err = os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	script := "#!/bin/sh\n" +
		"# Lazybox: runs an agent's shell command, then stops what it left running.\n" +
		"helper=" + shellQuote(binary) + "\n" +
		"[ -x \"$helper\" ] && exec \"$helper\" " + HelperArgument + " \"$1\"\n" +
		"case ${SHELL-} in */zsh|*/bash) exec \"$SHELL\" -c \"$1\";; esac\n" +
		"for shell in /bin/zsh /bin/bash /bin/sh; do [ -x \"$shell\" ] && exec \"$shell\" -c \"$1\"; done\n"
	tmp, err := os.CreateTemp(dir, ".lazybox-tool-shell-")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.WriteString(script); err == nil {
		err = tmp.Chmod(0o700)
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	return path, err
}

// launcherName is the launcher's file name, whichever Lazybox wrote it.
const launcherName = "lazybox-tool-shell"

// Contain sets the prefix in an agent's environment. A prefix the person set
// is kept (theirs wraps the command; the inventory still finds escapes); one
// another Lazybox set (a Runner started from an agent inherits its) is
// replaced by this Runner's.
func Contain(env []string, launcher string) []string {
	if launcher == "" {
		return env
	}
	out := make([]string, 0, len(env)+1)
	for _, entry := range env {
		value, ok := strings.CutPrefix(entry, PrefixVariable+"=")
		if !ok {
			out = append(out, entry)
			continue
		}
		if filepath.Base(value) != launcherName {
			return env
		}
	}
	return append(out, PrefixVariable+"="+launcher)
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// shells Claude Code writes its commands for; sh last.
var shells = []string{"zsh", "bash", "ksh", "dash", "sh"}

func isShell(path string) bool {
	return filepath.IsAbs(path) && slices.Contains(shells, filepath.Base(path))
}

// shellFor is the shell the command was written for: the one that ran us,
// unless it exec'd us (a shell runs its last command in place, and our
// parent is then Claude Code), then the person's ($SHELL, as Claude Code
// picks it), then the first installed.
func shellFor() string {
	if parent, err := proctable.Executable(os.Getppid()); err == nil && isShell(parent) {
		return parent
	}
	if shell := os.Getenv("SHELL"); isShell(shell) && filepath.Base(shell) != "sh" {
		return shell
	}
	for _, name := range shells {
		if path := "/bin/" + name; isExecutable(path) {
			return path
		}
	}
	return "/bin/sh"
}

func isExecutable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode()&0o111 != 0
}

// run is the helper: the command in its shell, then the sweep.
func run(command string) int {
	cmd := exec.Command(shellFor(), "-c", command)
	var err error
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	// What stops the command (Claude Code's interrupt, a timeout) reaches the
	// group, the helper included: passed on, the shell ends as it would have.
	signals := make(chan os.Signal, 4)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT)
	if err = cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "Lazybox could not run this command: %v\n", err)
		return 127
	}
	go func() {
		for sig := range signals {
			_ = cmd.Process.Signal(sig)
		}
	}()
	err = cmd.Wait()
	signal.Stop(signals)
	status := 0
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		status = exit.ExitCode()
		if ws, ok := exit.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			status = 128 + int(ws.Signal())
		}
	} else if err != nil {
		status = 1
	}
	if stopped := Sweep(); stopped > 0 {
		fmt.Fprintf(os.Stderr, "Lazybox stopped %d process%s this command left running in the background. Run a process that must keep going with run_in_background, or with `lazybox run`.\n", stopped, map[bool]string{true: "", false: "es"}[stopped == 1])
	}
	return status
}

// Sweep stops every process of this process group but this one and its
// ancestors (the shell that runs it), and reports how many it stopped: what
// a command left running when its shell ended. Each is checked to be the
// process seen before it is signalled; members forked meanwhile are found
// on the next pass, until none is left or sweepFor has passed.
func Sweep() int {
	keep := map[int]bool{}
	for pid := os.Getpid(); pid > 1 && !keep[pid]; {
		keep[pid] = true
		parent, err := proctable.Parent(pid)
		if err != nil {
			break
		}
		pid = parent
	}
	return stopGroup(syscall.Getpgrp(), keep)
}

// stopGroup stops every member of process group but those in keep, and
// reports how many it stopped. Each is checked to be the process seen before
// it is signalled; members forked meanwhile are found on the next pass, until
// none is left or sweepFor has passed.
func stopGroup(group int, keep map[int]bool) int {
	stopped := map[int]bool{}
	deadline := time.Now().Add(sweepFor)
	for sig := syscall.SIGTERM; time.Now().Before(deadline); {
		pids, err := proctable.Group(group)
		if err != nil {
			break
		}
		var left []procid.Identity
		for _, pid := range pids {
			if keep[pid] {
				continue
			}
			if id, err := procid.Of(pid); err == nil {
				left = append(left, id)
			}
		}
		if len(left) == 0 {
			break
		}
		for _, id := range left {
			if id.Signal(sig, false) == nil {
				stopped[id.PID] = true
			}
		}
		time.Sleep(50 * time.Millisecond)
		// A process that ignores the polite request is not asked twice.
		sig = syscall.SIGKILL
	}
	return len(stopped)
}
