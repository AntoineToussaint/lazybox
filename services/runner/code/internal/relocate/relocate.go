// Package relocate moves an environment root (the folder that holds Dev's and
// Working's Runner state and workspaces, ENVIRONMENTS.md) to another path on
// the same volume and makes every record that names the old path agree with
// the new one.
//
// The Runner records absolute paths and refuses a path reached through a
// symlink, by design: a root moved by hand with a symlink left behind does
// not start. This is the supported way to move one. Every store rewrites its
// own records, through its own types and its own save path (the Relocate
// function of each owning package); nothing here edits a record as text.
package relocate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/atomicfile"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/ownerlock"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/procid"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/codecheckpoints"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/repositories"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/sessionstore"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/sessionhost"
)

// JournalFile is the record of a relocation, in the root that was moved: where
// it came from, where it is, and how far the rewrite got.
const JournalFile = "relocation.json"

// The environments of a root (scripts/environments.mjs, environmentPaths).
var channels = []string{"dev", "working"}

// The session hosts of one Runner, by folder under its state, and what each
// folder's hosts run (runner.Config HostRoot, CommandHostRoot, TerminalHostRoot).
var hostRoots = []struct{ folder, kind string }{{"hosts", "agent"}, {"command-hosts", "command"}, {"terminal-hosts", "terminal"}}

// The launcher's locks at the root itself (scripts/environments.mjs stage and
// share-subscriptions, scripts/managed-build.mjs): a build or a selection in
// progress writes into the root.
var rootLocks = []string{"stage.lock", "managed-build.lock", "subscriptions.lock"}

// Untouched is what a relocation leaves as it was, and what that means. These
// stores record a path as history: the Runner shows it, and does not open it
// when it starts.
var Untouched = []string{
	"commands/ and command-output/ (command journals): history of what ran and where. A verification checkout a finished command recorded under the old path is not removed automatically.",
	"sessions/*.jsonl (conversation journals): history. A file attached to an earlier message is recorded under its old path, so its preview in that message is unavailable.",
	"sessions/*.attach.json and *.carried.json: what a stopped agent had queued. A queued message with an attached file names the file's old path.",
	"terminals/: records of shells that have ended; the next Runner forgets them.",
	"repository-discovery/, repository-catalog.json and disk-scan.json: results of scans; the next scan replaces them.",
	"work/ (missions and their evidence): history; an evidence file recorded under the old path is shown, not opened.",
	"start-from.json: the branch remembered for a repository that has no GitHub source and whose folder moved is forgotten.",
	"releases/ and build/: staged releases hold no absolute path; build caches are rebuilt as needed.",
}

// Options name one relocation.
type Options struct {
	// From is the environment root as it was; To is where it goes. Both are
	// absolute. To must not exist, or be an empty folder.
	From, To string
	// before runs ahead of each rewrite step, named "<channel>/<store>"; an
	// error stops the relocation there, as a failure of that step would.
	before func(step string) error
}

// Report is what a relocation did.
type Report struct {
	From, To string
	// Resumed: the root had already moved and this run finished the rewrite.
	// AlreadyDone: an earlier run finished it; nothing was changed.
	Resumed, AlreadyDone bool
	// Done says what was rewritten, one line per store.
	Done []string
	// Problems names what needs the person's attention although the
	// relocation finished.
	Problems []string
}

// LiveHost is a session host whose process runs: an agent, a managed command
// or a terminal that a relocation would leave pointing at folders that moved.
type LiveHost struct {
	Channel, Kind, ID, Owner, Label string
	PID                             int
}

// InUseError refuses a relocation while anything uses the root.
type InUseError struct {
	// Subject is what is in use: the environments, else the installed app.
	Subject string
	Reasons []string
	Hosts   []LiveHost
}

func (e *InUseError) Error() string {
	subject := e.Subject
	if subject == "" {
		subject = "the environments are in use"
	}
	lines := append([]string{subject + "; nothing was changed. Stop them first:"}, e.Reasons...)
	if len(e.Hosts) > 0 {
		lines = append(lines, "these are still running (a relocation never stops them; end them in the app, or stop the environment that runs them):")
		for _, h := range e.Hosts {
			label := h.Label
			if label == "" {
				label = h.Owner
			}
			lines = append(lines, fmt.Sprintf("  %s %s %s (%s, pid %d)", h.Channel, h.Kind, h.ID, label, h.PID))
		}
	}
	return strings.Join(lines, "\n")
}

