package collections

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// outsideBareTest is a bare source copy outside the Runner's state, as an
// older Lazybox cloned one, of a GitHub repository.
func outsideBareTest(t *testing.T) Repository {
	t.Helper()
	origin := repoTest(t)
	outside := filepath.Join(t.TempDir(), "acme", "widget.git")
	gitTest(t, filepath.Dir(origin.Path), "clone", "--bare", "--quiet", origin.Path, outside)
	return Repository{ID: "github-widget", Name: "widget", Path: outside, SourceURL: "https://github.com/acme/widget"}
}

// snapshotFiles is every file of a checkout but its .git link, by content.
func snapshotFiles(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		if rel == ".git" || info.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path)
		files[rel] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func commitFileTest(t *testing.T, path, name, content string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(path, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	gitTest(t, path, "add", name)
	gitTest(t, path, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "--quiet", "-m", name)
	return gitTest(t, path, "rev-parse", "HEAD")
}

// Workspaces made from a source copy outside the state survive that copy's
// folder being deleted once the Runner adopted it: their unpushed commits,
// staged changes and files are all in Lazybox's own copy.
func TestAdoptionMovesWorkspacesOffAnOutsideSourceCopy(t *testing.T) {
	ctx := context.Background()
	repo := outsideBareTest(t)
	root, state := t.TempDir(), t.TempDir()
	m := newTest(t, root)
	if _, err := m.RegisterRepository(ctx, repo); err != nil {
		t.Fatal(err)
	}
	first, err := m.Create(ctx, "first", specTest(repo.ID))
	if err != nil {
		t.Fatal(err)
	}
	second, err := m.Create(ctx, "second", Spec{Name: "Second", Members: []MemberSpec{{Name: "api", RepositoryID: repo.ID}}})
	if err != nil {
		t.Fatal(err)
	}
	a, b := first.Members[0], second.Members[0]
	// Work only the outside copy has: a commit nobody pushed, a staged file,
	// an edit and an untracked file.
	unpushed := commitFileTest(t, a.Path, "feature.txt", "unpushed work")
	if err := os.WriteFile(filepath.Join(b.Path, "staged.txt"), []byte("staged"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitTest(t, b.Path, "add", "staged.txt")
	if err := os.WriteFile(filepath.Join(b.Path, "source.txt"), []byte("edited"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.Path, "notes.txt"), []byte("untracked"), 0o600); err != nil {
		t.Fatal(err)
	}
	statusBefore := map[string]string{a.Path: gitTest(t, a.Path, "status", "--porcelain"), b.Path: gitTest(t, b.Path, "status", "--porcelain")}
	filesBefore := map[string]map[string]string{a.Path: snapshotFiles(t, a.Path), b.Path: snapshotFiles(t, b.Path)}
	branches := map[string]string{a.Path: gitTest(t, a.Path, "branch", "--show-current"), b.Path: gitTest(t, b.Path, "branch", "--show-current")}

	// The Runner starts again, now with its own folder for source copies.
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	m = newTest(t, root)
	m.SetSourcesRoot(filepath.Join(state, "repositories"))
	if err := os.MkdirAll(filepath.Join(state, "repositories"), 0o700); err != nil {
		t.Fatal(err)
	}
	adoptions := m.AdoptOutsideSources(ctx)
	if len(adoptions) != 1 || adoptions[0].Err != nil || adoptions[0].Members != 2 {
		t.Fatalf("adoptions = %v", adoptions)
	}
	resolvedState, _ := filepath.EvalSymlinks(state)
	adopted := filepath.Join(resolvedState, "repositories", repo.ID, "source.git")
	if got, _ := m.Repository(repo.ID); got.Path != adopted {
		t.Fatalf("registration still at %s", got.Path)
	}
	if again := m.AdoptOutsideSources(ctx); len(again) != 0 {
		t.Fatalf("adopted twice: %v", again)
	}

	// The outside folder goes; nothing of the workspaces goes with it.
	if err := os.RemoveAll(filepath.Dir(filepath.Dir(repo.Path))); err != nil {
		t.Fatal(err)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	m = newTest(t, root)
	if got, _ := m.Repository(repo.ID); got.Unavailable != "" || got.Path != adopted {
		t.Fatalf("after a restart the registration is %+v", got)
	}
	for _, id := range []string{first.ID, second.ID} {
		c, err := m.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		member := c.Members[0]
		if member.CommonDir != adopted {
			t.Fatalf("%s still names %s", id, member.CommonDir)
		}
		if err := m.validate(ctx, member); err != nil {
			t.Fatalf("%s does not validate: %v", id, err)
		}
		if got := gitTest(t, member.Path, "status", "--porcelain"); got != statusBefore[member.Path] {
			t.Fatalf("%s status changed:\n%s\nwas\n%s", id, got, statusBefore[member.Path])
		}
		if got := gitTest(t, member.Path, "branch", "--show-current"); got != branches[member.Path] {
			t.Fatalf("%s is on %s, was on %s", id, got, branches[member.Path])
		}
		after := snapshotFiles(t, member.Path)
		if len(after) != len(filesBefore[member.Path]) {
			t.Fatalf("%s files changed: %v", id, after)
		}
		for name, content := range filesBefore[member.Path] {
			if after[name] != content {
				t.Fatalf("%s: %s changed", id, name)
			}
		}
	}
	if got := gitTest(t, a.Path, "rev-parse", "HEAD"); got != unpushed {
		t.Fatalf("unpushed commit lost: HEAD is %s", got)
	}
	gitTest(t, adopted, "cat-file", "-e", unpushed+"^{commit}")
	if staged := gitTest(t, b.Path, "diff", "--cached", "--name-only"); staged != "staged.txt" {
		t.Fatalf("staged changes = %q", staged)
	}
	// A new workspace comes from Lazybox's own copy.
	third, err := m.Create(ctx, "third", Spec{Name: "Third", Members: []MemberSpec{{Name: "api", RepositoryID: repo.ID}}})
	if err != nil {
		t.Fatal(err)
	}
	if third.Members[0].CommonDir != adopted {
		t.Fatalf("new workspace made from %s", third.Members[0].CommonDir)
	}
}

// Registering a bare copy outside the state adopts it at once.
func TestRegisteringAnOutsideBareCopyAdoptsIt(t *testing.T) {
	ctx := context.Background()
	repo := outsideBareTest(t)
	state := t.TempDir()
	m := newTest(t, t.TempDir())
	m.SetSourcesRoot(state)
	registered, err := m.RegisterRepository(ctx, repo)
	if err != nil {
		t.Fatal(err)
	}
	resolvedState, _ := filepath.EvalSymlinks(state)
	if want := filepath.Join(resolvedState, repo.ID, "source.git"); registered.Path != want {
		t.Fatalf("registered at %s, want %s", registered.Path, want)
	}
	if err := os.RemoveAll(repo.Path); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Create(ctx, "after", specTest(repo.ID)); err != nil {
		t.Fatalf("a workspace needs the deleted outside copy: %v", err)
	}
}

// A checkout Git is busy in is not moved: adoption changes nothing and says why.
func TestAdoptionRefusesWhileGitIsBusyInACheckout(t *testing.T) {
	ctx := context.Background()
	repo := outsideBareTest(t)
	state := t.TempDir()
	m := newTest(t, t.TempDir())
	if _, err := m.RegisterRepository(ctx, repo); err != nil {
		t.Fatal(err)
	}
	c, err := m.Create(ctx, "busy", specTest(repo.ID))
	if err != nil {
		t.Fatal(err)
	}
	admin := gitTest(t, c.Members[0].Path, "rev-parse", "--absolute-git-dir")
	if err := os.WriteFile(filepath.Join(admin, "index.lock"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	link, _ := os.ReadFile(filepath.Join(c.Members[0].Path, ".git"))
	m.SetSourcesRoot(state)
	adoptions := m.AdoptOutsideSources(ctx)
	if len(adoptions) != 1 || adoptions[0].Err == nil || !strings.Contains(adoptions[0].Err.Error(), "busy") {
		t.Fatalf("adoptions = %v", adoptions)
	}
	if got, _ := m.Repository(repo.ID); got.Path != m.common[repo.ID] || !strings.HasSuffix(got.Path, "widget.git") {
		t.Fatalf("registration changed: %+v", got)
	}
	if after, _ := os.ReadFile(filepath.Join(c.Members[0].Path, ".git")); string(after) != string(link) {
		t.Fatal("the checkout's .git changed")
	}
	if entries, _ := os.ReadDir(state); len(entries) != 0 {
		t.Fatalf("left %d entries in the state", len(entries))
	}
}

// A person's own checkout registered by folder is their home: Lazybox leaves
// it where it is, and its workspaces keep working from it.
func TestAPersonsOwnCheckoutIsNotAdopted(t *testing.T) {
	ctx := context.Background()
	repo := repoTest(t)
	repo.ID, repo.SourceURL = "github-own", "https://github.com/acme/own"
	state := t.TempDir()
	m := newTest(t, t.TempDir())
	m.SetSourcesRoot(state)
	registered, err := m.RegisterRepository(ctx, repo)
	if err != nil {
		t.Fatal(err)
	}
	c, err := m.Create(ctx, "own", specTest(repo.ID))
	if err != nil {
		t.Fatal(err)
	}
	if adoptions := m.AdoptOutsideSources(ctx); len(adoptions) != 0 {
		t.Fatalf("adopted a person's checkout: %v", adoptions)
	}
	resolved, _ := filepath.EvalSymlinks(repo.Path)
	if got, _ := m.Repository(repo.ID); got.Path != resolved || registered.Path != resolved {
		t.Fatalf("registration moved to %s", got.Path)
	}
	if c.Members[0].CommonDir != filepath.Join(resolved, ".git") {
		t.Fatalf("member common dir = %s", c.Members[0].CommonDir)
	}
	if err := m.validate(ctx, c.Members[0]); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(state); len(entries) != 0 {
		t.Fatalf("copied into the state: %d entries", len(entries))
	}
}
