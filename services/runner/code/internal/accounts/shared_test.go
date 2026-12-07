package accounts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func put(t *testing.T, path, body string, at time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func linkedTo(t *testing.T, path, target string) {
	t.Helper()
	got, err := os.Readlink(path)
	if err != nil || got != target {
		t.Fatalf("%s links to %q (%v), want %q", path, got, err, target)
	}
}

func profile(root, id, provider string) Profile {
	return Profile{ID: id, Provider: provider, Isolation: "environment", Home: filepath.Join(root, id, provider)}
}

// What one subscription learns, every other one of the person's
// subscriptions knows: its memory, skills, sub-agents, commands and
// instructions are moved to the store and linked from each.
func TestShareMovesThePersonsEntriesToOneStoreAndLinksEverySubscription(t *testing.T) {
	root := t.TempDir()
	store := SharedStore(root)
	a, b := profile(root, "claude-a", "claude"), profile(root, "claude-b", "claude")
	old := time.Now().Add(-time.Hour)
	put(t, filepath.Join(a.Home, "projects", "-repo", "memory", "MEMORY.md"), "- [Tests](tests.md) — fast\n", old)
	put(t, filepath.Join(a.Home, "projects", "-repo", "memory", "tests.md"), "fast tests", old)
	put(t, filepath.Join(a.Home, "projects", "-repo", "session.jsonl"), "transcript", old)
	put(t, filepath.Join(a.Home, "skills", "deploy", "SKILL.md"), "deploy", old)
	put(t, filepath.Join(a.Home, "skills", "synced", "org", "SKILL.md"), "the account's own", old)
	put(t, filepath.Join(a.Home, "agents", "reviewer.md"), "reviewer", old)
	put(t, filepath.Join(a.Home, "CLAUDE.md"), "be brief", old)
	put(t, filepath.Join(a.Home, ".claude.json"), `{"oauthAccount":{}}`, old)
	put(t, filepath.Join(a.Home, "settings.json"), `{}`, old)

	report, err := Share(store, a)
	if err != nil {
		t.Fatal(err)
	}
	if report.Adopted != 4 || report.Linked != 3 {
		t.Fatalf("report %+v", report)
	}
	// Claude Code reads no memory through a link: the memory moves to the
	// store, and sessions are pointed at it (MemoryDirectory).
	if _, err := os.Lstat(filepath.Join(a.Home, "projects", "-repo", "memory")); err == nil {
		t.Fatal("memory left in the subscription")
	}
	if got := read(t, filepath.Join(store, "claude", "projects", "-repo", "memory", "tests.md")); got != "fast tests" {
		t.Fatalf("store memory %q", got)
	}
	linkedTo(t, filepath.Join(a.Home, "skills", "deploy"), filepath.Join(store, "skills", "deploy"))
	linkedTo(t, filepath.Join(a.Home, "CLAUDE.md"), filepath.Join(store, "claude", "CLAUDE.md"))
	for _, own := range []string{".claude.json", "settings.json", filepath.Join("projects", "-repo", "session.jsonl"), filepath.Join("skills", "synced", "org", "SKILL.md")} {
		if info, err := os.Lstat(filepath.Join(a.Home, own)); err != nil || !info.Mode().IsRegular() {
			t.Fatalf("%s must stay the subscription's own file: %v", own, err)
		}
	}

	// A subscription that never had them reads them.
	if _, err = Share(store, b); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(b.Home, "agents", "reviewer.md")); got != "reviewer" {
		t.Fatalf("b reads %q", got)
	}
	// What a session on b writes in a's skill, a reads.
	put(t, filepath.Join(b.Home, "skills", "deploy", "notes.md"), "own ports", time.Now())
	if got := read(t, filepath.Join(a.Home, "skills", "deploy", "notes.md")); got != "own ports" {
		t.Fatalf("a reads %q", got)
	}
	// Again: nothing to do.
	if report, err = Share(store, a); err != nil || report.Linked+report.Adopted+report.Merged+report.BackedUp != 0 {
		t.Fatalf("second share %+v %v", report, err)
	}
}

// Subscriptions that each learned something keep all of it: memory files
// are merged, MEMORY.md indexes gain each other's lines, and of two versions
// of one file the newer is kept and the older backed up, never deleted.
func TestShareMergesDivergentMemoryAndBacksUpTheOlderVersion(t *testing.T) {
	root := t.TempDir()
	store := SharedStore(root)
	a, b := profile(root, "claude-a", "claude"), profile(root, "claude-b", "claude")
	older, newerTime := time.Now().Add(-2*time.Hour), time.Now().Add(-time.Hour)
	mem := func(p Profile, name string) string { return filepath.Join(p.Home, "projects", "-repo", "memory", name) }
	shared := func(name string) string { return filepath.Join(store, "claude", "projects", "-repo", "memory", name) }
	put(t, mem(a, "MEMORY.md"), "- [A](a.md) — from a\n- [Both](both.md) — shared\n", older)
	put(t, mem(a, "a.md"), "a", older)
	put(t, mem(a, "both.md"), "old", older)
	put(t, mem(b, "MEMORY.md"), "- [B](b.md) — from b\n- [Both](both.md) — shared\n", newerTime)
	put(t, mem(b, "b.md"), "b", newerTime)
	put(t, mem(b, "both.md"), "new", newerTime)
	put(t, filepath.Join(a.Home, "CLAUDE.md"), "old rules", older)
	put(t, filepath.Join(b.Home, "CLAUDE.md"), "new rules", newerTime)

	for _, p := range []Profile{a, b} {
		if _, err := Share(store, p); err != nil {
			t.Fatal(err)
		}
	}
	if got := read(t, shared("both.md")); got != "new" {
		t.Fatalf("both.md %q", got)
	}
	if read(t, shared("a.md")) != "a" || read(t, shared("b.md")) != "b" {
		t.Fatal("a memory was lost")
	}
	for _, p := range []Profile{a, b} {
		if got := read(t, filepath.Join(p.Home, "CLAUDE.md")); got != "new rules" {
			t.Fatalf("%s CLAUDE.md %q", p.ID, got)
		}
	}
	index := read(t, shared("MEMORY.md"))
	for _, line := range []string{"[A](a.md)", "[B](b.md)"} {
		if !strings.Contains(index, line) {
			t.Fatalf("index lacks %s:\n%s", line, index)
		}
	}
	if strings.Count(index, "[Both](both.md)") != 1 {
		t.Fatalf("index repeats a line:\n%s", index)
	}
	var backups []string
	_ = filepath.Walk(filepath.Join(store, "backups"), func(path string, info os.FileInfo, err error) error {
		if err == nil && info.Mode().IsRegular() {
			backups = append(backups, read(t, path))
		}
		return nil
	})
	joined := strings.Join(backups, "|")
	if !strings.Contains(joined, "old") || !strings.Contains(joined, "old rules") {
		t.Fatalf("older versions not backed up: %q", joined)
	}
}

