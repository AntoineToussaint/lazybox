package agenttest

import (
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

// A test may send turn_ended as soon as it receives Applied. Rendezvous
// on both channels so the order is observable without relying on scheduling.
func TestTurnStartsBeforeApplied(t *testing.T) {
	s := &Session{reportsTurns: true, Events: make(chan agent.Event), Applied: make(chan agent.Operation)}
	done := make(chan error, 1)
	go func() {
		_, err := s.Apply(t.Context(), agent.Operation{ID: "question", Kind: agent.Message})
		done <- err
	}()
	select {
	case ev := <-s.Events:
		if ev.Type != "turn_started" {
			t.Errorf("first event = %s", ev.Type)
		}
		<-s.Applied
	case <-s.Applied:
		<-s.Events
		t.Error("a test could end the turn before it started")
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
