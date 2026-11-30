# MCP servers

[MCP](https://modelcontextprotocol.io) servers give an agent tools and data
beyond the repository: your issue tracker, a database, an internal API.
Lazybox keeps **one list**, apart from any agent's own configuration. You add
a server once, then choose who gets it: every coding agent you start
(Claude, Codex or an [ACP agent](other-agents.md)) or only the ones you
tick, on any subscription. Open
**Settings → MCP servers** (or type `/mcp` in a conversation that is not
running).

## Why your servers were missing

Claude Code and Codex each keep MCP servers in their own configuration
(`claude mcp add`, `~/.codex/config.toml`). A subscription you add in Lazybox
runs its agent in a configuration of its own, kept apart from your CLI
sign-in, so none of those servers reached your Lazybox conversations and
`/mcp` showed none of them. You do not have to add them again by hand.

## Bring over the ones you already have

**Found on this computer** lists every server Lazybox found in Claude Code's
configuration (yours, and each project's), in a project's `.mcp.json`, and in
Codex's `config.toml`, with where each came from. **Add to Lazybox** copies
one, with its environment variables and headers; **Add all** copies each
name once. The Runner copies the values itself: they are never shown.

Servers from a project's `.mcp.json` come with the repository rather than
from you, so they are added one at a time, never by **Add all**. One you
rejected in Claude Code is not listed, and one you have not approved there
says so: read its command before adding it.

A note under a server says what could not be carried: an OAuth client
setting, a `${VAR}` reference that Claude Code fills in from its environment
(replace it with the value after adding), a command relative to its project,
or a token Codex reads from an environment variable (add that as a header
after importing).

## Add one by hand

**Add an MCP server…** takes a name (agents call its tools
`mcp__name__tool`), and either:

- **Local program**: the command line that starts it on the Runner's
  computer, and its environment, one `NAME=value` per line;
- **Remote URL**: its address, the transport (Streamable HTTP, or SSE for
  older servers) and its headers, one `Name: value` per line, such as
  `Authorization: Bearer …`.

Values stay on the Runner and are never shown again. To change a server,
**Edit** it: leave a value empty to keep the saved one, remove its line to
drop it. The switch keeps a server without giving it to new agents.

## Choose which agents get a server

Under **Agents** in the form, **Every agent** gives the server to Claude,
Codex and each ACP agent you run, now and later. **Only these** gives it to
the agents you tick: a database server for Claude alone, say, or a tracker
for Claude and Codex but not Gemini. Each server in the list says who it is
given to, and **Edit** changes it at any time.

## What each agent can reach

Whatever you choose, an agent takes only the kinds of server it speaks:

| Server | Claude | Codex | ACP agents |
| --- | --- | --- | --- |
| Local program | yes | yes | yes |
| Remote · HTTP | yes | yes | if the agent supports remote servers |
| Remote · SSE | yes | no | if the agent supports SSE |

Coding agents and artifact companions get the servers. A reviewer does not:
it reads and files findings.

A change applies to conversations started afterwards. A running conversation
keeps the servers it started with: restart its agent to pick up a change.

## See what a conversation connected to

In a running Claude or Codex conversation, `/mcp` shows a card with every
server the agent has, grouped by where it is configured: your MCP servers,
the project's `.mcp.json`, the agent's own configuration, claude.ai
connectors, plugins, and Lazybox's own tools. Each says how many tools it
offers, or that it *needs sign-in*, is *starting*, *failed* (with the
reason) or is *off*. Click a server to see its tools.

From the card you can:

- **Refresh** the list, or **Manage…** to open Settings → MCP servers;
- **Reconnect** a server, or **Turn off** / **Turn on** one for this
  conversation only (Claude);
- **Sign in** to a remote server (Codex): the conversation shows a link to
  the sign-in page, and the server connects once you finish there.

On a paired phone the card is read-only: reconnecting a server or turning
one off is done from your computer.

The card always shows the latest list. In a conversation of another agent,
or one that is not running, `/mcp` opens Settings → MCP servers instead.

## Limits

- Under Claude, a remote server that signs you in through the browser
  (OAuth) stays *needs sign-in*: Claude's SDK gives Lazybox no way to run
  that sign-in. Use a token header if the server offers one. Codex can sign
  in from the card.
- The connectors of your claude.ai account (Gmail, Notion…) are Claude's own
  and reach Claude agents only. They are off by default; turn them on under
  **Settings → Agents & workspaces → Documents and connectors**.
- Servers that a Claude Code plugin ships are not found.
