package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/sessionstore"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/work"
)

// Continuing a conversation in a new one (SUBSCRIPTIONS.md, "Checkpoint
// contents"): when its subscription is dead, or the person wants another
// agent, a new conversation opens in the same workspace on any subscription
// of any agent and starts from a brief of this one. The files are shared, so
// the work's state carries over; the brief says why it moved, what was asked
// and done, and where the work stands (executionEvidence). Both conversations
// keep the link (ContinuedFrom, ContinuedIn), so every client shows it.
//
// The person continues one from a client (ContinueElsewhere, with the brief
// the client wrote from what it shows). An account policy that names agents to
// continue in (EXTENSIONS.md, accountPolicy.continueIn) does it by itself once
// no account of the conversation's agent can take work (continueAfterLimit).

// Continuation asks for a new conversation that continues Source.
type Continuation struct {
	// Source is an attempt of the conversation to continue.
	Source string
	// Profile is the subscription the new conversation runs on.
	Profile string
	// Brief is the opening message; "" builds one from Source's journal.
	Brief string
	// RequestKey makes a retry return the conversation it opened.
	RequestKey string
	// Automatic: an account policy asked, not the person. It continues a
	// conversation once, and never one the person already continued.
	Automatic bool
}

// ErrContinuation refuses a continuation that cannot be made.
var ErrContinuation = errors.New("cannot continue this conversation")

// continuationLocks serializes continuations of one conversation, by its
// conversation ID: two requests for it (a retry, the automatic one racing the
// person) must not open two. Other conversations do not wait.
var continuationLocks sync.Map

