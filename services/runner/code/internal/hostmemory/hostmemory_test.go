package hostmemory

import (
	"runtime"
	"testing"
)

func TestTheMachineReportsItsMemory(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("no memory reading on " + runtime.GOOS)
	}
	physical, err := Physical()
	if err != nil || physical < 1<<28 {
		t.Fatalf("physical memory %d: %v", physical, err)
	}
	if _, err = Critical(); err != nil {
		t.Fatal("memory pressure:", err)
	}
}
