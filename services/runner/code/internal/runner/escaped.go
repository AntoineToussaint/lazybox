package runner

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/procid"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/proctable"
)

// escapedPrefix marks an escaped group in the inventory: "escaped:<pgid>".
const escapedPrefix = "escaped:"

// A process escaped when an agent or a command of this Runner started it and
// nothing Lazybox holds still contains it: it left its session host's tree
// (a detached or re-parented process: a background job its shell left, or a
// program that called setsid) and runs on with no owner, unseen, and never
// stopped. The shell-command launcher (internal/toolshell) stops what a
// command leaves in its group; what leaves the group anyway, or what an
// older Lazybox left, is found here, by a mark Lazybox gave it:
//   - its environment names this Runner's state: LAZYBOX_V2_ENDPOINT or
//     LAZYBOX_V2_OUTPUT_DIR under it (executionEnv), read where the system
//     lets a user read their own processes';
//   - or its command line runs a Claude Code shell snapshot under this
//     Runner's subscriptions, as every agent shell command does.
// Escaped processes are grouped by process group, which is how they were
// started together, and stopped together.

// psRow is one process of the table.
type psRow struct {
	pid, ppid, pgid, uid int
	cpu                  float64
	rss                  uint64
	cpuTime, uptime      time.Duration
	command              string
}

// readProcessTable is one ps sample of every process.
func readProcessTable(ctx context.Context) (map[int]psRow, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ps", "-A", "-o", "pid=,ppid=,pgid=,uid=,pcpu=,rss=,time=,etime=,command=").Output()
	if err != nil {
		return nil, err
	}
	rows := map[int]psRow{}
	scanner := bufio.NewScanner(bytes.NewReader(out))
	scanner.Buffer(make([]byte, 64<<10), 1<<20)
	for scanner.Scan() {
		line := scanner.Text()
		var fields []string
		for len(fields) < 8 {
			line = strings.TrimLeft(line, " \t")
			field, rest, _ := strings.Cut(line, " ")
			if field == "" {
				break
			}
			fields, line = append(fields, field), rest
		}
		if len(fields) < 8 {
			continue
		}
		var r psRow
		var errs [4]error
		r.pid, errs[0] = strconv.Atoi(fields[0])
		r.ppid, errs[1] = strconv.Atoi(fields[1])
		r.pgid, errs[2] = strconv.Atoi(fields[2])
		r.uid, errs[3] = strconv.Atoi(fields[3])
		if errors.Join(errs[:]...) != nil {
			continue
		}
		r.cpu, _ = strconv.ParseFloat(fields[4], 64)
		rss, _ := strconv.ParseUint(fields[5], 10, 64)
		r.rss = rss * 1024
		r.cpuTime, r.uptime = parseCPUTime(fields[6]), parseElapsed(fields[7])
		r.command = strings.TrimSpace(line)
		rows[r.pid] = r
	}
	return rows, scanner.Err()
}

// parseCPUTime reads ps's time: [[dd-]hh:]mm:ss[.cc].
func parseCPUTime(s string) time.Duration {
	whole, fraction, _ := strings.Cut(s, ".")
	d := parseElapsed(whole)
	if fraction != "" {
		if cs, err := strconv.Atoi((fraction + "00")[:2]); err == nil {
			d += time.Duration(cs) * 10 * time.Millisecond
		}
	}
	return d
}

// escapeMark is what a scan learned of a process: whether Lazybox marked it
// as this Runner's, and the execution its environment names.
type escapeMark struct {
	marked    bool
	execution string
	workspace string
}

// escapeMarks caches marks by process identity: a process's start-up
// environment does not change, and reading it is a system call per process.
type escapeMarks struct {
	mu    sync.Mutex
	marks map[procid.Identity]escapeMark
}

func (m *escapeMarks) of(id procid.Identity, read func() escapeMark) escapeMark {
	m.mu.Lock()
	defer m.mu.Unlock()
	if mark, ok := m.marks[id]; ok {
		return mark
	}
	if m.marks == nil {
		m.marks = map[procid.Identity]escapeMark{}
	}
	mark := read()
	m.marks[id] = mark
	return mark
}

// keep drops the marks of processes no longer seen.
func (m *escapeMarks) keep(seen map[procid.Identity]bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id := range m.marks {
		if !seen[id] {
			delete(m.marks, id)
		}
	}
}

// markOf reads whether pid carries this Runner's mark.
func (b *Bench) markOf(pid int, command string) escapeMark {
	var mark escapeMark
	if env, err := proctable.Environ(pid); err == nil {
		for _, entry := range env {
			name, value, _ := strings.Cut(entry, "=")
			switch name {
			case "LAZYBOX_V2_ENDPOINT", "LAZYBOX_V2_OUTPUT_DIR":
				if within(value, b.Config.State) || within(value, b.Config.OutputRoot) {
					mark.marked = true
				}
			case "LAZYBOX_V2_SESSION_ID":
				mark.execution = value
			case "LAZYBOX_V2_COLLECTION_ID":
				mark.workspace = value
			}
		}
	}
	if !mark.marked && b.Config.SubscriptionState != "" {
		snapshots := filepath.Join(b.Config.SubscriptionState, "accounts") + string(filepath.Separator)
		mark.marked = strings.Contains(command, snapshots) && strings.Contains(command, "/shell-snapshots/snapshot-")
	}
	return mark
}