type journal struct {
	Version int    `json:"version"`
	From    string `json:"from"`
	To      string `json:"to"`
	// State is "moving" (written in From just before the rename), "rewriting"
	// (the root is at To; Steps lists the rewrites that finished) or "done".
	State string   `json:"state"`
	Steps []string `json:"steps"`
	// Workspaces is the "workspaces" setting a move of the installed app's
	// worktrees saves (WorkspacesJournal); empty for an environment root.
	Workspaces string    `json:"workspaces,omitempty"`
	StartedAt  time.Time `json:"startedAt"`
	FinishedAt time.Time `json:"finishedAt,omitzero"`
}

func readJournal(root string) (journal, error) {
	return readJournalFile(filepath.Join(root, JournalFile))
}

func readJournalFile(path string) (journal, error) {
	var j journal
	data, err := os.ReadFile(path)
	if err != nil {
		return j, err
	}
	if err = json.Unmarshal(data, &j); err != nil || j.Version != 1 {
		return j, fmt.Errorf("unreadable relocation record %s; preserve it for inspection", path)
	}
	return j, nil
}

func (j journal) write(root string) error { return j.writeFile(filepath.Join(root, JournalFile)) }

func (j journal) writeFile(path string) error {
	data, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.WriteFile(path, data)
}

// canonical resolves the folder that holds path, so path is named as the
// Runner records it (it resolves its roots: /var is /private/var on macOS),
// and leaves path's own name alone: whether that is a symlink is the caller's
// question.
func canonical(path, name string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("%s must be an absolute path", name)
	}
	path = filepath.Clean(path)
	parent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return "", fmt.Errorf("%s: the folder that holds it is unavailable: %w", name, err)
	}
	return filepath.Join(parent, filepath.Base(path)), nil
}

func within(root, path string) bool {
	return path == root || strings.HasPrefix(path, root+string(filepath.Separator))
}

// Mover maps a path under from to the same path under to, and answers any
// other path unchanged. It is applied to a field that holds one path, never
// to text that mentions one.
func Mover(from, to string) func(string) string {
	return func(path string) string {
		if path == from {
			return to
		}
		if strings.HasPrefix(path, from+string(filepath.Separator)) {
			return to + path[len(from):]
		}
		return path
	}
}

// Run moves the root and rewrites its records. It refuses, changing nothing,
// while anything uses the root (InUseError), when To exists and is not an
// empty folder, when either path is a symlink or inside the other, and when
// they are on different volumes. After the rename, a failure leaves the root
// at To with its journal: the same call again finishes the rewrite.
func Run(ctx context.Context, opts Options) (Report, error) {
	from, err := canonical(opts.From, "FROM")
	if err != nil {
		return Report{}, err
	}
	to, err := canonical(opts.To, "TO")
	if err != nil {
		return Report{}, err
	}
	report := Report{From: from, To: to}
	if within(from, to) || within(to, from) {
		return report, errors.New("FROM and TO must be different folders, neither inside the other")
	}
	j := journal{Version: 1, From: from, To: to, State: "moving", Steps: []string{}, StartedAt: time.Now().UTC()}
	fromInfo, fromErr := os.Lstat(from)
	switch {
	case errors.Is(fromErr, os.ErrNotExist):
		// The root is not at FROM. An earlier run moved it if its journal at
		// TO says so; anything else is a mistake in the paths.
		earlier, err := readJournal(to)
		if errors.Is(err, os.ErrNotExist) || (err == nil && (earlier.From != from || earlier.To != to)) {
			return report, fmt.Errorf("FROM does not exist: %s", from)
		}
		if err != nil {
			return report, err
		}
		if info, err := os.Lstat(to); err != nil || !info.IsDir() {
			return report, fmt.Errorf("TO is not a folder: %s", to)
		}
		if earlier.State == "done" {
			report.AlreadyDone = true
			return report, nil
		}
		j, report.Resumed = earlier, true
		j.State = "rewriting"
	case fromErr != nil:
		return report, fromErr
	default:
		if err = checkMove(from, to, fromInfo); err != nil {
			return report, err
		}
	}
	// Held from here to the end, wherever the root is: no Runner starts on
	// this state and no launcher takes these environments meanwhile.
	root := from
	if report.Resumed {
		root = to
	}
	held, err := claim(root)
	if err != nil {
		return report, err
	}
	defer func() { held.release(root) }()
	if !report.Resumed {
		// The record of an earlier move to FROM, put back if this one does not happen.
		previous, previousErr := os.ReadFile(filepath.Join(from, JournalFile))
		if err = j.write(from); err != nil {
			return report, err
		}
		// rename(2) itself: it replaces an empty folder at TO atomically and
		// refuses one that is not empty, where os.Rename refuses any folder.
		if err = syscall.Rename(from, to); err != nil {
			if previousErr == nil {
				_ = atomicfile.WriteFile(filepath.Join(from, JournalFile), previous)
			} else {
				_ = os.Remove(filepath.Join(from, JournalFile))
			}
			if errors.Is(err, syscall.EXDEV) {
				return report, crossVolume(from, to)
			}
			return report, fmt.Errorf("the root was not moved and nothing was changed: rename %s to %s: %w", from, to, err)
		}
		root = to
		report.Done = append(report.Done, fmt.Sprintf("moved %s to %s", from, to))
		j.State = "rewriting"
		if err = j.write(to); err != nil {
			return report, err
		}
	}
	move := Mover(from, to)
	var all []step
	for _, channel := range channels {
		directory := filepath.Join(to, channel)
		if info, err := os.Lstat(directory); err != nil || !info.IsDir() {
			continue
		}
		for _, s := range steps(directory, filepath.Join(directory, "collections")) {
			all = append(all, step{channel + "/" + s.name, s.run})
		}
	}
	all = append(all, step{"subscription store", func(_ context.Context, move func(string) string) (string, []string, error) {
		return relocateSubscriptionStore(to, move)
	}})
	if err = runSteps(ctx, all, &j, &report, move, opts.before, func() error { return j.write(to) }, func(step string, err error) error {
		return incomplete(step, to, err)
	}); err != nil {
		return report, err
	}
	j.State, j.FinishedAt = "done", time.Now().UTC()
	return report, j.write(to)
}

