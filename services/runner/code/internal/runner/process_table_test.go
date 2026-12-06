package runner

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// The Processes panel's figures come from the last read of the process
// table: a request never runs ps, polls at once share one background read,
// and the next poll sums what it read.
func TestProcessFiguresNeverReadTheTableInsideTheRequest(t *testing.T) {
	release := make(chan struct{})
	var reads atomic.Int32
	table := &processTable{read: func(ctx context.Context) (map[int]psRow, error) {
		reads.Add(1)
		<-release
		return map[int]psRow{
			100: {pid: 100, ppid: 1, cpu: 12.5, rss: 2048 * 1024, uptime: time.Minute},
			101: {pid: 101, ppid: 100, cpu: 2.5, rss: 1024 * 1024, uptime: 30 * time.Second},
		}, nil
	}}
	answered := make(chan map[int]processSample, 8)
	for range 8 {
		go func() { sample, _ := table.sample(context.Background(), []int{100}); answered <- sample }()
	}
	for range 8 {
		select {
		case sample := <-answered:
			if len(sample) != 0 {
				t.Fatalf("figures before any read: %v", sample)
			}
		case <-time.After(2 * time.Second):
			close(release)
			t.Fatal("a request waited for the process table to be read")
		}
	}
	close(release)
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		sample, _ := table.sample(context.Background(), []int{100})
		if s, ok := sample[100]; ok {
			if s.count != 2 || s.cpu != 15 || s.memory != 3072*1024 {
				t.Fatalf("the tree's figures: %+v", s)
			}
			break
		}
		if time.Now().After(end) {
			t.Fatal("the read never reached the figures")
		}
	}
	if n := reads.Load(); n != 1 {
		t.Fatalf("%d reads of the table for polls made at once", n)
	}
}
