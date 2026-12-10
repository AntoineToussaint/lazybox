package runner

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
)

// A Runner started on another worktree folder while its workspaces are still
// in the first one refuses, instead of opening with none of them.
func TestRunnerRefusesAnotherWorktreeFolderWhileItsWorkspacesAreInTheFirst(t *testing.T) {
	state, first, second := t.TempDir(), t.TempDir(), t.TempDir()
	b, err := New(Config{State: state, WorktreeRoot: first})
	if err != nil {
		t.Fatal(err)
	}
	_ = b.Close()
	// A folder that was opened but holds nothing is no reason to refuse.
	if b, err = New(Config{State: state, WorktreeRoot: second}); err != nil {
		t.Fatalf("an empty folder held nothing to hide: %v", err)
	}
	_ = b.Close()
	if b, err = New(Config{State: state, WorktreeRoot: first}); err != nil {
		t.Fatal(err)
	}
	_ = b.Close()
	holdWorkspace(t, first)
	if b, err = New(Config{State: state, WorktreeRoot: second}); err == nil {
		_ = b.Close()
		t.Fatal("started on another folder while the workspaces are in the first")
	} else if !strings.Contains(err.Error(), first) || !strings.Contains(err.Error(), second) || !strings.Contains(err.Error(), "storage.json") || !strings.Contains(err.Error(), "lazybox relocate --workspaces") || strings.Contains(err.Error(), "not supported") {
		t.Fatalf("the refusal names both folders, what to change and the command that moves them: %v", err)
	}
	// The same folder, spelled through a symlink, is the same folder.
	link := filepath.Join(t.TempDir(), "link")
	if err = os.Symlink(first, link); err != nil {
		t.Fatal(err)
	}
	if b, err = New(Config{State: state, WorktreeRoot: link}); err != nil {
		t.Fatalf("a symlinked spelling of the same folder: %v", err)
	}
	_ = b.Close()
	// Once the first folder is gone (moved away, deleted), the new one is used and recorded.
	if err = os.RemoveAll(first); err != nil {
		t.Fatal(err)
	}
	if b, err = New(Config{State: state, WorktreeRoot: second}); err != nil {
		t.Fatalf("the old folder is gone: %v", err)
	}
	_ = b.Close()
	if data, _ := os.ReadFile(filepath.Join(state, worktreeRootRecord)); !strings.Contains(string(data), second) {
		t.Fatalf("the new folder is recorded: %s", data)
	}
}

// holdWorkspace gives a worktree folder a repository library, as adding a
// repository does, with the Runner's own package.
func holdWorkspace(t *testing.T, folder string) {
	t.Helper()
	repo := t.TempDir()
	for _, args := range [][]string{{"init", "-b", "main"}, {"-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "-m", "initial"}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git: %v %s", err, out)
		}
	}
	library, err := collections.New(folder, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer library.Close()
	if _, err = library.RegisterRepository(context.Background(), collections.Repository{ID: "api", Path: repo}); err != nil {
		t.Fatal(err)
	}
}

// The first start after an upgrade has no record yet: the folders a Runner
// used by default beside its state are where its workspaces are, and a
// storage.json set before that start must not hide them.
func TestTheFirstStartAfterAnUpgradeKeepsTheWorkspacesItHad(t *testing.T) {
	for _, legacy := range []string{"collections", "workspaces"} {
		t.Run(legacy, func(t *testing.T) {
			directory := t.TempDir()
			state, old, chosen := filepath.Join(directory, "state"), filepath.Join(directory, legacy), t.TempDir()
			if err := os.MkdirAll(state, 0o700); err != nil {
				t.Fatal(err)
			}
			holdWorkspace(t, old)
			if b, err := New(Config{State: state, WorktreeRoot: chosen}); err == nil {
				_ = b.Close()
				t.Fatal("started on the chosen folder while the workspaces are in the default one")
			} else if !strings.Contains(err.Error(), old) {
				t.Fatalf("the refusal names where the workspaces are: %v", err)
			}
			b, err := New(Config{State: state, WorktreeRoot: old})
			if err != nil {
				t.Fatalf("the folder that holds them: %v", err)
			}
			_ = b.Close()
		})
	}
}

// Moving the data (`make relocate`) moves the record of the worktree folder with it.
func TestRelocationMovesTheWorktreeFolderRecord(t *testing.T) {
	state := t.TempDir()
	if err := checkWorktreeRoot(state, "/old/root/working/collections"); err != nil {
		t.Fatal(err)
	}
	if _, err := RelocateState(state, func(p string) string { return strings.Replace(p, "/old/root", "/new/root", 1) }); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(state, worktreeRootRecord)); !strings.Contains(string(data), "/new/root/working/collections") {
		t.Fatalf("record not moved: %s", data)
	}
}
