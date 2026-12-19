package runner

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/artifacts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/items"
)

func TestFollowThirteenOfEighteen(t *testing.T) {
	b := freshBench(t)
	ws, err := b.Collections.Create(t.Context(), "fixture", collections.Spec{Name: "follow"})
	if err != nil {
		t.Fatal(err)
	}
	fake := &agenttest.Adapter{}
	b.Adapters["codex"] = fake
	e, err := b.OpenCollection("codex-default", ws.ID, "", accounts.Options{}, "direct", "")
	if err != nil {
		t.Fatal(err)
	}
	send(t, b, e, fake, "request")
	if currentList(e, e.spool.Count(), 0) {
		t.Fatal("old checklist accepted for new request")
	}
	if err = b.SetFollow(e, true); err != nil {
		t.Fatal(err)
	}
	b.supervise(e, b.Follow(e))
	if state := b.Follow(e); state.Attempts != 0 || state.State != "working" {
		t.Fatal(state)
	}
	var rows []map[string]string
	for i, text := range append(make([]string, 13), "Checks pass on org/api#4", "Merge org/api#4", "You: confirm", "Write docs", "Verify") {
		status := "todo"
		if i < 13 {
			status = "done"
			text = fmt.Sprintf("Step %d", i)
		}
		rows = append(rows, map[string]string{"id": fmt.Sprintf("s%d", i), "text": text, "status": status})
	}
	raw, _ := json.Marshal(map[string]any{"schema": "todo-list.v1", "items": rows})
	put := artifacts.Put{Title: "Definition of done", Kind: "todo-list", Format: "json", Source: artifacts.Source{Kind: "agent", SessionID: e.ID}, Content: string(raw)}
	doc, err := b.Artifacts.Put(ws.ID, put)
	if err != nil {
		t.Fatal(err)
	}
	finishTurn(t, e, fake)
	if p := b.assess(e, e.spool.Count()); p.done != 13 || p.action != "Write docs" {
		t.Fatalf("%+v", p)
	}
	if err = b.SetFollow(e, true); err != nil {
		t.Fatal(err)
	}
	old := b.Follow(e)
	b.supervise(e, old)
	b.supervise(e, old)
	if s := b.Follow(e); s.Attempts != 1 {
		t.Fatalf("%+v", s)
	}
	if op := applied(t, fake.Session); op.Origin == nil || op.Origin.Kind != "follow_through" {
		t.Fatal(op)
	}
	for i := 0; i < 2; i++ {
		// No artifact write between automatic turns. The Runner's own
		// reminder must not invalidate the person's checklist.
		if !currentList(e, e.spool.Count(), doc.UpdatedAt) {
			t.Fatal("automatic turn invalidated the checklist")
		}
		finishTurn(t, e, fake)
		b.supervise(e, b.Follow(e))
		if i == 0 {
			applied(t, fake.Session)
		}
	}
	var restored followStore
	if err = restored.load(b.Config.State); err != nil {
		t.Fatal(err)
	}
	if s := restored.states[conversationOf(e)]; s.Enabled || s.Attempts != 2 || s.State != "paused" {
		t.Fatalf("%+v", s)
	}
	if err = b.SetFollow(e, true); err != nil {
		t.Fatal(err)
	}
	old = b.Follow(e)
	if err = b.SetFollow(e, false); err != nil {
		t.Fatal(err)
	}
	b.supervise(e, old)
	if s := b.Follow(e); s.Enabled || s.State != "" {
		t.Fatal(s)
	}
}

func TestFollowPullEvidence(t *testing.T) {
	pr := &items.PullRequest{HeadSHA: "a", Head: "feature"}
	item := items.Item{PR: pr}
	for _, tc := range []struct {
		checks, head, state string
		merge, action, wait bool
	}{
		{"success", "b", "open", false, false, true},
		{"pending", "a", "open", false, false, true},
		{"failure", "a", "open", false, true, false},
		{"failure", "a", "merged", false, false, true},
		{"incomplete", "a", "merged", false, false, true},
		{"pending", "a", "merged", true, false, false},
		{"success", "a", "open", true, false, true},
		{"success", "a", "open", false, false, false},
	} {
		pr.Checks, item.State = tc.checks, tc.state
		result := pullOutcome(item, tc.head, "feature", tc.merge)
		action, wait := result.action, result.wait
		if (action != "") != tc.action || (wait != "") != tc.wait {
			t.Errorf("%+v: %s %s", tc, action, wait)
		}
	}
}

