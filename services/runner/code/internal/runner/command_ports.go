package runner

import (
	"context"
	"sync"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/listenports"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/commands"
)

// portsFresh is how long a managed command's ports are reused: clients poll
// the command list every 1.5 s, and one look costs a process-table read and
// an lsof.
const portsFresh = 3 * time.Second

type portCache struct {
	mu      sync.Mutex
	entries map[string]portEntry
	// looking: the commands whose ports a background look is reading now.
	looking map[string]bool
	// look reads a process tree's listening ports; listenports.Of in the Runner.
	look func(context.Context, int) ([]uint32, error)
}

type portEntry struct {
	at    time.Time
	ports []uint32
}

// CommandPorts returns the TCP ports a running command's processes listen
// on: what its `lazybox run` last reported for a pipe, or what the last look
// at a managed command's process tree found. A look (a process-table read and
// an lsof, seconds on a loaded machine) never runs in the request: an old or
// missing answer starts one in the background, shared by every caller, and
// the next poll reads its result. Nothing once the command is done.
func (b *Bench) CommandPorts(ctx context.Context, state commands.Status) []uint32 {
	if state.Done {
		b.ports.forget(state.ID)
		return nil
	}
	if state.Mode != "managed" {
		return state.Ports
	}
	b.ports.mu.Lock()
	defer b.ports.mu.Unlock()
	e, ok := b.ports.entries[state.ID]
	if (!ok || time.Since(e.at) >= portsFresh) && !b.ports.looking[state.ID] {
		if b.ports.looking == nil {
			b.ports.looking = map[string]bool{}
		}
		b.ports.looking[state.ID] = true
		go b.lookAtPorts(state.ID)
	}
	return e.ports
}

// lookAtPorts reads a managed command's listening ports into the cache.
func (b *Bench) lookAtPorts(id string) {
	var ports []uint32
	found := false
	if c, err := b.Commands.Get(id); err == nil {
		if pid := c.PID(); pid > 0 {
			ctx, cancel := context.WithTimeout(b.ctx, 10*time.Second)
			look := b.ports.look
			if look == nil {
				look = listenports.Of
			}
			if got, err := look(ctx, pid); err == nil {
				ports, found = got, true
			}
			cancel()
		}
	}
	b.ports.mu.Lock()
	defer b.ports.mu.Unlock()
	delete(b.ports.looking, id)
	if found {
		if b.ports.entries == nil {
			b.ports.entries = map[string]portEntry{}
		}
		b.ports.entries[id] = portEntry{at: time.Now(), ports: ports}
	}
}

func (p *portCache) forget(id string) {
	p.mu.Lock()
	delete(p.entries, id)
	p.mu.Unlock()
}
