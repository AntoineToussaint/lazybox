package work

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/process"
)

func TestDecideRecordedReports(t *testing.T) {
	events := readLog(t, "testdata/missions/observed-run.jsonl")
	e := events[10]
	s, err := Fold(events[:11])
	if err != nil {
		t.Fatal(err)
	}
	p := process.Resolve(nil, nil, process.Options{}).Process
	want := []Action{{Key: e.ID + "/0/0", Rule: 0, Task: "t_parse", Do: process.Action{RequestGate: "reviewed"}}}
	if got := Decide(s, e, p); !reflect.DeepEqual(got, want) {
		t.Fatalf("actions: %+v", got)
	}
	p.Rules[0].If = "task.evidence.exists(e, e.kind == 'run' && e.exit == 0)"
	if got := Decide(s, e, p); !reflect.DeepEqual(got, want) {
		t.Fatalf("observed run: %+v", got)
	}
	p.Rules[0].If = "task.missing"
	if got := Decide(s, e, p); len(got) != 1 || got[0].Error == "" {
		t.Fatalf("expected a persisted evaluation failure: %+v", got)
	}
	p.Rules[0].Limit = 1
	s.RuleCounts = map[ruleSubject]int{{0, e.Subject}: 1}
	if got := Decide(s, e, p); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestScheduledStallAndTimer(t *testing.T) {
	s, err := Fold(readLog(t, "testdata/missions/observed-run.jsonl")[:10])
	if err != nil {
		t.Fatal(err)
	}
	p := &process.Process{}
	p.Roles.Set("observer", &process.Role{Triggers: []process.Trigger{{On: process.StringList{"stall"}, After: process.Duration(time.Minute), Mode: "manual"}, {On: process.StringList{"timer"}, Every: process.Duration(time.Hour)}}})
	s.Process.Snapshot = p
	at := s.Task("t_parse").Current()
	at.Role = "worker"
	if got := s.Scheduled(s.Updated.Add(time.Minute)); len(got) != 0 {
		t.Fatal("another role's stall fired for a worker", got)
	}
	at.Role = "observer"
	if got := s.Scheduled(s.Updated.Add(59 * time.Second)); len(got) != 0 {
		t.Fatal(got)
	}
	due := s.Scheduled(s.Created.Add(time.Hour))
	if len(due) != 2 || due[0].CausedBy != s.Events[9].ID || due[0].Payload.(Action).Do.Escalate == "" || due[1].Payload.(Action).Do.Wake != "observer" {
		t.Fatal(due)
	}
	for _, d := range due {
		s.idem[d.Idempotency] = 0
	}
	if got := s.Scheduled(s.Created.Add(time.Hour + time.Minute)); len(got) != 0 {
		t.Fatal("duplicate deadline", got)
	}
	if got := s.Scheduled(s.Created.Add(2 * time.Hour)); len(got) != 1 {
		t.Fatal("next timer", got)
	}
	s.MissionGate = "contract"
	if got := s.Scheduled(s.Created.Add(3 * time.Hour)); len(got) != 0 {
		t.Fatal("human gate", got)
	}
}

func TestIncompleteIssueVerification(t *testing.T) {
	events := readLog(t, "testdata/missions/observed-run.jsonl")
	p := process.Resolve(nil, nil, process.Options{Preset: process.IssueToPR}).Process
	for _, tc := range []struct {
		name     string
		reported bool
		event    string
		used     int
		pending  bool
		want     string
	}{
		{"still building", false, DeliveryAssessed, 0, false, ""},
		{"report after partial checks", true, TaskReported, 0, false, "fix"},
		{"partial evidence after report", true, DeliveryAssessed, 0, false, "fix"},
		{"last retry already queued", true, DeliveryAssessed, 2, true, ""},
		{"budget spent", true, DeliveryAssessed, 2, false, "escalation"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := 10
			if tc.reported {
				n++
			}
			s, err := Fold(events[:n])
			if err != nil {
				t.Fatal(err)
			}
			task := s.Task("t_parse")
			s.Phase, s.Process.Snapshot = "verify", p
			s.Retries = map[string]int{task.ID: tc.used}
			task.Delivery = Assessment{Task: task.ID, Attempt: task.Current().ID, Verdict: "incomplete"}
			e := Event{ID: "assessment", Subject: TaskSubject(task.ID), Type: tc.event}
			if tc.pending {
				s.PendingActions = []Event{{Subject: e.Subject, Payload: []byte(`{"task":"t_parse","do":{"create_task":"fix"}}`)}}
			}
			var got string
			for _, action := range Decide(s, e, p) {
				switch {
				case action.Error != "":
					t.Fatal(action.Error)
				case action.Do.CreateTask != "":
					got += action.Do.CreateTask
				case action.Do.Escalate != "":
					got += "escalation"
				}
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestIssueReviewEscalatesOnTerminalVerdict(t *testing.T) {
	s, err := Fold(readLog(t, "testdata/missions/observed-run.jsonl")[:10])
	if err != nil {
		t.Fatal(err)
	}
	p := process.Resolve(nil, nil, process.Options{Preset: process.IssueToPR}).Process
	s.Phase, s.Process.Snapshot = "review", p
	for _, role := range []string{"critic", "reviewer"} {
		for _, verdict := range []string{OutcomeFail, OutcomeUnknown} {
			payload, err := json.Marshal(Assessment{Task: "t_parse", Role: role, Verdict: verdict})
			if err != nil {
				t.Fatal(err)
			}
			actions := Decide(s, Event{ID: "terminal-verdict", Type: VerdictRecorded, Subject: TaskSubject("t_parse"), Payload: payload}, p)
			if len(actions) != 1 || actions[0].Do.Escalate == "" {
				t.Fatalf("%s %s: %+v", role, verdict, actions)
			}
		}
	}
}