func incomplete(step, to string, err error) error {
	return fmt.Errorf("%s: %w\nThe root is at %s and its records are partly rewritten. Do not start an environment there yet: fix the cause, then run the same relocation again; it continues from this step (%s)", step, err, to, filepath.Join(to, JournalFile))
}

func crossVolume(from, to string) error {
	return fmt.Errorf("FROM and TO are on different volumes (%s, %s): a relocation is one atomic rename, which only exists within a volume. Nothing was changed", from, filepath.Dir(to))
}

// checkMove is everything about the two paths that must hold before a move.
func checkMove(from, to string, fromInfo os.FileInfo) error {
	if fromInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("FROM is a symlink: %s. Name the folder it leads to; the Runner refuses paths reached through a symlink", from)
	}
	if !fromInfo.IsDir() {
		return fmt.Errorf("FROM is not a folder: %s", from)
	}
	environment := false
	for _, channel := range channels {
		if info, err := os.Lstat(filepath.Join(from, channel)); err == nil && info.IsDir() {
			environment = true
		}
	}
	if !environment {
		return fmt.Errorf("FROM holds no environment (neither %s): %s", strings.Join(channels, " nor "), from)
	}
	toInfo, err := os.Lstat(to)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return err
	case toInfo.Mode()&os.ModeSymlink != 0:
		return fmt.Errorf("TO is a symlink: %s. Name a real folder; the Runner refuses paths reached through a symlink", to)
	case !toInfo.IsDir():
		return fmt.Errorf("TO exists and is not a folder: %s", to)
	default:
		entries, err := os.ReadDir(to)
		if err != nil {
			return err
		}
		if len(entries) > 0 {
			return fmt.Errorf("TO exists and is not empty: %s. Choose a path that does not exist yet", to)
		}
	}
	var source, target syscall.Stat_t
	if err = syscall.Stat(from, &source); err != nil {
		return err
	}
	if err = syscall.Stat(filepath.Dir(to), &target); err != nil {
		return err
	}
	if source.Dev != target.Dev {
		return crossVolume(from, to)
	}
	return nil
}

type step struct {
	name string
	run  func(ctx context.Context, move func(string) string) (done string, problems []string, err error)
}

