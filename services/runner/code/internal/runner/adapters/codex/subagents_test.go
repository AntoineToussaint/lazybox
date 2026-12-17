package codex

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/engine"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/journal"
)

// replayed is the activity a conversation's engine holds once the fixture
// app-server has sent the notifications in file during the main agent's turn.
func replayed(t *testing.T, file string) map[string]agent.Activity {
	t.Helper()
	t.Setenv("FIXTURE_REPLAY", file)
	self, _ := os.Executable()
	spool, err := journal.Open(filepath.Join(t.TempDir(), "session"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	e, err := engine.New(context.Background(), Adapter{Binary: self}, agent.Open{ID: "execution", Cwd: t.TempDir(), Host: &agent.Hosting{Root: fixtureRoot(t)}}, spool)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Close(); _ = spool.Dispose() })
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if _, err = e.Apply(ctx, agent.Operation{ID: "go", Kind: agent.Message, Text: "go"}); err != nil {
		t.Fatal(err)
	}
	for cursor := uint64(0); ; {
		r, err := e.Events(ctx, cursor)
		if err != nil {
			t.Fatalf("before the main agent's turn ended: %v", err)
		}
		var ev agent.Event
		if err = json.Unmarshal(r.Value, &ev); err != nil {
			t.Fatal(err)
		}
		if ev.Type == "turn_ended" && ev.AgentID == "root" {
			return e.Snapshot().Agents
		}
		cursor = r.Sequence
	}
}

