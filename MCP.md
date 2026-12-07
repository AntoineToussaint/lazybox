# MCP servers

One list of [Model Context Protocol](https://modelcontextprotocol.io) servers,
kept by the Runner apart from any agent's own configuration, and given to
every coding agent or only to the agents a server names, whichever
subscription runs them. The guide for people is
[docs/guides/mcp-servers.md](docs/guides/mcp-servers.md).

## Why the Runner keeps them

Claude Code and Codex each keep MCP servers in their own configuration:
`~/.claude.json` (user and per-project servers), a project's `.mcp.json`, and
`[mcp_servers.*]` in `~/.codex/config.toml`. Lazybox does not run its agents
there. A subscription added in Lazybox runs its provider in a private
configuration directory (`CLAUDE_CONFIG_DIR`, `CODEX_HOME`,
[internal/accounts](services/runner/code/internal/accounts)), so that accounts
never share credentials. That directory has none of the person's servers, so
a server added with `claude mcp add` never reached a Lazybox conversation, and
`/mcp` there listed only Lazybox's own tools. Copying each provider's
configuration into each subscription would give two lists per provider and
one per account, and nothing at all for an ACP agent.

So the servers are the Runner's: one registry, delivered at session start in
each provider's own shape.

```mermaid
flowchart LR
  subgraph person[The person's own configuration]
    cj["~/.claude.json<br>user and project servers"]
    mj[".mcp.json<br>of each Claude project"]
    ct["~/.codex/config.toml<br>[mcp_servers.*]"]
  end
  person -- "Discover (read only)" --> found[Found on this computer]
  found -- "ImportMcpServer<br>values read on the Runner" --> reg
  ui[Settings → MCP servers] -- "SaveMcpServer<br>values write-only" --> reg[("mcp-servers.json<br>Runner state, 0600")]
  reg -- "enabled servers,<br>at session start" --> open[agent.Open.MCPServers]
  open --> claude["Claude worker<br>SDK mcpServers"]
  open --> codex["Codex app-server<br>thread config overrides"]
  open --> acp["ACP agent<br>session/new mcpServers"]
```

## The registry

`mcpservers.Registry` keeps `mcp-servers.json` in the Runner's state, owner
only (0600): environment and header values are credentials. A server is a
name, a transport and what the transport needs:

| Transport | Fields | Who can reach it |
| --- | --- | --- |
| `stdio` | `command`, `args`, `env` | every agent |
| `http` (streamable HTTP) | `url`, `headers` | Claude, Codex; an ACP agent whose `mcpCapabilities.http` is true |
| `sse` | `url`, `headers` | Claude; an ACP agent whose `mcpCapabilities.sse` is true. Codex has no SSE transport |

A name is letters, digits, dashes and underscores (an agent calls the tools
`mcp__<name>__<tool>`; Codex reads no quoting in an override's key, so a dot
would split the name). Names starting with `lazybox` are refused: `lazybox`,
`lazybox_browser` and `lazybox_settings` are the servers the Claude worker
serves itself, and the worker never lets a person's server replace one of its
own. A server can be turned off (`disabled`): it is kept and not delivered.

A server is added once, independent of any agent, and then says who gets it:
`agents` lists providers (`claude`, `codex`, `acp:<id>`), and an empty list is
every agent, including ones added later. `Registry.EnabledFor(provider)` is
what a session of that provider is given at start; a transport the agent does
not speak is still left out by its adapter.

> **Decision** Values are write-only. The catalog a client reads names a
> server's environment variables and headers and never carries their values;
> saving a name with an empty value keeps the saved one, and leaving a name
> out drops it. This is the rule ACP agents' environments already follow
> ([ACP.md](ACP.md)).

## Your own servers, as they are

A server of the person's own configuration that is for every project (Claude
Code's user servers in `~/.claude.json`, Codex's `[mcp_servers.*]`) reaches
every agent without an import, whichever subscription runs it
(`Bench.localMCP`). The Runner re-reads the configuration when each agent
starts, so `claude mcp add` is enough. It is left out when:

- it belongs to one project (`projects.<path>`, a `.mcp.json`): a repository
  must not put a command in every agent;
- Lazybox keeps a server of the same name, in any case: the registry wins;
- Lazybox could not run it (`Server.Validate`);
- the person turned this off (**Give agents only the servers kept in
  Lazybox**, `RunnerSettings.ignore_local_mcp_servers`).

The first of a name wins, Claude Code's before Codex's. Settings shows such a
found server as *in use* (`McpFoundServer.in_use`); importing it is still how
to change it for Lazybox only or to keep it when the file changes.

## Discovery and import

