package relocate

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/installation"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/procid"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/codecheckpoints"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/repositories"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/sessionstore"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/sessionhost"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/sources/github"
)

// installedApp is an installed release in a temporary home, as its Runner
// leaves it: workspaces in the default <data>/workspaces with a worktree of
// a checkout in the person's home and of a source copy the importer made,
// a record in every store that names a worktree, and its service installed.
type installedApp struct {
	in installation.Installer
	// old is where the worktrees are; setting the new "workspaces"; to where
	// the worktrees go (<setting>/lazybox).
	old, setting, to string
	// checkout is a repository in the person's home: it does not move.
	checkout  string
	workspace collections.Collection
	// updated is when the fixture conversation was last active.
	updated time.Time
}

// runtimeLayout lays out a release runtime with stand-in executables: what
// writing the service definition reads.
func runtimeLayout(t *testing.T, root string) installation.Layout {
	t.Helper()
	l := installation.Layout{Root: root}
	for _, exe := range []string{l.CLI(), l.Runner(), l.Node()} {
		if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, script := range []string{l.Worker(), l.BrowserWorker()} {
		if err := os.MkdirAll(filepath.Dir(script), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(script, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(l.Version(), []byte("1.2.3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return l
}

// installedHome is an installed release in an empty temporary home, with
// Lazybox's own supervisor as its service manager (it needs no system service).
func installedHome(t *testing.T) (installation.Installer, string) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(base, "home")
	paths, err := installation.PathsFor(runtime.GOOS, func(name string) string { return map[string]string{"HOME": home}[name] })
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(paths.State, 0o700); err != nil {
		t.Fatal(err)
	}
	return installation.Installer{Paths: paths, Layout: runtimeLayout(t, filepath.Join(base, "runtime")), Manager: installation.Supervisor{}}, base
}

func installed(t *testing.T) installedApp {
	t.Helper()
	in, base := installedHome(t)
	p := in.Paths
	ctx := context.Background()
	if _, err := in.Install(ctx, false); err != nil {
		t.Fatal(err)
	}
	// What the Runner records when it opens its worktrees (checkWorktreeRoot).
	if err := runner.RecordWorktreeRoot(p.State, p.Worktrees); err != nil {
		t.Fatal(err)
	}
	upstream, checkout := filepath.Join(base, "upstream"), filepath.Join(p.Home, "development", "project")
	seed(t, upstream)
	seed(t, checkout)
	library, err := collections.New(p.Worktrees, nil)
	if err != nil {
		t.Fatal(err)
	}
	importer, err := repositories.New(filepath.Join(p.State, "repositories"), library, bareClone{upstream})
	if err != nil {
		t.Fatal(err)
	}
	imported, err := importer.Import(ctx, github.Repository{ID: 42, Name: "api", FullName: "team/api", CloneURL: "https://github.com/team/api.git", HTMLURL: "https://github.com/team/api", DefaultBranch: "main"}, "")
	if err != nil {
		t.Fatal(err)
	}
	local, err := library.RegisterRepository(ctx, collections.Repository{ID: "project", Path: checkout})
	if err != nil {
		t.Fatal(err)
	}
	workspace, err := library.Create(ctx, "request", collections.Spec{Name: "Feature", Members: []collections.MemberSpec{{Name: "project", RepositoryID: local.ID}, {Name: "api", RepositoryID: imported.ID}}})
	if err != nil {
		t.Fatal(err)
	}
	if err = library.Close(); err != nil {
		t.Fatal(err)
	}
	member := workspace.Members[0].Path
	store, err := sessionstore.OpenSQLite(filepath.Join(p.State, "sessions.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Create(ctx, sessionstore.Record{ID: "ATTEMPT", ConversationID: "ATTEMPT", Cwd: member, CreatedAt: time.Unix(1, 0).UTC(), UpdatedAt: time.Unix(2, 0).UTC()}); err != nil {
		t.Fatal(err)
	}
	conversation, err := store.Get(ctx, "ATTEMPT")
	if err = errors.Join(err, store.Close()); err != nil {
		t.Fatal(err)
	}
	point := codecheckpoints.Point{Ref: "before", Repos: []codecheckpoints.RepoPoint{{Member: "project", Path: member}}}
	writeJSON(t, filepath.Join(p.State, "code-checkpoints", "CONVERSATION.json"), codecheckpoints.Record{Conversation: "CONVERSATION", Turns: []codecheckpoints.Turn{{Seq: 1, Before: point, After: &point}}, Last: map[string]codecheckpoints.RepoPoint{"project": {Member: "project", Path: member}}})
	soon := time.Now().Add(time.Hour)
	writeJSON(t, filepath.Join(p.State, "repository-requests.json"), []runner.RepositoryRequest{{ID: "repo-1", State: runner.RequestAdded, CreatedAt: time.Now(), ExpiresAt: soon, ResolvedAt: time.Now(), Added: []runner.WorkspaceRepository{{Name: "project", Path: member}}}})
	writeJSON(t, filepath.Join(p.State, "conversation-starts.json"), []runner.ConversationStart{{ID: "start-1", State: "pending", Cwd: member, CreatedAt: time.Now(), ExpiresAt: soon}})
	setting := filepath.Join(p.Home, ".lazybox")
	return installedApp{in: in, old: p.Worktrees, setting: setting, to: filepath.Join(setting, "lazybox"), checkout: checkout, workspace: workspace, updated: conversation.UpdatedAt}
}

// verifyInstalled checks the moved workspaces as the next Runner, and Git, use them.
func verifyInstalled(t *testing.T, app installedApp) {
	t.Helper()
	ctx := context.Background()
	p := app.in.Paths
	if _, err := os.Lstat(app.old); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the old worktree folder is still there: %v", err)
	}
	// What the next Runner does: the folder storage.json now names, the one
	// its state recorded, and every record opening and validating there.
	now, err := installation.PathsFor(runtime.GOOS, func(name string) string { return map[string]string{"HOME": p.Home}[name] })
	if err != nil || now.Worktrees != app.to || now.WorktreesFrom != installation.FromStorage {
		t.Fatalf("storage.json resolves the worktrees to %s (%s): %v", now.Worktrees, now.WorktreesFrom, err)
	}
	if recorded, err := runner.WorktreeRootOf(p.State, ""); err != nil || recorded != app.to {
		t.Fatalf("state/worktree-root.json names %s: %v", recorded, err)
	}
	manager, err := collections.New(app.to, nil)
	if err != nil {
		t.Fatalf("the workspaces do not open in the new folder: %v", err)
	}
	defer manager.Close()
	if _, err = manager.Acquire(ctx, app.workspace.ID, "OWNER", func(string) bool { return false }); err != nil {
		t.Fatalf("the workspace does not validate in the new folder: %v", err)
	}
	if err = manager.Release(app.workspace.ID, "OWNER"); err != nil {
		t.Fatal(err)
	}
	moved, err := manager.Get(app.workspace.ID)
	if err != nil {
		t.Fatal(err)
	}
	if moved.Root != filepath.Join(app.to, app.workspace.Slug) || len(moved.Members) != 2 {
		t.Fatalf("workspace record: %+v", moved)
	}
	source := filepath.Join(p.State, "repositories", "github-42", "source.git")
	for i, member := range moved.Members {
		if !within(app.to, member.Path) || member.CommonDir != app.workspace.Members[i].CommonDir {
			t.Fatalf("member %+v, want it in %s on %s", member, app.to, app.workspace.Members[i].CommonDir)
		}
		// Git's link from the worktree (its .git file) leads to its repository.
		git(t, member.Path, "status", "--short")
	}
	// And the repository's link (worktrees/*/gitdir) leads to the worktree:
	// the person's checkout and the source copy list the new path only.
	for at, member := range map[string]collections.Member{app.checkout: moved.Members[0], source: moved.Members[1]} {
		if list := git(t, at, "worktree", "list", "--porcelain"); !strings.Contains(list, "worktree "+member.Path+"\n") || strings.Contains(list, app.old) || strings.Contains(list, "prunable") {
			t.Fatalf("%s lists its worktrees as:\n%s", at, list)
		}
	}
	if library, ok := manager.Repository("project"); !ok || library.Path != app.checkout {
		t.Fatalf("the checkout in the library: %+v", library)
	}
	member := moved.Members[0].Path
	store, err := sessionstore.OpenSQLite(filepath.Join(p.State, "sessions.db"))
	if err != nil {
		t.Fatal(err)
	}
	record, err := store.Get(ctx, "ATTEMPT")
	if err = errors.Join(err, store.Close()); err != nil {
		t.Fatal(err)
	}
	if record.Cwd != member || !record.UpdatedAt.Equal(app.updated) {
		t.Fatalf("conversation: %s, updated %s", record.Cwd, record.UpdatedAt)
	}
	var checkpoints codecheckpoints.Record
	readJSON(t, filepath.Join(p.State, "code-checkpoints", "CONVERSATION.json"), &checkpoints)
	if checkpoints.Turns[0].Before.Repos[0].Path != member || checkpoints.Turns[0].After.Repos[0].Path != member || checkpoints.Last["project"].Path != member {
		t.Fatalf("checkpoints: %+v", checkpoints)
	}
	var requests []runner.RepositoryRequest
	readJSON(t, filepath.Join(p.State, "repository-requests.json"), &requests)
	if len(requests) != 1 || requests[0].Added[0].Path != member {
		t.Fatalf("repository requests: %+v", requests)
	}
	var starts []runner.ConversationStart
	readJSON(t, filepath.Join(p.State, "conversation-starts.json"), &starts)
	if len(starts) != 1 || starts[0].Cwd != member {
		t.Fatalf("conversation requests: %+v", starts)
	}
	// The service starts the Runner on the new folder.
	var service installation.Service
	readJSON(t, app.in.Definition(), &service)
	if args := strings.Join(service.Arguments, " "); !strings.Contains(args, "--worktrees "+app.to) || strings.Contains(args, app.old) {
		t.Fatalf("the service starts the Runner with %s", args)
	}
	// Nothing is held any more: the Runner can take its lock.
	if _, err = os.Stat(filepath.Join(p.State, "runner.lock")); err == nil {
		t.Fatal("the move left a Runner lock where none was")
	}
}

func TestWorkspacesMoveTheInstalledAppsWorktreesAndEveryRecordFollows(t *testing.T) {
	app := installed(t)
	report, err := Workspaces(context.Background(), WorkspacesOptions{Installer: app.in, Workspaces: app.setting})
	if err != nil {
		t.Fatal(err)
	}
	if report.From != app.old || report.To != app.to || report.Resumed || report.AlreadyDone || len(report.Problems) != 0 {
		t.Fatalf("report: %+v", report)
	}
	verifyInstalled(t, app)
	j, err := readJournalFile(filepath.Join(app.in.Paths.Support, WorkspacesJournal))
	if err != nil || j.State != "done" || j.From != app.old || j.To != app.to || j.Workspaces != app.setting || len(j.Steps) != 10 {
		t.Fatalf("journal: %+v %v", j, err)
	}
	// Run again: nothing to do, nothing changed.
	again, err := Workspaces(context.Background(), WorkspacesOptions{Installer: app.in, Workspaces: app.setting})
	if err != nil || !again.AlreadyDone || len(again.Done) != 0 {
		t.Fatalf("a finished move run again: %+v %v", again, err)
	}
	verifyInstalled(t, app)
}

func TestWorkspacesMoveContinuesAfterAFailure(t *testing.T) {
	app := installed(t)
	broken := errors.New("injected failure")
	_, err := Workspaces(context.Background(), WorkspacesOptions{Installer: app.in, Workspaces: app.setting, before: func(step string) error {
		if step == "lazybox/workspaces" {
			return broken
		}
		return nil
	}})
	if !errors.Is(err, broken) || !strings.Contains(err.Error(), "lazybox relocate --workspaces "+app.setting) {
		t.Fatalf("failure after the rename: %v", err)
	}
	if _, err = os.Lstat(app.old); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the worktrees were not moved before the failing step")
	}
	j, err := readJournalFile(filepath.Join(app.in.Paths.Support, WorkspacesJournal))
	if err != nil || j.State != "rewriting" || strings.Join(j.Steps, " ") != "lazybox/configuration lazybox/repositories" {
		t.Fatalf("journal after the failure: %+v %v", j, err)
	}
	// Half done, the records are what a Runner refuses: the move must be finished.
	if _, err = collections.New(app.to, nil); err == nil || !strings.Contains(err.Error(), "invalid collection record") {
		t.Fatalf("the workspaces opened before their records were rewritten: %v", err)
	}
	// Another folder is refused until this move is finished.
	if _, err = Workspaces(context.Background(), WorkspacesOptions{Installer: app.in, Workspaces: filepath.Join(app.in.Paths.Home, "elsewhere")}); err == nil || !strings.Contains(err.Error(), "is unfinished") {
		t.Fatalf("started another move over an unfinished one: %v", err)
	}
	report, err := Workspaces(context.Background(), WorkspacesOptions{Installer: app.in, Workspaces: app.setting})
	if err != nil || !report.Resumed {
		t.Fatalf("second run: %+v %v", report, err)
	}
	verifyInstalled(t, app)
}

// unmoved fails the test unless a refused move changed nothing.
func unmoved(t *testing.T, app installedApp) {
	t.Helper()
	if _, err := os.Lstat(app.setting); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a refused move made %s: %v", app.setting, err)
	}
	if _, err := os.Lstat(filepath.Join(app.in.Paths.Support, WorkspacesJournal)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a refused move left its journal: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(app.in.Paths.ConfigDir, installation.StorageFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a refused move saved storage.json: %v", err)
	}
	if !runner.HoldsWorkspaces(app.old) {
		t.Fatal("the workspaces are no longer where they were")
	}
}

func TestWorkspacesMoveRefusesWhileTheInstalledAppRuns(t *testing.T) {
	t.Run("a session host", func(t *testing.T) {
		app := installed(t)
		child := exec.Command("sleep", "60")
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = child.Process.Kill(); _ = child.Wait() })
		identity, err := procid.Of(child.Process.Pid)
		if err != nil {
			t.Fatal(err)
		}
		writeJSON(t, filepath.Join(app.in.Paths.State, "hosts", "HOSTLIVE0001", "host.json"), sessionhost.Record{Protocol: 1, ID: "HOSTLIVE0001", PID: identity.PID, Started: identity.Start, Port: 1, Token: "t", Kind: "agent", Owner: "EXECUTION", Label: "claude · feature"})
		_, err = Workspaces(context.Background(), WorkspacesOptions{Installer: app.in, Workspaces: app.setting})
		var inUse *InUseError
		if !errors.As(err, &inUse) || len(inUse.Hosts) != 1 || !strings.Contains(err.Error(), "the installed Lazybox is in use") || !strings.Contains(err.Error(), "lazybox agent HOSTLIVE0001 (claude · feature") {
			t.Fatalf("moved under a live agent: %v", err)
		}
		unmoved(t, app)
		_ = child.Process.Kill()
		_ = child.Wait()
		if _, err = Workspaces(context.Background(), WorkspacesOptions{Installer: app.in, Workspaces: app.setting}); err != nil {
			t.Fatalf("after the agent ended: %v", err)
		}
		verifyInstalled(t, app)
	})
	t.Run("the Runner", func(t *testing.T) {
		app := installed(t)
		lock, err := os.OpenFile(filepath.Join(app.in.Paths.State, "runner.lock"), os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer lock.Close()
		if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			t.Fatal(err)
		}
		_, err = Workspaces(context.Background(), WorkspacesOptions{Installer: app.in, Workspaces: app.setting})
		var inUse *InUseError
		if !errors.As(err, &inUse) || !strings.Contains(err.Error(), "the installed Runner is running") {
			t.Fatalf("moved under a running Runner: %v", err)
		}
		unmoved(t, app)
	})
	t.Run("the launchd service", func(t *testing.T) {
		app := installed(t)
		// launchctl as it answers for a loaded, running job.
		in := app.in
		in.Manager = installation.Launchd{Domain: "gui/501", Run: func(_ context.Context, args ...string) ([]byte, error) {
			if args[0] == "print" {
				return []byte("gui/501/ai.lazybox.runner = {\n\tstate = running\n\tpid = 4242\n}\n"), nil
			}
			return nil, errors.New("not asked of a refused move: " + args[0])
		}}
		_, err := Workspaces(context.Background(), WorkspacesOptions{Installer: in, Workspaces: app.setting})
		var inUse *InUseError
		if !errors.As(err, &inUse) || !strings.Contains(err.Error(), "ai.lazybox.runner is running (pid 4242) in launchd") || !strings.Contains(err.Error(), "lazybox service stop") {
			t.Fatalf("moved under a running service: %v", err)
		}
		unmoved(t, app)
	})
}

func TestWorkspacesMoveRefusesUnsafeFolders(t *testing.T) {
	refused := func(t *testing.T, app installedApp, setting, want string) {
		t.Helper()
		if _, err := Workspaces(context.Background(), WorkspacesOptions{Installer: app.in, Workspaces: setting}); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("want a refusal with %q, got %v", want, err)
		}
		if !runner.HoldsWorkspaces(app.old) {
			t.Fatal("a refused move moved the workspaces")
		}
	}
	app := installed(t)
	refused(t, app, "relative", "must be an absolute path")
	// Inside the folder that moves.
	refused(t, app, app.old, "neither that folder nor inside it")
	// A folder whose lazybox is taken.
	taken := filepath.Join(app.in.Paths.Home, "taken")
	if err := os.MkdirAll(filepath.Join(taken, "lazybox", "something"), 0o700); err != nil {
		t.Fatal(err)
	}
	refused(t, app, taken, "exists and is not empty")
	// A symlink: the Runner refuses paths reached through one.
	link := filepath.Join(app.in.Paths.Home, "link")
	if err := os.Symlink(taken, link); err != nil {
		t.Fatal(err)
	}
	refused(t, app, link, "is a symlink")
	// A storage.json Lazybox cannot use is never overwritten, and stops the move first.
	if err := os.MkdirAll(app.in.Paths.ConfigDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app.in.Paths.ConfigDir, installation.StorageFile), []byte(`{"version": 2}`), 0o600); err != nil {
		t.Fatal(err)
	}
	refused(t, app, app.setting, "version must be 1")
	if _, err := os.Lstat(app.setting); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a refused move made the new folder")
	}
}

