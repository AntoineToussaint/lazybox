package collections

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/gitidentity"
)

// standaloneRoot verifies storage, not branch state: a detached HEAD or a
// rebase is still a usable checkout. No Git files or processes are changed.
func (m *Manager) standaloneRoot(ctx context.Context, path string) bool {
	if resolvedPath(path) != path {
		return false
	}
	info, err := os.Lstat(filepath.Join(path, ".git"))
	if err != nil || !info.IsDir() {
		return false
	}
	top, err := m.git(ctx, path, "rev-parse", "--show-toplevel")
	if err != nil || top != path {
		return false
	}
	common, err := m.git(ctx, path, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil || resolvedPath(common) != filepath.Join(path, ".git") {
		return false
	}
	admin, err := m.git(ctx, path, "rev-parse", "--absolute-git-dir")
	return err == nil && resolvedPath(admin) == filepath.Join(path, ".git")
}

// refreshStandaloneLocked recognizes a matching clone in an already usable
// workspace. Only Runner metadata changes; its index, refs, files and live
// terminals stay untouched. The caller holds m.mu (or is loading the store).
func (m *Manager) refreshStandaloneLocked(ctx context.Context, c Collection) (Collection, error) {
	if c.State != "ready" {
		return c, nil
	}
	changed := false
	c = clone(c)
	for i, member := range c.Members {
		if member.Path != filepath.Join(c.Root, member.Name) || !m.standaloneRoot(ctx, member.Path) {
			continue
		}
		repo, ok := m.repos[member.RepositoryID]
		if !ok {
			continue
		}
		origin, _ := m.git(ctx, member.Path, "config", "--get", "remote.origin.url")
		want := gitidentity.GitHubName(repo.SourceURL)
		if want != "" {
			if gitidentity.GitHubName(origin) != want {
				continue
			}
		} else if resolvedPath(repo.Path) != member.Path {
			continue
		}

		next := member
		next.Standalone, next.Ready, next.CommonDir = true, true, filepath.Join(member.Path, ".git")
		next.StandaloneIdentity = gitidentity.Repository(next.CommonDir, origin)
		if branch, err := m.git(ctx, member.Path, "symbolic-ref", "--short", "HEAD"); err == nil {
			next.Branch = branch
		}
		if next != member {
			c.Members[i] = next
			changed = true
		}
	}
	if err := ctx.Err(); err != nil {
		return c, err
	}
	if changed {
		if err := m.save(c); err != nil {
			return c, err
		}
	}
	return c, nil
}

// A clone owns its history, unlike a disposable linked worktree. Disposing it
// must never strand a second checkout that still uses its Git store.
func (m *Manager) cloneHasDependents(ctx context.Context, member Member) error {
	out, err := m.git(ctx, member.Path, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return err
	}
	for _, field := range strings.Split(out, "\x00") {
		path, ok := strings.CutPrefix(field, "worktree ")
		if !ok {
			continue
		}
		if resolvedPath(path) != member.Path {
			return errors.New("other checkouts still depend on this clone; keep it until those checkouts are moved or removed")
		}
	}
	for _, workspace := range m.items {
		if workspace.State == "deleted" {
			continue
		}
		for _, other := range workspace.Members {
			if other.Path != member.Path && other.CommonDir == filepath.Join(member.Path, ".git") {
				return errors.New("another workspace still depends on this clone's Git history")
			}
		}
	}
	return nil
}
