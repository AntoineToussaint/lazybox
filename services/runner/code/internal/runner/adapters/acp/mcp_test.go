package acp

import (
	"encoding/json"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

// session/new takes the person's servers in ACP's shape: a local one for
// every agent, a remote one only when the agent names its transport.
func TestSessionGetsTheMCPServersItsAgentCanReach(t *testing.T) {
	servers := []agent.MCPServer{
		{Name: "files", Transport: agent.MCPStdio, Command: "/bin/files", Env: map[string]string{"B": "2", "A": "1"}},
		{Name: "tracker", Transport: agent.MCPHTTP, URL: "https://mcp.example/mcp", Headers: map[string]string{"Authorization": "Bearer t"}},
		{Name: "legacy", Transport: agent.MCPSSE, URL: "https://mcp.example/sse"},
	}
	for want, caps := range map[string][2]bool{
		`[{"args":[],"command":"/bin/files","env":[{"name":"A","value":"1"},{"name":"B","value":"2"}],"name":"files"}]`: {false, false},
		`[{"args":[],"command":"/bin/files","env":[{"name":"A","value":"1"},{"name":"B","value":"2"}],"name":"files"},{"headers":[{"name":"Authorization","value":"Bearer t"}],"name":"tracker","type":"http","url":"https://mcp.example/mcp"},{"headers":[],"name":"legacy","type":"sse","url":"https://mcp.example/sse"}]`: {true, true},
	} {
		got, err := json.Marshal(mcpServers(servers, caps[0], caps[1]))
		if err != nil || string(got) != want {
			t.Errorf("http %v sse %v:\n got %s\nwant %s", caps[0], caps[1], got, want)
		}
	}
	if got, _ := json.Marshal(mcpServers(nil, true, true)); string(got) != "[]" {
		t.Fatalf("no servers is %s; session/new requires the list", got)
	}
}
