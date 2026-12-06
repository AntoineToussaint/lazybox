package missionv2

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
)

type Tick struct {
	IdleMillis                                                          int64
	SlotsElapsed                                                        uint64
	ExistingReceipt                                                     bool
	Slot                                                                int64
	Generation, Observation, BoardThrough, ProgressThrough              uint64
	Key, Execution, Action, Text, Outcome, PolicyDigest, SnapshotDigest string
	At                                                                  time.Time
}
type Policy struct {
	QuietReminder   time.Duration
	NoProgressLimit int
}

func (s State) Policy() Policy {
	p, err := s.ManifestPolicy()
	if err != nil {
		return Policy{}
	}
	quiet, _ := time.ParseDuration(p.QuietReminder)
	return Policy{QuietReminder: quiet, NoProgressLimit: p.NoProgressLimit}
}
func (s State) DecideTick(now time.Time, observation uint64, eligible bool, reason string) (Tick, bool) {
	var t Tick
	if !s.Supervised || s.Held || s.Status != "approved" || s.Approved == nil || (s.Candidate != nil && s.Candidate.Status != "repair-required") || s.Tick != nil && s.Tick.Outcome == "" {
		return t, false
	}
	t = Tick{At: now, Slot: now.Unix() / 10, Generation: s.Generation, Observation: observation, Execution: s.Head, BoardThrough: s.BoardCursor, ProgressThrough: s.ProgressCursor}
	if s.Tick != nil && s.Tick.Slot >= t.Slot {
		return t, false
	}
	t.SlotsElapsed = 1
	if s.Tick != nil {
		t.SlotsElapsed = uint64(t.Slot - s.Tick.Slot)
	}
	t.Key = fmt.Sprintf("tick-%d", t.Slot)
	policy := s.Policy()
	manifest, policyErr := s.ManifestPolicy()
	if policyErr != nil {
		t.Action = "escalate"
		t.Text = "Mission policy unavailable"
		return t, true
	}
	t.PolicyDigest = s.PolicyPin.Digest
	var raw []byte
	raw, _ = json.Marshal([]any{s.Generation, observation, s.BoardCursor, s.Progress, eligible, reason})
	t.SnapshotDigest = Digest(string(raw))
	switch {
	case reason == "unrecoverable" || reason == "recovery-required" || reason == "recoverable" && s.WakesWithoutProgress >= 2:
		t.Action = "escalate"
		t.Text = "Coordinator recovery needs owner attention"
	case reason == "auth_required" || reason == "exhausted" || reason == "billing_error" || reason == "throttled":
		t.Action = "escalate"
		t.Text = "Coordinator account needs attention"
	case s.WakesWithoutProgress >= policy.NoProgressLimit && eligible:
		t.Action = "escalate"
		t.Text = "Coordinator made no progress after the reminder limit"
	default:
		p, err := s.ActivePlan()
		if err != nil {
			return Tick{}, false
		}
		complete := true
		addressed := slices.ContainsFunc(s.Board, func(p Post) bool {
			return p.Sequence > s.BoardCursor && p.Actor != s.Head && (p.Recipient == "all" || p.Recipient == "coordinator")
		})
		busy, person, ready := false, false, false
		for _, task := range p.Tasks {
			a := s.CurrentAttempt(task.ID)
			if a == nil || a.Status != "done" {
				complete = false
			}
			if a == nil || a.Status == "stale" || a.Status == "stopped" {
				possible := true
				for _, id := range task.DependsOn {
					dep := s.CurrentAttempt(id)
					if dep == nil || dep.Status != "done" {
						possible = false
						break
					}
				}
				ready = ready || possible
			}
			if a != nil && (a.Status == "running" || a.Status == "starting" || a.Status == "retaining") {
				busy = true
			}
			if a != nil && a.Status == "reported" && slices.ContainsFunc(task.DoneWhen, func(c Criterion) bool { return c.Signoff == "person" }) {
				person = true
			}
		}
		if complete {
			t.Action = "evaluate"
			return t, true
		}
		if !eligible || (!addressed && (person || busy) && (!ready || s.MaxRunning < 2)) {
			return Tick{}, false
		}
		if len(pruneHour(s.Wakes, now)) >= manifest.WakesPerHour {
			return Tick{}, false
		}
		t.Action = "wake"
		var posts []Post
		size := 0
		for _, p := range s.Board {
			if p.Sequence <= s.BoardCursor {
				continue
			}
			if p.Actor != s.Head && (p.Recipient == "all" || p.Recipient == "coordinator") {
				if size >= 32<<10 {
					break
				}
				posts = append(posts, p)
				size += len(p.Text)
			}
			t.BoardThrough = p.Sequence
		}
		if len(posts) == 0 && s.Progress <= s.ProgressCursor {
			if !manifest.WatchdogEnabled() {
				return Tick{}, false
			}
			interval := min(time.Hour, policy.QuietReminder<<min(6, s.WakesWithoutProgress))
			last := s.LastProgress
			if s.Tick != nil && s.Tick.At.After(last) {
				last = s.Tick.At
			}
			if now.Before(last.Add(interval)) {
				return Tick{}, false
			}
		}
		t.ProgressThrough = s.Progress
		raw, _ := json.Marshal(posts)
		t.Text = manifest.WakePrompt + "\n" + fmt.Sprintf("Mission %s has pending work. Inspect its current tasks and evidence. Board entries through %d follow as quoted participant messages:\n%s", s.ID, t.BoardThrough, raw)
	}
	return t, true
}

// WithCurrent serializes a nonblocking engine enqueue against changes of authority.
func (s *Store) WithCurrent(id string, fn func(State) error) error {
	st, err := s.stream(id)
	if err != nil {
		return err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	return fn(clone(st.state))
}
func (s *Store) RecordTick(id string, t Tick, spent uint64) (State, error) {
	return s.Change(id, "policy", t.Key, t, func(st State) (Event, error) {
		if st.Generation != t.Generation || st.Held || st.Status != "approved" {
			return Event{}, ErrConflict
		}
		e := Event{Type: "tick.decided", Tick: &t}
		switch t.Action {
		case "wake":
			amount := min(st.SpendCap, uint64(250000))
			if amount == 0 || st.Available(spent) < amount {
				t.Action = "escalate"
				t.Text = "Mission spend cap holds the next scheduled turn"
				return e, nil
			}
			e.Reservation = &Reservation{Execution: t.Execution, Operation: t.Key, Text: t.Text, Amount: amount}
		case "evaluate":
			c, err := st.NewCandidate()
			if err != nil {
				return Event{}, err
			}
			e.Candidate = &c
		case "escalate":
		default:
			return Event{}, errors.New("unknown clock action")
		}
		return e, nil
	})
}
