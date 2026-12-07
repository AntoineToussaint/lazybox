package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

type fakeMCP struct{ asked []string }

func (f *fakeMCP) GetMcpHeaders(_ context.Context, r *connect.Request[pb.GetMcpHeadersRequest]) (*connect.Response[pb.McpHeaders], error) {
	f.asked = append(f.asked, r.Msg.Name)
	if r.Msg.Name != "notion" {
		return nil, connect.NewError(connect.CodePermissionDenied, nil)
	}
	return connect.NewResponse(&pb.McpHeaders{Headers: []*pb.McpPair{{Name: "Authorization", Value: "Bearer fresh"}}}), nil
}

// Claude Code reads the helper's stdout as one JSON object of headers.
func TestMCPHeadersPrintsOneJSONObject(t *testing.T) {
	f := &fakeMCP{}
	var out bytes.Buffer
	if err := mcpCommand(context.Background(), f, []string{"headers", "notion"}, &out); err != nil {
		t.Fatal(err)
	}
	var headers map[string]string
	if err := json.Unmarshal(out.Bytes(), &headers); err != nil || headers["Authorization"] != "Bearer fresh" || len(headers) != 1 {
		t.Fatalf("printed %q (%v)", out.String(), err)
	}
}

// A refusal prints nothing on stdout: Claude would read it as headers.
func TestMCPHeadersRefusedPrintsNothing(t *testing.T) {
	f := &fakeMCP{}
	var out bytes.Buffer
	if err := mcpCommand(context.Background(), f, []string{"headers", "other"}, &out); err == nil || out.Len() != 0 {
		t.Fatalf("err %v, printed %q", err, out.String())
	}
	if err := mcpCommand(context.Background(), f, []string{"headers"}, &out); err == nil || !strings.Contains(err.Error(), "Usage") || len(f.asked) != 1 {
		t.Fatalf("usage: %v, asked %v", err, f.asked)
	}
}
