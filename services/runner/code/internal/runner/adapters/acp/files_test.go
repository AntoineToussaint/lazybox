package acp

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

// An ACP agent reports one call in several updates. Each file the call reads
// or changes is stated once, on the first event that names it: a reader that
// counts the files of every event counts each file of a call once.
func TestToolCallsStateEachFileOnce(t *testing.T) {
	edit := func(path string) agent.ToolFile { return agent.ToolFile{Path: path, Kind: "edit"} }
	for _, tc := range []struct {
		name    string
		updates []string
		want    [][]agent.ToolFile // per emitted event
	}{
		{"a read reported in three updates", []string{
			`{"sessionUpdate":"tool_call","toolCallId":"r","kind":"read","status":"pending","locations":[{"path":"/w/a.go"}]}`,
			`{"sessionUpdate":"tool_call_update","toolCallId":"r","status":"in_progress"}`,
			`{"sessionUpdate":"tool_call_update","toolCallId":"r","status":"completed"}`,
		}, [][]agent.ToolFile{{{Path: "/w/a.go", Kind: "read"}}, nil, nil}},
		{"a path first named by the input, then by a location", []string{
			`{"sessionUpdate":"tool_call","toolCallId":"i","kind":"read","rawInput":{"path":"/w/a.go"}}`,
			`{"sessionUpdate":"tool_call_update","toolCallId":"i","locations":[{"path":"/w/a.go","line":3}]}`,
		}, [][]agent.ToolFile{{{Path: "/w/a.go", Kind: "read"}}, nil}},
		{"an edit of several files, the second arriving later", []string{
			`{"sessionUpdate":"tool_call","toolCallId":"e","kind":"edit","content":[{"type":"diff","path":"/w/a.go","oldText":"a","newText":"b"}]}`,
			`{"sessionUpdate":"tool_call_update","toolCallId":"e","status":"completed","content":[{"type":"diff","path":"/w/a.go","oldText":"a","newText":"b"},{"type":"diff","path":"/w/new.go","newText":"n"}]}`,
		}, [][]agent.ToolFile{{edit("/w/a.go")}, {edit("/w/new.go")}}},
		{"a deletion and a move change their file", []string{
			`{"sessionUpdate":"tool_call","toolCallId":"d","kind":"delete","locations":[{"path":"/w/old.go"}]}`,
			`{"sessionUpdate":"tool_call","toolCallId":"m","kind":"move","rawInput":{"path":"/w/from.go"}}`,
		}, [][]agent.ToolFile{{edit("/w/old.go")}, {edit("/w/from.go")}}},
		{"a search, a command and a call with no path state none", []string{
			`{"sessionUpdate":"tool_call","toolCallId":"s","kind":"search","rawInput":{"pattern":"x","path":"/w"}}`,
			`{"sessionUpdate":"tool_call","toolCallId":"x","kind":"execute","rawInput":{"command":"cat /w/a.go"},"locations":[{"path":"/w/a.go"}]}`,
			`{"sessionUpdate":"tool_call","toolCallId":"n","kind":"read"}`,
		}, [][]agent.ToolFile{nil, nil, nil}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &session{calls: map[string]*toolCall{}}
			var got [][]agent.ToolFile
			for _, update := range tc.updates {
				s.update(json.RawMessage(`{"update":`+update+`}`), func(ev agent.Event) {
					var call struct {
						Files []agent.ToolFile `json:"files"`
					}
					if ev.Type != "tool_activity" || json.Unmarshal(ev.Data, &call) != nil {
						t.Fatalf("event: %+v", ev)
					}
					got = append(got, call.Files)
				}, func(string, string) {}, func() {})
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("files per event: %+v, want %+v", got, tc.want)
			}
		})
	}
}

// A multi-file edit is shaped {"changes": […]}, unlike Codex's bare list: a
// reader of the input would have to know both. The files are stated beside it.
func TestAMultiFileEditStatesItsFilesBesideItsInput(t *testing.T) {
	s := &session{calls: map[string]*toolCall{}}
	call := s.merge(json.RawMessage(`{"toolCallId":"e","kind":"edit","content":[{"type":"diff","path":"/w/a.go","oldText":"a","newText":"b"},{"type":"diff","path":"/w/b.go","oldText":"c","newText":"d"}]}`))
	var out struct {
		Name  string
		Input struct{ Changes []struct{ Path string } }
		Files []agent.ToolFile
	}
	if err := json.Unmarshal(s.normalized(call), &out); err != nil || out.Name != "File changes" || len(out.Input.Changes) != 2 {
		t.Fatalf("shape: %+v %v", out, err)
	}
	if want := []agent.ToolFile{{Path: "/w/a.go", Kind: "edit"}, {Path: "/w/b.go", Kind: "edit"}}; !reflect.DeepEqual(out.Files, want) {
		t.Fatalf("files: %+v", out.Files)
	}
}
