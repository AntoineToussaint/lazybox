// Types of the Lazybox extension bridge, protocol 1 (EXTENSIONS.md).
// `lazybox extension new` writes this file beside a new extension; reference
// it from your editor (/// <reference path="lazybox.d.ts" />) for completion.

declare namespace Lazybox {
  /** Why a call was refused. */
  type ErrorCode = 'not-granted' | 'bad-request' | 'unknown-method' | 'unsupported-protocol' | 'rate-limited' | 'too-large' | 'refused' | 'failed' | 'timeout' | 'unavailable';
  interface LazyboxError extends Error { name: 'LazyboxError'; code: ErrorCode; /** The grant the call needed, for not-granted. */ grant?: string }

  /** The person's theme: set as CSS custom properties on <html> by lazybox.js. */
  interface Theme {
    scheme: 'dark' | 'light';
    /** Token name (no leading --) → CSS colour, such as surface, text-muted, accent. */
    tokens: Record<string, string>;
    fonts: { ui: string; code: string };
    /** The interface text size as a factor of 13 px. */
    textScale: number;
    density: 'compact' | 'comfortable' | 'relaxed';
  }

  interface Hello {
    protocol: 1;
    /** Host capabilities, independent of grants. Older protocol 1 hosts omit these. */
    supportedMethods?: string[];
    supportedEvents?: string[];
    extension: { id: string; name: string; version: string };
    panel: { id: string; title: string };
    /** What this panel may do now: the grants the person approved. */
    grants: string[];
    hosts: string[];
    runnerLabel?: string;
    theme: Theme;
  }

  interface Workspace { id: string; name: string; repositories: string[] }
  type ConversationStatus = 'starting' | 'running' | 'waiting_input' | 'waiting_approval' | 'idle' | 'done' | 'failed' | 'stopped' | 'unknown' | string;
  interface Conversation {
    sessionId: string; conversationId: string; title: string;
    workspaceId: string; workspaceName: string;
    provider: string; model: string; status: ConversationStatus;
    busy: boolean; closed: boolean;
    /** Unix milliseconds. */
    createdAt: number; updatedAt: number;
  }
  type AttentionState = 'needs-input' | 'failed' | 'review' | 'working' | 'idle';
  interface AttentionItem {
    sessionId: string; conversationId: string; title: string;
    workspaceId: string; workspaceName: string;
    state: AttentionState;
    /** One short phrase: "Approval", "Question · 2 waiting", "Turn ended". */
    reason: string;
    /** The pending question, the failure, or the agent's last line. */
    line: string;
    /** Newest activity, Unix milliseconds. */
    at: number;
    /** Not yet seen by the person. */
    unread: boolean;
  }
  interface Command { workspace?: boolean; queued?: boolean; piped?: boolean; id: string; title: string; state: 'running' | 'succeeded' | 'failed' | 'stopped'; exitCode?: number; startedAt: number }
  interface MissionTask {
    id: string; title: string; status: string; reason: string;
    /** Older clients omit both blockedBy and owner. With blockedBy present, missing owner means unassigned. */
    blockedBy?: string[];
    owner?: { title: string; sessionId: string; role: string; ended: boolean; /** Older clients omit this. A closed conversation can still be opened from history. */ canOpen?: boolean };
  }
  interface Mission {
    id: string; title: string; canceled: boolean; accepted?: boolean; unreadable?: boolean;
    awaitingReview: number; tasks: MissionTask[];
  }
  interface UsageGroup {
    workspaceId: string; workspaceName: string; conversationId: string; model: string; provider: string;
    inputTokens: number; outputTokens: number; cacheReadTokens: number; cacheWriteTokens: number;
    /** Dollars; null when unpriced. */
    usd: number | null; records: number; unpriced: number;
  }
  /** Usage in one hour: `at` is the hour's start (UTC), Unix milliseconds. */
  interface UsageHour extends UsageGroup { at: number; unpriced: number }
  /** `inputTokens` is uncached input; the cache's reads and writes are counted apart. */
  interface Usage {
    totalUsd: number; unpriced: number; groups: UsageGroup[];
    /** Hour by hour, oldest first; only when read with `series: true`. */
    series?: UsageHour[];
  }

