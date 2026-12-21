package engine

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/journal"
)

func contextFor(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)
	return ctx
}
func bench(t *testing.T, steer bool) (*Engine, *agenttest.Session) {
	t.Helper()
	spool, err := journal.Open(filepath.Join(t.TempDir(), "session"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	a := &agenttest.Adapter{Steer: steer}
	e, err := New(context.Background(), a, agent.Open{ID: "execution", Profile: "pinned-profile"}, spool)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Close(); _ = spool.Dispose() })
	return e, a.Session
}
func await(t *testing.T, e *Engine, kind string) {
	t.Helper()
	ctx := contextFor(t)
	for cursor := uint64(0); ; {
		r, err := e.Events(ctx, cursor)
		if err != nil {
			t.Fatal(err)
		}
		var event agent.Event
		if err = json.Unmarshal(r.Value, &event); err != nil {
			t.Fatal(err)
		}
		if event.Type == kind {
			return
		}
		cursor = r.Sequence
	}
}

// turnStarted is the provider reporting the main agent's turn, as every
// provider does once a delivered message's turn begins: only then can a stop
// or a steer reach it (held.go). It returns once the engine has read it.
func turnStarted(t *testing.T, e *Engine, s *agenttest.Session) {
	t.Helper()
	e.mu.Lock()
	before := e.stop.turns
	e.mu.Unlock()
	s.Events <- agent.Event{Type: "turn_started"}
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		e.mu.Lock()
		live := e.stop.live() && e.stop.turns > before
		e.mu.Unlock()
		if live {
			return
		}
		if time.Now().After(end) {
			t.Fatal("the engine never read the turn's start")
		}
	}
}

func applied(t *testing.T, s *agenttest.Session) agent.Operation {
	t.Helper()
	select {
	case op := <-s.Applied:
		return op
	case <-contextFor(t).Done():
		t.Fatal("operation was never delivered")
		return agent.Operation{}
	}
}

func TestSharedConformanceQueueIdentityAndInterruption(t *testing.T) {
	for _, steer := range []bool{false, true} {
		t.Run(map[bool]string{false: "fake-claude-capabilities", true: "fake-codex-capabilities"}[steer], func(t *testing.T) {
			e, s := bench(t, steer)
			ctx := contextFor(t)
			first := agent.Operation{ID: "first", Kind: agent.Message, Text: "one"}
			if _, err := e.Apply(ctx, first); err != nil {
				t.Fatal(err)
			}
			if applied(t, s).ID != "first" {
				t.Fatal("wrong first operation")
			}
			turnStarted(t, e, s)
			if _, err := e.Apply(ctx, first); err != nil {
				t.Fatal(err)
			}
			if _, err := e.Apply(ctx, agent.Operation{ID: "first", Kind: agent.Message, Text: "different"}); err == nil {
				t.Fatal("identity collision accepted")
			}
			if _, err := e.Apply(ctx, agent.Operation{ID: "second", Kind: agent.Message, Text: "two"}); err != nil {
				t.Fatal(err)
			}
			if e.Snapshot().Queued != 1 {
				t.Fatal("follow-up not queued")
			}
			if _, err := e.Apply(ctx, agent.Operation{ID: "interrupt", Kind: agent.Interrupt}); err != nil {
				t.Fatal(err)
			}
			if applied(t, s).Kind != agent.Interrupt {
				t.Fatal("follow-up delivered during active turn")
			}
			s.Events <- agent.Event{Type: "turn_ended", Status: "interrupted"}
			if applied(t, s).ID != "second" {
				t.Fatal("queued turn not delivered")
			}
			turnStarted(t, e, s)
			_, err := e.Apply(ctx, agent.Operation{ID: "steer", Kind: agent.Steer, Text: "change"})
			if (err == nil) != steer {
				t.Fatalf("steer capability mismatch: %v", err)
			}
			if steer {
				if applied(t, s).Kind != agent.Steer {
					t.Fatal("not steer")
				}
				if got := awaitReceipt(t, e, "steer").Status; got != "steered" {
					t.Fatalf("steer receipt status = %q", got)
				}
			}
		})
	}
}

