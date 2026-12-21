package engine

import (
	"context"
	"errors"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"time"
)

var ErrWakeChanged = errors.New("coordinator eligibility changed")

type WakeObservation struct {
	Eligible                  bool
	Reason                    string
	Sequence                  uint64
	QuiescentSince, LastEvent time.Time
}

func (e *Engine) WakeEligibility() WakeObservation {
	e.mu.Lock()
	defer e.mu.Unlock()
	r := e.wakeLocked()
	if r.Sequence > 0 {
		rows, err := e.journal.Range(r.Sequence-1, r.Sequence)
		if err == nil && len(rows) == 1 {
			r.LastEvent = rows[0].Time
		}
	}
	return r
}
func (e *Engine) wakeLocked() WakeObservation {
	s := e.state
	r := WakeObservation{Sequence: e.journal.Count()}
	root := s.Agents["root"]
	r.QuiescentSince = root.TurnEndedAt
	switch {
	case s.Closed:
		r.Reason = "closed"
	case agent.LimitFault(s.Fault):
		r.Reason = s.Fault
	case s.Fault != "" && (!s.Capabilities.Resume || !agent.TurnFault(s.Fault) || s.Fault == agent.ModelRequiredFault || s.Fault == agent.DeliveryRejectedFault):
		r.Reason = "unrecoverable"
	case s.Account != nil && (s.Account.State == "auth_required" || s.Account.State == "exhausted"):
		r.Reason = s.Account.State
	case s.Busy || e.stop.stopping():
		r.Reason = "active turn"
	case len(s.Pending) != 0:
		r.Reason = "pending approval or question"
	case len(e.queue) != 0:
		r.Reason = "queued message"
	case root.Status == agent.Interrupted || root.Status == agent.Stopped:
		r.Reason = "stopped"
	case root.TurnEndedAt.IsZero() || root.TurnEndedAt.Before(root.TurnStartedAt) || (root.Status != agent.Done && !(root.Status == agent.Failed && agent.TurnFault(s.Fault))) || s.ActivityTruncated:
		r.Reason = "root completion unconfirmed"
	default:
		for id, a := range s.Agents {
			if id != "root" && !stoppedStatus(a.Status) {
				r.Reason = "active or unconfirmed child"
				return r
			}
		}
		r.Eligible = true
		if s.Fault != "" {
			r.Reason = "recoverable"
		}
	}
	return r
}

// ApplyWake compares the journal cursor while accepting the message, under
// the same lock that orders owner edits, queue changes and provider events.
func (e *Engine) ApplyWake(ctx context.Context, op agent.Operation, sequence uint64) (agent.Receipt, error) {
	if err := ctx.Err(); err != nil {
		return agent.Receipt{}, err
	}
	if op.Kind != agent.Message || op.Origin == nil {
		return agent.Receipt{}, errors.New("a labelled message is required")
	}
	op.Origin = op.Origin.Bounded()
	fp := operationFingerprint(op)
	e.mu.Lock()
	if _, duplicate := e.ops[op.ID]; !duplicate {
		observation := e.wakeLocked()
		if !observation.Eligible || sequence != observation.Sequence {
			e.mu.Unlock()
			return agent.Receipt{}, ErrWakeChanged
		}
	}
	return e.applyLocked(ctx, op, fp, false, false)
}

// CloseIfIdle claims a completed turn under the same lock as Apply. A
// message, child, approval or provider event since inspection wins the race.
func (e *Engine) CloseIfIdle(sequence uint64) (bool, error) {
	if !e.detachMu.TryLock() {
		return false, nil
	}
	defer e.detachMu.Unlock()
	if !e.opMu.TryLock() {
		return false, nil
	}
	e.mu.Lock()
	obs := e.wakeLocked()
	ok := !e.detaching && e.state.Fault == "" && obs.Eligible && obs.Sequence == sequence
	if ok {
		e.state.Closed = true
	}
	e.mu.Unlock()
	e.opMu.Unlock()
	if !ok {
		return false, nil
	}
	return true, e.Close()
}
