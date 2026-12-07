package missionv2

import (
	"errors"
	"fmt"
)

var ErrSpendCap = errors.New("mission spend cap holds new paid work")

// ActiveRole resolves an execution against the current assignment, including
// its phase. A prior consultant stays indexed so revoked credentials stay restricted.
func (s State) ActiveRole(exec string) string {
	if s.Quiesced || s.Status == "accepted" || s.Status == "cancelled" {
		return ""
	}
	for _, a := range s.Attempts {
		if a.Execution == exec && (a.Status == "starting" || a.Status == "running" || a.Status == "reported") {
			return "worker"
		}
	}
	if exec == s.Head {
		return "head"
	}
	if r := s.CurrentRound(); r != nil && r.Execution == exec && !r.Closed {
		return "consultant"
	}
	return ""
}

func (s State) Available(spent uint64) uint64 {
	used := max(spent, s.Charged)
	for _, r := range s.Reservations {
		if used >= s.SpendCap || r.Amount >= s.SpendCap-used {
			return 0
		}
		used += r.Amount
	}
	if used >= s.SpendCap {
		return 0
	}
	return s.SpendCap - used
}

// Stuck reports that no paid work can be admitted until the owner raises the
// cap: the spend observed reaches it, or nothing is reserved and the next turn
// no longer fits. A refusal while another turn holds a reservation is not
// stuck: that turn settles and admission is tried again.
func (s State) Stuck(spent uint64) bool {
	used := max(spent, s.Charged)
	if used >= s.SpendCap {
		return true
	}
	return len(s.Reservations) == 0 && s.SpendCap-used < min(uint64(250_000), s.SpendCap)
}

// Release returns a reservation whose turn never ran: cancelled before
// delivery, or its actor's assignment ended first. Nothing is charged.
func (s *Store) Release(id, execution, op string) error {
	_, err := s.Change(id, "kernel", "release/"+execution+"/"+op, op, func(st State) (Event, error) {
		r, ok := st.Reservations[execution+"/"+op]
		if !ok {
			return Event{}, ErrConflict
		}
		return Event{Type: "spend.settled", Reservation: &r, Observed: st.Measured[execution]}, nil
	})
	return err
}

// Reserve stores the immutable turn before provisioning or dispatch. The paid
// unit is a provider turn. An in-flight provider turn may exceed its estimate.
func (s *Store) Reserve(id, execution, op, text string, spent uint64) (State, error) {
	payload := struct{ Execution, Operation, Text string }{execution, op, text}
	return s.Change(id, "kernel", "reserve/"+execution+"/"+op, payload, func(state State) (Event, error) {
		if state.Held || state.ActiveRole(execution) == "" {
			return Event{}, errors.New("mission assignment ended")
		}
		amount := min(uint64(250_000), state.SpendCap)
		if amount == 0 || state.Available(spent) < amount {
			return Event{}, ErrSpendCap
		}
		return Event{Type: "spend.reserved", Reservation: &Reservation{execution, op, text, amount}}, nil
	})
}

func (s *Store) SettleMeasured(id, exec, op string, observed uint64, complete bool) error {
	_, err := s.Change(id, "kernel", "settle/"+exec+"/"+op, op, func(st State) (Event, error) {
		r, ok := st.Reservations[exec+"/"+op]
		if !ok {
			return Event{}, fmt.Errorf("unknown turn reservation %s", op)
		}
		var delta, unpriced uint64
		if observed > st.Measured[exec] {
			delta = observed - st.Measured[exec]
		}
		if !complete || delta == 0 {
			unpriced = r.Amount
		}
		return Event{Type: "spend.settled", Reservation: &r, Observed: observed, Charge: delta + unpriced, Unpriced: unpriced}, nil
	})
	return err
}

// Admission holds the same lock as cancellation and cap changes until the
// engine has marked the turn in flight. Existing reservations are checked
// against the current total again, including any cap decrease.
func (s *Store) Admission(id, execution, op string, observed uint64) (func(), bool) {
	st, err := s.stream(id)
	if err != nil {
		return nil, false
	}
	st.mu.Lock()
	m := st.state
	_, reserved := m.Reservations[execution+"/"+op]
	used := max(observed, m.Charged)
	allowed := !m.Held && m.ActiveRole(execution) != "" && reserved && used < m.SpendCap
	for _, r := range m.Reservations {
		if !allowed || r.Amount > m.SpendCap-used {
			allowed = false
			break
		}
		used += r.Amount
	}
	if !allowed {
		st.mu.Unlock()
		return nil, false
	}
	return st.mu.Unlock, true
}
