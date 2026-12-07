package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	if _, err := os.Stat(filepath.Join(first, ".lazybox-collections")); err != nil {
		t.Fatalf("the workspace records live with the worktrees: %v", err)
	}
	if b, err = New(Config{State: state, WorktreeRoot: second}); err == nil {
		_ = b.Close()
		t.Fatal("started on another folder while the workspaces are in the first")
	} else if !strings.Contains(err.Error(), first) || !strings.Contains(err.Error(), second) || !strings.Contains(err.Error(), "storage.json") {
		t.Fatalf("the refusal names both folders and what to change: %v", err)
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
