package runner

import (
	"errors"
	"os"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/mcpservers"
)

// The person's MCP servers (mcpservers, MCP.md) are the Runner's, not a
// provider's: every agent that takes integrations is opened with the enabled
// ones, whichever provider and subscription runs it. A change reaches the
// agents started afterwards; a running agent keeps the servers it was
// started with.

// MCPCatalog is what Settings → MCP servers shows: the servers Lazybox
// manages, and the ones found in the person's own Claude Code and Codex
// configuration.
type MCPCatalog struct {
	Servers []mcpservers.Server
	Found   []mcpservers.Found
}

var errNoMCP = errors.New("MCP servers are unavailable on this Runner")

// mcpServersFor are the servers an agent of purpose, run by provider, is
// opened with: the enabled ones that are for every agent or name its provider.
func (b *Bench) mcpServersFor(purpose, provider string) []agent.MCPServer {
	if b.MCP == nil || !agent.TypeOf(purpose).Integrations {
		return nil
	}
	return b.MCP.EnabledFor(provider)
}

// discoverMCP reads the person's own configuration, located by
// Config.MCPEnvironment.
func (b *Bench) discoverMCP() []mcpservers.Found {
	if b.Config.MCPEnvironment == nil {
		return nil
	}
	return mcpservers.Discover(b.Config.MCPEnvironment)
}

// MCPCatalog lists the managed servers and the ones found on this computer.
func (b *Bench) MCPCatalog() (MCPCatalog, error) {
	if b.MCP == nil {
		return MCPCatalog{}, errNoMCP
	}
	return MCPCatalog{Servers: b.MCP.Servers(), Found: b.discoverMCP()}, nil
}

// SaveMCPServer adds or changes a server; new agents are given it.
func (b *Bench) SaveMCPServer(s mcpservers.Server) error {
	if b.MCP == nil {
		return errNoMCP
	}
	_, err := b.MCP.Save(s)
	return err
}

// RemoveMCPServer removes a server. Running agents keep it until they restart.
func (b *Bench) RemoveMCPServer(name string) error {
	if b.MCP == nil {
		return errNoMCP
	}
	return noSuchMCP(b.MCP.Remove(name))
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

func noSuchMCP(err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("no such MCP server")
	}
	return err
}
