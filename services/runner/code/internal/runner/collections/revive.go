package collections

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/gitidentity"
)

// SourceCloner makes a bare copy of r's source at destination: the Runner's
// repository importer (repositories.Importer.Reviver, with the account's
// token), so a revived copy is made exactly as an imported one is.
type SourceCloner func(ctx context.Context, r Repository, destination string) error

// MemberRevival is what one workspace got back when its repository was
// cloned again.
type MemberRevival struct {
	CollectionID string
	Workspace    string
	Member       string
	Branch       string
	// FromBase: the branch was never pushed, so it starts again at the
	// workspace's base; Changes counts what its files hold beyond it.
	FromBase bool
	Changes  int
	// Skipped says why this member was left as it was (consent needed to
	// start its branch again at the base, or the repair failed).
	Skipped string
}

// RepositoryRevival reports a repository cloned again and the workspaces
// re-attached to it.
type RepositoryRevival struct {
	Repository string
	Path       string
	Source     string
	Cloned     bool
	Members    []MemberRevival
}

// ReviveRepository brings back a repository whose registered copy was
// deleted, for every workspace that uses it: it clones the repository again
// from its recorded source URL to its recorded path (so the workspaces'
// records, which name that path, hold again), then makes each of their
// checkouts a worktree of it again, as RepairMember does. A checkout's files
// are never written. One call serves every affected workspace and can be
// repeated: a copy already back is used as it is. A folder at the recorded
// path that is not that repository is refused, never replaced.
func (m *Manager) ReviveRepository(ctx context.Context, collectionID, memberName string, cloner SourceCloner, fromBase bool) (RepositoryRevival, error) {
	if cloner == nil {
		return RepositoryRevival{}, errors.New("no cloner to fetch the repository with")
	}
	m.mu.Lock()
	c, ok := m.items[collectionID]
	var member Member
	found := false
	for _, candidate := range c.Members {
		if candidate.Name == memberName {
			member, found = candidate, true
		}
	}
	r := m.repos[member.RepositoryID]
	m.mu.Unlock()
	if !ok {
		return RepositoryRevival{}, os.ErrNotExist
	}
	if !found || r.ID == "" {
		return RepositoryRevival{}, fmt.Errorf("%s: no such repository in this workspace", memberName)
	}
	if r.SourceURL == "" {
		return RepositoryRevival{}, fmt.Errorf("%s: its repository has no recorded source to clone again from", memberName)
	}
	if !revivable(r, member) {
		return RepositoryRevival{}, fmt.Errorf("%s: its workspace does not name its repository's registered copy; repair it from the registered copy instead", memberName)
	}
	// One revival at a time: two windows asking at once clone once.
	m.reviving.Lock()
	defer m.reviving.Unlock()
	out := RepositoryRevival{Repository: repositoryLabel(r), Path: r.Path, Source: r.SourceURL}
	if _, err := os.Lstat(r.Path); errors.Is(err, os.ErrNotExist) {
		if err := m.cloneSource(ctx, r, cloner); err != nil {
			return out, err
		}
		out.Cloned = true
	} else if err != nil {
		return out, err
	}
	// Whatever is at the recorded path now must be that repository.
	probe := r
	common, err := m.openRepository(ctx, &probe)
	if err != nil {
		return out, fmt.Errorf("%s holds no Git repository; it is left as it is: %w", r.Path, err)
	}
	if common != resolvedPath(member.CommonDir) {
		return out, fmt.Errorf("%s resolves to %s, not the copy its workspaces name; it is left as it is", r.Path, common)
	}
	origin, _ := m.git(ctx, common, "config", "--get", "remote.origin.url")
	if !sameSource(origin, r.SourceURL) {
		return out, fmt.Errorf("%s is a copy of %q, not of %s; it is left as it is", r.Path, origin, r.SourceURL)
	}
	m.mu.Lock()
	probe.Unavailable = ""
	m.repos[r.ID], m.common[r.ID] = m.resolveRepositorySource(ctx, probe), common
	type target struct{ id, name, workspace string }
	var targets []target
	for _, ws := range m.items {
		if ws.State != "ready" {
			continue
		}
		for _, candidate := range ws.Members {
			if candidate.RepositoryID == r.ID && resolvedPath(candidate.CommonDir) == common {
				targets = append(targets, target{ws.ID, candidate.Name, ws.Name})
			}
		}
	}
	m.mu.Unlock()
	for _, t := range targets {
		got := MemberRevival{CollectionID: t.id, Workspace: t.workspace, Member: t.name}
		m.mu.Lock()
		ws := clone(m.items[t.id])
		m.mu.Unlock()
		var current Member
		for _, candidate := range ws.Members {
			if candidate.Name == t.name {
				current = candidate
			}
		}
		got.Branch = current.Branch
		plan, needed := m.planRepair(ctx, ws, current)
		if !needed {
			// Already a worktree of it (an earlier revival, or never broken).
			if err := m.validate(ctx, current); err != nil {
				got.Skipped = "it could not be checked: " + err.Error()
			}
			out.Members = append(out.Members, got)
			continue
		}
		got.FromBase = plan.FromBase
		if plan.FromBase && !fromBase {
			got.Skipped = plan.Reason
			out.Members = append(out.Members, got)
			continue
		}
		repaired, err := m.RepairMember(ctx, t.id, t.name, fromBase)
		if err != nil {
			got.Skipped = err.Error()
			out.Members = append(out.Members, got)
			continue
		}
		for _, candidate := range repaired.Members {
			if candidate.Name == t.name {
				if status, err := m.git(ctx, candidate.Path, "status", "--porcelain"); err == nil && status != "" {
					got.Changes = len(strings.Split(status, "\n"))
				}
			}
		}
		out.Members = append(out.Members, got)
	}
	return out, nil
}

