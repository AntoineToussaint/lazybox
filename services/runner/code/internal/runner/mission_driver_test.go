package runner

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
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

func TestBoardPostAtRunnerRestartWithBusyWorkers(t *testing.T) {
	root := t.TempDir()
	cleanupHosts(t, root)
	first := fixtureBench(t, root)
	mission, err := first.Work.Create(work.Human, "", "Update contract", "")
	if err != nil {
		t.Fatal(err)
	}
	var tasks, workers []string
	for _, name := range []string{"Client", "Server", "Docs"} {
		e, err := openAwaitingApproval(first)
		if err != nil {
			t.Fatal(err)
		}
		_, id, err := first.Work.AddTask(mission.ID, work.Human, "", "", name, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = first.Work.Assign(mission.ID, id, work.Human, "", work.AttemptPayload{Conversation: conversationOf(e), Execution: e.ID, Workspace: e.CollectionID})
		if err != nil {
			t.Fatal(err)
		}
		tasks = append(tasks, id)
		workers = append(workers, e.ID)
	}
	_, _, err = first.Work.Append(mission.ID, work.Draft{Type: work.BoardPosted, Subject: work.MissionSubject, Actor: work.Human, Payload: work.MessagePayload{Text: "Use contract v2", Tasks: tasks[:2]}})
	if err != nil {
		t.Fatal(err)
	}
	if err = first.Detach(); err != nil {
		t.Fatal(err)
	}
	next := fixtureBench(t, root)
	defer next.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err = next.Adopt(ctx); err != nil {
		t.Fatal(err)
	}
	if err = next.drainMission(ctx, mission.ID); err != nil {
		t.Fatal(err)
	}
	if err = next.drainMission(ctx, mission.ID); err != nil {
		t.Fatal(err)
	}
	for i, id := range workers {
		e, err := next.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		snap := e.Engine.Snapshot()
		if len(snap.Pending) != 1 {
			t.Fatalf("post changed approval for %s", id)
		}
		if i == 2 {
			if len(snap.QueuedMessages) != 0 {
				t.Fatal("unrelated worker received decision")
			}
			continue
		}
		if len(snap.QueuedMessages) != 1 || !strings.Contains(snap.QueuedMessages[0].Text, "Use contract v2") {
			t.Fatalf("unexpected queue: %+v", snap.QueuedMessages)
		}
	}
}

func TestMissingBoardRecipientLeavesPendingSet(t *testing.T) {
	b := fixtureBench(t, t.TempDir())
	defer b.Close()
	s, err := b.Work.Create(work.Human, "", "Board recovery", "")
	if err != nil {
		t.Fatal(err)
	}
	_, id, err := b.Work.AddTask(s.ID, work.Human, "", "", "Missing", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = b.Work.Assign(s.ID, id, work.Human, "", work.AttemptPayload{Conversation: "deleted", Workspace: "ws"})
	if err != nil {
		t.Fatal(err)
	}
	s, _, err = b.Work.Append(s.ID, work.Draft{Subject: work.MissionSubject, Type: work.BoardPosted, Actor: work.Human, Payload: work.MessagePayload{Text: "Hello", Tasks: []string{id}}})
	if err != nil {
		t.Fatal(err)
	}
	if err = b.drainMission(context.Background(), s.ID); err != nil {
		t.Fatal(err)
	}
	s, err = b.Work.Mission(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if s.HasPendingBoardPost() || s.Messages[0].Receipts[s.Task(id).Current().ID] != "Failed: conversation unavailable" {
		t.Fatalf("undeliverable recipient: %+v", s.Messages[0])
	}
}

type failedBoardRuntime struct {
	SessionRuntime
	lookupErr error
	attempts  int
}

func (r *failedBoardRuntime) OperationReceipt(context.Context, string) (agent.Receipt, bool, error) {
	return agent.Receipt{}, false, r.lookupErr
}

func (r *failedBoardRuntime) Apply(context.Context, agent.Operation) (agent.Receipt, error) {
	r.attempts++
	return agent.Receipt{}, errors.New("submission failed")
}

func TestBoardReceiptFailureDoesNotBlockOtherRecipients(t *testing.T) {
	b := fixtureBench(t, t.TempDir())
	defer b.Close()
	mission, err := b.Work.Create(work.Human, "", "Board failures", "")
	if err != nil {
		t.Fatal(err)
	}
	lookup := &failedBoardRuntime{lookupErr: errors.New("journal unavailable")}
	submit := &failedBoardRuntime{}
	var ids []string
	for _, r := range []*failedBoardRuntime{lookup, submit} {
		_, task, err := b.Work.AddTask(mission.ID, work.Human, "", "", "Worker", "", nil)
		if err != nil {
			t.Fatal(err)
		}
		b.mu.Lock()
		b.archives[task] = &Execution{ID: task, Engine: r}
		b.mu.Unlock()
		defer func() { b.mu.Lock(); delete(b.archives, task); b.mu.Unlock() }()
		_, _, err = b.Work.Assign(mission.ID, task, work.Human, "", work.AttemptPayload{Conversation: task, Workspace: "ws"})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, task)
	}
	_, _, err = b.Work.Append(mission.ID, work.Draft{Subject: work.MissionSubject, Type: work.BoardPosted, Actor: work.Human, Payload: work.MessagePayload{Text: "hello", Tasks: ids}})
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if err = b.drainMission(context.Background(), mission.ID); err != nil {
			t.Fatal(err)
		}
	}
	s, err := b.Work.Mission(mission.ID)
	if err != nil {
		t.Fatal(err)
	}
	if s.HasPendingBoardPost() || lookup.attempts != 0 || submit.attempts != 2 {
		t.Fatalf("pending=%v lookup submissions=%d other submissions=%d", s.HasPendingBoardPost(), lookup.attempts, submit.attempts)
	}
}
