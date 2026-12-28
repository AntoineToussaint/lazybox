package missionv2

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func planFixture(t *testing.T) *Plan {
	t.Helper()
	b, err := os.ReadFile("../runner/artifacts/templates/mission-plan.json")
	if err != nil {
		t.Fatal(err)
	}
	p, err := ParsePlan(string(b))
	if err != nil {
		t.Fatal(err)
	}
	return p
}
func TestPlanActivationRequiresOrderedWritersAndIndependentMissionChecks(t *testing.T) {
	for _, tc := range []struct {
		name  string
		edit  func(*Plan)
		valid bool
	}{
		{"valid", func(*Plan) {}, true},
		{"review-disabled", func(p *Plan) { p.DoneWhen[0].Signoff = "reviewer" }, false},
		{"mission-check-missing", func(p *Plan) { p.DoneWhen[0].Check = nil }, false},
		{"task-reviewer", func(p *Plan) { p.Tasks[0].DoneWhen[0].Signoff = "reviewer" }, false},
		{"missing-member", func(p *Plan) { p.Tasks[0].Members = []string{"foreign"} }, false},
		{"parallel", func(p *Plan) { t2 := p.Tasks[0]; t2.ID = "second"; p.Tasks = append(p.Tasks, t2) }, false},
		{"ordered", func(p *Plan) {
			t2 := p.Tasks[0]
			t2.ID = "second"
			t2.DependsOn = []string{"search"}
			p.Tasks = append(p.Tasks, t2)
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := planFixture(t)
			tc.edit(p)
			err := p.Activate([]string{"api"}, false)
			if (err == nil) != tc.valid {
				t.Fatal(err)
			}
		})
	}
	p := planFixture(t)
	p.Tasks[0].DependsOn = []string{"search"}
	b, _ := json.Marshal(p)
	if _, err := ParsePlan(string(b)); err == nil {
		t.Fatal("cycle accepted")
	}
}
func TestStoreRecoversOriginalOutcomeAndDropsTornDecision(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	members := []Member{{"api", "repo", "base"}}
	calls := 0
	before := func() error { calls++; return nil }
	baseline := func() ([]Member, error) { return members, nil }
	req := Creation{Title: "One", SpendCap: 500000}
	m, err := s.Create("create", req, baseline, before)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatal(calls)
	}
	// Concurrent reserves cannot both commit the same last fraction of budget.
	var wg sync.WaitGroup
	admitted := make(chan bool, 4)
	for _, op := range []string{"a", "b", "c", "d"} {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := s.Reserve(m.ID, m.Head, op, op, 0); admitted <- err == nil }()
	}
	wg.Wait()
	close(admitted)
	count := 0
	for ok := range admitted {
		if ok {
			count++
		}
	}
	if count != 2 {
		t.Fatal(count)
	}
	stream, err := s.stream(m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = stream.compact(); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(dir, "missions-v2", m.ID+".jsonl"), os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.WriteString(`{"type":"plan.approved"`); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	recovered, err := s.Get(m.ID)
	if err != nil || recovered.Generation != 3 || s.ActorMission(m.Head) != m.ID {
		t.Fatal(recovered, err)
	}
	prior, err := s.Create("create", req, baseline, before)
	if err != nil || prior.Generation != 1 || prior.Head != m.Head || calls != 1 {
		t.Fatal(prior, err)
	}
	req.Title = "different"
	if _, err = s.Create("create", req, baseline, before); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	var operation string
	for _, r := range recovered.Reservations {
		operation = r.Operation
		break
	}
	unlock, ok := s.Admission(m.ID, m.Head, operation, 0)
	if !ok {
		t.Fatal("missing reservation")
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = s.Change(m.ID, "owner", "hold", true, func(State) (Event, error) { return Event{Type: "mission.control", Held: true, Cap: 500000}, nil })
	}()
	select {
	case <-done:
		t.Fatal("hold raced past paid admission")
	case <-time.After(10 * time.Millisecond):
	}
	unlock()
	<-done
	if _, ok = s.Admission(m.ID, m.Head, operation, 0); ok {
		t.Fatal("held turn admitted")
	}
}
func TestTransitiveInputsAndStaleDescendantCannotEnterCandidate(t *testing.T) {
	p := planFixture(t)
	second := p.Tasks[0]
	second.ID = "docs"
	second.Members = []string{"docs"}
	second.DependsOn = []string{"search"}
	second.DoneWhen = []Criterion{{ID: "documented", Text: "Documented", Signoff: "person"}}
	third := second
	third.ID = "release"
	third.Members = []string{"api", "docs"}
	third.DependsOn = []string{"docs"}
	third.DoneWhen = []Criterion{{ID: "tagged", Text: "Tagged", Signoff: "person"}}
	p.Tasks = append(p.Tasks, second, third)
	b, _ := json.Marshal(p)
	_, policy, _ := ParsePolicy(DefaultPolicy)
	st := State{Status: "approved", Approved: &Pin{Content: string(b), Digest: "p"}, Mission: Mission{PolicyPin: policy, Baseline: []Member{{"api", "same", "a"}, {"docs", "same", "d"}, {"other", "else", "o"}}}}
	for _, task := range p.Tasks {
		a, err := st.NewAttempt(task.ID)
		if err != nil {
			t.Fatal(err)
		}
		foldAttempt(&st, Event{Type: "task.reserved", Attempt: &a})
		if task.ID == "release" && (a.Inputs[0].Commit != "search-api" || a.Inputs[1].Commit != "docs-docs") {
			t.Fatal(a.Inputs)
		}
		a.Status = "done"
		a.Outputs = slices.Clone(a.Inputs)
		for i := range a.Outputs {
			a.Outputs[i].Commit = task.ID + "-" + a.Outputs[i].Key
		}
		foldAttempt(&st, Event{Type: "task.done", Attempt: &a})
	}
	c, err := st.NewCandidate()
	if err != nil || c.Members[0].Commit != "release-api" || c.Members[1].Commit != "release-docs" || c.Members[2].Commit != "o" {
		t.Fatal(c, err)
	}
	a, err := st.NewAttempt("search")
	if err != nil {
		t.Fatal(err)
	}
	foldAttempt(&st, Event{Type: "task.reserved", Attempt: &a})
	if st.CurrentAttempt("release").Status != "stale" || st.CurrentAttempt("docs").Status != "stale" {
		t.Fatal(st.Attempts)
	}
	if _, err := st.NewCandidate(); err == nil {
		t.Fatal("accepted stale output")
	}
}

