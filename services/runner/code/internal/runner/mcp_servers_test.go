package runner

import (
	"context"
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

// A server Lazybox signed in to reaches every provider with a token valid
// when the agent starts; Claude also gets the headers helper that asks the
// Runner again on every connection. Only an agent given the server gets an
// answer from the helper.
func TestSignedInServersReachEveryProviderWithAFreshToken(t *testing.T) {
	state := t.TempDir()
	tokens := `{"notion": {"accessToken": "now", "clientId": "c", "tokenUrl": "https://t", "url": "https://mcp.notion.com/mcp"}}`
	if err := os.WriteFile(filepath.Join(state, "mcp-sign-ins.json"), []byte(tokens), 0600); err != nil {
		t.Fatal(err)
	}
	cli := t.TempDir()
	b, err := New(Config{State: state, CLIDir: cli})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if err = b.AddMCPPreset("notion"); err != nil {
		t.Fatal(err)
	}
	if err = b.AddMCPPreset("notion"); err == nil {
		t.Fatal("added a preset twice")
	}
	if err = b.SaveMCPServer(mcpservers.Server{Name: "claude-only", Command: "x", Agents: []string{"claude"}}); err != nil {
		t.Fatal(err)
	}
	for _, provider := range []string{"claude", "codex"} {
		var notion agent.MCPServer
		for _, s := range b.mcpServersFor(agent.Coding, provider) {
			if s.Name == "notion" {
				notion = s
			}
		}
		if notion.Headers["Authorization"] != "Bearer now" {
			t.Fatalf("%s got %+v", provider, notion)
		}
		if want := ""; provider == "claude" {
			want = filepath.Join(cli, "lazybox") + " mcp headers notion --url-sha256 " + mcpservers.URLFingerprint("https://mcp.notion.com/mcp")
			if notion.HeadersHelper != want {
				t.Fatalf("claude helper %q", notion.HeadersHelper)
			}
		} else if notion.HeadersHelper != want {
			t.Fatalf("%s got a helper %q", provider, notion.HeadersHelper)
		}
	}
	catalog, err := b.MCPCatalog()
	if err != nil || catalog.SignIn["notion"][0] != mcpservers.SignedIn || !catalog.PresetAdded["notion"] || catalog.PresetAdded["linear"] {
		t.Fatalf("catalog %+v, %v", catalog.SignIn, err)
	}
	if h, err := b.MCPHeaders(context.Background(), "", "notion", ""); err != nil || h["Authorization"] != "Bearer now" {
		t.Fatalf("owner asked: %v, %v", h, err)
	}
	fake := &agenttest.Adapter{}
	b.Adapters["codex"] = fake
	e, err := b.OpenEmptyWorkspace("codex-default", accounts.Options{}, "direct")
	if err != nil {
		t.Fatal(err)
	}
	started := mcpservers.URLFingerprint("https://mcp.notion.com/mcp")
	if h, err := b.MCPHeaders(context.Background(), e.ID, "notion", started); err != nil || h["Authorization"] != "Bearer now" {
		t.Fatalf("an agent given it asked: %v, %v", h, err)
	}
	if _, err := b.MCPHeaders(context.Background(), e.ID, "notion", ""); err == nil {
		t.Fatal("an agent got headers without naming the URL it started with")
	}
	if _, err := b.MCPHeaders(context.Background(), e.ID, "claude-only", started); err == nil {
		t.Fatal("a Codex agent got the headers of a server for Claude only")
	}
	if _, err := b.MCPHeaders(context.Background(), "nobody", "notion", started); err == nil {
		t.Fatal("an unknown agent got headers")
	}
	// The owner points notion elsewhere and signs in to the new server: the
	// running agent, reconnecting with the URL it started with, gets nothing,
	// so the new token never goes to the old address.
	if err = b.SaveMCPServer(mcpservers.Server{Name: "notion", Transport: agent.MCPHTTP, URL: "https://other.example/mcp", OAuth: true}); err != nil {
		t.Fatal(err)
	}
	b.MCPSignIns = signedIn(t, state, "notion", "https://other.example/mcp", "replacement")
	if h, err := b.MCPHeaders(context.Background(), e.ID, "notion", started); err == nil || h != nil || !strings.Contains(err.Error(), "changed since this agent started") {
		t.Fatalf("an agent started on the old URL got %v, %v", h, err)
	}
	if h, err := b.MCPHeaders(context.Background(), e.ID, "notion", mcpservers.URLFingerprint("https://other.example/mcp")); err != nil || h["Authorization"] != "Bearer replacement" {
		t.Fatalf("an agent started on the new URL got %v, %v", h, err)
	}
	if err = b.RemoveMCPServer("notion"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(state, "replacement-sign-ins.json"))
	if strings.Contains(string(data), "replacement") {
		t.Fatalf("a removed server kept its token: %s", data)
	}
}

// The person's own servers for every project reach agents as they are: no
// import, whichever subscription runs the agent. One project's servers, a
// name Lazybox keeps and the person's choice to turn this off keep them out.
func TestThePersonsOwnServersReachEveryAgent(t *testing.T) {
	home := t.TempDir()
	config := `{"mcpServers": {"devbox": {"command": "devbox-mcp"}, "shadowed": {"command": "theirs"}},
		"projects": {"/p": {"mcpServers": {"one-project": {"command": "p"}}}}}`
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	b, err := New(Config{State: t.TempDir(), MCPEnvironment: func(name string) string { return map[string]string{"HOME": home}[name] }})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if err = b.SaveMCPServer(mcpservers.Server{Name: "Shadowed", Command: "mine"}); err != nil {
		t.Fatal(err)
	}
	names := func() string {
		var out []string
		for _, s := range b.mcpServersFor(agent.Coding, "codex") {
			out = append(out, s.Name+"="+s.Command)
		}
		return strings.Join(out, ",")
	}
	if got := names(); got != "Shadowed=mine,devbox=devbox-mcp" {
		t.Fatalf("agents get %s", got)
	}
	catalog, err := b.MCPCatalog()
	if err != nil {
		t.Fatal(err)
	}
	inUse := 0
	for _, f := range catalog.Found {
		if catalog.InUse[f.Key()] {
			inUse++
			if f.Server.Name != "devbox" {
				t.Fatalf("%s shown as in use", f.Server.Name)
			}
		}
	}
	if inUse != 1 {
		t.Fatalf("%d found servers in use", inUse)
	}
	prefs := b.Preferences.Snapshot()
	prefs.IgnoreLocalMCP = true
	if err = b.Preferences.Save(prefs); err != nil {
		t.Fatal(err)
	}
	if got := names(); got != "Shadowed=mine" {
		t.Fatalf("with local servers turned off, agents get %s", got)
	}
}

// signedIn is a sign-in store holding one token for name at serverURL.
func signedIn(t *testing.T, dir, name, serverURL, token string) *mcpservers.SignIns {
	t.Helper()
	path := filepath.Join(dir, "replacement-sign-ins.json")
	data := `{"` + name + `": {"accessToken": "` + token + `", "clientId": "c", "tokenUrl": "https://t", "url": "` + serverURL + `"}}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := mcpservers.OpenSignIns(path)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
