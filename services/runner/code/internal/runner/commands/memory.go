package commands

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/processguard"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/sessionhost"
)

// MemoryProbe measures what admitting a managed command by memory needs
// (DECISIONS.md D17). The Runner gives the real one; tests give their own.
type MemoryProbe interface {
	// Critical reports that the machine itself is out of memory to give, as
	// its own kernel judges it.
	Critical() (bool, error)
	// Resident is the resident memory, in bytes, of the process tree under
	// each of pids. A pid with no process is left out.
	Resident(pids []int) (map[int]uint64, error)
}

// memoryRecheck is how often queued commands are considered again when
// nothing ended meanwhile (the machine's own pressure can ease on its own),
// and so the least time between two commands leaving the queue: the one that
// just started has by then begun to show what it uses.
var memoryRecheck = 5 * time.Second

// ErrNeverStarted is the outcome of a command that was still queued for
// memory when its Runner went away: its environment went with the Runner, so
// no later Runner can start it. Nothing of it ever ran.
var ErrNeverStarted = errors.New("not started: the Runner restarted while the command waited for memory")

// queued is a registered command that waits for memory, with what starting
// it needs: the environment is held here only, never in its journal.
type queued struct {
	command *Command
	spec    Spec
}

// LimitMemory makes the Manager start a managed command only while there is
// memory for it: not while the machine is critically short of memory, and not
// while the commands it runs hold budget bytes or more between them (zero: no
// budget, the machine's own state only). A command that cannot start waits,
// registered and listed with Status.Queued saying why, and starts in turn
// when there is room. Nothing that runs is ever stopped or slowed for it.
// Call it once, before the first Start.
func (m *Manager) LimitMemory(budget uint64, probe MemoryProbe) {
	if probe == nil {
		return
	}
	m.mu.Lock()
	m.memory, m.probe = budget, probe
	m.mu.Unlock()
	go m.admitQueued(memoryRecheck)
}

// CommandMemory is what one of the Manager's managed commands holds.
type CommandMemory struct {
	Status Status
	// Bytes is the resident memory of its process tree; 0 while it is queued
	// or when it could not be measured.
	Bytes uint64
}

// Memory lists the managed commands that have not finished with the memory
// each holds, the heaviest first: what a person reads to decide which to stop
// when others wait.
func (m *Manager) Memory() ([]CommandMemory, error) {
	m.mu.Lock()
	probe := m.probe
	var live []*Command
	for _, c := range m.items {
		live = append(live, c)
	}
	m.mu.Unlock()
	var out []CommandMemory
	var pids []int
	for _, c := range live {
		if state := c.Status(); state.Mode == "managed" && !state.Done {
			out = append(out, CommandMemory{Status: state})
			pids = append(pids, c.PID())
		}
	}
	var err error
	if probe != nil && len(pids) > 0 {
		var resident map[int]uint64
		resident, err = probe.Resident(pids)
		for i := range out {
			out[i].Bytes = resident[pids[i]]
		}
	}
	slices.SortStableFunc(out, func(a, b CommandMemory) int {
		return cmp.Or(cmp.Compare(b.Bytes, a.Bytes), cmp.Compare(a.Status.StartedAt, b.Status.StartedAt), cmp.Compare(a.Status.ID, b.Status.ID))
	})
	return out, err
}

// memoryWait says why a managed command cannot start now, "" when it can. A
// measurement that fails does not hold work back: the limit is a protection
// against a known shortage, not a gate that fails closed.
func (m *Manager) memoryWait() string {
	m.mu.Lock()
	probe, budget := m.probe, m.memory
	m.mu.Unlock()
	if probe == nil {
		return ""
	}
	if critical, err := probe.Critical(); err == nil && critical {
		return "waiting for memory: the machine is critically short of it"
	}
	if budget == 0 {
		return ""
	}
	held, err := m.Memory()
	if err != nil {
		return ""
	}
	var total uint64
	for _, c := range held {
		total += c.Bytes
	}
	if total >= budget {
		return fmt.Sprintf("waiting for memory: this Runner's commands hold %s of the %s they may; the heaviest is %q (%s)", bytesText(total), bytesText(budget), Label(held[0].Status.Spec), bytesText(held[0].Bytes))
	}
	return ""
}

func bytesText(n uint64) string {
	if n >= 1<<30 {
		return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
	}
	return fmt.Sprintf("%d MiB", n>>20)
}

// queueForMemory registers spec as a command that waits for memory, when one
// must: there is no room now, or others already wait (they start in the order
// they were asked). It returns nil when the command starts now.
func (m *Manager) queueForMemory(spec Spec) (*Command, error) {
	m.mu.Lock()
	limited, waiting := m.probe != nil, len(m.queue) > 0
	m.mu.Unlock()
	if !limited {
		return nil, nil
	}
	reason := m.memoryWait()
	if reason == "" && waiting {
		reason = "waiting for memory: commands asked earlier start first"
	}
	if reason == "" {
		return nil, nil
	}
	c, err := m.register(spec, nil, reason)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.queue = append(m.queue, queued{command: c, spec: spec})
	m.mu.Unlock()
	return c, nil
}

