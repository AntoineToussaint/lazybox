package rotation

import (
	"context"
	"errors"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

func TestTaskSessionFailureNeverDeliversToPreviousWriter(t *testing.T) {
	raw, a, _ := fixture(t, nil)
	s := raw.(*session)
	old := <-a.opened
	ready := false
	s.adapter.Tasks = &TaskPolicy{Mode: func() (string, uint64) { return "sessions", 1 }, Select: func(op agent.Operation, _ []string) (string, error) { return op.Text, nil }, Ready: func() bool { return ready }, Limit: 2}
	send := func(text string) error {
		_, err := s.Apply(t.Context(), agent.Operation{Kind: agent.Message, ID: text, Text: text})
		return err
	}
	if err := send("first"); err != nil {
		t.Fatal(err)
	}
	applied(t, old)
	if err := send("other"); !errors.Is(err, agent.ErrRejected) {
		t.Fatal("switched while busy")
	}
	ready = true
	if _, err := s.Apply(t.Context(), agent.Operation{Kind: agent.Message, ID: "held", Text: "other", TaskSwitchBlocked: true}); !errors.Is(err, agent.ErrRejected) {
		t.Fatal("switched with an unresolved interaction")
	}
	s.adapter.Native = adapterFunc(func(context.Context, agent.Open) (agent.Session, error) { return nil, errors.New("unavailable") })
	if err := send("other"); !errors.Is(err, agent.ErrRejected) {
		t.Fatal("expected startup refusal")
	}
	if old.closed.Load() || len(old.Applied) != 0 {
		t.Fatal("lost writer or sent a message to the wrong task")
	}
	if err := send("first"); err != nil {
		t.Fatal(err)
	}
	applied(t, old)
}

func TestTaskSessionFailedSpawn(t *testing.T) {
	s := &session{}
	s.trackSpawn(agent.Event{Data: []byte(`{"type":"tool_call","id":"one","name":"Agent","input":{"description":"investigate"}}`)})
	if len(s.spawns) != 1 {
		t.Fatal("spawn missing")
	}
	s.trackSpawn(agent.Event{Data: []byte(`{"type":"tool_call","id":"one","status":"failed"}`)})
	if len(s.spawns) != 0 {
		t.Fatal("failed spawn still blocks switching")
	}
}
