package runner

import (
	"context"
	"errors"
	"fmt"
	"time"
)

var errRunnerStopping = errors.New("the Runner is shutting down. Reconnect to the Runner and retry")
var errAgentMemory = errors.New("the machine is critically short of memory. Free memory in Processes and retry")

// Only the head of the queue probes the kernel. After a shortage, stagger
// starts so the next sample can reflect the last agent's memory use.
type agentAdmission struct {
	gate        chan struct{}
	retry, wait time.Duration
	next        time.Time
}

func newAgentAdmission() agentAdmission {
	return agentAdmission{gate: make(chan struct{}, 1), retry: time.Second, wait: 10 * time.Second}
}

func (b *Bench) reserveAgent(ctx context.Context, id string) error {
	a := &b.admission
	deadline := time.NewTimer(a.wait)
	defer deadline.Stop()
	select {
	case a.gate <- struct{}{}:
		defer func() { <-a.gate }()
	case <-ctx.Done():
		if b.Stopping() {
			return errRunnerStopping
		}
		return ctx.Err()
	case <-b.ctx.Done():
		return errRunnerStopping
	case <-deadline.C:
		return errors.New("agent starts are queued for memory. Check Processes and retry")
	}
	delayed := time.Now().Before(a.next)
	for {
		if delay := time.Until(a.next); delay > 0 {
			select {
			case <-ctx.Done():
				if b.Stopping() {
					return errRunnerStopping
				}
				return ctx.Err()
			case <-b.ctx.Done():
				return errRunnerStopping
			case <-deadline.C:
				return errAgentMemory
			case <-time.After(delay):
			}
		}
		if b.Stopping() {
			return errRunnerStopping
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		// As with commands, unavailable pressure data is not evidence of a shortage.
		critical, err := b.Config.CommandMemory.Critical()
		if err != nil || !critical {
			break
		}
		delayed = true
		a.next = time.Now().Add(a.retry)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return errRunnerStopping
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if b.pending[id] || b.items[id] != nil {
		return errors.New("execution already started")
	}
	if limit := b.Config.MaxLiveAgents; limit > 0 {
		count := len(b.pending)
		for _, item := range b.items {
			s := item.Engine.Snapshot()
			if !s.Closed || s.Fault == "native_exit_unconfirmed" {
				count++
			}
		}
		if count >= limit {
			return fmt.Errorf("configured agent capacity reached (%d/%d, including %d starting). End an unused session and retry", count, limit, len(b.pending))
		}
	}
	if delayed {
		a.next = time.Now().Add(a.retry)
	}
	b.pending[id] = true
	b.starts.Add(1)
	return nil
}
