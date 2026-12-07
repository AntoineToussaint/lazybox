package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"

	"connectrpc.com/connect"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen/genconnect"
)

// `lazybox mcp headers NAME` is the headers helper Claude Code runs for an
// MCP server the Runner signed in to (MCP.md, "Sign-in"): it prints the
// server's HTTP headers, with a token valid now, as one JSON object. Claude
// runs it whenever it connects, so a session outlives its token and the
// Runner that started it. The agent's own credential asks; the Runner answers
// only for a server that agent is given.

// mcpAPI is the part of the Runner API the verb uses.
type mcpAPI interface {
	GetMcpHeaders(context.Context, *connect.Request[pb.GetMcpHeadersRequest]) (*connect.Response[pb.McpHeaders], error)
}

const mcpUsage = `Usage:
  lazybox mcp headers NAME [--url-sha256 HEX]

Prints the HTTP headers of the MCP server NAME, which Lazybox signed in to,
as a JSON object. Claude Code runs it as the server's headersHelper. HEX
names the server's URL when the agent started: once the server's URL has
changed, the Runner refuses (an agent must give it).`

func mcpVerb(ctx context.Context, endpointPath string, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprintln(stdout, mcpUsage)
		return nil
	}
	address, err := readEndpoint(endpointPath)
	if err != nil {
		return err
	}
	var client mcpAPI = genconnect.NewRunnerServiceClient(newHTTPClient(address.Token), address.URL)
	return mcpCommand(ctx, client, args, stdout)
}

func mcpCommand(ctx context.Context, client mcpAPI, args []string, stdout io.Writer) error {
	if len(args) < 2 || args[0] != "headers" {
		return errors.New(mcpUsage)
	}
	flags := flag.NewFlagSet("mcp headers", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	fingerprint := flags.String("url-sha256", "", "the server's URL fingerprint when the agent started")
	rest, err := parseInterleaved(flags, args[1:])
	if err != nil || len(rest) != 1 || rest[0] == "" {
		return errors.New(mcpUsage)
	}
	response, err := client.GetMcpHeaders(ctx, connect.NewRequest(&pb.GetMcpHeadersRequest{Name: rest[0], UrlSha256: *fingerprint}))
	if err != nil {
		return err
	}
	headers := map[string]string{}
	for _, h := range response.Msg.Headers {
		headers[h.Name] = h.Value
	}
	data, err := json.Marshal(headers)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, string(data))
	return err
}
