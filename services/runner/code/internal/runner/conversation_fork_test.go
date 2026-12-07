package runner

import (
	"context"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/sessionstore"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/codecheckpoints"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/engine"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/journal"
)

// sameSession accepts the turns of one provider session.
func sameSession(thread string) func(uint64, string) bool {
	return func(_ uint64, session string) bool { return session == thread }
}

func TestForkBoundaryAcceptsEndedTurnsWithoutRequiringSuccess(t *testing.T) {
	for _, test := range []struct {
		name, status, thread, turn string
		allowed                    bool
	}{
		{"completed", "completed", "thread", "one", true},
		{"interrupted", "interrupted", "thread", "one", true},
		{"failed", "failed", "thread", "one", true},
		{"unknown", "unknown", "thread", "one", false},
		{"running", "inProgress", "thread", "one", false},
		{"missing thread", "interrupted", "", "one", false},
		{"other thread", "interrupted", "other", "one", false},
		{"missing turn", "interrupted", "thread", "", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			spool, err := journal.Open(filepath.Join(t.TempDir(), "events"), 1<<20)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { spool.Dispose() })
			for _, event := range []agent.Event{
				{Type: "operation_accepted", OperationID: "first", Text: "First prompt"},
				{Type: "turn_started", TurnID: test.turn},
				{Type: "message_delta", TurnID: test.turn, Text: "Retain this partial reply"},
				{Type: "turn_ended", SessionID: test.thread, TurnID: test.turn, OperationID: "first", Status: test.status},
				{Type: "operation_accepted", OperationID: "second", Text: "Later prompt"},
			} {
				if _, err := spool.Append(event); err != nil {
					t.Fatal(err)
				}
			}
			timeline := &Timeline{chain: []*Execution{{spool: spool, Engine: &archivedRuntime{spool: spool}}}}
			for _, before := range []uint64{0, 5} {
				after := "one"
				if before != 0 {
					after = ""
				}
				fork, err := readForkBoundary(context.Background(), timeline, sameSession("thread"), after, before)
				if (err == nil) != test.allowed {
					t.Fatalf("before=%d: boundary allowed=%v, got %v", before, test.allowed, err)
				}
				if err == nil && (fork.turn != "one" || fork.thread != "thread" || len(fork.history) != 3 || fork.history[1].Text != "Retain this partial reply" || fork.history[2].Status != test.status) {
					t.Fatalf("fork changed the selected boundary or partial history: %+v", fork)
				}
			}
		})
	}
}

func TestForkHistoryCoalescesStreamFragmentsWithoutCrossingMessages(t *testing.T) {
	history := []agent.Event{{Type: "operation_accepted", Text: "First prompt"}}
	for range 20000 {
		history = append(history, agent.Event{Type: "message_delta", Text: "word "})
	}
	history = append(history, agent.Event{Type: "turn_ended", Status: "completed"},
		agent.Event{Type: "operation_accepted", Text: "Second prompt"},
		agent.Event{Type: "message_delta", Text: "Second reply"},
		agent.Event{Type: "turn_ended", Status: "completed"})
	compacted := compactForkHistory(history)
	if len(compacted) != 7 {
		t.Fatalf("fork still writes individual stream fragments: %d events", len(compacted))
	}
	if !reflect.DeepEqual(compacted[0], history[0]) || !reflect.DeepEqual(compacted[3:], history[20001:]) {
		t.Fatal("compacting crossed a prompt or turn boundary")
	}
	if compacted[1].Text+compacted[2].Text != strings.Repeat("word ", 20000) || len(compacted[1].Text) > 64<<10 || len(compacted[2].Text) > 64<<10 {
		t.Fatal("compacting changed reply text or made an unbounded event")
	}
	if len(history) != 20005 || history[1].Text != "word " {
		t.Fatal("compacting modified the source history")
	}
}

