package engine

import (
	"context"
	"errors"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

// Steer and Stop act on the provider's turn, which exists only from its
// turn_started to its turn_ended. The engine counts a conversation busy from
// the moment it delivers a message, so the person can steer or stop before the
// provider has reported the turn the message starts, or after it reported
// its end. Whatever the provider, the engine holds them then (turnStop.live
// says, and an adapter that finds no turn says agent.ErrNoTurn): a held stop
// (turnStop.hold) and held steers (queued messages with HeldSteer) go at the
// next turn_started. A turn that ends first has nothing left to stop, and
// takes a held steer as its next message (dispatch clears HeldSteer).

// holdingLocked reports whether a stop or a steer waits for the provider's
// turn; e.mu is held.
func (e *Engine) holdingLocked() bool {
	if e.stop.held != nil {
		return true
	}
	for _, op := range e.queue {
		if op.HeldSteer != "" {
			return true
		}
	}
	return false
}

// deliverHeld sends what waited for the turn the provider just reported: the
// stop first (a steer into a turn being stopped would be lost with it), then
// each held steer, in queue order.
func (e *Engine) deliverHeld() {
	e.mu.Lock()
	turn := e.stop.turn
	stop := e.stop.take()
	var steers []agent.Operation
	for _, op := range e.queue {
		if op.HeldSteer != "" {
			steers = append(steers, op)
		}
	}
	e.mu.Unlock()
	if stop != nil {
		r, err := e.control(*stop)
		r.ID = stop.ID
		if err == nil && (r.Delivery == "failed" || r.Error != "") {
			err = errors.New(r.Error)
		}
		if err != nil {
			e.mu.Lock()
			// Not stopped: the turn goes on, and an error in it is an error.
			e.stop.forget(turn)
			r.Delivery, r.Error = "failed", err.Error()
			e.setReceiptLocked(stop.ID, r)
			e.appendLocked(map[string]any{"type": "receipt", "receipt": r})
			e.mu.Unlock()
		}
		// The stopped turn takes no steer: it goes as the next message.
		return
	}
	for _, op := range steers {
		// Refused now, it stays a queued message: the strip gives the person
		// Steer and Send now back once its wait is over.
		_, _ = e.DeliverQueued(e.ctx, op.ID, op.HeldSteer)
	}
}

// steer delivers a new message into the running turn: the message is queued
// as any other, then steered as a queued one is, so one path holds it for a
// turn not yet reported, or sends it as the next message when no turn runs.
func (e *Engine) steer(ctx context.Context, op agent.Operation) (agent.Receipt, error) {
	if err := validate(op, e.provider.Capabilities()); err != nil {
		return agent.Receipt{}, err
	}
	message := op
	message.Kind = agent.Message
	r, err := e.Apply(ctx, message)
	if err != nil {
		return r, err
	}
	steered, err := e.DeliverQueued(ctx, op.ID, DeliverSteer)
	if err != nil {
		// No turn ran, so it went as the next message, or it waits for that.
		return r, nil
	}
	return steered, nil
}
