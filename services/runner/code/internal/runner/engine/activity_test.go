package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/journal"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestChildEventsDoNotReplaceRootOrResolveItsTurn(t *testing.T) {
	e, s := bench(t, true)
	s.Events <- agent.Event{Type: "turn_started", SessionID: "root-native"}
	s.Events <- agent.Event{Type: "approval", RequestID: "child-approval", AgentID: "child", SessionID: "child-native"}
	s.Events <- agent.Event{Type: "turn_ended", Status: "completed", SessionID: "root-native"}
	await(t, e, "turn_ended")
	snap := e.Snapshot()
	if snap.Reference != "root-native" || snap.Status != agent.WaitingApproval || len(snap.Pending) != 1 || snap.Busy {
		t.Fatalf("child state damaged root: %+v", snap)
	}
	s.Events <- agent.Event{Type: "request_resolved", RequestID: "child-approval"}
	await(t, e, "request_resolved")
	if snap = e.Snapshot(); snap.Status != agent.Running || snap.Agents["root"].Status != agent.Done || snap.Agents["child"].Status != agent.Running {
		t.Fatalf("child work was declared done: %+v", snap)
	}
	s.Events <- agent.Event{Type: "turn_ended", AgentID: "child", Status: "completed", SessionID: "child-native"}
	// A marker ensures both turn-ended events have been reduced.
	s.Events <- agent.Event{Type: "marker"}
	await(t, e, "marker")
	if snap = e.Snapshot(); snap.Status != agent.Done || snap.Reference != "root-native" {
		t.Fatalf("child changed root reference: %+v", snap)
	}
	snap.Agents["root"] = agent.Activity{Status: agent.Failed}
	if e.Snapshot().Agents["root"].Status != agent.Done {
		t.Fatal("snapshot is mutable")
	}
}

// A conversation used all day starts more than 256 sub-agents and commands.
// The ones that ended make room, so a later one is known: it can be stopped,
// and its end is recorded.
func TestActivityBoundForgetsFinishedForLaterSubagents(t *testing.T) {
	e, _ := bench(t, true)
	e.mu.Lock()
	defer e.mu.Unlock()
	e.observe(agent.Event{Type: "turn_started"})
	for i := 0; i < 300; i++ {
		id := fmt.Sprintf("claude-tool:call-%d", i)
		e.observe(agent.Event{Type: "agent_status", AgentID: id, NativeID: fmt.Sprintf("t%d", i), Status: "running"})
		e.observe(agent.Event{Type: "agent_status", AgentID: id, Status: "done"})
	}
	e.observe(agent.Event{Type: "agent_status", AgentID: "claude-tool:audit", NativeID: "audit", Status: "running"})
	if len(e.state.Agents) != 256 || !e.state.ActivityTruncated {
		t.Fatalf("activity tree not bounded: %d agents, truncated=%v", len(e.state.Agents), e.state.ActivityTruncated)
	}
	if _, ok := e.state.Agents["root"]; !ok {
		t.Fatal("the main agent made room")
	}
	if a, ok := e.state.Agents["claude-tool:audit"]; !ok || a.Status != agent.Running || a.NativeID != "audit" {
		t.Fatalf("a later sub-agent is unknown to the Runner: %+v", a)
	}
	e.observe(agent.Event{Type: "agent_status", AgentID: "claude-tool:audit", Status: "done"})
	if e.state.Agents["claude-tool:audit"].Status != agent.Done {
		t.Fatal("a later sub-agent's end was lost")
	}
}