func continuationLock(conversation string) func() {
	value, _ := continuationLocks.LoadOrStore(conversation, &sync.Mutex{})
	mu := value.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// continuable refuses what is not a top-level coding conversation: an
// assistant, a reviewer or an artifact companion keeps its own limits and
// ends with its job, and an agent an orchestrator started answers to it;
// a new conversation would be none of these.
func (b *Bench) continuable(e *Execution) error {
	if e.Purpose != "" && e.Purpose != agent.Coding {
		return fmt.Errorf("%w: only a coding conversation is continued elsewhere", ErrContinuation)
	}
	if b.Work != nil {
		if _, child := b.Work.ParentOf(conversationOf(e)); child {
			return fmt.Errorf("%w: an agent its orchestrator started is not continued elsewhere", ErrContinuation)
		}
	}
	return nil
}

// currentProfile is the subscription e runs on now: a switch (by the person
// or a policy) changes it in place, so it is the engine's, not the opening one.
func (b *Bench) currentProfile(e *Execution) accounts.Profile {
	id := e.Engine.Snapshot().Profile
	for _, p := range b.Profiles() {
		if p.ID == id {
			return p
		}
	}
	return e.Profile
}

// ContinueElsewhere opens a conversation that continues c.Source on
// c.Profile, in the same workspace (or directory), and delivers the brief as
// a Lazybox message linked to the source. A delivery that fails leaves the
// new conversation standing, linked, with the brief kept, and returns it with
// the error; a retry with the same request key delivers that same brief.
func (b *Bench) ContinueElsewhere(ctx context.Context, c Continuation) (*Execution, error) {
	if c.RequestKey == "" {
		return nil, fmt.Errorf("%w: a request key is required", ErrContinuation)
	}
	source, err := b.Get(c.Source)
	if err != nil {
		return nil, err
	}
	defer continuationLock(conversationOf(source))()
	if source, err = b.latest(source); err != nil {
		return nil, err
	}
	if err := b.continuable(source); err != nil {
		return nil, err
	}
	if _, done := source.ContinuationLinks(); done != "" {
		if previous, err := b.Get(done); err == nil {
			if previous, err = b.latest(previous); err == nil {
				previous.activity.Lock()
				same, pending := previous.Saved.ContinuationKey == c.RequestKey, previous.Saved.ContinuationBrief
				previous.activity.Unlock()
				if same {
					// The same request: the brief again, if it was never confirmed.
					return previous, b.deliverContinuation(ctx, source, previous, c, pending)
				}
			}
		}
		if c.Automatic {
			return nil, fmt.Errorf("%w: it was already continued", ErrContinuation)
		}
	}
	var target accounts.Profile
	for _, p := range b.Profiles() {
		if p.ID == c.Profile {
			target = p
		}
	}
	if target.ID == "" {
		return nil, fmt.Errorf("%w: subscription %q is not signed in", ErrContinuation, c.Profile)
	}
	// Permission and workflow carry over; a model, effort or gateway is the
	// source subscription's, and the new agent starts with its own defaults.
	options := accounts.Options{Permission: source.Options.Permission, Workflow: source.Options.Workflow, BehaviorProfile: source.Options.BehaviorProfile}
	gateway := ""
	if target.ID == b.currentProfile(source).ID {
		options.Model, options.Effort = source.Options.Model, source.Options.Effort
		gateway = b.GatewayID(source)
	}
	var next *Execution
	if source.CollectionID != "" {
		next, err = b.OpenCollection(target.ID, source.CollectionID, "", options, gateway, "")
	} else {
		next, err = b.Open(target.ID, source.Cwd, "", options, gateway, "", "")
	}
	if err != nil {
		return nil, err
	}
	if title := continuationTitle(source); title != "" {
		_ = b.History.Rename(ctx, next.ID, title)
	}
	brief := strings.TrimSpace(c.Brief)
	if brief == "" {
		brief = b.continuationBrief(ctx, source, c.Automatic)
	}
	brief += "\n\nWhere the work stands, as the Runner records it (commands, directory, each repository's revisions and working-tree state):\n" + b.executionEvidence(source.ID, source.CollectionID, source.Cwd)
	if err := b.linkContinuation(ctx, source, next, c.RequestKey, brief); err != nil {
		return next, err
	}
	return next, b.deliverContinuation(ctx, source, next, c, brief)
}

// deliverContinuation sends next its brief under the request's operation id
// (the engine takes the same operation once), then forgets the kept brief.
// An empty brief was delivered already.
func (b *Bench) deliverContinuation(ctx context.Context, source, next *Execution, c Continuation, brief string) error {
	if brief == "" {
		return nil
	}
	title := continuationTitle(source)
	from := agentName(b.currentProfile(source).Provider)
	summary := "Continued from “" + title + "”"
	if title == "" {
		summary = "Continued from a conversation with " + from
	}
	detail := "at your request"
	if c.Automatic {
		detail = "automatically: no " + from + " subscription could take work"
	}
	origin := agent.Origin{Kind: agent.OriginContinuation, Summary: summary, Detail: detail, From: from, Conversation: conversationOf(source), Session: source.ID}
	if _, err := b.deliverAgentMessage(ctx, next, "continuation-"+c.RequestKey, brief, origin, work.PromptSource{Kind: work.SourceAgent}); err != nil {
		b.recordLineageEvent(next, "continuation_brief_failed", "The brief from the previous conversation was not delivered: "+err.Error(), map[string]any{"conversation": conversationOf(source), "session": source.ID})
		return fmt.Errorf("the new conversation is open, but its brief was not delivered: %w", err)
	}
	if err := b.History.Amend(ctx, next.ID, func(r *sessionstore.Record) { r.ContinuationBrief = "" }); err == nil {
		next.activity.Lock()
		next.Saved.ContinuationBrief = ""
		next.activity.Unlock()
	}
	return nil
}

// linkContinuation records the link on both conversations, on disk and in
// memory, keeps the brief with the new one until it is delivered, and says it
// in the source as one line.
func (b *Bench) linkContinuation(ctx context.Context, source, next *Execution, key, brief string) error {
	if err := b.History.Amend(ctx, next.ID, func(r *sessionstore.Record) {
		r.ContinuedFrom, r.ContinuationKey, r.ContinuationBrief = source.ID, key, brief
	}); err != nil {
		return err
	}
	next.activity.Lock()
	next.Saved.ContinuedFrom, next.Saved.ContinuationKey, next.Saved.ContinuationBrief = source.ID, key, brief
	next.activity.Unlock()
	if err := b.History.Amend(ctx, source.ID, func(r *sessionstore.Record) { r.ContinuedIn = next.ID }); err != nil {
		return err
	}
	source.activity.Lock()
	source.Saved.ContinuedIn = next.ID
	source.activity.Unlock()
	b.recordLineageEvent(source, "continued_elsewhere", "Continued in a new conversation with "+agentName(next.Profile.Provider), map[string]any{"conversation": conversationOf(next), "session": next.ID, "provider": next.Profile.Provider})
	return nil
}

// ContinuationLinks are the conversation e continues and the one that
// continues it (attempts), read under its lock.
func (e *Execution) ContinuationLinks() (from, in string) {
	e.activity.Lock()
	defer e.activity.Unlock()
	return e.Saved.ContinuedFrom, e.Saved.ContinuedIn
}

// continuationTitle is the source conversation's title as people see it.
func continuationTitle(e *Execution) string {
	for _, title := range []string{e.Saved.DisplayTitle, e.Saved.UserTitle, e.Saved.GeneratedTitle, e.Engine.Snapshot().Title} {
		if title = strings.TrimSpace(title); title != "" {
			return title
		}
	}
	return ""
}

// agentName is how people call a provider's agent.
func agentName(provider string) string {
	switch {
	case provider == "claude":
		return "Claude"
	case provider == "codex":
		return "Codex"
	case strings.HasPrefix(provider, "acp:"):
		return strings.TrimPrefix(provider, "acp:")
	}
	return "the previous agent"
}

// continuationLimits are the faults that continue a conversation by itself:
// its subscription will not take work soon. A rate limit passes in minutes:
// waiting is better than moving the work.
var continuationLimits = []string{"exhausted", "auth_required", "billing_error"}

// continueAfterLimit runs after each turn of a conversation (watchTurns): a
// turn that stopped at one of continuationLimits, with no other subscription
// of its agent able to take work and an account policy that names agents to
// continue in, continues the conversation in the first of them with a
// subscription that can. Once per conversation; never one the person
// already continued.
func (b *Bench) continueAfterLimit(e *Execution) {
	head, err := b.latest(e)
	if err != nil || head.Archived {
		return
	}
	snap := head.Engine.Snapshot()
	_, continued := head.ContinuationLinks()
	if snap.Closed || !slices.Contains(continuationLimits, snap.Fault) || continued != "" || b.continuable(head) != nil {
		return
	}
	target, ok := b.continuationTarget(head, time.Now())
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(b.ctx, 2*time.Minute)
	defer cancel()
	if _, err := b.ContinueElsewhere(ctx, Continuation{Source: head.ID, Profile: target.ID, RequestKey: "automatic-" + head.ID, Automatic: true}); err != nil && !errors.Is(err, ErrContinuation) {
		b.recordLineageEvent(head, "continuation_failed", "Could not continue in another agent: "+err.Error(), map[string]any{"profile": target.ID})
	}
}

// continuationTarget is the subscription an account policy continues e in:
// none while another subscription of e's agent can take work (switching
// account, by the person or a policy, comes first), else the first
// subscription that can of the first agent the policy names.
func (b *Bench) continuationTarget(e *Execution, now time.Time) (accounts.Profile, bool) {
	current := b.currentProfile(e)
	provider := current.Provider
	agents := b.ContinuationAgents(provider)
	if len(agents) == 0 || b.Accounts == nil {
		return accounts.Profile{}, false
	}
	// The conversation's own agent must take it past the limit it stopped at.
	modelLimit := ""
	if account := e.Engine.Snapshot().Account; account != nil {
		modelLimit = account.ModelLimit()
	}
	profiles := b.Profiles()
	for _, p := range profiles {
		if p.Provider == provider && p.ID != current.ID && b.Accounts.Eligible(p.ID, now, modelLimit) {
			return accounts.Profile{}, false
		}
	}
	for _, name := range agents {
		candidates := slices.DeleteFunc(slices.Clone(profiles), func(p accounts.Profile) bool {
			return p.Provider != name || !b.Accounts.Eligible(p.ID, now, "") || b.claudeSignInAllowed(p) != nil
		})
		// Reported capacity first, then the rest, by id: the same account each time.
		sort.SliceStable(candidates, func(i, j int) bool {
			ci, cj := b.Accounts.RotationCapacity(candidates[i].ID, now, ""), b.Accounts.RotationCapacity(candidates[j].ID, now, "")
			if ci != cj {
				return ci > cj
			}
			return candidates[i].ID < candidates[j].ID
		})
		if len(candidates) > 0 {
			return candidates[0], true
		}
	}
	return accounts.Profile{}, false
}

// ContinuationAgents are the agents an enabled extension's account policy
// continues a conversation of provider in, in order; the first such
// extension, by id, wins.
func (b *Bench) ContinuationAgents(provider string) []string {
	if b.power.Extensions == nil {
		return nil
	}
	for _, e := range b.power.Extensions.Snapshot().Extensions {
		if agents := e.ContinuesFor(provider); len(agents) > 0 {
			return agents
		}
	}
	return nil
}

// continuationBriefBudget bounds the conversation a brief carries.
const continuationBriefBudget = 56_000

// continuationBrief is the opening message of a conversation continued
// without a client: why it moved and the conversation so far (the person's
// messages and the agent's replies, the opening request kept and recent
// exchanges first), read from the source's journal.
func (b *Bench) continuationBrief(ctx context.Context, e *Execution, automatic bool) string {
	from := agentName(b.currentProfile(e).Provider)
	why := "The person moved the work to you."
	if fault := e.Engine.Snapshot().Fault; slices.Contains(continuationLimits, fault) || fault == "throttled" {
		why = fmt.Sprintf("The previous agent (%s) stopped: %s.", from, map[string]string{
			"exhausted": "its subscription reached its limit", "auth_required": "its subscription lost its sign-in",
			"billing_error": "its subscription has a billing problem", "throttled": "its subscription was rate limited",
		}[fault])
		if automatic {
			why += " Lazybox continued the work with you automatically, as the person's account policy asks."
		}
	}
	title := continuationTitle(e)
	head := "Continue the work from the previous conversation"
	if title != "" {
		head += " “" + title + "”"
	}
	parts := []string{
		head + " in this workspace. " + why,
		"Use the transcript as background. The files are shared: before resuming, read the current state (`git status`, `git diff`, `git log -5`) and check the changes the previous agent left. Do not redo finished work. Prior tool output and permissions are historical.",
		"Previous conversation: " + conversationOf(e),
	}
	entries, whole := b.conversationEntries(ctx, e)
	if len(entries) > 0 {
		opening := ""
		for _, entry := range entries {
			if strings.HasPrefix(entry, "User: ") {
				opening = entry
				break
			}
		}
		recent, remaining := []string{}, continuationBriefBudget-len(opening)
		for i := len(entries) - 1; i >= 0; i-- {
			if len(entries[i])+2 > remaining {
				break
			}
			recent = append([]string{entries[i]}, recent...)
			remaining -= len(entries[i]) + 2
		}
		// A long conversation is read from its latest part: its first message
		// there is the earliest kept, not the opening request.
		label := "Opening request:\n"
		if !whole {
			label = "Earliest request kept (older history omitted):\n"
		}
		if len(recent) < len(entries) || !whole {
			if opening != "" && (len(recent) == 0 || recent[0] != opening) {
				parts = append(parts, label+opening)
			}
			parts = append(parts, "Recent conversation (older exchanges omitted):\n"+strings.Join(recent, "\n\n"))
		} else {
			parts = append(parts, "Previous conversation:\n"+strings.Join(recent, "\n\n"))
		}
	}
	return strings.Join(parts, "\n\n")
}

// conversationEntries reads the person's messages and the main agent's
// replies from e's timeline, oldest first, each bounded; whole is false when
// only its latest part (about 4 MiB of journal) was read.
func (b *Bench) conversationEntries(ctx context.Context, e *Execution) (entries []string, whole bool) {
	timeline, err := b.OpenTimeline(e.ID)
	if err != nil {
		return nil, false
	}
	records, start, _, err := timeline.Page(0, 0, 4<<20)
	if err != nil {
		return nil, false
	}
	whole = start <= 1
	sort.Slice(records, func(i, j int) bool { return records[i].Sequence < records[j].Sequence })
	var reply strings.Builder
	flush := func() {
		if text := strings.TrimSpace(reply.String()); text != "" {
			entries = append(entries, "Previous agent: "+excerpt(text, 10_000))
		}
		reply.Reset()
	}
	for _, record := range records {
		if ctx.Err() != nil {
			break
		}
		var ev struct {
			Type, Text, AgentID string
			RequestID           string `json:"requestId"`
		}
		if json.Unmarshal(record.Value, &ev) != nil || (ev.AgentID != "" && ev.AgentID != "root") {
			continue
		}
		switch {
		case ev.Type == "message_delta":
			reply.WriteString(ev.Text)
		case turnStart(record.Value):
			flush()
			entries = append(entries, "User: "+excerpt(strings.TrimSpace(ev.Text), 8_000))
		case ev.Type == "turn_ended":
			flush()
		}
	}
	flush()
	return entries, whole
}

// excerpt keeps the start and the end of a long text.
func excerpt(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	head := limit / 3
	// A cut may fall inside a character: it is dropped, never sent broken.
	return strings.ToValidUTF8(text[:head], "") + "\n[… excerpt shortened …]\n" + strings.ToValidUTF8(text[len(text)-(limit-head):], "")
}