func TestClockPicksOneIntentAcrossDowntimeAndReplaysUnknown(t *testing.T) {
	p := planFixture(t)
	body, _ := json.Marshal(p)
	_, policy, _ := ParsePolicy(DefaultPolicy)
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	st := State{Generation: 12, Status: "approved", Approved: &Pin{Content: string(body), Digest: "p"}, Progress: 11,
		Mission: Mission{Head: "head", Creation: Creation{Supervised: true}, PolicyPin: policy}}
	st.Board = []Post{{Sequence: 7, Actor: "worker", Recipient: "coordinator", Text: "first"}}
	tick, ok := st.DecideTick(now, 4, true, "")
	if !ok || tick.Action != "wake" || tick.BoardThrough != 7 {
		t.Fatal(tick)
	}
	fold(&st, Event{Type: "tick.decided", Sequence: 13, At: now, Tick: &tick})
	if _, ok := st.DecideTick(now.Add(time.Hour), 5, true, ""); ok {
		t.Fatal("second intent while delivery is unknown")
	}
	tick.Outcome = "delivery-unknown"
	tick.ExistingReceipt = true
	fold(&st, Event{Type: "tick.result", Sequence: 14, At: now, Tick: &tick})
	if st.UnknownWakes != 1 || st.RecoveredReceipts != 1 || st.BoardCursor != 7 {
		t.Fatal(st.Tick, st.BoardCursor)
	}
	if !st.Held {
		t.Fatal("uncertain delivery must hold the mission")
	}
	fold(&st, Event{Type: "mission.control", Actor: "owner", Sequence: 15, At: now.Add(time.Minute), Held: false})
	st.Attempts = []Attempt{{ID: "a", Task: p.Tasks[0].ID, Plan: "p", Status: "done"}}
	tick, ok = st.DecideTick(now.Add(24*time.Hour), 5, false, "auth_required")
	if !ok || tick.Action != "escalate" || tick.SlotsElapsed != 8640 {
		t.Fatal(tick)
	}
	tick, ok = st.DecideTick(now.Add(24*time.Hour), 5, false, "")
	if !ok || tick.Action != "evaluate" {
		t.Fatal("completion should not wait for idle grace", tick)
	}
}