// The theater and the tray quote what a sub-agent was told and what it
// answered: the engine keeps bounded excerpts from the provider's reports.
func TestActivityQuotesBriefProgressAndOutcome(t *testing.T) {
	e, _ := bench(t, true)
	e.mu.Lock()
	defer e.mu.Unlock()
	data := func(v map[string]string) json.RawMessage { b, _ := json.Marshal(v); return b }
	e.observe(agent.Event{Type: "agent_status", AgentID: "claude-tool:scout", Status: "running", Name: "Check the parser",
		Data: data(map[string]string{"prompt": "Review the input format.", "subagentType": "Explore"})})
	e.observe(agent.Event{Type: "agent_status", AgentID: "claude-tool:scout", Status: "running",
		Data: data(map[string]string{"summary": "Reading tokenizer.go"})})
	a := e.state.Agents["claude-tool:scout"]
	if a.Brief != "Review the input format." || a.AgentType != "Explore" || a.Detail != "Reading tokenizer.go" || a.Outcome != "" {
		t.Fatalf("running excerpts: %+v", a)
	}
	// A later prompt is a message, not the brief; the outcome replaces the
	// progress line.
	e.observe(agent.Event{Type: "agent_status", AgentID: "claude-tool:scout", Status: "done",
		Data: data(map[string]string{"prompt": "Also check the lexer.", "summary": "The format is compatible."})})
	a = e.state.Agents["claude-tool:scout"]
	if a.Brief != "Review the input format." || a.Outcome != "The format is compatible." || a.Detail != "" {
		t.Fatalf("finished excerpts: %+v", a)
	}
	e.observe(agent.Event{Type: "turn_started", AgentID: "claude-tool:scout"})
	for _, part := range []string{"Checking ", "the lexer"} {
		e.observe(agent.Event{Type: "message_delta", AgentID: "claude-tool:scout", Text: part})
	}
	if next := e.state.Agents["claude-tool:scout"]; next.ResponseTail != "Checking the lexer" || next.Outcome != "" {
		t.Fatalf("follow-up progress: %+v", next)
	}
	e.observe(agent.Event{Type: "agent_status", AgentID: "claude-tool:long", Status: "running",
		Data: data(map[string]string{"prompt": strings.Repeat("é", briefRunes+1000)})})
	if brief := e.state.Agents["claude-tool:long"].Brief; utf8.RuneCountInString(brief) != briefRunes+1 || !strings.HasSuffix(brief, "…") {
		t.Fatalf("brief not bounded: %d runes", utf8.RuneCountInString(brief))
	}
}

// The lanes and the spend ticker count what a sub-agent used: the engine
// keeps the provider's cumulative token and tool figures, monotonic against
// late reports.
func TestActivityCountsTokensAndToolUses(t *testing.T) {
	e, _ := bench(t, true)
	e.mu.Lock()
	defer e.mu.Unlock()
	e.observe(agent.Event{Type: "agent_status", AgentID: "claude-tool:scout", Status: "running",
		Data: json.RawMessage(`{"usage":{"totalTokens":1200,"toolUses":3}}`)})
	e.observe(agent.Event{Type: "agent_status", AgentID: "claude-tool:scout", Status: "running",
		Data: json.RawMessage(`{"summary":"Reading","usage":{"totalTokens":4800,"toolUses":9}}`)})
	// A late report from an earlier step never lowers the figures.
	e.observe(agent.Event{Type: "agent_status", AgentID: "claude-tool:scout", Status: "done",
		Data: json.RawMessage(`{"usage":{"totalTokens":2000,"toolUses":4}}`)})
	a := e.state.Agents["claude-tool:scout"]
	if a.Tokens != 4800 || a.ToolUses != 9 {
		t.Fatalf("usage not kept monotonic: %+v", a)
	}
	// An event with no usage leaves the counts standing.
	e.observe(agent.Event{Type: "agent_status", AgentID: "claude-tool:scout", Status: "done",
		Data: json.RawMessage(`{"summary":"All read."}`)})
	if a := e.state.Agents["claude-tool:scout"]; a.Tokens != 4800 || a.ToolUses != 9 {
		t.Fatalf("usage lost without a report: %+v", a)
	}
}

