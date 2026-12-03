package runner

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/process"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/work"
)

func TestMissionDriverRestart(t *testing.T) {
	for _, boundary := range []string{"intent", "worker started"} {
		t.Run(boundary, func(t *testing.T) {
			ctx := context.Background()
			b := freshBench(t, collections.Repository{ID: "api", Name: "api", Path: upstreamOn(t, "main")})
			b.Adapters["codex"] = &agenttest.Adapter{}
			c, err := b.Collections.Create(ctx, "restart-test", collections.Spec{Name: "api", Members: []collections.MemberSpec{{Name: "api", RepositoryID: "api"}}})
			if err != nil {
				t.Fatal(err)
			}
			f := process.Parse(process.LayerUser, "test", []byte(`version: 1
roles:
  worker:
    provider: codex
    permission: read_only
    instructions: {text: Inspect the repository}
rules:
  - {on: mission.created, do: {start: worker}}
  - {on: gate.passed, do: enter_next_phase}
`))
			pin, err := work.PinProcess(process.Resolve(f, nil, process.Options{Runnable: true}), "")
			if err != nil {
				t.Fatal(err)
			}
			s, err := b.Work.CreateMission(work.Human, "", work.MissionPayload{Title: "Restart", Workspace: c.ID}, pin, b.DriverCeiling(pin))
			if err != nil {
				t.Fatal(err)
			}
			if len(s.PendingActions) != 1 {
				t.Fatalf("intents: %+v", s.PendingActions)
			}
			if boundary == "worker started" {
				intent := s.PendingActions[0]
				var a work.Action
				if err = json.Unmarshal(intent.Payload, &a); err != nil {
					t.Fatal(err)
				}
				if err = b.performRule(ctx, s, intent, a, work.Actor{Kind: work.ActorRule, Role: pin.Preset, Conversation: work.MissionHolder(s.ID)}); err != nil {
					t.Fatal(err)
				}
			}
			if err = b.Detach(); err != nil {
				t.Fatal(err)
			}
			next, err := New(b.Config)
			if err != nil {
				t.Fatal(err)
			}
			defer next.Close()
			next.Adapters["codex"] = &agenttest.Adapter{}
			if err = next.Adopt(ctx); err != nil {
				t.Fatal(err)
			}
			if err = next.drainMission(ctx, s.ID); err != nil {
				t.Fatal(err)
			}
			if err = next.drainMission(ctx, s.ID); err != nil {
				t.Fatal(err)
			}
			s, err = next.Work.Mission(s.ID)
			if err != nil {
				t.Fatal(err)
			}
			if len(s.Tasks) != 1 || len(s.Tasks[0].Attempts) != 1 || s.Tasks[0].Current().Started.IsZero() || len(s.Escalations) != 0 || len(s.PendingActions) != 0 {
				t.Fatalf("after adoption: tasks=%+v escalations=%v pending=%v", s.Tasks, s.Escalations, s.PendingActions)
			}
		})
	}
}

func TestMissionScheduledEffects(t *testing.T) {
	b := freshBench(t, collections.Repository{ID: "api", Name: "api", Path: upstreamOn(t, "main")})
	doc := process.Parse(process.LayerUser, "test", []byte(`version: 1
roles:
  reviewer:
    provider: codex
    permission: read_only
    triggers: [{on: stall, after: 1m, mode: manual}, {on: timer, every: 1h}]
`))
	pin, err := work.PinProcess(process.Resolve(doc, nil, process.Options{Runnable: true}), "")
	if err != nil {
		t.Fatal(err)
	}
	if b.DriverCeiling(pin) == nil {
		t.Fatal("automatic timer has no delegated grant")
	}
	m, err := b.Work.CreateMission(work.Human, "", work.MissionPayload{Title: "Stall"}, pin, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, task, err := b.Work.AddTask(m.ID, work.Human, "", "", "Implement", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	m, _, err = b.Work.Assign(m.ID, task, work.Human, "", work.AttemptPayload{Conversation: "assigned", Workspace: "ws", Role: "reviewer"})
	if err != nil {
		t.Fatal(err)
	}
	// A stall queued for an attempt that has since ended must not wake
	// the other reviewer ("assigned") or create a new session.
	stale := work.Action{Source: process.Stall, Task: "closed-task", Do: process.Action{Wake: "reviewer"}}
	if err := b.performRule(context.Background(), m, work.Event{}, stale, work.Actor{Kind: work.ActorRule}); err != nil {
		t.Fatal("stale stall reached another reviewer", err)
	}
	now := m.Updated.Add(time.Minute)
	b.Work.Now = func() time.Time { return now }
	for range 2 {
		if err = b.Work.Schedule(m.ID); err != nil {
			t.Fatal(err)
		}
		if err = b.drainMission(context.Background(), m.ID); err != nil {
			t.Fatal(err)
		}
	}
	m, err = b.Work.Mission(m.ID)
	if err != nil || len(m.Escalations) != 1 || len(m.Notices) != 1 || len(m.PendingActions) != 0 {
		t.Fatal(m, err)
	}
}
