package runner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/mcpservers"
)

// The person's MCP servers (mcpservers, MCP.md) are the Runner's, not a
// provider's: every agent that takes integrations is opened with the enabled
// ones, whichever provider and subscription runs it. A change reaches the
// agents started afterwards; a running agent keeps the servers it was
// started with.
//
// Three kinds reach an agent:
//   - the servers kept in Lazybox (Settings → MCP servers);
//   - the servers of the person's own Claude Code and Codex configuration
//     that are for every project, as they are, unless the person turned
//     that off or Lazybox keeps a server of the same name;
//   - for a server that signs in through the browser, the Runner's sign-in
//     (mcpservers.SignIns): a token valid when the agent starts, and for
//     Claude a headers helper (`lazybox mcp headers`) that asks the Runner
//     again whenever Claude connects, so a session outlives its token.

// MCPCatalog is what Settings → MCP servers shows: the servers Lazybox
// manages, the ones found in the person's own Claude Code and Codex
// configuration, and the presets.
type MCPCatalog struct {
	Servers []mcpservers.Server
	Found   []mcpservers.Found
	// InUse are the found servers agents are given as they are, by Key.
	InUse map[string]bool
	// SignIn is each OAuth server's sign-in state and last error, by name.
	SignIn      map[string][2]string
	Presets     []mcpservers.Preset
	PresetAdded map[string]bool
}

var errNoMCP = errors.New("MCP servers are unavailable on this Runner")

// mcpHeadersTimeout bounds a token refresh when an agent starts or asks.
const mcpHeadersTimeout = 15 * time.Second

// mcpServersFor are the servers an agent of purpose, run by provider, is
// opened with: the enabled ones that are for every agent or name its
// provider, then the person's own that Lazybox does not shadow.
func (b *Bench) mcpServersFor(purpose, provider string) []agent.MCPServer {
	if b.MCP == nil || !agent.TypeOf(purpose).Integrations {
		return nil
	}
	out := []agent.MCPServer{}
	for _, s := range b.MCP.Servers() {
		if !s.For(provider) {
			continue
		}
		server := s.Agent()
		if s.OAuth && b.MCPSignIns != nil {
			ctx, cancel := context.WithTimeout(b.ctxOrBackground(), mcpHeadersTimeout)
			headers, err := b.MCPSignIns.Header(ctx, s)
			cancel()
			if err == nil && len(headers) > 0 {
				if server.Headers == nil {
					server.Headers = map[string]string{}
				}
				for k, v := range headers {
					server.Headers[k] = v
				}
			}
			if provider == "claude" {
				server.HeadersHelper = b.mcpHeadersHelper(s)
			}
		}
		out = append(out, server)
	}
	for _, f := range b.localMCP() {
		out = append(out, f.Server.Agent())
	}
	return out
}

func (b *Bench) ctxOrBackground() context.Context {
	if b.ctx != nil {
		return b.ctx
	}
	return context.Background()
}

// mcpHeadersHelper is the command Claude runs for a signed-in server's
// headers: the CLI asks the Runner with the agent's own credential, naming
// the server and the URL the agent was given, so that a server changed or
// replaced since never gives its token to this session (MCPHeaders). Empty
// when the Runner does not know its CLI.
func (b *Bench) mcpHeadersHelper(s mcpservers.Server) string {
	if b.Config.CLIDir == "" {
		return ""
	}
	cli := filepath.Join(b.Config.CLIDir, "lazybox")
	if strings.ContainsAny(cli, " \t\n'\"\\$`") {
		return ""
	}
	return cli + " mcp headers " + s.Name + " --url-sha256 " + mcpservers.URLFingerprint(s.URL)
}

// localMCP are the servers of the person's own configuration agents are
// given as they are: for every project (not one project's .mcp.json),
// valid, and of a name Lazybox keeps no server of. The first of a name wins
// (Claude Code before Codex).
func (b *Bench) localMCP() []mcpservers.Found {
	if b.MCP == nil || (b.Preferences != nil && b.Preferences.Snapshot().IgnoreLocalMCP) {
		return nil
	}
	taken := map[string]bool{}
	for _, s := range b.MCP.Servers() {
		taken[strings.ToLower(s.Name)] = true
	}
	out := []mcpservers.Found{}
	for _, f := range b.discoverMCP() {
		name := strings.ToLower(f.Server.Name)
		if f.Project != "" || f.Source == mcpservers.SourceProject || taken[name] || f.Server.Validate() != nil {
			continue
		}
		taken[name] = true
		out = append(out, f)
	}
	return out
}

// discoverMCP reads the person's own configuration, located by
// Config.MCPEnvironment.
func (b *Bench) discoverMCP() []mcpservers.Found {
	if b.Config.MCPEnvironment == nil {
		return nil
	}
	return mcpservers.Discover(b.Config.MCPEnvironment)
}

// MCPCatalog lists the managed servers, the ones found on this computer and
// the presets.
func (b *Bench) MCPCatalog() (MCPCatalog, error) {
	if b.MCP == nil {
		return MCPCatalog{}, errNoMCP
	}
	c := MCPCatalog{Servers: b.MCP.Servers(), Found: b.discoverMCP(), InUse: map[string]bool{}, SignIn: map[string][2]string{}, Presets: mcpservers.Presets, PresetAdded: map[string]bool{}}
	for _, f := range b.localMCP() {
		c.InUse[f.Key()] = true
	}
	names := map[string]bool{}
	for _, s := range c.Servers {
		names[strings.ToLower(s.Name)] = true
		if b.MCPSignIns != nil {
			state, problem := b.MCPSignIns.State(s)
			c.SignIn[s.Name] = [2]string{state, problem}
		}
	}
	for _, p := range c.Presets {
		c.PresetAdded[p.ID] = names[strings.ToLower(p.Name)]
	}
	return c, nil
}

