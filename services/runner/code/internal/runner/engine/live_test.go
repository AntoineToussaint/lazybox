package engine

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

// A file edit's input while it is written reaches the readers following the
// conversation, and only them: nothing of it is journaled or kept in the
// state, and its line is acknowledged so the host does not hold it.
func TestLiveEventsReachReadersAndAreNeverJournaled(t *testing.T) {
	e, native, _, _ := durableEngine(t)
	t.Cleanup(func() { _ = e.Close() })
	live, stop := e.Live()
	defer stop()
	native.Events <- agent.Event{Type: "turn_started", SessionID: "native-ref", Cursor: 1}
	preview := agent.Event{Type: agent.LiveToolInputEvent, Name: "Edit", Data: json.RawMessage(`{"id":"call-1","name":"Edit","offset":0,"delta":"{\"file_path\":\"a.go\""}`), Cursor: 2}
	native.Events <- preview
	native.Events <- agent.Event{Type: "tool_activity", Data: json.RawMessage(`{"type":"tool_call","id":"call-1","name":"Edit","status":"running"}`), Cursor: 3}
	select {
	case got := <-live:
		if got.Type != agent.LiveToolInputEvent || string(got.Data) != string(preview.Data) {
			t.Fatalf("live reader heard %+v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the live event never reached the reader")
	}
	await(t, e, "tool_activity")
	if counts := journalTypes(t, e); counts[agent.LiveToolInputEvent] != 0 || counts["tool_activity"] != 1 {
		t.Fatalf("journal holds %v: a live event must never be recorded", counts)
	}
	commits, err := native.AwaitCommits(contextFor(t), 3)
	if err != nil || len(commits) != 3 || commits[1] != 2 {
		t.Fatalf("acknowledged %v (%v): the live event's line must be acknowledged in order", commits, err)
	}
}

// A reader that stops, or one that falls behind, never holds the agent up,
// and the readers end with the conversation.
func TestLiveReadersNeverBlockTheConversation(t *testing.T) {
	e, native, _, _ := durableEngine(t)
	slow, _ := e.Live() // never read
	gone, stop := e.Live()
	stop()
	if _, open := <-gone; open {
		t.Fatal("a stopped reader's channel must be closed")
	}
	for i := 0; i < liveBuffer*2; i++ {
		native.Events <- agent.Event{Type: agent.LiveToolInputEvent, Cursor: uint64(i + 1)}
	}
	native.Events <- agent.Event{Type: "turn_started", Cursor: uint64(liveBuffer*2 + 1)}
	await(t, e, "turn_started")
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	n := 0
	for range slow {
		n++
	}
	if n != liveBuffer {
		t.Fatalf("a reader that never read holds %d events, want the first %d", n, liveBuffer)
	}
	if late, _ := e.Live(); late != nil {
		if _, open := <-late; open {
			t.Fatal("a reader after the conversation ended must get a closed channel")
		}
	}
}