func TestPendingRequestsAreCorrelatedAndCannotBeApprovedByChat(t *testing.T) {
	e, s := bench(t, true)
	ctx := contextFor(t)
	s.Events <- agent.Event{Type: "approval", RequestID: "native-request", TurnID: "native-turn"}
	await(t, e, "approval")
	if _, err := e.Apply(ctx, agent.Operation{ID: "wrong", Kind: agent.Approve, RequestID: "wrong", Decision: "accept"}); err == nil {
		t.Fatal("foreign approval accepted")
	}
	if _, err := e.Apply(ctx, agent.Operation{ID: "chat", Kind: agent.Message, Text: "approved"}); err != nil {
		t.Fatal(err)
	}
	if len(e.Snapshot().Pending) != 1 {
		t.Fatal("chat resolved native approval")
	}
	_ = applied(t, s)
	if _, err := e.Apply(ctx, agent.Operation{ID: "approval", Kind: agent.Approve, RequestID: "native-request", Decision: "decline"}); err != nil {
		t.Fatal(err)
	}
	if applied(t, s).RequestID != "native-request" {
		t.Fatal("lost request identity")
	}
	s.Events <- agent.Event{Type: "request_resolved", RequestID: "native-request"}
	await(t, e, "request_resolved")
	if _, err := e.Apply(ctx, agent.Operation{ID: "duplicate", Kind: agent.Approve, RequestID: "native-request", Decision: "accept"}); err == nil {
		t.Fatal("resolved request approved again")
	}
}

func TestViewerCancellationDoesNotCancelExecution(t *testing.T) {
	e, s := bench(t, false)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := e.Events(ctx, 1); err == nil {
		t.Fatal("viewer ignored cancellation")
	}
	if _, err := e.Apply(contextFor(t), agent.Operation{ID: "message", Kind: agent.Message, Text: "still alive"}); err != nil {
		t.Fatal(err)
	}
	_ = applied(t, s)
	s.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
	await(t, e, "turn_ended")
	if e.Snapshot().Closed {
		t.Fatal("viewer closed execution")
	}
}

// A provider error ends one turn; the person's next message continues the
// conversation instead of leaving it unable to send anything.
func TestNextMessageContinuesAfterAProviderErrorEndsATurn(t *testing.T) {
	e, s := bench(t, false)
	ctx := contextFor(t)
	if _, err := e.Apply(ctx, agent.Operation{ID: "first", Kind: agent.Message, Text: "look at this image"}); err != nil {
		t.Fatal(err)
	}
	_ = applied(t, s)
	s.Events <- agent.Event{Type: "failure", Status: "provider_error", Text: "Could not process image"}
	s.Events <- agent.Event{Type: "turn_ended", Status: "failed"}
	await(t, e, "turn_ended")
	if e.Snapshot().Fault == "" {
		t.Fatal("the provider error was not recorded")
	}
	if _, err := e.Apply(ctx, agent.Operation{ID: "interrupt", Kind: agent.Interrupt}); err == nil {
		t.Fatal("only a message may continue after a provider error")
	}
	if _, err := e.Apply(ctx, agent.Operation{ID: "second", Kind: agent.Message, Text: "try again without it"}); err != nil {
		t.Fatalf("next message refused after a provider error: %v", err)
	}
	if op := applied(t, s); op.ID != "second" {
		t.Fatalf("delivered %q", op.ID)
	}
	if fault := e.Snapshot().Fault; fault != "" {
		t.Fatalf("fault kept after continuing: %q", fault)
	}
}

func TestRunnerFaultsStillRefuseMessages(t *testing.T) {
	for _, fault := range []string{"provider delivery failed; reconcile before continuing", "event capture failed: disk", "native_exit_unconfirmed", "provider startup failed", "provider_process_exit", "sdk_error"} {
		if agent.TurnFault(fault) {
			t.Fatalf("%q treated as a turn fault", fault)
		}
	}
	for _, fault := range []string{"provider_error", "provider_failure", "invalid_request"} {
		if !agent.TurnFault(fault) {
			t.Fatalf("%q not treated as a turn fault", fault)
		}
	}
}

