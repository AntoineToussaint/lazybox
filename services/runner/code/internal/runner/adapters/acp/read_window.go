package acp

import (
	"context"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/adapters/jsonl"
)

// A single receive loop owns the window. Only read replies may complete out
// of order. Process.write serializes the wire and correlates replies by ID.
const maxConcurrentReads = 8

type readWindow struct {
	done   chan struct{}
	active int
}

// Backpressure is applied before starting any worker. The buffered completion
// channel also lets every worker return if the session detaches mid-batch.
func (w *readWindow) dispatch(ctx context.Context, m jsonl.Message, serve func(jsonl.Message)) bool {
	read := m.Method == "fs/read_text_file" && len(m.ID) != 0
	// Let tool activity and terminal traffic flow while reads are running.
	// Turn completion and requests affecting file or permission state are
	// barriers, so a pipelined write cannot change an earlier read.
	switch m.Method {
	case "", "session/request_permission", "fs/write_text_file", "_lazybox/write_text_file", "_lazybox/lookup_write":
		for w.active != 0 {
			if !w.wait(ctx) {
				return false
			}
		}
	}
	if read {
		if w.done == nil {
			w.done = make(chan struct{}, maxConcurrentReads)
		}
		if w.active == cap(w.done) && !w.wait(ctx) {
			return false
		}
	}
	if ctx.Err() != nil {
		return false
	}
	if read {
		w.active++
		go func() {
			defer func() { w.done <- struct{}{} }()
			serve(m)
		}()
	} else {
		serve(m)
	}
	return true
}

func (w *readWindow) wait(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return false
	case <-w.done:
		w.active--
		return true
	}
}
