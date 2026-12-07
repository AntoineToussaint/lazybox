package relocate

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/procid"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/codecheckpoints"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/repositories"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/sessionstore"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/sessionhost"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/sources/github"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func seed(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
	git(t, path, "init", "-b", "main")
	git(t, path, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "-m", "initial")
}

type bareClone struct{ source string }

func (c bareClone) Clone(ctx context.Context, _, destination, _ string) error {
	return exec.CommandContext(ctx, "git", "clone", "--bare", c.source, destination).Run()
}

// place is a folder that holds an environment root at "old" and room for it
// at "new", resolved as the Runner resolves its roots.
func place(t *testing.T) (from, to string) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(base, "old"), filepath.Join(base, "new")
}

// empty is an environment root with one environment and no records.
func empty(t *testing.T) (from, to, state string) {
	t.Helper()
	from, to = place(t)
	state = filepath.Join(from, "working", "state")
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	return from, to, state
}

func writeJSON(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func readJSON(t *testing.T, path string, value any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, value); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

type environment struct {
	from, to string
	// worktrees is where the workspaces' worktrees are, when not in the root.
	worktrees string
	workspace collections.Collection
	// external is a repository outside the root: it does not move.
	external string
	// updated is when the fixture conversation was last active.
	updated time.Time
}

// populated is a Working environment as a Runner leaves it, made with the
// Runner's own packages: a source copy the importer made inside the state, a
// repository outside the root, one workspace with a worktree of each, and a
// record in every store a relocation rewrites.
func populated(t *testing.T) environment { t.Helper(); return populatedWith(t, false) }

// populatedWith is populated, with its worktrees outside the root when
// kept is set (storage.json's "workspaces"), as the Runner records them.
func populatedWith(t *testing.T, kept bool) environment {
	t.Helper()
	from, to := place(t)
	directory := filepath.Join(from, "working")
	state, worktrees := filepath.Join(directory, "state"), filepath.Join(directory, "collections")
	if kept {
		worktrees = filepath.Join(filepath.Dir(from), "workspaces", "working")
		writeJSON(t, filepath.Join(state, "worktree-root.json"), map[string]string{"worktreeRoot": worktrees})
	}
	upstream, external := filepath.Join(filepath.Dir(from), "upstream"), filepath.Join(filepath.Dir(from), "external")
	seed(t, upstream)
	seed(t, external)
	library, err := collections.New(worktrees, nil)
	if err != nil {
		t.Fatal(err)
	}
	importer, err := repositories.New(filepath.Join(state, "repositories"), library, bareClone{upstream})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	imported, err := importer.Import(ctx, github.Repository{ID: 42, Name: "api", FullName: "team/api", CloneURL: "https://github.com/team/api.git", HTMLURL: "https://github.com/team/api", DefaultBranch: "main"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if !importer.Owns(imported) {
		t.Fatal("fixture: the importer does not own its copy")
	}
	local, err := library.RegisterRepository(ctx, collections.Repository{ID: "local", Path: external})
	if err != nil {
		t.Fatal(err)
	}
	workspace, err := library.Create(ctx, "request", collections.Spec{Name: "Feature", Members: []collections.MemberSpec{{Name: "api", RepositoryID: imported.ID}, {Name: "tool", RepositoryID: local.ID}}})
	if err != nil {
		t.Fatal(err)
	}
	if err = library.Close(); err != nil {
		t.Fatal(err)
	}
	member := workspace.Members[0].Path
	// A conversation outside a workspace, in a folder of the state.
	outside := filepath.Join(state, "assistants", "help")
	if err = os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	store, err := sessionstore.OpenSQLite(filepath.Join(state, "sessions.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Create(ctx, sessionstore.Record{ID: "ATTEMPT", ConversationID: "ATTEMPT", Cwd: outside, CreatedAt: time.Unix(1, 0).UTC(), UpdatedAt: time.Unix(2, 0).UTC()}); err != nil {
		t.Fatal(err)
	}
	conversation, err := store.Get(ctx, "ATTEMPT")
	if err = errors.Join(err, store.Close()); err != nil {
		t.Fatal(err)
	}
	if err = accounts.StoreProfile(state, accounts.Profile{ID: "personal", Provider: "codex", Isolation: "environment", Home: filepath.Join(state, "accounts", "personal", "codex")}); err != nil {
		t.Fatal(err)
	}
	point := codecheckpoints.Point{Ref: "before", Repos: []codecheckpoints.RepoPoint{{Member: "api", Path: member}}}
	writeJSON(t, filepath.Join(state, "code-checkpoints", "CONVERSATION.json"), codecheckpoints.Record{Conversation: "CONVERSATION", Turns: []codecheckpoints.Turn{{Seq: 1, Before: point, After: &point}}, Reverts: []codecheckpoints.Revert{{ID: "r1", Safety: point, Target: point}}, Last: map[string]codecheckpoints.RepoPoint{"api": {Member: "api", Path: member}}})
	soon := time.Now().Add(time.Hour)
	writeJSON(t, filepath.Join(state, "repository-requests.json"), []runner.RepositoryRequest{{ID: "repo-1", State: runner.RequestAdded, CreatedAt: time.Now(), ExpiresAt: soon, ResolvedAt: time.Now(), Added: []runner.WorkspaceRepository{{Name: "api", Path: member}}}})
	writeJSON(t, filepath.Join(state, "conversation-starts.json"), []runner.ConversationStart{{ID: "start-1", State: "pending", Cwd: outside, CreatedAt: time.Now(), ExpiresAt: soon}})
	// Written by hand, as a person writes it: a setting the Runner's Config
	// does not hold must survive.
	config := `{"profiles": [], "worktreeRoot": ` + quote(worktrees) + `, "remote": {"httpsPort": 8443}}`
	if err = os.WriteFile(filepath.Join(directory, "runner.config.json"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	// The launcher's selection of a shared subscription store: this environment's own.
	writeJSON(t, filepath.Join(from, "subscriptions.json"), map[string]any{"version": 1, "state": state})
	env := environment{from: from, to: to, workspace: workspace, external: external, updated: conversation.UpdatedAt}
	if kept {
		env.worktrees = worktrees
	}
	return env
}

func quote(s string) string { data, _ := json.Marshal(s); return string(data) }

// verify checks a relocated environment as its next Runner uses it.
func verify(t *testing.T, env environment) {
	t.Helper()
	ctx := context.Background()
	directory := filepath.Join(env.to, "working")
	state, worktrees := filepath.Join(directory, "state"), filepath.Join(directory, "collections")
	// What the Runner does when it starts, then what a session's start does:
	// Acquire validates every member's worktree against Git.
	manager, err := collections.New(worktrees, nil)
	if err != nil {
		t.Fatalf("the workspaces do not open at the new root: %v", err)
	}
	defer manager.Close()
	if _, err = manager.Acquire(ctx, env.workspace.ID, "OWNER", func(string) bool { return false }); err != nil {
		t.Fatalf("the workspace does not validate at the new root: %v", err)
	}
	moved, err := manager.Get(env.workspace.ID)
	if err != nil {
		t.Fatal(err)
	}
	if moved.Root != filepath.Join(worktrees, env.workspace.Slug) || len(moved.Members) != 2 {
		t.Fatalf("workspace record: %+v", moved)
	}
	source := filepath.Join(state, "repositories", "github-42", "source.git")
	if moved.Members[0].CommonDir != source {
		t.Fatalf("the member of the moved source copy names %s, want %s", moved.Members[0].CommonDir, source)
	}
	if moved.Members[1].CommonDir != env.workspace.Members[1].CommonDir {
		t.Fatalf("the repository outside the root did not move, yet its member names %s", moved.Members[1].CommonDir)
	}
	for _, member := range moved.Members {
		if !within(env.to, member.Path) {
			t.Fatalf("member still at %s", member.Path)
		}
		git(t, member.Path, "status", "--short")
	}
	// Both sides of each worktree agree: the repository lists the new path.
	for at, member := range map[string]collections.Member{source: moved.Members[0], env.external: moved.Members[1]} {
		if list := git(t, at, "worktree", "list", "--porcelain"); !strings.Contains(list, "worktree "+member.Path+"\n") || strings.Contains(list, env.from) {
			t.Fatalf("%s lists its worktrees as:\n%s", at, list)
		}
	}
	// The importer owns its copy again: it refreshes only a copy whose record
	// names where it is.
	importer, err := repositories.New(filepath.Join(state, "repositories"), manager, bareClone{})
	if err != nil {
		t.Fatal(err)
	}
	imported, ok := manager.Repository("github-42")
	if !ok || imported.Path != source || !importer.Owns(imported) {
		t.Fatalf("the source copy is not the importer's at the new root: %+v", imported)
	}
	outside := filepath.Join(state, "assistants", "help")
	store, err := sessionstore.OpenSQLite(filepath.Join(state, "sessions.db"))
	if err != nil {
		t.Fatal(err)
	}
	record, err := store.Get(ctx, "ATTEMPT")
	if err = errors.Join(err, store.Close()); err != nil {
		t.Fatal(err)
	}
	if record.Cwd != outside {
		t.Fatalf("conversation directory: %s", record.Cwd)
	}
	if !record.UpdatedAt.Equal(env.updated) {
		t.Fatalf("moving a folder counted as activity: updated %s", record.UpdatedAt)
	}
	profiles, err := accounts.LoadProfiles(state)
	if err != nil || len(profiles) != 1 || profiles[0].Home != filepath.Join(state, "accounts", "personal", "codex") {
		t.Fatalf("saved subscriptions: %+v %v", profiles, err)
	}
	var checkpoints codecheckpoints.Record
	readJSON(t, filepath.Join(state, "code-checkpoints", "CONVERSATION.json"), &checkpoints)
	member := moved.Members[0].Path
	if checkpoints.Turns[0].Before.Repos[0].Path != member || checkpoints.Turns[0].After.Repos[0].Path != member || checkpoints.Reverts[0].Safety.Repos[0].Path != member || checkpoints.Reverts[0].Target.Repos[0].Path != member || checkpoints.Last["api"].Path != member {
		t.Fatalf("checkpoints: %+v", checkpoints)
	}
	var requests []runner.RepositoryRequest
	readJSON(t, filepath.Join(state, "repository-requests.json"), &requests)
	if len(requests) != 1 || requests[0].Added[0].Path != member {
		t.Fatalf("repository requests: %+v", requests)
	}
	var starts []runner.ConversationStart
	readJSON(t, filepath.Join(state, "conversation-starts.json"), &starts)
	if len(starts) != 1 || starts[0].Cwd != outside {
		t.Fatalf("conversation requests: %+v", starts)
	}
	var config struct {
		WorktreeRoot string `json:"worktreeRoot"`
		Remote       struct {
			HTTPSPort int `json:"httpsPort"`
		} `json:"remote"`
	}
	readJSON(t, filepath.Join(directory, "runner.config.json"), &config)
	if config.WorktreeRoot != worktrees || config.Remote.HTTPSPort != 8443 {
		t.Fatalf("configuration: %+v", config)
	}
	var selection struct{ State string }
	readJSON(t, filepath.Join(env.to, "subscriptions.json"), &selection)
	if selection.State != state {
		t.Fatalf("shared subscription store: %s", selection.State)
	}
	if _, err = os.Lstat(env.from); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the old root is still there: %v", err)
	}
	if _, err = os.Lstat(filepath.Join(directory, "launch.lock")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the launcher lock was not released: %v", err)
	}
}

// Worktrees that storage.json keeps outside the root stay where they are,
// and are repaired: their records and Git files name the moved source copy.
func TestRelocateRepairsWorktreesKeptOutsideTheRoot(t *testing.T) {
	env := populatedWith(t, true)
	if _, err := Run(context.Background(), Options{From: env.from, To: env.to}); err != nil {
		t.Fatal(err)
	}
	manager, err := collections.New(env.worktrees, nil)
	if err != nil {
		t.Fatalf("the workspaces do not open where they are kept: %v", err)
	}
	defer manager.Close()
	if _, err = manager.Acquire(context.Background(), env.workspace.ID, "OWNER", func(string) bool { return false }); err != nil {
		t.Fatalf("the workspace does not validate after the move: %v", err)
	}
	moved, err := manager.Get(env.workspace.ID)
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(env.to, "working", "state", "repositories", "github-42", "source.git")
	if moved.Members[0].Path != env.workspace.Members[0].Path || moved.Members[0].CommonDir != source {
		t.Fatalf("member: %+v, want it where it was, on %s", moved.Members[0], source)
	}
	if list := git(t, source, "worktree", "list", "--porcelain"); !strings.Contains(list, "worktree "+moved.Members[0].Path+"\n") {
		t.Fatalf("the moved source copy lists its worktrees as:\n%s", list)
	}
	var record struct{ WorktreeRoot string }
	readJSON(t, filepath.Join(env.to, "working", "state", "worktree-root.json"), &record)
	if record.WorktreeRoot != env.worktrees {
		t.Fatalf("the Runner's record of its worktrees: %s", record.WorktreeRoot)
	}
}

func TestRelocateMovesTheRootAndEveryRecordFollows(t *testing.T) {
	env := populated(t)
	// What sent the person here: the root moved by hand, with a symlink left
	// behind, is one the Runner refuses.
	report, err := Run(context.Background(), Options{From: env.from, To: env.to})
	if err != nil {
		t.Fatal(err)
	}
	if report.Resumed || report.AlreadyDone || len(report.Problems) != 1 || !strings.Contains(report.Problems[0], "sign in again") {
		t.Fatalf("report: %+v", report)
	}
	verify(t, env)
	j, err := readJournal(env.to)
	if err != nil || j.State != "done" || j.From != env.from || j.To != env.to || len(j.Steps) != 8 {
		t.Fatalf("journal: %+v %v", j, err)
	}
	again, err := Run(context.Background(), Options{From: env.from, To: env.to})
	if err != nil || !again.AlreadyDone {
		t.Fatalf("a finished relocation run again: %+v %v", again, err)
	}
}

func TestRelocateContinuesAfterAFailure(t *testing.T) {
	env := populated(t)
	broken := errors.New("injected failure")
	_, err := Run(context.Background(), Options{From: env.from, To: env.to, before: func(step string) error {
		if step == "working/workspaces" {
			return broken
		}
		return nil
	}})
	if !errors.Is(err, broken) || !strings.Contains(err.Error(), "run the same relocation again") {
		t.Fatalf("failure after the rename: %v", err)
	}
	if _, err = os.Lstat(env.from); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the root was not moved before the failing step")
	}
	j, err := readJournal(env.to)
	if err != nil || j.State != "rewriting" || strings.Join(j.Steps, " ") != "working/configuration working/repositories" {
		t.Fatalf("journal after the failure: %+v %v", j, err)
	}
	// Half rewritten, the root is what a Runner refuses: the reason a
	// relocation must be finished, not started over.
	if _, err = collections.New(filepath.Join(env.to, "working", "collections"), nil); err == nil || !strings.Contains(err.Error(), "invalid collection record") {
		t.Fatalf("the workspaces opened before their records were rewritten: %v", err)
	}
	report, err := Run(context.Background(), Options{From: env.from, To: env.to})
	if err != nil || !report.Resumed {
		t.Fatalf("second run: %+v %v", report, err)
	}
	verify(t, env)
	if j, err = readJournal(env.to); err != nil || j.State != "done" || len(j.Steps) != 8 {
		t.Fatalf("journal after the second run: %+v %v", j, err)
	}
}

// untouched fails the test unless a refused relocation changed nothing.
func untouched(t *testing.T, from, to string, want map[string]bool) {
	t.Helper()
	if _, err := os.Lstat(to); !errors.Is(err, os.ErrNotExist) && !want[to] {
		t.Fatalf("TO appeared: %v", err)
	}
	for _, left := range []string{filepath.Join(from, JournalFile), filepath.Join(from, "working", "launch.lock")} {
		if _, err := os.Lstat(left); !errors.Is(err, os.ErrNotExist) && !want[left] {
			t.Fatalf("a refused relocation left %s", left)
		}
	}
	if info, err := os.Lstat(filepath.Join(from, "working", "state")); err != nil || !info.IsDir() {
		t.Fatalf("the root is no longer at FROM: %v", err)
	}
}

func TestRelocateRefusesWhileASessionHostRuns(t *testing.T) {
	from, to, state := empty(t)
	// A session host is its process: the record of one that runs is a live
	// agent, whether or not a Runner is attached to it.
	child := exec.Command("sleep", "60")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = child.Process.Kill(); _ = child.Wait() })
	identity, err := procid.Of(child.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	writeJSON(t, filepath.Join(state, "hosts", "HOSTLIVE0001", "host.json"), sessionhost.Record{Protocol: 1, ID: "HOSTLIVE0001", PID: identity.PID, Started: identity.Start, Port: 1, Token: "t", Kind: "agent", Owner: "EXECUTION", Label: "claude · feature"})
	// One whose process is gone is no reason to refuse.
	writeJSON(t, filepath.Join(state, "command-hosts", "HOSTGONE0001", "host.json"), sessionhost.Record{Protocol: 1, ID: "HOSTGONE0001", PID: identity.PID, Started: identity.Start - 1, Port: 1, Token: "t", Kind: "command", Label: "npm test"})
	_, err = Run(context.Background(), Options{From: from, To: to})
	var inUse *InUseError
	if !errors.As(err, &inUse) || len(inUse.Hosts) != 1 {
		t.Fatalf("relocated under a live agent: %v", err)
	}
	if h := inUse.Hosts[0]; h.Channel != "working" || h.Kind != "agent" || h.ID != "HOSTLIVE0001" || h.Label != "claude · feature" || h.PID != identity.PID {
		t.Fatalf("live host: %+v", h)
	}
	if text := err.Error(); !strings.Contains(text, "working agent HOSTLIVE0001 (claude · feature") || strings.Contains(text, "HOSTGONE0001") {
		t.Fatalf("the refusal does not name what runs: %s", text)
	}
	untouched(t, from, to, nil)
	// The agent ended: the same relocation goes through.
	_ = child.Process.Kill()
	_ = child.Wait()
	if _, err = Run(context.Background(), Options{From: from, To: to}); err != nil {
		t.Fatalf("after the agent ended: %v", err)
	}
}

func TestRelocateRefusesAnEnvironmentInUse(t *testing.T) {
	t.Run("a running Runner", func(t *testing.T) {
		from, to, state := empty(t)
		lock, err := os.OpenFile(filepath.Join(state, "runner.lock"), os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer lock.Close()
		if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			t.Fatal(err)
		}
		_, err = Run(context.Background(), Options{From: from, To: to})
		var inUse *InUseError
		if !errors.As(err, &inUse) || !strings.Contains(err.Error(), "the working Runner is running") {
			t.Fatalf("relocated under a running Runner: %v", err)
		}
		untouched(t, from, to, nil)
	})
	t.Run("a running launcher", func(t *testing.T) {
		from, to, _ := empty(t)
		lock := filepath.Join(from, "working", "launch.lock")
		writeJSON(t, filepath.Join(lock, "owner.json"), map[string]int{"pid": os.Getpid()})
		_, err := Run(context.Background(), Options{From: from, To: to})
		var inUse *InUseError
		if !errors.As(err, &inUse) || !strings.Contains(err.Error(), "the working launcher is running or building") {
			t.Fatalf("relocated under a running launcher: %v", err)
		}
		untouched(t, from, to, map[string]bool{lock: true})
		var owner struct{ PID int }
		readJSON(t, filepath.Join(lock, "owner.json"), &owner)
		if owner.PID != os.Getpid() {
			t.Fatal("the launcher's lock was taken from it")
		}
	})
	// Nothing held the lock when it was read; a launcher took it before
	// relocation did. Relocation used to delete it and take its place.
	for name, complete := range map[string]bool{"a launcher that started after the check": true, "a launcher that has only just made its lock": false} {
		t.Run(name, func(t *testing.T) {
			from, to, _ := empty(t)
			lock := filepath.Join(from, "working", "launch.lock")
			beforeLaunchers = func() {
				if err := os.Mkdir(lock, 0o755); err != nil {
					t.Fatal(err)
				}
				if complete {
					writeJSON(t, filepath.Join(lock, "owner.json"), map[string]int{"pid": os.Getpid()})
				}
			}
			t.Cleanup(func() { beforeLaunchers = nil })
			_, err := Run(context.Background(), Options{From: from, To: to})
			if err == nil || !strings.Contains(err.Error(), "the working launcher started meanwhile; nothing was changed") {
				t.Fatalf("relocated under a launcher that had just started: %v", err)
			}
			untouched(t, from, to, map[string]bool{lock: true})
			if complete {
				var owner struct{ PID int }
				readJSON(t, filepath.Join(lock, "owner.json"), &owner)
				if owner.PID != os.Getpid() {
					t.Fatal("the launcher's lock was taken from it")
				}
			} else if entries, err := os.ReadDir(lock); err != nil || len(entries) != 0 {
				t.Fatalf("the launcher's new lock was replaced: %v %v", entries, err)
			}
		})
	}
	t.Run("a lock left by a launcher that is gone is taken over, once", func(t *testing.T) {
		from, to, _ := empty(t)
		lock := filepath.Join(from, "working", "launch.lock")
		gone := exec.Command("true")
		if err := gone.Run(); err != nil {
			t.Fatal(err)
		}
		writeJSON(t, filepath.Join(lock, "owner.json"), map[string]int{"pid": gone.Process.Pid})
		if err := takeLauncherLock(lock); err != nil {
			t.Fatalf("a dead launcher's lock was not taken over: %v", err)
		}
		if entries, _ := os.ReadDir(lock); len(entries) != 0 {
			t.Fatalf("the dead owner's record is still in the lock: %v", entries)
		}
		// Taken: a second contender, which also saw the dead lock, gets nothing.
		if err := takeLauncherLock(lock); err == nil {
			t.Fatal("the lock was taken twice")
		}
		siblings, _ := os.ReadDir(filepath.Dir(lock))
		for _, entry := range siblings {
			if strings.Contains(entry.Name(), ".stale-") {
				t.Fatalf("the dead lock was left beside the new one: %s", entry.Name())
			}
		}
		_ = to
	})
	t.Run("a build in progress", func(t *testing.T) {
		from, to, _ := empty(t)
		writeJSON(t, filepath.Join(from, "stage.lock", "owner.json"), map[string]int{"pid": os.Getpid()})
		if _, err := Run(context.Background(), Options{From: from, To: to}); err == nil || !strings.Contains(err.Error(), "stage.lock") {
			t.Fatalf("relocated under a stage: %v", err)
		}
		untouched(t, from, to, nil)
	})
}

func TestRelocateRefusesUnsafePaths(t *testing.T) {
	refused := func(t *testing.T, from, to, want string) {
		t.Helper()
		if _, err := Run(context.Background(), Options{From: from, To: to}); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("want a refusal with %q, got %v", want, err)
		}
	}
	t.Run("TO is not empty", func(t *testing.T) {
		from, to, _ := empty(t)
		if err := os.MkdirAll(filepath.Join(to, "something"), 0o700); err != nil {
			t.Fatal(err)
		}
		refused(t, from, to, "TO exists and is not empty")
		untouched(t, from, to, map[string]bool{to: true})
	})
	t.Run("TO is an empty folder", func(t *testing.T) {
		from, to, _ := empty(t)
		if err := os.Mkdir(to, 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := Run(context.Background(), Options{From: from, To: to}); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(to, "working", "state")); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("FROM is a symlink", func(t *testing.T) {
		// The state this command exists for: the root moved by hand, with a
		// symlink left at the old path.
		from, to, _ := empty(t)
		moved := filepath.Join(filepath.Dir(from), "moved-by-hand")
		if err := os.Rename(from, moved); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(moved, from); err != nil {
			t.Fatal(err)
		}
		refused(t, from, to, "FROM is a symlink")
		if _, err := os.Lstat(filepath.Join(moved, "working", "state")); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("TO is a symlink", func(t *testing.T) {
		from, to, _ := empty(t)
		elsewhere := filepath.Join(filepath.Dir(from), "elsewhere")
		if err := os.Mkdir(elsewhere, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(elsewhere, to); err != nil {
			t.Fatal(err)
		}
		refused(t, from, to, "TO is a symlink")
		untouched(t, from, to, map[string]bool{to: true})
	})
	t.Run("one inside the other", func(t *testing.T) {
		from, to, _ := empty(t)
		refused(t, from, filepath.Join(from, "working", "inside"), "neither inside the other")
		refused(t, filepath.Join(from, "working"), from, "neither inside the other")
		refused(t, from, from, "neither inside the other")
		untouched(t, from, to, nil)
	})
	t.Run("FROM is not an environment root", func(t *testing.T) {
		from, to := place(t)
		if err := os.MkdirAll(filepath.Join(from, "documents"), 0o700); err != nil {
			t.Fatal(err)
		}
		refused(t, from, to, "FROM holds no environment")
		refused(t, filepath.Join(filepath.Dir(from), "absent"), to, "FROM does not exist")
		refused(t, "relative", to, "FROM must be an absolute path")
	})
}

func TestMoverRewritesOnlyPathsUnderTheOldRoot(t *testing.T) {
	move := Mover("/a/root", "/b/new")
	for path, want := range map[string]string{"/a/root": "/b/new", "/a/root/dev/state": "/b/new/dev/state", "/a/root-other/x": "/a/root-other/x", "/elsewhere/a/root/x": "/elsewhere/a/root/x", "": ""} {
		if got := move(path); got != want {
			t.Fatalf("%q moved to %q, want %q", path, got, want)
		}
	}
}

func TestRelocateAgainFromWhereItWasMoved(t *testing.T) {
	from, to, _ := empty(t)
	if _, err := Run(context.Background(), Options{From: from, To: to}); err != nil {
		t.Fatal(err)
	}
	// The root carries the record of its first move; a second move is a new one.
	third := filepath.Join(filepath.Dir(to), "third")
	report, err := Run(context.Background(), Options{From: to, To: third})
	if err != nil || report.Resumed || report.AlreadyDone {
		t.Fatalf("second move: %+v %v", report, err)
	}
	if j, err := readJournal(third); err != nil || j.State != "done" || j.From != to || j.To != third {
		t.Fatalf("journal: %+v %v", j, err)
	}
}