func within(path, root string) bool {
	if root == "" || path == "" {
		return false
	}
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// escapedGroup is one process group of escaped processes.
type escapedGroup struct {
	pgid    int
	members []procid.Identity
	process HostedProcess
}

// escaped finds the escaped process groups in table. owned are the roots of
// every tree Lazybox holds (session hosts, background `lazybox run`); this
// Runner's own tree is owned too.
func (b *Bench) escaped(ctx context.Context, table map[int]psRow, owned []int) []escapedGroup {
	children := map[int][]int{}
	for pid, r := range table {
		children[r.ppid] = append(children[r.ppid], pid)
	}
	inside := map[int]bool{}
	for queue := append([]int{os.Getpid()}, owned...); len(queue) > 0; queue = queue[1:] {
		if pid := queue[0]; pid > 1 && !inside[pid] {
			inside[pid] = true
			queue = append(queue, children[pid]...)
		}
	}
	// This Runner's ancestors (its launcher, a terminal) are not its agents'.
	for pid := os.Getppid(); pid > 1 && !inside[pid]; pid = table[pid].ppid {
		inside[pid] = true
	}
	uid := os.Getuid()
	groups := map[int]*escapedGroup{}
	seen := map[procid.Identity]bool{}
	for pid, r := range table {
		if inside[pid] || r.uid != uid || pid <= 1 {
			continue
		}
		// Only what lost its parent: a process under a live parent of its
		// own is that parent's, wherever that parent came from.
		if parent, ok := table[r.ppid]; ok && r.ppid > 1 && parent.uid == uid && !strings.HasSuffix(strings.Fields(parent.command + " x")[0], "systemd") {
			continue
		}
		id, err := procid.Of(pid)
		if err != nil {
			continue
		}
		seen[id] = true
		mark := b.escapes.of(id, func() escapeMark { return b.markOf(pid, r.command) })
		if !mark.marked {
			continue
		}
		g := groups[r.pgid]
		if g == nil {
			g = &escapedGroup{pgid: r.pgid, process: HostedProcess{ID: escapedPrefix + strconv.Itoa(r.pgid), Kind: "escaped", State: "running", Usage: &ProcessUsage{}}}
			groups[r.pgid] = g
		}
		// The orphan and everything still under it.
		for queue := []int{pid}; len(queue) > 0; queue = queue[1:] {
			member, ok := table[queue[0]]
			if !ok || inside[member.pid] {
				continue
			}
			inside[member.pid] = true
			if mid, err := procid.Of(member.pid); err == nil {
				g.members = append(g.members, mid)
			}
			g.process.Usage.CPU += member.cpu
			g.process.Usage.Memory += member.rss
			g.process.Usage.Processes++
			g.process.CPUTime += member.cpuTime
			if member.uptime > g.process.Uptime || g.process.Label == "" {
				g.process.Uptime, g.process.Label, g.process.ProgramPID = member.uptime, label(member.command), member.pid
			}
			queue = append(queue, children[member.pid]...)
		}
		if g.process.ExecutionID == "" && mark.execution != "" {
			g.process.ExecutionID, g.process.WorkspaceID = mark.execution, mark.workspace
		}
	}
	b.escapes.keep(seen)
	out := make([]escapedGroup, 0, len(groups))
	for _, g := range groups {
		p := &g.process
		if p.ExecutionID != "" {
			p.ConversationTitle = b.conversationTitle(ctx, p.ExecutionID)
		}
		if p.WorkspaceID != "" && b.Collections != nil {
			if w, err := b.Collections.Get(p.WorkspaceID); err == nil {
				p.WorkspaceName = w.Name
			}
		}
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].process.Usage.CPU > out[j].process.Usage.CPU })
	return out
}

// label is a command line, short enough to read.
func label(command string) string {
	command = strings.Join(strings.Fields(command), " ")
	if len(command) > 160 {
		command = command[:159] + "…"
	}
	return command
}

// ownedRoots are the roots of every tree Lazybox holds now.
func (b *Bench) ownedRoots(ctx context.Context) []int {
	inventory, _ := b.Processes(ctx)
	var roots []int
	for _, p := range inventory.Processes {
		if p.Kind != "escaped" && p.HostPID > 0 {
			roots = append(roots, p.HostPID)
		}
	}
	return roots
}

// stopEscaped stops the escaped group pgid: what is still in it now, each
// checked to be the process the scan saw, asked to end, then killed.
func (b *Bench) stopEscaped(ctx context.Context, pgid int) error {
	table, err := readProcessTable(ctx)
	if err != nil {
		return err
	}
	var members []procid.Identity
	for _, g := range b.escaped(ctx, table, b.ownedRoots(ctx)) {
		if g.pgid == pgid {
			members = g.members
		}
	}
	if len(members) == 0 {
		return ErrProcessNotFound
	}
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL} {
		left := members[:0]
		for _, id := range members {
			if err := id.Signal(sig, false); err == nil {
				left = append(left, id)
			}
		}
		members = left
		deadline := time.Now().Add(time.Second)
		for len(members) > 0 && time.Now().Before(deadline) {
			alive := members[:0]
			for _, id := range members {
				if state, _ := id.Check(); state == procid.Alive {
					alive = append(alive, id)
				}
			}
			if members = alive; len(members) > 0 {
				time.Sleep(20 * time.Millisecond)
			}
		}
		if len(members) == 0 {
			return nil
		}
	}
	return errors.New("some escaped processes did not stop")
}
