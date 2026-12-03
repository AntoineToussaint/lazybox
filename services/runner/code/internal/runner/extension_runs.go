package runner

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/extensions/diskcleanup"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/power"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/terminals"
)

// OpenRunTerminal starts an extension's command in a terminal of its own, in
// the Runner's home folder and without a shell, so the terminal ends with the
// program and its exit code is the program's. While one of the panel's
// commands runs, asking for it returns it and asking for another is refused.
func (b *Bench) OpenRunTerminal(ctx context.Context, collectionID, name string, cols, rows uint16, requestKey string) (*terminals.Terminal, error) {
	run, ok := diskcleanup.Lookup(name)
	if !ok {
		return nil, fmt.Errorf("unknown extension command %q", name)
	}
	if b.Collections == nil {
		return nil, errors.New("workspaces unavailable")
	}
	c, err := b.Collections.Get(collectionID)
	if err != nil {
		return nil, err
	}
	if c.State == "deleting" || c.State == "deleted" {
		return nil, errors.New("workspace is being deleted")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, errors.New("your home folder is unknown")
	}
	b.extensionRunMu.Lock()
	defer b.extensionRunMu.Unlock()
	// Under the lock, so a grant taken away meanwhile stops this run too.
	if !b.workflowEnabled(power.GrantDiskScan) {
		return nil, fmt.Errorf("no enabled extension is allowed %s", power.GrantDiskScan)
	}
	program, err := exec.LookPath(run.Program)
	if err != nil {
		return nil, fmt.Errorf("%s is not installed on the Runner's PATH", run.Program)
	}
	panel, _, _ := strings.Cut(name, "/")
	var ended []string
	for _, t := range b.Terminals.List("") {
		switch {
		case !strings.HasPrefix(t.Spec.Run, panel+"/"):
		case t.Done:
			ended = append(ended, t.ID)
		case t.Spec.Run == name:
			return b.Terminals.Get(t.ID)
		default:
			return nil, fmt.Errorf("%s is still running", t.Spec.Title)
		}
	}
	started, err := b.Terminals.Start(terminals.Spec{CollectionID: collectionID, Place: terminals.ExtensionRunPlace, Run: name, Cwd: home, Title: run.Title, Shell: program, Args: run.Args, Env: terminals.Environment(os.Environ(), collectionID), Cols: cols, Rows: rows}, requestKey)
	if err != nil {
		return nil, err
	}
	// The panel shows its latest command only.
	for _, id := range ended {
		if id == started.Status().ID {
			continue
		}
		wait, cancel := context.WithTimeout(ctx, 5*time.Second)
		_ = b.CloseTerminal(wait, id)
		cancel()
	}
	return started, nil
}

// runInterruptWait is how long an interrupted command has to end.
const runInterruptWait = 8 * time.Second

// interruptRun presses Ctrl-C and waits for the command to end. A hang-up
// reaches only the command's own process group: dev-cleaner starts its
// removals in sessions of their own, and stops them only when interrupted. A
// command still running afterwards is never reported as stopped.
func interruptRun(ctx context.Context, t *terminals.Terminal) error {
	if t.Status().Done {
		return nil
	}
	if err := t.Write([]byte{3}); err != nil && !t.Status().Done {
		return err
	}
	wait, cancel := context.WithTimeout(ctx, runInterruptWait)
	defer cancel()
	if _, err := t.Wait(wait); err != nil {
		return fmt.Errorf("%s has not stopped yet and may still be removing files; try again, or force it to stop in Processes", t.Status().Spec.Title)
	}
	return nil
}

// watchRevokedRuns stops them once their grant is gone, however it went: in
// Settings, by a change to the extension's files, or while no Runner ran.
func (b *Bench) watchRevokedRuns() {
	ticker := time.NewTicker(powerPoll)
	defer ticker.Stop()
	for {
		select {
		case <-b.ctx.Done():
			return
		case <-ticker.C:
			b.StopRevokedRuns(b.ctx)
		}
	}
}

// StopRevokedRuns stops the running commands whose grant no enabled extension
// holds any more: turning an extension off, removing it or taking its grant
// away ends what it was allowed to run.
func (b *Bench) StopRevokedRuns(ctx context.Context) {
	b.extensionRunMu.Lock()
	defer b.extensionRunMu.Unlock()
	for _, t := range b.Terminals.List("") {
		_, ok := diskcleanup.Lookup(t.Spec.Run)
		if t.Done || !ok || b.workflowEnabled(power.GrantDiskScan) {
			continue
		}
		wait, cancel := context.WithTimeout(ctx, 10*time.Second)
		if err := b.CloseTerminal(wait, t.ID); err != nil {
			log.Printf("stop %s: %v", t.Spec.Title, err)
		}
		cancel()
	}
}
