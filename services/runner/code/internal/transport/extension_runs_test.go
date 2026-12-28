package transport

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/extensiontest"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/terminals"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

func TestDiskRejectsRetiredTerminalCommands(t *testing.T) {
	s, _ := collectionService(t)
	collection := createTestCollection(t, s)
	ctx := context.Background()
	if _, err := s.Bench.Extensions().InstallExample("disk-cleanup"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApproveExtension(ctx, &pb.ApproveExtensionRequest{Id: "disk-cleanup", Grants: []string{"scan:disk"}}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"disk-cleanup/go", "disk-cleanup/all", "unknown"} {
		if _, err := s.OpenTerminal(ctx, &pb.OpenTerminalRequest{CollectionId: collection.Id, Run: name, Cols: 80, Rows: 24}); err == nil || !strings.Contains(err.Error(), "retired") {
			t.Fatal(name, err)
		}
	}
}

func awaitGone(t *testing.T, s *Service, id string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if _, err := s.Bench.Terminals.Get(id); err != nil {
			return
		}
	}
	t.Fatal("a revoked run goes on")
}

// Simulate a terminal inherited from a previous Runner version.
func startedRun(t *testing.T, script string) (*Service, *pb.Collection, *pb.TerminalStatus, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	s, _ := collectionService(t)
	collection := createTestCollection(t, s)
	ctx := context.Background()
	extensiontest.Install(t, s.Bench.Extensions().Dir(), "disk-cleanup")
	s.Bench.Extensions().Reload()
	if _, err := s.ApproveExtension(ctx, &pb.ApproveExtensionRequest{Id: "disk-cleanup", Grants: []string{"scan:disk"}}); err != nil {
		t.Fatal(err)
	}
	term, err := s.Bench.Terminals.Start(terminals.Spec{CollectionID: collection.Id, Place: terminals.ExtensionRunPlace, Run: "disk-cleanup/go", Cwd: home, Title: "Previous run", Shell: "/bin/sh", Args: []string{"-c", script}, Env: terminals.Environment(os.Environ(), collection.Id), Cols: 80, Rows: 24}, "")
	if err != nil {
		t.Fatal(err)
	}
	run := &pb.TerminalStatus{Id: term.Status().ID}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err = os.Stat(filepath.Join(home, "ready")); err == nil {
			return s, collection, run, home
		}
		if time.Now().After(deadline) {
			t.Fatal("the program did not start")
		}
	}
}

func TestStoppingAnExtensionRunInterruptsIt(t *testing.T) {
	s, _, run, home := startedRun(t, `trap 'echo yes > "$HOME/interrupted"; exit 130' INT
touch "$HOME/ready"
while :; do sleep 0.1; done
`)
	if _, err := s.CloseTerminal(context.Background(), &pb.TerminalRequest{TerminalId: run.Id}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, "interrupted")); err != nil {
		t.Fatalf("the run was hung up, not interrupted: %v", err)
	}
	if _, err := s.Bench.Terminals.Get(run.Id); err == nil {
		t.Fatal("a stopped run was kept")
	}
}

func TestAnExtensionRunThatIgnoresStopIsNeverCalledStopped(t *testing.T) {
	s, _, run, _ := startedRun(t, `trap '' INT
touch "$HOME/ready"
while :; do sleep 0.1; done
`)
	wait, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if err := s.Bench.CloseTerminal(wait, run.Id); err == nil || !strings.Contains(err.Error(), "has not stopped yet") {
		t.Fatalf("a run still going was called stopped: %v", err)
	}
	terminal, err := s.Bench.Terminals.Get(run.Id)
	if err != nil || terminal.Status().Done {
		t.Fatalf("the run was hung up: %v", err)
	}
	// Processes forces it.
	for id, status := range s.Bench.Terminals.Hosted() {
		if status.ID == run.Id {
			if err = s.Bench.StopProcess(context.Background(), id); err != nil {
				t.Fatal(err)
			}
		}
	}
	awaitGone(t, s, run.Id)
}

func TestAnExtensionRunEndsWhenItsFilesGoButNotWithAWorkspace(t *testing.T) {
	s, collection, run, _ := startedRun(t, `touch "$HOME/ready"
while :; do sleep 0.1; done
`)
	ctx := context.Background()
	if _, err := s.Bench.RemoveWorkspaceRepository(ctx, collection.Id, "api-next"); err != nil && strings.Contains(err.Error(), "terminals") {
		t.Fatalf("a run that is not the workspace's blocked it: %v", err)
	}
	if _, err := s.DeleteWorkspace(ctx, &pb.DeleteWorkspaceRequest{CollectionId: collection.Id, ConfirmName: collection.Name, DiscardChanges: true, StopSessions: true}); err != nil {
		t.Fatal(err)
	}
	terminal, err := s.Bench.Terminals.Get(run.Id)
	if err != nil || terminal.Status().Done {
		t.Fatalf("deleting a workspace ended the Runner's cleanup: %v", err)
	}
	if err = os.RemoveAll(filepath.Join(s.Bench.Extensions().Dir(), "disk-cleanup")); err != nil {
		t.Fatal(err)
	}
	awaitGone(t, s, run.Id)
}