// steps are the stores of one environment that hold a path the Runner opens
// again, in the order they are rewritten. Each is the Relocate of the package
// that owns the store. directory holds the Runner's runner.config.json and
// state; worktrees is the folder its workspaces were in, before the move,
// when its state has no record of it (a Runner from before the record).
func steps(directory, worktrees string) []step {
	state := filepath.Join(directory, "state")
	count := func(n int, what string) string { return fmt.Sprintf("%d %s rewritten", n, what) }
	return []step{
		{"configuration", func(_ context.Context, move func(string) string) (string, []string, error) {
			changed, err := runner.RelocateConfig(filepath.Join(directory, "runner.config.json"), move)
			if changed {
				return "runner.config.json rewritten", nil, err
			}
			return "runner.config.json names no moved path", nil, err
		}},
		{"repositories", func(_ context.Context, move func(string) string) (string, []string, error) {
			n, err := repositories.Relocate(filepath.Join(state, "repositories"), move)
			return count(n, "source copy records"), nil, err
		}},
		{"workspaces", func(ctx context.Context, move func(string) string) (string, []string, error) {
			// Where the Runner keeps them: <directory>/collections, or the
			// folder storage.json chose. In an environment root's move, that
			// folder does not move but its records and worktrees name the
			// moved state; in a move of the workspaces, it is what moved.
			root, err := runner.WorktreeRootOf(state, worktrees)
			if err != nil {
				return "", nil, err
			}
			moved, err := collections.Relocate(ctx, move(root), move)
			done := fmt.Sprintf("%d workspace records and %d library entries rewritten; %d worktrees repaired and verified", moved.Records, moved.Repositories, moved.Repaired)
			problems := moved.Problems
			for _, skipped := range moved.Skipped {
				problems = append(problems, "not repaired: "+skipped)
			}
			return done, problems, err
		}},
		{"subscriptions", func(_ context.Context, move func(string) string) (string, []string, error) {
			n, err := accounts.Relocate(state, move)
			var problems []string
			if n > 0 {
				problems = append(problems, signInAgain)
			}
			return count(n, "saved subscriptions"), problems, err
		}},
		{"conversations", func(ctx context.Context, move func(string) string) (string, []string, error) {
			path := filepath.Join(state, "sessions.db")
			if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
				return count(0, "conversation records"), nil, nil
			}
			store, err := sessionstore.OpenSQLite(path)
			if err != nil {
				return "", nil, err
			}
			n, err := store.Relocate(ctx, move)
			return count(n, "conversation records"), nil, errors.Join(err, store.Close())
		}},
		{"checkpoints", func(_ context.Context, move func(string) string) (string, []string, error) {
			n, err := codecheckpoints.Relocate(filepath.Join(state, "code-checkpoints"), move)
			return count(n, "checkpoint records"), nil, err
		}},
		{"requests", func(_ context.Context, move func(string) string) (string, []string, error) {
			if _, err := os.Stat(state); errors.Is(err, os.ErrNotExist) {
				return "no requests", nil, nil
			}
			moved, err := runner.RelocateState(state, move)
			return fmt.Sprintf("%d repository requests and %d conversation requests rewritten", moved.RepositoryRequests, moved.ConversationStarts), nil, err
		}},
	}
}

// signInAgain is said whenever saved subscriptions moved.
const signInAgain = "the saved subscriptions' provider homes moved with the state; a provider that ties its sign-in to that path asks you to sign in again"

// relocateSubscriptionStore rewrites the launcher's selection of a shared
// subscription store (<root>/subscriptions.json, written by `make
// share-subscriptions`: {"version": 1, "state": <absolute state folder>}) when
// the selected store moved with the root, and the subscriptions saved there.
// A store outside the root is the usual case, and is left alone.
func relocateSubscriptionStore(root string, move func(string) string) (string, []string, error) {
	path := filepath.Join(root, "subscriptions.json")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "no shared subscription store is selected", nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	var selection struct {
		Version int    `json:"version"`
		State   string `json:"state"`
	}
	if err = json.Unmarshal(data, &selection); err != nil || selection.Version != 1 || !filepath.IsAbs(selection.State) {
		return "", nil, fmt.Errorf("invalid shared subscription store selection %s", path)
	}
	state := move(selection.State)
	if !within(root, state) {
		return "the shared subscription store is outside the root and did not move: " + selection.State, nil, nil
	}
	// The store may be an environment's own state, already rewritten above.
	n, err := accounts.Relocate(state, move)
	if err != nil {
		return "", nil, err
	}
	var problems []string
	if n > 0 {
		problems = append(problems, signInAgain)
	}
	if state != selection.State {
		selection.State = state
		if data, err = json.MarshalIndent(selection, "", "  "); err != nil {
			return "", nil, err
		}
		if err = atomicfile.WriteFile(path, data); err != nil {
			return "", nil, err
		}
	}
	return fmt.Sprintf("subscriptions.json selects %s; %d saved subscriptions rewritten", state, n), problems, nil
}

