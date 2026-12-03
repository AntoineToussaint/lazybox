package work

import (
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/process"
	"testing"
)

func TestDriverHumanGateAndRetryRoot(t *testing.T) {
	st := newStore(t, t.TempDir())
	f := process.Parse(process.LayerUser, "test", []byte(`version: 1
phases:
  - {id: review, exit: reviewed}
  - {id: build, exit: reported}
  - {id: merge, exit: merged}
rules:
  - {on: mission.created, do: {request_gate: reviewed}}
  - {on: gate.passed, do: enter_next_phase}
`))
	p, err := PinProcess(process.Resolve(f, nil, process.Options{Runnable: true}), "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := st.CreateMission(Human, "", MissionPayload{Title: "Ship"}, p, nil)
	if err != nil {
		t.Fatal(err)
	}
	actor := Actor{Kind: ActorRule, Role: p.Preset}
	if len(s.PendingActions) != 1 {
		t.Fatalf("missing gate request: %+v", s.PendingActions)
	}
	intent := s.PendingActions[0]
	s, _, err = st.Append(s.ID, Draft{Subject: MissionSubject, Type: GateRequested, Actor: actor, CausedBy: intent.ID, Payload: GatePayload{Gate: "reviewed"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = st.Decide(s.ID, "", actor, "", true, ""); err == nil {
		t.Fatal("rule passed human gate")
	}
	advance := Action{Key: "test", Rule: 1, Do: process.Action{EnterNextPhase: true}}
	if _, err = s.NextPhase(advance); err == nil {
		t.Fatal("advanced before approval")
	}
	s, err = st.Decide(s.ID, "", Human, "", true, "")
	if err != nil {
		t.Fatal(err)
	}
	if phase, err := s.NextPhase(advance); err != nil || phase != "build" {
		t.Fatal(phase, err)
	}
	s, task, err := st.AddTask(s.ID, Human, "", "", "Implement", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	s, fix, err := st.AddFix(s.ID, actor, "fix", "", s.Task(task))
	if err != nil {
		t.Fatal(err)
	}
	s, second, err := st.AddFix(s.ID, actor, "fix2", "", s.Task(fix))
	if err != nil {
		t.Fatal(err)
	}
	if s.retryRoot(second) != task {
		t.Fatal("nested fix acquired another retry budget")
	}
}
