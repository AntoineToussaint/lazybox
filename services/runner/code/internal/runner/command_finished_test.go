package runner

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/artifacts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/commands"
)

// A `lazybox run` that went on in the background told its agent only
// "running in the background". When the command ends by itself, the agent is
// sent its result, as Lazybox's message and not the person's. It is not sent
// when the agent waits for the command (`lazybox wait`), when the end was
// asked for (a stop), or for a run that never left the foreground: that
// agent's own call returned the result.
func TestAnAgentIsToldWhenItsBackgroundCommandEnds(t *testing.T) {
	source := upstreamOn(t, "main")
	b := freshBench(t, collections.Repository{ID: "api", Name: "api", Path: source})
	ws, err := b.Collections.Create(context.Background(), "fixture", collections.Spec{Name: "background", Members: []collections.MemberSpec{{Name: "api", RepositoryID: "api", BaseRef: gitIn(t, source, "rev-parse", "HEAD")}}})
	if err != nil {
		t.Fatal(err)
	}
	adapter := &agenttest.Adapter{}
	b.Adapters["codex"] = adapter
	e, err := b.OpenCollection("codex-default", ws.ID, "", accounts.Options{}, "direct", "")
	if err != nil {
		t.Fatal(err)
	}
	background := func(title string) *commands.Command {
		t.Helper()
		c, err := b.RegisterPipe(e, title, false, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = c.Follow(context.Background(), commands.FollowUpdate{Background: true, PID: 42}, 0); err != nil {
			t.Fatal(err)
		}
		return c
	}
	told := func(wait time.Duration) *agent.Operation {
		t.Helper()
		deadline := time.After(wait)
		for {
			select {
			case o := <-adapter.Session.Applied:
				if o.Origin != nil && o.Origin.Kind == agent.OriginCommandFinished {
					return &o
				}
			case <-deadline:
				return nil
			}
		}
	}
	report := func(code int, view string) *commands.Report {
		return &commands.Report{ExitCode: code, Filter: "background", AgentView: view, OutputPath: "/tmp/suite.log"}
	}

	checklist := func(session string) string {
		t.Helper()
		doc, err := b.Artifacts.Put(e.CollectionID, artifacts.Put{
			Title: "Definition of done", Kind: "todo-list", Format: "json",
			Source:  artifacts.Source{Kind: "agent", SessionID: session},
			Content: `{"schema":"todo-list.v1","items":[{"id":"ship","status":"todo","text":"private checklist text"}]}`,
		})
		if err != nil {
			t.Fatal(err)
		}
		return doc.ID
	}
	own, other := checklist(e.ID), checklist("other-session")
	suite := background("npm run test:settings")
	if err = b.FinishPipe(suite, nil, "", report(1, "[lazybox] npm run test:settings → exit 1 (4m2s)\nFAIL settings: the toggle is not saved\n")); err != nil {
		t.Fatal(err)
	}
	o := told(10 * time.Second)
	if o == nil {
		t.Fatal("the agent was not told that its background command ended")
	}
	for _, want := range []string{"[Lazybox]", "npm run test:settings", suite.Status().ID, "exit 1", "FAIL settings: the toggle is not saved", "not the person", "diagnose the failure", "latest instructions"} {
		if !strings.Contains(o.Text, want) {
			t.Errorf("the message misses %q:\n%s", want, o.Text)
		}
	}
	if !strings.Contains(o.Text, "lazybox artifact get "+own) || strings.Contains(o.Text, other) || strings.Contains(o.Text, "private checklist text") {
		t.Fatalf("expected only the current conversation checklist reference: %s", o.Text)
	}
	if o.Origin.Summary != "`npm run test:settings` ended: exit 1" {
		t.Errorf("the transcript's line: %q", o.Origin.Summary)
	}
	// A retried finish (a CLI that did not hear back) tells nobody again.
	if err = b.FinishPipe(suite, nil, "", report(1, "again")); err != nil {
		t.Fatal(err)
	}

	// Waited for: `lazybox wait` returns the result, so it is not also sent.
	waited := background("make check")
	got := make(chan commands.Status, 1)
	go func() {
		s, _ := b.WaitCommand(context.Background(), waited)
		got <- s
	}()
	for deadline := time.Now().Add(10 * time.Second); !b.waiting.any(waited.Status().ID); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the wait never started")
		}
	}
	if err = b.FinishPipe(waited, nil, "", report(0, "[lazybox] make check → exit 0\n")); err != nil {
		t.Fatal(err)
	}
	if s := <-got; !s.Done || s.Report == nil || s.Report.AgentView != "[lazybox] make check → exit 0\n" {
		t.Fatalf("the wait returns the result: %+v", s)
	}
	// A wait that gave up leaves the end as news.
	abandoned := background("make test")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = b.WaitCommand(ctx, abandoned); err == nil || b.waiting.any(abandoned.Status().ID) {
		t.Fatalf("a cancelled wait still counts: %v", err)
	}

	// Stopped on request: the end is what was asked for.
	server := background("npm run dev")
	if err = server.Cancel(); err != nil {
		t.Fatal(err)
	}
	if err = b.FinishPipe(server, nil, "SIGTERM", report(143, "")); err != nil {
		t.Fatal(err)
	}
	// Never in the background: its own call printed the result.
	foreground, err := b.RegisterPipe(e, "go test ./...", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = b.FinishPipe(foreground, nil, "", report(1, "")); err != nil {
		t.Fatal(err)
	}
	// The abandoned one ends: told, with where the output is when it has no
	// view. The agent is still on the first message's turn, so this one
	// queues behind it, and it is the only one: none of the three above was sent.
	if err = b.FinishPipe(abandoned, nil, "", report(0, "")); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); e.Engine.Snapshot().Queued == 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the abandoned wait's command was not told")
		}
	}
	time.Sleep(300 * time.Millisecond)
	if n := e.Engine.Snapshot().Queued; n != 1 {
		t.Fatalf("the agent was told of a command it waited for, stopped or ran in the foreground: %d messages queued", n)
	}
	if o := told(0); o != nil {
		t.Fatalf("unexpected message: %s", o.Text)
	}
	adapter.Session.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
	o = told(10 * time.Second)
	if o == nil || !strings.Contains(o.Text, abandoned.Status().ID) || !strings.Contains(o.Text, "next authorized step") || !strings.Contains(o.Text, own) || !strings.Contains(o.Text, "independent") {
		t.Fatalf("successful background completion did not resume follow-up: %+v", o)
	}

}
