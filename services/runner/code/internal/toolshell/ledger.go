package toolshell

import (
	"errors"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/procid"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/proctable"
)

// Ledger keeps the process groups an agent's commands run in, for agents with
// no shell prefix to contain them (Codex: its app-server runs each command
// as the leader of a process group or session of its own, with no setting to
// wrap its shell). The session host observes the agent's process tree while
// it runs: a group whose leader (the command's shell) has ended keeps only
// what the command left running, re-parented to init, which is stopped, as
// the launcher does for Claude Code. When the agent ends, every group it
// started is stopped. A command that is still running (its shell alive) is
// never touched, nor is a Lazybox helper (a `lazybox run` follower, a session
// host): their arguments name a --lazybox- mode, and they own their own end.
type Ledger struct {
	root int
	// skip are the groups the host stops itself: the host's and the agent's.
	skip   map[int]bool
	groups map[int]procid.Identity
	// table is the process table's reader; proctable.All on a real host.
	table func() ([]proctable.Process, error)
}

// NewLedger keeps the groups started under process root, never skip's.
func NewLedger(root int, skip ...int) *Ledger {
	l := &Ledger{root: root, skip: map[int]bool{}, groups: map[int]procid.Identity{}, table: proctable.All}
	for _, group := range skip {
		l.skip[group] = true
	}
	return l
}

// Observe reads the process table once: it records the group of every
// process descending from the root, and stops what each recorded group whose
// leader has ended left running. It reports how many processes it stopped.
func (l *Ledger) Observe() (int, error) {
	procs, err := l.table()
	if err != nil {
		return 0, err
	}
	parent := make(map[int]int, len(procs))
	members := map[int][]int{}
	for _, p := range procs {
		parent[p.PID] = p.PPID
		members[p.PGID] = append(members[p.PGID], p.PID)
	}
	under := map[int]bool{l.root: true}
	var descends func(pid, depth int) bool
	descends = func(pid, depth int) bool {
		if known, ok := under[pid]; ok {
			return known
		}
		next, ok := parent[pid]
		result := ok && pid > 1 && depth < 512 && descends(next, depth+1)
		under[pid] = result
		return result
	}
	for _, p := range procs {
		if p.PID == l.root || l.skip[p.PGID] || !descends(p.PID, 0) {
			continue
		}
		if _, known := l.groups[p.PGID]; known {
			continue
		}
		// The group's leader, as it is now: a group is told apart from a
		// later one that reuses its ID by its leader's start time.
		if leader, err := procid.Of(p.PGID); err == nil {
			l.groups[p.PGID] = leader
		}
	}
	stopped := 0
	for group, leader := range l.groups {
		now, err := procid.Of(group)
		switch {
		case err == nil && now == leader:
			continue // The command still runs.
		case err == nil:
			delete(l.groups, group) // Another process leads a new group with this ID.
			continue
		case !errors.Is(err, procid.ErrGone):
			continue // Unreadable now: asked again next time.
		}
		delete(l.groups, group)
		stopped += stopLeftovers(group, members[group])
	}
	return stopped, nil
}

// Close stops every group the agent started that still has members: the
// agent has ended, and nothing owns what it left. It reports how many
// processes it stopped.
func (l *Ledger) Close() int {
	procs, _ := l.table()
	members := map[int][]int{}
	for _, p := range procs {
		members[p.PGID] = append(members[p.PGID], p.PID)
	}
	stopped := 0
	for group, leader := range l.groups {
		if now, err := procid.Of(group); err == nil && now != leader {
			continue // Another process leads a new group with this ID.
		}
		stopped += stopLeftovers(group, members[group])
	}
	l.groups = map[int]procid.Identity{}
	return stopped
}

// stopLeftovers stops a group's members, but never one that is a Lazybox
// helper: a group holding one is left whole.
func stopLeftovers(group int, members []int) int {
	if len(members) == 0 {
		return 0
	}
	for _, pid := range members {
		if lazyboxHelper(pid) {
			return 0
		}
	}
	return stopGroup(group, map[int]bool{})
}

// lazyboxHelper reports a process running one of Lazybox's own modes.
func lazyboxHelper(pid int) bool {
	args, err := proctable.Args(pid)
	if err != nil {
		return false
	}
	for _, arg := range args {
		if strings.HasPrefix(arg, "--lazybox-") {
			return true
		}
	}
	return false
}
