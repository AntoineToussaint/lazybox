package work

import "testing"

func TestMissionPRNeedsCurrentHeadAndLatestRepair(t *testing.T) {
	task := &Task{ID: "parser"}
	state := &State{Tasks: []*Task{task}, tasks: map[string]*Task{task.ID: task}}
	state.Publication = Publication{Task: task.ID, Head: "c1", ObservedHead: "c0", Outcome: OutcomePass}
	if state.CanAccept(task.ID) {
		t.Fatal("accepted CI from previous head")
	}
	state.Publication.ObservedHead = "c1"
	if !state.CanAccept(task.ID) {
		t.Fatal("current green head should qualify")
	}
	state.Publication.Outcome = OutcomePending
	if state.CanAccept(task.ID) {
		t.Fatal("pending checks qualified")
	}
	repair := &Task{ID: "repair", RetryRoot: task.ID}
	state.Tasks = append(state.Tasks, repair)
	state.tasks[repair.ID] = repair
	state.Publication.Outcome = OutcomePass
	if state.CanAccept(task.ID) || state.LatestRepair(task.ID) != repair {
		t.Fatal("late CI from superseded candidate qualified")
	}
}
