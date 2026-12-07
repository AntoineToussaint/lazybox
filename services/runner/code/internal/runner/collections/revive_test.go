package collections

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// bareCloner stands in for the importer (repositories.Git.Clone): a bare
// clone of source at destination.
func bareCloner(t *testing.T) (SourceCloner, *int) {
	calls := 0
	return func(ctx context.Context, r Repository, destination string) error {
		calls++
		c := exec.CommandContext(ctx, "git", "clone", "--bare", "-q", r.SourceURL, destination)
		c.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		if out, err := c.CombinedOutput(); err != nil {
			t.Logf("clone: %s", out)
			return err
		}
		return nil
	}, &calls
}

type reviveWorkspace struct {
	c      Collection
	member Member
	files  map[string][]byte
}

// reviveFixture: a repository imported as a bare clone of its remote, two
// workspaces on it (the first pushed its branch, the second never did), both
// with uncommitted work; then the clone is deleted and the Runner restarts,
// so the repository is unavailable and neither checkout is a worktree any
// more: the post-mortem's module-record-store.
func reviveFixture(t *testing.T) (root string, m *Manager, repo Repository, pushed, unpushed reviveWorkspace) {
	t.Helper()
	ctx := context.Background()
	remote := filepath.Join(t.TempDir(), "remote.git")
	gitTest(t, filepath.Dir(remote), "init", "-q", "--bare", "-b", "main", remote)
	seed := repoTest(t)
	gitTest(t, seed.Path, "remote", "add", "origin", remote)
	gitTest(t, seed.Path, "push", "-q", "origin", "main")
	resolved, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	clonePath := filepath.Join(resolved, "repos", "widgets.git")
	gitTest(t, resolved, "clone", "-q", "--bare", remote, clonePath)
	root = t.TempDir()
	m = newTest(t, root)
	repo, err = m.RegisterRepository(ctx, Repository{ID: "widgets", Name: "widgets", Path: clonePath, SourceURL: remote})
	if err != nil {
		t.Fatal(err)
	}
	work := func(name string, push bool) reviveWorkspace {
		c, err := m.Create(ctx, name, specTest(repo.ID))
		if err != nil {
			t.Fatal(err)
		}
		member := c.Members[0]
		gitTest(t, member.Path, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "--allow-empty", "-m", "work on "+name)
		if push {
			gitTest(t, member.Path, "push", "-q", "origin", member.Branch)
		}
		files := map[string][]byte{
			"notes.txt":  []byte("not committed in " + name + "\n"),
			"source.txt": []byte("edited in " + name + "\n"),
		}
		for file, data := range files {
			if err := os.WriteFile(filepath.Join(member.Path, file), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
		return reviveWorkspace{c: c, member: member, files: files}
	}
	pushed, unpushed = work("pushed", true), work("unpushed", false)
	if err := os.RemoveAll(clonePath); err != nil {
		t.Fatal(err)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	m = newTest(t, root)
	return root, m, repo, pushed, unpushed
}

func assertFilesKept(t *testing.T, w reviveWorkspace) {
	t.Helper()
	for file, want := range w.files {
		if got, err := os.ReadFile(filepath.Join(w.member.Path, file)); err != nil || string(got) != string(want) {
			t.Fatalf("%s/%s changed: %q, %v", w.c.Name, file, got, err)
		}
	}
}

func TestReviveClonesAMissingSourceAgainAndReattachesEveryWorkspace(t *testing.T) {
	ctx := context.Background()
	_, m, repo, pushed, unpushed := reviveFixture(t)
	if err := m.validate(ctx, pushed.member); err == nil {
		t.Fatal("the fixture's checkout is still a worktree")
	}
	preview, err := m.PreviewDeletion(ctx, unpushed.c.ID, func(string) bool { return false })
	if err != nil || len(preview.Repairs) != 1 || !preview.Repairs[0].Reclone {
		t.Fatalf("the preview does not offer to clone the repository again: %+v, %v", preview.Repairs, err)
	}
	if _, err := m.RepairMember(ctx, unpushed.c.ID, unpushed.member.Name, true); err == nil {
		t.Fatal("a repair with no copy left went ahead")
	}
	cloner, calls := bareCloner(t)

	// Without consent the unpushed workspace is left as it is, and says why.
	got, err := m.ReviveRepository(ctx, unpushed.c.ID, unpushed.member.Name, cloner, false)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Cloned || *calls != 1 || len(got.Members) != 2 {
		t.Fatalf("revival: %+v (clones %d)", got, *calls)
	}
	byWorkspace := map[string]MemberRevival{}
	for _, member := range got.Members {
		byWorkspace[member.CollectionID] = member
	}
	if r := byWorkspace[pushed.c.ID]; r.Skipped != "" || r.FromBase || r.Branch != pushed.member.Branch || r.Changes == 0 {
		t.Fatalf("the pushed workspace: %+v", r)
	}
	if r := byWorkspace[unpushed.c.ID]; r.Skipped == "" || !r.FromBase {
		t.Fatalf("the unpushed workspace was restarted at its base without consent: %+v", r)
	}
	assertFilesKept(t, unpushed)

	// With consent: the repository is not cloned again, the second workspace
	// starts at its base, and the first is already back.
	got, err = m.ReviveRepository(ctx, pushed.c.ID, pushed.member.Name, cloner, true)
	if err != nil {
		t.Fatal(err)
	}
	if got.Cloned || *calls != 1 {
		t.Fatalf("a repository already back was cloned again: %+v", got)
	}
	for _, r := range got.Members {
		if r.Skipped != "" {
			t.Fatalf("%s was not re-attached: %s", r.Workspace, r.Skipped)
		}
		if r.CollectionID == unpushed.c.ID && (!r.FromBase || r.Changes == 0) {
			t.Fatalf("the unpushed workspace: %+v", r)
		}
	}
	for _, w := range []reviveWorkspace{pushed, unpushed} {
		if err := m.validate(ctx, w.member); err != nil {
			t.Fatalf("%s is not a worktree again: %v", w.c.Name, err)
		}
		if branch := gitTest(t, w.member.Path, "symbolic-ref", "--short", "HEAD"); branch != w.member.Branch {
			t.Fatalf("%s: branch %q, want %q", w.c.Name, branch, w.member.Branch)
		}
		status := gitTest(t, w.member.Path, "status", "--porcelain")
		if !strings.Contains(status, "notes.txt") || !strings.Contains(status, "source.txt") {
			t.Fatalf("%s: the work is not kept as changes: %q", w.c.Name, status)
		}
		assertFilesKept(t, w)
	}
	if log := gitTest(t, pushed.member.Path, "log", "-1", "--format=%s"); log != "work on pushed" {
		t.Fatalf("the pushed branch lost its commit: %q", log)
	}
	if head := gitTest(t, unpushed.member.Path, "rev-parse", "HEAD"); head != unpushed.member.BaseCommit {
		t.Fatalf("the unpushed branch starts at %s, want the base %s", head, unpushed.member.BaseCommit)
	}
	if listed := gitTest(t, repo.Path, "worktree", "list", "--porcelain"); !strings.Contains(listed, pushed.member.Path) || !strings.Contains(listed, unpushed.member.Path) {
		t.Fatalf("the new clone does not list both checkouts:\n%s", listed)
	}
	if after, _ := m.PreviewDeletion(ctx, pushed.c.ID, func(string) bool { return false }); len(after.Repairs) != 0 {
		t.Fatalf("a revived workspace still offers a repair: %+v", after.Repairs)
	}
}

// A folder at the recorded path that is not that repository is never
// replaced or used.
func TestReviveRefusesAnotherRepositoryAtTheRecordedPath(t *testing.T) {
	ctx := context.Background()
	_, m, repo, pushed, _ := reviveFixture(t)
	other := filepath.Join(t.TempDir(), "other.git")
	gitTest(t, filepath.Dir(other), "init", "-q", "--bare", other)
	if err := os.Rename(other, repo.Path); err != nil {
		t.Fatal(err)
	}
	cloner, calls := bareCloner(t)
	if _, err := m.ReviveRepository(ctx, pushed.c.ID, pushed.member.Name, cloner, true); err == nil {
		t.Fatal("another repository at the recorded path was used")
	}
	if *calls != 0 {
		t.Fatal("a folder at the recorded path was cloned over")
	}
	if _, err := os.Stat(filepath.Join(repo.Path, "HEAD")); err != nil {
		t.Fatalf("the other repository was touched: %v", err)
	}
	assertFilesKept(t, pushed)
}
