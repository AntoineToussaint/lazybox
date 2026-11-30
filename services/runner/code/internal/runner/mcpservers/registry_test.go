package mcpservers

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

func open(t *testing.T) (*Registry, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "state", "mcp-servers.json")
	r, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return r, path
}

// A saved server is kept in an owner-only file and is there after a restart;
// only the enabled ones are given to agents.
func TestRegistryKeepsServersAcrossRestartsInAnOwnerOnlyFile(t *testing.T) {
	r, path := open(t)
	if _, err := r.Save(Server{Name: "tracker", Transport: agent.MCPHTTP, URL: "https://mcp.example/mcp", Headers: map[string]string{"Authorization": "Bearer secret"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Save(Server{Name: "Files", Command: "npx", Args: []string{"-y", "files"}, Env: map[string]string{"ROOT": "/srv"}}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("registry file: %v %v", info, err)
	}
	if err = r.SetDisabled("tracker", true); err != nil {
		t.Fatal(err)
	}
	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	servers := again.Servers()
	if len(servers) != 2 || servers[0].Name != "Files" || servers[0].Transport != agent.MCPStdio || servers[1].Name != "tracker" || !servers[1].Disabled {
		t.Fatalf("servers after a restart: %+v", servers)
	}
	want := []agent.MCPServer{{Name: "Files", Transport: agent.MCPStdio, Command: "npx", Args: []string{"-y", "files"}, Env: map[string]string{"ROOT": "/srv"}}}
	if got := again.EnabledFor("codex"); !reflect.DeepEqual(got, want) {
		t.Fatalf("enabled servers: %+v", got)
	}
	if err = again.Remove("Files"); err != nil {
		t.Fatal(err)
	}
	if err = again.Remove("Files"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("removing a server twice: %v", err)
	}
}

// A client never sees a value, so an edit sends the names with empty values:
// those keep what was saved, and a name left out is dropped.
func TestSaveKeepsTheValuesAnEditLeavesEmpty(t *testing.T) {
	r, _ := open(t)
	if _, err := r.Save(Server{Name: "files", Command: "npx", Env: map[string]string{"TOKEN": "secret", "OLD": "gone"}}); err != nil {
		t.Fatal(err)
	}
	saved, err := r.Save(Server{Name: "files", Command: "/usr/local/bin/files", Env: map[string]string{"TOKEN": "", "NEW": "value", "EMPTY": ""}})
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"TOKEN": "secret", "NEW": "value"}; !reflect.DeepEqual(saved.Env, want) || saved.Command != "/usr/local/bin/files" {
		t.Fatalf("edited server: %+v", saved)
	}
	if len(r.Servers()) != 1 {
		t.Fatalf("an edit added a server: %+v", r.Servers())
	}
}

// A server is for every agent, or for the agents the person names: one list,
// and each agent gets its part of it.
func TestAServerGoesToTheAgentsItIsFor(t *testing.T) {
	r, _ := open(t)
	for _, s := range []Server{
		{Name: "everyone", Command: "a"},
		{Name: "claude-only", Command: "b", Agents: []string{"claude"}},
		{Name: "two", Command: "c", Agents: []string{"codex", "acp:gemini", " codex "}},
		{Name: "off", Command: "d", Agents: []string{"claude"}, Disabled: true},
	} {
		if _, err := r.Save(s); err != nil {
			t.Fatal(err)
		}
	}
	names := func(provider string) string {
		out := []string{}
		for _, s := range r.EnabledFor(provider) {
			out = append(out, s.Name)
		}
		return strings.Join(out, ",")
	}
	for provider, want := range map[string]string{"claude": "claude-only,everyone", "codex": "everyone,two", "acp:gemini": "everyone,two", "acp:goose": "everyone"} {
		if got := names(provider); got != want {
			t.Errorf("%s gets %s, want %s", provider, got, want)
		}
	}
	if saved := r.Servers()[3]; !reflect.DeepEqual(saved.Agents, []string{"acp:gemini", "codex"}) {
		t.Fatalf("the agents of a server are kept once each, sorted: %+v", saved)
	}
	if _, err := r.Save(Server{Name: "x", Command: "x", Agents: []string{"gpt"}}); err == nil {
		t.Fatal("a server was saved for an agent that does not exist")
	}
}

func TestSaveRefusesWhatNoAgentCouldRun(t *testing.T) {
	r, _ := open(t)
	if _, err := r.Save(Server{Name: "files", Command: "npx"}); err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]Server{
		"a reserved name":             {Name: "lazybox_browser", Command: "x"},
		"a name with a dot":           {Name: "a.b", Command: "x"},
		"no command":                  {Name: "x", Transport: agent.MCPStdio},
		"a remote server with a file": {Name: "x", Transport: agent.MCPHTTP, URL: "file:///etc/passwd"},
		"a remote server's command":   {Name: "x", Transport: agent.MCPHTTP, URL: "https://a.example", Command: "sh"},
		"a local server's URL":        {Name: "x", Command: "sh", URL: "https://a.example"},
		"an unknown transport":        {Name: "x", Transport: "pipe", Command: "sh"},
		"a header that splits":        {Name: "x", Transport: agent.MCPSSE, URL: "https://a.example", Headers: map[string]string{"A": "b\r\nC: d"}},
		"an environment name":         {Name: "x", Command: "sh", Env: map[string]string{"A=B": "c"}},
		"a name in another case":      {Name: "FILES", Command: "x"},
	} {
		if _, err := r.Save(s); err == nil {
			t.Errorf("%s was saved", name)
		}
	}
	if len(r.Servers()) != 1 {
		t.Fatalf("a refused server was kept: %+v", r.Servers())
	}
	if _, err := r.Save(Server{Name: "lazybox", Command: "x"}); err == nil || !strings.Contains(err.Error(), "Lazybox keeps") {
		t.Fatalf("reserved name error: %v", err)
	}
}
