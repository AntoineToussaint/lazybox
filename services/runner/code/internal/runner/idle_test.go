package runner

import (
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/artifacts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
)

func TestReleaseFinishedResumesWithHistory(t *testing.T) {
	b := freshBench(t)
	ws, err := b.Collections.Create(t.Context(), "idle", collections.Spec{Name: "idle"})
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
	finishTurn(t, e, fake)
	later := time.Now().Add(finishedGrace + time.Minute)
	b.releaseFinished(e, later)
	if e.Engine.Snapshot().Closed {
		t.Fatal("closed without completion evidence")
	}
	put := artifacts.Put{Title: "Definition of done", Kind: "todo-list", Format: "json", Source: artifacts.Source{Kind: "agent", SessionID: e.ID}, Content: `{"schema":"todo-list.v1","items":[{"id":"task","text":"Task","status":"done"}]}`}
	if _, err = b.Artifacts.Put(ws.ID, put); err != nil {
		t.Fatal(err)
	}
	b.releaseFinished(e, time.Now())
	if e.Engine.Snapshot().Closed {
		t.Fatal("ignored idle grace")
	}
	if err = b.SetFollow(e, true); err != nil {
		t.Fatal(err)
	}
	b.releaseFinished(e, later)
	if e.Engine.Snapshot().Closed {
		t.Fatal("closed supervised session")
	}
	if err = b.SetFollow(e, false); err != nil {
		t.Fatal(err)
	}
	b.releaseFinished(e, later)
	if !e.Engine.Snapshot().Closed {
		t.Fatal("finished execution remained alive")
	}
	next, err := b.Resume(t.Context(), e.ID, false)
	if err != nil || next.Previous != e.ID || conversationOf(next) != conversationOf(e) {
		t.Fatalf("resume lost history: %v %v", next, err)
	}
}
