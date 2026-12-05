package engine

import (
	"fmt"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

// A conversation is busy from the moment its message is delivered, but the
// provider's turn exists only once the provider reports it. A Steer or a Stop
// in between ("Could not steer: Codex has not reported an active turn yet")
// is held, whatever the provider, and reaches the turn as soon as it starts.
func TestSteerAndStopBeforeTheTurnStartsAreHeldNotRefused(t *testing.T) {
	t.Run("steer waits for the turn", func(t *testing.T) {
		e, s := bench(t, true)
		ctx := contextFor(t)
		if _, err := e.Apply(ctx, agent.Operation{ID: "turn", Kind: agent.Message, Text: "fix the tests"}); err != nil {
			t.Fatal(err)
		}
		applied(t, s)
		if _, err := e.Apply(ctx, agent.Operation{ID: "next", Kind: agent.Message, Text: "you have all the code"}); err != nil {
			t.Fatal(err)
		}
		if _, err := e.DeliverQueued(ctx, "next", DeliverSteer); err != nil {
			t.Fatalf("a steer before the turn started was refused: %v", err)
		}
		if len(s.Applied) != 0 {
			t.Fatal("a steer reached the provider before its turn")
		}
		turnStarted(t, e, s)
		if op := applied(t, s); op.Kind != agent.Steer || op.ID != "next" {
			t.Fatalf("the held steer: %+v", op)
		}
		if q := e.Snapshot().QueuedMessages; len(q) != 0 {
			t.Fatalf("a steered message stays queued: %+v", q)
		}
	})

	t.Run("a new message steered before the turn", func(t *testing.T) {
		e, s := bench(t, true)
		ctx := contextFor(t)
		if _, err := e.Apply(ctx, agent.Operation{ID: "turn", Kind: agent.Message, Text: "fix the tests"}); err != nil {
			t.Fatal(err)
		}
		applied(t, s)
		if _, err := e.Apply(ctx, agent.Operation{ID: "steer", Kind: agent.Steer, Text: "and the docs"}); err != nil {
			t.Fatalf("a steer before the turn started was refused: %v", err)
		}
		turnStarted(t, e, s)
		if op := applied(t, s); op.Kind != agent.Steer || op.ID != "steer" {
			t.Fatalf("the held steer: %+v", op)
		}
	})

	t.Run("stop waits for the turn", func(t *testing.T) {
		e, s := bench(t, true)
		ctx := contextFor(t)
		if _, err := e.Apply(ctx, agent.Operation{ID: "turn", Kind: agent.Message, Text: "fix the tests"}); err != nil {
			t.Fatal(err)
		}
		applied(t, s)
		if r, err := e.Apply(ctx, agent.Operation{ID: "stop", Kind: agent.Interrupt}); err != nil || r.Delivery == "failed" {
			t.Fatalf("a stop before the turn started was refused: %+v %v", r, err)
		}
		if len(s.Applied) != 0 {
			t.Fatal("a stop reached the provider before its turn")
		}
		turnStarted(t, e, s)
		if op := applied(t, s); op.Kind != agent.Interrupt || op.ID != "stop" {
			t.Fatalf("the held stop: %+v", op)
		}
		s.Events <- agent.Event{Type: "turn_ended", Status: "failed"}
		await(t, e, "turn_ended")
		if ended := journaled(t, e, "turn_ended"); len(ended) != 1 || ended[0].Status != "interrupted" {
			t.Fatalf("the stopped turn ended as %+v", ended)
		}
	})

	t.Run("a held stop never sent leaves the provider's failure a failure", func(t *testing.T) {
		e, s := bench(t, true)
		ctx := contextFor(t)
		if _, err := e.Apply(ctx, agent.Operation{ID: "turn", Kind: agent.Message, Text: "fix the tests"}); err != nil {
			t.Fatal(err)
		}
		applied(t, s)
		if _, err := e.Apply(ctx, agent.Operation{ID: "stop", Kind: agent.Interrupt}); err != nil {
			t.Fatal(err)
		}
		// The provider fails the turn before reporting it: the stop never
		// reached it, so this is its own failure, not the stop's report.
		s.Events <- claudeStopReport[0]
		s.Events <- agent.Event{Type: "turn_ended", Status: "failed"}
		await(t, e, "turn_ended")
		if failures := journaled(t, e, "failure"); len(failures) != 1 {
			t.Fatalf("the provider's failure was dropped as the stop's report: %+v", failures)
		}
		if ended := journaled(t, e, "turn_ended"); len(ended) != 1 || ended[0].Status != "failed" {
			t.Fatalf("a turn the stop never reached ended as %+v", ended)
		}
		if len(s.Applied) != 0 {
			t.Fatal("a stop held for a turn that never started was sent")
		}
	})

	t.Run("a turn that ends first takes the steer as its next message", func(t *testing.T) {
		e, s := bench(t, true)
		ctx := contextFor(t)
		if _, err := e.Apply(ctx, agent.Operation{ID: "turn", Kind: agent.Message, Text: "fix the tests"}); err != nil {
			t.Fatal(err)
		}
		applied(t, s)
		if _, err := e.Apply(ctx, agent.Operation{ID: "next", Kind: agent.Message, Text: "you have all the code"}); err != nil {
			t.Fatal(err)
		}
		if _, err := e.DeliverQueued(ctx, "next", DeliverSteer); err != nil {
			t.Fatal(err)
		}
		s.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
		if op := applied(t, s); op.Kind != agent.Message || op.ID != "next" || op.HeldSteer != "" {
			t.Fatalf("the held steer after its turn ended: %+v", op)
		}
	})

	t.Run("the provider says it has no turn", func(t *testing.T) {
		// The engine read turn_started, the provider already read its end:
		// the provider's word holds it the same way.
		e, s := bench(t, true)
		ctx := contextFor(t)
		if _, err := e.Apply(ctx, agent.Operation{ID: "turn", Kind: agent.Message, Text: "fix the tests"}); err != nil {
			t.Fatal(err)
		}
		applied(t, s)
		turnStarted(t, e, s)
		if _, err := e.Apply(ctx, agent.Operation{ID: "next", Kind: agent.Message, Text: "you have all the code"}); err != nil {
			t.Fatal(err)
		}
		released := make(chan struct{})
		close(released)
		s.Hold(agent.Steer, released, fmt.Errorf("the provider's turn just ended: %w", agent.ErrNoTurn))
		if _, err := e.DeliverQueued(ctx, "next", DeliverSteer); err != nil {
			t.Fatalf("the provider's no-turn was shown as a failure: %v", err)
		}
		if q := e.Snapshot().QueuedMessages; len(q) != 1 || q[0].OperationID != "next" {
			t.Fatalf("the held steer is not queued: %+v", q)
		}
		s.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
		if op := applied(t, s); op.Kind != agent.Message || op.ID != "next" {
			t.Fatalf("the held steer after its turn ended: %+v", op)
		}
	})
}
