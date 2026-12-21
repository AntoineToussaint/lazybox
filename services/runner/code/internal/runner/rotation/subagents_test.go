package rotation

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
)

// startSubagent reports a background sub-agent as the Claude worker does: the
// main agent's Agent call (asking for a worktree), the task's start, a step.
func startSubagent(t *testing.T, s agent.Session, n *nativeSession, task, description string) {
	t.Helper()
	call, _ := json.Marshal(map[string]any{"type": "tool_call", "id": "call-" + task, "name": "Agent", "status": "running", "input": map[string]any{"description": description, "prompt": "long brief", "isolation": "worktree", "run_in_background": true}})
	n.Events <- agent.Event{Type: "tool_activity", Data: call}
	started, _ := json.Marshal(map[string]any{"toolUseId": "call-" + task, "prompt": "Rewrite the parser for " + description + "\nand run its tests.", "backgrounded": true, "taskType": "local_agent"})
	n.Events <- agent.Event{Type: "agent_status", AgentID: "claude-tool:call-" + task, ParentAgentID: "root", NativeID: task, Status: "running", Name: description, AgentKind: "local_agent", Data: started}
	n.Events <- agent.Event{Type: "activity", AgentID: "claude-tool:call-" + task, Status: "tool", Name: "Bash"}
	receive(t, s, "tool_activity")
	receive(t, s, "agent_status")
	receive(t, s, "activity")
}

// A requested switch would close the process its sub-agents run in: while any
// runs it is refused, naming them, and nothing stops. Once they finish, it
// goes ahead without confirmation.
func TestRequestedSwitchIsRefusedWhileSubagentsRun(t *testing.T) {
	s, a, _ := fixture(t, nil)
	first := <-a.opened
	startSubagent(t, s, first, "t1", "Fix the parser")
	startSubagent(t, s, first, "t2", "Update the docs")
	err := switcher(t, s).SwitchProfile("b", true, false)
	if !errors.Is(err, agent.ErrSubagentsRunning) || !strings.Contains(err.Error(), "2 sub-agents are running") || !strings.Contains(err.Error(), `"Fix the parser"`) || !strings.Contains(err.Error(), `"Update the docs"`) || !strings.Contains(err.Error(), "switch now and stop them") {
		t.Fatalf("switch not refused with the running sub-agents named: %v", err)
	}
	if first.closed.Load() || len(a.opened) != 0 {
		t.Fatal("a refused switch stopped the agent")
	}
	// Retrying on the current subscription keeps the process, and them.
	if err = switcher(t, s).SwitchProfile("a", true, false); err != nil {
		t.Fatalf("retry in place refused: %v", err)
	}
	receive(t, s, "profile_changed")
	applied(t, first)
	// Both end: one completes, one is stopped.
	first.Events <- agent.Event{Type: "agent_status", AgentID: "claude-tool:call-t1", Status: "done"}
	first.Events <- agent.Event{Type: "agent_status", AgentID: "claude-tool:call-t2", Status: "stopped"}
	receive(t, s, "agent_status")
	receive(t, s, "agent_status")
	if err = switcher(t, s).SwitchProfile("b", true, false); err != nil {
		t.Fatalf("switch refused once the sub-agents ended: %v", err)
	}
	<-a.opened
	if !first.closed.Load() {
		t.Fatal("switch kept the old agent")
	}
}

