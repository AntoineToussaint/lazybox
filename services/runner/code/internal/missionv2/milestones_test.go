package missionv2

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

func TestPlanMilestonesAtScale(t *testing.T) {
	for _, size := range []int{1, 25, 100, 256, 257} {
		p := planFixture(t)
		base := p.Tasks[0]
		p.Tasks = nil
		for i := 0; i < size; i++ {
			task := base
			task.ID = fmt.Sprintf("task-%d", i)
			task.Milestone = fmt.Sprintf("Release %d", i/10)
			task.DoneWhen = []Criterion{{ID: fmt.Sprintf("pass-%d", i), Text: "Confirm", Signoff: "person"}}
			task.DependsOn = []string{}
			if i > 0 {
				task.DependsOn = []string{p.Tasks[i-1].ID}
			}
			p.Tasks = append(p.Tasks, task)
		}
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		plan, err := ParsePlan(string(raw))
		if size > 256 {
			if err == nil {
				t.Fatal("oversized plan")
			}
			continue
		}
		if err != nil || plan.Tasks[size-1].Milestone != p.Tasks[size-1].Milestone {
			t.Fatal(size, err)
		}
		if err := plan.Activate([]string{"api"}, false); err != nil {
			t.Fatal(size, err)
		}
		if size > 1 {
			plan.Tasks[size-1].DependsOn = []string{}
			if plan.Activate([]string{"api"}, false) == nil {
				t.Fatal("unordered writer accepted")
			}
		}
	}
}

func TestPlanRepairHoldReplay(t *testing.T) {
	st := State{Candidate: &Candidate{Status: "ready"}}
	fold(&st, Event{Type: "check.result", Check: &CheckRun{Status: "failed"}, Repair: &Repair{Criterion: "proof"}, Held: true, Note: "review failed check"})
	if !st.Held || st.RecoveryDetail == "" || st.Candidate.Status != "repair-required" {
		t.Fatal(st)
	}
	fold(&st, Event{Type: "mission.control"})
	if st.Held || st.RecoveryDetail != "" {
		t.Fatal(st)
	}
}

// Advance one simulated day, replaying the event history every hour while a
// wake is outstanding. A restart must never cause a second decision.
func TestClockDayOfBoardReceipts(t *testing.T) {
	body, err := json.Marshal(planFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	_, policy, err := ParsePolicy(DefaultPolicy)
	if err != nil {
		t.Fatal(err)
	}
	init := func() State {
		return State{Status: "approved", Approved: &Pin{Content: string(body), Digest: "plan"}, Mission: Mission{Head: "head", Creation: Creation{Supervised: true}, PolicyPin: policy}}
	}
	st := init()
	var history []Event
	now := time.Unix(1800000000, 0)
	record := func(e Event) {
		e.At = now
		e.Sequence = st.Generation + 1
		history = append(history, e)
		fold(&st, e)
	}
	for i := 1; i <= 240; i++ {
		now = now.Add(6 * time.Minute)
		seq := st.Generation + 1
		record(Event{Type: "board.posted", Actor: "owner", Post: &Post{Sequence: seq, Actor: "owner", Recipient: "coordinator", Text: "Review evidence"}})
		tick, ok := st.DecideTick(now, seq, true, "")
		if !ok || tick.Action != "wake" || tick.BoardThrough != seq {
			t.Fatal(i, tick)
		}
		record(Event{Type: "tick.decided", Tick: &tick})
		if i%10 == 0 {
			st = init()
			for _, e := range history {
				fold(&st, e)
			}
			if _, ok = st.DecideTick(now.Add(time.Minute), seq, true, ""); ok {
				t.Fatal("duplicated pending wake", i)
			}
		}
		result := tick
		result.Outcome = "acknowledged"
		record(Event{Type: "tick.result", Tick: &result})
		if st.BoardDelivery(seq, st.Head) != "acknowledged" || len(st.BoardReceipts) != i {
			t.Fatal(i, st.BoardCursor)
		}
	}
}
