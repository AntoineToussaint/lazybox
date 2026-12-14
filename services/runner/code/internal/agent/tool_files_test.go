package agent

import (
	"reflect"
	"strings"
	"testing"
)

// What an emitter may state on a tool_call event, and what a reader accepts.
func TestToolFilesKeepsWhatNamesAFile(t *testing.T) {
	read := func(path string) ToolFile { return ToolFile{Path: path, Kind: "read"} }
	got := ToolFiles([]ToolFile{
		read("/w/a.go"), {Path: "/w/a.go", Kind: "edit"}, read("/w/a.go"), // once for a kind
		read(""), {Path: "/w/x", Kind: "delete"}, // names nothing, or a kind no reader knows
		read("/" + strings.Repeat("p", ToolFilePathLimit)), // cut, it would name another file
	})
	if want := []ToolFile{read("/w/a.go"), {Path: "/w/a.go", Kind: "edit"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("files: %+v", got)
	}
	many := make([]ToolFile, 0, ToolFilesLimit+40)
	for i := range ToolFilesLimit + 40 {
		many = append(many, read("/w/"+strings.Repeat("f", i+1)))
	}
	if got := ToolFiles(many); len(got) != ToolFilesLimit || got[0] != many[0] {
		t.Fatalf("%d files kept", len(got))
	}
	if got := ToolFiles(nil); got != nil {
		t.Fatalf("no file: %+v", got)
	}
}
