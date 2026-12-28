package runner

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/power"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/terminals"
)

// runInterruptWait is how long an interrupted command has to end.
const runInterruptWait = 8 * time.Second

// interruptRun presses Ctrl-C and waits for the command to end. A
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
		ok := t.Spec.Run == "disk-cleanup/go" || t.Spec.Run == "disk-cleanup/all"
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