// SaveMCPServer adds or changes a server; new agents are given it.
func (b *Bench) SaveMCPServer(s mcpservers.Server) error {
	if b.MCP == nil {
		return errNoMCP
	}
	_, err := b.MCP.Save(s)
	return err
}

// RemoveMCPServer removes a server and its sign-in. Running agents keep it
// until they restart.
func (b *Bench) RemoveMCPServer(name string) error {
	if b.MCP == nil {
		return errNoMCP
	}
	if err := noSuchMCP(b.MCP.Remove(name)); err != nil {
		return err
	}
	if b.MCPSignIns != nil {
		return b.MCPSignIns.Forget(name)
	}
	return nil
}

// SetMCPServerDisabled turns a server off or on for new agents.
func (b *Bench) SetMCPServerDisabled(name string, disabled bool) error {
	if b.MCP == nil {
		return errNoMCP
	}
	return noSuchMCP(b.MCP.SetDisabled(name, disabled))
}

// ImportMCPServer copies a found server (its Key) into the registry, with
// its environment and header values: they are read on the Runner and never
// pass through a client.
func (b *Bench) ImportMCPServer(key string) error {
	if b.MCP == nil {
		return errNoMCP
	}
	for _, f := range b.discoverMCP() {
		if f.Key() != key {
			continue
		}
		for _, s := range b.MCP.Servers() {
			if strings.EqualFold(s.Name, f.Server.Name) {
				return errors.New("Lazybox already has an MCP server named " + s.Name + "; remove or rename it first")
			}
		}
		_, err := b.MCP.Save(f.Server)
		return err
	}
	return errors.New("that MCP server is no longer in the configuration it was found in")
}

// AddMCPPreset adds the server of a preset that signs in through the
// browser. A preset that takes a token is added with SaveMCPServer, with
// the person's token.
func (b *Bench) AddMCPPreset(id string) error {
	if b.MCP == nil {
		return errNoMCP
	}
	preset, ok := mcpservers.PresetByID(id)
	if !ok {
		return errors.New("no such MCP server preset")
	}
	server, err := preset.Server("")
	if err != nil {
		return err
	}
	for _, s := range b.MCP.Servers() {
		if strings.EqualFold(s.Name, server.Name) {
			return errors.New("Lazybox already has an MCP server named " + s.Name)
		}
	}
	_, err = b.MCP.Save(server)
	return err
}

// StartMCPSignIn starts the browser sign-in of server name and answers the
// page to open.
func (b *Bench) StartMCPSignIn(ctx context.Context, name string) (string, error) {
	server, err := b.mcpServer(name)
	if err != nil {
		return "", err
	}
	if b.MCPSignIns == nil {
		return "", errNoMCP
	}
	return b.MCPSignIns.Start(ctx, server)
}

// SignOutMCPServer forgets the sign-in of server name.
func (b *Bench) SignOutMCPServer(name string) error {
	if _, err := b.mcpServer(name); err != nil {
		return err
	}
	if b.MCPSignIns == nil {
		return errNoMCP
	}
	return b.MCPSignIns.Forget(name)
}

// MCPHeaders are the headers of signed-in server name for the agent of
// execution id: only a server that agent is given now, and only while the
// server has the URL the agent started with (fingerprint,
// mcpservers.URLFingerprint), which an agent must name. Owner calls (id "")
// may ask for any, and name a fingerprint or not.
func (b *Bench) MCPHeaders(ctx context.Context, id, name, fingerprint string) (map[string]string, error) {
	server, err := b.mcpServer(name)
	if err != nil {
		return nil, err
	}
	if id != "" {
		e, err := b.Get(id)
		if err != nil {
			return nil, err
		}
		if !agent.TypeOf(e.Purpose).Integrations || !server.For(e.Profile.Provider) {
			return nil, errors.New("this agent is not given that MCP server")
		}
		if fingerprint == "" {
			return nil, errors.New("name the server's URL (--url-sha256) the agent was started with")
		}
	}
	if fingerprint != "" && fingerprint != mcpservers.URLFingerprint(server.URL) {
		return nil, errors.New(name + " changed since this agent started: restart the agent to use it")
	}
	if !server.OAuth || b.MCPSignIns == nil {
		return nil, errors.New("that MCP server does not sign in through Lazybox")
	}
	ctx, cancel := context.WithTimeout(ctx, mcpHeadersTimeout)
	defer cancel()
	headers, err := b.MCPSignIns.Header(ctx, server)
	if err != nil {
		return nil, err
	}
	if len(headers) == 0 {
		return nil, errors.New(name + " is not signed in: sign in in Settings → MCP servers")
	}
	return headers, nil
}

// CompleteMCPSignIn finishes the sign-in of server name with the address
// the person's browser ended on (mcpservers.SignIns.Complete).
func (b *Bench) CompleteMCPSignIn(name, address string) error {
	if _, err := b.mcpServer(name); err != nil {
		return err
	}
	if b.MCPSignIns == nil {
		return errNoMCP
	}
	return b.MCPSignIns.Complete(name, address)
}

func (b *Bench) mcpServer(name string) (mcpservers.Server, error) {
	if b.MCP == nil {
		return mcpservers.Server{}, errNoMCP
	}
	for _, s := range b.MCP.Servers() {
		if s.Name == name {
			return s, nil
		}
	}
	return mcpservers.Server{}, errors.New("no such MCP server")
}

func noSuchMCP(err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("no such MCP server")
	}
	return err
}
