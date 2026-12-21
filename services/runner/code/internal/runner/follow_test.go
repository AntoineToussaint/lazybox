package runner

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/artifacts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/commands"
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
	if p := b.assess(e, e.spool.Count(), b.Follow(e)); p.done != 13 || p.action != "Write docs" {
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
	if err := b.SetFollow(e, true); err != nil {
		t.Fatal(err)
	}
	_, err = b.Artifacts.Put(ws.ID, artifacts.Put{Title: "Definition of done", Kind: "todo-list", Format: "json", Source: artifacts.Source{Kind: "agent", SessionID: e.ID}, Content: `{"schema":"todo-list.v1","items":[{"id":"a","text":"Checks pass on org/api#42","status":"todo"}]}`})
	if err != nil {
		t.Fatal(err)
	}
	watch := commands.Status{Background: true, Spec: commands.Spec{WaitPR: "#42", WaitHead: "a"}, Report: &commands.Report{}}
	if !b.checklistOwnsWait(e, watch) {
		t.Fatal("duplicate successful CI wake")
	}
	watch.Report.ExitCode = 1
	if b.checklistOwnsWait(e, watch) {
		t.Fatal("ignored conflicting evidence")
	}
	watch.Spec.WaitHead = "older"
	if !b.checklistOwnsWait(e, watch) {
		t.Fatal("old failure reopened current work")
	}
	watch.Report.ExitCode = 5
	if b.checklistOwnsWait(e, watch) {
		t.Fatal("ignored timeout")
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
	p := b.assess(e, e.spool.Count(), b.Follow(e))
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

func TestSupervisionPauseRestartAndStop(t *testing.T) {
	b := freshBench(t)
	ws, err := b.Collections.Create(t.Context(), "fixture", collections.Spec{Name: "follow"})
	if err != nil {
		t.Fatal(err)
	}
	fake := &agenttest.Adapter{}
	b.Adapters["codex"] = fake
	open := func(o accounts.Options) *Execution {
		e, err := b.OpenCollection("codex-default", ws.ID, "", o, "direct", "")
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	peer := &agenttest.Adapter{}
	b.Adapters["codex"] = peer
	dormant := open(accounts.Options{})
	b.Adapters["codex"] = fake
	e := open(accounts.Options{Permission: "yolo"})
	if s := b.Follow(e); !s.Enabled || s.Source != "full_access" {
		t.Fatal(s)
	}
	send(t, b, e, fake, "implement")
	_, err = b.Artifacts.Put(ws.ID, artifacts.Put{Title: "Definition of done", Kind: "todo-list", Format: "json", Source: artifacts.Source{Kind: "agent", SessionID: e.ID}, Content: `{"schema":"todo-list.v1","items":[{"id":"a","text":"Choose","owner":"you","status":"todo"},{"id":"b","text":"Publish","status":"todo","dependsOn":["a"]},{"id":"c","text":"Test","status":"todo"}]}`})
	if err != nil {
		t.Fatal(err)
	}
	finishTurn(t, e, fake)
	policy := func(mode string) {
		t.Helper()
		if err := b.SetSupervision(ws.ID, "", mode, true); err != nil {
			t.Fatal(err)
		}
	}
	policy("paused")
	b.superviseTick()
	if b.Follow(e).Attempts != 0 || b.Follow(dormant).Enabled {
		t.Fatal("unexpected enrollment or wake")
	}
	policy("supervised")
	send(t, b, dormant, peer, "work")
	b.superviseTick()
	if b.Follow(e).Attempts != 0 {
		t.Fatal("competing writer")
	}
	finishTurn(t, dormant, peer)
	if b.tryArchive(ws.ID) {
		t.Fatal("archived live workspace")
	}
	b.superviseTick()
	if s := b.Follow(e); s.Attempts != 1 || s.Next != "Test" {
		t.Fatal(s)
	}
	applied(t, fake.Session)
	finishTurn(t, e, fake)
	old := b.Follow(e)
	if err := b.SetFollow(e, false); err != nil {
		t.Fatal(err)
	}
	b.supervise(e, old)
	if err := b.SetSupervision(ws.ID, e.ID, "supervised", true); err != nil {
		t.Fatal(err)
	}
	var restored followStore
	if err := restored.load(b.Config.State); err != nil {
		t.Fatal(err)
	}
	if restored.states[conversationOf(e)].Enabled || !restored.states["workspace/"+ws.ID].Policy.ArchiveWhenDone {
		t.Fatal(restored.states)
	}
	if b.Follow(open(accounts.Options{Permission: "yolo", DisableAutoContinue: true})).Enabled {
		t.Fatal("ignored opt out")
	}
	next := open(accounts.Options{})
	if s := b.Follow(next); s.Source != "workspace" || !s.Enabled {
		t.Fatal(s)
	}
	policy("off")
	if b.Follow(next).Enabled {
		t.Fatal("workspace enrollment survived removal")
	}
}

func TestFollowSpeedHistory(t *testing.T) {
	for _, pr := range []*items.PullRequest{{Head: "feature/speed", HeadSHA: "a", Checks: "success"}, {Head: "feature/merge-after-checks", HeadSHA: "b", Checks: "success"}} {
		item := items.Item{PR: pr, State: items.StateMerged}
		for _, merge := range []bool{true, false} {
			if got := revisionOutcome(item, "b", "feature/speed", "", merge); got != (pullResult{}) {
				t.Fatal(got)
			}
			if got := revisionOutcome(item, "b", "feature/speed", "c", merge); !got.gap {
				t.Fatal(got)
			}
		}
		pr.Checks = "failure"
		if got := revisionOutcome(item, "b", "feature/speed", "", false); got.wait == "" {
			t.Fatal(got)
		}
		item.State = items.StateOpen
		if got := revisionOutcome(item, "b", "feature/speed", pr.HeadSHA, false); got.action != "" {
			t.Fatal(got)
		}
	}
}

func TestFollowProgressEvidence(t *testing.T) {
	s := FollowState{Enabled: true}
	p := followPlan{request: 1, action: "test", evidence: []string{"failed"}}
	if !s.decide("a", p) || !s.decide("b", p) || s.Stalls != 1 {
		t.Fatal(s)
	}
	p.evidence = append(p.evidence, "passed")
	if !s.decide("c", p) || s.Stalls != 0 {
		t.Fatal(s)
	}
	if !s.decide("d", p) || s.decide("e", p) || s.Enabled {
		t.Fatal(s)
	}
}

func TestSupervisionArchiveAfterClosure(t *testing.T) {
	b := freshBench(t)
	ws, err := b.Collections.Create(t.Context(), "fixture", collections.Spec{Name: "archive"})
	if err != nil {
		t.Fatal(err)
	}
	fake := &agenttest.Adapter{}
	b.Adapters["codex"] = fake
	e, err := b.OpenCollection("codex-default", ws.ID, "", accounts.Options{Permission: "yolo"}, "direct", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = b.SetSupervision(ws.ID, "", "supervised", true); err != nil {
		t.Fatal(err)
	}
	send(t, b, e, fake, "implement")
	_, err = b.Artifacts.Put(ws.ID, artifacts.Put{Title: "Definition of done", Kind: "todo-list", Format: "json", Source: artifacts.Source{Kind: "agent", SessionID: e.ID}, Content: `{"schema":"todo-list.v1","items":[{"id":"a","text":"Verify","status":"done"}]}`})
	if err != nil {
		t.Fatal(err)
	}
	finishTurn(t, e, fake)
	b.superviseTick()
	if s := b.Follow(e); s.State != "done" || s.Request == 0 {
		t.Fatal(s)
	}
	if err = b.EndFollow(e); err != nil {
		t.Fatal(err)
	}
	if b.tryArchive(ws.ID) {
		t.Fatal("archived before session closed")
	}
	if err = e.Engine.Close(); err != nil {
		t.Fatal(err)
	}
	if !b.tryArchive(ws.ID) || b.tryArchive(ws.ID) || b.Supervision(ws.ID).ArchiveWhenDone {
		t.Fatal("expected one archive")
	}
}

func TestSupervisionSharedBudget(t *testing.T) {
	var disk followStore
	root := t.TempDir()
	if err := disk.load(root); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for i := 0; i < hourlyTurns; i++ {
		ws := fmt.Sprint(i % 2)
		disk.states["workspace/"+ws] = FollowState{Policy: WorkspacePolicy{Mode: "supervised"}}
		if err := disk.reserve(ws, FollowState{Enabled: true, Workspace: ws}, now); err != nil {
			t.Fatal(err)
		}
	}
	var restored followStore
	if err := restored.load(root); err != nil {
		t.Fatal(err)
	}
	s := FollowState{Enabled: true, Workspace: "0", Attempts: 1}
	if err := restored.reserve("0", s, now); err != errHourlyLimit || restored.states["0"].Attempts != 0 {
		t.Fatal(err)
	}
	if err := restored.reserve("0", s, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
}

func TestFollowRequiresCurrentChecklistAfterTurn(t *testing.T) {
	b, fake, e := followFixture(t)
	send(t, b, e, fake, "first")
	finishTurn(t, e, fake)
	b.superviseTick()
	if s := b.Follow(e); s.Attempts != 1 {
		t.Fatal(s)
	}
	if op := applied(t, fake.Session); !strings.Contains(op.Text, "Definition of done") {
		t.Fatal(op)
	}
	put := artifacts.Put{Title: "Definition of done", Kind: "todo-list", Format: "json", Source: artifacts.Source{Kind: "agent", SessionID: e.ID}, Content: `{"schema":"todo-list.v1","items":[{"id":"a","text":"Verify","status":"done"}]}`}
	doc, err := b.Artifacts.Put(e.CollectionID, put)
	if err != nil {
		t.Fatal(err)
	}
	finishTurn(t, e, fake)
	b.superviseTick()
	if s := b.Follow(e); s.State != "done" {
		t.Fatal(s)
	}
	waitHistory(t, func() bool { return time.Now().UnixMilli() > doc.UpdatedAt })
	send(t, b, e, fake, "second")
	finishTurn(t, e, fake)
	b.superviseTick()
	if s := b.Follow(e); s.Attempts != 1 || s.State != "working" {
		t.Fatal(s)
	}
	if op := applied(t, fake.Session); !strings.Contains(op.Text, doc.ID) {
		t.Fatal(op)
	}
}

func TestFollowChallengesBlockerAfterReadyWork(t *testing.T) {
	b, fake, e := followFixture(t)
	send(t, b, e, fake, "first")
	put := artifacts.Put{Title: "Definition of done", Kind: "todo-list", Format: "json", Source: artifacts.Source{Kind: "agent", SessionID: e.ID}}
	step := func(status, evidence string) FollowState {
		t.Helper()
		put.Content = fmt.Sprintf(`{"schema":"todo-list.v1","items":[{"id":"a","text":"Verify","status":"todo","blockedBy":"Need credentials","evidence":%q},{"id":"b","text":"Test","status":%q},{"id":"c","text":"Publish","status":"todo","dependsOn":["a"]}]}`, evidence, status)
		doc, err := b.Artifacts.Put(e.CollectionID, put)
		if err != nil {
			t.Fatal(err)
		}
		put.ID = doc.ID
		finishTurn(t, e, fake)
		b.superviseTick()
		return b.Follow(e)
	}
	if s := step("todo", ""); s.Next != "Test" {
		t.Fatal(s)
	}
	applied(t, fake.Session)
	if s := step("done", "Initial login failed"); s.Attempts != 2 || !strings.Contains(s.Next, "Verify") {
		t.Fatal(s)
	}
	if op := applied(t, fake.Session); !strings.Contains(op.Text, "blockedBy") {
		t.Fatal(op)
	}
	// Ending a turn without updating the old evidence cannot justify a wait.
	finishTurn(t, e, fake)
	b.superviseTick()
	if s := b.Follow(e); s.Attempts != 3 || s.State != "working" {
		t.Fatal(s)
	}
	applied(t, fake.Session)
	if s := step("done", "Login command requires the account owner"); s.State != "waiting" || s.Attempts != 3 || s.Reason != "Need credentials" {
		t.Fatal(s)
	}
}

func followFixture(t *testing.T) (*Bench, *agenttest.Adapter, *Execution) {
	t.Helper()
	b := freshBench(t)
	ws, err := b.Collections.Create(t.Context(), "fixture", collections.Spec{Name: "follow"})
	if err != nil {
		t.Fatal(err)
	}
	fake := &agenttest.Adapter{}
	b.Adapters["codex"] = fake
	e, err := b.OpenCollection("codex-default", ws.ID, "", accounts.Options{Permission: "yolo"}, "direct", "")
	if err != nil {
		t.Fatal(err)
	}
	return b, fake, e
}

func TestFollowMissingChecklistStopsAtStallLimit(t *testing.T) {
	b, fake, e := followFixture(t)
	send(t, b, e, fake, "first")
	for i := 1; i <= 2; i++ {
		finishTurn(t, e, fake)
		b.superviseTick()
		if s := b.Follow(e); s.Attempts != uint32(i) {
			t.Fatal(s)
		}
		applied(t, fake.Session)
	}
	finishTurn(t, e, fake)
	b.superviseTick()
	if s := b.Follow(e); s.State != "paused" || s.Enabled || s.Attempts != 2 {
		t.Fatal(s)
	}
}

func TestFollowBlockerRequiresEvidence(t *testing.T) {
	p := followPlan{reviewedBlockers: []string{"a"}}
	p.evaluate([]artifacts.TodoRow{{ID: "a", Text: "Verify", Status: "todo", BlockedBy: "Login", Evidence: "  "}}, nil)
	if p.action == "" || p.wait != "" {
		t.Fatal(p)
	}
}