// The map draws where the agents work. A call's emitter states its files
// (agent.ToolFile); the engine keeps them as stated, per agent, knowing no
// tool name and reading no input.
func TestActivityKeepsTheFilesACallStates(t *testing.T) {
	cases := []struct {
		name, agentID, data string
		want                []agent.FileTouch
	}{
		{"the main agent's read", "", `{"type":"tool_call","id":"a","name":"Read","status":"running","files":[{"path":"/w/api/owner.go","kind":"read"}]}`,
			[]agent.FileTouch{{Path: "/w/api/owner.go", AgentID: "root", Kind: "read"}}},
		{"every file of one change, whatever the tool is called", "scout", `{"type":"tool_call","id":"b","name":"Whatever","status":"running","files":[{"path":"/w/a.go","kind":"edit"},{"path":"/w/b.go","kind":"edit"}]}`,
			[]agent.FileTouch{{Path: "/w/a.go", AgentID: "scout", Kind: "edit"}, {Path: "/w/b.go", AgentID: "scout", Kind: "edit"}}},
		{"a file first named when the call ends", "scout", `{"type":"tool_call","id":"c","status":"completed","files":[{"path":"/w/late.go","kind":"read"}]}`,
			[]agent.FileTouch{{Path: "/w/late.go", AgentID: "scout", Kind: "read"}}},
		{"an agent the bounded tree does not hold", "stranger", `{"type":"tool_call","id":"d","status":"running","files":[{"path":"/w/c.go","kind":"edit"}]}`,
			[]agent.FileTouch{{Path: "/w/c.go", AgentID: "stranger", Kind: "edit"}}},
		{"a call that states no file: its input is not read", "", `{"type":"tool_call","id":"e","name":"Read","status":"running","input":{"file_path":"/w/unstated.go"}}`, nil},
		{"no path, an unknown kind", "", `{"type":"tool_call","id":"f","status":"running","files":[{"path":"","kind":"read"},{"path":"/w/x","kind":"own"}]}`, nil},
		{"not a tool call", "", `{"type":"note","files":[{"path":"/w/x","kind":"read"}]}`, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e, _ := bench(t, true)
			e.mu.Lock()
			e.observe(agent.Event{Type: "turn_started"})
			e.observe(agent.Event{Type: "agent_status", AgentID: "scout", Status: "running"})
			e.observe(agent.Event{Type: "tool_activity", AgentID: tc.agentID, Data: json.RawMessage(tc.data)})
			e.mu.Unlock()
			got := e.Touches()
			if len(got) != len(tc.want) {
				t.Fatalf("touches: %+v, want %+v", got, tc.want)
			}
			for i, touch := range got {
				if touch.Sequence <= 0 || touch.At.IsZero() || (i > 0 && touch.Sequence <= got[i-1].Sequence) {
					t.Fatalf("touch %d is not numbered and dated in order: %+v", i, got)
				}
				touch.Sequence, touch.At = 0, time.Time{}
				if touch != tc.want[i] {
					t.Fatalf("touch %d: %+v, want %+v", i, touch, tc.want[i])
				}
			}
		})
	}
}

// The ring holds the latest touches, and a reader's copy is its own.
func TestActivityBoundsTheTouchRing(t *testing.T) {
	e, _ := bench(t, true)
	e.mu.Lock()
	for i := range touchLimit + 10 {
		e.observe(agent.Event{Type: "tool_activity", Data: json.RawMessage(fmt.Sprintf(`{"type":"tool_call","id":"c","files":[{"path":"/w/f%d.go","kind":"read"}]}`, i))})
	}
	e.mu.Unlock()
	got := e.Touches()
	if len(got) != touchLimit || got[0].Path != "/w/f10.go" || got[touchLimit-1].Path != fmt.Sprintf("/w/f%d.go", touchLimit+9) {
		t.Fatalf("ring: %d touches, from %q to %q", len(got), got[0].Path, got[len(got)-1].Path)
	}
	got[0].Path = "changed"
	if e.Touches()[0].Path == "changed" {
		t.Fatal("a reader shares the touch ring")
	}
}