func TestFollowRecoverMissingTracking(t *testing.T) {
	source := upstreamOn(t, "main")
	b := freshBench(t, collections.Repository{ID: "api", Name: "api", Path: source})
	ws, err := b.Collections.Create(t.Context(), "fixture", collections.Spec{Name: "follow", Members: []collections.MemberSpec{{Name: "api", RepositoryID: "api", BaseRef: gitIn(t, source, "rev-parse", "HEAD")}}})
	if err != nil {
		t.Fatal(err)
	}
	b.Adapters["codex"] = &agenttest.Adapter{}
	e, err := b.OpenCollection("codex-default", ws.ID, "", accounts.Options{}, "direct", "")
	if err != nil {
		t.Fatal(err)
	}
	b.workItems.mu.Lock()
	b.workItems.origins[ws.Members[0].Path] = originEntry{github: "org/api", at: time.Now()}
	b.workItems.mu.Unlock()
	for _, repo := range []string{"other/api", "org/api", "org/api"} {
		result := b.checkPull(e, followPR.FindStringSubmatch("Checks pass on "+repo+"#42"))
		action, wait := result.action, result.wait
		if action != "" || wait == "" || !result.gap {
			t.Fatalf("%q %q", action, wait)
		}
	}
	tracked := b.WorkItems().Tracked()
	if len(tracked) != 1 || tracked[0].Item.Ref.Key != "org/api#42" {
		t.Fatal(tracked)
	}
	item := tracked[0].Item
	item.State = items.StateOpen
	item.Kind = items.KindPullRequest
	item.PR = &items.PullRequest{Head: "feature", HeadSHA: "a", Checks: "success"}
	now := time.Now()
	for _, failed := range []bool{false, true, false} {
		if failed {
			err = b.WorkItems().Failed(item.Ref, fmt.Errorf("temporary failure"))
		} else {
			_, err = b.WorkItems().Observe(item, "", time.Now())
		}
		if err != nil {
			t.Fatal(err)
		}
		row := b.WorkItems().Tracked()[0]
		if result := trackedOutcome(row, "a", "feature", false, now); result.gap != failed {
			t.Fatal(result, row)
		}
		if result := trackedOutcome(row, "a", "feature", false, row.Tracking.CheckedAt.Add(items.OpenUnfocused+5*time.Second)); result.gap != failed {
			t.Fatal("scheduled refresh is not a failed read", result)
		}
		if result := trackedOutcome(row, "a", "feature", false, now.Add(time.Hour)); !result.gap {
			t.Fatal("stale success")
		}
	}
}

func TestFollowCrashAndBudget(t *testing.T) {
	s := FollowState{Enabled: true}
	root := t.TempDir()
	var disk followStore
	if err := disk.load(root); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 6; i++ {
		if !s.decide(fmt.Sprint(i), followPlan{done: i, action: "Verify"}) {
			t.Fatal(s)
		}
		if err := disk.save("conversation", s); err != nil {
			t.Fatal(err)
		}
		var restart followStore
		if err := restart.load(root); err != nil {
			t.Fatal(err)
		}
		duplicate := restart.states["conversation"]
		if duplicate.decide(fmt.Sprint(i), followPlan{done: i, action: "Verify"}) || duplicate.Enabled {
			t.Fatal("replayed reserved turn")
		}
	}
	if s.decide("seventh", followPlan{done: 7, action: "Verify"}) || s.Enabled || s.Attempts != 6 {
		t.Fatal(s)
	}
}

func TestFollowUnavailableOnlyPauses(t *testing.T) {
	b := freshBench(t)
	ws, err := b.Collections.Create(t.Context(), "fixture", collections.Spec{Name: "missing"})
	if err != nil {
		t.Fatal(err)
	}
	fake := &agenttest.Adapter{}
	b.Adapters["codex"] = fake
	e, err := b.OpenCollection("codex-default", ws.ID, "", accounts.Options{}, "direct", "")
	if err != nil {
		t.Fatal(err)
	}
	send(t, b, e, fake, "request")
	_, err = b.Artifacts.Put(ws.ID, artifacts.Put{Title: "Definition of done", Kind: "todo-list", Format: "json", Source: artifacts.Source{Kind: "agent", SessionID: e.ID}, Content: `{"schema":"todo-list.v1","items":[{"id":"ci","text":"Checks pass on org/api#42","status":"done"},{"id":"merge","text":"Merge org/api#42","status":"done"}]}`})
	if err != nil {
		t.Fatal(err)
	}
	finishTurn(t, e, fake)
	p := b.assess(e, e.spool.Count())
	s := FollowState{Enabled: true}
	now := time.Now()
	for _, minutes := range []int{0, 0, 1, 3, 7} {
		if s.decideAt("same", p, now.Add(time.Duration(minutes)*time.Minute)) {
			t.Fatal("missing evidence spent a turn")
		}
	}
	if s.Enabled || s.State != "paused" || s.Next == "" || s.Attempts != 0 {
		t.Fatalf("expected actionable pause: %+v", s)
	}
}

func TestFollowPendingAndRecoveredEvidence(t *testing.T) {
	now := time.Now()
	s := FollowState{Enabled: true}
	gap := followPlan{gap: "PR status unavailable"}
	for i := 0; i < 6; i++ {
		gap.version++
		s.decideAt("turn", gap, now)
	}
	if s.EvidenceRetries != 1 || !s.Enabled {
		t.Fatal(s)
	}
	item := items.Item{PR: &items.PullRequest{Head: "feature", HeadSHA: "a", Checks: "pending"}}
	result := pullOutcome(item, "a", "feature", false)
	if result.gap || result.wait == "" {
		t.Fatal(result)
	}
	for i := 1; i <= 10; i++ {
		if s.decideAt("turn", followPlan{wait: result.wait}, now.Add(time.Duration(i)*time.Minute)) || s.State != "waiting" || !s.Enabled || s.EvidenceRetries != 0 {
			t.Fatal(s)
		}
	}
	if s.decideAt("turn", followPlan{done: 1}, now.Add(time.Hour)) || s.State != "done" {
		t.Fatal(s)
	}
}

func TestFollowWaitReasons(t *testing.T) {
	for input, want := range map[string]string{"auth_required": "Sign in to continue", "exhausted": "Account usage limit reached", "active or unconfirmed child": "Waiting for subagents", "root completion unconfirmed": "Waiting for the current turn to finish"} {
		if got := followWaitReason(input); got != want {
			t.Errorf("%s: %s", input, got)
		}
	}
}
