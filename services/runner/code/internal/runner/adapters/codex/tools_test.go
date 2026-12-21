package codex

import (
	"encoding/json"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"reflect"
	"strings"
	"testing"
)

func TestToolItemsNormalizeAtProviderBoundary(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		done bool
		want string
	}{
		{`{"item":{"id":"cmd","type":"commandExecution","command":"echo fixture"}}`, false, `"status":"running"`},
		{`{"item":{"id":"cmd","type":"commandExecution","aggregatedOutput":"fixture","exitCode":0}}`, true, `"status":"completed"`},
		{`{"item":{"id":"cmd","type":"commandExecution","exitCode":1}}`, true, `"status":"failed"`},
		{`{"item":{"id":"mcp","type":"mcpToolCall","tool":"read","error":{"message":"failed"}}}`, true, `"status":"failed"`},
		// A command line says how it ended, how long it took, where, and what it read.
		{`{"item":{"id":"cmd","type":"commandExecution","command":"cat a.go","cwd":"/w","exitCode":0,"durationMs":4200,"commandActions":[{"type":"read","command":"cat a.go","name":"a.go","path":"/w/a.go"}]}}`, true, `"actions":[{"type":"read","command":"cat a.go","name":"a.go","path":"/w/a.go"}],"cwd":"/w","durationMs":4200,"exitCode":0`},
	} {
		got, err := normalizedToolCall(json.RawMessage(tc.raw), tc.done)
		if err != nil || !strings.Contains(string(got), tc.want) || !strings.Contains(string(got), `"type":"tool_call"`) {
			t.Fatal(string(got), err)
		}
	}
	for _, kind := range []string{"reasoning", "agentMessage", "future"} {
		got, err := normalizedToolCall(json.RawMessage(`{"item":{"id":"secret","type":"`+kind+`","text":"PRIVATE"}}`), true)
		if err != nil || len(got) != 0 {
			t.Fatal(string(got), err)
		}
	}
}
func TestSubAgentCallCarriesItsBriefAndReceivers(t *testing.T) {
	got, err := normalizedToolCall(json.RawMessage(`{"item":{"id":"call","type":"collabAgentToolCall","tool":"spawnAgent","status":"inProgress","prompt":"Audit the reader","receiverThreadIds":["child"]}}`), false)
	if err != nil {
		t.Fatal(err)
	}
	var call struct {
		Name  string
		Input map[string]any
	}
	if err = json.Unmarshal(got, &call); err != nil || call.Name != "spawnAgent" || call.Input["prompt"] != "Audit the reader" || call.Input["tool"] != "spawnAgent" {
		t.Fatalf("%s %v", got, err)
	}
	if receivers, _ := call.Input["receiverThreadIds"].([]any); len(receivers) != 1 || receivers[0] != "child" {
		t.Fatalf("%s", got)
	}
}
func TestLargeToolOutputIsBoundedBeforeJournaling(t *testing.T) {
	raw, _ := json.Marshal(map[string]any{"item": map[string]any{"id": "large", "type": "commandExecution", "aggregatedOutput": strings.Repeat("x", 1000000)}})
	output, err := normalizedToolCall(raw, true)
	if err != nil || len(output) > 34000 || !strings.Contains(string(output), "Tool preview truncated") {
		t.Fatal(len(output), err)
	}
}

func TestPlanUpdatesAreOneChecklistPerTurn(t *testing.T) {
	got := string(planToolCall(json.RawMessage(`{"threadId":"t","turnId":"turn-1","explanation":"Two steps","plan":[{"step":"Read","status":"completed"},{"step":"Fix","status":"inProgress"}]}`)))
	want := `{"id":"plan:turn-1","input":{"explanation":"Two steps","plan":[{"step":"Read","status":"completed"},{"step":"Fix","status":"inProgress"}]},"name":"update_plan","status":"completed","type":"tool_call"}`
	if got != want {
		t.Fatal(got)
	}
	if planToolCall(json.RawMessage(`{"turnId":"turn-1","plan":null}`)) != nil {
		t.Fatal("an empty plan is not a call")
	}
}

func TestManagedCommandApprovalDependsOnAction(t *testing.T) {
	for _, action := range []string{"actions", "read", "tail", "wait", "start", "start_action", "cancel", "unknown", ""} {
		args := json.RawMessage(`{"action":"` + action + `"}`)
		wantApproval := action != "actions" && action != "read" && action != "tail" && action != "wait"
		if got := toolApproval("lazybox_command", args) != ""; got != wantApproval {
			t.Errorf("action %q: approval = %v, want %v", action, got, wantApproval)
		}
	}
	if toolApproval("lazybox_command", json.RawMessage(`{`)) == "" {
		t.Fatal("malformed arguments bypass approval")
	}
}

func TestConsultantToolsExposeOnlyItsAssignedReview(t *testing.T) {
	tools := dynamicTools(agent.Consultant, true)
	if len(tools) != 1 || tools[0]["name"] != agent.MissionReviewTool {
		t.Fatal(tools)
	}
}

