package collections

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// MemberRepair offers to repair a member whose source copy is gone (an old
// clone location, a deleted folder) when the same repository is registered
// again: its checkout becomes a worktree of the current copy, keeping its
// branch and every file in it.
type MemberRepair struct {
	Member     string
	Repository string
	// FromBase: the branch exists only in the vanished copy (never pushed),
	// so the repair starts it again at the workspace's base. Its files stay,
	// as changes; commits made on it in the vanished copy cannot come back.
	FromBase bool
	// Reclone: no registered copy of the repository is left at all (its
	// own source folder was deleted). ReviveRepository clones it again from
	// its recorded source URL, to its recorded path, and re-attaches every
	// workspace that uses it; RepairMember alone refuses (ErrNeedsReclone).
	Reclone bool
	Reason  string
}

// ErrNeedsReclone: the member's repository has no copy left to repair it
// from; ReviveRepository clones it again first.
var ErrNeedsReclone = errors.New("no copy of this repository is left: it must be cloned again from its source")

// repairPlan is how one member is repaired: which registration takes it, and
// what its branch starts from there.
type repairPlan struct {
	MemberRepair
	clone bool
	repo  Repository
	start []string // git worktree add arguments after --no-checkout
}

// planRepair finds the current registration of a member's repository when
// its source copy is gone. The same repository is the same identity: its
// GitHub name, the only one that survives the copy (the vanished copy's Git
// directory cannot be read).
func (m *Manager) planRepair(ctx context.Context, c Collection, member Member) (repairPlan, bool) {
	if plan, ok := m.planCloneRepair(ctx, c, member); ok {
		return plan, true
	}
	if !missingWorktreeLink(member.Path, member.CommonDir) {
		return repairPlan{}, false
	}
	gone := missingMemberSource(c, member)
	m.mu.Lock()
	// A registration whose folder came back is a candidate again.
	for id := range m.repos {
		m.reopenLocked(ctx, id)
	}
	want := m.identity(member.RepositoryID)
	own := m.repos[member.RepositoryID]
	ownCommon := m.common[member.RepositoryID]
	var current Repository
	if gone {
		for id, r := range m.repos {
			if id != member.RepositoryID && !r.Hidden && r.Unavailable == "" && m.common[id] != "" && m.identity(id) == want {
				current = r
				break
			}
		}
	} else if own.ID != "" && ownCommon != "" && ownCommon == resolvedPath(member.CommonDir) {
		// Its own source is back (cloned again, or restored) but Git's
		// record of this checkout in it is gone: it is re-attached there.
		current = own
	}
	m.mu.Unlock()
	if gone && current.ID == "" && revivable(own, member) {
		return repairPlan{MemberRepair: MemberRepair{Member: member.Name, Repository: repositoryLabel(own), Reclone: true,
			Reason: member.Name + ": no copy of " + repositoryLabel(own) + " is left (its folder " + own.Path + " is gone). Repairing clones it again from " + own.SourceURL + " and re-attaches every workspace that uses it, keeping every file in their checkouts."}}, true
	}
	if current.ID == "" || strings.HasPrefix(want, "unavailable:") {
		return repairPlan{}, false
	}
	if current.ID == member.RepositoryID {
		// Still registered there: Git's own worktree repair applies, not this.
		if registered, err := m.registeredWorktree(ctx, current, member.Path); err != nil || registered {
			return repairPlan{}, false
		}
	}
	p := repairPlan{MemberRepair: MemberRepair{Member: member.Name, Repository: repositoryLabel(current)}, repo: current}
	branch := member.Branch
	switch {
	case m.hasRef(ctx, current.Path, "refs/heads/"+branch):
		p.start = []string{"--", "", branch}
		p.Reason = member.Name + ": its source copy is gone; " + p.Repository + " has its branch " + branch + ". Repairing makes the checkout a worktree of it again and keeps every file in it."
	case m.hasRef(ctx, current.Path, "refs/remotes/origin/"+branch):
		p.start = []string{"-b", branch, "--", "", "origin/" + branch}
		p.Reason = member.Name + ": its source copy is gone; " + p.Repository + " has its branch " + branch + " on origin. Repairing makes the checkout a worktree of it again and keeps every file in it."
	case member.BaseCommit != "" && m.hasRef(ctx, current.Path, member.BaseCommit+"^{commit}"):
		p.FromBase = true
		p.start = []string{"-b", branch, "--", "", member.BaseCommit}
		p.Reason = member.Name + ": its source copy is gone, and its branch " + branch + " was never pushed: commits made on it only there cannot be recovered. Repairing starts " + branch + " again at the workspace's base in " + p.Repository + " and keeps every file in the checkout, as changes."
	default:
		return repairPlan{}, false
	}
	return p, true
}