// "workspaces" also places Dev's and Working's worktrees in the root
// storage.json names: a move that would leave theirs behind is refused.
func TestWorkspacesMoveRefusesToStrandDevAndWorkingWorkspaces(t *testing.T) {
	app := installed(t)
	root := filepath.Join(app.in.Paths.Home, "environments")
	if err := os.MkdirAll(filepath.Join(root, "working", "state"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeJSON(t, filepath.Join(root, "working", "collections", ".lazybox-collections", "records", "W.json"), map[string]string{"id": "W"})
	writeJSON(t, filepath.Join(app.in.Paths.ConfigDir, installation.StorageFile), map[string]any{"version": 1, "environments": root})
	_, err := Workspaces(context.Background(), WorkspacesOptions{Installer: app.in, Workspaces: app.setting})
	if err == nil || !strings.Contains(err.Error(), "also says where working keeps its worktrees") || !strings.Contains(err.Error(), filepath.Join(root, "working", "collections")) {
		t.Fatalf("stranded Working's workspaces: %v", err)
	}
	if !runner.HoldsWorkspaces(app.old) {
		t.Fatal("a refused move moved the workspaces")
	}
}

// A release whose workspaces folder was never made has nothing to move; the
// setting and the records still follow, so the Runner starts there.
func TestWorkspacesMoveWithNoWorkspacesYet(t *testing.T) {
	in, _ := installedHome(t)
	setting := filepath.Join(in.Paths.Home, ".lazybox")
	report, err := Workspaces(context.Background(), WorkspacesOptions{Installer: in, Workspaces: setting})
	if err != nil || len(report.Done) == 0 {
		t.Fatalf("%+v %v", report, err)
	}
	if recorded, err := runner.WorktreeRootOf(in.Paths.State, ""); err != nil || recorded != filepath.Join(setting, "lazybox") {
		t.Fatalf("state/worktree-root.json names %s: %v", recorded, err)
	}
	var storage map[string]any
	readJSON(t, filepath.Join(in.Paths.ConfigDir, installation.StorageFile), &storage)
	if storage["workspaces"] != setting {
		t.Fatalf("storage.json: %v", storage)
	}
	for _, line := range report.Done {
		if strings.HasPrefix(line, "moved ") {
			data, _ := json.Marshal(report)
			t.Fatalf("reported a move of nothing: %s", data)
		}
	}
}
