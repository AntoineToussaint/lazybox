package codex

import (
	"encoding/json"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

// A thread is started with the person's servers as [mcp_servers.<name>]
// overrides, the name bare (app-server reads no quoting in a key), beside
// the reasoning effort. Codex has no SSE transport: that server is left out.
func TestThreadStartsWithThePersonsMCPServers(t *testing.T) {
	params := threadParams(agent.Open{Cwd: "/w", Effort: "high", MCPServers: []agent.MCPServer{
		{Name: "files", Transport: agent.MCPStdio, Command: "npx", Args: []string{"-y", "files"}, Env: map[string]string{"ROOT": "/srv"}},
		{Name: "tracker", Transport: agent.MCPHTTP, URL: "https://mcp.example/mcp", Headers: map[string]string{"Authorization": "Bearer t"}},
		{Name: "legacy", Transport: agent.MCPSSE, URL: "https://mcp.example/sse"},
	}})
	got, err := json.Marshal(params["config"])
	want := `{"mcp_servers.files":{"args":["-y","files"],"command":"npx","enabled":true,"env":{"ROOT":"/srv"}},"mcp_servers.tracker":{"enabled":true,"http_headers":{"Authorization":"Bearer t"},"url":"https://mcp.example/mcp"},"model_reasoning_effort":"high"}`
	if err != nil || string(got) != want {
		t.Fatalf("config:\n got %s\nwant %s", got, want)
	}
	if _, set := threadParams(agent.Open{Cwd: "/w"})["config"]; set {
		t.Fatal("a thread with nothing to override was given a config")
	}
}

// A thread re-attached after a Runner restart keeps the names of the servers
// it was started with, whatever the registry holds by then: /mcp files a
// server the person has since removed under theirs, not under Codex's own.
func TestAReattachedThreadKeepsTheServersItStartedWith(t *testing.T) {
	now := []agent.MCPServer{{Name: "new"}}
	if got := startedWith([]string{"tracker"}, now); !got["tracker"] || got["new"] {
		t.Fatalf("kept names lost: %v", got)
	}
	if got := startedWith([]string{}, now); len(got) != 0 {
		t.Fatalf("a thread started with none got %v", got)
	}
	// A thread kept before the names were: the registry as it is now.
	if got := startedWith(nil, now); !got["new"] {
		t.Fatalf("an older thread got %v", got)
	}
	if got := sortedNames(map[string]bool{"b": true, "a": true}); len(got) != 2 || got[0] != "a" {
		t.Fatalf("names %v", got)
	}
}
