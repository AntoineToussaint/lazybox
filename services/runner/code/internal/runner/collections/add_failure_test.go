package collections

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFailedRepositoryAdditionKeepsExistingWorkspaceUsable(t *testing.T) {
	ctx := context.Background()
	repo := repoTest(t)
	root := t.TempDir()
	m := newTest(t, root, repo)
	c, err := m.Create(ctx, "workspace", specTest(repo.ID))
	if err != nil {
		t.Fatal(err)
	}
	active := func(string) bool { return true }
	if _, err = m.Acquire(ctx, c.ID, "original", active); err != nil {
		t.Fatal(err)
	}
	dirty := filepath.Join(c.Members[0].Path, "uncommitted.txt")
	if err = os.WriteFile(dirty, []byte("preserve my work"), 0600); err != nil {
		t.Fatal(err)
	}
	// A normal clone enrolled from the target path is not a linked worktree.
	extra := repoTest(t)
	target := filepath.Join(c.Root, "extra")
	if err = os.Rename(extra.Path, target); err != nil {
		t.Fatal(err)
	}
	extra.ID, extra.Path = "extra", target
	if _, err = m.RegisterRepository(ctx, extra); err != nil {
		t.Fatal(err)
	}
	specs := []MemberSpec{{RepositoryID: extra.ID, Name: "extra"}}
	failed, err := m.AddRepositories(ctx, c.ID, "addition", specs)
	if err == nil || !strings.Contains(err.Error(), "worktree registration") {
		t.Fatalf("expected a rejected clone, got %v", err)
	}
	if failed.State != "ready" || failed.Error == "" || failed.Members[1].Ready {
		t.Fatalf("addition poisoned the workspace or was silently adopted: %+v", failed)
	}
	child, err := m.Acquire(ctx, c.ID, "fork", active)
	if err != nil {
		t.Fatalf("cannot fork into the existing workspace: %v", err)
	}
	if child.Root != c.Root || len(child.OwnerExecutionIDs) != 2 {
		t.Fatalf("fork moved files or displaced the source: %+v", child)
	}
	if data, err := os.ReadFile(dirty); err != nil || string(data) != "preserve my work" {
		t.Fatal("changed uncommitted files", err)
	}
	if _, err = os.Stat(filepath.Join(target, ".git", "HEAD")); err != nil {
		t.Fatal("changed the unadopted clone", err)
	}
	if _, err = m.AddRepositories(ctx, c.ID, "addition", specs); err == nil {
		t.Fatal("retry falsely reported success")
	}
	// Recover the state older Runners persisted, retaining the failed addition.
	saved, _ := m.Get(c.ID)
	saved.State, saved.OwnerExecutionIDs, saved.OwnerExecutionID = "failed", nil, ""
	if err = m.save(saved); err != nil {
		t.Fatal(err)
	}
	if err = m.Close(); err != nil {
		t.Fatal(err)
	}
	m = newTest(t, root, repo, extra)
	recovered, err := m.Get(c.ID)
	if err != nil || recovered.State != "ready" || recovered.Error == "" || recovered.Members[1].Ready {
		t.Fatal("failed addition was not recovered honestly", err)
	}
	if _, err = m.Acquire(ctx, c.ID, "after-restart", active); err != nil {
		t.Fatal(err)
	}
	// Existing members still undergo identity checks.
	if err = os.Rename(c.Members[0].Path, c.Members[0].Path+"-moved"); err != nil {
		t.Fatal(err)
	}
	if _, err = m.Acquire(ctx, c.ID, "unsafe", active); err == nil {
		t.Fatal("accepted a missing established worktree")
	}
}

func TestFailedRepositoryAdditionCanRetryWithoutLosingItsPlan(t *testing.T) {
	ctx := context.Background()
	repo := repoTest(t)
	m := newTest(t, t.TempDir(), repo)
	c, err := m.Create(ctx, "workspace", specTest(repo.ID))
	if err != nil {
		t.Fatal(err)
	}
	blocker := filepath.Join(c.Root, "second")
	if err = os.Mkdir(blocker, 0700); err != nil {
		t.Fatal(err)
	}
	specs := []MemberSpec{{RepositoryID: repo.ID, Name: "second"}}
	failed, err := m.AddRepositories(ctx, c.ID, "addition", specs)
	if err == nil {
		t.Fatal("accepted a directory that is not a worktree")
	}
	if failed.State != "ready" {
		t.Fatal("failed addition disabled the existing workspace")
	}
	if err = os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	retried, err := m.AddRepositories(ctx, c.ID, "addition", specs)
	if err != nil {
		t.Fatal(err)
	}
	if len(retried.Members) != 2 || !retried.Members[1].Ready || retried.Error != "" || retried.Members[1].BaseCommit != failed.Members[1].BaseCommit {
		t.Fatalf("retry did not finish the pinned addition: %+v", retried)
	}
}
