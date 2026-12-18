package engine

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

// A message Lazybox wrote reaches the agent as written, and says where it came
// from to everyone else: in its operation_accepted record, which the
// conversation shows as an event rather than the person's words, and in the
// queue while it waits. Its summary stays one bounded line.
func TestLazyboxMessagesCarryTheirOriginAndTheAgentGetsTheTextUnchanged(t *testing.T) {
	e, s := bench(t, false)
	ctx := contextFor(t)
	if _, err := e.Apply(ctx, agent.Operation{ID: "typed", Kind: agent.Message, Text: "start"}); err != nil {
		t.Fatal(err)
	}
	applied(t, s)
	text := "[Lazybox] You asked to add authority to this workspace. The person added it:\n- authority at /src/authority (branch main)\nContinue with what you needed it for."
	origin := &agent.Origin{Kind: agent.OriginRepositoryAdded, Summary: "Added authority\nto this workspace " + strings.Repeat("x", 400), Detail: "main", Copy: "/src/authority"}
	if _, err := e.Apply(ctx, agent.Operation{ID: "note", Kind: agent.Message, Text: text, Origin: origin}); err != nil {
		t.Fatal(err)
	}
	queued := e.Snapshot().QueuedMessages
	if len(queued) != 1 || queued[0].Origin == nil || queued[0].Origin.Kind != agent.OriginRepositoryAdded {
		t.Fatalf("the queue does not say who wrote it: %+v", queued)
	}
	s.Events <- agent.Event{Type: "turn_ended"}
	if got := applied(t, s); got.Text != text {
		t.Fatalf("the agent got %q", got.Text)
	}
	origins := map[string]*agent.Origin{}
	for i := uint64(0); i < e.journal.Count(); i++ {
		r, err := e.journal.Next(ctx, i)
		if err != nil {
			t.Fatal(err)
		}
		var ev agent.Event
		_ = json.Unmarshal(r.Value, &ev)
		if ev.Type != "operation_accepted" {
			continue
		}
		var data struct{ Origin *agent.Origin }
		if err = json.Unmarshal(ev.Data, &data); err != nil {
			t.Fatal(err)
		}
		if ev.Text == "" {
			t.Fatal("the transcript lost the text the agent received")
		}
		origins[ev.OperationID] = data.Origin
	}
	if origins["typed"] != nil {
		t.Fatal("the person's own message is marked as Lazybox's")
	}
	got := origins["note"]
	if got == nil || got.Kind != agent.OriginRepositoryAdded || got.Detail != "main" || got.Copy != "/src/authority" {
		t.Fatalf("journaled origin: %+v", got)
	}
	if strings.Contains(got.Summary, "\n") || len([]rune(got.Summary)) > 280 || !strings.HasPrefix(got.Summary, "Added authority to this workspace") {
		t.Fatalf("summary is not one bounded line: %q", got.Summary)
	}
}

func TestRepositoryUpdatesShareNextTurn(t *testing.T) {
	for _, typed := range []bool{false, true} {
		e, s := bench(t, false)
		send := func(id string, origin *agent.Origin) {
			t.Helper()
			if _, err := e.Apply(contextFor(t), agent.Operation{ID: id, Kind: agent.Message, Text: id, Origin: origin}); err != nil {
				t.Fatal(err)
			}
		}
		send("start", nil)
		applied(t, s)
		added := &agent.Origin{Kind: agent.OriginRepositoryAdded, Summary: "Repository added"}
		send("added-one", added)
		if typed {
			send("my question", nil)
		}
		send("added-two", added)
		s.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
		got := applied(t, s)
		if typed && (got.Text != "my question" || got.Origin != nil || got.ID != "my question") {
			t.Fatalf("user prompt lost: %+v", got)
		}
		for _, id := range []string{"added-one", "added-two"} {
			if strings.Count(got.Text+" "+got.Context, id) != 1 {
				t.Fatalf("expected one copy of %s in %+v", id, got)
			}
		}
		if e.Snapshot().Queued != 0 {
			t.Fatal("another turn is waiting")
		}
	}
}