func TestStopAgentStopsOneRunningSubAgentByItsNativeID(t *testing.T) {
	ctx := contextFor(t)
	open := func(stop bool) (*Engine, *agenttest.Session) {
		spool, err := journal.Open(filepath.Join(t.TempDir(), "session"), 1<<20)
		if err != nil {
			t.Fatal(err)
		}
		a := &agenttest.Adapter{StopAgent: stop}
		e, err := New(context.Background(), a, agent.Open{ID: "execution", Profile: "pinned-profile"}, spool)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = e.Close(); _ = spool.Dispose() })
		return e, a.Session
	}
	unsupported, _ := open(false)
	if _, err := unsupported.Apply(ctx, agent.Operation{ID: "stop", Kind: agent.StopAgent, AgentID: "claude-tool:a"}); err != agent.ErrUnsupported {
		t.Fatalf("a provider that cannot stop one sub-agent must refuse: %v", err)
	}
	e, s := open(true)
	if _, err := e.Apply(ctx, agent.Operation{ID: "root", Kind: agent.StopAgent, AgentID: "root"}); err == nil {
		t.Fatal("the main agent is interrupted, not stopped as a sub-agent")
	}
	if _, err := e.Apply(ctx, agent.Operation{ID: "missing", Kind: agent.StopAgent, AgentID: "claude-tool:missing"}); err == nil {
		t.Fatal("an unknown sub-agent was stopped")
	}
	s.Events <- agent.Event{Type: "agent_status", AgentID: "claude-tool:a", ParentAgentID: "root", NativeID: "task-a", Status: "running"}
	s.Events <- agent.Event{Type: "agent_status", AgentID: "claude-tool:b", ParentAgentID: "root", NativeID: "task-b", Status: "done"}
	for e.Snapshot().Agents["claude-tool:b"].Status != agent.Done {
		select {
		case <-ctx.Done():
			t.Fatal("agent status never observed")
		case <-time.After(5 * time.Millisecond):
		}
	}
	if _, err := e.Apply(ctx, agent.Operation{ID: "done", Kind: agent.StopAgent, AgentID: "claude-tool:b"}); err == nil {
		t.Fatal("a finished sub-agent was stopped")
	}
	// No turn is running: a background sub-agent can still be stopped.
	if _, err := e.Apply(ctx, agent.Operation{ID: "stop", Kind: agent.StopAgent, AgentID: "claude-tool:a"}); err != nil {
		t.Fatal(err)
	}
	op := applied(t, s)
	if op.Kind != agent.StopAgent || op.AgentID != "claude-tool:a" || op.NativeID != "task-a" {
		t.Fatalf("stop delivered as %+v", op)
	}
	// The same operation identity is answered once, without a second stop.
	if _, err := e.Apply(ctx, agent.Operation{ID: "stop", Kind: agent.StopAgent, AgentID: "claude-tool:a"}); err != nil {
		t.Fatal(err)
	}
	select {
	case again := <-s.Applied:
		t.Fatalf("stop delivered twice: %+v", again)
	case <-time.After(20 * time.Millisecond):
	}
}

func TestBudgetHoldRetainsQueuedMessage(t *testing.T) {
	e, s := bench(t, false)
	checked := make(chan struct{}, 1)
	e.SetTurnHooks(TurnHooks{CanStart: func() bool {
		select {
		case checked <- struct{}{}:
		default:
		}
		return false
	}})
	_, err := e.Apply(contextFor(t), agent.Operation{ID: "paid", Kind: agent.Message, Text: "Continue"})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-checked:
	case <-contextFor(t).Done():
		t.Fatal("guard was bypassed")
	}
	if e.Snapshot().Queued != 1 {
		t.Fatal("held message removed")
	}
	e.SetTurnHooks(TurnHooks{CanStart: func() bool { return true }})
	e.ResumeDispatch()
	if op := applied(t, s); op.ID != "paid" {
		t.Fatal(op)
	}
}

func TestWakeRejectsOwnerMessageAfterObservation(t *testing.T) {
	for _, steer := range []bool{true, false} {
		e, s := bench(t, steer)
		ctx := contextFor(t)
		if _, err := e.Apply(ctx, agent.Operation{ID: "initial", Kind: agent.Message, Text: "initial request"}); err != nil {
			t.Fatal(err)
		}
		applied(t, s)
		turnStarted(t, e, s)
		if e.WakeEligibility().Eligible {
			t.Fatal("woke an active turn")
		}
		s.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
		await(t, e, "turn_ended")
		obs := e.WakeEligibility()
		if !obs.Eligible || obs.QuiescentSince.IsZero() {
			t.Fatalf("closed turn: %+v", obs)
		}
		if _, err := e.Apply(ctx, agent.Operation{ID: "person", Kind: agent.Message, Text: "I have an update"}); err != nil {
			t.Fatal(err)
		}
		op := agent.Operation{ID: "scheduled", Kind: agent.Message, Text: "wake", Origin: &agent.Origin{Kind: "mission_wake"}}
		if _, err := e.ApplyWake(ctx, op, obs.Sequence); !errors.Is(err, ErrWakeChanged) {
			t.Fatalf("stale wake: %v", err)
		}
		if _, found, err := e.OperationReceipt(ctx, op.ID); err != nil || found {
			t.Fatal("stale wake acquired a receipt", err)
		}
	}
}

func TestCloseIfIdleRejectsNewWork(t *testing.T) {
	e, s := bench(t, false)
	turnStarted(t, e, s)
	s.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
	await(t, e, "turn_ended")
	obs := e.WakeEligibility()
	if !obs.Eligible {
		t.Fatal(obs)
	}
	if _, err := e.Apply(t.Context(), agent.Operation{ID: "new", Kind: agent.Message, Text: "next"}); err != nil {
		t.Fatal(err)
	}
	if closed, err := e.CloseIfIdle(obs.Sequence); closed || err != nil || e.Snapshot().Closed {
		t.Fatalf("closed new work: %v %v", closed, err)
	}
}