// holds is what a relocation keeps for itself while it runs.
type holds struct {
	// The Runner locks it holds; a flock stays with the file through the rename.
	runners []*ownerlock.Lock
	// The channels whose launcher lock it took.
	launchers []string
}

func (h *holds) release(root string) {
	for _, l := range h.runners {
		_ = l.Release()
	}
	for _, channel := range h.launchers {
		_ = os.RemoveAll(filepath.Join(root, channel, "launch.lock"))
	}
	h.runners, h.launchers = nil, nil
}

// lockOwner reads who holds one of the launcher's lock folders (acquireLock
// in scripts/environments.mjs: a folder with owner.json naming a pid). It
// answers 0 when the folder is absent or its owner no longer runs.
func lockOwner(path string) (int, error) {
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return 0, nil
	} else if err != nil {
		return 0, err
	}
	var owner struct {
		PID int `json:"pid"`
	}
	data, err := os.ReadFile(filepath.Join(path, "owner.json"))
	if err != nil || json.Unmarshal(data, &owner) != nil || owner.PID <= 0 {
		return 0, fmt.Errorf("lock %s has no readable owner; inspect it", path)
	}
	if state, _ := (procid.Identity{PID: owner.PID}).Check(); state == procid.Gone {
		return 0, nil
	}
	return owner.PID, nil
}

// claim checks that nothing uses the root and takes what keeps it so: each
// Runner's lock, then each environment's launcher lock. Everything is read
// before anything is taken, so a refusal changes nothing.
func claim(root string) (*holds, error) {
	held, refused := &holds{}, &InUseError{}
	fail := func(err error) (*holds, error) { held.release(root); return nil, err }
	var present []string
	for _, lock := range rootLocks {
		path := filepath.Join(root, lock)
		pid, err := lockOwner(path)
		if err != nil {
			return fail(err)
		}
		if pid != 0 {
			refused.Reasons = append(refused.Reasons, fmt.Sprintf("  a build or setup holds %s (pid %d)", path, pid))
		}
	}
	for _, channel := range channels {
		directory := filepath.Join(root, channel)
		if info, err := os.Lstat(directory); err != nil || !info.IsDir() {
			continue
		}
		present = append(present, channel)
		pid, err := lockOwner(filepath.Join(directory, "launch.lock"))
		if err != nil {
			return fail(err)
		}
		if pid != 0 {
			refused.Reasons = append(refused.Reasons, fmt.Sprintf("  the %s launcher is running or building (pid %d)", channel, pid))
		}
		state := filepath.Join(directory, "state")
		// The Runner's own lock (work.go). Absent: no Runner ever ran here.
		if lock, err := ownerlock.AcquireExisting(filepath.Join(state, "runner.lock")); err == nil {
			held.runners = append(held.runners, lock)
		} else if errors.Is(err, ownerlock.ErrHeld) {
			refused.Reasons = append(refused.Reasons, fmt.Sprintf("  the %s Runner is running (it holds %s)", channel, filepath.Join(state, "runner.lock")))
		} else if !errors.Is(err, os.ErrNotExist) {
			return fail(err)
		}
		// A Runner started with another state folder on these workspaces.
		worktrees, err := runner.WorktreeRootOf(state, filepath.Join(directory, "collections"))
		if err != nil {
			return fail(err)
		}
		workspaces := filepath.Join(worktrees, ".lazybox-collections", "lock")
		if lock, err := ownerlock.AcquireExisting(workspaces); err == nil {
			_ = lock.Release()
		} else if errors.Is(err, ownerlock.ErrHeld) {
			refused.Reasons = append(refused.Reasons, fmt.Sprintf("  a Runner owns the %s workspaces (it holds %s)", channel, workspaces))
		} else if !errors.Is(err, os.ErrNotExist) {
			return fail(err)
		}
		for _, hosts := range hostRoots {
			live, err := liveHosts(channel, filepath.Join(state, hosts.folder), hosts.kind)
			if err != nil {
				return fail(err)
			}
			refused.Hosts = append(refused.Hosts, live...)
		}
	}
	if len(refused.Reasons) > 0 || len(refused.Hosts) > 0 {
		return fail(refused)
	}
	if beforeLaunchers != nil {
		beforeLaunchers()
	}
	for _, channel := range present {
		lock := filepath.Join(root, channel, "launch.lock")
		if err := takeLauncherLock(lock); err != nil {
			return fail(fmt.Errorf("the %s launcher started meanwhile; nothing was changed: %w", channel, err))
		}
		held.launchers = append(held.launchers, channel)
		owner, _ := json.Marshal(map[string]int{"pid": os.Getpid()})
		if err := os.WriteFile(filepath.Join(lock, "owner.json"), owner, 0o600); err != nil {
			return fail(err)
		}
	}
	return held, nil
}

