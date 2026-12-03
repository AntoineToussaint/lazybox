package work

import (
	"reflect"
	"testing"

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
