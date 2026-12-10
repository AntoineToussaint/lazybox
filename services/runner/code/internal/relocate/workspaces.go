package relocate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/installation"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/ownerlock"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner"
)

// WorkspacesJournal is the record of a move of the installed app's
// workspaces, in its data folder (which does not move): where they came
// from, where they are, and how far the rewrite got.
const WorkspacesJournal = "workspaces-relocation.json"

// WorkspacesOptions name a move of the installed app's worktree folder
// (ENVIRONMENTS.md, "Move the installed app's workspaces").
type WorkspacesOptions struct {
	// Installer is the installed release: its paths as storage.json resolves
	// them now, the service manager that runs its Runner, and its runtime,
	// which writes the service definition again.
	Installer installation.Installer
	// Workspaces is the new "workspaces" setting of storage.json, absolute:
	// the worktrees go to <Workspaces>/lazybox.
	Workspaces string
	// before runs ahead of each step, as in Options.
	before func(step string) error
}

// Workspaces moves the installed app's worktrees, with their workspace
// records and repository library (.lazybox-collections), to <Workspaces>/lazybox,
// rewrites every record of the installed Runner that names them through the
// package that owns it (as Run does for an environment root), repairs Git's
// links on both sides of each worktree, records the new folder in the
// Runner's state, saves "workspaces" in storage.json and writes the service
// definition again so the service starts the Runner there.
//
// It refuses, changing nothing, while the installed Runner, its service or
// any of its session hosts runs (InUseError), on unsafe paths, across
// volumes, and when the setting would also move Dev's or Working's
// workspaces. After the rename, a failure leaves the journal in the data
// folder: the same call again finishes the move; once finished, it changes
// nothing.
func Workspaces(ctx context.Context, opts WorkspacesOptions) (Report, error) {
	in := opts.Installer
	p := in.Paths
	setting, err := canonical(opts.Workspaces, "the workspaces folder")
	if err != nil {
		return Report{}, err
	}
	to := filepath.Join(setting, p.RunnerName())
	record := filepath.Join(p.Support, WorkspacesJournal)
	// Read before anything moves: a storage.json this cannot save into stops
	// the move here, not after it.
	storage, err := installation.ReadStorage(p.ConfigDir)
	if err != nil {
		return Report{}, err
	}
	earlier, err := readJournalFile(record)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Report{}, err
	}
	found := err == nil
	var j journal
	report := Report{To: to}
	if found && earlier.State != "done" {
		if earlier.To != to {
			return Report{From: earlier.From, To: earlier.To}, fmt.Errorf("an earlier move of the workspaces from %s to %s is unfinished (%s). Finish it first: run it again with --workspaces %s", earlier.From, earlier.To, record, earlier.Workspaces)
		}
		j, report.Resumed = earlier, true
		report.From = j.From
	} else {
		from, err := runner.WorktreeRootOf(p.State, installedDefault(p))
		if err != nil {
			return report, err
		}
		report.From = from
		if from == to && found && earlier.To == to {
			report.AlreadyDone = true
			return report, nil
		}
		j = journal{Version: 1, From: from, To: to, Workspaces: setting, State: "moving", Steps: []string{}, StartedAt: time.Now().UTC()}
		if err = checkWorkspacesMove(from, to, setting); err != nil {
			return report, err
		}
		if err = checkEnvironmentsKeepTheirs(storage, setting); err != nil {
			return report, err
		}
	}
	from := j.From
	// Where the workspaces are now, for the in-use check.
	at := from
	if _, err := os.Lstat(from); errors.Is(err, os.ErrNotExist) {
		at = to
	}
	held, err := claimInstalled(ctx, in, at)
	if err != nil {
		return report, err
	}
	defer held.release("")
	if j.State == "moving" {
		moved, err := moveWorkspaces(j, record, earlier, found)
		if err != nil {
			return report, err
		}
		if moved {
			report.Done = append(report.Done, fmt.Sprintf("moved %s to %s", from, to))
		}
		j.State = "rewriting"
		if err = j.writeFile(record); err != nil {
			return report, err
		}
	}
	move := Mover(from, to)
	name := p.RunnerName()
	all := []step{}
	for _, s := range steps(p.Support, from) {
		all = append(all, step{name + "/" + s.name, s.run})
	}
	all = append(all,
		step{name + "/worktree record", func(context.Context, func(string) string) (string, []string, error) {
			return "state/worktree-root.json names " + to, nil, runner.RecordWorktreeRoot(p.State, to)
		}},
		step{"storage.json", func(context.Context, func(string) string) (string, []string, error) {
			err := installation.SaveWorkspaces(p.ConfigDir, setting)
			return fmt.Sprintf("%s: \"workspaces\" is %s", filepath.Join(p.ConfigDir, installation.StorageFile), setting), nil, err
		}},
		step{"service definition", func(ctx context.Context, _ func(string) string) (string, []string, error) {
			return rewriteDefinition(ctx, in, to)
		}},
	)
	if err = runSteps(ctx, all, &j, &report, move, opts.before, func() error { return j.writeFile(record) }, func(step string, err error) error {
		return fmt.Errorf("%s: %w\nThe workspaces are in %s and their records are partly rewritten. Do not start Lazybox yet: fix the cause, then run `lazybox relocate --workspaces %s` again; it continues from this step (%s)", step, err, to, setting, record)
	}); err != nil {
		return report, err
	}
	j.State, j.FinishedAt = "done", time.Now().UTC()
	return report, j.writeFile(record)
}

