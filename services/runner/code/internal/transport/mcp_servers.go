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
// allowlists (auth.go, device_auth.go), but for GetMcpHeaders, which an
// agent calls for a signed-in server it is given. The values are
// write-only: the catalog names them, and never carries them.

func (s *Service) GetMcpCatalog(context.Context, *pb.McpCatalogRequest) (*pb.McpCatalog, error) {
	return s.mcpCatalog(nil)
}

func (s *Service) SaveMcpServer(_ context.Context, r *pb.SaveMcpServerRequest) (*pb.McpCatalog, error) {
	server := mcpservers.Server{Name: r.Name, Transport: r.Transport, Command: r.Command, Args: r.Args, URL: r.Url, Env: mcpPairs(r.Env), Headers: mcpPairs(r.Headers), Agents: r.Agents, Disabled: r.Disabled, OAuth: r.Oauth}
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

func (s *Service) AddMcpPreset(_ context.Context, r *pb.AddMcpPresetRequest) (*pb.McpCatalog, error) {
	return s.mcpCatalog(s.Bench.AddMCPPreset(r.Id))
}

func (s *Service) StartMcpSignIn(ctx context.Context, r *pb.StartMcpSignInRequest) (*pb.McpSignIn, error) {
	page, err := s.Bench.StartMCPSignIn(ctx, r.Name)
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.McpSignIn{Url: page}, nil
}

func (s *Service) CompleteMcpSignIn(_ context.Context, r *pb.CompleteMcpSignInRequest) (*pb.McpCatalog, error) {
	return s.mcpCatalog(s.Bench.CompleteMCPSignIn(r.Name, r.Address))
}

func (s *Service) SignOutMcpServer(_ context.Context, r *pb.SignOutMcpServerRequest) (*pb.McpCatalog, error) {
	return s.mcpCatalog(s.Bench.SignOutMCPServer(r.Name))
}

// RefreshMcpConnectors lists each Claude subscription's claude.ai
// connectors again; it asks every subscription's own Claude Code, so it can
// take a while.
func (s *Service) RefreshMcpConnectors(ctx context.Context, _ *pb.McpCatalogRequest) (*pb.McpCatalog, error) {
	return s.mcpCatalog(s.Bench.RefreshMCPConnectors(ctx))
}

// GetMcpHeaders is the one MCP RPC an agent credential may call (auth.go):
// the headers of a signed-in server the calling agent is given.
func (s *Service) GetMcpHeaders(ctx context.Context, r *pb.GetMcpHeadersRequest) (*pb.McpHeaders, error) {
	headers, err := s.Bench.MCPHeaders(ctx, callerSession(ctx), r.Name, r.UrlSha256)
	if err != nil {
		return nil, rpcError(err)
	}
	out := &pb.McpHeaders{}
	for _, name := range mcpservers.Names(headers) {
		out.Headers = append(out.Headers, &pb.McpPair{Name: name, Value: headers[name]})
	}
	return out, nil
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
		wire := wireMcpServer(server)
		wire.SignIn, wire.SignInError = catalog.SignIn[server.Name][0], catalog.SignIn[server.Name][1]
		out.Servers = append(out.Servers, wire)
	}
	for _, f := range catalog.Found {
		out.Found = append(out.Found, &pb.McpFoundServer{Server: wireMcpServer(f.Server), Source: f.Source, File: f.File, Project: f.Project, Note: f.Note, Key: f.Key(), Managed: managed[strings.ToLower(f.Server.Name)], InUse: catalog.InUse[f.Key()]})
	}
	for _, a := range s.Bench.MCPConnectorAccounts() {
		listed := int64(0)
		if !a.ListedAt.IsZero() {
			listed = a.ListedAt.Unix()
		}
		out.ConnectorAccounts = append(out.ConnectorAccounts, &pb.McpConnectorAccount{ProfileId: a.ProfileID, Label: a.Label, Connectors: a.Connectors, ListedAt: listed, Error: a.Error})
	}
	for _, p := range catalog.Presets {
		out.Presets = append(out.Presets, &pb.McpPreset{Id: p.ID, Name: p.Name, Title: p.Title, Url: p.URL, Transport: p.Transport, Description: p.Description, Docs: p.Docs, Added: catalog.PresetAdded[p.ID], Auth: p.Auth, TokenHeader: p.TokenHeader, TokenPrefix: p.TokenPrefix})
	}
	return out, nil
}

func wireMcpServer(s mcpservers.Server) *pb.McpServer {
	return &pb.McpServer{Name: s.Name, Transport: s.Transport, Command: s.Command, Args: s.Args, EnvNames: mcpservers.Names(s.Env), Url: s.URL, HeaderNames: mcpservers.Names(s.Headers), Disabled: s.Disabled, Agents: s.Agents, Oauth: s.OAuth, Preset: s.Preset}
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
