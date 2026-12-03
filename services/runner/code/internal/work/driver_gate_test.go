package work

import (
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/process"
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
	if _, same, err := st.AddFix(s.ID, actor, "fix", "", s.Task(task)); err != nil || same != fix {
		t.Fatalf("replaying repair: %s %v", same, err)
	}
	if _, _, err := st.AddFix(s.ID, actor, "duplicate", "", s.Task(task)); err == nil {
		t.Fatal("created two repairs of the same source")
	}
	s, second, err := st.AddFix(s.ID, actor, "fix2", "", s.Task(fix))
	if err != nil {
		t.Fatal(err)
	}
	if s.retryRoot(second) != task {
		t.Fatal("nested fix acquired another retry budget")
	}
}

func TestDriverCannotSkipHumanExit(t *testing.T) {
	pin, err := PinProcess(process.Resolve(nil, nil, process.Options{Preset: process.IssueToPR}), "")
	if err != nil {
		t.Fatal(err)
	}
	s := &State{Process: pin, Phase: "understand", Plans: []*Plan{{}}}
	if _, err := s.NextPhase(Action{Do: process.Action{EnterPhase: "deliver"}}); err == nil {
		t.Fatal("skipped the plan's human contract gate")
	}
	if phase, err := s.NextPhase(Action{Do: process.Action{EnterPhase: "plan"}}); err != nil || phase != "plan" {
		t.Fatal(phase, err)
	}
}

func TestRepeatedFailingHeadReservesOneCIRepair(t *testing.T) {
	st := newStore(t, t.TempDir())
	pin, err := PinProcess(process.Resolve(nil, nil, process.Options{Preset: process.IssueToPR}), "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := st.CreateMission(Human, "", MissionPayload{Title: "CI repair"}, pin, nil)
	if err != nil {
		t.Fatal(err)
	}
	actor := Actor{Kind: ActorRule, Role: pin.Preset}
	_, task, err := st.AddTask(s.ID, Human, "", "", "Build", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	for retries := 2; retries >= 0; retries-- {
		var attempt string
		s, attempt, err = st.Assign(s.ID, task, Human, "", AttemptPayload{Conversation: task, Workspace: "ws"})
		if err != nil {
			t.Fatal(err)
		}
		pub := Publication{Task: task, Attempt: attempt, Repository: "team/api", Number: 1, Head: task, Workspace: "ws", Ref: "pr:1"}
		_, _, err = st.Append(s.ID, Draft{Type: PullPublished, Subject: TaskSubject(task), Actor: actor, Payload: pub})
		if err != nil {
			t.Fatal(err)
		}
		for _, detail := range []string{"unit", "unit, lint"} {
			if err := st.ObservePullRequest("ws", Evidence{Repository: pub.Repository, Head: pub.Head, Number: pub.Number, Outcome: OutcomeFail, State: "open", Detail: detail}); err != nil {
				t.Fatal(err)
			}
		}
		s, err = st.Mission(s.ID)
		if err != nil {
			t.Fatal(err)
		}
		var failed, fixes, escalations int
		for _, e := range s.Events {
			if e.Type == CheckFailed && e.Subject == TaskSubject(task) {
				failed++
			}
		}
		for _, e := range s.PendingActions {
			a, _ := decode[Action](e)
			if a.Task != task {
				continue
			}
			if a.Do.CreateTask == "fix" {
				fixes++
			}
			if a.Do.Escalate != "" {
				escalations++
			}
		}
		if failed != 2 || fixes+escalations != 1 || (retries == 0) != (escalations == 1) || s.RetriesLeft(task) != max(0, retries-1) {
			t.Fatalf("budget %d: %d observations, %d repairs, %d escalations, %d retries left", retries, failed, fixes, escalations, s.RetriesLeft(task))
		}
		if retries > 0 {
			_, task, err = st.AddFix(s.ID, actor, "", "", s.Task(task))
			if err != nil {
				t.Fatal(err)
			}
		}
	}
}
