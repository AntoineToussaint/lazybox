package collections

import (
	"context"
	"errors"
	"os"
	"time"
)

// What a workspace member's checkout is, as the health check last found it.
const (
	Healthy = "healthy"
	// SourceMissing: the clone its worktree belongs to is gone. Git cannot
	// open the checkout; Repair re-attaches it (repair.go).
	SourceMissing = "source_missing"
	// ForeignWorktree: the checkout is now a worktree of another repository.
	ForeignWorktree = "foreign_worktree"
	// SeparateClone: a whole clone took the checkout's place.
	SeparateClone = "separate_clone"
	// LinkMissing: the checkout's .git link is gone or names a removed entry.
	LinkMissing = "link_missing"
	// FolderMissing: the checkout's folder is gone.
	FolderMissing = "folder_missing"
	// Broken: Git refuses the checkout for another reason (Detail says it).
	Broken = "broken"
)

// MemberHealth is one member's state: why a workspace repository cannot be
// used, in plain words, and whether Repair can bring it back.
type MemberHealth struct {
	Member     string
	State      string
	Detail     string
	Repairable bool
}

// healthEntry is the last check of one workspace.
type healthEntry struct {
	members []MemberHealth
	at      time.Time
}

// Health is the last check of workspace id, nil when it was never checked.
// It never runs Git: requests read it; CheckHealth fills it.
func (m *Manager) Health(id string) []MemberHealth {
	m.healthMu.Lock()
	defer m.healthMu.Unlock()
	entry, ok := m.health[id]
	if !ok {
		return nil
	}
	return append([]MemberHealth(nil), entry.members...)
}

// CheckHealth classifies every member of a ready workspace, with a bounded
// number of local Git calls per member and no network, and keeps the result
// for Health. A workspace that is not ready is forgotten.
func (m *Manager) CheckHealth(ctx context.Context, id string) ([]MemberHealth, error) {
	m.mu.Lock()
	c, ok := m.items[id]
	var err error
	if !ok {
		err = os.ErrNotExist
	} else {
		c, err = m.refreshStandaloneLocked(ctx, c)
	}
	m.mu.Unlock()
	if err != nil {
		if !ok {
			m.ForgetHealth(id)
		}
		return nil, err
	}
	if c.State != "ready" {
		m.ForgetHealth(id)
		return nil, nil
	}
	members := make([]MemberHealth, 0, len(c.Members))
	for _, member := range c.Members {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		members = append(members, m.memberHealth(ctx, c, member))
		// A check cut short (its deadline, the Runner closing) says nothing
		// of the member: Git was stopped, the checkout is not broken.
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	m.healthMu.Lock()
	m.health[id] = healthEntry{members: members, at: time.Now()}
	m.healthMu.Unlock()
	return append([]MemberHealth(nil), members...), nil
}

// CheckAllHealth checks every ready workspace (at Runner start), each within
// its own time limit: a slow one never costs the others their check.
func (m *Manager) CheckAllHealth(ctx context.Context, each time.Duration) {
	for _, c := range m.List() {
		if ctx.Err() != nil {
			return
		}
		one, cancel := context.WithTimeout(ctx, each)
		_, _ = m.CheckHealth(one, c.ID)
		cancel()
	}
}

// ForgetHealth drops a workspace's last check: it changed, or it is gone.
func (m *Manager) ForgetHealth(id string) {
	m.healthMu.Lock()
	delete(m.health, id)
	m.healthMu.Unlock()
}

// memberHealth classifies one member, most specific cause first.
func (m *Manager) memberHealth(ctx context.Context, c Collection, member Member) MemberHealth {
	h := MemberHealth{Member: member.Name, State: Healthy}
	// A source that came back since the Runner started serves this check and
	// every request after it, so healthy here means a session can attach.
	m.mu.Lock()
	m.reopenLocked(ctx, member.RepositoryID)
	m.mu.Unlock()
	if _, err := os.Lstat(member.Path); errors.Is(err, os.ErrNotExist) {
		h.State, h.Detail = FolderMissing, "its folder is gone from the workspace."
		return h
	}
	err := m.validate(ctx, member)
	if err == nil {
		return h
	}
	// What stands in the checkout's place first, as deleting the workspace
	// decides (FinishDeletion): with its source gone too, a clone there is
	// still a clone Git opens, and its commits may be nowhere else.
	switch {
	case func() bool { _, ok := foreignWorktree(c, member); return ok }():
		other, _ := foreignWorktree(c, member)
		h.State, h.Detail = ForeignWorktree, "its checkout now belongs to another repository ("+other+")."
	case func() bool { _, ok := m.separateClone(ctx, c, member); return ok }():
		h.State, h.Detail = SeparateClone, "a separate clone took the place of its checkout."
	case missingMemberSource(c, member):
		h.State = SourceMissing
		h.Detail = "the clone it belongs to (" + member.CommonDir + ") is gone, so Git cannot open it."
		_, h.Repairable = m.planRepair(ctx, c, member)
	case missingWorktreeLink(member.Path, member.CommonDir):
		h.State, h.Detail = LinkMissing, "its link to Git is missing."
	default:
		h.State, h.Detail = Broken, "Git refuses it: "+err.Error()+"."
	}
	return h
}
