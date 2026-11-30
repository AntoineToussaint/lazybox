package transport

import (
	"context"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/mcpservers"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

// The MCP server RPCs are the owner's alone, like the ACP agent ones: a
// command line can carry anything, and environment and header values are
// credentials. They are on none of the agent, terminal, hook or device
// allowlists (auth.go, device_auth.go). The values are write-only: the
// catalog names them, and never carries them.

func (s *Service) GetMcpCatalog(context.Context, *pb.McpCatalogRequest) (*pb.McpCatalog, error) {
	return s.mcpCatalog(nil)
}

func (s *Service) SaveMcpServer(_ context.Context, r *pb.SaveMcpServerRequest) (*pb.McpCatalog, error) {
	server := mcpservers.Server{Name: r.Name, Transport: r.Transport, Command: r.Command, Args: r.Args, URL: r.Url, Env: mcpPairs(r.Env), Headers: mcpPairs(r.Headers), Agents: r.Agents, Disabled: r.Disabled}
	return s.mcpCatalog(s.Bench.SaveMCPServer(server))
}

func (s *Service) RemoveMcpServer(_ context.Context, r *pb.RemoveMcpServerRequest) (*pb.McpCatalog, error) {
	return s.mcpCatalog(s.Bench.RemoveMCPServer(r.Name))
}

func (s *Service) SetMcpServerEnabled(_ context.Context, r *pb.SetMcpServerEnabledRequest) (*pb.McpCatalog, error) {
	return s.mcpCatalog(s.Bench.SetMCPServerDisabled(r.Name, !r.Enabled))
}

func (s *Service) ImportMcpServer(_ context.Context, r *pb.ImportMcpServerRequest) (*pb.McpCatalog, error) {
	return s.mcpCatalog(s.Bench.ImportMCPServer(r.Key))
}

// mcpCatalog answers a change that ended with err: its error, or the catalog
// after it.
func (s *Service) mcpCatalog(err error) (*pb.McpCatalog, error) {
	if err != nil {
		return nil, rpcError(err)
	}
	catalog, err := s.Bench.MCPCatalog()
	if err != nil {
		return nil, rpcError(err)
	}
	out := &pb.McpCatalog{}
	managed := map[string]bool{}
	for _, server := range catalog.Servers {
		managed[strings.ToLower(server.Name)] = true
		out.Servers = append(out.Servers, wireMcpServer(server))
	}
	for _, f := range catalog.Found {
		out.Found = append(out.Found, &pb.McpFoundServer{Server: wireMcpServer(f.Server), Source: f.Source, File: f.File, Project: f.Project, Note: f.Note, Key: f.Key(), Managed: managed[strings.ToLower(f.Server.Name)]})
	}
	return out, nil
}

func wireMcpServer(s mcpservers.Server) *pb.McpServer {
	return &pb.McpServer{Name: s.Name, Transport: s.Transport, Command: s.Command, Args: s.Args, EnvNames: mcpservers.Names(s.Env), Url: s.URL, HeaderNames: mcpservers.Names(s.Headers), Disabled: s.Disabled, Agents: s.Agents}
}

func mcpPairs(pairs []*pb.McpPair) map[string]string {
	if len(pairs) == 0 {
		return nil
	}
	out := map[string]string{}
	for _, p := range pairs {
		out[p.Name] = p.Value
	}
	return out
}