`mcpservers.Discover` reads, and never writes, the person's own configuration,
located the way the tools locate it (`CLAUDE_CONFIG_DIR` or `$HOME` for
`.claude.json`, `CODEX_HOME` or `$HOME/.codex` for `config.toml`):

- Claude Code's user servers and each project's servers (`projects.<path>`);
- the `.mcp.json` of each project Claude Code has been used in;
- Codex's `[mcp_servers.*]`.

A definition Lazybox could not run (no command or URL, a reserved or
unsupported name) is skipped. `ImportMcpServer` copies one found server into
the registry by its key; the Runner re-reads the file and copies the values
itself, so they never pass through a client. A name is one name in any case:
a found server whose name Lazybox already has, in another case too, is shown
as managed and is not imported.

What is not carried is said on the found server (`Found.Note`):

- a Claude server's `oauth` client settings;
- `${VAR}` and `${VAR:-default}` references, which Claude Code fills in from
  its environment and Lazybox passes as written (the note names the
  variables, never a default);
- a project server's command relative to its project;
- a Codex server's token read from the environment (`bearer_token_env_var`,
  `env_http_headers`), its `env_vars` and its `cwd`.

> **Decision** A project's `.mcp.json` comes with the repository, not from
> the person. A server they rejected in Claude Code
> (`disabledMcpjsonServers`) is not offered; one they have not approved there
> (`enabledMcpjsonServers`) is offered with a note to read its command first;
> and **Add all** leaves `.mcp.json` servers out, so each is added on its
> own. A cloned repository cannot put a command in every agent with one
> click.

In Settings, a new server never replaces one of its name (the form refuses
the name), and an edit that leaves the command line untouched saves the
command and arguments as they were: a one-line field cannot hold every
argument.

The Runner is told which environment locates the configuration
(`Config.MCPEnvironment`; the service passes `os.Getenv`). A Runner built
without it, as tests are, discovers nothing: what a machine has configured
never reaches a test.

## Delivery

`Bench.sessionOpen` puts the enabled servers on `agent.Open.MCPServers` for an
agent type that takes integrations (`agent.Type.Integrations`: coding agents
and artifact companions). A reviewer is read-only and gets none; assistants
get none. Each adapter translates:

| Provider | Where | Shape |
| --- | --- | --- |
| Claude | `open` request to the worker → SDK `mcpServers`, beside the worker's own (`workers/claude-sdk/src/mcp.ts`) | `{type, command, args, env}` or `{type, url, headers}` |
| Codex | `thread/start` `config` overrides (`adapters/codex/mcp.go`) | `mcp_servers.<name> = {enabled, command, args, env}` or `{enabled, url, http_headers}` |
| ACP | `session/new` `mcpServers` (`adapters/acp/mcp.go`) | `{name, command, args, env:[{name,value}]}` or `{type, name, url, headers:[{name,value}]}` |

The servers of a provider's own configuration are untouched: a conversation
on the person's own CLI sign-in still loads those, and a project's
`.mcp.json` still loads for Claude as Claude Code decides. Where a name is in
both, the one Lazybox passes is the one the provider is told at session start.
The person's own servers for every project are passed too ("Your own
servers, as they are"), so a subscription with a private configuration
directory has them as well.

A change reaches the agents started (or restarted) afterwards. A running
agent keeps the servers it started with; nothing is hot-swapped.

## Sign-in

A remote server that signs in through the browser (`Server.oauth`) is signed
in by the Runner, once, for every agent (`mcpservers/oauth.go`). An agent
never runs the flow, so it works the same under Claude (whose SDK has none),
Codex and an ACP agent, and on every subscription.

```mermaid
sequenceDiagram
  participant P as Person (Settings)
  participant R as Runner
  participant S as Service (MCP + OAuth)
  participant A as Agent (any provider)
  P->>R: StartMcpSignIn(name)
  R->>S: POST server URL (unsigned)
  S-->>R: 401 + resource_metadata
  R->>S: protected resource + authorization server metadata
  R->>S: register client (RFC 7591), redirect 127.0.0.1:<port>
  R-->>P: page to open (PKCE S256, state)
  P->>S: signs in
  S->>R: redirect with code
  R->>S: code + verifier → tokens
  Note over R: mcp-sign-ins.json, 0600
  A->>R: session start: Authorization header
  A->>R: Claude: headersHelper `lazybox mcp headers NAME` on each connection
  R->>S: refresh when it expires within 2 min
```

- Discovery follows the MCP authorization specification: the server's
  `WWW-Authenticate` names its protected resource metadata (RFC 9728), then
  the authorization server's metadata (RFC 8414, then OpenID discovery).
  A service that registers no client (no `registration_endpoint`) is refused
  with a sentence: give it a token header, or keep its claude.ai connector.
