package engine

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/journal"
)

// A model switch reaches a provider that can take it, at once (not behind
// queued messages), and is never shown as something the person said.
func TestModelSwitchNeedsTheCapabilityAndAValidName(t *testing.T) {
	ctx := contextFor(t)
	open := func(live bool) (*Engine, *agenttest.Session) {
		spool, err := journal.Open(filepath.Join(t.TempDir(), "session"), 1<<20)
		if err != nil {
			t.Fatal(err)
		}
		a := &agenttest.Adapter{LiveModel: live}
		e, err := New(ctx, a, agent.Open{ID: "execution", Profile: "pinned-profile"}, spool)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = e.Close(); _ = spool.Dispose() })
		return e, a.Session
	}
	unsupported, _ := open(false)
	if _, err := unsupported.Apply(ctx, agent.Operation{ID: "m", Kind: agent.Model, Model: "opus"}); !errors.Is(err, agent.ErrUnsupported) {
		t.Fatalf("a provider without live model switches must refuse: %v", err)
	}
	e, s := open(true)
	for _, bad := range []string{"", "two words", "new\nline", strings.Repeat("m", 257)} {
		if _, err := e.Apply(ctx, agent.Operation{ID: "bad", Kind: agent.Model, Model: bad}); !errors.Is(err, agent.ErrInvalidModel) {
			t.Fatalf("%q accepted as a model: %v", bad, err)
		}
	}
	// The provider can reject the original model without closing the worker.
	// The next prompt needs the corrected model before it can succeed.
	s.Events <- agent.Event{Type: "failure", Status: "unknown", Text: "model_not_found"}
	eventually(t, "provider model rejection", func() bool { return e.Snapshot().Fault == "unknown" })

	if _, err := e.Apply(ctx, agent.Operation{ID: "m", Kind: agent.Model, Model: "claude-opus-5-5"}); err != nil {
		t.Fatal(err)
	}
	if op := applied(t, s); op.Kind != agent.Model || op.Model != "claude-opus-5-5" || op.Text != "" {
		t.Fatalf("switch delivered as %+v", op)
	}
}

func TestRetryTurnPreservesPromptAndQueueOrder(t *testing.T) {
	ctx := contextFor(t)
	e, s := bench(t, false)
	e.mu.Lock()
	e.state.Capabilities.LiveModel = true
	e.mu.Unlock()
	send := func(op agent.Operation) {
		t.Helper()
		if _, err := e.Apply(ctx, op); err != nil {
			t.Fatal(err)
		}
	}
	input := agent.Operation{ID: "original", Kind: agent.Message, Text: "inspect image", Images: []agent.Image{{MediaType: "image/png", Data: "YQ=="}}}
	send(input)
	applied(t, s)
	s.Events <- agent.Event{Type: "turn_started"}
	await(t, e, "turn_started")
	if e.Snapshot().RetryableOperationID != input.ID {
		t.Fatal("missing retry target")
	}
	send(agent.Operation{ID: "queued", Kind: agent.Message, Text: "afterwards"})
	send(agent.Operation{ID: "selection", Kind: agent.Model, Model: "sonnet"})
	if applied(t, s).Kind != agent.Model {
		t.Fatal("model selection delayed behind queue")
	}
	for _, pair := range [][2]string{{"stale", "selection"}, {"original", "obsolete"}} {
		if _, err := e.RetryTurn(ctx, pair[0], pair[1], "attempt"); err == nil {
			t.Fatal("stale retry accepted")
		}
	}
	released := make(chan struct{})
	close(released)
	s.Hold(agent.Interrupt, released, errors.New("interrupt refused"))
	if _, err := e.RetryTurn(ctx, input.ID, "selection", "attempt1"); err == nil {
		t.Fatal("expected stop refusal")
	}
	s.Hold(agent.Interrupt, released, nil)
	if _, err := e.RetryTurn(ctx, input.ID, "selection", "attempt2"); err != nil {
		t.Fatal(err)
	}
	if applied(t, s).Kind != agent.Interrupt {
		t.Fatal("missing interrupt")
	}
	if _, err := e.RetryTurn(ctx, input.ID, "selection", "attempt2"); err != nil {
		t.Fatal(err)
	}
	s.Events <- agent.Event{Type: "turn_ended", Status: "interrupted"}
	retry := applied(t, s)
	if retry.ID == input.ID || retry.Text != input.Text || len(retry.Images) != 1 || retry.Images[0] != input.Images[0] {
		t.Fatalf("unexpected retry: %+v", retry)
	}
	s.Events <- agent.Event{Type: "turn_ended"}
	if applied(t, s).ID != "queued" {
		t.Fatal("follow-up displaced or retry duplicated")
	}
}

