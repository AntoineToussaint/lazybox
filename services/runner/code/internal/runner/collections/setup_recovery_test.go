package collections

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// failedAddition leaves a ready workspace with an unfinished addition: a plain file sits
// where the "api" worktree must go, so its setup cannot finish.
func failedAddition(t *testing.T, ctx context.Context, m *Manager, repo Repository) (Collection, string) {
	t.Helper()
	c, err := m.Create(ctx, "empty", Spec{Name: "Empty"})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(c.Root, 0o700); err != nil {
		t.Fatal(err)
	}
	blocker := filepath.Join(c.Root, "api")
	if err = os.WriteFile(blocker, []byte("not a worktree"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err = m.AddRepositories(ctx, c.ID, "add-api", []MemberSpec{{RepositoryID: repo.ID, Name: "api"}}); err == nil {
		t.Fatal("addition into a blocked path succeeded")
	}
	c, err = m.Get(c.ID)
	if err != nil || c.State != "ready" || c.Error == "" {
		t.Fatalf("state = %q, error = %q, err = %v; want ready with the addition failure", c.State, c.Error, err)
	}
	return c, blocker
}

// A workspace whose earlier addition failed used to refuse every new
// repository with "workspace must be ready and within repository capacity".
// Once the cause is gone, the next addition finishes the old plan first.
func TestAdditionResumesAFailedWorkspaceSetup(t *testing.T) {
	ctx := context.Background()
	repo := repoTest(t)
	m := newTest(t, t.TempDir(), repo)
	c, blocker := failedAddition(t, ctx, m, repo)
	if err := os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	c, err := m.AddRepositories(ctx, c.ID, "add-web", []MemberSpec{{RepositoryID: repo.ID, Name: "web"}})
	if err != nil {
		t.Fatal(err)
	}
	if c.State != "ready" || c.Error != "" || len(c.Members) != 2 {
		t.Fatalf("state = %q, error = %q, members = %d", c.State, c.Error, len(c.Members))
	}
	for _, member := range c.Members {
		if !member.Ready {
			t.Fatalf("member %s not ready", member.Name)
		}
		if top := gitTest(t, member.Path, "rev-parse", "--show-toplevel"); top != member.Path {
			t.Fatalf("member %s is not a worktree: %s", member.Name, top)
		}
	}
}

// While the cause remains, the addition says why and what to do, and plans
// nothing new into the broken workspace. Removing the repository that cannot
// be set up returns the workspace to ready.
func TestUnfinishedSetupExplainsItselfAndRecoversByRemoval(t *testing.T) {
	ctx := context.Background()
	repo := repoTest(t)
	m := newTest(t, t.TempDir(), repo)
	c, blocker := failedAddition(t, ctx, m, repo)

	_, err := m.AddRepositories(ctx, c.ID, "add-web", []MemberSpec{{RepositoryID: repo.ID, Name: "web"}})
	var unfinished *SetupUnfinished
	if !errors.As(err, &unfinished) {
		t.Fatalf("err = %v, want SetupUnfinished", err)
	}
	if msg := err.Error(); strings.Contains(msg, "capacity") || !strings.Contains(msg, "Remove the repository") || !strings.Contains(msg, "api") {
		t.Fatalf("message does not explain the failure: %q", msg)
	}
	c, _ = m.Get(c.ID)
	if len(c.Members) != 1 || c.AddRequests["add-web"] != "" || c.State != "ready" {
		t.Fatalf("refused addition changed the plan: members = %d, state = %q, requests = %v", len(c.Members), c.State, c.AddRequests)
	}

	// The blocker is the person's file, so removal keeps it; take it out of
	// the way the way a person would, leaving "api" with no worktree.
	if err = os.Rename(blocker, blocker+".kept"); err != nil {
		t.Fatal(err)
	}
	c, err = m.RemoveRepositoryMember(ctx, c.ID, "api", func(string) bool { return false }, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.State != "ready" || c.Error != "" || len(c.Members) != 0 {
		t.Fatalf("state = %q, error = %q, members = %d after removal", c.State, c.Error, len(c.Members))
	}
	if _, err = m.AddRepositories(ctx, c.ID, "add-web", []MemberSpec{{RepositoryID: repo.ID, Name: "web"}}); err != nil {
		t.Fatal(err)
	}
}

// Capacity refusals name the limit instead of hiding behind the state check.
func TestCapacityRefusalsNameTheLimit(t *testing.T) {
	ctx := context.Background()
	repo := repoTest(t)
	m := newTest(t, t.TempDir(), repo)
	c, err := m.Create(ctx, "empty", Spec{Name: "Empty"})
	if err != nil {
		t.Fatal(err)
	}
	record := m.items[c.ID]
	record.AddRequests = map[string]string{}
	for i := range maxAddRequests {
		record.AddRequests[string(rune('a'+i%26))+strings.Repeat("x", i/26)] = "done"
	}
	m.items[c.ID] = record
	_, err = m.AddRepositories(ctx, c.ID, "one-more", []MemberSpec{{RepositoryID: repo.ID}})
	if err == nil || !strings.Contains(err.Error(), "limit of 128 repository additions") {
		t.Fatalf("err = %v", err)
	}
}

func TestTwoRepositoryRequestsResumeAfterExistingSourceDisappears(t *testing.T) {
	ctx := context.Background()
	names := []string{"module-record-store", "service-go", "service-python", "service-python-fastapi"}
	var repos []Repository
	for _, name := range names {
		r := repoTest(t)
		r.ID = name
		r.Name = name
		repos = append(repos, r)
	}
	branch := "feature/service-postgres"
	spec := func(name string) MemberSpec { return MemberSpec{RepositoryID: name, Name: name, Branch: branch} }
	root := t.TempDir()
	m := newTest(t, root, repos...)
	c, err := m.Create(ctx, "init", Spec{Name: "Services", Members: []MemberSpec{spec(names[0])}})
	if err != nil {
		t.Fatal(err)
	}
	blocker := filepath.Join(c.Root, names[1])
	if err = os.WriteFile(blocker, []byte("blocked"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = m.AddRepositories(ctx, c.ID, "go", []MemberSpec{spec(names[1])}); err == nil {
		t.Fatal("expected pending service-go")
	}
	m.Close()
	if err = os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(repos[0].Path, filepath.Join(t.TempDir(), "missing-source")); err != nil {
		t.Fatal(err)
	}
	m = newTest(t, root, repos...)
	for _, name := range names[2:] {
		for range 2 {
			c, err = m.AddRepositories(ctx, c.ID, "request-"+name, []MemberSpec{spec(name)})
			if err != nil {
				t.Fatalf("add %s: %v", name, err)
			}
		}
	}
	if c.State != "ready" || len(c.Members) != 4 {
		t.Fatalf("unexpected workspace: %+v", c)
	}
	for _, member := range c.Members[1:] {
		if !member.Ready || gitTest(t, member.Path, "branch", "--show-current") != branch || gitTest(t, member.Path, "rev-parse", "HEAD") != member.BaseCommit {
			t.Fatalf("incorrect worktree: %+v", member)
		}
	}
}