func (m *Manager) hasRef(ctx context.Context, repo, ref string) bool {
	_, err := m.git(ctx, repo, "rev-parse", "--verify", "--quiet", ref)
	return err == nil
}

// RepairMember makes a member whose source copy is gone a worktree of the
// repository's current registration, in place: the checkout's files are never
// written (Git's record is created beside them and moved in), its branch comes
// from the current copy, and what differs from it stays as changes. Starting
// the branch again at the workspace's base, because it was never pushed,
// needs fromBase.
func (m *Manager) RepairMember(ctx context.Context, id, name string, fromBase bool, active ...func(string) bool) (Collection, error) {
	m.mu.Lock()
	c, ok := m.items[id]
	if !ok {
		m.mu.Unlock()
		return Collection{}, os.ErrNotExist
	}
	c = clone(c)
	m.mu.Unlock()
	if c.State != "ready" {
		return Collection{}, errors.New("only a ready workspace is repaired")
	}
	at := -1
	for i, member := range c.Members {
		if member.Name == name {
			at = i
		}
	}
	if at < 0 {
		return Collection{}, fmt.Errorf("%s: no such repository in this workspace", name)
	}
	member := c.Members[at]
	if member.Ready && m.validate(ctx, member) == nil {
		return c, nil
	}
	plan, ok := m.planRepair(ctx, c, member)
	if plan.clone {
		var running func(string) bool
		if len(active) > 0 {
			running = active[0]
		}
		return m.repairCloneMember(ctx, id, name, running)
	}
	if !ok {
		return Collection{}, fmt.Errorf("%s: nothing to repair, or no registered copy of its repository has its branch or base", name)
	}
	if plan.Reclone {
		return Collection{}, fmt.Errorf("%s: %w", name, ErrNeedsReclone)
	}
	if plan.FromBase && !fromBase {
		return Collection{}, errors.New(plan.Reason)
	}
	link := filepath.Join(member.Path, ".git")
	if info, err := os.Lstat(link); err != nil || !info.Mode().IsRegular() {
		return Collection{}, fmt.Errorf("%s: its Git link is not a worktree's; repair refused", name)
	}
	previous, err := os.ReadFile(link)
	if err != nil {
		return Collection{}, err
	}
	// Git's record of the worktree is made beside the checkout, never in it.
	suffix := make([]byte, 6)
	_, _ = rand.Read(suffix)
	staging := filepath.Join(c.Root, "."+member.Name+".repair-"+hex.EncodeToString(suffix))
	args := append([]string{"worktree", "add", "--no-checkout"}, plan.start...)
	for i, arg := range args {
		if arg == "" {
			args[i] = staging
		}
	}
	if _, err = m.git(ctx, plan.repo.Path, args...); err != nil {
		return Collection{}, fmt.Errorf("%s: could not register the checkout in %s: %w", name, plan.Repository, err)
	}
	undo := func() {
		_ = os.WriteFile(link, previous, 0644)
		_, _ = m.git(context.WithoutCancel(ctx), plan.repo.Path, "worktree", "remove", "--force", "--", staging)
		_ = os.RemoveAll(staging)
		_, _ = m.git(context.WithoutCancel(ctx), plan.repo.Path, "worktree", "prune")
	}
	if err = os.Rename(filepath.Join(staging, ".git"), link); err != nil {
		undo()
		return Collection{}, err
	}
	// Git points the record at the checkout's own path; the staging folder is empty.
	if _, err = m.git(ctx, plan.repo.Path, "worktree", "repair", "--", member.Path); err != nil {
		undo()
		return Collection{}, fmt.Errorf("%s: could not move Git's record to the checkout: %w", name, err)
	}
	_ = os.Remove(staging)
	// The index follows the branch; the files stay exactly as they were.
	if _, err = m.git(ctx, member.Path, "reset", "--quiet"); err != nil {
		undo()
		return Collection{}, err
	}
	m.mu.Lock()
	common := m.common[plan.repo.ID]
	m.mu.Unlock()
	member.RepositoryID, member.CommonDir = plan.repo.ID, common
	if err = m.validate(ctx, member); err != nil {
		undo()
		return Collection{}, fmt.Errorf("%s: the repaired checkout did not verify: %w", name, err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	stored, ok := m.items[id]
	if !ok || stored.State != "ready" {
		return Collection{}, errors.New("the workspace changed during the repair; retry")
	}
	stored = clone(stored)
	stored.Members[at] = member
	if err = m.save(stored); err != nil {
		return Collection{}, err
	}
	return clone(m.items[id]), nil
}

func repositoryLabel(r Repository) string {
	if r.Name != "" {
		return r.Name
	}
	return r.ID
}
