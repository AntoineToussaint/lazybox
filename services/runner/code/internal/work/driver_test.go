package work

import (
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
