package collections

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// repairFixture is a workspace whose member's source copy was deleted (an old
// clone location Lazybox no longer uses) while the same GitHub repository is
// registered again from a fresh clone: the five module-record-store
// workspaces whose ~/.lazybox/v2/repos source is gone.
func repairFixture(t *testing.T, pushBranch bool) (*Manager, Collection, Member, Repository) {
	t.Helper()
	ctx := context.Background()
	remote := t.TempDir()
	gitTest(t, remote, "init", "--bare", "-b", "main")
	seed := repoTest(t)
	gitTest(t, seed.Path, "remote", "add", "origin", remote)
	gitTest(t, seed.Path, "push", "-q", "origin", "main")
	old := filepath.Join(t.TempDir(), "old-clone")
	gitTest(t, filepath.Dir(old), "clone", "-q", remote, old)
	const github = "https://github.com/acme/widgets"
	m := newTest(t, t.TempDir())
	first, err := m.RegisterRepository(ctx, Repository{ID: "widgets-old", Name: "widgets", Path: old, SourceURL: github})
	if err != nil {
		t.Fatal(err)
	}
	c, err := m.Create(ctx, "vanished-source", specTest(first.ID))
	if err != nil {
		t.Fatal(err)
	}
	member := c.Members[0]
	gitTest(t, member.Path, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "--allow-empty", "-m", "work on the branch")
	if pushBranch {
		gitTest(t, member.Path, "push", "-q", "origin", member.Branch)
	}
	if err := os.WriteFile(filepath.Join(member.Path, "notes.txt"), []byte("not committed"), 0600); err != nil {
		t.Fatal(err)
	}
	// The old clone location goes away; the repository is cloned and registered again.
	if err := os.RemoveAll(old); err != nil {
		t.Fatal(err)
	}
	fresh := filepath.Join(t.TempDir(), "fresh-clone")
	gitTest(t, filepath.Dir(fresh), "clone", "-q", remote, fresh)
	current, _, err := m.ReplaceRepository(ctx, Repository{ID: "widgets-new", Name: "widgets", Path: fresh, SourceURL: github})
	if err != nil {
		t.Fatal(err)
	}
	return m, c, member, current
}

func TestRepairAMemberWhoseSourceCopyVanished(t *testing.T) {
	ctx := context.Background()
	m, c, member, current := repairFixture(t, true)
	preview, err := m.PreviewDeletion(ctx, c.ID, func(string) bool { return false })
	if err != nil || len(preview.Repairs) != 1 || preview.Repairs[0].Member != member.Name || preview.Repairs[0].FromBase {
		t.Fatalf("the preview does not offer the repair: %+v, %v", preview.Repairs, err)
	}
	repaired, err := m.RepairMember(ctx, c.ID, member.Name, false)
	if err != nil {
		t.Fatal(err)
	}
	got := repaired.Members[0]
	if got.RepositoryID != current.ID {
		t.Fatalf("the member still names its vanished source: %+v", got)
	}
	if err := m.validate(ctx, got); err != nil {
		t.Fatalf("the repaired member is not a worktree of the current copy: %v", err)
	}
	if branch := gitTest(t, got.Path, "symbolic-ref", "--short", "HEAD"); branch != member.Branch {
		t.Fatalf("branch %q, want %q", branch, member.Branch)
	}
	if log := gitTest(t, got.Path, "log", "-1", "--format=%s"); log != "work on the branch" {
		t.Fatalf("the branch lost its commit: %q", log)
	}
	if status := gitTest(t, got.Path, "status", "--porcelain"); !strings.Contains(status, "notes.txt") {
		t.Fatalf("the uncommitted file is not kept as a change: %q", status)
	}
	if data, err := os.ReadFile(filepath.Join(got.Path, "notes.txt")); err != nil || string(data) != "not committed" {
		t.Fatalf("the uncommitted file changed: %q, %v", data, err)
	}
	if listed := gitTest(t, current.Path, "worktree", "list", "--porcelain"); !strings.Contains(listed, got.Path) {
		t.Fatalf("the current copy does not list the member:\n%s", listed)
	}
	if after, _ := m.PreviewDeletion(ctx, c.ID, func(string) bool { return false }); len(after.Repairs) != 0 || len(after.Dirty) != 1 {
		t.Fatalf("after the repair the member is an ordinary worktree with changes: %+v", after)
	}
}

// A branch that was never pushed lived only in the vanished copy: repairing
// from the workspace's base needs consent, and keeps the files as changes.
func TestRepairWithAnUnreachableBranchNeedsConsent(t *testing.T) {
	ctx := context.Background()
	m, c, member, _ := repairFixture(t, false)
	preview, _ := m.PreviewDeletion(ctx, c.ID, func(string) bool { return false })
	if len(preview.Repairs) != 1 || !preview.Repairs[0].FromBase || !strings.Contains(preview.Repairs[0].Reason, member.Branch) {
		t.Fatalf("the preview does not say the branch's own commits are gone: %+v", preview.Repairs)
	}
	if _, err := m.RepairMember(ctx, c.ID, member.Name, false); err == nil || !strings.Contains(err.Error(), member.Branch) {
		t.Fatalf("a repair that loses the branch's commits went ahead without consent: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(member.Path, "notes.txt")); err != nil || string(data) != "not committed" {
		t.Fatalf("a refused repair touched the files: %q, %v", data, err)
	}
	repaired, err := m.RepairMember(ctx, c.ID, member.Name, true)
	if err != nil {
		t.Fatal(err)
	}
	got := repaired.Members[0]
	if branch := gitTest(t, got.Path, "symbolic-ref", "--short", "HEAD"); branch != member.Branch {
		t.Fatalf("branch %q, want %q", branch, member.Branch)
	}
	if head := gitTest(t, got.Path, "rev-parse", "HEAD"); head != member.BaseCommit {
		t.Fatalf("repaired from %s, want the base %s", head, member.BaseCommit)
	}
	if data, err := os.ReadFile(filepath.Join(got.Path, "notes.txt")); err != nil || string(data) != "not committed" {
		t.Fatalf("the uncommitted file changed: %q, %v", data, err)
	}
}
