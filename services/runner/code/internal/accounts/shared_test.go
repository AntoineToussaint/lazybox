package accounts

import (
	"encoding/json"
	"errors"
	"io/fs"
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

	report, err := Share(store, a, Personal{})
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
	if _, err = Share(store, b, Personal{}); err != nil {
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
	if report, err = Share(store, a, Personal{}); err != nil || report.Linked+report.Adopted+report.Merged+report.BackedUp != 0 {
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
		if _, err := Share(store, p, Personal{}); err != nil {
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
		if _, err := Share(store, p, Personal{}); err != nil {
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
	if report, err := Share(store, own, Personal{}); err != nil || report.Adopted != 0 {
		t.Fatalf("the person's own directory was changed: %+v %v", report, err)
	}
}

// Sessions on every subscription use the memory directory Claude Code would
// use for the project, in the store: every worktree of a repository and
// every directory under its root share one.
func TestMemoryDirectoryKeysEachProjectByItsRoot(t *testing.T) {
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
	long := filepath.Join(root, strings.Repeat("x", 230))
	if err := os.MkdirAll(long, 0700); err != nil {
		t.Fatal(err)
	}
	if got := MemoryDirectory(store, long); got == "" || len(filepath.Base(filepath.Dir(got))) > 93 {
		t.Fatalf("a long path: %q", got)
	}
}

// Two repositories whose paths Claude Code names alike ("/src/foo-bar",
// "/src/foo/bar") never share a memory. Memory kept under that common
// name is merged into the first one to claim it, never into the other.
func TestCollidingPathsKeepSeparateMemories(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store := SharedStore(root)
	dashed, nested := filepath.Join(root, "src", "foo-bar"), filepath.Join(root, "src", "foo", "bar")
	for _, repo := range []string{dashed, nested} {
		put(t, filepath.Join(repo, ".git", "HEAD"), "ref: refs/heads/main", time.Now())
	}
	if legacyKey(dashed) != legacyKey(nested) {
		t.Fatal("the fixture's paths must share Claude Code's name")
	}
	// What subscriptions wrote under that name before memory was shared.
	put(t, filepath.Join(store, "claude", "projects", legacyKey(dashed), "memory", "notes.md"), "foo-bar's notes", time.Now())
	first := MemoryDirectory(store, dashed)
	second := MemoryDirectory(store, nested)
	if first == "" || second == "" || first == second {
		t.Fatalf("one memory for two repositories: %q, %q", first, second)
	}
	if got := read(t, filepath.Join(first, "notes.md")); got != "foo-bar's notes" {
		t.Fatalf("the first project's memory %q", got)
	}
	if _, err := os.Stat(filepath.Join(second, "notes.md")); err == nil {
		t.Fatal("the other repository got the claimed memory")
	}
	// Memory arriving later under the claimed name goes to its claimant only.
	put(t, filepath.Join(store, "claude", "projects", legacyKey(dashed), "memory", "later.md"), "later", time.Now())
	MemoryDirectory(store, nested)
	if _, err := os.Stat(filepath.Join(second, "later.md")); err == nil {
		t.Fatal("the other repository merged memory claimed by the first")
	}
	MemoryDirectory(store, dashed)
	if got := read(t, filepath.Join(first, "later.md")); got != "later" {
		t.Fatalf("the claimant's later memory %q", got)
	}
}

// A subscription that never had any of it reads the person's own
// configuration: their instructions, skills, sub-agents and settings, the
// settings without the keys that belong to an account. The person's
// directory is never written, and a subscription's own settings are kept
// aside, not lost.
func TestACleanSubscriptionInheritsThePersonsConfiguration(t *testing.T) {
	root := t.TempDir()
	store := SharedStore(root)
	own := filepath.Join(root, "home", ".claude")
	now := time.Now()
	put(t, filepath.Join(own, "CLAUDE.md"), "answer briefly", now)
	put(t, filepath.Join(own, "skills", "release", "SKILL.md"), "release", now)
	put(t, filepath.Join(own, "skills", "synced", "x", "SKILL.md"), "an account's own", now)
	put(t, filepath.Join(own, "agents", "critic.md"), "critic", now)
	put(t, filepath.Join(own, "settings.json"), `{"model":"opus","hooks":{"Stop":[{"hooks":[{"type":"command","command":"say done"}]}]},"permissions":{"allow":["Bash(ls:*)"]},"env":{"ANTHROPIC_API_KEY":"secret"},"apiKeyHelper":"/bin/key","forceLoginMethod":"claudeai"}`, now)
	clean := profile(root, "claude-new", "claude")
	if err := os.MkdirAll(clean.Home, 0700); err != nil {
		t.Fatal(err)
	}
	report, err := Share(store, clean, Personal{Claude: own})
	if err != nil {
		t.Fatal(err)
	}
	if report.Personal != 3 {
		t.Fatalf("report %+v", report)
	}
	if got := read(t, filepath.Join(clean.Home, "CLAUDE.md")); got != "answer briefly" {
		t.Fatalf("instructions %q", got)
	}
	if got := read(t, filepath.Join(clean.Home, "skills", "release", "SKILL.md")); got != "release" {
		t.Fatalf("skill %q", got)
	}
	if got := read(t, filepath.Join(clean.Home, "agents", "critic.md")); got != "critic" {
		t.Fatalf("sub-agent %q", got)
	}
	if _, err := os.Lstat(filepath.Join(clean.Home, "skills", "synced")); err == nil {
		t.Fatal("an account's synced skills reached another subscription")
	}
	var settings map[string]any
	if err := json.Unmarshal([]byte(read(t, filepath.Join(clean.Home, "settings.json"))), &settings); err != nil {
		t.Fatal(err)
	}
	if settings["model"] != "opus" || settings["hooks"] == nil || settings["permissions"] == nil {
		t.Fatalf("preferences lost: %v", settings)
	}
	for _, key := range []string{"env", "apiKeyHelper", "forceLoginMethod"} {
		if _, ok := settings[key]; ok {
			t.Fatalf("%s reached a subscription", key)
		}
	}
	if strings.Contains(read(t, filepath.Join(store, "claude", "settings.json")), "secret") {
		t.Fatal("a credential reached the store")
	}
	// The person changes their instructions: every subscription reads it.
	put(t, filepath.Join(own, "CLAUDE.md"), "answer in French", time.Now())
	if got := read(t, filepath.Join(clean.Home, "CLAUDE.md")); got != "answer in French" {
		t.Fatalf("after the person's change %q", got)
	}
	// A subscription with settings of its own: kept aside, then the person's.
	other := profile(root, "claude-old", "claude")
	put(t, filepath.Join(other.Home, "settings.json"), `{"model":"haiku"}`, time.Now())
	if _, err := Share(store, other, Personal{Claude: own}); err != nil {
		t.Fatal(err)
	}
	linkedTo(t, filepath.Join(other.Home, "settings.json"), filepath.Join(store, "claude", "settings.json"))
	backups, _ := filepath.Glob(filepath.Join(store, "backups", "claude-old", "settings.json.*"))
	if len(backups) != 1 || read(t, backups[0]) != `{"model":"haiku"}` {
		t.Fatalf("the subscription's own settings: %v", backups)
	}
	// The person's directory is untouched.
	if info, err := os.Lstat(filepath.Join(own, "CLAUDE.md")); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("the person's file changed: %v", err)
	}
	// A personal entry removed is no longer shared.
	if err := os.RemoveAll(filepath.Join(own, "agents", "critic.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := Share(store, clean, Personal{Claude: own}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(store, "claude", "agents", "critic.md")); err == nil {
		t.Fatal("a removed personal entry is still shared")
	}
}

// The person removes their settings after subscriptions were linked to
// them: each subscription gets its own settings back at its next start
// (before any agent), and one that had none is left with none, never with
// a dangling link.
func TestRemovingThePersonsSettingsRestoresEachSubscriptions(t *testing.T) {
	root := t.TempDir()
	store := SharedStore(root)
	own := filepath.Join(root, "home", ".claude")
	put(t, filepath.Join(own, "settings.json"), `{"model":"opus"}`, time.Now())
	had := profile(root, "claude-had", "claude")
	put(t, filepath.Join(had.Home, "settings.json"), `{"hooks":{"Stop":[]}}`, time.Now().Add(-time.Hour))
	none := profile(root, "claude-none", "claude")
	if err := os.MkdirAll(none.Home, 0700); err != nil {
		t.Fatal(err)
	}
	for _, p := range []Profile{had, none} {
		if _, err := Share(store, p, Personal{Claude: own}); err != nil {
			t.Fatal(err)
		}
		linkedTo(t, filepath.Join(p.Home, "settings.json"), filepath.Join(store, "claude", "settings.json"))
	}
	if err := os.Remove(filepath.Join(own, "settings.json")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []Profile{had, none} {
		if _, err := Share(store, p, Personal{Claude: own}); err != nil {
			t.Fatal(err)
		}
	}
	info, err := os.Lstat(filepath.Join(had.Home, "settings.json"))
	if err != nil || !info.Mode().IsRegular() || read(t, filepath.Join(had.Home, "settings.json")) != `{"hooks":{"Stop":[]}}` {
		t.Fatalf("the subscription's own settings were not restored: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(none.Home, "settings.json")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a subscription without settings of its own keeps %v", err)
	}
	// The person's settings come back: shared again, the subscription's kept aside again.
	put(t, filepath.Join(own, "settings.json"), `{"model":"opus"}`, time.Now())
	if _, err := Share(store, had, Personal{Claude: own}); err != nil {
		t.Fatal(err)
	}
	linkedTo(t, filepath.Join(had.Home, "settings.json"), filepath.Join(store, "claude", "settings.json"))
	if saved, _ := filepath.Glob(filepath.Join(store, "backups", "claude-had", "settings.json.*")); len(saved) != 1 {
		t.Fatalf("backups %v", saved)
	}
}

// A restoration that fails (the subscription's directory refuses it) keeps
// the link, so the next start tries again and restores the settings.
func TestAFailedSettingsRestorationIsRetried(t *testing.T) {
	root := t.TempDir()
	store := SharedStore(root)
	own := filepath.Join(root, "home", ".claude")
	put(t, filepath.Join(own, "settings.json"), `{"model":"opus"}`, time.Now())
	p := profile(root, "claude-had", "claude")
	put(t, filepath.Join(p.Home, "settings.json"), `{"hooks":{}}`, time.Now().Add(-time.Hour))
	if _, err := Share(store, p, Personal{Claude: own}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(own, "settings.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p.Home, 0500); err != nil {
		t.Fatal(err)
	}
	if _, err := Share(store, p, Personal{Claude: own}); err == nil {
		t.Fatal("a restoration into a read-only directory reported no error")
	}
	if err := os.Chmod(p.Home, 0700); err != nil {
		t.Fatal(err)
	}
	linkedTo(t, filepath.Join(p.Home, "settings.json"), filepath.Join(store, "claude", "settings.json"))
	if _, err := Share(store, p, Personal{Claude: own}); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(filepath.Join(p.Home, "settings.json")); err != nil || !info.Mode().IsRegular() || read(t, filepath.Join(p.Home, "settings.json")) != `{"hooks":{}}` {
		t.Fatalf("not restored on retry: %v", err)
	}
}