// Codex 0.177.4 announces a sub-agent only as a subAgentActivity item on the
// thread that spawned it, and reports the thread of one that finished as not
// loaded once it unloads it. testdata/subagents-0.177.4.jsonl is reduced from
// a recorded run of eight sub-agents: the announcements, thread statuses and
// turns of the first three, up to the first unload, with only the fields the
// adapter reads beside the item's own, and ids shortened.
func TestRecordedSubAgentsAreNamedAndStayFinished(t *testing.T) {
	file, err := filepath.Abs("testdata/subagents-0.177.4.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	agents := replayed(t, file)
	for id, name := range map[string]string{"codex:child-1": "worker_1", "codex:child-2": "worker_2", "codex:child-3": "worker_3"} {
		got, ok := agents[id]
		if !ok || got.Name != name || got.ParentID != "root" {
			t.Errorf("%s: want sub-agent %q of the main agent, got %+v (known: %v)", id, name, got, ok)
		}
		// child-1 is the one Codex unloaded after it finished.
		if got.Status != agent.Done {
			t.Errorf("%s finished, but reads %q", id, got.Status)
		}
	}
}

// A sub-agent's own events say which thread they are from, not who spawned
// it: the sub-agent of a sub-agent stays under its spawner. The lines have
// the recorded shape; no run of a nested spawn was recorded.
func TestASubAgentsSubAgentKeepsItsSpawner(t *testing.T) {
	lines := `{"method":"item/started","params":{"threadId":"thread-1","turnId":"turn-1","item":{"type":"subAgentActivity","id":"call-1","kind":"started","agentThreadId":"child","agentPath":"/root/reviewer"}}}
{"method":"thread/status/changed","params":{"threadId":"child","status":{"type":"active","activeFlags":[]}}}
{"method":"turn/started","params":{"threadId":"child","turn":{"id":"turn-2","status":"inProgress"}}}
{"method":"item/started","params":{"threadId":"child","turnId":"turn-2","item":{"type":"subAgentActivity","id":"call-2","kind":"started","agentThreadId":"grandchild","agentPath":"/root/reviewer/helper"}}}
{"method":"thread/status/changed","params":{"threadId":"grandchild","status":{"type":"active","activeFlags":[]}}}
{"method":"turn/started","params":{"threadId":"grandchild","turn":{"id":"turn-3","status":"inProgress"}}}
{"method":"turn/completed","params":{"threadId":"grandchild","turn":{"id":"turn-3","status":"completed"}}}
{"method":"turn/completed","params":{"threadId":"child","turn":{"id":"turn-2","status":"completed"}}}
`
	file := filepath.Join(t.TempDir(), "nested.jsonl")
	if err := os.WriteFile(file, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	agents := replayed(t, file)
	if got := agents["codex:grandchild"]; got.Name != "helper" || got.ParentID != "codex:child" {
		t.Fatalf("the sub-agent's sub-agent lost its name or its spawner: %+v", got)
	}
	if got := agents["codex:child"]; got.Name != "reviewer" || got.ParentID != "root" {
		t.Fatalf("the sub-agent lost its name or its spawner: %+v", got)
	}
}

// Only the start of a sub-agent announces it. Its other activity items reach
// whichever thread acted and may follow the end of its own turn: an event
// from one would report again an agent that had ended (the rotation tracker
// counts an announced sub-agent as running).
func TestOnlyAStartAnnouncesASubAgent(t *testing.T) {
	item := func(kind, thread, path string) json.RawMessage {
		raw, _ := json.Marshal(map[string]any{"item": map[string]string{"type": "subAgentActivity", "kind": kind, "agentThreadId": thread, "agentPath": path}})
		return raw
	}
	ev, ok := spawnedAgent(item("started", "child", "/root/reviewer/helper"), "parent", "root-thread")
	if !ok || ev.Type != "agent_status" || ev.AgentID != "codex:child" || ev.NativeID != "child" || ev.ParentAgentID != "codex:parent" || ev.Name != "helper" || ev.Status != "" {
		t.Fatalf("unexpected announcement: %+v (%v)", ev, ok)
	}
	// No path, no name: the agent stays unnamed, never named after a slash.
	if ev, ok = spawnedAgent(item("started", "child", ""), "root-thread", "root-thread"); !ok || ev.Name != "" || ev.ParentAgentID != "root" {
		t.Fatalf("a sub-agent of the main agent with no path: named %q under %q (%v)", ev.Name, ev.ParentAgentID, ok)
	}
	for _, kind := range []string{"interacted", "interrupted", "completed", ""} {
		if _, ok = spawnedAgent(item(kind, "child", "/root/reviewer"), "root-thread", "root-thread"); ok {
			t.Errorf("a %q item announced a sub-agent", kind)
		}
	}
	for _, thread := range []string{"", "root-thread"} {
		if _, ok = spawnedAgent(item("started", thread, "/root"), "root-thread", "root-thread"); ok {
			t.Errorf("thread %q was announced as a sub-agent", thread)
		}
	}
	if _, ok = spawnedAgent(json.RawMessage(`{"item":{"type":"collabAgentToolCall","kind":"started","agentThreadId":"child"}}`), "root-thread", "root-thread"); ok {
		t.Error("another item announced a sub-agent")
	}
}

// Through the read loop, on the recorded lines: each sub-agent is announced
// once, before its own first event, and by nothing after its turn ended.
func TestRecordedSubAgentsAreAnnouncedOnceBeforeTheyRun(t *testing.T) {
	file, err := filepath.Abs("testdata/subagents-0.177.4.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("FIXTURE_REPLAY", file)
	self, _ := os.Executable()
	s, err := Adapter{Binary: self}.Open(context.Background(), agent.Open{Cwd: t.TempDir(), Host: &agent.Hosting{Root: fixtureRoot(t)}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err = s.Apply(context.Background(), agent.Operation{ID: "go", Kind: agent.Message, Text: "go"}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	announced, seen := map[string]int{}, map[string]bool{}
	for {
		ev, err := s.Receive(ctx)
		if err != nil {
			t.Fatalf("before the main agent's turn ended: %v", err)
		}
		if ev.Type == "turn_ended" && ev.AgentID == "root" {
			break
		}
		if ev.AgentID == "root" {
			continue
		}
		if ev.Type != "agent_status" || ev.Status != "" {
			seen[ev.AgentID] = true
			continue
		}
		if announced[ev.AgentID]++; seen[ev.AgentID] {
			t.Errorf("%s was announced after its own events began", ev.AgentID)
		}
	}
	if len(announced) != 3 || announced["codex:child-1"] != 1 || announced["codex:child-2"] != 1 || announced["codex:child-3"] != 1 {
		t.Fatalf("want each of three sub-agents announced once, got %v", announced)
	}
}