// wakeQueue has the queue considered again: a command ended.
func (m *Manager) wakeQueue() {
	select {
	case m.pump <- struct{}{}:
	default:
	}
}

// admitQueued starts queued commands as memory allows, one each time it
// looks: when a command ends, and every recheck.
func (m *Manager) admitQueued(recheck time.Duration) {
	tick := time.NewTicker(recheck)
	defer tick.Stop()
	for {
		select {
		case <-m.quit:
			return
		case <-m.pump:
		case <-tick.C:
		}
		m.admitNext()
	}
}

// admitNext starts the command at the head of the queue if there is room.
func (m *Manager) admitNext() {
	for {
		m.mu.Lock()
		if m.closed || len(m.queue) == 0 {
			m.mu.Unlock()
			return
		}
		head := m.queue[0]
		m.mu.Unlock()
		if !head.command.Status().Done {
			if m.memoryWait() != "" {
				return
			}
		}
		m.mu.Lock()
		if len(m.queue) == 0 || m.queue[0].command != head.command {
			m.mu.Unlock()
			continue
		}
		m.queue = m.queue[1:]
		// Counted before it stops being queued: shutdown either finds it
		// queued and ends it, or waits for this start (Manager.starting).
		claimed := !m.closed && head.command.claim()
		if claimed {
			m.starting.Add(1)
		}
		m.mu.Unlock()
		if !claimed {
			continue // Stopped while it waited.
		}
		m.startQueued(head.command, head.spec)
		m.starting.Done()
		return
	}
}

// claim takes a queued command to start it; false if it ended while queued.
func (c *Command) claim() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.status.Done || c.status.Queued == "" || c.withdrawn {
		return false
	}
	c.status.Queued = ""
	c.launching = true
	return true
}

// startQueued starts a command that waited. What it records first is that it
// stopped waiting, with its host if it has one: a Runner that dies from here
// on leaves a record its successor adopts, as for a command started at once.
func (m *Manager) startQueued(c *Command, spec Spec) {
	launched := func() {
		c.mu.Lock()
		c.launching = false
		c.mu.Unlock()
	}
	defer launched()
	if m.hostRoot == "" {
		c.mu.Lock()
		_, err := c.spool.Append(Output{Type: "status", Status: ptr(c.status)})
		c.mu.Unlock()
		if err != nil {
			c.finish(nil, "", fmt.Errorf("start failed: %w", err))
			return
		}
		m.run(c, spec)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	host, err := m.backend.Launch(ctx, m.hostRoot, sessionhost.Options{Kind: "command", Owner: spec.SessionID, Label: Label(spec)})
	if err != nil {
		if host != nil {
			_ = m.backend.Stop(ctx, m.hostRoot, host.ID())
		}
		c.finish(nil, "", fmt.Errorf("start failed: %w", err))
		return
	}
	c.mu.Lock()
	c.hostID = host.ID()
	_, err = c.spool.Append(Output{Type: "status", Status: ptr(c.status), Host: c.hostID})
	c.mu.Unlock()
	if err == nil {
		m.mu.Lock()
		if m.closed {
			err = errors.New("runner closed before command start")
		}
		m.mu.Unlock()
	}
	if err == nil {
		beforeSpawn()
		err = host.Spawn(ctx, sessionhost.Spec{Path: spec.Argv[0], Args: spec.Argv[1:], Env: spec.Env, Cwd: spec.Cwd, Stream: true, StopGraceMs: spec.StopGraceMs, MaxDurationMs: spec.MaxDurationMs})
	}
	if err != nil {
		cause := fmt.Errorf("start failed: %w", err)
		if stopErr := m.backend.Stop(ctx, m.hostRoot, host.ID()); stopErr != nil && !sessionhost.Gone(stopErr) {
			cause = processguard.ErrCleanupUnconfirmed
		}
		c.finish(nil, "", cause)
		return
	}
	c.follow(host)
}

// run starts a registered command as a process of this Runner.
func (m *Manager) run(c *Command, spec Spec) {
	cmd := exec.Command(spec.Argv[0], spec.Argv[1:]...)
	cmd.Dir = spec.Cwd
	cmd.Env = spec.Env
	cmd.Stdout = writer{c, "stdout"}
	cmd.Stderr = writer{c, "stderr"}
	// Bound inherited descriptors after the direct child exits. Cancellation
	// terminates the entire process group, including background grandchildren.
	cmd.WaitDelay = time.Second
	// Close must either observe an owned process or prevent this start.
	// Registration and process creation are separate fallible steps.
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		c.finish(nil, "", errors.New("runner closed before command start"))
		return
	}
	c.mu.Lock()
	guard, err := processguard.Start(cmd)
	if err == nil {
		c.process = guard
	}
	c.mu.Unlock()
	m.mu.Unlock()
	if err != nil {
		c.finish(nil, "", fmt.Errorf("start failed: %w", err))
		return
	}
	go func() {
		var timer *time.Timer
		if spec.MaxDurationMs > 0 {
			timer = time.AfterFunc(time.Duration(spec.MaxDurationMs)*time.Millisecond, func() { _ = guard.Stop() })
		}
		outcome, err := guard.Wait()
		if timer != nil {
			timer.Stop()
		}
		c.finish(exitCode(outcome), outcome.Signal, err)
	}()
}
