package runner

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/commands"
)

// Reading what a managed command listens on (a process-table read and an
// lsof, seconds on a loaded machine) never runs inside a request: the
// command list answers at once from the last look, every poll shares one
// look in the background, and the next poll reads what it found.
func TestCommandPortsNeverLookInsideTheRequest(t *testing.T) {
	b, err := New(Config{State: t.TempDir(), OutputFallbackRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close() })
	release := make(chan struct{})
	var looks atomic.Int32
	b.ports.look = func(ctx context.Context, pid int) ([]uint32, error) {
		looks.Add(1)
		select {
		case <-release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return []uint32{4321}, nil
	}
	cmd, err := b.Commands.Start(commands.Spec{CollectionID: "ports", Kind: "action", Title: "Serve", Argv: []string{"sleep", "20"}, Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Cancel() })
	status := cmd.Status()
	answered := make(chan []uint32, 8)
	for range 8 {
		go func() { answered <- b.CommandPorts(context.Background(), status) }()
	}
	for range 8 {
		select {
		case ports := <-answered:
			if len(ports) != 0 {
				t.Fatalf("ports before any look: %v", ports)
			}
		case <-time.After(2 * time.Second):
			close(release)
			t.Fatal("the command list waited for a look at the process tree")
		}
	}
	close(release)
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if ports := b.CommandPorts(context.Background(), status); len(ports) == 1 && ports[0] == 4321 {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the look's result never reached the command list")
		}
	}
	if n := looks.Load(); n != 1 {
		t.Fatalf("%d looks for one command polled at once", n)
	}
}
