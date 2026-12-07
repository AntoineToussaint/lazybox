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
sign-in. Lazybox now passes your own servers to every agent as they are,
whichever subscription runs it: a server you added with `claude mcp add`
(for every project) or in `~/.codex/config.toml` just works. **Found on this
computer** marks those as *in use*. To give agents only the servers kept in
Lazybox, tick **Give agents only the servers kept in Lazybox**.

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

## Services: Notion, Linear, Sentry and more

**Services** lists tools that publish their own MCP server, the same ones
you may know as claude.ai connectors. **Add** one, then **Sign in** on its
row: your browser opens the service's page, and once you approve, every
agent on every subscription can use it, Claude, Codex and ACP agents alike.
You sign in once; Lazybox keeps the sign-in and renews it. **Sign out**
forgets it.

On a phone or another computer, the service sends your browser back to a
page that does not load (it is on the Runner's computer). Copy that page's
address, paste it under the server in Settings and choose **Finish
sign-in**.

GitHub takes a personal access token instead: create one on GitHub, paste it
and **Add**. A server you add by hand can sign in the same way: tick **Signs
in through the browser** for a remote server.

## Your claude.ai connectors, per subscription

Connectors such as Slack or Gmail belong to a claude.ai account, so each
Claude subscription has its own, and Lazybox cannot copy them from one
account to another. **Claude.ai connectors by subscription** shows which
subscription has which (**Refresh** asks each one). Where a service is in
**Services**, add it there instead and it reaches every subscription. When
connectors are on, a conversation switches by itself at a limit only to a
subscription known to have the same connectors. If none has, it stops and
tells you what each would lose, so you choose. The switch list shows the same
thing next to each subscription, e.g. *without Slack*.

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
- **Sign in** to a remote server the agent signs in to itself (Codex): the
  conversation shows a link to the sign-in page. Servers in your Lazybox
  list sign in once in Settings instead.

On a paired phone the card is read-only: reconnecting a server or turning
one off is done from your computer.

The card always shows the latest list. In a conversation of another agent,
or one that is not running, `/mcp` opens Settings → MCP servers instead.

## Limits

- A service that does not let apps register to sign in (Slack, Gmail,
  Asana…) can't be signed in by Lazybox: use its claude.ai connector, or a
  token header if it offers one.
- A running Codex or ACP conversation keeps the sign-in it started with;
  Claude picks up a renewed sign-in on its own.
- The connectors of your claude.ai account (Gmail, Notion…) are Claude's own
  and reach Claude agents only. They are off by default; turn them on under
  **Settings → Agents & workspaces → Documents and connectors**.
- Servers that a Claude Code plugin ships are not found.
