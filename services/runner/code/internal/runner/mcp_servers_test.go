package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/mcpservers"
)

// The person's MCP servers belong to the Runner, not to a provider: an agent
// of any provider is opened with the enabled ones, a reviewer and an
// assistant with none, and a change reaches the agents started afterwards.
func TestAgentsAreOpenedWithThePersonsMCPServers(t *testing.T) {
	b, err := New(Config{State: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	fake := &agenttest.Adapter{}
	b.Adapters["codex"] = fake
	if _, err = b.OpenEmptyWorkspace("codex-default", accounts.Options{}, "direct"); err != nil {
		t.Fatal(err)
	}
	if len(fake.Session.Open.MCPServers) != 0 {
		t.Fatalf("an agent got servers nobody added: %+v", fake.Session.Open.MCPServers)
	}
	if err = b.SaveMCPServer(mcpservers.Server{Name: "tracker", Transport: agent.MCPHTTP, URL: "https://mcp.example/mcp", Headers: map[string]string{"Authorization": "Bearer t"}}); err != nil {
		t.Fatal(err)
	}
	if err = b.SaveMCPServer(mcpservers.Server{Name: "off", Command: "off-mcp", Disabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err = b.OpenEmptyWorkspace("codex-default", accounts.Options{}, "direct"); err != nil {
		t.Fatal(err)
	}
	got := fake.Session.Open.MCPServers
	if len(got) != 1 || got[0].Name != "tracker" || got[0].URL != "https://mcp.example/mcp" || got[0].Headers["Authorization"] != "Bearer t" {
		t.Fatalf("a coding agent was opened with %+v", got)
	}
	for _, purpose := range []string{agent.Reviewer, agent.Help, agent.Planning, agent.Summary, "unknown"} {
		if servers := b.mcpServersFor(purpose, "claude"); len(servers) != 0 {
			t.Errorf("a %s agent gets %+v", purpose, servers)
		}
	}
	for _, purpose := range []string{"", agent.Coding, agent.Artifact} {
		if servers := b.mcpServersFor(purpose, "claude"); len(servers) != 1 {
			t.Errorf("a %q agent gets %+v", purpose, servers)
		}
	}
	// A server for Claude alone is not given to a Codex agent.
	if err = b.SaveMCPServer(mcpservers.Server{Name: "claude-only", Command: "x", Agents: []string{"claude"}}); err != nil {
		t.Fatal(err)
	}
	if _, err = b.OpenEmptyWorkspace("codex-default", accounts.Options{}, "direct"); err != nil {
		t.Fatal(err)
	}
	if got = fake.Session.Open.MCPServers; len(got) != 1 || got[0].Name != "tracker" {
		t.Fatalf("a Codex agent was opened with %+v", got)
	}
	if servers := b.mcpServersFor(agent.Coding, "claude"); len(servers) != 2 {
		t.Fatalf("a Claude agent gets %+v", servers)
	}
	if err = b.RemoveMCPServer("claude-only"); err != nil {
		t.Fatal(err)
	}
	if err = b.SetMCPServerDisabled("tracker", true); err != nil {
		t.Fatal(err)
	}
	if servers := b.mcpServersFor(agent.Coding, "claude"); len(servers) != 0 {
		t.Fatalf("a server turned off is still given: %+v", servers)
	}
	if err = b.RemoveMCPServer("nothing"); err == nil {
		t.Fatal("removed a server that is not there")
	}
}

// A server of the person's own Claude Code configuration is imported with
// its values, read on the Runner; without Config.MCPEnvironment nothing of
// the machine's configuration is read at all.
func TestImportCopiesAFoundServerWithItsValues(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{"mcpServers": {"devbox": {"command": "devbox-mcp", "env": {"TOKEN": "secret"}}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	isolated, err := New(Config{State: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer isolated.Close()
	t.Setenv("HOME", home)
	if catalog, err := isolated.MCPCatalog(); err != nil || len(catalog.Found) != 0 {
		t.Fatalf("a Runner told no environment found %+v, %v", catalog.Found, err)
	}
	b, err := New(Config{State: t.TempDir(), MCPEnvironment: func(name string) string { return map[string]string{"HOME": home}[name] }})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	catalog, err := b.MCPCatalog()
	if err != nil || len(catalog.Found) != 1 || len(catalog.Servers) != 0 {
		t.Fatalf("catalog %+v, %v", catalog, err)
	}
	if err = b.ImportMCPServer(catalog.Found[0].Key()); err != nil {
		t.Fatal(err)
	}
	servers := b.mcpServersFor(agent.Coding, "claude")
	if len(servers) != 1 || servers[0].Name != "devbox" || servers[0].Command != "devbox-mcp" || servers[0].Env["TOKEN"] != "secret" {
		t.Fatalf("imported %+v", servers)
	}
	if err = b.ImportMCPServer(catalog.Found[0].Key()); err == nil {
		t.Fatal("imported the same server twice")
	}
	// A name Lazybox has in another case is the same name: Save would refuse it, so Import says so first.
	if err = b.RemoveMCPServer("devbox"); err != nil {
		t.Fatal(err)
	}
	if err = b.SaveMCPServer(mcpservers.Server{Name: "DevBox", Command: "mine"}); err != nil {
		t.Fatal(err)
	}
	if err = b.ImportMCPServer(catalog.Found[0].Key()); err == nil || !strings.Contains(err.Error(), "already has an MCP server named DevBox") {
		t.Fatalf("imported over a name in another case: %v", err)
	}
	if err = b.ImportMCPServer("claude\x1fnowhere\x1f\x1fgone"); err == nil {
		t.Fatal("imported a server that is not in any configuration")
	}
}
