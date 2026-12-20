package rotation

import (
	"context"
	"errors"
	"fmt"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

// TaskPolicy supplies the local selector. It sees names, never native IDs.
type TaskPolicy struct {
	Mode    func() (string, uint64)
	Select  func(agent.Operation, []string) (string, error)
	Ready   func() bool
	Refresh func(*agent.Open) error
	Limit   int
}

// Bound to this live execution and profile. Parked sessions use provider
// persistence only. No idle process, account credential or transcript copy.
type taskSessions struct {
	epoch  uint64
	active string
	refs   map[string]string
}

// routeTask runs only on dispatch of a person's next message, under mu.
// A failed switch must never send that message to the previous task.
func (s *session) routeTask(op agent.Operation) error {
	policy := s.adapter.Tasks
	mode, epoch := policy.Mode()
	if mode != "sessions" || s.tasks.epoch != epoch {
		s.tasks = taskSessions{epoch: epoch}
	}
	if mode != "sessions" {
		return nil
	}
	names := make([]string, 0, len(s.tasks.refs))
	for name := range s.tasks.refs {
		names = append(names, name)
	}
	name, err := policy.Select(op, names)
	if err != nil {
		return agent.Rejected(err)
	}
	if name == "" || name == s.tasks.active {
		return nil
	}
	ref, known := s.tasks.refs[name]
	if !known && len(names) >= policy.Limit {
		return agent.Rejected(errors.New("task session limit reached; choose an existing task or start another conversation"))
	}
	if s.tasks.refs == nil {
		s.tasks.refs = make(map[string]string)
	}
	// The first label names the current session, including when enabled
	// mid-conversation. Never abandon an unnamed history on first use.
	if s.tasks.active == "" {
		s.tasks.active = name
		s.tasks.refs[name] = ""
		if !s.emit(agent.Event{Type: "task_named", Status: "task_named", OperationID: op.ID, Text: name}) {
			return s.ctx.Err()
		}
		return nil
	}
	if op.TaskSwitchBlocked || !s.caps.Resume || s.currentClosed || s.checkpoint || len(s.subagents) > 0 || len(s.spawns) > 0 || !policy.Ready() {
		return agent.Rejected(errors.New("finish pending work, commands and subagents before switching task sessions"))
	}
	previous := s.current.Reference()
	if previous == "" || (known && (ref == "" || ref == previous)) {
		return agent.Rejected(errors.New("task session cannot be safely resumed"))
	}
	open := s.open
	open.Resume = ref
	open.TaskSwitch = true
	if policy.Refresh != nil {
		if err := policy.Refresh(&open); err != nil {
			return agent.Rejected(err)
		}
	}
	open, err = s.adapter.Resolve(s.profile, open)
	if err != nil {
		return agent.Rejected(errors.New("task session settings unavailable"))
	}
	// Prepare the independent session without a prompt. Keep the current
	// writer usable on startup failure and stop it before any new delivery.
	attempt, stop := context.WithCancel(s.ctx)
	next, err := s.adapter.Native.Open(attempt, open)
	if err != nil {
		stop()
		return agent.Rejected(fmt.Errorf("task session could not open: %w", err))
	}
	discard := func() { stop(); _ = next.Close() }
	id := next.Reference()
	if !known && id != "" {
		for _, parked := range s.tasks.refs {
			if id == parked {
				discard()
				return agent.Rejected(errors.New("provider reused an existing task session"))
			}
		}
	}
	if (known && id != ref) || id == previous {
		discard()
		return agent.Rejected(errors.New("provider returned an unexpected task session"))
	}
	if m, g := policy.Mode(); m != "sessions" || g != epoch {
		discard()
		return agent.Rejected(errors.New("task session setting changed; send the message again"))
	}
	// Startup can outlast the Runner's wait for an in-flight dispatch.
	// A host already handed to a successor must stay with that successor.
	s.stateMu.Lock()
	detaching := s.detaching
	s.stateMu.Unlock()
	if detaching || s.ctx.Err() != nil {
		discard()
		return errors.New("session is closing")
	}
	s.attemptCancel()
	if err := s.current.Close(); err != nil {
		discard()
		s.currentClosed = true
		return fmt.Errorf("previous task session did not close cleanly: %w", err)
	}
	s.tasks.refs[s.tasks.active] = previous
	s.tasks.active = name
	s.tasks.refs[name] = id
	s.attempt++
	s.attemptCtx, s.attemptCancel = attempt, stop
	open.TaskSwitch = false
	s.current, s.open = next, open
	s.history, s.omitted = "", false
	s.replayed, s.replayedAfter = nil, 0
	s.refused, s.stoppedAt = nil, nil
	s.resumed = known
	s.publish()
	status := "task_started"
	if known {
		status = "task_resumed"
	}
	if !s.emit(agent.Event{Type: "task_session", Status: status, SessionID: id, OperationID: op.ID, Text: name}) {
		return s.ctx.Err()
	}
	return nil
}