// installedDefault is the folder the installed Runner's workspaces are in
// when its state has no record of it (a Runner from before the record): the
// default <data>/workspaces when that holds workspaces, as the Runner's own
// check reads it (checkWorktreeRoot), else the folder storage.json resolves.
func installedDefault(p installation.Paths) string {
	if folder := filepath.Join(p.Support, "workspaces"); runner.HoldsWorkspaces(folder) {
		return folder
	}
	return p.Worktrees
}

// runSteps runs the steps the journal does not list as finished, saving it
// after each one.
func runSteps(ctx context.Context, all []step, j *journal, report *Report, move func(string) string, before func(string) error, save func() error, incomplete func(string, error) error) error {
	finished := map[string]bool{}
	for _, s := range j.Steps {
		finished[s] = true
	}
	for _, s := range all {
		if finished[s.name] {
			report.Done = append(report.Done, s.name+": finished by the earlier run")
			continue
		}
		if before != nil {
			if err := before(s.name); err != nil {
				return incomplete(s.name, err)
			}
		}
		done, problems, err := s.run(ctx, move)
		if err != nil {
			return incomplete(s.name, err)
		}
		report.Done = append(report.Done, s.name+": "+done)
		for _, problem := range problems {
			report.Problems = append(report.Problems, s.name+": "+problem)
		}
		j.Steps = append(j.Steps, s.name)
		if err = save(); err != nil {
			return incomplete(s.name, err)
		}
	}
	return nil
}

// moveWorkspaces renames the worktree folder, the journal saying so first.
// It reports whether it renamed anything: a folder that was never made has
// nothing to move, and one a run interrupted after its rename is already there.
func moveWorkspaces(j journal, record string, earlier journal, found bool) (bool, error) {
	_, fromErr := os.Lstat(j.From)
	if errors.Is(fromErr, os.ErrNotExist) || j.From == j.To {
		return false, nil
	}
	if fromErr != nil {
		return false, fromErr
	}
	if err := j.writeFile(record); err != nil {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(j.To), 0o700); err != nil {
		return false, err
	}
	// rename(2) itself, as Run: it replaces an empty folder atomically.
	if err := syscall.Rename(j.From, j.To); err != nil {
		// Put back the record of an earlier, finished move, if any.
		if found {
			_ = earlier.writeFile(record)
		} else {
			_ = os.Remove(record)
		}
		if errors.Is(err, syscall.EXDEV) {
			return false, crossVolumeWorkspaces(j.From, j.To)
		}
		return false, fmt.Errorf("the workspaces were not moved and nothing was changed: rename %s to %s: %w", j.From, j.To, err)
	}
	return true, nil
}

