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
	if listed, err = s.ListTerminals(ctx, &pb.ListTerminalsRequest{}); err != nil {
		t.Fatal(err)
	}
	for _, terminal := range listed.Terminals {
		if terminal.Id == third.Id {
			t.Fatalf("a revoked run goes on: %+v", terminal)
		}
	}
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
