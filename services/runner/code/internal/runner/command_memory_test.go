package runner

import (
	"os"
	"os/exec"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/hostmemory"
)

// The budget is what was configured, or else half of this machine's memory;
// the system probe measures a real process tree.
func TestCommandMemoryBudgetAndSystemProbe(t *testing.T) {
	if got := commandMemoryBudget(3 << 30); got != 3<<30 {
		t.Fatalf("a configured budget became %d", got)
	}
	if physical, err := hostmemory.Physical(); err == nil && commandMemoryBudget(0) != physical/2 {
		t.Fatalf("the default budget is %d of %d bytes", commandMemoryBudget(0), physical)
	}
	if _, err := New(Config{State: t.TempDir(), CommandMemoryBudget: -1}); err == nil {
		t.Fatal("a negative command memory budget was accepted")
	}
	child := exec.Command("/bin/sh", "-c", "sleep 30 & wait")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = child.Process.Kill(); _ = child.Wait() }()
	resident, err := systemMemory{}.Resident([]int{child.Process.Pid, 0, os.Getpid()})
	if err != nil {
		t.Fatal(err)
	}
	if resident[child.Process.Pid] == 0 || resident[os.Getpid()] <= resident[child.Process.Pid] {
		t.Fatalf("process trees measured as %v", resident)
	}
	if _, ok := resident[0]; ok {
		t.Fatal("no process was measured")
	}
}