func TestRejectedModelRetainsPromptUntilCorrected(t *testing.T) {
	e, s := bench(t, false)
	ctx := contextFor(t)
	e.mu.Lock()
	e.state.Capabilities.LiveModel = true
	e.mu.Unlock()
	released := make(chan struct{})
	close(released)
	s.Hold(agent.Message, released, agent.ErrModelRequired)
	input := agent.Operation{ID: "held", Kind: agent.Message, Text: "try again", Images: []agent.Image{{MediaType: "image/png", Data: "YQ=="}}}
	if _, err := e.Apply(ctx, input); err != nil {
		t.Fatal(err)
	}
	eventually(t, "model required", func() bool {
		state := e.Snapshot()
		return state.Fault == agent.ModelRequiredFault && !state.Busy && state.Queued == 1
	})
	s.Hold(agent.Message, released, nil)
	if _, err := e.Apply(ctx, agent.Operation{ID: "correct", Kind: agent.Model, Model: "sonnet"}); err != nil {
		t.Fatal(err)
	}
	if applied(t, s).Kind != agent.Model {
		t.Fatal("queued prompt bypassed model change")
	}
	got := applied(t, s)
	if got.ID != input.ID || got.Text != input.Text || len(got.Images) != 1 || got.Images[0] != input.Images[0] {
		t.Fatal("lost held input")
	}
}

func TestModelRefusalPreservesConcurrentTransportFault(t *testing.T) {
	e, s := bench(t, false)
	release := make(chan struct{})
	s.Hold(agent.Message, release, agent.ErrModelRequired)
	if _, err := e.Apply(contextFor(t), agent.Operation{ID: "message", Kind: agent.Message, Text: "hold"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "dispatch started", func() bool { return e.Snapshot().Busy })
	e.mu.Lock()
	const fault = "provider stream ended: disconnected"
	e.state.Fault = fault
	e.mu.Unlock()
	close(release)
	eventually(t, "queued after refusal", func() bool { return e.Snapshot().Queued == 1 })
	if got := e.Snapshot().Fault; got != fault {
		t.Fatalf("transport fault replaced with %q", got)
	}
}

// A switch is decided while the agent reports activity: run with -race.
func TestSwitchReadsAgentsUnderTheLock(t *testing.T) {
	e, s := bench(t, false)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 200 {
			s.Events <- agent.Event{Type: "activity", Status: "working"}
		}
	}()
	for running := true; running; {
		select {
		case <-done:
			running = false
		default:
		}
		if err := e.SwitchProfile("other", false); err == nil {
			t.Fatal("switched a provider that cannot")
		}
	}
}

// What stopped the conversation stays known until it can continue otherwise:
// a usage report or a vaguer error does not replace it; another model does.
func TestModelLimitIsKeptUntilAnotherModelIsChosen(t *testing.T) {
	e, s := bench(t, false)
	e.mu.Lock()
	e.state.Capabilities.LiveModel = true
	e.mu.Unlock()
	reset := time.Now().Add(time.Hour).Unix()
	limit := func() string {
		if account := e.Snapshot().Account; account != nil {
			return account.ModelLimit()
		}
		return ""
	}
	s.Events <- agent.Event{Type: "failure", Status: "exhausted", Account: &agent.AccountObservation{State: "exhausted", Reason: agent.FableEventWindow, ResetAt: reset}}
	eventually(t, "limit", func() bool { return limit() == agent.FableWindow })
	s.Events <- agent.Event{Type: "capacity_observation", Status: "available", Account: &agent.AccountObservation{State: "available", Reason: "five_hour"}}
	s.Events <- agent.Event{Type: "failure", AgentID: "child", Status: "throttled", Account: &agent.AccountObservation{State: "throttled", ResetAt: 1}}
	s.Events <- agent.Event{Type: "failure", Status: "exhausted", Account: &agent.AccountObservation{State: "exhausted", Reason: "rate_limit"}}
	s.Events <- agent.Event{Type: "activity", Status: "working"}
	eventually(t, "events read", func() bool { return e.Snapshot().Agents["root"].Phase == "working" })
	if got := e.Snapshot(); limit() != agent.FableWindow || got.Account.ResetAt != reset || got.Fault != "exhausted" {
		t.Fatalf("%+v %q", got.Account, got.Fault)
	}
	if _, err := e.Apply(contextFor(t), agent.Operation{ID: "other", Kind: agent.Model, Model: "opus"}); err != nil {
		t.Fatal(err)
	}
	if got := e.Snapshot(); limit() != "" || got.Account.State != "exhausted" || got.Fault != "exhausted" {
		t.Fatalf("still held to the previous model's limit: %+v %q", got.Account, got.Fault)
	}
}