// A person's decision is taken on a view of the mission. Delivery receipts,
// spend settlement and ticks keep arriving while they read it; only a change
// to what they decide on may refuse their click (the planned-mission-flow
// gate failed with "mission changed" when a receipt landed first).
func TestDecisionStaysCurrentAcrossBookkeeping(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	baseline := func() ([]Member, error) { return []Member{{"api", "repo", "base"}}, nil }
	m, err := s.Create("create", Creation{Title: "One", SpendCap: 500000}, baseline, func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	control := func(key string, held bool) State {
		t.Helper()
		st, err := s.Change(m.ID, "owner", key, held, func(State) (Event, error) {
			return Event{Type: "mission.control", Held: held, Cap: m.SpendCap}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	viewed := control("cap", false).Generation
	if _, err = s.Reserve(m.ID, m.Head, "turn", "turn", 0); err != nil {
		t.Fatal(err)
	}
	after, err := s.Get(m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Generation == viewed || !after.Current(viewed) {
		t.Fatalf("a spend reservation made the view at %d stale (now %d, decided %d)", viewed, after.Generation, after.Decided)
	}
	resumed := control("hold", true)
	if resumed.Current(viewed) {
		t.Fatal("a view from before the owner held the mission still counts as current")
	}
	if !resumed.Current(resumed.Generation) || resumed.Current(resumed.Generation+1) {
		t.Fatal("only views up to the latest generation are current")
	}
}

// A damaged log is set aside: the Runner still opens, the other missions
// still load, and the damaged mission's executions stay mission actors.
func TestUnreadableMissionIsSetAsideNotFatal(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	baseline := func() ([]Member, error) { return []Member{{"api", "repo", "base"}}, nil }
	good, err := s.Create("good", Creation{Title: "Good", SpendCap: 500000}, baseline, func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	bad, err := s.Create("bad", Creation{Title: "Bad", SpendCap: 500000}, baseline, func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	log, err := os.OpenFile(filepath.Join(dir, "missions-v2", bad.ID+".jsonl"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = log.WriteString(`{"sequence":2,"type":"from.a.newer.runner","key":"k","actor":"kernel","requestDigest":"d"}` + "\n"); err != nil {
		t.Fatal(err)
	}
	_ = log.Close()
	s, err = Open(dir)
	if err != nil {
		t.Fatalf("one damaged mission stopped the store: %v", err)
	}
	defer s.Close()
	if all := s.List(); len(all) != 1 || all[0].ID != good.ID {
		t.Fatalf("the readable mission did not load alone: %v", all)
	}
	u, ok := s.Unreadable()[bad.ID]
	if !ok || !strings.Contains(u.Err, "from.a.newer.runner") || !slices.Contains(u.Actors, bad.Head) {
		t.Fatalf("damaged mission not reported with its actors: %+v", s.Unreadable())
	}
	if s.ActorMission(bad.Head) != bad.ID {
		t.Fatal("the damaged mission's head would be admitted as an ordinary conversation")
	}
	if _, err = s.Get(bad.ID); err == nil {
		t.Fatal("a damaged mission can still be driven")
	}
}

// A refusal is only "stuck" when nothing in flight can free the cap; a
// released reservation charges nothing.
func TestStuckAndReleaseOfReservations(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	baseline := func() ([]Member, error) { return []Member{{"api", "repo", "base"}}, nil }
	m, err := s.Create("create", Creation{Title: "One", SpendCap: 600000}, baseline, func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if m.Stuck(0) {
		t.Fatal("a fresh mission is stuck")
	}
	if !m.Stuck(600000) {
		t.Fatal("spend at the cap is not stuck")
	}
	st, err := s.Reserve(m.ID, m.Head, "a", "a", 400000)
	if err == nil {
		t.Fatalf("reserved beyond the cap: %+v", st.Reservations)
	}
	st, err = s.Reserve(m.ID, m.Head, "b", "b", 0)
	if err != nil {
		t.Fatal(err)
	}
	if st.Stuck(400000) {
		t.Fatal("a turn in flight can still settle, so the mission is not stuck")
	}
	if err = s.Release(m.ID, m.Head, "b"); err != nil {
		t.Fatal(err)
	}
	st, err = s.Get(m.ID)
	if err != nil || len(st.Reservations) != 0 || st.Charged != 0 || st.UnpricedCharged != 0 {
		t.Fatalf("release charged or kept the reservation: %+v %v", st, err)
	}
	if !st.Stuck(400000) {
		t.Fatal("with nothing in flight and no room for a turn the mission is stuck")
	}
}

// Rounds are numbered within a cycle and capped at two; delivery starts in
// the approved plan's cycle; an earlier finding stays open when the next
// round produced no review, and closes when a later review dropped it.
func TestCouncilRoundsAndOpenFindings(t *testing.T) {
	blocker := Finding{ID: "f1", Severity: "blocker", Class: "must-fix"}
	plan := func(n uint32, review *Review, responses map[string]Response) Round {
		return Round{Phase: "plan", Cycle: 1, Number: n, Closed: true, Digest: "v", Review: review, Responses: responses}
	}
	rejected := map[string]Response{"f1": {Decision: "rejected", Note: "disagree"}}
	s := State{Proposed: &Pin{Digest: "v"}, Rounds: []Round{plan(1, &Review{Verdict: "request-changes", Findings: []Finding{blocker}}, rejected), plan(2, nil, nil)}}
	if rows := s.ApprovalExceptions(); !slices.Contains(rows, "f1") || !slices.Contains(rows, "missing-review") {
		t.Fatalf("rejected blocker with a missed second review needs no exception: %v", rows)
	}
	s.Rounds[1].Review = &Review{Verdict: "approve"}
	if rows := s.ApprovalExceptions(); slices.Contains(rows, "f1") {
		t.Fatalf("a blocker the next review dropped still needs an exception: %v", rows)
	}
	s.Rounds[0].Responses = map[string]Response{"f1": {Decision: "accepted", Note: "fixed"}}
	s.Rounds = s.Rounds[:1]
	if rows := s.ApprovalExceptions(); slices.Contains(rows, "f1") {
		t.Fatalf("an accepted blocker needs an exception: %v", rows)
	}
	if _, _, ok := (State{Rounds: []Round{plan(1, nil, nil), plan(2, nil, nil)}}).NextRound("plan"); ok {
		t.Fatal("a third automatic plan round")
	}
	cycle, number, ok := (State{Rounds: []Round{plan(1, nil, nil), plan(2, nil, nil)}}).NextRound("delivery")
	if !ok || cycle != 1 || number != 1 {
		t.Fatal("first delivery round", cycle, number, ok)
	}
	delivered := State{Rounds: []Round{plan(1, nil, nil), {Phase: "delivery", Cycle: 1, Number: 1}, {Phase: "delivery", Cycle: 1, Number: 2}}}
	if _, _, ok = delivered.NextRound("delivery"); ok {
		t.Fatal("repairs opened a third automatic delivery round")
	}
	if cycle, number, ok = delivered.NextRound("plan"); !ok || cycle != 1 || number != 2 {
		t.Fatal("a head revision after delivery opened a new plan cycle", cycle, number, ok)
	}
	if delivered.NewCycle("delivery") != 2 || delivered.NewCycle("plan") != 2 {
		t.Fatal("the person's new cycle")
	}
}

func TestWorkerBriefRoutesBlockersAndReportsExactOutput(t *testing.T) {
	raw, _ := json.Marshal(planFixture(t))
	_, policy, _ := ParsePolicy(DefaultPolicy)
	st := State{Status: "approved", Approved: &Pin{Content: string(raw), Digest: "p"}, Mission: Mission{PolicyPin: policy, Baseline: []Member{{"api", "repo", "base"}}}}
	for _, kind := range []string{"code", "report"} {
		st.Deliverable = kind
		a, err := st.NewAttempt("search")
		if err != nil {
			t.Fatal(err)
		}
		for _, phrase := range []string{"No board messages at assignment", "lazybox mission board", "lazybox mission post --to coordinator", "--reply SEQUENCE", "lazybox mission report --subject " + a.ID, "evidence for each"} {
			if !strings.Contains(a.Brief, phrase) {
				t.Fatalf("missing %q in %s", phrase, a.Brief)
			}
		}
		if strings.Contains(a.Brief, "--artifact ID --version N") != (kind == "report") || strings.Contains(a.Brief, "Commit your output") != (kind == "code") {
			t.Fatal(a.Brief)
		}
	}
}

func TestHandoffDoesNotFollowReusedTaskID(t *testing.T) {
	post := Post{Recipient: "api", PlanDigest: "old"}
	if !post.ForWorker("api", "old") || post.ForWorker("api", "new") || post.ForWorker("docs", "old") {
		t.Fatal("handoff escaped the intended task and plan")
	}
}