func TestRepositoryUpdatesRespectDeliveryBoundaries(t *testing.T) {
	added := agent.Operation{Kind: agent.Message, Text: "added", Origin: &agent.Origin{Kind: agent.OriginRepositoryAdded}}
	prompt := agent.Operation{Kind: agent.Message, Text: "question", Context: "briefing"}
	for _, barrier := range []agent.Operation{
		prompt,
		{Kind: agent.Message, QueueEditID: "editing"},
		{Kind: agent.Message, HeldSteer: "turn"},
		{Kind: agent.Message, Origin: &agent.Origin{Kind: agent.OriginRepositoryDeclined}},
		{Kind: agent.Interrupt},
	} {
		got, n := nextDelivery([]agent.Operation{prompt, added, barrier, added})
		if n != 2 || got.Text != prompt.Text || got.Context != "briefing\n\nadded" {
			t.Fatalf("crossed %+v or lost context: %+v (%d)", barrier, got, n)
		}
		if barrier.QueueEditID != "" || barrier.HeldSteer != "" {
			if _, n := nextDelivery([]agent.Operation{added, barrier, added}); n != 1 {
				t.Fatalf("crossed held prompt %+v", barrier)
			}
		}
	}
}

func TestRepositoryReservationKeepsItsOperation(t *testing.T) {
	e, s := bench(t, false)
	attempts := make(chan string, 4)
	first := true
	e.SetTurnHooks(TurnHooks{AdmitMessage: func(op agent.Operation) (func(), bool) {
		attempts <- op.ID
		allowed := !first
		first = false
		return nil, allowed
	}})
	ctx := contextFor(t)
	note := agent.Operation{ID: "note", Kind: agent.Message, Text: "added", Origin: &agent.Origin{Kind: agent.OriginRepositoryAdded}}
	if _, err := e.Apply(ctx, note); err != nil {
		t.Fatal(err)
	}
	eventually(t, "first reservation", func() bool { return len(attempts) > 0 })
	if _, err := e.Apply(ctx, agent.Operation{ID: "prompt", Kind: agent.Message, Text: "question"}); err != nil {
		t.Fatal(err)
	}
	if got := applied(t, s); got.ID != note.ID || <-attempts != note.ID || <-attempts != note.ID {
		t.Fatalf("reservation did not keep its own turn: %+v", got)
	}
	s.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
	if got := applied(t, s); got.ID != "prompt" {
		t.Fatalf("lost prompt: %+v", got)
	}
}

func TestRepositoryContextSurvivesPromptFailure(t *testing.T) {
	for _, refusal := range []error{agent.ErrRejected, context.Canceled, agent.ErrModelRequired, agent.ErrTurnRunning} {
		t.Run(refusal.Error(), func(t *testing.T) {
			e, s := bench(t, false)
			ctx := contextFor(t)
			send := func(id string, origin *agent.Origin) {
				t.Helper()
				if _, err := e.Apply(ctx, agent.Operation{ID: id, Kind: agent.Message, Text: id, Origin: origin}); err != nil {
					t.Fatal(err)
				}
			}
			send("start", nil)
			applied(t, s)
			released := make(chan struct{})
			s.Hold(agent.Message, released, refusal)
			added := &agent.Origin{Kind: agent.OriginRepositoryAdded}
			send("one", added)
			send("prompt", nil)
			send("two", added)
			s.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
			retryAll := refusal == agent.ErrModelRequired || refusal == agent.ErrTurnRunning
			eventually(t, "batch in flight", func() bool {
				return e.Snapshot().Queued == 0
			})
			close(released)
			e.opMu.Lock()
			e.opMu.Unlock()
			for _, id := range []string{"one", "two", "prompt"} {
				want := "accepted"
				if id == "prompt" && !retryAll {
					want = "failed"
				}
				if r, ok, err := e.OperationReceipt(ctx, id); err != nil || !ok || r.Delivery != want {
					t.Fatalf("%s: want %s, got %+v (%v)", id, want, r, err)
				}
			}
			if refusal == context.Canceled {
				return // Unknown delivery requires reconciliation.
			}
			s.Hold(agent.Message, released, nil)
			switch refusal {
			case agent.ErrRejected:
				send("replacement", nil)
			case agent.ErrTurnRunning:
				s.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
			case agent.ErrModelRequired:
				e.mu.Lock()
				e.state.Capabilities.LiveModel = true
				e.mu.Unlock()
				if _, err := e.Apply(ctx, agent.Operation{ID: "change", Kind: agent.Model, Model: "sonnet"}); err != nil {
					t.Fatal(err)
				}
				applied(t, s)
			}
			got := applied(t, s)
			if got.Context != "one\n\ntwo" || retryAll && got.ID != "prompt" || !retryAll && got.ID != "replacement" {
				t.Fatalf("incorrect retry: %+v", got)
			}
			for _, id := range []string{"one", "two", got.ID} {
				if r := awaitReceipt(t, e, id); r.Receipt.Delivery != "acknowledged" {
					t.Fatalf("missing receipt for %s: %+v", id, r)
				}
			}
		})
	}
}