// cloneSource clones r again beside its recorded path and moves the copy
// into place, so a failed clone leaves nothing where the workspaces look.
func (m *Manager) cloneSource(ctx context.Context, r Repository, cloner SourceCloner) error {
	parent := filepath.Dir(r.Path)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	staging, err := os.MkdirTemp(parent, "."+filepath.Base(r.Path)+".revive-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	staged := filepath.Join(staging, "source.git")
	if err := cloner(ctx, r, staged); err != nil {
		return fmt.Errorf("could not clone %s again: %w", r.SourceURL, err)
	}
	if err := os.Rename(staged, r.Path); err != nil {
		if _, statErr := os.Lstat(r.Path); statErr == nil {
			return fmt.Errorf("%s appeared while the repository was cloned; it is left as it is", r.Path)
		}
		return err
	}
	return nil
}

// revivable: r has a source to clone from and is the bare copy the member is
// a worktree of (the importer's clones are bare, their path is their Git
// directory), so a bare clone at r.Path gives the member its Git directory
// back.
func revivable(r Repository, member Member) bool {
	if r.SourceURL == "" || !filepath.IsAbs(r.Path) || !filepath.IsAbs(member.CommonDir) {
		return false
	}
	return resolvedPath(r.Path) == resolvedPath(member.CommonDir)
}

// resolvedPath resolves the symbolic links of the longest part of path that
// exists, so a path whose folder is gone compares with one recorded resolved.
func resolvedPath(path string) string {
	path = filepath.Clean(path)
	rest := ""
	for {
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			return filepath.Join(resolved, rest)
		}
		parent := filepath.Dir(path)
		if parent == path {
			return filepath.Join(path, rest)
		}
		rest = filepath.Join(filepath.Base(path), rest)
		path = parent
	}
}

// sameSource compares two origins by repository: GitHub's name when both are
// GitHub's, else the URLs as given.
func sameSource(a, b string) bool {
	if ga, gb := gitidentity.GitHubName(a), gitidentity.GitHubName(b); ga != "" || gb != "" {
		return ga == gb
	}
	return strings.TrimSuffix(strings.TrimSpace(a), "/") == strings.TrimSuffix(strings.TrimSpace(b), "/")
}
