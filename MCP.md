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

A change reaches the agents started (or restarted) afterwards. A running
agent keeps the servers it started with; nothing is hot-swapped.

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
| `sign_in` | not offered (below) | `mcpServer/oauth/login`: an `mcp_sign_in` event carries the page to open; `mcpServer/oauthLogin/completed` becomes `mcp_signed_in` and a fresh list |

Lazybox's own servers take no action: a conversation needs them. The
sign-in page is a link the person clicks, never opened by the client on its
own: the event is replayed whenever the conversation is read again.

An ACP agent has no such report, and a conversation that is not running
cannot answer: there `/mcp` opens Settings → MCP servers.

## Not done

- **OAuth sign-in for Claude.** Codex's app-server runs a remote server's
  browser sign-in, and `/mcp` offers it. The Claude Agent SDK exposes none,
  so under Claude a server that authorizes through the browser stays
  *needs sign-in* and the card says to give it a token header. The fix that
  would serve every provider is the Runner running the OAuth flow itself
  for a registry server and passing each agent the token; it is not built.
- **Codex's reconnect and per-conversation switch.** app-server has neither.
- **A project's `.mcp.json` in a workspace.** Discovery reads the
  `.mcp.json` of projects Claude Code has been used in, not of a Lazybox
  workspace's worktrees. Whether Claude loads a worktree's `.mcp.json`
  unasked under a Lazybox subscription has not been verified.
- **Plugins' servers and claude.ai connectors.** A Claude Code plugin's MCP
  servers are not discovered. The connectors of a claude.ai account are
  Claude's own cloud servers, not entries in this list: they are a setting
  ([ARTIFACTS.md](ARTIFACTS.md), "Documents and connectors").
- **Per-workspace or per-subscription lists.** A server names the providers
  it is given to, not a workspace, a subscription or one conversation.
- **Live status in Settings.** The page lists what is configured; what a
  conversation actually connected to is its `/mcp` card.

## Where it lives

| Part | File |
| --- | --- |
| Registry and discovery | `services/runner/code/internal/runner/mcpservers/` |
| Runner operations, delivery | `internal/runner/mcp_servers.go`; `sessionOpen` in `adopt.go`; `agent.MCPServer`, `agent.Type.Integrations` |
| Adapters | `adapters/claude/claude.go` (`open`), `adapters/codex/mcp.go`, `adapters/acp/mcp.go`; `workers/claude-sdk/src/mcp.ts` |
| Wire | `GetMcpCatalog`, `SaveMcpServer`, `RemoveMcpServer`, `SetMcpServerEnabled`, `ImportMcpServer` in `proto/api.proto`; owner only (`internal/transport/mcp_servers.go`) |
| Client | `McpSettings.tsx`, `McpServersCard.tsx`, `mcp-model.ts`, `mcp.css`; `/mcp` in `slash-commands.ts`; the one-card fold in `transcript-model.ts` |
| Tests | `mcpservers/*_test.go`, `internal/runner/mcp_servers_test.go`, `internal/transport/mcp_servers_test.go`, adapter tests, `scripts/mcp-model.test.ts`, `workers/claude-sdk/src/mcp.test.ts`, the `mcp` UI gate (`scripts/test-mcp.mjs`, `fixtures/mcp-ui-fake.mjs`) |
