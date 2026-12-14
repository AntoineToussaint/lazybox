package collections

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/gitidentity"
)

var checkpointCommit = regexp.MustCompile(`^[a-f0-9]{40}([a-f0-9]{24})?$`)

// CheckpointSource retains clone-local checkpoint objects when a separate
// workspace is requested. It never writes to the clone or canonical home.
// Ordinary linked worktrees already share their checkpoints with their source.
func (m *Manager) CheckpointSource(ctx context.Context, id, name, commit string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return "", errors.New("workspace manager closed")
	}
	c, ok := m.items[id]
	if !ok {
		return "", os.ErrNotExist
	}
	var err error
	c, err = m.refreshStandaloneLocked(ctx, c)
	if err != nil {
		return "", err
	}
	for _, member := range c.Members {
		if member.Name != name || !member.Ready {
			continue
		}
		if err := m.validate(ctx, member); err != nil {
			return "", err
		}
		if !member.Standalone {
			return member.RepositoryID, nil
		}
		if !checkpointCommit.MatchString(commit) {
			return "", errors.New("checkpoint requires a full commit ID")
		}
		if _, err := m.git(ctx, member.Path, "cat-file", "-e", commit+"^{commit}"); err != nil {
			return "", err
		}
		root, err := filepath.EvalSymlinks(m.sourcesRoot)
		if err != nil || Within(m.root, root) {
			return "", errors.New("checkpoint forks require the Runner's retained source folder")
		}
		key := gitidentity.ID(member.CommonDir) + "-checkpoints"
		source, exists := m.repos[key]
		if !exists {
			if len(m.repos) >= 512 {
				return "", errors.New("repository library capacity reached")
			}
			source = m.repos[member.RepositoryID]
			source.ID, source.Path, source.Hidden = key, filepath.Join(root, key, "source.git"), true
			source.Home, _ = m.home(member.RepositoryID)
			source.Unavailable = ""
		}
		if _, err := os.Stat(source.Path); errors.Is(err, os.ErrNotExist) {
			if err := os.MkdirAll(filepath.Dir(source.Path), 0700); err != nil {
				return "", err
			}
			temporary := source.Path + ".preparing-" + randomSuffix()
			defer os.RemoveAll(temporary)
			if _, err := m.git(ctx, root, "init", "--bare", temporary); err != nil {
				return "", err
			}
			if err := writeOwnership(temporary, source.Path, source); err != nil {
				return "", err
			}
			if err := os.Rename(temporary, source.Path); err != nil {
				return "", err
			}
		} else if err != nil {
			return "", err
		} else if !ownedCopy(source.Path, key) {
			return "", errors.New("checkpoint source folder is not owned by Lazybox")
		}
		origin, _ := m.git(ctx, member.Path, "config", "--get", "remote.origin.url")
		if origin == "" {
			origin = source.SourceURL
		}
		if origin != "" && !filepath.IsAbs(origin) && !strings.Contains(origin, ":") {
			origin = filepath.Join(member.Path, origin)
		}
		if origin != "" {
			if _, err := m.git(ctx, source.Path, "config", "remote.origin.url", origin); err != nil {
				return "", err
			}
			if _, err := m.git(ctx, source.Path, "config", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*"); err != nil {
				return "", err
			}
		}
		if _, err := m.git(ctx, source.Path, "fetch", "--no-tags", "--no-write-fetch-head", "--", member.Path, commit+":refs/lazybox/forks/"+commit, "+refs/remotes/origin/*:refs/remotes/origin/*"); err != nil {
			return "", err
		}
		if ref, err := m.git(ctx, member.Path, "symbolic-ref", "refs/remotes/origin/HEAD"); err == nil {
			if _, err := m.git(ctx, source.Path, "symbolic-ref", "refs/remotes/origin/HEAD", ref); err != nil {
				return "", err
			}
		}
		if !exists {
			list := []Repository{source}
			for _, repo := range m.repos {
				list = append(list, repo)
			}
			if err := m.saveRepositories(list); err != nil {
				return "", err
			}
			m.repos[key], m.common[key] = source, source.Path
		}
		return key, nil
	}
	return "", errors.New("checkpoint member is unavailable")
}