// An item states the files it reads or changes as it starts, from the whole
// item: a reader needs no Codex semantics, and a change too large for the
// preview still names every file.
func TestStartingItemsStateTheirFiles(t *testing.T) {
	files := func(raw string, done bool) []agent.ToolFile {
		t.Helper()
		got, err := normalizedToolCall(json.RawMessage(raw), done)
		var call struct {
			Input json.RawMessage
			Files []agent.ToolFile
		}
		if err != nil || json.Unmarshal(got, &call) != nil {
			t.Fatal(string(got), err)
		}
		return call.Files
	}
	edit := func(path string) agent.ToolFile { return agent.ToolFile{Path: path, Kind: "edit"} }
	change := `{"item":{"id":"fc","type":"fileChange","changes":[{"path":"/w/a.go","kind":"update","diff":"@@"},{"path":"/w/b.go","kind":"add","diff":"@@"}]}}`
	if got, want := files(change, false), []agent.ToolFile{edit("/w/a.go"), edit("/w/b.go")}; !reflect.DeepEqual(got, want) {
		t.Fatalf("a change: %+v", got)
	}
	// Stated once: the completed item repeats its changes, not its files.
	if got := files(change, true); got != nil {
		t.Fatalf("a completed change states its files again: %+v", got)
	}
	// Past the preview bound the input is cut to text; the files are not.
	large := `{"item":{"id":"big","type":"fileChange","changes":[{"path":"/w/big.go","kind":"update","diff":"` + strings.Repeat("x", 40000) + `"},{"path":"/w/after.go","kind":"add","diff":""}]}}`
	out, _ := normalizedToolCall(json.RawMessage(large), false)
	if !strings.Contains(string(out), "[Tool preview truncated]") {
		t.Fatal("the fixture's input was not cut")
	}
	if got, want := files(large, false), []agent.ToolFile{edit("/w/big.go"), edit("/w/after.go")}; !reflect.DeepEqual(got, want) {
		t.Fatalf("a large change: %+v", got)
	}
	// What Codex parsed a command as reading, named from where it ran; a
	// search or a listing names no file.
	command := `{"item":{"id":"cmd","type":"commandExecution","command":"cat a.go b.go","cwd":"/w/api","commandActions":[{"type":"read","name":"a.go","path":"/w/api/a.go"},{"type":"read","name":"b.go","path":"b.go"},{"type":"search","query":"x","path":"/w"},{"type":"listFiles","path":"/w"}]}}`
	if got, want := files(command, false), []agent.ToolFile{{Path: "/w/api/a.go", Kind: "read"}, {Path: "/w/api/b.go", Kind: "read"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("a command's reads: %+v", got)
	}
	if got := files(`{"item":{"id":"cmd","type":"commandExecution","command":"make"}}`, false); got != nil {
		t.Fatalf("a command that reads nothing: %+v", got)
	}
	// Only a single unknown command action gets the fallback. Keep the
	// provider's structured reads in preference to any script text.
	unknown := `{"item":{"id":"cmd","type":"commandExecution","command":"pwd; cat ignored.go","cwd":"/w/api","commandActions":[{"type":"unknown","command":"pwd; cat a.go a.go"}]}}`
	if got, want := files(unknown, false), []agent.ToolFile{{Path: "/w/api/a.go", Kind: "read"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("unknown action: %+v", got)
	}
	if got := files(unknown, true); got != nil {
		t.Fatalf("repeated on completion: %+v", got)
	}
	mixed := strings.Replace(unknown, `[{`, `[{"type":"read","path":"b.go"},{`, 1)
	if got, want := files(mixed, false), []agent.ToolFile{{Path: "/w/api/b.go", Kind: "read"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("mixed actions: %+v", got)
	}
	if got := files(strings.Replace(unknown, "commandExecution", "mcpToolCall", 1), false); got != nil {
		t.Fatalf("not a shell item: %+v", got)
	}
}

func TestCommandHostFailureSurvivesEmptyOutput(t *testing.T) {
	raw := json.RawMessage(`{"item":{"id":"cmd","type":"commandExecution","status":"failed","aggregatedOutput":"","error":{"message":"codex-code-mode-host missing"}}}`)
	data, err := normalizedToolCall(raw, true)
	var call struct{ Status, Output string }
	if err != nil || json.Unmarshal(data, &call) != nil || call.Status != "failed" || call.Output != "codex-code-mode-host missing" {
		t.Fatalf("%s %v", data, err)
	}
	events := collaborationEvents(json.RawMessage(`{"item":{"type":"collabAgentToolCall","agentsStates":{"child":{"status":"errored","message":"host missing"}}}}`), "root")
	if len(events) != 1 || events[0].Status != "failed" || string(events[0].Data) != `{"error":"host missing"}` {
		t.Fatal(events)
	}
}
