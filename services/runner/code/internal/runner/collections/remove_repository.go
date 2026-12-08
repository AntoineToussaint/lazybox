package collections

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// ActiveRepositoryRemovalOwner identifies the execution fencing checkout removal.
type ActiveRepositoryRemovalOwner struct {
	ExecutionID string
}

func (e *ActiveRepositoryRemovalOwner) Error() string {
	return fmt.Sprintf("End active workspace session %s before removing a repository.", e.ExecutionID)
}

// RemoveRepositoryMember removes a clean worktree from a ready workspace and
// retains its branch and source repository. The manager lock fences attachment.
// If provided, forgetRuntime clears checkout-specific runtime records after
// Git removes the checkout and before the workspace record is committed.
func (m *Manager) RemoveRepositoryMember(ctx context.Context, id, name string, active func(string) bool, forgetRuntime func() error) (Collection, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.items[id]
	if !ok {
		return Collection{}, os.ErrNotExist
	}
	if m.closed {
		return Collection{}, errors.New("collection manager closed")
	}
	// A workspace whose setup failed (or was interrupted: provisioning runs
	// under m.mu) can drop the repository that broke it; that is how it recovers.
	unfinished := c.State == "failed" || c.State == "creating"
	if c.State != "ready" && !unfinished {
		return Collection{}, fmt.Errorf("workspace is %s; repositories cannot be removed from it", c.State)
	}
	if c.OwnershipUncertain {
		return Collection{}, errors.New("confirm which sessions still run in this workspace before removing a repository")
	}
	i := slices.IndexFunc(c.Members, func(member Member) bool { return member.Name == name })
	if i < 0 {
		return Collection{}, fmt.Errorf("worktree %q: %w", name, os.ErrNotExist)
	}
	for _, owner := range c.OwnerExecutionIDs {
		if active(owner) {
			return Collection{}, &ActiveRepositoryRemovalOwner{ExecutionID: owner}
		}
	}
	root, err := filepath.EvalSymlinks(c.Root)
	if err != nil || root != c.Root || !validRoot(m.root, c) {
		return Collection{}, errors.New("workspace root moved or replaced; cleanup refused")
	}
	member := c.Members[i]
	if _, isClone := m.separateClone(ctx, c, member); isClone {
		return Collection{}, errors.New("this checkout is a standalone clone and owns its history; removing it needs the workspace deletion dialog's explicit discard choice")
	}
	if _, err := os.Lstat(member.Path); !errors.Is(err, os.ErrNotExist) {
		if err = m.validate(ctx, member); err != nil {
			return Collection{}, err
		}
		branch, err := m.git(ctx, member.Path, "symbolic-ref", "HEAD")
		if err != nil || !strings.HasPrefix(branch, "refs/heads/") {
			return Collection{}, errors.New("switch to a local branch before removing this worktree")
		}
		unsaved, err := m.unsavedHistory(ctx, member.Path)
		if err != nil {
			return Collection{}, err
		}
		if unsaved != "" {
			return Collection{}, fmt.Errorf("%s; finish or abort it before removing this worktree", unsaved)
		}
		reason, err := m.worktreeFileReason(ctx, member.Path)
		if err != nil {
			return Collection{}, err
		}
		if reason != "" {
			return Collection{}, fmt.Errorf("worktree contains %s; move or commit them before removing this repository", reason)
		}
	}
	if err := m.removeWorktree(ctx, member, false); err != nil {
		return Collection{}, err
	}
	if forgetRuntime != nil {
		if err := forgetRuntime(); err != nil {
			return Collection{}, err
		}
	}
	c = clone(c)
	c.Members = slices.Delete(c.Members, i, i+1)
	if err := m.save(c); err != nil {
		return Collection{}, err
	}
	if unfinished {
		// The removal stands either way. If the rest of the plan still cannot
		// finish, the record keeps "failed" and the new reason for the person.
		c, _ = m.provision(ctx, c)
	}
	return c, nil
}