// The person's choice to stop them lets the switch go ahead, and the new
// subscription's checkpoint says which sub-agents were stopped and how to
// find their work.
func TestConfirmedSwitchStopsSubagentsAndTheCheckpointNamesThem(t *testing.T) {
	s, a, _ := fixture(t, nil)
	first := <-a.opened
	if _, err := s.Apply(context.Background(), agent.Operation{ID: "one", Kind: agent.Message, Text: "Fix the build"}); err != nil {
		t.Fatal(err)
	}
	applied(t, first)
	startSubagent(t, s, first, "t1", "Fix the parser")
	if err := switcher(t, s).SwitchProfile("b", true, true); err != nil {
		t.Fatal(err)
	}
	second := <-a.opened
	if !first.closed.Load() {
		t.Fatal("switch kept the old agent")
	}
	handoff := applied(t, second).Text
	for _, want := range []string{"INTERRUPTED SUB-AGENTS", "were STOPPED", "Restart one deliberately only if it is still needed", "id attempt-0:claude-tool:call-t1", `"Fix the parser"`, "(local_agent)", "background", "last activity:", "(tool Bash)", "git worktree list", "task: Rewrite the parser for Fix the parser and run its tests."} {
		if !strings.Contains(handoff, want) {
			t.Fatalf("checkpoint lacks %q:\n%s", want, handoff)
		}
	}
	if strings.Index(handoff, "INTERRUPTED SUB-AGENTS") > strings.Index(handoff, "RUNNER EVIDENCE") {
		t.Fatal("the sub-agents follow the evidence")
	}
	// The new attempt starts with none running, and names them only once.
	if err := switcher(t, s).SwitchProfile("c", true, false); err != nil {
		t.Fatalf("sub-agents of the closed attempt still block a switch: %v", err)
	}
	third := <-a.opened
	if again := applied(t, third).Text; strings.Contains(again, "INTERRUPTED SUB-AGENTS") {
		t.Fatalf("stopped sub-agents reported twice:\n%s", again)
	}
}

// Automatic rotation at a limit is not refused (the sub-agents share the
// exhausted account), but its checkpoint names the sub-agents it stopped.
func TestAutomaticRotationStopsSubagentsAndTheCheckpointNamesThem(t *testing.T) {
	s, a, _ := fixture(t, []string{"b"})
	first := <-a.opened
	startSubagent(t, s, first, "t1", "Fix the parser")
	first.Events <- agent.Event{Type: "failure", Status: "exhausted", Account: &agent.AccountObservation{State: "exhausted", ResetAt: time.Now().Add(time.Hour).Unix()}}
	if changed := receive(t, s, "profile_changed"); changed.Text != "b" {
		t.Fatalf("automatic rotation did not switch: %+v", changed)
	}
	second := <-a.opened
	if handoff := applied(t, second).Text; !strings.Contains(handoff, "INTERRUPTED SUB-AGENTS") || !strings.Contains(handoff, `"Fix the parser"`) {
		t.Fatalf("automatic rotation's checkpoint does not name the stopped sub-agent:\n%s", handoff)
	}
}

