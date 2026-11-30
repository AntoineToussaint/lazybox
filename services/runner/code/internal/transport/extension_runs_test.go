package transport

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

// An extension's command is the Runner's own: named, never described, by the
// client; only with its grant; one at a time for its panel; ending with its
// program's exit code.
func TestExtensionRunsAreFixedGrantedAndOneAtATime(t *testing.T) {
	bin, home := t.TempDir(), t.TempDir()
	// Records its arguments, then ends with the code it reads.
	script := "#!/bin/sh\necho \"$@\" > \"$HOME/args\"\nread code\nexit $code\n"
	if err := os.WriteFile(filepath.Join(bin, "dev-cleaner"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HOME", home)
	s, _ := collectionService(t)
	collection := createTestCollection(t, s)
	ctx := context.Background()
	open := func(run string) (*pb.TerminalStatus, error) {
		return s.OpenTerminal(ctx, &pb.OpenTerminalRequest{CollectionId: collection.Id, Run: run, Cols: 80, Rows: 24})
	}
	if _, err := open("disk-cleanup/go"); err == nil || !strings.Contains(err.Error(), "scan:disk") {
		t.Fatalf("a command ran without its grant: %v", err)
	}
	if _, err := s.InstallExampleExtension(ctx, &pb.InstallExampleExtensionRequest{Example: "disk-cleanup"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApproveExtension(ctx, &pb.ApproveExtensionRequest{Id: "disk-cleanup", Grants: []string{"scan:disk"}}); err != nil {
		t.Fatal(err)
	}
	for _, run := range []string{"disk-cleanup/else", "dev-cleaner --yes", "disk-cleanup/"} {
		if _, err := open(run); err == nil {
			t.Fatalf("an unknown command %q ran", run)
		}
	}
	if _, err := s.OpenTerminal(ctx, &pb.OpenTerminalRequest{CollectionId: collection.Id, Run: "disk-cleanup/go", UserHome: true, Cols: 80, Rows: 24}); err == nil {
		t.Fatal("a command took a place from the client")
	}

	first, err := open("disk-cleanup/go")
	if err != nil {
		t.Fatal(err)
	}
	if first.Run != "disk-cleanup/go" || first.Place != "extension-run" || first.Title != "Clean Go caches" {
		t.Fatalf("unexpected run %+v", first)
	}
	if again, err := open("disk-cleanup/go"); err != nil || again.Id != first.Id {
		t.Fatalf("a second window did not join the run: %+v %v", again, err)
	}
	if _, err = open("disk-cleanup/all"); err == nil || !strings.Contains(err.Error(), "still running") {
		t.Fatalf("two commands of one panel ran at once: %v", err)
	}
	finished := func(id, code string) *pb.TerminalStatus {
		t.Helper()
		if _, err := s.WriteTerminal(ctx, &pb.WriteTerminalRequest{TerminalId: id, Data: []byte(code + "\n")}); err != nil {
			t.Fatal(err)
		}
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			listed, err := s.ListTerminals(ctx, &pb.ListTerminalsRequest{})
			if err != nil {
				t.Fatal(err)
			}
			for _, terminal := range listed.Terminals {
				if terminal.Id == id && terminal.Done {
					return terminal
				}
			}
		}
		t.Fatal("the run did not end with its program")
		return nil
	}
	if ended := finished(first.Id, "3"); ended.ExitCode == nil || *ended.ExitCode != 3 || ended.Run != "disk-cleanup/go" {
		t.Fatalf("not the program's exit code: %+v", ended)
	}
	args, err := os.ReadFile(filepath.Join(home, "args"))
	if err != nil || strings.TrimSpace(string(args)) != "--only go --caches-only --gentle --plain --verbose --yes" {
		t.Fatalf("arguments %q %v", args, err)
	}

	// The next one replaces the one that ended.
	second, err := open("disk-cleanup/all")
	if err != nil {
		t.Fatal(err)
	}
	listed, err := s.ListTerminals(ctx, &pb.ListTerminalsRequest{})
	if err != nil || len(listed.Terminals) != 1 || listed.Terminals[0].Id != second.Id {
		t.Fatalf("the ended run was kept: %+v %v", listed, err)
	}
	if ended := finished(second.Id, "0"); ended.ExitCode == nil || *ended.ExitCode != 0 {
		t.Fatalf("not the program's exit code: %+v", ended)
	}

	// Turning the extension off ends what it was allowed to run.
	third, err := open("disk-cleanup/all")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SetExtensionEnabled(ctx, &pb.SetExtensionEnabledRequest{Id: "disk-cleanup", Enabled: false}); err != nil {
		t.Fatal(err)
	}
	awaitGone(t, s, third.Id)
	if _, err = open("disk-cleanup/all"); err == nil {
		t.Fatal("a command ran for an extension that is off")
	}
}

func TestAnExtensionRunSaysItsProgramIsMissing(t *testing.T) {
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("HOME", t.TempDir())
	s, _ := collectionService(t)
	collection := createTestCollection(t, s)
	ctx := context.Background()
	if _, err := s.InstallExampleExtension(ctx, &pb.InstallExampleExtensionRequest{Example: "disk-cleanup"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApproveExtension(ctx, &pb.ApproveExtensionRequest{Id: "disk-cleanup", Grants: []string{"scan:disk"}}); err != nil {
		t.Fatal(err)
	}
	_, err := s.OpenTerminal(ctx, &pb.OpenTerminalRequest{CollectionId: collection.Id, Run: "disk-cleanup/go", Cols: 80, Rows: 24})
	if err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Fatalf("missing program: %v", err)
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

// startedRun installs a dev-cleaner that runs script, and starts it.
func startedRun(t *testing.T, script string) (*Service, *pb.Collection, *pb.TerminalStatus, string) {
	t.Helper()
	bin, home := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "dev-cleaner"), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HOME", home)
	s, _ := collectionService(t)
	collection := createTestCollection(t, s)
	ctx := context.Background()
	if _, err := s.InstallExampleExtension(ctx, &pb.InstallExampleExtensionRequest{Example: "disk-cleanup"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApproveExtension(ctx, &pb.ApproveExtensionRequest{Id: "disk-cleanup", Grants: []string{"scan:disk"}}); err != nil {
		t.Fatal(err)
	}
	run, err := s.OpenTerminal(ctx, &pb.OpenTerminalRequest{CollectionId: collection.Id, Run: "disk-cleanup/go", Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err = os.Stat(filepath.Join(home, "ready")); err == nil {
			return s, collection, run, home
		}
		if time.Now().After(deadline) {
			t.Fatal("the program did not start")
		}
	}
}

// A hang-up would leave the removals dev-cleaner starts in their own sessions
// running: it stops them only when it is interrupted.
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
