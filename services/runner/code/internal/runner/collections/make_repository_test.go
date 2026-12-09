package collections

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A plain folder joins a workspace once the person agrees to make it a Git
// repository: its files are committed in place, nothing moves, and adding it
// then works like any local repository.
func TestMakeRepositoryLetsAPlainFolderJoinAWorkspace(t *testing.T) {
	ctx := context.Background()
	m := newTest(t, t.TempDir())
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "notes.md"), []byte("notes"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, ".gitignore"), []byte("secret.txt\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "secret.txt"), []byte("ignored"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !m.PlainFolder(ctx, folder) {
		t.Fatal("a folder without Git is not reported plain")
	}
	if _, err := m.AddLocalRepository(ctx, folder, ""); !errors.Is(err, ErrPlainFolder) {
		t.Fatal("adding a plain folder without making it a repository must say so", err)
	}
	if err := m.MakeRepository(ctx, folder); err != nil {
		t.Fatal(err)
	}
	if m.PlainFolder(ctx, folder) {
		t.Fatal("still plain after MakeRepository")
	}
	if files := gitTest(t, folder, "ls-files"); files != ".gitignore\nnotes.md" {
		t.Fatalf("first commit holds %q", files)
	}
	if branch := gitTest(t, folder, "branch", "--show-current"); branch != "main" {
		t.Fatal("branch", branch)
	}
	head := gitTest(t, folder, "rev-parse", "HEAD")
	// Again is a no-op: no second commit.
	if err := m.MakeRepository(ctx, folder); err != nil || gitTest(t, folder, "rev-parse", "HEAD") != head {
		t.Fatal("a second MakeRepository changed history", err)
	}
	repo, err := m.AddLocalRepository(ctx, folder, "")
	if err != nil {
		t.Fatal(err)
	}
	workspace, err := m.Create(ctx, "plain", Spec{Name: "notes", Members: []MemberSpec{{RepositoryID: repo.ID}}})
	if err != nil || workspace.State != "ready" {
		t.Fatal(workspace, err)
	}
	if b, err := os.ReadFile(filepath.Join(workspace.Members[0].Path, "notes.md")); err != nil || string(b) != "notes" {
		t.Fatal("workspace checkout lacks the folder's files", err)
	}
}

// A Git repository without a commit gets its first commit; it could not join
// a workspace before either.
func TestMakeRepositoryCommitsARepositoryWithoutHistory(t *testing.T) {
	ctx := context.Background()
	m := newTest(t, t.TempDir())
	folder := t.TempDir()
	gitTest(t, folder, "init", "-b", "trunk")
	if err := os.WriteFile(filepath.Join(folder, "a.txt"), []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !m.PlainFolder(ctx, folder) {
		t.Fatal("a repository without a commit is not offered")
	}
	if err := m.MakeRepository(ctx, folder); err != nil {
		t.Fatal(err)
	}
	if gitTest(t, folder, "ls-files") != "a.txt" || gitTest(t, folder, "branch", "--show-current") != "trunk" {
		t.Fatal("the existing repository was not committed in place")
	}
}

func TestMakeRepositoryRefusesFoldersItMustNotTouch(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	m := newTest(t, root)
	repo := repoTest(t)
	inside := filepath.Join(repo.Path, "pkg")
	if err := os.Mkdir(inside, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"relative", "/", home, filepath.Dir(home), file, filepath.Join(t.TempDir(), "missing"), inside, root} {
		if m.PlainFolder(ctx, path) {
			t.Errorf("%q offered as a plain folder", path)
		}
		if err := m.MakeRepository(ctx, path); err == nil {
			t.Errorf("made %q a repository", path)
		}
	}
	if _, err := os.Stat(filepath.Join(inside, ".git")); err == nil {
		t.Fatal("made a nested repository")
	}
}

// The file limit counts what the first commit would take: the folder's own
// .gitignore applies, and a refused folder is left without the .git begun.
func TestMakeRepositoryCountsFilesAsGitSeesThem(t *testing.T) {
	ctx := context.Background()
	m := newTest(t, t.TempDir())
	limit := maxFolderFiles
	maxFolderFiles = 2
	t.Cleanup(func() { maxFolderFiles = limit })
	folder := t.TempDir()
	for _, name := range []string{"a", "b", "c"} {
		if err := os.WriteFile(filepath.Join(folder, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.MakeRepository(ctx, folder); err == nil || !strings.Contains(err.Error(), "more than 2 files") {
		t.Fatal("three files passed a limit of two", err)
	}
	if _, err := os.Stat(filepath.Join(folder, ".git")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a refused folder kept the .git Lazybox began", err)
	}
	if err := os.WriteFile(filepath.Join(folder, ".gitignore"), []byte("a\nb\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := m.MakeRepository(ctx, folder); err != nil {
		t.Fatal("a .gitignore did not bring the folder under the limit", err)
	}
	if files := gitTest(t, folder, "ls-files"); files != ".gitignore\nc" {
		t.Fatalf("first commit holds %q", files)
	}
}
