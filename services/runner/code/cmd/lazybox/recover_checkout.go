package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// recoverCheckout preserves the entire standalone checkout, including ignored
// files and reflogs. An interrupted copy is left for inspection.
func recoverCheckout(ctx context.Context, source, destination string) error {
	source, err := filepath.Abs(source)
	if err != nil {
		return err
	}
	source, err = filepath.EvalSymlinks(source)
	if err != nil {
		return err
	}
	destination, err = filepath.Abs(destination)
	if err != nil {
		return err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(destination))
	if err != nil {
		return err
	}
	destination = filepath.Join(parent, filepath.Base(destination))
	if destination == source || strings.HasPrefix(destination, source+string(os.PathSeparator)) {
		return fmt.Errorf("choose a new directory outside the checkout")
	}
	git := func(dir string, args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
		for _, v := range os.Environ() {
			if !strings.HasPrefix(v, "GIT_") {
				cmd.Env = append(cmd.Env, v)
			}
		}
		out, e := cmd.CombinedOutput()
		if e != nil {
			return "", fmt.Errorf("git %s: %w: %s", args[0], e, out)
		}
		return strings.TrimSpace(string(out)), nil
	}
	common, err := git(source, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return err
	}
	info, err := os.Lstat(filepath.Join(source, ".git"))
	if err != nil || !info.IsDir() || common != filepath.Join(source, ".git") {
		return fmt.Errorf("recovery copy requires a standalone checkout with its own .git directory")
	}
	for _, path := range []string{"objects", "objects/info"} {
		resolved, e := filepath.EvalSymlinks(filepath.Join(common, path))
		if e != nil && !os.IsNotExist(e) {
			return e
		}
		if e == nil && resolved != filepath.Join(common, path) {
			return fmt.Errorf("checkout uses external Git object storage")
		}
	}
	if _, e := os.Lstat(filepath.Join(common, "objects/info/alternates")); !os.IsNotExist(e) {
		return fmt.Errorf("checkout uses alternate Git object storage or it could not be inspected")
	}
	head, err := git(source, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return err
	}
	if err = os.Mkdir(destination, 0700); err != nil {
		return err
	}
	// Copy children so cp cannot replace the private destination's mode.
	entries, err := os.ReadDir(source)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if out, e := exec.CommandContext(ctx, "cp", "-pR", filepath.Join(source, entry.Name()), destination).CombinedOutput(); e != nil {
			return fmt.Errorf("incomplete recovery copy at %s: %w: %s", destination, e, out)
		}
	}
	top, err := git(destination, "rev-parse", "--show-toplevel")
	if err != nil {
		return err
	}
	if top != destination {
		return fmt.Errorf("copied Git checkout points outside %s", destination)
	}
	copied, err := git(destination, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	if copied != head {
		return fmt.Errorf("HEAD changed during recovery")
	}
	_, err = git(destination, "fsck", "--full", "--no-dangling")
	return err
}