- The browser returns to a loopback port the Runner opens for that sign-in
  (RFC 8252); a page with another `state` is refused. The sign-in gives up
  after 10 minutes.
- A browser on another computer (a phone, a remote desktop) cannot reach
  that loopback port: the service's answer lands on a page that does not
  load, whose address holds the code and state. Settings asks for that
  address while a sign-in waits, and `CompleteMcpSignIn` finishes it with
  the same checks: the state must be this sign-in's.
- Tokens live in the Runner's state, owner only, keyed by server name, with
  the URL they were issued for: a changed URL signs in again. Removing the
  server forgets its sign-in; `SignOutMcpServer` forgets it alone.
- Every agent is given `Authorization: Bearer <token>` valid when it starts.
  Claude is also given a `headersHelper`, `lazybox mcp headers NAME`, which
  Claude Code runs whenever it connects and whose output replaces the
  headers: a long session outlives its token and a Runner restart. The
  helper calls `GetMcpHeaders` with the agent's own credential; the Runner
  answers only for a server that agent's provider and purpose are given, and
  only while the server has the URL the agent started with: the helper is
  `lazybox mcp headers NAME --url-sha256 HEX` (`mcpservers.URLFingerprint`).
  A server edited or replaced under the same name, and signed in again,
  never gives its token to a session started on the old URL; that session
  is told to restart.
  Codex and ACP agents keep the header they started with until they restart.
- A refresh the service refuses (`invalid_grant`) drops the token, and the
  catalog says *needs sign-in* with the reason.
- Each sign-in and sign-out starts a new generation of the server's
  sign-in. A refresh asked under one generation is dropped if another began
  meanwhile: a sign-out during a refresh stays a sign-out, and a refused old
  refresh never removes a newer sign-in.

### Services

`McpCatalog.presets` are services that publish a remote MCP server, added in
one step (`AddMcpPreset`) under the service's name: the Lazybox equivalent of
a claude.ai connector, for every agent and subscription
(`mcpservers/presets.go`). Each oauth preset was checked on 2026-12-07 to
answer an unsigned request with its OAuth metadata and to register clients
with PKCE. GitHub registers no client and takes a personal access token
(`auth: token`): the client saves it as a header. Slack, Asana, Box, HubSpot
and Google register no client and take no token: they stay claude.ai
connectors.

## claude.ai connectors by subscription

A claude.ai connector belongs to a claude.ai account. Lazybox never reads or
copies that account's sign-in ([CLAUDE_COMPLIANCE.md](CLAUDE_COMPLIANCE.md)),
so it cannot give one account's connectors to another. It says which
subscription has which instead:

- `RefreshMcpConnectors` asks each Claude subscription's own Claude Code, in
  its own configuration directory, for its connectors, like the quota
  refresh: no prompt, no usage (`workers/claude-sdk/src/connectors.ts`,
  `account_connectors`). The lists are kept in `mcp-connectors.json`
  (`McpCatalog.connector_accounts`); a failed listing keeps the last one with
  the reason.
