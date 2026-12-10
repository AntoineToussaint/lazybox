package runner

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// worktreeRootRecord is where the Runner notes the folder its workspaces
// live in, in its own state.
const worktreeRootRecord = "worktree-root.json"

// checkWorktreeRoot refuses to start on a worktree folder other than the one
// this Runner's workspaces are in. The workspace records and the repository
// library live with the worktrees (.lazybox-collections), so a Runner started
// on another folder (storage.json's "workspaces" changed, or a launcher
// without it) would open with none of them while they are still on disk, and
// every conversation in them would lose its working directory.
//
// The folder in use is the recorded one, else (a Runner from before the
// record, on its first start after an upgrade) the folders a Runner used by
// default beside this state: <environment>/collections for Dev and Working,
// <data>/workspaces for the installed app. A folder that is gone or holds
// nothing (moved away by `make relocate` or `lazybox relocate --workspaces`,
// deleted, never used) is no reason to refuse: the new one is recorded.
func checkWorktreeRoot(state, root string) error {
	record := filepath.Join(state, worktreeRootRecord)
	var was struct {
		WorktreeRoot string `json:"worktreeRoot"`
	}
	data, err := os.ReadFile(record)
	switch {
	case err == nil:
		if err = json.Unmarshal(data, &was); err != nil {
			return fmt.Errorf("%s: %w", record, err)
		}
	case !errors.Is(err, os.ErrNotExist):
		return err
	}
	used := []string{was.WorktreeRoot}
	if was.WorktreeRoot == "" {
		parent := filepath.Dir(state)
		used = []string{filepath.Join(parent, "collections"), filepath.Join(parent, "workspaces")}
	}
	for _, old := range used {
		if old == "" || sameFolder(old, root) || !HoldsWorkspaces(old) {
			continue
		}
		return fmt.Errorf("this Runner's workspaces are in %s, but it was started with %s: it would open with none of them. "+
			"Set \"workspaces\" in ~/.config/lazybox/storage.json back to the folder that holds them. "+
			"To move the installed app's workspaces, quit Lazybox, run `lazybox service stop`, then `lazybox relocate --workspaces <folder>`: "+
			"it moves them, rewrites their records and saves the setting (ENVIRONMENTS.md, \"Move the installed app's workspaces\"). "+
			"To start with no workspaces on purpose, write {\"worktreeRoot\": %q} to %s",
			old, root, root, record)
	}
	if was.WorktreeRoot == root {
		return nil
	}
	out, _ := json.Marshal(map[string]string{"worktreeRoot": root})
	return writeFileAtomic(record, out)
}

// HoldsWorkspaces reports whether a worktree folder holds a workspace record
// or a repository library: what a Runner opened elsewhere would not show.
func HoldsWorkspaces(folder string) bool {
	meta := filepath.Join(folder, ".lazybox-collections")
	if records, err := os.ReadDir(filepath.Join(meta, "records")); err == nil && len(records) > 0 {
		return true
	}
	_, err := os.Stat(filepath.Join(meta, "repositories.json"))
	return err == nil
}

// WorktreeRootOf is the worktree folder a Runner with this state last
// opened, else fallback (a Runner that never ran, or one from before the
// record): what `make relocate` repairs, wherever storage.json put it.
func WorktreeRootOf(state, fallback string) (string, error) {
	data, err := os.ReadFile(filepath.Join(state, worktreeRootRecord))
	if errors.Is(err, os.ErrNotExist) {
		return fallback, nil
	}
	if err != nil {
		return "", err
	}
	var was struct {
		WorktreeRoot string `json:"worktreeRoot"`
	}
	if err = json.Unmarshal(data, &was); err != nil || was.WorktreeRoot == "" {
		return "", fmt.Errorf("%s: %v", filepath.Join(state, worktreeRootRecord), err)
	}
	return was.WorktreeRoot, nil
}

// RecordWorktreeRoot notes root as the worktree folder of the Runner whose
// state this is: what `lazybox relocate --workspaces` leaves after moving the
// workspaces there, so the next Runner's check (checkWorktreeRoot) expects
// the new folder whether or not an earlier Runner wrote the record.
func RecordWorktreeRoot(state, root string) error {
	if !filepath.IsAbs(root) {
		return errors.New("absolute worktree root required")
	}
	out, _ := json.Marshal(map[string]string{"worktreeRoot": root})
	return writeFileAtomic(filepath.Join(state, worktreeRootRecord), out)
}

// sameFolder compares two folders as the file system sees them, so a
// symlinked spelling of one path (/var and /private/var) is the same folder.
func sameFolder(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	x, errA := os.Stat(a)
	y, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(x, y)
}