func crossVolumeWorkspaces(from, to string) error {
	return fmt.Errorf("the workspaces (%s) and %s are on different volumes: a move is one atomic rename, which only exists within a volume. Nothing was changed", from, to)
}

// checkWorkspacesMove is everything about the paths that must hold before
// the worktree folder moves from from to to, inside the setting folder.
func checkWorkspacesMove(from, to, setting string) error {
	if from == to {
		return nil
	}
	if within(from, to) || within(to, from) {
		return fmt.Errorf("the workspaces are in %s: the new folder %s must be neither that folder nor inside it, nor hold it", from, to)
	}
	fromInfo, err := os.Lstat(from)
	switch {
	case errors.Is(err, os.ErrNotExist):
		// No workspace was ever made: nothing to move, the records still follow.
	case err != nil:
		return err
	case fromInfo.Mode()&os.ModeSymlink != 0:
		return fmt.Errorf("the workspaces folder %s is a symlink; the Runner refuses paths reached through one", from)
	case !fromInfo.IsDir():
		return fmt.Errorf("the workspaces folder %s is not a folder", from)
	}
	for _, path := range []string{setting, to} {
		info, err := os.Lstat(path)
		switch {
		case errors.Is(err, os.ErrNotExist):
			continue
		case err != nil:
			return err
		case info.Mode()&os.ModeSymlink != 0:
			return fmt.Errorf("%s is a symlink. Name a real folder; the Runner refuses paths reached through a symlink", path)
		case !info.IsDir():
			return fmt.Errorf("%s exists and is not a folder", path)
		}
		if path == to {
			entries, err := os.ReadDir(to)
			if err != nil {
				return err
			}
			if len(entries) > 0 {
				return fmt.Errorf("%s exists and is not empty. Choose a folder whose %q does not exist yet", to, filepath.Base(to))
			}
		}
	}
	if fromInfo == nil {
		return nil
	}
	// The volume the new folder will be on: that of the nearest folder that exists.
	target := filepath.Dir(to)
	for {
		if _, err := os.Lstat(target); err == nil || filepath.Dir(target) == target {
			break
		}
		target = filepath.Dir(target)
	}
	var a, b syscall.Stat_t
	if err = syscall.Stat(from, &a); err != nil {
		return err
	}
	if err = syscall.Stat(target, &b); err != nil {
		return err
	}
	if a.Dev != b.Dev {
		return crossVolumeWorkspaces(from, to)
	}
	return nil
}

// checkEnvironmentsKeepTheirs refuses a setting that would also move Dev's
// or Working's worktrees away from workspaces they hold: "workspaces" applies
// to them in the root storage.json names (ENVIRONMENTS.md, "Where Lazybox
// keeps its data"), and this moves only the installed app's.
func checkEnvironmentsKeepTheirs(storage installation.Storage, setting string) error {
	if storage.Environments == "" {
		return nil
	}
	for _, channel := range channels {
		directory := filepath.Join(storage.Environments, channel)
		if info, err := os.Lstat(directory); err != nil || !info.IsDir() {
			continue
		}
		fallback := filepath.Join(directory, "collections")
		if storage.Workspaces != "" {
			fallback = filepath.Join(storage.Workspaces, channel)
		}
		current, err := runner.WorktreeRootOf(filepath.Join(directory, "state"), fallback)
		if err != nil {
			return err
		}
		next := filepath.Join(setting, channel)
		if current == next || !runner.HoldsWorkspaces(current) {
			continue
		}
		return fmt.Errorf("storage.json names the environments root %s, so \"workspaces\" also says where %s keeps its worktrees: they would move from %s, which holds workspaces, to %s. "+
			"This command moves only the installed app's workspaces, and %s would refuse to start without them. Nothing was changed", storage.Environments, channel, current, next, channel)
	}
	return nil
}