// A reader remembers the last sequence it drew. After a Runner restart the
// new engine's touches are numbered past it, so none is taken for one seen.
func TestTouchSequencesGrowAcrossEngines(t *testing.T) {
	touch := func(e *Engine, files int, at time.Time) int64 {
		e.mu.Lock()
		defer e.mu.Unlock()
		for range files {
			e.touch("root", agent.Event{Data: json.RawMessage(`{"type":"tool_call","files":[{"path":"/w/a.go","kind":"read"}]}`)}, at)
		}
		return e.touches[len(e.touches)-1].Sequence
	}
	started := time.Now()
	before, _ := bench(t, true)
	// A burst within one millisecond still counts up.
	if first, last := touch(before, 1, started), touch(before, 40, started); last != first+40 {
		t.Fatalf("a burst is numbered %d to %d", first, last)
	}
	last := touch(before, 1, started.Add(time.Second))
	after, _ := bench(t, true)
	if first := touch(after, 1, started.Add(2*time.Second)); first <= last {
		t.Fatalf("a new engine numbers its first touch %d, not past %d", first, last)
	}
}

// A sub-agent the Runner only lost track of (Unknown) may still be reported
// by an adopted host: every sub-agent that truly ended makes room before it.
func TestActivityBoundForgetsALostSubagentLast(t *testing.T) {
	e, _ := bench(t, true)
	e.mu.Lock()
	defer e.mu.Unlock()
	e.observe(agent.Event{Type: "turn_started"})
	// The lost one is the oldest: the plain oldest-first rule would forget it first.
	e.observe(agent.Event{Type: "agent_status", AgentID: "claude-tool:lost", NativeID: "lost", Status: "running"})
	e.observe(agent.Event{Type: "agent_status", AgentID: "claude-tool:lost", Status: "unknown"})
	for i := 0; i < 254; i++ {
		id := fmt.Sprintf("claude-tool:call-%d", i)
		e.observe(agent.Event{Type: "agent_status", AgentID: id, NativeID: fmt.Sprintf("t%d", i), Status: "running"})
		e.observe(agent.Event{Type: "agent_status", AgentID: id, Status: "done"})
	}
	e.observe(agent.Event{Type: "agent_status", AgentID: "claude-tool:new", NativeID: "new", Status: "running"})
	if a, ok := e.state.Agents["claude-tool:lost"]; !ok || a.NativeID != "lost" {
		t.Fatalf("a lost sub-agent made room before finished ones: %+v ok=%v", a, ok)
	}
	if _, ok := e.state.Agents["claude-tool:new"]; !ok {
		t.Fatal("the new sub-agent found no room")
	}
}

func TestActivityBoundAndLostStreamRemainUnknown(t *testing.T) {
	e, _ := bench(t, true)
	e.mu.Lock()
	for i := 0; i < 300; i++ {
		e.observe(agent.Event{Type: "agent_status", AgentID: string(rune(i + 100)), Status: "running"})
	}
	if len(e.state.Agents) != 256 || !e.state.ActivityTruncated {
		t.Fatal("unbounded activity tree")
	}
	e.observe(agent.Event{Type: "process_exit"})
	for _, a := range e.state.Agents {
		if a.Status != agent.Unknown {
			t.Fatal("lost process left live children")
		}
	}
	e.mu.Unlock()
}

type closeFailureAdapter struct{}
type closeFailureSession struct{ *agenttest.Session }

