package runner

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/process"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/telemetry"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/work"
)

func TestMissionBudgetUsesEachGrantAndAttemptWindow(t *testing.T) {
	usage, err := telemetry.Open(filepath.Join(t.TempDir(), "usage.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer usage.Close()
	b := Bench{Telemetry: usage}
	ctx := context.Background()
	at := func(n int64) time.Time { return time.Unix(n, 0).UTC() }
	cost := int64(1e9)
	for _, conversation := range []string{"holder", "child"} {
		for second := int64(1); second <= 10; second++ {
			r := telemetry.Record{ID: fmt.Sprintf("%s-%d", conversation, second), Scope: telemetry.Scope{Conversation: conversation, Execution: conversation, Profile: "codex-default", Provider: "codex"}, Status: "complete", Nanos: &cost, ObservedAt: at(second)}
			if err := usage.Put(ctx, r); err != nil {
				t.Fatal(err)
			}
		}
	}
	first := &work.Grant{GrantPayload: work.GrantPayload{Grant: "first", Holder: "holder"}, Issued: at(2), Revoked: true, RevokedAt: at(5)}
	second := &work.Grant{GrantPayload: work.GrantPayload{Grant: "second", Holder: "holder"}, Issued: at(7)}
	a := &work.Attempt{Conversation: "child", Grant: "first", Assigned: at(3), Ended: true, EndedAt: at(4)}
	task := &work.Task{Attempts: []*work.Attempt{a}}
	state := &work.State{Grants: []*work.Grant{first, second}, Tasks: []*work.Task{task}, Canceled: true, CanceledAt: at(9)}
	if got := b.TreeBudgetOf(ctx, state, first).Spent; got != 4 {
		t.Fatalf("revoked grant: got %v, want 3 from holder + 1 from child", got)
	}
	if got := b.TreeBudgetOf(ctx, state, second).Spent; got != 2 {
		t.Fatalf("second grant on same holder: got %v, want only holder usage before cancellation", got)
	}
	if got := b.AttemptCost(ctx, state, task, a); got != 1 {
		t.Fatalf("assigned task: got %v, want only usage during assignment", got)
	}
}

func TestSpawnRequiresReadableBudget(t *testing.T) {
	b := &Bench{}
	g := &work.Grant{GrantPayload: work.GrantPayload{Holder: "holder", Ceiling: work.Ceiling{BudgetUSD: 1}}}
	if err := b.checkBudget(context.Background(), &work.State{}, g, 0, nil); !errors.Is(err, work.ErrRefused) {
		t.Fatalf("spawn without usage under a budget returned %v", err)
	}
}

func TestMissionTurnHoldsAtCapUntilRaised(t *testing.T) {
	ctx := context.Background()
	store, err := work.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	s, err := store.Create(work.Human, "", "Meter running mission", "")
	if err != nil {
		t.Fatal(err)
	}
	_, g, err := store.IssueGrant(s.ID, work.Human, "", work.GrantPayload{Holder: "active", Ceiling: work.Ceiling{Profiles: []string{"codex"}, Permission: "ask", Depth: 1, MaxChildren: 1, BudgetUSD: 1}})
	if err != nil {
		t.Fatal(err)
	}
	usage, err := telemetry.Open(filepath.Join(t.TempDir(), "usage.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer usage.Close()
	b := Bench{ctx: ctx, Work: store, Telemetry: usage}
	if !b.missionTurnAllowed("active") {
		t.Fatal("first turn refused")
	}
	cost := int64(1e9)
	err = usage.Put(ctx, telemetry.Record{ID: "turn1", Scope: telemetry.Scope{Conversation: "active", Execution: "active", Profile: "codex", Provider: "codex"}, Status: "complete", Nanos: &cost, ObservedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if b.missionTurnAllowed("active") {
		t.Fatal("second turn started at the cap")
	}
	s, _ = store.Mission(s.ID)
	if s.BudgetState(g) != "exhausted" {
		t.Fatal("cap was not recorded")
	}
	seq := s.Seq
	if b.missionTurnAllowed("active") {
		t.Fatal("cap disappeared")
	}
	s, _ = store.Mission(s.ID)
	if s.Seq != seq {
		t.Fatal("duplicate exhaustion")
	}
	if _, err = store.RaiseBudget(s.ID, g, work.Human, "", 2); err != nil {
		t.Fatal(err)
	}
	if !b.missionTurnAllowed("active") {
		t.Fatal("raised cap did not release turn")
	}
}

func TestPinnedBudgetResponse(t *testing.T) {
	ctx := context.Background()
	for _, mode := range []string{"escalate", "stop", "warn"} {
		t.Run(mode, func(t *testing.T) {
			b := freshBench(t, collections.Repository{ID: "api", Name: "api", Path: upstreamOn(t, "main")})
			doc := process.Parse(process.LayerUser, "test", []byte(fmt.Sprintf(`version: 1
budgets:
  mission: {usd: 2}
  task: {usd: 1}
  on_exhausted: %s
rules:
  - {on: mission.created, do: {start: worker}}
  - {on: mission.created, do: {escalate: Owner decision needed}}
  - {on: gate.passed, do: enter_next_phase}
`, mode)))
			pin, err := work.PinProcess(process.Resolve(doc, nil, process.Options{Runnable: true}), "")
			if err != nil {
				t.Fatal(err)
			}
			s, err := b.Work.CreateMission(work.Human, "", work.MissionPayload{Title: "Budget response"}, pin, b.DriverCeiling(pin))
			if err != nil {
				t.Fatal(err)
			}
			effectCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			b.missionDrains.Store(s.ID, cancel)
			g := s.HeldBy(work.MissionHolder(s.ID))
			for range 2 {
				err = b.checkBudget(ctx, s, g, 3, nil)
				if (err == nil) != (mode == "warn") {
					t.Fatalf("checkBudget: %v", err)
				}
			}
			s, err = b.Work.Mission(s.ID)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "warn" {
				if s.BudgetState(g.Grant) != "warning" || len(s.Notices) != 1 {
					t.Fatal("missing warning", s.Notices)
				}
				if err := b.checkBudget(ctx, s, g, 100, nil); !errors.Is(err, work.ErrRefused) {
					t.Fatal("exceeded owner ceiling", err)
				}
				return
			}
			if err = b.drainMission(ctx, s.ID); err != nil {
				t.Fatal(err)
			}
			s, err = b.Work.Mission(s.ID)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "stop" {
				// A pre-policy journal ended at the measured exhaustion.
				for i, event := range s.Events {
					if event.Type != work.BudgetExhausted {
						continue
					}
					legacy, err := work.Fold(s.Events[:i+1])
					if err != nil {
						t.Fatal(err)
					}
					due := legacy.Scheduled(legacy.Updated)
					if len(due) != 1 || due[0].Type != work.MissionCanceled || due[0].CausedBy != event.ID {
						t.Fatal("legacy stop not recovered", due)
					}
				}
				if !s.Canceled || !s.Stopped || len(s.PendingActions) != 0 || effectCtx.Err() == nil {
					t.Fatal("mission did not stop and clean up")
				}
				return
			}
			if len(s.PendingActions) != 1 || len(s.Escalations) != 2 || s.Escalations[1] != "Owner decision needed" {
				t.Fatalf("pending %d, escalations %v", len(s.PendingActions), s.Escalations)
			}
			if intent, _, err := nextMissionAction(s); intent != nil || err != nil {
				t.Fatal("watcher would restart a drain for held work", intent, err)
			}
			seq := s.Seq
			if err = b.drainMission(ctx, s.ID); err != nil {
				t.Fatal(err)
			}
			s, err = b.Work.Mission(s.ID)
			if err != nil || seq != s.Seq {
				t.Fatal("parked intent changed the journal", err)
			}
			s, err = b.Work.RaiseBudget(s.ID, g.Grant, work.Human, "raise", 4)
			if err != nil {
				t.Fatal(err)
			}
			if intent, a, err := nextMissionAction(s); intent == nil || err != nil || a.Do.Start != "worker" {
				t.Fatal("raising the budget did not release the original worker intent", a, err)
			}
		})
	}
}
