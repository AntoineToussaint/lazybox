package engine

import "github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"

// turnStop is the stop Lazybox asked the provider for (Stop, Send now), keyed
// to the main agent's turn it was asked in: the running turn, or, between a
// delivered message and its turn's first event, the turn that message starts.
// How that turn ends is the interrupt, not a provider error (see stopReport);
// no other turn's is. A flag that outlived its turn (the stop found the turn
// already over, or the message it waited for never started one) would drop
// a later turn's real failure and end that turn as interrupted.
type turnStop struct {
	// turns counts the main agent's turns started; open says one runs.
	turns uint64
	open  bool
	// asked is whether a stop is pending, for turn.
	asked bool
	turn  uint64
	// held is the stop asked before the provider reported the turn it is
	// for: there was nothing to send it to yet. take hands it over once the
	// turn starts; whatever forgets the stop forgets it too.
	held *agent.Operation
}

// live reports whether the provider has reported the main agent's turn and
// not its end: the only time a stop or a steer has something to act on.
func (s *turnStop) live() bool { return s.open }

// hold keeps op, the stop just asked, until its turn starts.
func (s *turnStop) hold(op agent.Operation) { s.held = &op }

// take returns the held stop once its turn runs, and lets it go.
func (s *turnStop) take() *agent.Operation {
	if !s.open || !s.stopping() {
		return nil
	}
	held := s.held
	s.held = nil
	return held
}

// current is the turn events belong to now: the running one, else the next.
func (s *turnStop) current() uint64 {
	if s.open {
		return s.turns
	}
	return s.turns + 1
}

// ask records a stop for the current turn and returns that turn, for forget.
func (s *turnStop) ask() uint64 {
	s.asked, s.turn = true, s.current()
	return s.turn
}

// forget takes back the stop asked for turn (it failed); a later one stays.
func (s *turnStop) forget(turn uint64) {
	if s.asked && s.turn == turn {
		s.asked, s.held = false, nil
	}
}

// clear drops any stop: a new native session, or nothing left to stop.
func (s *turnStop) clear() { s.asked, s.held = false, nil }

// stopping reports whether the turn events now belong to is the stopped one.
func (s *turnStop) stopping() bool { return s.asked && s.turn == s.current() }

// issued reports whether that stop reached the provider: one still held was
// never sent, so how the turn ends is the provider's own word, a failure a
// real failure.
func (s *turnStop) issued() bool { return s.stopping() && s.held == nil }

// started is the main agent's turn_started: a stop asked for an earlier turn
// is over.
func (s *turnStop) started() {
	s.turns++
	s.open = true
	if s.asked && s.turn < s.turns {
		s.asked, s.held = false, nil
	}
}

// ended is the main agent's turn_ended. It reports whether that turn was
// stopped by a stop the provider was sent, and forgets the stop either way.
func (s *turnStop) ended() bool {
	stopped := s.issued()
	if !s.open {
		s.turns++ // A turn that ended without a turn_started.
	}
	s.open, s.asked, s.held = false, false, nil
	return stopped
}

// undelivered: the message whose turn a stop may wait for was not delivered,
// so that turn never starts.
func (s *turnStop) undelivered() {
	if !s.open {
		s.asked, s.held = false, nil
	}
}

// adopted restores what a previous Runner left: whether a turn runs, and
// whether a stop it asked for is pending in it.
func (s *turnStop) adopted(open, stopping bool) {
	*s = turnStop{open: open}
	if stopping {
		s.ask()
	}
}