// Skills are shared across providers; Codex shares its AGENTS.md among
// Codex subscriptions. A link the person made, the provider's own system
// skills, and a profile on the person's own sign-in are left alone.
func TestShareLeavesWhatIsNotThePersonsSharedEntries(t *testing.T) {
	root := t.TempDir()
	store := SharedStore(root)
	claude, codex := profile(root, "claude-a", "claude"), profile(root, "codex-a", "codex")
	at := time.Now().Add(-time.Hour)
	put(t, filepath.Join(claude.Home, "skills", "deploy", "SKILL.md"), "deploy", at)
	put(t, filepath.Join(codex.Home, "skills", ".system", "builtin", "SKILL.md"), "codex's own", at)
	put(t, filepath.Join(codex.Home, "AGENTS.md"), "codex rules", at)
	elsewhere := filepath.Join(root, "mine")
	put(t, filepath.Join(elsewhere, "SKILL.md"), "mine", at)
	if err := os.MkdirAll(filepath.Join(codex.Home, "skills"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, filepath.Join(codex.Home, "skills", "mine")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []Profile{claude, codex} {
		if _, err := Share(store, p); err != nil {
			t.Fatal(err)
		}
	}
	if got := read(t, filepath.Join(codex.Home, "skills", "deploy", "SKILL.md")); got != "deploy" {
		t.Fatalf("codex reads %q", got)
	}
	linkedTo(t, filepath.Join(codex.Home, "skills", "mine"), elsewhere)
	linkedTo(t, filepath.Join(codex.Home, "AGENTS.md"), filepath.Join(store, "codex", "AGENTS.md"))
	if info, err := os.Lstat(filepath.Join(codex.Home, "skills", ".system")); err != nil || !info.IsDir() {
		t.Fatalf(".system must stay codex's own: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(claude.Home, "AGENTS.md")); err == nil {
		t.Fatal("a Claude subscription has no AGENTS.md to share")
	}

	own := Profile{ID: "claude-default", Provider: "claude", Home: filepath.Join(root, "own")}
	put(t, filepath.Join(own.Home, "CLAUDE.md"), "mine", at)
	if report, err := Share(store, own); err != nil || report.Adopted != 0 {
		t.Fatalf("the person's own directory was changed: %+v %v", report, err)
	}
}

// Sessions on every subscription use the memory directory Claude Code would
// use for the project, in the store: every worktree of a repository and
// every directory under its root share one.
func TestMemoryDirectoryKeysTheProjectAsClaudeCodeDoes(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store := SharedStore(root)
	main := filepath.Join(root, "src", "my.repo")
	put(t, filepath.Join(main, ".git", "HEAD"), "ref: refs/heads/main", time.Now())
	put(t, filepath.Join(main, ".git", "worktrees", "feature", "commondir"), "../..", time.Now())
	worktree := filepath.Join(root, "work", "feature")
	put(t, filepath.Join(worktree, ".git"), "gitdir: "+filepath.Join(main, ".git", "worktrees", "feature")+"\n", time.Now())
	if err := os.MkdirAll(filepath.Join(main, "pkg", "deep"), 0700); err != nil {
		t.Fatal(err)
	}
	plain := filepath.Join(root, "plain")
	if err := os.MkdirAll(plain, 0700); err != nil {
		t.Fatal(err)
	}
	key := func(path string) string { return memoryKey(path) }
	want := filepath.Join(store, "claude", "projects", key(main), "memory")
	if !strings.Contains(key(main), "-src-my-repo") {
		t.Fatalf("key %q", key(main))
	}
	for _, cwd := range []string{main, filepath.Join(main, "pkg", "deep"), worktree} {
		if got := MemoryDirectory(store, cwd); got != want {
			t.Fatalf("%s: %q, want %q", cwd, got, want)
		}
	}
	if info, err := os.Stat(want); err != nil || !info.IsDir() {
		t.Fatalf("memory directory not made: %v", err)
	}
	if got := MemoryDirectory(store, plain); got != filepath.Join(store, "claude", "projects", key(plain), "memory") {
		t.Fatalf("outside a repository: %q", got)
	}
	if got := MemoryDirectory(store, "/"+strings.Repeat("x", 201)); got != "" {
		t.Fatalf("a key Claude Code would hash: %q", got)
	}
}
