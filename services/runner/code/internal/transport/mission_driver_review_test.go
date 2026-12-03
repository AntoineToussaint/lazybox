package transport

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/process"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/reviews"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/work"
)

func TestReviewedTeamRunsIndependentRoles(t *testing.T) {
	f := newReviewFixture(t)
	user := process.Parse(process.LayerUser, "test", []byte(`version: 1
roles:
  verifier: {instructions: {text: Verify the worker changes}}
  reviewer: {instructions: {text: Review the verified candidate}}
`))
	pin, err := work.PinProcess(process.Resolve(user, nil, process.Options{Preset: process.ReviewedTeam, Runnable: true}), "")
	if err != nil {
		t.Fatal(err)
	}
	b := f.bench
	s, err := b.Work.CreateMission(work.Human, "", work.MissionPayload{Title: "Deliver parser", Workspace: f.mine.Id}, pin, b.DriverCeiling(pin))
	if err != nil {
		t.Fatal(err)
	}
	_, task, err := b.Work.AddTask(s.ID, work.Human, "", "", "Implement parser", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = b.Work.Assign(s.ID, task, work.Human, "", work.AttemptPayload{Conversation: f.conversation.ID, Execution: f.conversation.ID, Workspace: f.mine.Id})
	if err != nil {
		t.Fatal(err)
	}
	zero := 0
	_, err = b.Work.Record(work.Origin{Conversation: f.conversation.ID}, work.Actor{Kind: work.ActorLazybox}, work.Evidence{Ref: "run:fixture/passed", Kind: work.EvidenceRun, ExitCode: &zero, Outcome: work.OutcomePass})
	if err != nil {
		t.Fatal(err)
	}
	b.StartMissionDriver()
	_, err = b.Work.Report(s.ID, task, work.Human, "", "Implemented handler")
	if err != nil {
		t.Fatal(err)
	}
	waitState := func(predicate func(*work.State) bool) *work.State {
		t.Helper()
		deadline := time.Now().Add(7 * time.Second)
		for {
			state, err := b.Work.Mission(s.ID)
			if err != nil {
				t.Fatal(err)
			}
			if len(state.Escalations) > 0 {
				t.Fatal(state.Escalations)
			}
			if predicate(state) {
				return state
			}
			if time.Now().After(deadline) {
				t.Fatalf("driver stalled: %+v; verdict %+v", state.PendingActions, state.Task(task).Verdict)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	waitState(func(state *work.State) bool { return state.Task(task).CheckingConversation() != "" })
	verifier := f.codex.Session
	<-verifier.Applied
	call := verifier.Open.Tools
	raw, err := call(timeout(t), "lazybox_command", json.RawMessage(`{"action":"verify","name":"new handler","member":"api","expected":"handler.go exists","argv":["test","-f","handler.go"]}`))
	if err != nil {
		t.Fatal(err)
	}
	var check reviews.VerificationCheck
	if err = json.Unmarshal([]byte(raw), &check); err != nil || len(check.Runs) != 1 {
		t.Fatal(raw, err)
	}
	for _, id := range []string{check.Runs[0].BaseCommand, check.Runs[0].CandidateCommand} {
		args, _ := json.Marshal(map[string]string{"action": "wait", "id": id})
		if _, err = call(timeout(t), "lazybox_command", args); err != nil {
			t.Fatal(err)
		}
	}
	verifier.Events <- agent.Event{Type: "message_delta", Text: "Review coverage: confirmed the new handler."}
	verifier.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
	waitState(func(state *work.State) bool {
		task := state.Task(task)
		return task.Verdict.Role == "verifier" && task.CheckingConversation() != "" && len(state.PendingActions) == 0
	})
	reviewer := f.codex.Session
	if reviewer == verifier {
		t.Fatal("reviewer reused verifier context")
	}
	<-reviewer.Applied
	reviewer.Events <- agent.Event{Type: "message_delta", Text: "Review coverage: inspected handler.go. No findings."}
	reviewer.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
	state := waitState(func(state *work.State) bool { g, ok := state.Task(task).OpenGate(); return ok && g.Gate == "accepted" })
	if v := state.Task(task).Verdict; v.Role != "reviewer" || v.Ref == "" || v.Verdict != "pass" {
		t.Fatal(v)
	}
}
