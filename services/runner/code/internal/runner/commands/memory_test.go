package commands

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeMemory is a memory probe a test sets: no process is measured and
// nothing is allocated.
type fakeMemory struct {
	mu       sync.Mutex
	critical bool
	each     uint64 // what every live command's process tree holds
	failing  error
}

func (f *fakeMemory) set(change func(*fakeMemory)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f)
}

func (f *fakeMemory) Critical() (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.critical, f.failing
}

func (f *fakeMemory) Resident(pids []int) (map[int]uint64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[int]uint64{}
	for _, pid := range pids {
		if pid > 0 {
			out[pid] = f.each
		}
	}
	return out, f.failing
}

// recheckEvery sets how often the queue is looked at again for the Managers a
// test opens after it.
func recheckEvery(t *testing.T, d time.Duration) {
	t.Helper()
	previous := memoryRecheck
	memoryRecheck = d
	t.Cleanup(func() { memoryRecheck = previous })
}

func gated(gate string) []string {
	return []string{"/bin/sh", "-c", `printf running; while [ ! -e "` + gate + `" ]; do sleep 0.02; done; printf done`}
}

// A second heavy command waits, listed as queued with the reason and the
// command that holds the memory, while the first holds the budget. It starts
// when the first ends: no command that runs is stopped to make room.
func TestACommandWaitsForMemoryAndStartsWhenTheHeavyOneEnds(t *testing.T) {
	recheckEvery(t, time.Hour) // Only a command ending wakes the queue here.
	m := manager(t, 1<<20)
	probe := &fakeMemory{each: 3 << 30}
	m.LimitMemory(2<<30, probe)
	gate := filepath.Join(t.TempDir(), "gate")
	heavy, err := m.Start(Spec{SessionID: "s", Title: "the stack", Cwd: t.TempDir(), Argv: gated(gate), Env: os.Environ()})
	if err != nil {
		t.Fatal(err)
	}
	if state := heavy.Status(); state.Queued != "" || heavy.PID() == 0 {
		t.Fatalf("the first command did not start with nothing running: %+v", state)
	}
	second, err := m.Start(Spec{SessionID: "s", Title: "tests", Cwd: t.TempDir(), Argv: []string{"/bin/sh", "-c", "printf second"}, Env: os.Environ()})
	if err != nil {
		t.Fatal(err)
	}
	third, err := m.Start(Spec{SessionID: "s", Title: "lint", Cwd: t.TempDir(), Argv: []string{"/bin/sh", "-c", "printf third"}, Env: os.Environ()})
	if err != nil {
		t.Fatal(err)
	}
	state := second.Status()
	if state.Done || second.PID() != 0 || !strings.Contains(state.Queued, "3.0 GiB of the 2.0 GiB") || !strings.Contains(state.Queued, `"the stack" (3.0 GiB)`) {
		t.Fatalf("the second command is not queued naming what holds the memory: %+v", state)
	}
	if third.Status().Queued == "" {
		t.Fatal("the third command started past the one waiting before it")
	}
	if got := m.ActivityBySession()["s"]; got.Running != 1 || got.Queued != 2 {
		t.Fatal(got)
	}
	listed := 0
	for _, s := range m.List("s") {
		if s.Queued != "" {
			listed++
		}
	}
	if listed != 2 {
		t.Fatalf("%d queued commands listed, want 2", listed)
	}
	held, err := m.Memory()
	if err != nil || len(held) != 3 || held[0].Status.ID != heavy.Status().ID || held[0].Bytes != 3<<30 || held[1].Bytes != 0 {
		t.Fatalf("the heaviest command is not the first listed: %+v %v", held, err)
	}
	// Stopping one that waits ends it there: it never runs.
	if err = third.Cancel(); err != nil {
		t.Fatal(err)
	}
	if state = finished(t, third); !strings.Contains(state.Error, "stopped before it started") || state.Queued != "" || state.Offset != 0 {
		t.Fatalf("a command stopped while queued: %+v", state)
	}
	if heavy.Status().Done || second.Status().Queued == "" {
		t.Fatal("the queue moved while the heavy command still held the budget")
	}

	if err = os.WriteFile(gate, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if state = finished(t, heavy); state.ExitCode == nil || *state.ExitCode != 0 {
		t.Fatalf("the heavy command did not end on its own: %+v", state)
	}
	if state = finished(t, second); state.ExitCode == nil || *state.ExitCode != 0 || state.Queued != "" || output(t, second) != "second" {
		t.Fatalf("the queued command did not run once there was room: %+v", state)
	}
	if output(t, third) != "" {
		t.Fatal("a command stopped while queued ran")
	}
}

// While the machine itself is critically short of memory nothing new starts,
// whatever this Runner's commands hold; it starts when that eases.
func TestNothingStartsWhileTheMachineIsCriticallyShortOfMemory(t *testing.T) {
	recheckEvery(t, 10*time.Millisecond)
	m := manager(t, 1<<20)
	probe := &fakeMemory{critical: true}
	m.LimitMemory(0, probe)
	c, err := m.Start(Spec{SessionID: "s", Title: "build", Cwd: t.TempDir(), Argv: []string{"/bin/sh", "-c", "printf built"}, Env: os.Environ()})
	if err != nil {
		t.Fatal(err)
	}
	if state := c.Status(); !strings.Contains(state.Queued, "critically short") || state.Done {
		t.Fatalf("a command started on a machine out of memory: %+v", state)
	}
	probe.set(func(f *fakeMemory) { f.critical = false })
	if state := finished(t, c); state.ExitCode == nil || *state.ExitCode != 0 || output(t, c) != "built" {
		t.Fatalf("the command did not start once the machine had memory: %+v", state)
	}
	// A probe that cannot measure holds nothing back.
	probe.set(func(f *fakeMemory) { f.critical, f.failing = true, errors.New("no measurement") })
	if c, err = m.Start(Spec{SessionID: "s", Title: "build", Cwd: t.TempDir(), Argv: []string{"/bin/sh", "-c", "exit 0"}, Env: os.Environ()}); err != nil || c.Status().Queued != "" {
		t.Fatalf("a failed measurement queued a command: %v", err)
	}
	finished(t, c)
}

// A command still queued when its Runner dies never ran: the next Runner
// says so, instead of calling its ownership unconfirmed. Closing a Runner
// ends the ones that wait.
func TestAQueuedCommandIsNeverStartedByAnotherRunner(t *testing.T) {
	recheckEvery(t, time.Hour)
	dir := t.TempDir()
	first, err := New(dir, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	first.LimitMemory(0, &fakeMemory{critical: true})
	c, err := first.Start(Spec{SessionID: "s", Title: "build", Cwd: t.TempDir(), Argv: []string{"/bin/sh", "-c", "printf built"}, Env: os.Environ()})
	if err != nil || c.Status().Queued == "" {
		t.Fatalf("not queued: %v", err)
	}
	// The first Runner is gone without a word: its journal is all there is.
	second, err := New(dir, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	found, err := second.Get(c.Status().ID)
	if err != nil {
		t.Fatal(err)
	}
	if state := found.Status(); !state.Done || state.Error != ErrNeverStarted.Error() || state.Queued != "" || state.OwnershipUnconfirmed() {
		t.Fatalf("a command that never left the queue, after a restart: %+v", state)
	}
	if err = first.Close(); err != nil {
		t.Fatal("closing a Runner with a queued command:", err)
	}
	if state := c.Status(); !state.Done || !strings.Contains(state.Error, "stopped before it started") {
		t.Fatalf("a queued command outlived its Runner's close: %+v", state)
	}
}

// A hosted command that waited is recorded with its host when it starts, so
// it outlives the Runner like one started at once, and the next adopts it.
func TestAQueuedHostedCommandIsAdoptedAfterItStarts(t *testing.T) {
	recheckEvery(t, 10*time.Millisecond)
	f := newHosted(t)
	first := f.open(t)
	probe := &fakeMemory{critical: true}
	first.LimitMemory(0, probe)
	c, err := first.Start(Spec{SessionID: "s", Title: "build", Cwd: t.TempDir(), Argv: []string{"/bin/sh", "-c", f.script()}, Env: os.Environ()})
	if err != nil || c.Status().Queued == "" {
		t.Fatalf("not queued: %v", err)
	}
	id := c.Status().ID
	if _, host := first.HostOf(id); host != "" {
		t.Fatal("a queued command has a host before it starts")
	}
	probe.set(func(f *fakeMemory) { f.critical = false })
	waitFor(t, "the queued command never started", func() bool { return c.Status().Offset > 0 })
	if _, host := first.HostOf(id); host == "" || len(first.Hosted()) != 1 {
		t.Fatal("a started command has no host")
	}
	if err = first.Detach(); err != nil {
		t.Fatal(err)
	}
	if c.Status().Done {
		t.Fatal("detaching finished the command")
	}
	if err = os.WriteFile(f.gate, nil, 0600); err != nil {
		t.Fatal(err)
	}
	second := f.open(t)
	defer second.Close()
	adopted, err := second.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if state := finished(t, adopted); state.ExitCode == nil || *state.ExitCode != 4 || state.Error != "" {
		t.Fatalf("the adopted command did not report its own exit: %+v", state)
	}
	if got := output(t, adopted); got != "beforeafterwarn" && got != "beforewarnafter" {
		t.Fatalf("output across the restart is %q", got)
	}
	// Finished, it is read in full once more by a third Runner: its host is
	// in a later record than its registration.
	_ = second.Close()
	third := f.open(t)
	defer third.Close()
	if again, err := third.Get(id); err != nil || *again.Status().ExitCode != 4 || again.Status().Queued != "" {
		t.Fatalf("a finished command that had waited reads differently: %v", err)
	}
}