func TestForkBoundaryExcludesLaterAndQueuedPrompts(t *testing.T) {
	spool, err := journal.Open(filepath.Join(t.TempDir(), "events"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { spool.Dispose() })
	prompt := func(id, text string) agent.Event {
		return agent.Event{Type: "operation_accepted", OperationID: id, Text: text}
	}
	reply := func(turn, text string) agent.Event {
		return agent.Event{Type: "message_delta", TurnID: turn, Text: text}
	}
	end := func(turn, operation string) agent.Event {
		return agent.Event{Type: "turn_ended", SessionID: "thread", TurnID: turn, OperationID: operation, Status: "completed"}
	}
	for _, event := range []agent.Event{
		prompt("first", "first prompt"),
		{Type: "turn_started", TurnID: "one"},
		prompt("queued", "queued while one was running"),
		reply("one", "first reply"),
		end("one", "first"),
		{Type: "turn_started", TurnID: "two"},
		reply("two", "second reply"),
		end("two", "queued"),
		prompt("third", "later prompt"),
	} {
		if _, err := spool.Append(event); err != nil {
			t.Fatal(err)
		}
	}
	timeline := &Timeline{chain: []*Execution{{spool: spool, Engine: &archivedRuntime{spool: spool}}}}
	after, err := readForkBoundary(context.Background(), timeline, sameSession("thread"), "one", 0)
	if err != nil {
		t.Fatal(err)
	}
	if after.turn != "one" || after.operation != "first" || len(after.history) != 3 ||
		after.history[0].Text != "first prompt" || after.history[1].Text != "first reply" {
		t.Fatalf("unexpected fork: %+v", after)
	}
	retry, err := readForkBoundary(context.Background(), timeline, sameSession("thread"), "", 9)
	if err != nil {
		t.Fatal(err)
	}
	if retry.turn != "two" || retry.operation != "third" || len(retry.history) != 6 ||
		retry.history[3].Text != "queued while one was running" || retry.history[4].Text != "second reply" {
		t.Fatalf("unexpected retry: %+v", retry)
	}
	first, err := readForkBoundary(context.Background(), timeline, sameSession("thread"), "", 1)
	if err != nil || first.thread != "" || len(first.history) != 0 || first.operation != "first" {
		t.Fatalf("unexpected first retry: %+v, %v", first, err)
	}
	if _, err := readForkBoundary(context.Background(), timeline, sameSession("thread"), "", 3); err == nil {
		t.Fatal("accepted an in-turn prompt as an edit boundary")
	}
	if _, err := readForkBoundary(context.Background(), timeline, sameSession("different"), "one", 0); err == nil {
		t.Fatal("accepted a turn from a different native thread")
	}
}

func TestForkCheckpointWorkspaceLeavesSourceFilesAlone(t *testing.T) {
	repo := runtimeRepo(t, "")
	b := runtimeBench(t, t.TempDir(), t.TempDir(), collections.Repository{ID: "api", Path: repo})
	t.Cleanup(func() { b.Close() })
	ctx := context.Background()
	source, err := b.Collections.Create(ctx, "source", collections.Spec{
		Name: "Source", Members: []collections.MemberSpec{{Name: "api", RepositoryID: "api", BaseRef: "refs/heads/main"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	path := source.Members[0].Path
	repositories := []codecheckpoints.Repository{{Member: "api", Path: path}}
	write := func(value string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(path, "notes.txt"), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("before")
	if _, err := b.Checkpoints.BeginTurn(ctx, "source-chat", repositories, "prompt", "Make a change"); err != nil {
		t.Fatal(err)
	}
	write("after")
	if err := b.Checkpoints.EndTurn(ctx, "source-chat", repositories, "prompt", time.Now()); err != nil {
		t.Fatal(err)
	}
	write("present")
	execution := &Execution{ID: "source-chat", CollectionID: source.ID, Purpose: "coding"}
	// The bench's own goroutines read items (the power poll lists them every
	// second), so the test registers its execution under the bench's lock.
	b.mu.Lock()
	b.items[execution.ID] = execution
	b.mu.Unlock()
	t.Cleanup(func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		delete(b.items, execution.ID)
	})
	for _, test := range []struct {
		key    string
		before bool
	}{{"before", true}, {"after", false}} {
		id, err := b.forkCheckpointWorkspace(ctx, execution, test.key, "prompt", test.before)
		if err != nil {
			t.Fatal(err)
		}
		child, err := b.Collections.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(child.Members[0].Path, "notes.txt"))
		if err != nil || string(data) != test.key {
			t.Fatalf("checkpoint file = %q, %v, want %q", data, err, test.key)
		}
		repeated, err := b.forkCheckpointWorkspace(ctx, execution, test.key, "prompt", test.before)
		if err != nil || repeated != id {
			t.Fatalf("retry created %q, %v; want %q", repeated, err, id)
		}
	}
	if current, err := os.ReadFile(filepath.Join(path, "notes.txt")); err != nil || string(current) != "present" {
		t.Fatalf("source file = %q, %v", current, err)
	}
}

func TestForkRetryRejectsIncompleteStartupRecord(t *testing.T) {
	b := runtimeBench(t, t.TempDir(), t.TempDir())
	defer b.Close()
	ctx := context.Background()
	id := conversationForkID("source", "", 1, false, "lost")
	if err := b.History.Create(ctx, sessionstore.Record{ID: id, ConversationID: id, ForkedFrom: "source"}); err != nil {
		t.Fatal(err)
	}
	if child, err := b.ForkConversation(ctx, "source", "", 1, false, "lost"); child != nil || err == nil || !strings.Contains(err.Error(), "failed to start") {
		t.Fatalf("incomplete record returned %v, %v", child, err)
	}
}

func TestLegacyChildRestartRecoversOriginalBoundary(t *testing.T) {
	b := runtimeBench(t, t.TempDir(), t.TempDir())
	defer b.Close()
	makeExecution := func(id string, events ...agent.Event) *Execution {
		t.Helper()
		spool, err := journal.Open(filepath.Join(t.TempDir(), "events"), 1<<20)
		if err != nil {
			t.Fatal(err)
		}
		for _, ev := range events {
			if _, err := spool.Append(ev); err != nil {
				t.Fatal(err)
			}
		}
		e := &Execution{ID: id, spool: spool, Engine: &archivedRuntime{spool: spool, state: engine.Snapshot{Reference: id}}}
		b.mu.Lock()
		b.archives[id] = e
		b.mu.Unlock()
		t.Cleanup(func() { spool.Dispose() })
		return e
	}
	parent := makeExecution("original", agent.Event{Type: "operation_accepted", OperationID: "one", Text: "first"}, agent.Event{Type: "turn_ended", SessionID: "original", TurnID: "native-turn", OperationID: "one", Status: "completed"}, agent.Event{Type: "operation_accepted", OperationID: "two", Text: "original prompt"})
	child := makeExecution("child", agent.Event{Type: "operation_accepted", Text: "first"}, agent.Event{Type: "turn_ended", Status: "completed"}, agent.Event{Type: "operation_accepted", OperationID: "three", Text: "revised prompt"})
	child.Saved.ForkedFrom, child.Saved.ForkCursor = parent.ID, 3
	timeline, err := b.OpenTimeline(child.ID)
	if err != nil {
		t.Fatal(err)
	}
	point, err := b.forkBoundary(context.Background(), child, timeline, "", 3, nil)
	if err != nil || point.thread != parent.ID || point.turn != "native-turn" || point.operation != "three" || len(point.history) != 2 {
		t.Fatalf("unexpected inherited boundary: %+v, %v", point, err)
	}
}

// A failed addition does not take away the conversation's existing worktrees.
func TestForkInSameWorkspaceAfterRepositoryAdditionFails(t *testing.T) {
	ctx := context.Background()
	repo := runtimeRepo(t, "")
	b := runtimeBench(t, t.TempDir(), t.TempDir(), collections.Repository{ID: "api", Path: repo})
	// A person with many resident conversations can raise the existing limit.
	// Fork must honor it rather than having its own hard-coded ceiling of 32.
	b.Config.MaxLiveAgents = 64
	t.Cleanup(func() { b.Close() })
	fake := &agenttest.Adapter{}
	b.Adapters["codex"] = fake
	workspace, err := b.Collections.Create(ctx, "workspace", collections.Spec{Name: "Work", Members: []collections.MemberSpec{{Name: "api", RepositoryID: "api"}}})
	if err != nil {
		t.Fatal(err)
	}
	source, err := b.OpenCollection("codex-default", workspace.ID, "", accounts.Options{}, "direct", "")
	if err != nil {
		t.Fatal(err)
	}
	native := fake.Session
	if _, err = source.Engine.Apply(ctx, agent.Operation{ID: "prompt", Kind: agent.Message, Text: "Make a change"}); err != nil {
		t.Fatal(err)
	}
	applied(t, native)
	native.Events <- agent.Event{Type: "turn_started", SessionID: "native-reference", TurnID: "first"}
	for range 100 {
		native.Events <- agent.Event{Type: "message_delta", Text: "word ", TurnID: "first"}
	}
	native.Events <- agent.Event{Type: "turn_ended", SessionID: "native-reference", TurnID: "first", Status: "interrupted"}
	waitHistory(t, func() bool { return !source.Engine.Snapshot().Busy })
	if err = os.Mkdir(filepath.Join(workspace.Root, "extra"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err = b.Collections.AddRepositories(ctx, workspace.ID, "addition", []collections.MemberSpec{{Name: "extra", RepositoryID: "api"}}); err == nil {
		t.Fatal("expected repository addition to fail")
	}
	idle := make([]*Execution, 0, 31)
	for range 31 {
		e, err := b.OpenEmptyWorkspace("codex-default", accounts.Options{}, "direct")
		if err != nil {
			t.Fatal(err)
		}
		idle = append(idle, e)
	}
	child, err := b.ForkConversation(ctx, source.ID, "first", 0, false, "fork-in-place")
	if err != nil {
		t.Fatal(err)
	}
	if child.CollectionID != workspace.ID || child.Cwd != source.Cwd || child.Saved.ForkedFrom != source.ID {
		t.Fatalf("fork left the existing workspace: %+v", child.Saved)
	}
	if source.Engine.Snapshot().Closed {
		t.Fatal("fork stopped the source")
	}
	for _, e := range idle {
		if e.Engine.Snapshot().Closed {
			t.Fatal("fork stopped an idle conversation to reclaim capacity")
		}
	}
	if fake.Session.Open.ForkAfterTurn != "first" {
		t.Fatalf("wrong fork boundary: %+v", fake.Session.Open)
	}
	if child.spool.Count() > 20 {
		t.Fatalf("fork journal retained individual streamed fragments: %d records", child.spool.Count())
	}
}

func TestForkPreservesPermission(t *testing.T) {
	for _, permission := range []string{"yolo", "ask", "read-only"} {
		t.Run(permission, func(t *testing.T) {
			ctx := context.Background()
			b := runtimeBench(t, t.TempDir(), t.TempDir())
			t.Cleanup(func() { b.Close() })
			fake := &agenttest.Adapter{}
			b.Adapters["codex"] = fake
			source, err := b.OpenEmptyWorkspace("codex-default", accounts.Options{Permission: permission}, "direct")
			if err != nil {
				t.Fatal(err)
			}
			native := fake.Session
			if _, err = source.Engine.Apply(ctx, agent.Operation{ID: "prompt", Kind: agent.Message, Text: "Inspect code"}); err != nil {
				t.Fatal(err)
			}
			applied(t, native)
			native.Events <- agent.Event{Type: "turn_started", SessionID: "native-reference", TurnID: "first"}
			native.Events <- agent.Event{Type: "turn_ended", SessionID: "native-reference", TurnID: "first", Status: "completed"}
			waitHistory(t, func() bool { return !source.Engine.Snapshot().Busy })
			child, err := b.ForkConversation(ctx, source.ID, "first", 0, false, "permission")
			if err != nil {
				t.Fatal(err)
			}
			if child.Options.Permission != permission || fake.Session.Open.Permission != permission {
				t.Fatalf("fork changed %s permission: child=%s provider=%s", permission, child.Options.Permission, fake.Session.Open.Permission)
			}
		})
	}
}
