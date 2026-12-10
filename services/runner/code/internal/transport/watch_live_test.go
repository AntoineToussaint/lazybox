package transport

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

// A reader that asks for live events hears a file edit's input while the agent
// writes it, marked live and at the last record's cursor; a reader that does
// not ask (an older client, the CLI) hears records only, and the journal never
// holds the preview.
func TestWatchEventsLiveEvents(t *testing.T) {
	b, err := runner.New(runner.Config{State: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close() })
	adapter := &agenttest.Adapter{}
	b.Adapters["codex"] = adapter
	e, err := b.Open("codex-default", t.TempDir(), "", accounts.Options{}, "direct", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = b.Record(e, map[string]any{"type": "message_delta", "text": "history"}); err != nil {
		t.Fatal(err)
	}
	history := e.Retained()
	watch := func(live bool) (<-chan *pb.JournalEvent, func()) {
		ctx, cancel := context.WithCancel(context.Background())
		stream := &eventStream{ctx: ctx, sent: make(chan *pb.JournalEvent, 64)}
		done := make(chan error, 1)
		go func() {
			done <- (&Service{Bench: b}).WatchEvents(&pb.WatchEventsRequest{SessionId: e.ID, IncludePrevious: true, LiveEvents: live}, stream)
		}()
		return stream.sent, func() { cancel(); <-done }
	}
	next := func(sent <-chan *pb.JournalEvent) *pb.JournalEvent {
		select {
		case event := <-sent:
			return event
		case <-time.After(5 * time.Second):
			t.Fatal("nothing sent")
			return nil
		}
	}
	following, stopFollowing := watch(true)
	defer stopFollowing()
	plain, stopPlain := watch(false)
	defer stopPlain()
	// Both replayed the history: both readers are subscribed.
	for _, sent := range []<-chan *pb.JournalEvent{following, plain} {
		for cursor := uint64(1); cursor <= history; cursor++ {
			if event := next(sent); event.Live || event.Cursor != cursor {
				t.Fatalf("replay sent %+v, want record %d", event, cursor)
			}
		}
	}
	data := json.RawMessage(`{"id":"call-1","name":"Write","offset":0,"delta":"{\"file_path\":\"a.go\""}`)
	adapter.Session.Events <- agent.Event{Type: agent.LiveToolInputEvent, Name: "Write", Data: data, Cursor: 1}
	event := next(following)
	if !event.Live || event.Cursor != history || event.Event.GetType() != agent.LiveToolInputEvent || string(event.Event.GetProviderDataJson()) != string(data) {
		t.Fatalf("live reader got %+v, want the preview at cursor %d", event, history)
	}
	adapter.Session.Events <- agent.Event{Type: "turn_started", Cursor: 2}
	if event = next(following); event.Live || event.Cursor != history+1 || event.Event.GetType() != "turn_started" {
		t.Fatalf("after the preview %+v, want the next record", event)
	}
	if event = next(plain); event.Live || event.Event.GetType() != "turn_started" {
		t.Fatalf("a reader that asked for no live events got %+v", event)
	}
}