// claimInstalled checks that nothing of the installed app uses its state or
// its workspaces at worktrees, and holds its Runner's lock so no Runner
// starts there meanwhile. Everything is read before anything is held, so a
// refusal changes nothing.
func claimInstalled(ctx context.Context, in installation.Installer, worktrees string) (*holds, error) {
	p := in.Paths
	held, refused := &holds{}, &InUseError{Subject: "the installed Lazybox is in use"}
	fail := func(err error) (*holds, error) { held.release(""); return nil, err }
	job, err := in.Manager.Status(ctx, p)
	if err != nil {
		return fail(fmt.Errorf("could not ask %s whether the Runner service runs, so nothing was changed: %w", in.Manager.Kind(), err))
	}
	if job.Loaded || job.Running {
		what := "loaded"
		if job.PID > 0 {
			what = fmt.Sprintf("running (pid %d)", job.PID)
		}
		refused.Reasons = append(refused.Reasons, fmt.Sprintf("  the Lazybox Runner service %s is %s in %s: quit Lazybox, then run `lazybox service stop`", p.Label, what, in.Manager.Kind()))
	}
	lockPath := filepath.Join(p.State, "runner.lock")
	if lock, err := ownerlock.AcquireExisting(lockPath); err == nil {
		held.runners = append(held.runners, lock)
	} else if errors.Is(err, ownerlock.ErrHeld) {
		refused.Reasons = append(refused.Reasons, fmt.Sprintf("  the installed Runner is running (it holds %s)", lockPath))
	} else if !errors.Is(err, os.ErrNotExist) {
		return fail(err)
	}
	workspaces := filepath.Join(worktrees, ".lazybox-collections", "lock")
	if lock, err := ownerlock.AcquireExisting(workspaces); err == nil {
		_ = lock.Release()
	} else if errors.Is(err, ownerlock.ErrHeld) {
		refused.Reasons = append(refused.Reasons, fmt.Sprintf("  a Runner owns the workspaces (it holds %s)", workspaces))
	} else if !errors.Is(err, os.ErrNotExist) {
		return fail(err)
	}
	for _, hosts := range hostRoots {
		live, err := liveHosts(p.RunnerName(), filepath.Join(p.State, hosts.folder), hosts.kind)
		if err != nil {
			return fail(err)
		}
		refused.Hosts = append(refused.Hosts, live...)
	}
	if len(refused.Reasons) > 0 || len(refused.Hosts) > 0 {
		return fail(refused)
	}
	return held, nil
}

// rewriteDefinition writes the service definition again, from this release,
// with the worktree folder the workspaces are now in: the service otherwise
// starts the Runner with the old folder, which it refuses.
func rewriteDefinition(ctx context.Context, in installation.Installer, to string) (string, []string, error) {
	definition := in.Definition()
	if _, err := os.Stat(definition); errors.Is(err, os.ErrNotExist) {
		return "no Runner service is installed; the next `lazybox service install` uses the new folder", nil, nil
	} else if err != nil {
		return "", nil, err
	}
	job, err := in.Manager.Status(ctx, in.Paths)
	if err != nil {
		return "", nil, err
	}
	if job.Loaded || job.Running {
		return "", nil, fmt.Errorf("the Runner service %s was started meanwhile: quit Lazybox and run `lazybox service stop`", in.Paths.Label)
	}
	in.Paths.Worktrees, in.Paths.WorktreesFrom = to, installation.FromStorage
	result, err := in.Install(ctx, false)
	if err != nil {
		return "", nil, err
	}
	var problems []string
	if result.Shell.Problem != "" {
		problems = append(problems, result.Shell.Problem+"; agents get a standard PATH (see `lazybox doctor`)")
	}
	return fmt.Sprintf("%s starts the Runner (%s) with --worktrees %s", definition, result.Service.Version, to), problems, nil
}
