package rotation

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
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

func TestTaskSessionReattachment(t *testing.T) {
	base, _, _ := fixture(t, nil)
	adapter := base.(*session).adapter
	policy := func(mode string, epoch uint64) *TaskPolicy {
		return &TaskPolicy{Mode: func() (string, uint64) { return mode, epoch }, Select: func(op agent.Operation, _ []string) (string, error) { return op.Text, nil }, Ready: always, Limit: 2}
	}
	open := func(id string, saved json.RawMessage, p *TaskPolicy) (*session, *agenttest.Adapter) {
		native := &agenttest.Adapter{Durable: json.RawMessage(`{"host":"test"}`)}
		a := adapter
		a.Tasks = p
		a.Native = native
		o := agent.Open{ID: id, Profile: "a", Resume: "original"}
		if saved != nil {
			o.Resume = ""
			o.Host = &agent.Hosting{Attach: &agent.Attachment{State: saved, Reference: "native-reference"}}
		}
		raw, err := a.Open(t.Context(), o)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { raw.Close() })
		return raw.(*session), native
	}
	send := func(s *session, name string) {
		if _, err := s.Apply(t.Context(), agent.Operation{ID: name, Kind: agent.Message, Text: name}); err != nil {
			t.Fatal(err)
		}
	}
	p := policy("sessions", 7)
	first, _ := open("stable", nil, p)
	send(first, "parser")
	named := first.DurableState()
	send(first, "colors")
	saved := first.DurableState()
	var disabled durable
	first.adapter.Tasks = policy("off", 8)
	if err := json.Unmarshal(first.DurableState(), &disabled); err != nil || disabled.Tasks != nil {
		t.Fatal("off retained task references in a new attachment")
	}
	again, native := open("stable", saved, p)
	send(again, "parser")
	if native.Session.Open.Resume != "original" {
		t.Fatal("lost parked task on restart")
	}
	if again.tasks.refs["colors"] != "native-reference" {
		t.Fatal("lost active task on restart")
	}
	if initial, _ := open("stable", named, p); initial.tasks.active != "parser" {
		t.Fatal("first task was not persisted")
	}
	for _, c := range []struct {
		id string
		p  *TaskPolicy
	}{
		{"different", p}, {"stable", policy("off", 7)}, {"stable", policy("sessions", 8)}, {"stable", nil},
	} {
		s, _ := open(c.id, saved, c.p)
		if s.tasks.active != "" || len(s.tasks.refs) > 0 {
			t.Fatal("restored outside the original execution or setting")
		}
	}
}