// Between requests the checkpoint, with the stopped sub-agents, travels with
// the next message; a Runner that re-attaches before it does still owes them,
// and still knows the sub-agents a live process runs.
func TestStoppedAndRunningSubagentsSurviveReattachment(t *testing.T) {
	s, a, _ := fixture(t, nil)
	first := <-a.opened
	startSubagent(t, s, first, "t1", "Fix the parser")
	if err := switcher(t, s).SwitchProfile("b", false, true); err != nil {
		t.Fatal(err)
	}
	second := <-a.opened
	startSubagent(t, s, second, "t9", "Write the changelog")
	var saved durable
	if err := json.Unmarshal(s.(*session).stateJSON(), &saved); err != nil || len(saved.Interrupted) != 1 || len(saved.Subagents) != 1 || saved.Subagents[0].Name != "Write the changelog" {
		t.Fatalf("sub-agents not durable: %+v %v", saved, err)
	}

	state, err := accounts.OpenState(filepath.Join(t.TempDir(), "availability.json"))
	if err != nil {
		t.Fatal(err)
	}
	saved.Native = json.RawMessage(`{"host":"h2"}`)
	raw, _ := json.Marshal(saved)
	native := &agenttest.Adapter{Durable: json.RawMessage(`{"host":"h2"}`)}
	adapter := Adapter{Native: native, Profiles: []accounts.Profile{{ID: "a", Provider: "claude", Isolation: "environment"}, {ID: "b", Provider: "claude", Isolation: "environment"}, {ID: "c", Provider: "claude", Isolation: "environment"}}, State: state, Resolve: func(p accounts.Profile, o agent.Open) (agent.Open, error) { return o, nil }}
	again, err := adapter.Open(context.Background(), agent.Open{ID: "stable", Profile: "a", Host: &agent.Hosting{Root: "/hosts", Attach: &agent.Attachment{State: raw, Transcript: "\nUSER: Fix the build"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if err = switcher(t, again).SwitchProfile("c", false, false); !errors.Is(err, agent.ErrSubagentsRunning) || !strings.Contains(err.Error(), "Write the changelog") {
		t.Fatalf("re-attached session forgot the running sub-agent: %v", err)
	}
	if _, err = again.Apply(context.Background(), agent.Operation{ID: "next", Kind: agent.Message, Text: "Go on"}); err != nil {
		t.Fatal(err)
	}
	if op := <-native.Session.Applied; !strings.Contains(op.Context, "INTERRUPTED SUB-AGENTS") || !strings.Contains(op.Context, "Fix the parser") {
		t.Fatalf("re-attached checkpoint lost the stopped sub-agent: %+v", op)
	}
}

// A process that exits takes its sub-agents with it: they no longer block a
// switch.
func TestSubagentsEndWithTheProcess(t *testing.T) {
	s, a, _ := fixture(t, nil)
	first := <-a.opened
	startSubagent(t, s, first, "t1", "Fix the parser")
	sess := s.(*session)
	sess.mu.Lock()
	sess.track(agent.Event{Type: "process_exit"}, true, time.Now())
	running := sess.running()
	sess.mu.Unlock()
	if len(running) != 0 {
		t.Fatalf("sub-agents outlived their process: %+v", running)
	}
}

// A current Codex's sub-agent, as its adapter reports one that was recorded:
// announced by name, idle, at work, idle, the end of its turn, and unknown
// once Codex unloads its thread. Nothing runs after its turn ended, whatever
// arrives then: Codex may send the announcement itself late.
func TestACodexSubagentEndsWithItsTurnWhateverArrivesAfter(t *testing.T) {
	s, a, _ := fixture(t, nil)
	<-a.opened
	sess := s.(*session)
	sess.mu.Lock()
	defer sess.mu.Unlock()
	now := time.Now()
	child := func(kind, status string) agent.Event {
		return agent.Event{Type: kind, AgentID: "attempt-1:codex:child", ParentAgentID: "root", Status: status}
	}
	announced := child("agent_status", "")
	announced.Name, announced.AgentKind = "worker_1", "agent"
	for _, ev := range []agent.Event{announced, child("agent_status", "ready"), child("agent_status", "running"), child("turn_started", ""), child("agent_status", "ready")} {
		sess.track(ev, false, now)
	}
	if running := sess.running(); len(running) != 1 || running[0].Name != "worker_1" {
		t.Fatalf("at work, want worker_1 running, got %+v", running)
	}
	sess.track(child("turn_ended", "completed"), false, now)
	for _, late := range []agent.Event{child("agent_status", "unknown"), announced} {
		sess.track(late, false, now)
		if running := sess.running(); len(running) != 0 {
			t.Fatalf("after its turn ended, %+v left it running: %+v", late, running)
		}
	}
	// More work for it comes with a status, and counts.
	sess.track(child("agent_status", "running"), false, now)
	if running := sess.running(); len(running) != 1 {
		t.Fatalf("given more work, want it running again, got %+v", running)
	}
}

// carrier is a native adapter that can carry the conversation to another
// account (agent.SessionCarrier), as Claude's can.
type carrier struct {
	nativeAdapter
	carried    chan [3]string
	carryErr   error
	failResume bool
}

func (c carrier) Carry(from, to agent.Open, reference string) (string, error) {
	c.carried <- [3]string{from.Profile, to.Profile, reference}
	if c.carryErr != nil {
		return "", c.carryErr
	}
	return reference, nil
}

func (c carrier) Open(ctx context.Context, o agent.Open) (agent.Session, error) {
	if c.failResume && o.Resume != "" {
		return nil, errors.New("resume refused")
	}
	return c.nativeAdapter.Open(ctx, o)
}

func carriedBy(t *testing.T, c carrier) [3]string {
	t.Helper()
	select {
	case moved := <-c.carried:
		return moved
	case <-time.After(5 * time.Second):
		t.Fatal("the switch did not ask the provider to carry the conversation")
	}
	return [3]string{}
}

func carrying(t *testing.T, c carrier) (agent.Session, carrier) {
	t.Helper()
	s, native, _ := fixture(t, nil)
	c.nativeAdapter, c.carried = native, make(chan [3]string, 4)
	s.(*session).adapter.Native = c
	return s, c
}

// A provider that can carry the native conversation resumes it under the new
// account: the checkpoint no longer repeats the history, and still names the
// sub-agents the switch stopped.
func TestSwitchResumesTheCarriedConversation(t *testing.T) {
	s, c := carrying(t, carrier{})
	first := <-c.opened
	if _, err := s.Apply(context.Background(), agent.Operation{ID: "one", Kind: agent.Message, Text: "Finish the build"}); err != nil {
		t.Fatal(err)
	}
	applied(t, first)
	startSubagent(t, s, first, "t1", "Fix the parser")
	if err := switcher(t, s).SwitchProfile("b", true, true); err != nil {
		t.Fatal(err)
	}
	if moved := carriedBy(t, c); moved != [3]string{"a", "b", "a-native"} {
		t.Fatalf("carried %v", moved)
	}
	changed := receive(t, s, "profile_changed")
	second := <-c.opened
	if second.Open.Resume != "a-native" || second.Open.Env[0] != "ACCOUNT=b" {
		t.Fatalf("not resumed on b: %+v", second.Open)
	}
	if !strings.Contains(string(changed.Data), `"resumed":true`) {
		t.Fatalf("switch does not say it resumed: %s", changed.Data)
	}
	handoff := applied(t, second).Text
	if strings.Contains(handoff, "Finish the build") || !strings.Contains(handoff, "resumed natively") || !strings.Contains(handoff, "Fix the parser") || !strings.Contains(handoff, "RUNNER EVIDENCE") {
		t.Fatalf("wrong checkpoint for a resumed conversation:\n%s", handoff)
	}
	var saved durable
	if err := json.Unmarshal(s.(*session).stateJSON(), &saved); err != nil || !saved.Resumed {
		t.Fatalf("resumption not durable: %+v %v", saved, err)
	}
}

// A conversation that cannot be carried, or whose resumption fails, starts
// from the portable checkpoint as before.
func TestSwitchFallsBackToTheCheckpoint(t *testing.T) {
	for name, c := range map[string]carrier{"carry fails": {carryErr: errors.New("no transcript")}, "resume fails": {failResume: true}} {
		t.Run(name, func(t *testing.T) {
			s, c := carrying(t, c)
			first := <-c.opened
			if _, err := s.Apply(context.Background(), agent.Operation{ID: "one", Kind: agent.Message, Text: "Finish the build"}); err != nil {
				t.Fatal(err)
			}
			applied(t, first)
			if err := switcher(t, s).SwitchProfile("b", true, false); err != nil {
				t.Fatal(err)
			}
			carriedBy(t, c)
			changed := receive(t, s, "profile_changed")
			second := <-c.opened
			if second.Open.Resume != "" || strings.Contains(string(changed.Data), "resumed") {
				t.Fatalf("claims a resumption: %+v %s", second.Open, changed.Data)
			}
			if handoff := applied(t, second).Text; !strings.Contains(handoff, "Finish the build") || !strings.Contains(handoff, "portable conversation checkpoint") {
				t.Fatalf("checkpoint lost the history:\n%s", handoff)
			}
		})
	}
}
