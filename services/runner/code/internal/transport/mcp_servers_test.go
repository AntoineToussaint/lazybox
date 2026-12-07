package transport

import (
	"strings"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/mcpservers"

	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// The owner adds, changes, turns off and removes MCP servers; the catalog
// names their environment variables and headers, never the values. No scoped
// credential may touch them: a command line can run anything.
func TestOwnerManagesMCPServers(t *testing.T) {
	for _, method := range []string{pb.RunnerService_GetMcpCatalog_FullMethodName, pb.RunnerService_SaveMcpServer_FullMethodName, pb.RunnerService_RemoveMcpServer_FullMethodName, pb.RunnerService_SetMcpServerEnabled_FullMethodName, pb.RunnerService_ImportMcpServer_FullMethodName, pb.RunnerService_AddMcpPreset_FullMethodName, pb.RunnerService_StartMcpSignIn_FullMethodName, pb.RunnerService_SignOutMcpServer_FullMethodName, pb.RunnerService_CompleteMcpSignIn_FullMethodName, pb.RunnerService_RefreshMcpConnectors_FullMethodName} {
		_, agent := agentRPCs[method]
		_, terminal := terminalRPCs[method]
		_, device := deviceRPCs[method]
		if agent || terminal || device {
			t.Fatalf("%s is allowlisted for a scoped credential", method)
		}
	}
	f := newAuthorityFixture(t)
	ctx := bearer(timeout(t), ownerToken)
	catalog, err := f.client.SaveMcpServer(ctx, &pb.SaveMcpServerRequest{Name: "files", Transport: "stdio", Command: "npx", Args: []string{"-y", "files"}, Env: []*pb.McpPair{{Name: "TOKEN", Value: "secret-value"}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.Servers) != 1 || catalog.Servers[0].Name != "files" || catalog.Servers[0].Command != "npx" || len(catalog.Servers[0].EnvNames) != 1 || catalog.Servers[0].EnvNames[0] != "TOKEN" || catalog.Servers[0].Disabled {
		t.Fatalf("saved server: %+v", catalog.Servers)
	}
	catalog, err = f.client.SaveMcpServer(ctx, &pb.SaveMcpServerRequest{Name: "tracker", Transport: "http", Url: "https://mcp.example/mcp", Headers: []*pb.McpPair{{Name: "Authorization", Value: "Bearer header-secret"}}, Agents: []string{"codex", "claude"}})
	if err != nil || len(catalog.Servers) != 2 || catalog.Servers[1].Url != "https://mcp.example/mcp" || len(catalog.Servers[1].HeaderNames) != 1 || strings.Join(catalog.Servers[1].Agents, ",") != "claude,codex" || len(catalog.Servers[0].Agents) != 0 {
		t.Fatalf("remote server: %+v, %v", catalog.GetServers(), err)
	}
	if strings.Contains(catalog.String(), "secret-value") || strings.Contains(catalog.String(), "header-secret") {
		t.Fatal("an environment or header value left the Runner")
	}
	if catalog, err = f.client.SetMcpServerEnabled(ctx, &pb.SetMcpServerEnabledRequest{Name: "files", Enabled: false}); err != nil || !catalog.Servers[0].Disabled {
		t.Fatalf("turning a server off: %+v, %v", catalog.GetServers(), err)
	}
	if catalog, err = f.client.GetMcpCatalog(ctx, &pb.McpCatalogRequest{}); err != nil || len(catalog.Servers) != 2 || len(catalog.Found) != 0 {
		t.Fatalf("catalog: %+v, %v", catalog, err)
	}
	if _, err = f.client.SaveMcpServer(ctx, &pb.SaveMcpServerRequest{Name: "lazybox", Transport: "stdio", Command: "x"}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("a reserved name got %v", err)
	}
	if _, err = f.client.ImportMcpServer(ctx, &pb.ImportMcpServerRequest{Key: "nothing"}); err == nil {
		t.Fatal("imported a server found nowhere")
	}
	if catalog, err = f.client.RemoveMcpServer(ctx, &pb.RemoveMcpServerRequest{Name: "files"}); err != nil || len(catalog.Servers) != 1 {
		t.Fatalf("removing: %+v, %v", catalog.GetServers(), err)
	}
	if _, err = f.client.RemoveMcpServer(ctx, &pb.RemoveMcpServerRequest{Name: "files"}); err == nil {
		t.Fatal("removed a server twice")
	}
	_, _, token := f.open(t)
	scoped := bearer(timeout(t), token)
	if _, err = f.client.GetMcpCatalog(scoped, &pb.McpCatalogRequest{}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("an agent credential read the catalog: %v", err)
	}
	if _, err = f.client.SaveMcpServer(scoped, &pb.SaveMcpServerRequest{Name: "x", Transport: "stdio", Command: "x"}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("an agent credential got %v, want PermissionDenied", err)
	}
}

// An agent asks for the headers of a signed-in server it is given (its
// headers helper), and of no other; only the owner adds presets.
func TestAgentAsksOnlyForTheHeadersOfItsOwnServers(t *testing.T) {
	if _, agent := agentRPCs[pb.RunnerService_GetMcpHeaders_FullMethodName]; !agent {
		t.Fatal("an agent cannot ask for its servers' headers")
	}
	f := newAuthorityFixture(t)
	owner := bearer(timeout(t), ownerToken)
	catalog, err := f.client.AddMcpPreset(owner, &pb.AddMcpPresetRequest{Id: "linear"})
	if err != nil || len(catalog.Presets) == 0 || len(catalog.Servers) != 1 || !catalog.Servers[0].Oauth || catalog.Servers[0].SignIn != "needs-sign-in" || catalog.Servers[0].Preset != "linear" {
		t.Fatalf("preset: %+v, %v", catalog.GetServers(), err)
	}
	_, _, token := f.open(t)
	scoped := bearer(timeout(t), token)
	if _, err = f.client.AddMcpPreset(scoped, &pb.AddMcpPresetRequest{Id: "notion"}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("an agent added a preset: %v", err)
	}
	if _, err = f.client.GetMcpHeaders(scoped, &pb.GetMcpHeadersRequest{Name: "linear"}); err == nil || !strings.Contains(err.Error(), "--url-sha256") {
		t.Fatalf("an agent asked without the URL it started with: %v", err)
	}
	if _, err = f.client.GetMcpHeaders(scoped, &pb.GetMcpHeadersRequest{Name: "linear", UrlSha256: mcpservers.URLFingerprint(catalog.Servers[0].Url)}); status.Code(err) == codes.PermissionDenied || err == nil || !strings.Contains(err.Error(), "not signed in") {
		t.Fatalf("an agent asking for a server it is given that is not signed in got %v", err)
	}
}