  interface Api {
    readonly protocol: 1;
    /** Resolves once Lazybox answered hello: the extension, its grants and the theme. */
    readonly ready: Promise<Hello>;
    readonly theme: Theme | null;
    call<T = unknown>(method: string, params?: object): Promise<T>;
    /** Runs fn now and every ms (at least 1 s) while the panel is visible. Returns stop. */
    every(ms: number, fn: () => unknown, refreshOn?: 'attention.changed'): () => void;
    /** read:attention — inbox state changed. Read the rows through attention.list. */
    on(event: 'attention.changed', listener: () => void): () => void;
    on(event: 'visibility', listener: (visible: boolean) => void): () => void;
    on(event: 'theme', listener: (theme: Theme) => void): () => void;
    on(event: string, listener: (data: unknown) => void): () => void;
    /** No grant: opens Lazybox's own sheet of what this extension may do, where the person approves or declines what it asks for. The panel reloads with its new grants when they change. */
    /**
     * Asks Lazybox to show its own sheet of what the extension may read and do.
     * Lazybox decides: `shown` is false when nothing waits for the person's
     * decision, or when they already closed the sheet on this request since
     * the panel opened (a notice with a Review button stands in its place). An app that
     * does not have this call rejects with `unknown-method`.
     */
    access: { review(): Promise<{ shown: boolean }> };
    /** read:workspaces */
    workspaces: { list(): Promise<{ workspaces: Workspace[] }>; focused(): Promise<{ workspace: Workspace | null }> };
    /** read:git — local summary for the focused workspace. No paths, remote fetch or pull request details. */
    git: { focused(): Promise<{ workspaceId: string; repositories: { member: string; branch: string; head: string; upstream: string; ahead: number; behind: number; dirty: number; dirtyTruncated: boolean; unavailable: boolean }[] }> };
    runtime: {
      /** read:runtime — status and ports, without script bodies or logs. */
      read(workspaceId: string): Promise<{
        services: { id: string; name: string; member: string; port: number; preview: boolean; state: string; hasLog: boolean }[];
        setups: { member: string; pendingApproval: boolean; state: string; copied: number; missing: number }[];
      }>;
      /** show:runtime + read:runtime — opens an approved workspace UI, where a person may act. */
      show(workspaceId: string, kind: 'preview' | 'setup' | 'logs' | 'service', target: string): Promise<{ shown: true }>;
    };
    /** show:github — opens a GitHub issue, pull request or Actions run. */
    github: { open(url: string): Promise<{ shown: true }> };
    /** read:releases — deployments for workspace repositories. */
    releases: { list(workspaceId?: string): Promise<{ items: { id: string; repository: string; environment: string; reason: string; url: string }[]; truncated: boolean }> };
    /** read:pulls — metadata for tracked pull requests. */
    pulls: { list(workspaceId?: string): Promise<{ truncated: boolean; pulls: { conversationId: string; key: string; title: string; repository: string; number: number; status: string; detail: string; workspaceId: string; sessionId: string; url: string; checkUrl: string; checks: string; failingChecks: { name: string; url: string }[] }[]; error: string }> };
    artifacts: {
      /** read:artifacts — titles and IDs, without contents. */
      list(workspaceId: string): Promise<{ truncated: boolean; artifacts: { id: string; title: string; kind: string }[] }>;
      /** draft:artifact — opens a review dialog in the selected workspace. */
      draft(workspaceId: string, content: string): Promise<{ shown: true }>;
    };
    /** read:mailbox — unread notifications for the Runner's GitHub account. */
    mailbox: { list(): Promise<{ items: { id: string; repository: string; title: string; reason: string; url: string; updatedAt: string }[]; truncated: boolean }> };
    /** read:sessions — titles and status, never messages. */
    sessions: { list(options?: { workspaceId?: string; limit?: number; planOnly?: boolean }): Promise<{ conversations: Conversation[] }> };
    /** read:subagents — reported activity for the panel's conversation. Names require read:subagent-names; brief, detail and outcome require read:subagent-messages; touches require read:subagent-files. Unapproved fields are empty. Brief is the first captured assignment; outcome is the last captured report, possibly from an earlier run. Truncated means the bounded activity tree omitted entries. Times are Unix milliseconds, or 0 when unknown. */
    subagents: { focused(): Promise<{ sessionId: string; mainStatus: string; truncated: boolean;
      /** How many background commands the bounded activity holds, running or ended. They are not agents and are never in `agents`: say that they exist, and where to find them. Absent in an app that does not report it yet. */
      backgroundCommands?: number;
      /** read:operations — also requires read:subagents. Up to 64 recent shell requests. The result is for the entire call. */
      workspaceId?: string;
      operations?: { sequence: number; at: number; agentId: string; station: string; label: string; state: string; observation: string }[];
      /** The latest files the conversation's agents read or changed, oldest first, bounded: a live view, not a record. Path is relative to the conversation's working directory; agentId is an agent's id, or "root" for the main agent; kind is read or edit (a deletion or a move is an edit); sequence orders them and only grows, also across a Runner restart. A path is the name the agent used: no symbolic link is followed. Absent in an app that does not report them yet. */
      touches?: { sequence: number; path: string; agentId: string; kind: 'read' | 'edit'; at: number }[];
      agents: {
      id: string; parentId: string; status: string; startedAt: number; endedAt: number;
      /** The task's name, usually its short description. */
      name: string;
      /** The type it was spawned as (Explore, general-purpose, a Codex role). */
      agentType: string;
      /** What it reports doing inside a turn (working, thinking, tool) and the tool during the tool phase. */
      phase: string; tool: string;
      /** Its reported total token use and tool-call count: the provider's latest cumulative figures; 0 where it reports none. */
      tokens: number; toolUses: number;
      /** Bounded excerpts: the instructions it was spawned with, its latest progress line while it works, and what it reported when its run ended. */
      brief: string; detail: string; outcome: string;
    }[] }>; /** Also needs show:conversations. */ open(id: string): Promise<{ shown: boolean }> };
    /** manage:reminders. Due times are Unix milliseconds. */
    reminders: {
      list(): Promise<{ id: string; text: string; due: number }[]>;
      create(text: string, due: number): Promise<string>;
      remove(id: string): Promise<void>;
    };
    /** read:attention — what needs the person, as the Inbox shows it. */
    attention: { list(options?: { offset?: number }): Promise<{ items: AttentionItem[]; counts: Record<AttentionState, number>; hasMore: boolean }> };
    /** read:commands — a conversation's command runs, never their output. */
    commands: { list(sessionId: string): Promise<{ commands: Command[] }> };
    /** read:missions: the planned missions (MISSIONS.md); a task's status is ready, blocked, working, needs_you, failed or done, and its owner is its latest attempt's conversation (role is empty). */
    missions: { list(): Promise<{ missions: Mission[] }>; /** read:mission-board */ board(missionId: string, afterSequence?: string): Promise<{ entries: {sequence: string; replyTo: string; actor: string; recipient: string; text: string}[] }> };
    /** read:usage — tokens and cost by workspace, conversation and model; with series, hour by hour too. */
    usage: { read(options?: { workspaceId?: string; series?: boolean }): Promise<Usage> };
    /** show:conversations — shows a conversation in the window. */
    conversations: { show(sessionId: string): Promise<{ shown: true }> };
    /** send:messages — sends a message to a conversation, as the person. */
    messages: { send(sessionId: string, text: string): Promise<{ sent: true }> };
    /** do:<action> — runs one action of the app marked safe (lazybox do --list). */
    run(action: string, argument?: string): Promise<{ done: true; detail: string }>;
  }
}

declare const lazybox: Lazybox.Api;