- While connectors are on in Lazybox (Settings → Documents and connectors),
  a conversation keeps its connectors across a switch, or the person is told
  before (`rotation.Adapter.Missing`, `Bench.MissingConnectors`):
  - Switching by itself at a limit goes only to a subscription **known** to
    have every connector of the current one. It is decided before the
    running attempt stops. When the subscriptions with capacity lack one,
    or were never listed, the conversation does not switch: it stops at the
    limit and says what each would lose ("Personal lacks Slack", "Work has
    not listed its claude.ai connectors"), and the person chooses.
  - The switch picker says, next to each subscription, what moving there
    would lose: *without Slack*, or *claude.ai connectors not listed*.
  - A switch the person makes anyway says it in the conversation: *Switched
    to Work · without Slack (claude.ai connector of Personal)*
    (`profile_changed` `missingConnectors`, `connectorsUnknown`).
  - A conversation on a subscription never listed, or whose account has no
    connectors, has nothing known to lose.

## What a conversation connected to

`/mcp` in a running Claude or Codex conversation asks the agent for its
servers (`ApplyRequest.list_mcp_servers`). The answer is an `mcp_servers`
event: a one-line summary as its text, and the list as its data
(`agent.MCPStatusList`):

| Field | Meaning |
| --- | --- |
| `status` | `connected`, `starting`, `needs-auth`, `failed` or `disabled` |
| `group` | where it is configured: `lazybox` (this registry), `builtin` (Lazybox's own tools), `project` (`.mcp.json`), `user`, `provider` (the agent's own configuration), `claudeai` (connectors), `plugin`, `managed` |
| `tools`, `toolNames` | what it offers, by name; never a tool's definition |
| `url` | a remote server's origin; never its path, query or credentials |
| `error` | why it failed |
| `actions` | what it takes now: `reconnect`, `enable`, `disable`, `sign_in` |

The client shows the list as a card in the conversation
(`McpServersCard.tsx`): the servers by group, the person's own first and
Lazybox's tools last; in each group what needs the person first; each with
its tool count or what it waits for, its tools one click away, and a
sentence saying what to do when the agent offers no way itself. A
conversation has one card. A list the card asked for (its Refresh, an
action, a finished sign-in) updates it where it is; `/mcp` typed again moves
it to the end (`transcript-model.ts`, `MCP_CARD_OPERATION`). A client that
does not read the list shows the summary line.

An action is `ApplyRequest.mcp_server` (`McpServerAction`: a name and an
action), checked by the engine and sent to the running agent, which lists
its servers again:

| Action | Claude | Codex |
| --- | --- | --- |
| `reconnect` | SDK `reconnectMcpServer` | not offered |
| `enable`, `disable` (this conversation only) | SDK `toggleMcpServer` | not offered |
| `sign_in` | not offered: a registry server signs in through the Runner ("Sign-in") | `mcpServer/oauth/login`: an `mcp_sign_in` event carries the page to open; `mcpServer/oauthLogin/completed` becomes `mcp_signed_in` and a fresh list |

Lazybox's own servers take no action: a conversation needs them. The
sign-in page is a link the person clicks, never opened by the client on its
own: the event is replayed whenever the conversation is read again.

An ACP agent has no such report, and a conversation that is not running
cannot answer: there `/mcp` opens Settings → MCP servers.

## Not done

- **Live sign-in for running Codex and ACP agents.** They keep the header
  they started with; a sign-in or refresh reaches them when they restart.
  Claude asks again on every connection.
- **Codex's reconnect and per-conversation switch.** app-server has neither.
- **A project's `.mcp.json` in a workspace.** Discovery reads the
  `.mcp.json` of projects Claude Code has been used in, not of a Lazybox
  workspace's worktrees. Whether Claude loads a worktree's `.mcp.json`
  unasked under a Lazybox subscription has not been verified.
- **Plugins' servers.** A Claude Code plugin's MCP servers are not
  discovered.
- **claude.ai connectors without a public server.** Slack, Gmail and the
  others with no server Lazybox can sign in to stay with their claude.ai
  account (above). Lazybox shows the difference and warns at a switch; it
  cannot remove it. The connectors setting is in
  ([ARTIFACTS.md](ARTIFACTS.md), "Documents and connectors").
- **Per-workspace or per-subscription lists.** A server names the providers
  it is given to, not a workspace, a subscription or one conversation.
- **Live status in Settings.** The page lists what is configured; what a
  conversation actually connected to is its `/mcp` card.

## Where it lives

| Part | File |
| --- | --- |
| Registry, discovery, sign-in, presets | `services/runner/code/internal/runner/mcpservers/` (`oauth.go`, `presets.go`) |
| Runner operations, delivery | `internal/runner/mcp_servers.go`, `internal/runner/mcp_connectors.go`; `sessionOpen` in `adopt.go`; `agent.MCPServer`, `agent.Type.Integrations` |
| Headers helper | `cmd/lazybox/mcp.go` (`lazybox mcp headers`) |
| Connector listing | `adapters/claude/connectors.go`, `workers/claude-sdk/src/connectors.ts`; `rotation.Adapter.Missing` |
| Adapters | `adapters/claude/claude.go` (`open`), `adapters/codex/mcp.go`, `adapters/acp/mcp.go`; `workers/claude-sdk/src/mcp.ts` |
| Wire | `GetMcpCatalog`, `SaveMcpServer`, `RemoveMcpServer`, `SetMcpServerEnabled`, `ImportMcpServer`, `AddMcpPreset`, `StartMcpSignIn`, `CompleteMcpSignIn`, `SignOutMcpServer`, `RefreshMcpConnectors` in `proto/api.proto`, owner only; `GetMcpHeaders`, an agent's for its own servers (`internal/transport/mcp_servers.go`, `auth.go`) |
| Client | `McpSettings.tsx`, `McpServersCard.tsx`, `mcp-model.ts`, `mcp.css`; `/mcp` in `slash-commands.ts`; the one-card fold in `transcript-model.ts` |
| Tests | `mcpservers/*_test.go`, `internal/runner/mcp_servers_test.go`, `internal/transport/mcp_servers_test.go`, adapter tests, `scripts/mcp-model.test.ts`, `workers/claude-sdk/src/mcp.test.ts`, the `mcp` UI gate (`scripts/test-mcp.mjs`, `fixtures/mcp-ui-fake.mjs`) |