func (closeFailureAdapter) Open(ctx context.Context, o agent.Open) (agent.Session, error) {
	a := &agenttest.Adapter{}
	native, err := a.Open(ctx, o)
	if err != nil {
		return nil, err
	}
	return closeFailureSession{native.(*agenttest.Session)}, nil
}
func (closeFailureSession) Close() error { return errors.New("native exit unconfirmed") }
func TestCloseFailureIsVisibleAndDoesNotClaimStopped(t *testing.T) {
	spool, err := journal.Open(filepath.Join(t.TempDir(), "events"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer spool.Dispose()
	e, err := New(context.Background(), closeFailureAdapter{}, agent.Open{ID: "execution"}, spool)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.Close(); err == nil {
		t.Fatal("native close failure swallowed")
	}
	snap := e.Snapshot()
	if snap.Fault != "native_exit_unconfirmed" || snap.Status != agent.Unknown {
		t.Fatalf("false stopped state: %+v", snap)
	}
}

func TestLastMessageAndTurnEndKeepWhatTheMainAgentLastSaid(t *testing.T) {
	e, s := bench(t, true)
	s.Events <- agent.Event{Type: "turn_started"}
	s.Events <- agent.Event{Type: "message_delta", Text: "Looking at the tests"}
	s.Events <- agent.Event{Type: "activity", Status: "tool"}
	s.Events <- agent.Event{Type: "message_delta", Text: "All tests pass.\n"}
	s.Events <- agent.Event{Type: "message_delta", Text: "Ready for review."}
	s.Events <- agent.Event{Type: "message_delta", AgentID: "child", Text: "CHILD_PRIVATE"}
	s.Events <- agent.Event{Type: "marker-1"}
	await(t, e, "marker-1")
	snap := e.Snapshot()
	if snap.LastMessage != "All tests pass.\nReady for review." {
		t.Fatalf("last message: %q", snap.LastMessage)
	}
	if !snap.Agents["root"].TurnEndedAt.IsZero() {
		t.Fatal("a running turn has no end time")
	}
	before := time.Now().UTC()
	s.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
	await(t, e, "turn_ended")
	ended := e.Snapshot().Agents["root"].TurnEndedAt
	if ended.Before(before) {
		t.Fatalf("turn end not recorded: %v", ended)
	}
	// A status report after the turn moves UpdatedAt, never the turn end.
	s.Events <- agent.Event{Type: "agent_status", Status: "ready"}
	s.Events <- agent.Event{Type: "marker-2"}
	await(t, e, "marker-2")
	if got := e.Snapshot().Agents["root"]; !got.TurnEndedAt.Equal(ended) || got.Status != agent.Done {
		t.Fatalf("status report moved the turn end: %+v", got)
	}
	s.Events <- agent.Event{Type: "message_delta", Text: strings.Repeat("é", 400)}
	s.Events <- agent.Event{Type: "marker-3"}
	await(t, e, "marker-3")
	if got := e.Snapshot().LastMessage; got != strings.Repeat("é", lastMessageLimit/2) || !utf8.ValidString(got) {
		t.Fatalf("bounded tail: %d bytes, valid %v", len(got), utf8.ValidString(got))
	}
}

func TestPhaseSaysWhatTheMainAgentIsDoingAndSince(t *testing.T) {
	e, s := bench(t, true)
	s.Events <- agent.Event{Type: "turn_started"}
	s.Events <- agent.Event{Type: "marker-1"}
	await(t, e, "marker-1")
	root := e.Snapshot().Agents["root"]
	if root.Phase != "working" || root.TurnStartedAt.IsZero() || root.PhaseSince.IsZero() {
		t.Fatalf("a started turn has no phase: %+v", root)
	}
	s.Events <- agent.Event{Type: "activity", Status: "tool", Name: "Bash"}
	s.Events <- agent.Event{Type: "marker-2"}
	await(t, e, "marker-2")
	tool := e.Snapshot().Agents["root"]
	if tool.Phase != "tool" || tool.Tool != "Bash" || tool.PhaseSince.Before(root.PhaseSince) {
		t.Fatalf("tool phase: %+v", tool)
	}
	// The same step reported again keeps its start: elapsed time keeps counting.
	time.Sleep(5 * time.Millisecond)
	s.Events <- agent.Event{Type: "activity", Status: "tool", Name: "Bash"}
	s.Events <- agent.Event{Type: "message_delta", AgentID: "child", Text: "child"}
	s.Events <- agent.Event{Type: "marker-3"}
	await(t, e, "marker-3")
	if again := e.Snapshot().Agents["root"]; !again.PhaseSince.Equal(tool.PhaseSince) || again.Tool != "Bash" {
		t.Fatalf("a repeated report moved the phase start: %+v", again)
	}
	s.Events <- agent.Event{Type: "message_delta", Text: "Done."}
	s.Events <- agent.Event{Type: "marker-4"}
	await(t, e, "marker-4")
	if got := e.Snapshot().Agents["root"]; got.Phase != "responding" || got.Tool != "" {
		t.Fatalf("writing phase: %+v", got)
	}
	s.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
	await(t, e, "turn_ended")
	if got := e.Snapshot().Agents["root"]; got.Phase != "" || got.Tool != "" || got.TurnStartedAt.IsZero() {
		t.Fatalf("an ended turn keeps a phase: %+v", got)
	}
}

func TestSubagentNameSurvivesToolActivityAndMetadataPreservesStatus(t *testing.T) {
	e, s := bench(t, true)
	s.Events <- agent.Event{Type: "agent_status", AgentID: "child", Name: "Review the tests", Status: "running"}
	s.Events <- agent.Event{Type: "activity", AgentID: "child", Status: "tool", Name: "command"}
	s.Events <- agent.Event{Type: "agent_status", AgentID: "child", NativeID: "thread"}
	s.Events <- agent.Event{Type: "marker"}
	await(t, e, "marker")
	got := e.Snapshot().Agents["child"]
	if got.Name != "Review the tests" || got.Tool != "command" || got.Status != agent.Running || got.NativeID != "thread" {
		t.Fatalf("unexpected child after activity and metadata: %+v", got)
	}
}

// A provider that loses track of an agent reports it unknown. That is news of
// one that was at work, never of one that ended: Codex unloads the thread of
// a finished sub-agent, which used to turn "finished" into "not reported".
func TestAnEndedAgentIsNotReportedUnknown(t *testing.T) {
	cases := []struct {
		id       string
		reported []string
		want     agent.Status
	}{
		{"finished then unloaded", []string{"done", "unknown"}, agent.Done},
		{"failed then unloaded", []string{"failed", "unknown"}, agent.Failed},
		{"stopped then unloaded", []string{"stopped", "unknown"}, agent.Stopped},
		{"interrupted then unloaded", []string{"interrupted", "unknown"}, agent.Interrupted},
		{"finished then a status of a later version", []string{"done", "archived"}, agent.Done},
		{"lost while at work", []string{"running", "unknown"}, agent.Unknown},
		{"a status of a later version while at work", []string{"running", "archived"}, agent.Unknown},
		{"given more work after it finished", []string{"done", "unknown", "running"}, agent.Running},
		// The main agent's own reports follow the same rule.
		{"root", []string{"done", "unknown"}, agent.Done},
	}
	e, s := bench(t, true)
	for _, c := range cases {
		for _, status := range c.reported {
			s.Events <- agent.Event{Type: "agent_status", AgentID: c.id, Status: status}
		}
	}
	s.Events <- agent.Event{Type: "marker"}
	await(t, e, "marker")
	agents := e.Snapshot().Agents
	for _, c := range cases {
		if got, known := agents[c.id]; !known || got.Status != c.want {
			t.Errorf("%s (reported %v): got %q (known: %v), want %q", c.id, c.reported, got.Status, known, c.want)
		}
	}
}

// The spawner of a sub-agent is named when it is announced. The emitters put
// the main agent on its other events (text, usage, each Codex notification),
// which used to move a sub-agent's sub-agent under the main agent.
func TestASubagentsLaterEventsDoNotMoveItUnderTheMainAgent(t *testing.T) {
	e, s := bench(t, true)
	s.Events <- agent.Event{Type: "agent_status", AgentID: "child", ParentAgentID: "root", Status: "running"}
	s.Events <- agent.Event{Type: "agent_status", AgentID: "grandchild", ParentAgentID: "child", Status: "running"}
	s.Events <- agent.Event{Type: "message_delta", AgentID: "grandchild", ParentAgentID: "root", Text: "working"}
	s.Events <- agent.Event{Type: "agent_status", AgentID: "grandchild", ParentAgentID: "root", Status: "running"}
	// Its own events may come first: the announcement then says who spawned it.
	s.Events <- agent.Event{Type: "agent_status", AgentID: "early", ParentAgentID: "root", Status: "running"}
	s.Events <- agent.Event{Type: "agent_status", AgentID: "early", ParentAgentID: "child"}
	s.Events <- agent.Event{Type: "marker"}
	await(t, e, "marker")
	agents := e.Snapshot().Agents
	if agents["child"].ParentID != "root" || agents["grandchild"].ParentID != "child" || agents["early"].ParentID != "child" {
		t.Fatalf("lineage: child under %q, grandchild under %q, early under %q", agents["child"].ParentID, agents["grandchild"].ParentID, agents["early"].ParentID)
	}
}

// A Claude worker from before the fix (agents outlive the Runner) may still
// announce a backgrounded command's call as a forked run: it is no agent.
// The command's own task, and a forked Skill, are.
func TestAnOldWorkersPhantomShellForkIsNoAgent(t *testing.T) {
	e := &Engine{state: Snapshot{Agents: map[string]agent.Activity{}}}
	e.observe(agent.Event{Type: "agent_status", AgentID: "attempt-0:claude-tool:toolu_01", ParentAgentID: "root", Name: "Bash", AgentKind: "Bash", Status: "running"})
	e.observe(agent.Event{Type: "agent_status", AgentID: "attempt-0:claude-task:b1", ParentAgentID: "root", NativeID: "b1", Name: "Regenerate code", AgentKind: "local_bash", Status: "running"})
	e.observe(agent.Event{Type: "agent_status", AgentID: "attempt-0:claude-tool:skill-1", ParentAgentID: "root", Name: "code-review", AgentKind: "skill", Status: "running"})
	if _, ok := e.state.Agents["attempt-0:claude-tool:toolu_01"]; ok {
		t.Fatalf("a phantom became an agent: %+v", e.state.Agents)
	}
	for _, id := range []string{"attempt-0:claude-task:b1", "attempt-0:claude-tool:skill-1"} {
		if e.state.Agents[id].Status != agent.Running {
			t.Errorf("%s: %+v", id, e.state.Agents[id])
		}
	}
}

func TestClosingOrSwitchingPreservesChildOutcomes(t *testing.T) {
	for _, event := range []string{"session_closed", "profile_switching"} {
		t.Run(event, func(t *testing.T) {
			e := &Engine{state: Snapshot{Agents: map[string]agent.Activity{}}}
			e.observe(agent.Event{Type: "turn_started"})
			finished := []agent.Status{agent.Done, agent.Failed, agent.Interrupted, agent.Stopped}
			live := []agent.Status{agent.Running, agent.Starting, agent.Ready, agent.WaitingInput, agent.WaitingApproval, agent.Unknown}
			for _, status := range append(finished, live...) {
				e.observe(agent.Event{Type: "agent_status", AgentID: string(status), ParentAgentID: "root", Status: string(status)})
			}
			e.observe(agent.Event{Type: event})
			for _, status := range finished {
				if got := e.Snapshot().Agents[string(status)].Status; got != status {
					t.Errorf("%s changed %s to %s", event, status, got)
				}
			}
			for _, status := range live {
				if got := e.Snapshot().Agents[string(status)].Status; got != agent.Stopped {
					t.Errorf("%s left %s as %s", event, status, got)
				}
			}
		})
	}
}

func TestClaudeCallbackFollowsTheTaskAcrossApprovals(t *testing.T) {
	e, s := bench(t, true)
	const task = "attempt-2:claude-tool:spawn"
	const callback = "attempt-2:claude-agent:native"
	s.Events <- agent.Event{Type: "turn_started"}
	s.Events <- agent.Event{Type: "agent_status", AgentID: task, NativeID: "native", Status: "running", Name: "Read README"}
	for _, id := range []string{"a", "b"} {
		s.Events <- agent.Event{Type: "approval", AgentID: callback, RequestID: id}
	}
	await(t, e, "approval")
	snap := e.Snapshot()
	if snap.Pending["a"].AgentID != task || snap.Agents[task].Status != agent.WaitingApproval || len(snap.Agents) != 2 {
		t.Errorf("approval should belong to the named task: %+v", snap.Agents)
	}
	for _, id := range []string{"a", "b"} {
		s.Events <- agent.Event{Type: "activity", AgentID: callback, Status: "tool", Name: "WebFetch"}
		s.Events <- agent.Event{Type: "request_resolved", RequestID: id}
	}
	s.Events <- agent.Event{Type: "agent_status", AgentID: task, NativeID: "native", Status: "done"}
	s.Events <- agent.Event{Type: "approval", AgentID: callback, RequestID: "late"}
	s.Events <- agent.Event{Type: "request_resolved", RequestID: "late"}
	s.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
	await(t, e, "turn_ended")
	if snap = e.Snapshot(); len(snap.Agents) != 2 || snap.Agents[task].Status != agent.Done || snap.Status != agent.Done || len(snap.Pending) != 0 {
		t.Fatalf("finished task left work behind: %+v", snap)
	}
}

func TestLateResolutionDoesNotRestartFinishedRoot(t *testing.T) {
	e, s := bench(t, true)
	s.Events <- agent.Event{Type: "turn_started"}
	s.Events <- agent.Event{Type: "approval", RequestID: "last"}
	s.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
	await(t, e, "turn_ended")
	// A tool can acknowledge a request the turn end already resolved.
	s.Events <- agent.Event{Type: "request_resolved", RequestID: "last"}
	s.Events <- agent.Event{Type: "activity", Status: "working"}
	await(t, e, "activity")
	snap := e.Snapshot()
	root := snap.Agents["root"]
	if snap.Busy || snap.Status != agent.Done || root.Status != agent.Done || root.Phase != "" {
		t.Fatalf("late callback restarted the idle root: %+v", root)
	}
}

func TestRepairFinishedRootSnapshot(t *testing.T) {
	root := agent.Activity{ID: "root", Status: agent.Running, LastTurnStatus: "completed", TurnEndedAt: time.Now(), Phase: "working"}
	s := Snapshot{Status: agent.Running, Agents: map[string]agent.Activity{"root": root, "worker": {Status: agent.Running}}}
	s.ReconcileActivity()
	if s.Agents["root"].Status != agent.Done || s.Status != agent.Running {
		t.Fatal("only the child should be running")
	}
	delete(s.Agents, "worker")
	s.Agents["root"] = root
	s.ReconcileActivity()
	if s.Status != agent.Done {
		t.Fatal("saved running status survived a completed turn")
	}
	s.Busy = true
	s.Agents["root"] = root
	s.ReconcileActivity()
	if s.Agents["root"].Status != agent.Running {
		t.Fatal("hid a new turn before its start timestamp arrived")
	}
}

func TestChildStreamLeavesProgressIntactWhenAToolStarts(t *testing.T) {
	e, _ := bench(t, true)
	e.mu.Lock()
	defer e.mu.Unlock()
	const id = "codex:child"
	e.observe(agent.Event{Type: "agent_status", AgentID: id, Status: "running", Data: json.RawMessage(`{"summary":"Checking tests"}`)})
	e.observe(agent.Event{Type: "message_delta", AgentID: id, Text: "Looking at config"})
	if got := e.state.Agents[id].Detail; got != "Checking tests" {
		t.Errorf("prose replaced provider progress: %q", got)
	}
	e.observe(agent.Event{Type: "activity", AgentID: id, Status: "tool", Name: "Grep"})
	if a := e.state.Agents[id]; a.Phase != "tool" || a.Tool != "Grep" || a.ResponseTail != "" || a.Detail != "Checking tests" {
		t.Fatalf("unexpected tool activity: %+v", a)
	}
}

func TestChildStreamRetainsNewestRunesUntilTheNextStep(t *testing.T) {
	e, _ := bench(t, true)
	e.mu.Lock()
	defer e.mu.Unlock()
	const id = "codex:child"
	e.observe(agent.Event{Type: "turn_started", AgentID: id})
	for _, part := range []string{strings.Repeat("界", 450), "new", "est"} {
		e.observe(agent.Event{Type: "message_delta", AgentID: id, Text: part})
	}
	if got := e.state.Agents[id].ResponseTail; got != strings.Repeat("界", agent.ActivitySummaryRunes-6)+"newest" {
		t.Fatalf("unexpected response tail: %q", got)
	}
	e.observe(agent.Event{Type: "activity", AgentID: id, Status: "tool", Name: "Bash"})
	if a := e.state.Agents[id]; a.ResponseTail != "" || a.Detail != "" {
		t.Fatalf("prose survived tool start: %+v", a)
	}
}
