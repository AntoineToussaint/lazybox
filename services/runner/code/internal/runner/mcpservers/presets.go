package mcpservers

import (
	"errors"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

// Preset is a service that publishes a remote MCP server: what a claude.ai
// connector is, added once in Lazybox for every agent, provider and
// subscription.
type Preset struct {
	ID, Name, Title, URL, Transport, Description, Docs string
	// Auth is "oauth" (SignIns) or "token" (a token the person creates on
	// the service, sent in TokenHeader after TokenPrefix).
	Auth, TokenHeader, TokenPrefix string
}

// Presets are the services whose remote MCP server Lazybox can sign in to
// by itself, checked on 2026-12-07: each answered an unsigned request with
// its OAuth metadata, and its authorization server registers clients
// (RFC 7591) and supports PKCE (S256). GitHub registers no client, and
// takes a personal access token instead. Slack, Asana, Box, HubSpot and
// Google register no client either and take no token: they stay claude.ai
// connectors (MCP.md).
var Presets = []Preset{
	{ID: "airtable", Name: "airtable", Title: "Airtable", URL: "https://mcp.airtable.com/mcp", Description: "Bases, tables and records.", Docs: "https://support.airtable.com/docs/using-the-airtable-mcp-server"},
	{ID: "atlassian", Name: "atlassian", Title: "Atlassian (Jira, Confluence)", URL: "https://mcp.atlassian.com/v1/mcp", Description: "Jira issues and Confluence pages.", Docs: "https://support.atlassian.com/rovo/docs/getting-started-with-the-atlassian-remote-mcp-server/"},
	{ID: "canva", Name: "canva", Title: "Canva", URL: "https://mcp.canva.com/mcp", Description: "Designs and brand assets.", Docs: "https://www.canva.dev/docs/mcp/"},
	{ID: "clickup", Name: "clickup", Title: "ClickUp", URL: "https://mcp.clickup.com/mcp", Description: "Tasks, docs and spaces.", Docs: "https://developer.clickup.com/docs/connect-an-ai-assistant-to-clickups-mcp-server"},
	{ID: "cloudflare", Name: "cloudflare", Title: "Cloudflare", URL: "https://mcp.cloudflare.com/mcp", Description: "Workers, DNS and the Cloudflare API.", Docs: "https://developers.cloudflare.com/agents/model-context-protocol/mcp-servers-for-cloudflare/"},
	{ID: "figma", Name: "figma", Title: "Figma", URL: "https://mcp.figma.com/mcp", Description: "Design files, components and variables.", Docs: "https://help.figma.com/hc/en-us/articles/32132100833559"},
	{ID: "github", Name: "github", Title: "GitHub", URL: "https://api.githubcopilot.com/mcp/", Description: "Repositories, issues and pull requests. Takes a personal access token.", Docs: "https://github.com/github/github-mcp-server", Auth: "token", TokenHeader: "Authorization", TokenPrefix: "Bearer "},
	{ID: "granola", Name: "granola", Title: "Granola", URL: "https://mcp.granola.ai/mcp", Description: "Meeting notes.", Docs: "https://docs.granola.ai/"},
	{ID: "intercom", Name: "intercom", Title: "Intercom", URL: "https://mcp.intercom.com/mcp", Description: "Conversations and contacts.", Docs: "https://developers.intercom.com/docs/guides/mcp"},
	{ID: "linear", Name: "linear", Title: "Linear", URL: "https://mcp.linear.app/mcp", Description: "Issues, projects and cycles.", Docs: "https://linear.app/docs/mcp"},
	{ID: "monday", Name: "monday", Title: "monday.com", URL: "https://mcp.monday.com/mcp", Description: "Boards and items.", Docs: "https://developer.monday.com/apps/docs/mondaycom-mcp-integration"},
	{ID: "neon", Name: "neon", Title: "Neon", URL: "https://mcp.neon.tech/mcp", Description: "Postgres projects and branches.", Docs: "https://neon.com/docs/ai/neon-mcp-server"},
	{ID: "notion", Name: "notion", Title: "Notion", URL: "https://mcp.notion.com/mcp", Description: "Pages and databases.", Docs: "https://developers.notion.com/docs/mcp"},
	{ID: "paypal", Name: "paypal", Title: "PayPal", URL: "https://mcp.paypal.com/mcp", Description: "Invoices, orders and transactions.", Docs: "https://developer.paypal.com/tools/mcp-server/"},
	{ID: "posthog", Name: "posthog", Title: "PostHog", URL: "https://mcp.posthog.com/mcp", Description: "Product analytics and feature flags.", Docs: "https://posthog.com/docs/model-context-protocol"},
	{ID: "sentry", Name: "sentry", Title: "Sentry", URL: "https://mcp.sentry.dev/mcp", Description: "Issues, errors and releases.", Docs: "https://docs.sentry.io/product/sentry-mcp/"},
	{ID: "square", Name: "square", Title: "Square", URL: "https://mcp.squareup.com/sse", Transport: agent.MCPSSE, Description: "Payments, catalog and customers.", Docs: "https://developer.squareup.com/docs/mcp"},
	{ID: "stripe", Name: "stripe", Title: "Stripe", URL: "https://mcp.stripe.com", Description: "Payments, customers and the Stripe API.", Docs: "https://docs.stripe.com/mcp"},
	{ID: "supabase", Name: "supabase", Title: "Supabase", URL: "https://mcp.supabase.com/mcp", Description: "Projects, databases and edge functions.", Docs: "https://supabase.com/docs/guides/getting-started/mcp"},
	{ID: "vercel", Name: "vercel", Title: "Vercel", URL: "https://mcp.vercel.com", Description: "Projects, deployments and logs.", Docs: "https://vercel.com/docs/mcp/vercel-mcp"},
	{ID: "webflow", Name: "webflow", Title: "Webflow", URL: "https://mcp.webflow.com/mcp", Description: "Sites, pages and CMS collections.", Docs: "https://developers.webflow.com/mcp/reference/overview"},
	{ID: "wix", Name: "wix", Title: "Wix", URL: "https://mcp.wix.com/mcp", Description: "Sites and business data.", Docs: "https://dev.wix.com/docs/sdk/articles/use-the-wix-mcp/about-the-wix-mcp"},
}

func init() {
	for i := range Presets {
		if Presets[i].Transport == "" {
			Presets[i].Transport = agent.MCPHTTP
		}
		if Presets[i].Auth == "" {
			Presets[i].Auth = "oauth"
		}
	}
}

// PresetByID finds a preset.
func PresetByID(id string) (Preset, bool) {
	for _, p := range Presets {
		if p.ID == id {
			return p, true
		}
	}
	return Preset{}, false
}

// Server is the server a preset adds. A "token" preset needs the person's
// token: without it the server is added and stays without access until
// they enter it.
func (p Preset) Server(token string) (Server, error) {
	s := Server{Name: p.Name, Transport: p.Transport, URL: p.URL, Preset: p.ID, OAuth: p.Auth == "oauth"}
	if p.Auth == "token" {
		token = strings.TrimSpace(token)
		if token == "" {
			return Server{}, errors.New(p.Title + " needs a token: create one on " + p.Title + " and enter it")
		}
		s.Headers = map[string]string{p.TokenHeader: p.TokenPrefix + token}
	}
	return s, nil
}