// beforeLaunchers runs, in tests, after everything was read and before the
// launcher locks are taken: where a launcher can start meanwhile.
var beforeLaunchers func()

// abandonedTakeover is how old an empty ".stale-" folder must be before it is
// taken to be left by a contender that died mid-takeover.
const abandonedTakeover = 30 * time.Second

// takeLauncherLock takes a launcher's lock folder, which nobody held when it
// was read. It never removes a lock it did not judge: "remove whatever is
// there, then mkdir" deleted the lock of a launcher that started in between
// and took its place, and the root was then moved under a running launcher.
//
// The steps are those of scripts/directory-lock.mjs, which the launchers
// follow; change both together. A missing lock is made (mkdir is atomic). A
// lock whose owner is gone is moved aside by the one contender that makes
// "<lock>.stale-<inode>", and only if it is still that folder and still
// ownerless-by-death; then the lock is made, which fails if a launcher made
// it first.
func takeLauncherLock(lock string) error {
	held := errors.New("its lock is held")
	for attempt := 0; attempt < 2; attempt++ {
		err := os.Mkdir(lock, 0o755)
		if err == nil {
			return nil
		}
		if !errors.Is(err, os.ErrExist) {
			return err
		}
		if attempt == 1 {
			break
		}
		seen, err := os.Lstat(lock)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if pid, err := lockOwner(lock); err != nil || pid != 0 {
			return held
		}
		aside := fmt.Sprintf("%s.stale-%d", lock, inode(seen))
		if !claimTakeover(aside) {
			return held
		}
		now, err := os.Lstat(lock)
		pid, ownerErr := 0, error(nil)
		if err == nil {
			pid, ownerErr = lockOwner(lock)
		}
		if err != nil || inode(now) != inode(seen) || ownerErr != nil || pid != 0 {
			_ = os.Remove(aside)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return held
		}
		if err := os.Rename(lock, filepath.Join(aside, "lock")); err != nil {
			_ = os.Remove(aside)
			return err
		}
		if err := os.Mkdir(lock, 0o755); err != nil {
			return held
		}
		_ = os.RemoveAll(aside)
		return nil
	}
	return held
}

// claimTakeover makes aside, the right to move one lock folder. An empty one
// left long ago is removed first; removing a fresh one only makes its maker
// fail, never two contenders succeed.
func claimTakeover(aside string) bool {
	for attempt := 0; attempt < 2; attempt++ {
		err := os.Mkdir(aside, 0o700)
		if err == nil {
			return true
		}
		if !errors.Is(err, os.ErrExist) {
			return false
		}
		info, err := os.Lstat(aside)
		if err != nil || time.Since(info.ModTime()) < abandonedTakeover || os.Remove(aside) != nil {
			return false
		}
	}
	return false
}

func inode(info os.FileInfo) uint64 {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Ino)
	}
	return 0
}

// liveHosts lists the session hosts under root whose process runs. A host
// record that cannot be read is refused too: nothing proves its agent ended.
func liveHosts(channel, root, kind string) ([]LiveHost, error) {
	ids, err := sessionhost.Hosts(root)
	if err != nil {
		return nil, err
	}
	sort.Strings(ids)
	var live []LiveHost
	for _, id := range ids {
		record, err := sessionhost.ReadRecord(filepath.Join(root, id))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("session host %s: %w. Start and stop this environment once (its Runner settles hosts that are gone), then relocate", filepath.Join(root, id), err)
		}
		// Only a process that is gone, or whose PID now belongs to another
		// program, is proof that the host ended.
		if state, _ := (procid.Identity{PID: record.PID, Start: record.Started}).Check(); state == procid.Gone || state == procid.Recycled {
			continue
		}
		runs := kind
		if record.Kind != "" {
			runs = record.Kind
		}
		live = append(live, LiveHost{Channel: channel, Kind: runs, ID: record.ID, Owner: record.Owner, Label: record.Label, PID: record.PID})
	}
	return live, nil
}
