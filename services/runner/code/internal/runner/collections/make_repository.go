package collections

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// A workspace is made of Git worktrees, so a folder joins one as a
// repository. A plain folder (no Git at all) or a Git repository without a
// first commit can still join: when the person agrees, MakeRepository turns
// it into a repository in place: `git init` and a first commit of its files.
// Nothing else changes: no remote, no file moved or rewritten.

// maxFolderFiles bounds the files a first commit takes in. A folder larger
// than this is more likely a home or a drive than a project, and committing
// it would take minutes; the person can add a .gitignore or choose a smaller
// folder.
var maxFolderFiles = 50000

// staging, when a test sets it, runs as MakeRepository starts staging.
var staging func(*Manager)

// ErrPlainFolder says a folder is not a Git repository (yet).
var ErrPlainFolder = errors.New("that folder is not a Git repository yet; Lazybox can make it one")

// PlainFolder reports whether path is a folder Lazybox can make a
// repository: a folder outside any Git repository, or the root of a Git
// repository that has no commit yet.
func (m *Manager) PlainFolder(ctx context.Context, path string) bool {
	m.mu.Lock()
	canonical, err := m.makeableFolder(path)
	m.mu.Unlock()
	if err != nil {
		return false
	}
	top, err := m.git(ctx, canonical, "rev-parse", "--show-toplevel")
	if err != nil {
		return true
	}
	if top, err = filepath.EvalSymlinks(top); err != nil || top != canonical {
		return false
	}
	_, err = m.git(ctx, canonical, "rev-parse", "--verify", "HEAD^{commit}")
	return err != nil
}

// MakeRepository makes the folder at path a Git repository with a first
// commit of every file in it, honouring a .gitignore it already has. A folder
// already a repository with a commit is left as it is. A folder inside
// another repository, the home folder or one of its parents, the
// filesystem's root and Lazybox's own folders are refused. When the commit
// fails, a .git it created is removed again.
//
// Staging a large folder can take a while, so it runs outside m.mu: other
// workspace work goes on, and making repositories runs one at a time.
func (m *Manager) MakeRepository(ctx context.Context, path string) error {
	m.making.Lock()
	defer m.making.Unlock()
	m.mu.Lock()
	closed := m.closed
	canonical, err := m.makeableFolder(path)
	m.mu.Unlock()
	if closed {
		return errors.New("workspace manager closed")
	}
	if err != nil {
		return err
	}
	created := false
	if top, err := m.git(ctx, canonical, "rev-parse", "--show-toplevel"); err == nil {
		if top, err = filepath.EvalSymlinks(top); err != nil || top != canonical {
			return fmt.Errorf("that folder is inside the Git repository %s: add that repository instead", top)
		}
		if _, err = m.git(ctx, canonical, "rev-parse", "--verify", "HEAD^{commit}"); err == nil {
			return nil // Already a repository with history.
		}
	} else {
		if _, err := os.Lstat(filepath.Join(canonical, ".git")); err == nil {
			return errors.New("that folder has a .git entry Git cannot read; repair or remove it first")
		}
		if _, err := m.git(ctx, canonical, "init", "--quiet", "--initial-branch=main"); err != nil {
			return fmt.Errorf("could not make that folder a Git repository: %w", err)
		}
		created = true
	}
	// A failure leaves the folder as it was: a .git begun here is removed; a
	// repository that had no commit gets its own index (what it had staged)
	// back.
	index, _ := m.git(ctx, canonical, "rev-parse", "--path-format=absolute", "--git-path", "index")
	saved, readErr := os.ReadFile(index)
	undo := func(err error) error {
		switch {
		case created:
			_ = os.RemoveAll(filepath.Join(canonical, ".git"))
		case index != "" && readErr == nil:
			_ = os.WriteFile(index, saved, 0o644)
		case index != "" && errors.Is(readErr, os.ErrNotExist):
			_ = os.Remove(index)
		}
		return err
	}
	// Count what the first commit would take, as Git sees it: the folder's
	// own .gitignore applies.
	files := &fileCounter{limit: maxFolderFiles}
	if err := m.gitOutput(ctx, canonical, files, "ls-files", "--others", "--exclude-standard", "-z"); err != nil || files.n > files.limit {
		if files.n > files.limit {
			return undo(fmt.Errorf("that folder holds more than %d files; add a .gitignore for what should not be committed, or choose a smaller folder", maxFolderFiles))
		}
		return undo(fmt.Errorf("could not list the folder's files: %w", err))
	}
	if staging != nil {
		staging(m)
	}
	if _, err := m.git(ctx, canonical, "add", "--all"); err != nil {
		return undo(fmt.Errorf("could not stage the folder's files: %w", err))
	}
	// The person's own Git identity signs the commit; without one, the
	// commit names Lazybox so it does not fail on a fresh machine.
	commit := []string{}
	if email, _ := m.git(ctx, canonical, "config", "user.email"); email == "" {
		commit = append(commit, "-c", "user.name=Lazybox", "-c", "user.email=lazybox@localhost")
	}
	commit = append(commit, "commit", "--quiet", "--allow-empty", "--no-verify", "--no-gpg-sign", "-m", "Initial commit", "-m", "Lazybox made this folder a Git repository so it can join a workspace.")
	if _, err := m.git(ctx, canonical, commit...); err != nil {
		return undo(fmt.Errorf("could not make the first commit: %w", err))
	}
	return nil
}

// makeableFolder resolves path and refuses one Lazybox must never make a
// repository of. The caller holds m.mu (it reads the Runner's folders).
func (m *Manager) makeableFolder(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", errors.New("choose an absolute folder path on the Runner")
	}
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", errors.New("that folder does not exist on the Runner")
	}
	info, err := os.Stat(canonical)
	if err != nil || !info.IsDir() {
		return "", errors.New("choose a folder, not a file")
	}
	if filepath.Dir(canonical) == canonical {
		return "", errors.New("Lazybox does not make the filesystem's root a repository")
	}
	if home, err := os.UserHomeDir(); err == nil {
		if resolved, err := filepath.EvalSymlinks(home); err == nil {
			home = resolved
		}
		if Within(canonical, home) {
			return "", errors.New("Lazybox does not make your home folder, or a folder that contains it, a repository: choose a project folder")
		}
	}
	own := []string{m.root}
	if m.sourcesRoot != "" {
		own = append(own, filepath.Dir(m.sourcesRoot)) // The Runner's state.
	}
	for _, dir := range own {
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			dir = resolved
		}
		if Within(dir, canonical) || Within(canonical, dir) {
			return "", errors.New("that folder is one of Lazybox's own folders")
		}
	}
	return canonical, nil
}

// fileCounter counts NUL-terminated paths and stops Git past limit.
type fileCounter struct{ n, limit int }

func (c *fileCounter) Write(p []byte) (int, error) {
	c.n += bytes.Count(p, []byte{0})
	if c.n > c.limit {
		return 0, errors.New("too many files")
	}
	return len(p), nil
}
